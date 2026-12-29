package plugins

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"edzet/internal/model"
)

// OAuth 2.0 sign-in for plugins, with PKCE. A plugin never binds a port or
// defines a route: Go owns the one-request loopback listener and the edzet://
// callback, and opens the sign-in page in the system browser.

const (
	oauthTimeout      = 5 * time.Minute
	oauthCallbackPath = "/oauth/callback"
	// OAuthScheme is Edzet's default URL scheme.
	OAuthScheme = "edzet"
	// OAuthBloodScheme is the URL scheme used by side-by-side Edzet Blood builds.
	OAuthBloodScheme = "edzet-blood"
	// OAuthElectronScheme is the URL scheme used by side-by-side Edzet Electron builds.
	OAuthElectronScheme = "edzet-electron"
	// OAuthSchemeEnv selects the active OAuth deep-link scheme ("edzet", "edzet-blood", or "edzet-electron").
	OAuthSchemeEnv = "EDZET_OAUTH_SCHEME"
	// Opening the browser is capped at 3 times in 10 seconds per plugin.
	externalOpenLimit  = 3
	externalOpenWindow = 10 * time.Second
	maxTokenResponse   = 1 << 20
)

func oauthSchemeFromEnv() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(OAuthSchemeEnv))) {
	case OAuthBloodScheme:
		return OAuthBloodScheme
	case OAuthElectronScheme:
		return OAuthElectronScheme
	default:
		return OAuthScheme
	}
}

func isAllowedOAuthScheme(scheme string) bool {
	return strings.EqualFold(scheme, OAuthScheme) ||
		strings.EqualFold(scheme, OAuthBloodScheme) ||
		strings.EqualFold(scheme, OAuthElectronScheme)
}

// OAuthRequest is what a plugin passes to api.oauth.authorize.
type OAuthRequest struct {
	// AuthURL is the provider's authorization endpoint. It must be https.
	AuthURL string `json:"authUrl"`
	// TokenURL, if set, makes Go exchange the code for tokens.
	TokenURL string   `json:"tokenUrl,omitempty"`
	ClientID string   `json:"clientId"`
	Scopes   []string `json:"scopes,omitempty"`
	// Redirect is "loopback" (the default) or "edzet".
	Redirect    string            `json:"redirect,omitempty"`
	ExtraParams map[string]string `json:"extraParams,omitempty"`
}

// OAuthResult is the outcome of a sign-in. Token holds the provider's token
// response when TokenURL was given; otherwise the plugin exchanges Code
// itself with CodeVerifier and RedirectURI.
type OAuthResult struct {
	Code         string         `json:"code,omitempty"`
	State        string         `json:"state"`
	CodeVerifier string         `json:"codeVerifier,omitempty"`
	RedirectURI  string         `json:"redirectUri"`
	Token        map[string]any `json:"token,omitempty"`
}

type oauthCallback struct {
	code string
	err  error
}

type pendingAuth struct {
	pluginID string
	result   chan oauthCallback
}

// OAuthManager runs sign-ins and opens external links for plugins.
type OAuthManager struct {
	// open shows a URL in the system browser. Nil means there is no desktop.
	open func(string) error
	// client makes the token exchange.
	client  func() *http.Client
	timeout time.Duration
	now     func() time.Time
	// allowInsecure lets tests use http endpoints on this machine.
	allowInsecure bool

	mu      sync.Mutex
	pending map[string]*pendingAuth
	active  map[string]bool
	opened  map[string][]time.Time
}

// NewOAuthManager takes the client for token exchanges. The browser opener
// is set later, once the desktop app exists.
func NewOAuthManager(client func() *http.Client) *OAuthManager {
	return &OAuthManager{client: client, timeout: oauthTimeout, now: time.Now,
		pending: map[string]*pendingAuth{}, active: map[string]bool{}, opened: map[string][]time.Time{}}
}

