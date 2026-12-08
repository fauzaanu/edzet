package plugins

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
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
func (f netFixture) post(t *testing.T, action, token string, body any) *httptest.ResponseRecorder {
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
	f.handler.ServeHTTP(recorder, request)
	return recorder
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
