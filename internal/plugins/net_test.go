package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// netFixture registers two enabled plugins: "online" declares the network
// permission and "offline" does not.
type netFixture struct {
	manager *Manager
	proxy   *NetProxy
	handler http.Handler
	online  *PluginSession
	offline *PluginSession
}

func newNetFixture(t *testing.T) netFixture {
	t.Helper()
	manager, _ := newManager(t)
	for _, manifest := range []string{
		`{"id":"online","name":"Online","permissions":["network"]}`,
		`{"id":"offline","name":"Offline","permissions":["storage"]}`,
	} {
		if _, err := manager.AddLocal(writePlugin(t, manifest, nil)); err != nil {
			t.Fatal(err)
		}
	}
	fixture := netFixture{manager: manager, proxy: manager.Net()}
	fixture.handler = fixture.proxy.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	var err error
	if fixture.online, err = manager.IssueSession("online"); err != nil {
		t.Fatal(err)
	}
	if fixture.offline, err = manager.IssueSession("offline"); err != nil {
		t.Fatal(err)
	}
	return fixture
}

// post calls one /edzet-plugin-io/net/ endpoint the way the webview does.
func (f netFixture) post(t *testing.T, action, token string, body any, started ...chan struct{}) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, netPrefix+action, bytes.NewReader(data))
	if token != "" {
		request.Header.Set(SessionHeader, token)
	}
	recorder := httptest.NewRecorder()
	var writer http.ResponseWriter = recorder
	if len(started) > 0 {
		writer = &startedRecorder{ResponseRecorder: recorder, started: started[0]}
	}
	f.handler.ServeHTTP(writer, request)
	return recorder
}

// startedRecorder closes started at the first flush, which is when a streamed
// answer has sent its status line and first event. A test that ends a request
// in flight waits for it, so the end cannot land before the answer began.
type startedRecorder struct {
	*httptest.ResponseRecorder
	started chan struct{}
	once    sync.Once
}

func (s *startedRecorder) Flush() {
	s.ResponseRecorder.Flush()
	s.once.Do(func() { close(s.started) })
}

func netCode(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct{ Code, Error string }
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("not a JSON error: %d %q", recorder.Code, recorder.Body.String())
	}
	return body.Code
}

func TestNetProxyAuthenticatesBySessionAndPermission(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Echo-Method", r.Method)
		w.Header().Set("X-Echo-Auth", r.Header.Get("Authorization"))
		w.Header().Set("X-Echo-Leak", r.Header.Get(SessionHeader))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(body)
	}))
	defer upstream.Close()
	request := NetRequest{URL: upstream.URL + "/v1", Method: "post", BodyText: "hello",
		Headers: map[string]string{"Authorization": "Bearer abc", SessionHeader: "forged", "Host": "evil.example"}}

	// Other paths pass through; unknown I/O paths stop here.
	passed := httptest.NewRecorder()
	f.handler.ServeHTTP(passed, httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if passed.Code != http.StatusTeapot {
		t.Fatalf("a non-plugin path did not pass through: %d", passed.Code)
	}
	unknown := httptest.NewRecorder()
	f.handler.ServeHTTP(unknown, httptest.NewRequest(http.MethodPost, IOPrefix+"data/read", nil))
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("an unknown I/O path answered %d", unknown.Code)
	}
	get := httptest.NewRecorder()
	f.handler.ServeHTTP(get, httptest.NewRequest(http.MethodGet, netPrefix+"request", nil))
	if get.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET answered %d", get.Code)
	}

	for name, token := range map[string]string{"no token": "", "forged token": strings.Repeat("a", 64), "plugin id as token": "online"} {
		if got := f.post(t, "request", token, request); got.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, got.Code)
		}
	}
	if got := f.post(t, "request", f.offline.Token, request); got.Code != http.StatusForbidden || netCode(t, got) != "forbidden" {
		t.Fatalf("a plugin without the network permission got through: %d", got.Code)
	}

	got := f.post(t, "request", f.online.Token, request)
	if got.Code != http.StatusOK {
		t.Fatalf("request: %d %s", got.Code, got.Body.String())
	}
	var response NetResponse
	if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Status != http.StatusCreated || response.BodyText != "hello" || response.Headers["x-echo-method"] != "POST" ||
		response.Headers["x-echo-auth"] != "Bearer abc" || response.Headers["x-echo-leak"] != "" {
		t.Fatalf("response: %+v", response)
	}

	// Binary bodies travel as base64 in both directions.
	binary := []byte{0, 1, 2, 255, 254}
	got = f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL, Method: "PUT",
		BodyBase64: base64.StdEncoding.EncodeToString(binary), ResponseType: "bytes"})
	if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if decoded, _ := base64.StdEncoding.DecodeString(response.BodyBase64); !bytes.Equal(decoded, binary) {
		t.Fatalf("binary body: %q", response.BodyBase64)
	}

	// A revoked session is refused at once.
	f.manager.Sessions().RevokePlugin("online")
	if got := f.post(t, "request", f.online.Token, request); got.Code != http.StatusUnauthorized {
		t.Fatalf("a revoked session got through: %d", got.Code)
	}
}

