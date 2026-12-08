package plugins

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

// Plugins make outbound web requests through Go, so they are free of the
// webview's CORS rules, and Go can cap them. Every request names the calling
// plugin by its session token alone and needs the "network" permission.
// Nothing here listens for inbound traffic.

const (
	// IOPrefix is where the webview reaches the plugin I/O endpoints.
	IOPrefix = "/edzet-plugin-io/"
	// SessionHeader carries the session token of the calling plugin instance.
	SessionHeader = "X-Edzet-Plugin-Session"
	// NetworkPermission is the manifest permission every endpoint here needs.
	NetworkPermission = "network"

	netPrefix       = IOPrefix + "net/"
	maxWSFrameBytes = 4 << 20
	maxNetTimeout   = 30 * time.Minute
)

// NetLimits caps what one plugin may do on the network.
type NetLimits struct {
	// RequestsPerMinute refills the token bucket; Burst is its size.
	RequestsPerMinute int
	Burst             int
	// MaxConcurrent caps in-flight requests and streams.
	MaxConcurrent int
	// MaxInMemoryBody caps the response of a buffered request.
	MaxInMemoryBody int64
	// MaxStreamBytes caps one streamed response.
	MaxStreamBytes int64
	// MaxUploadBytes caps one request body.
	MaxUploadBytes int64
	ConnectTimeout time.Duration
	// IdleTimeout ends a request that received nothing for this long.
	IdleTimeout   time.Duration
	MaxRedirects  int
	MaxWebSockets int
}

// DefaultNetLimits is generous enough for LLM calls, sync and polling.
func DefaultNetLimits() NetLimits {
	return NetLimits{RequestsPerMinute: 120, Burst: 30, MaxConcurrent: 6, MaxInMemoryBody: 32 << 20,
		MaxStreamBytes: 2 << 30, MaxUploadBytes: 32 << 20, ConnectTimeout: 15 * time.Second,
		IdleTimeout: 60 * time.Second, MaxRedirects: 10, MaxWebSockets: 4}
}

// NetRequest is one outbound HTTP request of a plugin.
type NetRequest struct {
	// RequestID lets the plugin cancel the request while it runs.
	RequestID       string            `json:"requestId,omitempty"`
	URL             string            `json:"url"`
	Method          string            `json:"method,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	BodyBase64      string            `json:"bodyBase64,omitempty"`
	BodyText        string            `json:"bodyText,omitempty"`
	Multipart       []MultipartPart   `json:"multipart,omitempty"`
	TimeoutMs       int               `json:"timeoutMs,omitempty"`
	FollowRedirects *bool             `json:"followRedirects,omitempty"`
	// ResponseType is "text" (the default) or "bytes".
	ResponseType string `json:"responseType,omitempty"`
}

// MultipartPart is one field of a multipart/form-data body: text, or a file
// given as base64.
type MultipartPart struct {
	FieldName   string `json:"fieldName"`
	Filename    string `json:"filename,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	TextValue   string `json:"textValue,omitempty"`
	DataBase64  string `json:"dataBase64,omitempty"`
}

// NetResponse is the buffered answer to a NetRequest.
type NetResponse struct {
	Status     int               `json:"status"`
	StatusText string            `json:"statusText"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers"`
	BodyText   string            `json:"bodyText,omitempty"`
	BodyBase64 string            `json:"bodyBase64,omitempty"`
}

// netError is a refusal with the HTTP status the webview receives.
type netError struct {
	status  int
	code    string
	message string
}

func (e *netError) Error() string { return e.message }

func netRefused(status int, code, message string) *netError {
	return &netError{status: status, code: code, message: message}
}

// NetLimiter is the token bucket and the concurrency cap of one plugin.
type NetLimiter struct {
	mu      sync.Mutex
	tokens  float64
	last    time.Time
	limits  NetLimits
	now     func() time.Time
	running int
	sockets int
}