// ActiveScheme returns the active deep-link URL scheme ("edzet" or
// "edzet-electron"), configured via EDZET_OAUTH_SCHEME.
func (o *OAuthManager) ActiveScheme() string {
	return oauthSchemeFromEnv()
}

// SetBrowser sets how a URL is shown in the system browser.
func (o *OAuthManager) SetBrowser(open func(string) error) {
	o.mu.Lock()
	o.open = open
	o.mu.Unlock()
}

func oauthFailed(code model.ErrorCode, message string) error {
	return &model.Error{Code: code, Message: message}
}

// PKCE holds one S256 verifier and its challenge (RFC 7636).
type PKCE struct {
	Verifier  string
	Challenge string
}

// NewPKCE makes a 32-byte random verifier and its SHA-256 challenge.
func NewPKCE() (PKCE, error) {
	verifier, err := randomURLToken(32)
	if err != nil {
		return PKCE{}, err
	}
	return PKCE{Verifier: verifier, Challenge: pkceChallenge(verifier)}, nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func randomURLToken(size int) (string, error) {
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// browserURL accepts only an http or https URL for the system browser.
func browserURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" {
		return nil, invalid("the link is not a valid web address")
	}
	if scheme := strings.ToLower(parsed.Scheme); scheme != "http" && scheme != "https" {
		return nil, invalid("only http: and https: links can be opened")
	}
	if len(raw) > 8192 || strings.ContainsAny(raw, "\r\n\x00") {
		return nil, invalid("the link is not a valid web address")
	}
	return parsed, nil
}

// OpenExternal shows an http or https link in the system browser for a plugin.
func (o *OAuthManager) OpenExternal(pluginID, raw string) error {
	parsed, err := browserURL(raw)
	if err != nil {
		return err
	}
	return o.show(pluginID, parsed.String())
}

func (o *OAuthManager) show(pluginID, target string) error {
	o.mu.Lock()
	open := o.open
	now := o.now()
	recent := o.opened[pluginID][:0]
	for _, at := range o.opened[pluginID] {
		if now.Sub(at) < externalOpenWindow {
			recent = append(recent, at)
		}
	}
	limited := len(recent) >= externalOpenLimit
	if !limited && open != nil {
		recent = append(recent, now)
	}
	o.opened[pluginID] = recent
	o.mu.Unlock()
	if open == nil {
		return oauthFailed(model.ErrUnavailable, "links open only from the Edzet desktop app")
	}
	if limited {
		return oauthFailed(model.ErrUnavailable, "this plugin is opening links too fast; try again shortly")
	}
	if err := open(target); err != nil {
		return oauthFailed(model.ErrUnavailable, "the link could not be opened in the browser")
	}
	return nil
}

func (o *OAuthManager) endpoint(raw, what string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
		return nil, invalid("%s is not a valid URL", what)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "https" && !(o.allowInsecure && scheme == "http" && loopbackHost(parsed.Hostname())) {
		return nil, invalid("%s must be an https: URL", what)
	}
	return parsed, nil
}