func TestNetProxyMultipartBody(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		file, header, err := r.FormFile("upload")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		data, _ := io.ReadAll(file)
		fmt.Fprintf(w, "%s|%s|%s|%x", r.FormValue("title"), header.Filename, header.Header.Get("Content-Type"), data)
	}))
	defer upstream.Close()
	response, err := f.proxy.Request(t.Context(), f.online, NetRequest{URL: upstream.URL, Method: "POST", Multipart: []MultipartPart{
		{FieldName: "title", TextValue: "ތާނަ"},
		{FieldName: "upload", Filename: "a.bin", ContentType: "application/x-test", DataBase64: base64.StdEncoding.EncodeToString([]byte{1, 2, 3})},
	}})
	if err != nil || response.BodyText != "ތާނަ|a.bin|application/x-test|010203" {
		t.Fatalf("multipart: %+v, %v", response, err)
	}
}

func TestNetProxyRateLimitAndConcurrency(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	release := make(chan struct{})
	var inFlight atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			inFlight.Add(1)
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()
	defer close(release)

	now := time.Unix(1_700_000_000, 0)
	f.proxy.now = func() time.Time { return now }
	f.proxy.limits.Burst, f.proxy.limits.RequestsPerMinute, f.proxy.limits.MaxConcurrent = 3, 60, 2

	// The bucket holds 3 requests, then answers 429 until it refills.
	for i := range 3 {
		if got := f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL}); got.Code != http.StatusOK {
			t.Fatalf("request %d: %d", i, got.Code)
		}
	}
	limited := f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL})
	if limited.Code != http.StatusTooManyRequests || netCode(t, limited) != "rate_limited" {
		t.Fatalf("the fourth request was not rate limited: %d", limited.Code)
	}
	now = now.Add(time.Second)
	if got := f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL}); got.Code != http.StatusOK {
		t.Fatalf("the bucket did not refill: %d", got.Code)
	}

	// Two requests may run at once; a third is refused while they do.
	now = now.Add(time.Hour)
	done := make(chan int, 2)
	for range 2 {
		go func() { done <- f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL + "/slow"}).Code }()
	}
	deadline := time.Now().Add(5 * time.Second)
	for inFlight.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the slow requests never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	third := f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL})
	if third.Code != http.StatusTooManyRequests || netCode(t, third) != "too_many_concurrent" {
		t.Fatalf("the concurrency cap did not hold: %d", third.Code)
	}
	release <- struct{}{}
	release <- struct{}{}
	for range 2 {
		if code := <-done; code != http.StatusOK {
			t.Fatalf("a slow request failed: %d", code)
		}
	}
	now = now.Add(time.Hour)
	if got := f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL}); got.Code != http.StatusOK {
		t.Fatalf("a finished request did not free its slot: %d", got.Code)
	}
}

func TestNetProxyResponseAndUploadCaps(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), 4096))
	}))
	defer upstream.Close()
	f.proxy.limits.MaxInMemoryBody, f.proxy.limits.MaxUploadBytes, f.proxy.limits.MaxStreamBytes = 1024, 64, 2048

	got := f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL})
	if got.Code != http.StatusBadGateway || netCode(t, got) != "too_large" {
		t.Fatalf("an oversized response was buffered: %d", got.Code)
	}
	got = f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL, Method: "POST", BodyText: strings.Repeat("y", 65)})
	if got.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("an oversized upload was sent: %d", got.Code)
	}

	// A stream over its cap ends with an error frame, not silently.
	got = f.post(t, "stream", f.online.Token, NetRequest{URL: upstream.URL})
	data, failure := readFrames(t, got.Body.Bytes())
	if got.Code != http.StatusOK || failure == "" || len(data) > 2048 {
		t.Fatalf("stream cap: %d bytes, failure %q", len(data), failure)
	}
}