func newNetLimiter(limits NetLimits, now func() time.Time) *NetLimiter {
	return &NetLimiter{tokens: float64(limits.Burst), last: now(), limits: limits, now: now}
}

// Allow takes one token. It reports false when the plugin is over its rate.
func (l *NetLimiter) Allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.tokens = min(float64(l.limits.Burst), l.tokens+now.Sub(l.last).Minutes()*float64(l.limits.RequestsPerMinute))
	l.last = now
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}

// Acquire takes a slot for an in-flight request, or reports false when the
// plugin already runs as many as it may.
func (l *NetLimiter) Acquire() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running >= l.limits.MaxConcurrent {
		return false
	}
	l.running++
	return true
}

func (l *NetLimiter) Release() {
	l.mu.Lock()
	l.running--
	l.mu.Unlock()
}

func (l *NetLimiter) acquireSocket() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sockets >= l.limits.MaxWebSockets {
		return false
	}
	l.sockets++
	return true
}

func (l *NetLimiter) releaseSocket() {
	l.mu.Lock()
	l.sockets--
	l.mu.Unlock()
}

type relaySocket struct {
	pluginID string
	conn     *websocket.Conn
	cancel   context.CancelFunc
	// closing is the close the plugin requested, guarded by NetProxy.mu.
	closing *websocket.CloseError
}

// NetProxy relays the outbound HTTP, SSE and WebSocket traffic of plugins.
type NetProxy struct {
	sessions *SessionManager
	limits   NetLimits
	now      func() time.Time

	mu           sync.Mutex
	limiters     map[string]*NetLimiter
	blockedPorts map[int]bool
	requests     map[string]context.CancelFunc
	sockets      map[string]*relaySocket

	transport *http.Transport
}

// NewNetProxy builds a proxy that resolves callers through sessions.
func NewNetProxy(sessions *SessionManager, limits NetLimits) *NetProxy {
	p := &NetProxy{sessions: sessions, limits: limits, now: time.Now, limiters: map[string]*NetLimiter{},
		blockedPorts: map[int]bool{}, requests: map[string]context.CancelFunc{}, sockets: map[string]*relaySocket{}}
	dialer := &net.Dialer{Timeout: limits.ConnectTimeout, KeepAlive: 30 * time.Second, Control: p.guardDial}
	p.transport = &http.Transport{
		// No proxy: the dial guard must see the address that is really reached.
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   limits.ConnectTimeout,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       60 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	return p
}

// BlockLoopbackPort refuses every request to a port on this machine. Edzet
// blocks its own MCP port this way, so a plugin cannot reach the MCP server.
func (p *NetProxy) BlockLoopbackPort(port int) {
	if port <= 0 {
		return
	}
	p.mu.Lock()
	p.blockedPorts[port] = true
	p.mu.Unlock()
}

// BlockLoopbackURL blocks the port of a loopback URL such as the MCP endpoint.
func (p *NetProxy) BlockLoopbackURL(raw string) {
	if parsed, err := url.Parse(raw); err == nil {
		if port, err := strconv.Atoi(parsed.Port()); err == nil {
			p.BlockLoopbackPort(port)
		}
	}
}

func (p *NetProxy) limiter(pluginID string) *NetLimiter {
	p.mu.Lock()
	defer p.mu.Unlock()
	limiter := p.limiters[pluginID]
	if limiter == nil {
		limiter = newNetLimiter(p.limits, p.now)
		p.limiters[pluginID] = limiter
	}
	return limiter
}

// guardDial runs for every connection, after DNS, so a hostname cannot
// resolve its way around the rules.
func (p *NetProxy) guardDial(_, address string, _ syscall.RawConn) error {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return errors.New("address is not allowed")
	}
	ip := net.ParseIP(host)
	port, _ := strconv.Atoi(portText)
	if ip == nil {
		return errors.New("address is not allowed")
	}
	return p.checkAddress(ip, port)
}