// Authorize runs one sign-in for a plugin and waits for the provider's
// answer, for at most five minutes or until ctx ends.
func (o *OAuthManager) Authorize(ctx context.Context, pluginID string, request OAuthRequest) (OAuthResult, error) {
	if !ValidID(pluginID) {
		return OAuthResult{}, invalid("plugin id is not valid")
	}
	authURL, err := o.endpoint(request.AuthURL, "authUrl")
	if err != nil {
		return OAuthResult{}, err
	}
	if request.TokenURL != "" {
		if _, err := o.endpoint(request.TokenURL, "tokenUrl"); err != nil {
			return OAuthResult{}, err
		}
	}
	clientID := strings.TrimSpace(request.ClientID)
	if clientID == "" || len(clientID) > 512 {
		return OAuthResult{}, invalid("clientId is required")
	}
	scheme := o.ActiveScheme()
	redirect := strings.ToLower(strings.TrimSpace(request.Redirect))
	if redirect == "" {
		redirect = "loopback"
	}
	if redirect != "loopback" && redirect != OAuthScheme && redirect != scheme {
		return OAuthResult{}, invalid(`redirect must be "loopback" or "edzet"`)
	}
	state, err := randomURLToken(32)
	if err != nil {
		return OAuthResult{}, oauthFailed(model.ErrUnavailable, "sign-in could not be started")
	}
	pkce, err := NewPKCE()
	if err != nil {
		return OAuthResult{}, oauthFailed(model.ErrUnavailable, "sign-in could not be started")
	}

	o.mu.Lock()
	if o.active[pluginID] {
		o.mu.Unlock()
		return OAuthResult{}, oauthFailed(model.ErrConflict, "this plugin already has a sign-in in progress")
	}
	o.active[pluginID] = true
	o.mu.Unlock()
	defer func() {
		o.mu.Lock()
		delete(o.active, pluginID)
		o.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()
	result := make(chan oauthCallback, 1)
	redirectURI := scheme + "://oauth/" + pluginID
	if redirect == "loopback" {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return OAuthResult{}, oauthFailed(model.ErrUnavailable, "sign-in could not be started")
		}
		redirectURI = fmt.Sprintf("http://127.0.0.1:%d%s", listener.Addr().(*net.TCPAddr).Port, oauthCallbackPath)
		stop := serveOAuthCallback(listener, state, result)
		defer stop()
	} else {
		o.mu.Lock()
		o.pending[state] = &pendingAuth{pluginID: pluginID, result: result}
		o.mu.Unlock()
		defer func() {
			o.mu.Lock()
			delete(o.pending, state)
			o.mu.Unlock()
		}()
	}

	query := authURL.Query()
	for name, value := range request.ExtraParams {
		query.Set(name, value)
	}
	query.Set("response_type", "code")
	query.Set("client_id", clientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("state", state)
	query.Set("code_challenge", pkce.Challenge)
	query.Set("code_challenge_method", "S256")
	if len(request.Scopes) > 0 {
		query.Set("scope", strings.Join(request.Scopes, " "))
	}
	authURL.RawQuery = query.Encode()
	if err := o.show(pluginID, authURL.String()); err != nil {
		return OAuthResult{}, err
	}

	var callback oauthCallback
	select {
	case callback = <-result:
	case <-ctx.Done():
		if ctx.Err() == context.DeadlineExceeded {
			return OAuthResult{}, oauthFailed(model.ErrUnavailable, "sign-in timed out")
		}
		return OAuthResult{}, oauthFailed(model.ErrUnavailable, "sign-in was cancelled")
	}
	if callback.err != nil {
		return OAuthResult{}, callback.err
	}
	outcome := OAuthResult{State: state, RedirectURI: redirectURI}
	if request.TokenURL == "" {
		outcome.Code, outcome.CodeVerifier = callback.code, pkce.Verifier
		return outcome, nil
	}
	token, err := o.exchange(ctx, request.TokenURL, url.Values{
		"grant_type": {"authorization_code"}, "code": {callback.code}, "redirect_uri": {redirectURI},
		"client_id": {clientID}, "code_verifier": {pkce.Verifier}})
	if err != nil {
		return OAuthResult{}, err
	}
	outcome.Token = token
	return outcome, nil
}

// readCallback checks the state of a provider's redirect and takes its code.
func readCallback(query url.Values, state string) oauthCallback {
	if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(state)) != 1 {
		return oauthCallback{err: oauthFailed(model.ErrUnauthorized, "sign-in answer did not match this request")}
	}
	if denied := query.Get("error"); denied != "" {
		if len(denied) > 80 || !plainText(denied, 80) {
			denied = "access_denied"
		}
		return oauthCallback{err: oauthFailed(model.ErrUnauthorized, "sign-in was refused: "+denied)}
	}
	code := query.Get("code")
	if code == "" || len(code) > 4096 {
		return oauthCallback{err: oauthFailed(model.ErrUnauthorized, "sign-in answer held no code")}
	}
	return oauthCallback{code: code}
}