// readFrames decodes a framed stream into its data and its end-frame error.
func readFrames(t *testing.T, raw []byte) (data []byte, failure string) {
	t.Helper()
	for len(raw) > 0 {
		if len(raw) < 5 {
			t.Fatalf("short frame header: %d bytes", len(raw))
		}
		kind, size := raw[0], int(binary.BigEndian.Uint32(raw[1:5]))
		if len(raw) < 5+size {
			t.Fatalf("short frame: want %d bytes", size)
		}
		payload := raw[5 : 5+size]
		raw = raw[5+size:]
		switch kind {
		case 'd':
			data = append(data, payload...)
		case 'e':
			var end struct {
				OK    bool   `json:"ok"`
				Error string `json:"error"`
			}
			if err := json.Unmarshal(payload, &end); err != nil {
				t.Fatal(err)
			}
			if len(raw) != 0 {
				t.Fatal("bytes after the end frame")
			}
			if !end.OK && end.Error == "" {
				t.Fatal("end frame is neither ok nor an error")
			}
			return data, end.Error
		default:
			t.Fatalf("unknown frame %q", kind)
		}
	}
	t.Fatal("stream has no end frame")
	return nil, ""
}

func TestNetProxyStreamsServerSentEvents(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := range 3 {
			fmt.Fprintf(w, "data: chunk %d\n\n", i)
			w.(http.Flusher).Flush()
		}
	}))
	defer upstream.Close()
	got := f.post(t, "stream", f.online.Token, NetRequest{URL: upstream.URL})
	if got.Code != http.StatusOK || got.Header().Get("X-Edzet-Net-Status") != "200" {
		t.Fatalf("stream: %d %v", got.Code, got.Header())
	}
	headerJSON, _ := base64.StdEncoding.DecodeString(got.Header().Get("X-Edzet-Net-Headers"))
	var headers map[string]string
	if err := json.Unmarshal(headerJSON, &headers); err != nil || headers["content-type"] != "text/event-stream" {
		t.Fatalf("upstream headers: %s", headerJSON)
	}
	data, failure := readFrames(t, got.Body.Bytes())
	if failure != "" || string(data) != "data: chunk 0\n\ndata: chunk 1\n\ndata: chunk 2\n\n" {
		t.Fatalf("stream body: %q, %q", data, failure)
	}
}

func TestNetProxyBlocksEdzetAndUnsafeAddresses(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	var hits atomic.Int32
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("mcp"))
	}))
	defer mcp.Close()
	f.proxy.BlockLoopbackURL(mcp.URL)
	port := mustPort(t, mcp.URL)

	// A second server redirects to the blocked port: the redirect is refused too.
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, mcp.URL, http.StatusFound)
	}))
	defer redirector.Close()

	for name, target := range map[string]string{
		"mcp port":        mcp.URL,
		"mcp by name":     "http://localhost:" + port + "/mcp",
		"mcp over ipv6":   "http://[::1]:" + port,
		"mcp over https":  "https://127.0.0.1:" + port,
		"redirect to mcp": redirector.URL,
		"metadata":        "https://169.254.169.254/latest/meta-data/",
		"unspecified":     "https://0.0.0.0/",
		"plain http":      "http://example.com/",
		"file":            "file:///etc/passwd",
		"ftp":             "ftp://example.com/x",
		"asset origin":    "https://wails.localhost/index.html",
		"credentials":     "https://user:pass@example.com/",
		"no host":         "https:///x",
	} {
		got := f.post(t, "request", f.online.Token, NetRequest{URL: target})
		if got.Code != http.StatusForbidden && got.Code != http.StatusBadRequest {
			t.Errorf("%s (%s) was not refused: %d %s", name, target, got.Code, got.Body.String())
		}
	}
	for name, target := range map[string]string{"ws to mcp": "ws://127.0.0.1:" + port, "plain ws": "ws://example.com/", "http as ws": mcp.URL} {
		got := f.post(t, "ws/open", f.online.Token, SocketRequest{URL: target})
		if got.Code != http.StatusForbidden {
			t.Errorf("%s was not refused: %d", name, got.Code)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("the blocked server was reached %d times", hits.Load())
	}
}