func (p *NetProxy) checkAddress(ip net.IP, port int) error {
	switch {
	case ip.IsUnspecified(), ip.IsMulticast(), ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast():
		// 169.254.0.0/16 holds the cloud metadata services.
		return errors.New("this address is not allowed for plugins")
	case ip.IsLoopback():
		p.mu.Lock()
		blocked := p.blockedPorts[port]
		p.mu.Unlock()
		if blocked {
			return errors.New("plugins cannot reach Edzet's own local services")
		}
	}
	return nil
}

func loopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// checkURL allows https and wss anywhere, and plain http and ws only to this
// machine (local model servers and the like). It never allows Edzet's own
// asset origin or a blocked local port.
func (p *NetProxy) checkURL(raw string, socket bool) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" {
		return nil, netRefused(http.StatusBadRequest, "invalid_url", "the URL is not valid")
	}
	if parsed.User != nil {
		return nil, netRefused(http.StatusBadRequest, "invalid_url", "put credentials in a header, not in the URL")
	}
	secure, plain := "https", "http"
	if socket {
		secure, plain = "wss", "ws"
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	switch strings.ToLower(parsed.Scheme) {
	case secure:
	case plain:
		if !loopbackHost(host) {
			return nil, netRefused(http.StatusForbidden, "blocked", plain+": is allowed only to this computer; use "+secure+":")
		}
	default:
		return nil, netRefused(http.StatusForbidden, "blocked", "only "+plain+": and "+secure+": URLs are allowed")
	}
	if host == "wails.localhost" || host == "wails" || strings.HasSuffix(host, ".wails.localhost") {
		return nil, netRefused(http.StatusForbidden, "blocked", "plugins cannot reach Edzet's own local services")
	}
	if ip := net.ParseIP(host); ip != nil || host == "localhost" {
		port := 0
		if text := parsed.Port(); text != "" {
			port, _ = strconv.Atoi(text)
		} else if scheme := strings.ToLower(parsed.Scheme); scheme == "https" || scheme == "wss" {
			port = 443
		} else {
			port = 80
		}
		if ip == nil {
			ip = net.IPv4(127, 0, 0, 1)
		}
		if err := p.checkAddress(ip, port); err != nil {
			return nil, netRefused(http.StatusForbidden, "blocked", err.Error())
		}
	}
	return parsed, nil
}

// forbiddenHeader lists request headers a plugin may not set: the ones the
// transport owns, and Edzet's own.
func forbiddenHeader(name string) bool {
	switch textproto.CanonicalMIMEHeaderKey(name) {
	case "Host", "Content-Length", "Connection", "Transfer-Encoding", "Upgrade", "Te", "Trailer",
		"Proxy-Authorization", "Proxy-Connection", "Keep-Alive":
		return true
	}
	return strings.HasPrefix(strings.ToLower(name), "x-edzet-")
}

func (p *NetProxy) client(follow bool) *http.Client {
	return &http.Client{Transport: p.transport, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if !follow {
			return http.ErrUseLastResponse
		}
		if len(via) > p.limits.MaxRedirects {
			return errors.New("too many redirects")
		}
		if _, err := p.checkURL(next.URL.String(), false); err != nil {
			return err
		}
		return nil
	}}
}

// HTTPClient returns a client that obeys the same address rules, for Edzet's
// own calls on a plugin's behalf such as an OAuth token exchange.
func (p *NetProxy) HTTPClient() *http.Client { return p.client(true) }

var allowedMethods = map[string]bool{http.MethodGet: true, http.MethodPost: true, http.MethodPut: true,
	http.MethodPatch: true, http.MethodDelete: true, http.MethodHead: true, http.MethodOptions: true}