const oauthPage = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Edzet</title></head>` +
	`<body style="font-family:system-ui,sans-serif;text-align:center;margin-top:20vh"><h1>%s</h1><p>%s</p></body></html>`

// serveOAuthCallback answers exactly one GET /oauth/callback, sends what it
// carried to result, and closes the listener at once. stop ends it early.
func serveOAuthCallback(listener net.Listener, state string, result chan<- oauthCallback) (stop func()) {
	var once sync.Once
	served := make(chan struct{})
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second}
	server.SetKeepAlivesEnabled(false)
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != oauthCallbackPath {
			http.NotFound(w, r)
			return
		}
		first := false
		once.Do(func() { first = true })
		if !first {
			http.Error(w, "this sign-in was already answered", http.StatusGone)
			return
		}
		callback := readCallback(r.URL.Query(), state)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		w.Header().Set("Connection", "close")
		if callback.err != nil {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, oauthPage, "Sign-in failed", "Return to Edzet and try again.")
		} else {
			fmt.Fprintf(w, oauthPage, "Signed in", "Return to Edzet. You can close this tab.")
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		result <- callback
		close(served)
	})
	go func() { _ = server.Serve(listener) }()
	var closing sync.Once
	stopped := make(chan struct{})
	stop = func() {
		closing.Do(func() {
			close(stopped)
			// The socket stops accepting first. Shutdown then lets the one answer finish.
			_ = listener.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = server.Shutdown(ctx)
			cancel()
			_ = server.Close()
		})
	}
	go func() {
		select {
		case <-served:
			stop()
		case <-stopped:
		}
	}()
	return stop
}

// HandleCallback routes an edzet://oauth/<pluginId>?code=...&state=... (or
// edzet-electron://oauth/<pluginId>?...) URL to the sign-in that waits for it.
// Each state is answered once.
func (o *OAuthManager) HandleCallback(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || !isAllowedOAuthScheme(parsed.Scheme) || !strings.EqualFold(parsed.Host, "oauth") {
		return invalid("not an Edzet sign-in link")
	}
	pluginID, _, _ := strings.Cut(strings.Trim(parsed.Path, "/"), "/")
	query := parsed.Query()
	state := query.Get("state")
	o.mu.Lock()
	waiting := o.pending[state]
	if waiting != nil && waiting.pluginID == pluginID {
		delete(o.pending, state)
	} else {
		waiting = nil
	}
	o.mu.Unlock()
	if waiting == nil {
		return oauthFailed(model.ErrNotFound, "no sign-in is waiting for this link")
	}
	waiting.result <- readCallback(query, state)
	return nil
}

// HandleURL routes any edzet:// or edzet-electron:// URL the operating system
// hands to Edzet. Only sign-in links are known; everything else is refused.
func (o *OAuthManager) HandleURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || !isAllowedOAuthScheme(parsed.Scheme) {
		return invalid("not an Edzet link")
	}
	if strings.EqualFold(parsed.Host, "oauth") {
		return o.HandleCallback(raw)
	}
	return invalid("this Edzet link is not supported")
}

func (o *OAuthManager) exchange(ctx context.Context, tokenURL string, form url.Values) (map[string]any, error) {
	failed := oauthFailed(model.ErrUnavailable, "the sign-in code could not be exchanged for a token")
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, failed
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	client := http.DefaultClient
	if o.client != nil {
		client = o.client()
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, failed
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxTokenResponse))
	if err != nil {
		return nil, failed
	}
	var token map[string]any
	if json.Unmarshal(data, &token) != nil {
		return nil, failed
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		if reason, _ := token["error"].(string); reason != "" && plainText(reason, 80) {
			return nil, oauthFailed(model.ErrUnauthorized, "the provider refused the sign-in code: "+reason)
		}
		return nil, failed
	}
	return token, nil
}