func TestNetProxyBlocksCDPLoopbackPort(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	var hits atomic.Int32
	cdpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`[{"id":"target-1"}]`))
	}))
	defer cdpServer.Close()

	// Out-of-range ports are ignored cleanly.
	f.proxy.BlockLoopbackPort(0)
	f.proxy.BlockLoopbackPort(-42)
	f.proxy.BlockLoopbackPort(70000)

	portStr := mustPort(t, cdpServer.URL)
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	f.proxy.BlockLoopbackPort(port)

	httpTargets := map[string]string{
		"127.0.0.1 http":  "http://127.0.0.1:" + portStr + "/json/list",
		"localhost http":  "http://localhost:" + portStr + "/json/version",
		"ipv6 http":       "http://[::1]:" + portStr + "/json/list",
		"127.0.0.1 https": "https://127.0.0.1:" + portStr + "/json/list",
	}
	for name, target := range httpTargets {
		got := f.post(t, "request", f.online.Token, NetRequest{URL: target})
		if got.Code != http.StatusForbidden {
			t.Errorf("%s (%s) was not blocked: %d %s", name, target, got.Code, got.Body.String())
		}
	}

	wsTargets := map[string]string{
		"127.0.0.1 ws":  "ws://127.0.0.1:" + portStr + "/devtools/browser/1",
		"localhost ws":  "ws://localhost:" + portStr + "/devtools/page/1",
		"ipv6 ws":       "ws://[::1]:" + portStr + "/devtools/page/1",
		"127.0.0.1 wss": "wss://127.0.0.1:" + portStr + "/devtools/page/1",
	}
	for name, target := range wsTargets {
		got := f.post(t, "ws/open", f.online.Token, SocketRequest{URL: target})
		if got.Code != http.StatusForbidden {
			t.Errorf("%s (%s) was not blocked: %d %s", name, target, got.Code, got.Body.String())
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("blocked CDP loopback server received %d hits", hits.Load())
	}

	// Non-blocked loopback servers remain reachable.
	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer allowed.Close()
	if got := f.post(t, "request", f.online.Token, NetRequest{URL: allowed.URL}); got.Code != http.StatusOK {
		t.Fatalf("non-blocked loopback server failed: %d %s", got.Code, got.Body.String())
	}
}

func mustPort(t *testing.T, raw string) string {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strconv.Atoi(parsed.Port()); err != nil {
		t.Fatal(err)
	}
	return parsed.Port()
}

func TestNetProxyCancelsOnAbortAndRevocation(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	started := make(chan struct{}, 4)
	gone := make(chan struct{}, 4)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
		gone <- struct{}{}
	}))
	defer upstream.Close()

	wait := func(what string, signal chan struct{}) {
		t.Helper()
		select {
		case <-signal:
		case <-time.After(5 * time.Second):
			t.Fatal(what)
		}
	}

	// The plugin aborts its own request by id. Another plugin cannot.
	answer := make(chan *httptest.ResponseRecorder, 1)
	go func() { answer <- f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL, RequestID: "r1"}) }()
	wait("the request never reached the server", started)
	f.proxy.Cancel(f.offline, "r1")
	select {
	case <-answer:
		t.Fatal("another plugin cancelled the request")
	case <-time.After(50 * time.Millisecond):
	}
	if got := f.post(t, "cancel", f.online.Token, map[string]string{"requestId": "r1"}); got.Code != http.StatusOK {
		t.Fatalf("cancel: %d", got.Code)
	}
	if got := <-answer; netCode(t, got) != "aborted" {
		t.Fatalf("an aborted request answered %d %s", got.Code, got.Body.String())
	}
	wait("the upstream request was not cancelled", gone)

	// Revoking the session, as on disable or unload, ends requests in flight.
	go func() { answer <- f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL}) }()
	wait("the request never reached the server", started)
	f.manager.Sessions().RevokePlugin("online")
	if got := <-answer; netCode(t, got) != "revoked" {
		t.Fatalf("a revoked request answered %d %s", got.Code, got.Body.String())
	}
	wait("the upstream request outlived its session", gone)
	if limiter := f.proxy.limiter("online"); limiter.running != 0 {
		t.Fatalf("cancelled requests still hold %d slots", limiter.running)
	}
}

func TestNetProxyTimeout(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer upstream.Close()
	got := f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL, TimeoutMs: 50})
	if got.Code != http.StatusGatewayTimeout {
		t.Fatalf("timeout: %d %s", got.Code, got.Body.String())
	}
}

// pipeRecorder is a streaming response the test can read while it is written.
type pipeRecorder struct {
	header http.Header
	writer *io.PipeWriter
	status chan int
	wrote  bool
}

func (p *pipeRecorder) Header() http.Header { return p.header }
func (p *pipeRecorder) Flush()              {}
func (p *pipeRecorder) WriteHeader(code int) {
	if !p.wrote {
		p.wrote = true
		p.status <- code
	}
}
func (p *pipeRecorder) Write(data []byte) (int, error) {
	p.WriteHeader(http.StatusOK)
	return p.writer.Write(data)
}