func (p *NetProxy) build(ctx context.Context, request NetRequest) (*http.Request, bool, error) {
	parsed, err := p.checkURL(request.URL, false)
	if err != nil {
		return nil, false, err
	}
	method := strings.ToUpper(strings.TrimSpace(request.Method))
	if method == "" {
		method = http.MethodGet
	}
	if !allowedMethods[method] {
		return nil, false, netRefused(http.StatusBadRequest, "invalid_request", "the HTTP method is not supported")
	}
	var body []byte
	contentType := ""
	switch {
	case len(request.Multipart) > 0:
		var buffer bytes.Buffer
		writer := multipart.NewWriter(&buffer)
		for _, part := range request.Multipart {
			if strings.TrimSpace(part.FieldName) == "" {
				return nil, false, netRefused(http.StatusBadRequest, "invalid_request", "a multipart part needs a field name")
			}
			if part.Filename == "" && part.DataBase64 == "" && part.ContentType == "" {
				if err := writer.WriteField(part.FieldName, part.TextValue); err != nil {
					return nil, false, netRefused(http.StatusBadRequest, "invalid_request", "the multipart body could not be built")
				}
				continue
			}
			data := []byte(part.TextValue)
			if part.DataBase64 != "" {
				if data, err = base64.StdEncoding.DecodeString(part.DataBase64); err != nil {
					return nil, false, netRefused(http.StatusBadRequest, "invalid_request", "a multipart part is not valid base64")
				}
			}
			header := textproto.MIMEHeader{}
			disposition := `form-data; name="` + escapeQuotes(part.FieldName) + `"`
			if part.Filename != "" {
				disposition += `; filename="` + escapeQuotes(part.Filename) + `"`
			}
			header.Set("Content-Disposition", disposition)
			partType := part.ContentType
			if partType == "" {
				partType = "application/octet-stream"
			}
			header.Set("Content-Type", partType)
			target, err := writer.CreatePart(header)
			if err == nil {
				_, err = target.Write(data)
			}
			if err != nil {
				return nil, false, netRefused(http.StatusBadRequest, "invalid_request", "the multipart body could not be built")
			}
		}
		if err := writer.Close(); err != nil {
			return nil, false, netRefused(http.StatusBadRequest, "invalid_request", "the multipart body could not be built")
		}
		body, contentType = buffer.Bytes(), writer.FormDataContentType()
	case request.BodyBase64 != "":
		if body, err = base64.StdEncoding.DecodeString(request.BodyBase64); err != nil {
			return nil, false, netRefused(http.StatusBadRequest, "invalid_request", "the request body is not valid base64")
		}
	case request.BodyText != "":
		body = []byte(request.BodyText)
	}
	if int64(len(body)) > p.limits.MaxUploadBytes {
		return nil, false, netRefused(http.StatusRequestEntityTooLarge, "too_large", "the request body is too large")
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	outbound, err := http.NewRequestWithContext(ctx, method, parsed.String(), reader)
	if err != nil {
		return nil, false, netRefused(http.StatusBadRequest, "invalid_request", "the request could not be built")
	}
	for name, value := range request.Headers {
		if forbiddenHeader(name) || strings.ContainsAny(name+value, "\r\n") {
			continue
		}
		outbound.Header.Set(name, value)
	}
	if contentType != "" {
		outbound.Header.Set("Content-Type", contentType)
	}
	if outbound.Header.Get("User-Agent") == "" {
		outbound.Header.Set("User-Agent", "Edzet-Plugin")
	}
	follow := request.FollowRedirects == nil || *request.FollowRedirects
	return outbound, follow, nil
}

func escapeQuotes(value string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", "").Replace(value)
}

func flatHeaders(header http.Header) map[string]string {
	flat := make(map[string]string, len(header))
	for name, values := range header {
		flat[strings.ToLower(name)] = strings.Join(values, ", ")
	}
	return flat
}

// idleReader ends the request when nothing arrived for the idle timeout.
type idleReader struct {
	reader io.Reader
	timer  *time.Timer
	idle   time.Duration
}

func (r *idleReader) Read(buffer []byte) (int, error) {
	n, err := r.reader.Read(buffer)
	if n > 0 {
		r.timer.Reset(r.idle)
	}
	return n, err
}

// start checks the rate and the concurrency cap, registers the request for
// cancellation, and sends it. The caller must call the returned finish.
func (p *NetProxy) start(parent context.Context, session *PluginSession, request NetRequest) (*http.Response, io.Reader, func(), error) {
	limiter := p.limiter(session.PluginID)
	if !limiter.Allow() {
		return nil, nil, nil, netRefused(http.StatusTooManyRequests, "rate_limited", "this plugin is making requests too fast; try again shortly")
	}
	if !limiter.Acquire() {
		return nil, nil, nil, netRefused(http.StatusTooManyRequests, "too_many_concurrent", "this plugin has too many requests in flight")
	}
	ctx, cancel := context.WithCancel(parent)
	stopSession := context.AfterFunc(session.Ctx, cancel)
	idle := p.limits.IdleTimeout
	if request.TimeoutMs > 0 {
		overall := min(time.Duration(request.TimeoutMs)*time.Millisecond, maxNetTimeout)
		idle = max(idle, overall)
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, overall)
		previous := cancel
		cancel = func() { stop(); previous() }
	}
	timer := time.AfterFunc(idle, cancel)
	key := ""
	if request.RequestID != "" {
		key = session.PluginID + "\x00" + request.RequestID
		p.mu.Lock()
		p.requests[key] = cancel
		p.mu.Unlock()
	}
	finish := sync.OnceFunc(func() {
		timer.Stop()
		stopSession()
		cancel()
		if key != "" {
			p.mu.Lock()
			delete(p.requests, key)
			p.mu.Unlock()
		}
		limiter.Release()
	})
	outbound, follow, err := p.build(ctx, request)
	if err != nil {
		finish()
		return nil, nil, nil, err
	}
	response, err := p.client(follow).Do(outbound)
	if err != nil {
		finish()
		return nil, nil, nil, p.transportError(ctx, session, err)
	}
	timer.Reset(idle)
	done := func() {
		_ = response.Body.Close()
		finish()
	}
	return response, &idleReader{reader: response.Body, timer: timer, idle: idle}, done, nil
}

func (p *NetProxy) transportError(ctx context.Context, session *PluginSession, err error) *netError {
	var refused *netError
	switch {
	case errors.As(err, &refused):
		return refused
	case session.Ctx.Err() != nil:
		return netRefused(http.StatusUnauthorized, "revoked", "the plugin was unloaded")
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return netRefused(http.StatusGatewayTimeout, "timeout", "the request timed out")
	case ctx.Err() != nil:
		return netRefused(499, "aborted", "the request was cancelled")
	case strings.Contains(err.Error(), "not allowed for plugins"), strings.Contains(err.Error(), "Edzet's own local services"):
		return netRefused(http.StatusForbidden, "blocked", "plugins cannot reach this address")
	}
	// The message of a transport error holds no secrets: Go leaves headers and bodies out of it.
	message := err.Error()
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		message = wrapped.Err.Error()
	}
	if len(message) > 300 {
		message = message[:300]
	}
	return netRefused(http.StatusBadGateway, "network", "the request failed: "+message)
}

// Request runs one buffered request for the plugin of session.
func (p *NetProxy) Request(ctx context.Context, session *PluginSession, request NetRequest) (NetResponse, error) {
	response, body, done, err := p.start(ctx, session, request)
	if err != nil {
		return NetResponse{}, err
	}
	defer done()
	data, err := io.ReadAll(io.LimitReader(body, p.limits.MaxInMemoryBody+1))
	if err != nil {
		return NetResponse{}, p.transportError(response.Request.Context(), session, err)
	}
	if int64(len(data)) > p.limits.MaxInMemoryBody {
		return NetResponse{}, netRefused(http.StatusBadGateway, "too_large", "the response is too large to buffer; use api.net.stream")
	}
	result := NetResponse{Status: response.StatusCode, StatusText: http.StatusText(response.StatusCode),
		URL: response.Request.URL.String(), Headers: flatHeaders(response.Header)}
	if strings.EqualFold(request.ResponseType, "bytes") {
		result.BodyBase64 = base64.StdEncoding.EncodeToString(data)
	} else {
		result.BodyText = string(data)
	}
	return result, nil
}