func TestNetProxyWebSocketRelay(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ws" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"echo"}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			kind, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			if err := conn.Write(r.Context(), kind, append([]byte("echo:"), data...)); err != nil {
				return
			}
		}
	}))
	defer upstream.Close()
	target := "ws" + strings.TrimPrefix(upstream.URL, "http")

	// Without the header the browser's WebSocket could never send, the server refuses.
	if got := f.post(t, "ws/open", f.online.Token, SocketRequest{URL: target}); got.Code != http.StatusBadGateway {
		t.Fatalf("a refused handshake answered %d", got.Code)
	}

	open := func() (*json.Decoder, context.CancelFunc, chan struct{}) {
		t.Helper()
		reader, writer := io.Pipe()
		recorder := &pipeRecorder{header: http.Header{}, writer: writer, status: make(chan int, 1)}
		body, _ := json.Marshal(SocketRequest{URL: target, Protocols: []string{"echo"}, Headers: map[string]string{"Authorization": "Bearer ws"}})
		ctx, cancel := context.WithCancel(t.Context())
		request := httptest.NewRequest(http.MethodPost, netPrefix+"ws/open", bytes.NewReader(body)).WithContext(ctx)
		request.Header.Set(SessionHeader, f.online.Token)
		finished := make(chan struct{})
		go func() {
			f.handler.ServeHTTP(recorder, request)
			_ = writer.Close()
			close(finished)
		}()
		select {
		case code := <-recorder.status:
			if code != http.StatusOK {
				t.Fatalf("ws/open: %d", code)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("ws/open never answered")
		}
		return json.NewDecoder(reader), cancel, finished
	}
	next := func(decoder *json.Decoder) SocketMessage {
		t.Helper()
		var message SocketMessage
		if err := decoder.Decode(&message); err != nil {
			t.Fatal(err)
		}
		return message
	}

	events, cancel, finished := open()
	defer cancel()
	opened := next(events)
	if opened.Type != "open" || opened.ID == "" || opened.Protocol != "echo" {
		t.Fatalf("open event: %+v", opened)
	}

	// Another plugin cannot write to or close this socket.
	f.proxy.sessions.byToken[f.offline.Token].Permissions[NetworkPermission] = true
	if got := f.post(t, "ws/send", f.offline.Token, SocketMessage{ID: opened.ID, Text: "intruder"}); got.Code != http.StatusNotFound {
		t.Fatalf("another plugin wrote to the socket: %d", got.Code)
	}
	f.post(t, "ws/close", f.offline.Token, SocketMessage{ID: opened.ID})

	if got := f.post(t, "ws/send", f.online.Token, SocketMessage{ID: opened.ID, Text: "ހެލޯ"}); got.Code != http.StatusOK {
		t.Fatalf("send: %d %s", got.Code, got.Body.String())
	}
	if message := next(events); message.Type != "message" || message.Text != "echo:ހެލޯ" {
		t.Fatalf("text echo: %+v", message)
	}
	f.post(t, "ws/send", f.online.Token, SocketMessage{ID: opened.ID, Binary: true, Base64: base64.StdEncoding.EncodeToString([]byte{9, 8})})
	if message := next(events); !message.Binary || message.Base64 != base64.StdEncoding.EncodeToString(append([]byte("echo:"), 9, 8)) {
		t.Fatalf("binary echo: %+v", message)
	}

	// The cap on open sockets holds while this one is open.
	f.proxy.limits.MaxWebSockets = 1
	f.proxy.limiter("online").limits.MaxWebSockets = 1
	if got := f.post(t, "ws/open", f.online.Token, SocketRequest{URL: target}); got.Code != http.StatusTooManyRequests {
		t.Fatalf("the WebSocket cap did not hold: %d", got.Code)
	}

	f.post(t, "ws/close", f.online.Token, SocketMessage{ID: opened.ID, Code: 4001, Reason: "done"})
	if message := next(events); message.Type != "close" || message.Code != 4001 || message.Reason != "done" {
		t.Fatalf("close event: %+v", message)
	}
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the relay did not end after close")
	}
	if got := f.post(t, "ws/send", f.online.Token, SocketMessage{ID: opened.ID, Text: "late"}); got.Code != http.StatusNotFound {
		t.Fatalf("a closed socket accepted a frame: %d", got.Code)
	}

	// Unloading the plugin closes its sockets.
	f.proxy.limiter("online").limits.MaxWebSockets = 4
	events, cancel2, finished := open()
	defer cancel2()
	if opened := next(events); opened.Type != "open" {
		t.Fatalf("second open: %+v", opened)
	}
	f.manager.Sessions().RevokePlugin("online")
	if message := next(events); message.Type != "close" {
		t.Fatalf("close event on unload: %+v", message)
	}
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the relay outlived its session")
	}
	if limiter := f.proxy.limiter("online"); limiter.sockets != 0 {
		t.Fatalf("closed sockets still counted: %d", limiter.sockets)
	}
}