// Cancel stops a running request or stream of the calling plugin.
func (p *NetProxy) Cancel(session *PluginSession, requestID string) {
	p.mu.Lock()
	cancel := p.requests[session.PluginID+"\x00"+requestID]
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Stream frames, so the webview can tell a finished stream from a cut one:
// one type byte ('d' for data, 'e' for the end), a 4-byte big-endian length,
// and the payload. The end frame carries {"ok":true} or {"error":"..."}.
func writeFrame(w io.Writer, kind byte, payload []byte) error {
	header := [5]byte{kind}
	binary.BigEndian.PutUint32(header[1:], uint32(len(payload)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func (p *NetProxy) stream(w http.ResponseWriter, r *http.Request, session *PluginSession, request NetRequest) {
	response, body, done, err := p.start(r.Context(), session, request)
	if err != nil {
		writeNetError(w, err)
		return
	}
	defer done()
	headers, _ := json.Marshal(flatHeaders(response.Header))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Edzet-Net-Status", strconv.Itoa(response.StatusCode))
	w.Header().Set("X-Edzet-Net-Url", response.Request.URL.String())
	w.Header().Set("X-Edzet-Net-Headers", base64.StdEncoding.EncodeToString(headers))
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	flush := func() {
		if flusher != nil {
			flusher.Flush()
		}
	}
	flush()
	end := func(failure string) {
		payload := []byte(`{"ok":true}`)
		if failure != "" {
			payload, _ = json.Marshal(map[string]string{"error": failure})
		}
		_ = writeFrame(w, 'e', payload)
		flush()
	}
	buffer := make([]byte, 32<<10)
	var total int64
	for {
		n, err := body.Read(buffer)
		if n > 0 {
			total += int64(n)
			if total > p.limits.MaxStreamBytes {
				end("the stream is larger than this plugin may receive")
				return
			}
			if writeFrame(w, 'd', buffer[:n]) != nil {
				return
			}
			flush()
		}
		if errors.Is(err, io.EOF) {
			end("")
			return
		}
		if err != nil {
			end(p.transportError(response.Request.Context(), session, err).message)
			return
		}
	}
}

func writeNetError(w http.ResponseWriter, err error) {
	var refused *netError
	if !errors.As(err, &refused) {
		refused = netRefused(http.StatusBadGateway, "network", "the request failed")
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Edzet-Net-Error", refused.code)
	w.WriteHeader(refused.status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": refused.message, "code": refused.code})
}

func writeNetJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}

// authorize resolves the calling plugin from the session header and checks
// the network permission.
func (p *NetProxy) authorize(r *http.Request) (*PluginSession, error) {
	session, err := p.sessions.Resolve(r.Header.Get(SessionHeader))
	if err != nil {
		return nil, netRefused(http.StatusUnauthorized, "unauthorized", "plugin session is not valid")
	}
	if !session.HasPermission(NetworkPermission) {
		return nil, netRefused(http.StatusForbidden, "forbidden",
			"plugin "+session.PluginID+` needs the "network" permission`)
	}
	return session, nil
}

func (p *NetProxy) decode(w http.ResponseWriter, r *http.Request, target any) bool {
	// Base64 makes the JSON about a third larger than the body it carries.
	limit := p.limits.MaxUploadBytes*4/3 + 1<<20
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		writeNetError(w, netRefused(http.StatusRequestEntityTooLarge, "too_large", "the request is too large"))
		return false
	}
	if err := json.Unmarshal(data, target); err != nil {
		writeNetError(w, netRefused(http.StatusBadRequest, "invalid_request", "the request is not valid JSON"))
		return false
	}
	return true
}

// Middleware serves /edzet-plugin-io/net/ and passes every other request on.
func (p *NetProxy) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, IOPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		action, ok := strings.CutPrefix(r.URL.Path, netPrefix)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeNetError(w, netRefused(http.StatusMethodNotAllowed, "invalid_request", "method not allowed"))
			return
		}
		session, err := p.authorize(r)
		if err != nil {
			writeNetError(w, err)
			return
		}
		switch action {
		case "request":
			var request NetRequest
			if !p.decode(w, r, &request) {
				return
			}
			response, err := p.Request(r.Context(), session, request)
			if err != nil {
				writeNetError(w, err)
				return
			}
			writeNetJSON(w, response)
		case "stream":
			var request NetRequest
			if !p.decode(w, r, &request) {
				return
			}
			p.stream(w, r, session, request)
		case "cancel":
			var body struct {
				RequestID string `json:"requestId"`
			}
			if !p.decode(w, r, &body) {
				return
			}
			p.Cancel(session, body.RequestID)
			writeNetJSON(w, map[string]bool{"ok": true})
		case "ws/open":
			var request SocketRequest
			if !p.decode(w, r, &request) {
				return
			}
			p.openSocket(w, r, session, request)
		case "ws/send":
			var message SocketMessage
			if !p.decode(w, r, &message) {
				return
			}
			if err := p.sendSocket(r.Context(), session, message); err != nil {
				writeNetError(w, err)
				return
			}
			writeNetJSON(w, map[string]bool{"ok": true})
		case "ws/close":
			var message SocketMessage
			if !p.decode(w, r, &message) {
				return
			}
			p.closeSocket(session, message)
			writeNetJSON(w, map[string]bool{"ok": true})
		default:
			http.NotFound(w, r)
		}
	})
}

// ---- WebSocket relay ----

// SocketRequest opens an outbound WebSocket. Unlike the browser's WebSocket,
// it can send request headers.
type SocketRequest struct {
	URL       string            `json:"url"`
	Protocols []string          `json:"protocols,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
}

// SocketMessage is one frame in either direction, and the close request.
type SocketMessage struct {
	// Type is "open", "message", "close" or "error" towards the webview.
	Type     string `json:"type,omitempty"`
	ID       string `json:"id,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Text     string `json:"text,omitempty"`
	Base64   string `json:"base64,omitempty"`
	Binary   bool   `json:"binary,omitempty"`
	Code     int    `json:"code,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Message  string `json:"message,omitempty"`
}

// openSocket dials the server and then streams its frames to the webview as
// JSON lines until either side closes.
func (p *NetProxy) openSocket(w http.ResponseWriter, r *http.Request, session *PluginSession, request SocketRequest) {
	if _, err := p.checkURL(request.URL, true); err != nil {
		writeNetError(w, err)
		return
	}
	limiter := p.limiter(session.PluginID)
	if !limiter.Allow() {
		writeNetError(w, netRefused(http.StatusTooManyRequests, "rate_limited", "this plugin is making requests too fast; try again shortly"))
		return
	}
	if !limiter.acquireSocket() {
		writeNetError(w, netRefused(http.StatusTooManyRequests, "too_many_concurrent", "this plugin has too many WebSockets open"))
		return
	}
	defer limiter.releaseSocket()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(session.Ctx, cancel)()

	header := http.Header{}
	for name, value := range request.Headers {
		if forbiddenHeader(name) || strings.HasPrefix(strings.ToLower(name), "sec-websocket-") ||
			strings.ContainsAny(name+value, "\r\n") {
			continue
		}
		header.Set(name, value)
	}
	dialCtx, stopDial := context.WithTimeout(ctx, p.limits.ConnectTimeout+p.limits.ConnectTimeout)
	conn, _, err := websocket.Dial(dialCtx, request.URL, &websocket.DialOptions{
		HTTPClient: p.client(false), HTTPHeader: header, Subprotocols: request.Protocols})
	stopDial()
	if err != nil {
		writeNetError(w, p.transportError(ctx, session, err))
		return
	}
	conn.SetReadLimit(maxWSFrameBytes)
	raw := make([]byte, 16)
	_, _ = rand.Read(raw)
	id := hex.EncodeToString(raw)
	p.mu.Lock()
	relay := &relaySocket{pluginID: session.PluginID, conn: conn, cancel: cancel}
	p.sockets[id] = relay
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.sockets, id)
		p.mu.Unlock()
		_ = conn.CloseNow()
	}()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	encoder := json.NewEncoder(w)
	send := func(message SocketMessage) bool {
		if encoder.Encode(message) != nil {
			return false
		}
		if flusher != nil {
			flusher.Flush()
		}
		return true
	}
	if !send(SocketMessage{Type: "open", ID: id, Protocol: conn.Subprotocol()}) {
		return
	}
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			var closed websocket.CloseError
			p.mu.Lock()
			local := relay.closing
			p.mu.Unlock()
			switch {
			case local != nil:
				// Closing the connection fails the pending read in several
				// ways; all of them are the close the plugin asked for.
				send(SocketMessage{Type: "close", Code: int(local.Code), Reason: local.Reason})
			case errors.As(err, &closed):
				send(SocketMessage{Type: "close", Code: int(closed.Code), Reason: closed.Reason})
			case ctx.Err() != nil:
				send(SocketMessage{Type: "close", Code: 1000})
			default:
				send(SocketMessage{Type: "error", Message: "the WebSocket connection was lost"})
			}
			return
		}
		message := SocketMessage{Type: "message"}
		if kind == websocket.MessageBinary {
			message.Binary, message.Base64 = true, base64.StdEncoding.EncodeToString(data)
		} else {
			message.Text = string(data)
		}
		if !send(message) {
			return
		}
	}
}

// socket returns a relay only to the plugin that opened it.
func (p *NetProxy) socket(session *PluginSession, id string) *relaySocket {
	p.mu.Lock()
	defer p.mu.Unlock()
	socket := p.sockets[id]
	if socket == nil || socket.pluginID != session.PluginID {
		return nil
	}
	return socket
}

func (p *NetProxy) sendSocket(ctx context.Context, session *PluginSession, message SocketMessage) error {
	socket := p.socket(session, message.ID)
	if socket == nil {
		return netRefused(http.StatusNotFound, "closed", "the WebSocket is closed")
	}
	kind, data := websocket.MessageText, []byte(message.Text)
	if message.Binary {
		decoded, err := base64.StdEncoding.DecodeString(message.Base64)
		if err != nil {
			return netRefused(http.StatusBadRequest, "invalid_request", "the frame is not valid base64")
		}
		kind, data = websocket.MessageBinary, decoded
	}
	if len(data) > maxWSFrameBytes {
		return netRefused(http.StatusRequestEntityTooLarge, "too_large", "the frame is larger than 4 MiB")
	}
	ctx, cancel := context.WithTimeout(ctx, p.limits.IdleTimeout)
	defer cancel()
	if err := socket.conn.Write(ctx, kind, data); err != nil {
		return netRefused(http.StatusBadGateway, "network", "the frame could not be sent")
	}
	return nil
}

func (p *NetProxy) closeSocket(session *PluginSession, message SocketMessage) {
	socket := p.socket(session, message.ID)
	if socket == nil {
		return
	}
	code := websocket.StatusNormalClosure
	if message.Code >= 3000 && message.Code <= 4999 {
		code = websocket.StatusCode(message.Code)
	}
	reason := message.Reason
	if len(reason) > 120 {
		reason = reason[:120]
	}
	// The reader must know the close is ours before the connection goes away.
	// The first request wins, as only its close frame reaches the server.
	p.mu.Lock()
	first := socket.closing == nil
	if first {
		socket.closing = &websocket.CloseError{Code: code, Reason: reason}
	}
	p.mu.Unlock()
	if !first {
		return
	}
	// Close waits for the peer's close frame, so it runs beside the reader,
	// and cancel ends the relay even if the peer never answers.
	go func() {
		_ = socket.conn.Close(code, reason)
		socket.cancel()
	}()
}