// syncSession adds a plugin that may both use the network and store data.
func syncSession(t *testing.T, f netFixture) *PluginSession {
	t.Helper()
	if _, err := f.manager.AddLocal(writePlugin(t, `{"id":"sync","name":"Sync","permissions":["network","storage"]}`, nil)); err != nil {
		t.Fatal(err)
	}
	session, err := f.manager.IssueSession("sync")
	if err != nil {
		t.Fatal(err)
	}
	return session
}

// downloadEvents decodes the JSON lines of a download and returns the last.
func downloadEvents(t *testing.T, recorder *httptest.ResponseRecorder) (events []DownloadEvent, last DownloadEvent) {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("download answered %d %s", recorder.Code, recorder.Body.String())
	}
	decoder := json.NewDecoder(recorder.Body)
	for decoder.More() {
		var event DownloadEvent
		if err := decoder.Decode(&event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	if len(events) == 0 {
		t.Fatal("download sent no events")
	}
	return events, events[len(events)-1]
}

func TestNetDownloadsStraightIntoPluginData(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	session := syncSession(t, f)
	content := pattern(20<<20 + 777)
	var hits atomic.Int32
	stalled := make(chan struct{}, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/model.bin":
			w.Header().Set("Content-Length", strconv.Itoa(len(content)))
			_, _ = w.Write(content)
		case "/chunked.bin":
			// No Content-Length: the size is unknown until the end.
			for offset := 0; offset < len(content); offset += 1 << 20 {
				_, _ = w.Write(content[offset:min(offset+1<<20, len(content))])
				w.(http.Flusher).Flush()
			}
		case "/stall.bin":
			_, _ = w.Write(content[:2<<20])
			w.(http.Flusher).Flush()
			stalled <- struct{}{}
			<-r.Context().Done()
		default:
			http.Error(w, "<html>not here</html>", http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	// The buffered and streamed caps do not apply: the file goes to disk.
	f.proxy.limits.MaxInMemoryBody, f.proxy.limits.MaxStreamBytes = 1<<20, 1<<20
	globalDir := filepath.Join(f.manager.dir, globalDataDirectory)
	download := func(path, target, checksum string) DownloadRequest {
		return DownloadRequest{NetRequest: NetRequest{URL: upstream.URL + path, Headers: map[string]string{"Authorization": "Bearer hf"}},
			Path: target, ExpectedSHA256: checksum}
	}

	// A matching checksum: the file lands whole, in the plugin's own folder.
	events, done := downloadEvents(t, f.post(t, "download", session.Token, download("/model.bin", "models/ggml-base.bin", sha(content))))
	if done.Type != "done" || done.SHA256 != sha(content) || done.Size != int64(len(content)) || done.Path != "models/ggml-base.bin" ||
		done.Status != http.StatusOK || events[0].Type != "progress" || events[0].Total != int64(len(content)) {
		t.Fatalf("download: first %+v, last %+v", events[0], done)
	}
	saved, err := os.ReadFile(filepath.Join(globalDir, "sync", "models", "ggml-base.bin"))
	if err != nil || !bytes.Equal(saved, content) {
		t.Fatalf("the downloaded file differs: %d bytes, %v", len(saved), err)
	}
	// Without a checksum, and without a Content-Length, into the vault scope.
	vault, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.manager.SetActiveVault(vault)
	request := download("/chunked.bin", "cache/chunked.bin", "")
	request.Scope = ScopeVault
	if _, done = downloadEvents(t, f.post(t, "download", session.Token, request)); done.Type != "done" || done.SHA256 != sha(content) {
		t.Fatalf("chunked download: %+v", done)
	}
	if got := tree(t, filepath.Join(vault, vaultConfigDir, vaultPluginsDir)); !slices.Equal(got, []string{"sync/cache/chunked.bin"}) {
		t.Fatalf("vault data after the download: %v", got)
	}

	// A wrong checksum fails and leaves nothing, not even over an existing file.
	_, failed := downloadEvents(t, f.post(t, "download", session.Token, download("/model.bin", "models/tampered.bin", sha([]byte("other")))))
	if failed.Type != "error" || failed.Code != string(ErrDataChecksum) {
		t.Fatalf("a mismatched download ended with %+v", failed)
	}
	_, failed = downloadEvents(t, f.post(t, "download", session.Token, download("/chunked.bin", "models/ggml-base.bin", sha([]byte("other")))))
	if failed.Type != "error" || failed.Code != string(ErrDataChecksum) {
		t.Fatalf("a mismatched overwrite ended with %+v", failed)
	}
	if kept, _ := os.ReadFile(filepath.Join(globalDir, "sync", "models", "ggml-base.bin")); !bytes.Equal(kept, content) {
		t.Fatal("a failed download replaced the existing file")
	}
	// An error page is never saved as the file.
	if got := f.post(t, "download", session.Token, download("/missing", "models/missing.bin", "")); got.Code != http.StatusBadGateway || netCode(t, got) != "http_status" {
		t.Fatalf("a 404 download answered %d %s", got.Code, got.Body.String())
	}

	// Refused before anything is requested: paths outside the folder, a bad
	// checksum, and plugins missing either permission.
	before := hits.Load()
	for _, bad := range []string{"../escape.bin", "/tmp/escape.bin", `..\escape.bin`, "a\x00b", "", ManifestName} {
		if got := f.post(t, "download", session.Token, download("/model.bin", bad, "")); got.Code != http.StatusBadRequest || netCode(t, got) != "invalid_path" {
			t.Fatalf("download to %q answered %d %s", bad, got.Code, got.Body.String())
		}
	}
	if got := f.post(t, "download", session.Token, download("/model.bin", "a.bin", "abc")); got.Code != http.StatusBadRequest {
		t.Fatalf("a malformed checksum answered %d", got.Code)
	}
	for name, token := range map[string]string{"network only": f.online.Token, "storage only": f.offline.Token} {
		if got := f.post(t, "download", token, download("/model.bin", "a.bin", "")); got.Code != http.StatusForbidden {
			t.Fatalf("%s: download answered %d", name, got.Code)
		}
	}
	if got := f.post(t, "download", "", download("/model.bin", "a.bin", "")); got.Code != http.StatusUnauthorized {
		t.Fatalf("download without a session answered %d", got.Code)
	}
	if hits.Load() != before {
		t.Fatal("a refused download still reached the server")
	}

	// The quota holds: by the announced size up front, and byte by byte without one.
	f.manager.Data().SetQuota(DataQuota{MaxVaultBytes: 1 << 20, MaxGlobalBytes: 22 << 20, MaxFileCount: 100, MaxPathDepth: 16})
	if got := f.post(t, "download", session.Token, download("/model.bin", "models/second.bin", "")); got.Code != http.StatusOK {
		t.Fatalf("download: %d", got.Code)
	} else if _, failed = downloadEvents(t, got); failed.Type != "error" || failed.Code != string(ErrDataQuota) {
		t.Fatalf("a download past the quota ended with %+v", failed)
	}
	request = download("/model.bin", "big.bin", "")
	request.Scope = ScopeVault
	if got := f.post(t, "download", session.Token, request); got.Code != http.StatusRequestEntityTooLarge || netCode(t, got) != string(ErrDataQuota) {
		t.Fatalf("an announced oversize answered %d %s", got.Code, got.Body.String())
	}

	// Unloading the plugin, and an abort, end a download in flight and clean up.
	// The quota is lifted first: the 2 MiB the server sends before it stalls
	// would otherwise fill the storage whenever they all arrive before the end.
	f.manager.Data().SetQuota(DataQuota{MaxVaultBytes: 1 << 20, MaxGlobalBytes: 64 << 20, MaxFileCount: 100, MaxPathDepth: 16})
	for _, end := range []string{"abort", "revoke"} {
		answer := make(chan *httptest.ResponseRecorder, 1)
		request = download("/stall.bin", "models/partial.bin", "")
		request.RequestID = "d-" + end
		// Both ends are in flight before the download is ended: the server
		// has sent its first bytes and the proxy has begun its own answer.
		// Ending it any earlier is a refused request, not a cut download.
		started := make(chan struct{})
		go func() { answer <- f.post(t, "download", session.Token, request, started) }()
		for _, begun := range []chan struct{}{stalled, started} {
			select {
			case <-begun:
			case <-time.After(30 * time.Second):
				t.Fatal("the download never started")
			}
		}
		if end == "abort" {
			f.proxy.Cancel(session, request.RequestID)
		} else {
			f.manager.Sessions().RevokePlugin("sync")
		}
		var got *httptest.ResponseRecorder
		select {
		case got = <-answer:
		case <-time.After(30 * time.Second):
			t.Fatal("the download did not end")
		}
		want := map[string]string{"abort": "aborted", "revoke": "revoked"}[end]
		if _, failed = downloadEvents(t, got); failed.Type != "error" || failed.Code != want {
			t.Fatalf("%s: the download ended with %+v", end, failed)
		}
	}
	if got := tree(t, globalDir); !slices.Equal(got, []string{"sync/models/ggml-base.bin"}) {
		t.Fatalf("global data after failed downloads: %v", got)
	}
	noTempFiles(t, globalDir, vault)
	if limiter := f.proxy.limiter("sync"); limiter.running != 0 {
		t.Fatalf("finished downloads still hold %d slots", limiter.running)
	}
}

func TestNetMultipartStreamsFromPluginData(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	session := syncSession(t, f)
	content := pattern(20<<20 + 99)
	if _, err := f.manager.Data().Write(t.Context(), session, ScopeGlobal, "backups/vault.zip", bytes.NewReader(content), "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.manager.Data().Write(t.Context(), f.offline, ScopeGlobal, "private.bin", strings.NewReader("offline only"), "", nil); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		reader, err := r.MultipartReader()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		parts := []string{fmt.Sprintf("length=%d", r.ContentLength)}
		for {
			part, err := reader.NextPart()
			if err != nil {
				break
			}
			hash := sha256.New()
			size, _ := io.Copy(hash, part)
			parts = append(parts, fmt.Sprintf("%s|%s|%s|%d|%x", part.FormName(), part.FileName(), part.Header.Get("Content-Type"), size, hash.Sum(nil)))
		}
		_, _ = io.WriteString(w, strings.Join(parts, "\n"))
	}))
	defer upstream.Close()
	// The file is far larger than what a request may hold in memory.
	f.proxy.limits.MaxUploadBytes = 1 << 20
	response, err := f.proxy.Request(t.Context(), session, NetRequest{URL: upstream.URL, Method: "POST", Multipart: []MultipartPart{
		{FieldName: "metadata", ContentType: "application/json", TextValue: `{"name":"vault.zip"}`},
		{FieldName: "file", DataPath: "backups/vault.zip", ContentType: "application/zip"},
		{FieldName: "note", TextValue: "ތާނަ"},
		{FieldName: "again", DataPath: "backups/vault.zip", Filename: "copy.zip"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(response.BodyText, "\n")
	want := []string{
		fmt.Sprintf("metadata||application/json|20|%x", sha256.Sum256([]byte(`{"name":"vault.zip"}`))),
		fmt.Sprintf("file|vault.zip|application/zip|%d|%s", len(content), sha(content)),
		fmt.Sprintf("note|||8|%x", sha256.Sum256([]byte("ތާނަ"))),
		fmt.Sprintf("again|copy.zip|application/octet-stream|%d|%s", len(content), sha(content)),
	}
	if len(lines) != 5 || !slices.Equal(lines[1:], want) {
		t.Fatalf("multipart from data:\n%s", response.BodyText)
	}
	// The size was known up front, so the server got a Content-Length.
	if length, _ := strconv.ParseInt(strings.TrimPrefix(lines[0], "length="), 10, 64); length < int64(2*len(content)) {
		t.Fatalf("the upload had no Content-Length: %s", lines[0])
	}

	// Another plugin's file, a path outside the folder and a missing permission are refused before sending.
	before := hits.Load()
	for name, part := range map[string]MultipartPart{
		"another plugin's file": {FieldName: "file", DataPath: "private.bin"},
		"a relative escape":     {FieldName: "file", DataPath: "../offline/private.bin"},
		"an absolute path":      {FieldName: "file", DataPath: "/etc/hosts"},
		"a Windows path":        {FieldName: "file", DataPath: `..\offline\private.bin`},
		"an unknown scope":      {FieldName: "file", DataPath: "backups/vault.zip", DataScope: "host"},
		"two sources":           {FieldName: "file", DataPath: "backups/vault.zip", TextValue: "x"},
		"a folder":              {FieldName: "file", DataPath: "backups"},
	} {
		_, err := f.proxy.Request(t.Context(), session, NetRequest{URL: upstream.URL, Method: "POST", Multipart: []MultipartPart{part}})
		var refused *netError
		if !errors.As(err, &refused) || refused.status != http.StatusBadRequest && refused.status != http.StatusNotFound {
			t.Fatalf("%s: %v", name, err)
		}
	}
	got := f.post(t, "request", f.online.Token, NetRequest{URL: upstream.URL, Method: "POST",
		Multipart: []MultipartPart{{FieldName: "file", DataPath: "backups/vault.zip"}}})
	if got.Code != http.StatusForbidden {
		t.Fatalf("a plugin without the storage permission uploaded data: %d", got.Code)
	}
	if hits.Load() != before {
		t.Fatal("a refused upload still reached the server")
	}
	if limiter := f.proxy.limiter("sync"); limiter.running != 0 {
		t.Fatalf("refused uploads still hold %d slots", limiter.running)
	}
}
