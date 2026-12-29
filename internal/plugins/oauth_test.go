package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"edzet/internal/model"
)

func TestPKCE(t *testing.T) {
	// The example of RFC 7636, appendix B.
	if got := pkceChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"); got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("challenge: %s", got)
	}
	first, err := NewPKCE()
	if err != nil {
		t.Fatal(err)
	}
	second, _ := NewPKCE()
	sum := sha256.Sum256([]byte(first.Verifier))
	if len(first.Verifier) != 43 || first.Verifier == second.Verifier || first.Challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatalf("pkce: %+v", first)
	}
}

// browser records the URLs a manager opens and hands them to the test.
type browser struct {
	mu     sync.Mutex
	opened []string
	next   chan *url.URL
}

func newBrowser() *browser { return &browser{next: make(chan *url.URL, 8)} }

func (b *browser) open(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.opened = append(b.opened, raw)
	b.mu.Unlock()
	b.next <- parsed
	return nil
}

func (b *browser) wait(t *testing.T) *url.URL {
	t.Helper()
	select {
	case opened := <-b.next:
		return opened
	case <-time.After(5 * time.Second):
		t.Fatal("the browser was never opened")
		return nil
	}
}

type authOutcome struct {
	result OAuthResult
	err    error
}

func authorize(manager *OAuthManager, ctx context.Context, pluginID string, request OAuthRequest) chan authOutcome {
	done := make(chan authOutcome, 1)
	go func() {
		result, err := manager.Authorize(ctx, pluginID, request)
		done <- authOutcome{result, err}
	}()
	return done
}

func callback(t *testing.T, redirect, query string) (int, error) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get(redirect + "?" + query)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode, nil
}

func TestOAuthLoopbackServesOneCallbackAndCloses(t *testing.T) {
	manager := NewOAuthManager(nil)
	opened := newBrowser()
	manager.SetBrowser(opened.open)
	request := OAuthRequest{AuthURL: "https://auth.example/authorize?tenant=t1", ClientID: "client-1",
		Scopes: []string{"drive.file", "email"}, ExtraParams: map[string]string{"access_type": "offline", "state": "forged"}}

	done := authorize(manager, t.Context(), "alpha", request)
	authURL := opened.wait(t)
	query := authURL.Query()
	redirect := query.Get("redirect_uri")
	if authURL.Host != "auth.example" || query.Get("tenant") != "t1" || query.Get("response_type") != "code" ||
		query.Get("client_id") != "client-1" || query.Get("code_challenge_method") != "S256" || query.Get("scope") != "drive.file email" ||
		query.Get("access_type") != "offline" || query.Get("state") == "forged" || len(query.Get("state")) != 43 {
		t.Fatalf("authorization URL: %s", authURL)
	}
	parsed, err := url.Parse(redirect)
	if err != nil || parsed.Hostname() != "127.0.0.1" || parsed.Path != oauthCallbackPath || parsed.Scheme != "http" {
		t.Fatalf("redirect URI: %s", redirect)
	}

	// A second sign-in for the same plugin is refused while this one runs.
	if _, err := manager.Authorize(t.Context(), "alpha", request); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("two sign-ins ran at once: %v", err)
	}
	// Other paths and methods are not the callback and do not use it up.
	if code, _ := callback(t, "http://"+parsed.Host+"/favicon.ico", ""); code != http.StatusNotFound {
		t.Fatalf("another path answered %d", code)
	}
	post, err := http.Post(redirect+"?code=x&state="+query.Get("state"), "text/plain", nil)
	if err != nil || post.StatusCode != http.StatusNotFound {
		t.Fatalf("POST was accepted: %v", err)
	}
	post.Body.Close()

	code, err := callback(t, redirect, "code=auth-code-1&state="+url.QueryEscape(query.Get("state")))
	if err != nil || code != http.StatusOK {
		t.Fatalf("callback: %d, %v", code, err)
	}
	outcome := <-done
	if outcome.err != nil {
		t.Fatal(outcome.err)
	}
	result := outcome.result
	if result.Code != "auth-code-1" || result.State != query.Get("state") || result.RedirectURI != redirect ||
		pkceChallenge(result.CodeVerifier) != query.Get("code_challenge") || result.Token != nil {
		t.Fatalf("result: %+v", result)
	}

	// The listener is gone: nothing accepts on that port any more.
	if connection, err := net.DialTimeout("tcp", parsed.Host, time.Second); err == nil {
		connection.Close()
		t.Fatal("the callback listener is still open")
	}
	if _, err := callback(t, redirect, "code=replayed&state="+query.Get("state")); err == nil {
		t.Fatal("a second callback was served")
	}
}

func TestOAuthLoopbackRejectsWrongStateAndDenial(t *testing.T) {
	for name, query := range map[string]string{
		"wrong state":  "code=stolen&state=not-the-state",
		"no state":     "code=stolen",
		"denied":       "error=access_denied&state=%s",
		"missing code": "state=%s",
	} {
		t.Run(name, func(t *testing.T) {
			manager := NewOAuthManager(nil)
			opened := newBrowser()
			manager.SetBrowser(opened.open)
			done := authorize(manager, t.Context(), "alpha", OAuthRequest{AuthURL: "https://auth.example/a", ClientID: "c"})
			authURL := opened.wait(t)
			redirect := authURL.Query().Get("redirect_uri")
			code, err := callback(t, redirect, strings.ReplaceAll(query, "%s", authURL.Query().Get("state")))
			if err != nil || code != http.StatusBadRequest {
				t.Fatalf("callback: %d, %v", code, err)
			}
			outcome := <-done
			if !errors.Is(outcome.err, model.ErrUnauthorized) || outcome.result.Code != "" {
				t.Fatalf("a bad callback signed in: %+v, %v", outcome.result, outcome.err)
			}
			// One callback only, even a bad one: the listener is closed.
			parsed, _ := url.Parse(redirect)
			if connection, err := net.DialTimeout("tcp", parsed.Host, time.Second); err == nil {
				connection.Close()
				t.Fatal("the listener stayed open after a bad callback")
			}
		})
	}
}

func TestOAuthCancelAndTimeoutCloseTheListener(t *testing.T) {
	manager := NewOAuthManager(nil)
	opened := newBrowser()
	manager.SetBrowser(opened.open)
	request := OAuthRequest{AuthURL: "https://auth.example/a", ClientID: "c"}

	// The plugin is unloaded while the user is still in the browser.
	ctx, cancel := context.WithCancel(t.Context())
	done := authorize(manager, ctx, "alpha", request)
	first, _ := url.Parse(opened.wait(t).Query().Get("redirect_uri"))
	cancel()
	if outcome := <-done; !errors.Is(outcome.err, model.ErrUnavailable) {
		t.Fatalf("cancel: %v", outcome.err)
	}

	manager.timeout = 30 * time.Millisecond
	done = authorize(manager, t.Context(), "alpha", request)
	second, _ := url.Parse(opened.wait(t).Query().Get("redirect_uri"))
	if outcome := <-done; outcome.err == nil || !strings.Contains(outcome.err.Error(), "timed out") {
		t.Fatalf("timeout: %v", outcome.err)
	}
	for _, listener := range []*url.URL{first, second} {
		if connection, err := net.DialTimeout("tcp", listener.Host, time.Second); err == nil {
			connection.Close()
			t.Fatalf("listener %s is still open", listener.Host)
		}
	}
}

func TestOAuthEdzetSchemeCallback(t *testing.T) {
	manager := NewOAuthManager(nil)
	opened := newBrowser()
	manager.SetBrowser(opened.open)
	done := authorize(manager, t.Context(), "alpha", OAuthRequest{AuthURL: "https://auth.example/a", ClientID: "c", Redirect: "edzet"})
	query := opened.wait(t).Query()
	state := query.Get("state")
	if query.Get("redirect_uri") != "edzet://oauth/alpha" {
		t.Fatalf("redirect URI: %s", query.Get("redirect_uri"))
	}

	for name, link := range map[string]string{
		"another scheme": "https://oauth/alpha?code=x&state=" + state,
		"another host":   "edzet://plugin/alpha/open?code=x&state=" + state,
		"another plugin": "edzet://oauth/beta?code=x&state=" + state,
		"unknown state":  "edzet://oauth/alpha?code=x&state=unknown",
		"no state":       "edzet://oauth/alpha?code=x",
		"not a url":      "edzet://%zz",
	} {
		if err := manager.HandleURL(link); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	select {
	case outcome := <-done:
		t.Fatalf("a refused link finished the sign-in: %+v, %v", outcome.result, outcome.err)
	default:
	}

	if err := manager.HandleURL("edzet://oauth/alpha?code=edzet-code&state=" + state); err != nil {
		t.Fatal(err)
	}
	outcome := <-done
	if outcome.err != nil || outcome.result.Code != "edzet-code" || pkceChallenge(outcome.result.CodeVerifier) != query.Get("code_challenge") {
		t.Fatalf("result: %+v, %v", outcome.result, outcome.err)
	}
	// The route was one-shot.
	if err := manager.HandleURL("edzet://oauth/alpha?code=again&state=" + state); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("a callback was replayed: %v", err)
	}
}

func TestOAuthSchemeEnvConfiguration(t *testing.T) {
	t.Run("default and invalid env fall back to edzet", func(t *testing.T) {
		for _, val := range []string{"", "edzet", "EDZET", "  edzet  ", "javascript", "https", "evil-scheme"} {
			t.Setenv(OAuthSchemeEnv, val)
			manager := NewOAuthManager(nil)
			if got := manager.ActiveScheme(); got != OAuthScheme {
				t.Fatalf("EDZET_OAUTH_SCHEME=%q -> ActiveScheme()=%q, want %q", val, got, OAuthScheme)
			}
		}
	})

	t.Run("edzet-blood scheme generates redirect_uri and accepts callback", func(t *testing.T) {
		t.Setenv(OAuthSchemeEnv, OAuthBloodScheme)
		manager := NewOAuthManager(nil)
		if got := manager.ActiveScheme(); got != OAuthBloodScheme {
			t.Fatalf("ActiveScheme() = %q, want %q", got, OAuthBloodScheme)
		}

		opened := newBrowser()
		manager.SetBrowser(opened.open)
		done := authorize(manager, t.Context(), "alpha", OAuthRequest{
			AuthURL:  "https://auth.example/a",
			ClientID: "c",
			Redirect: "edzet",
		})
		query := opened.wait(t).Query()
		state := query.Get("state")
		if got := query.Get("redirect_uri"); got != "edzet-blood://oauth/alpha" {
			t.Fatalf("redirect_uri = %q, want edzet-blood://oauth/alpha", got)
		}
		if err := manager.HandleURL("edzet-blood://oauth/alpha?code=blood-code&state=" + state); err != nil {
			t.Fatalf("HandleURL(edzet-blood): %v", err)
		}
		outcome := <-done
		if outcome.err != nil || outcome.result.Code != "blood-code" || outcome.result.RedirectURI != "edzet-blood://oauth/alpha" {
			t.Fatalf("outcome = %+v, err = %v", outcome.result, outcome.err)
		}
	})

	t.Run("edzet-electron scheme generates redirect_uri and accepts callback", func(t *testing.T) {
		t.Setenv(OAuthSchemeEnv, OAuthElectronScheme)
		manager := NewOAuthManager(nil)
		if got := manager.ActiveScheme(); got != OAuthElectronScheme {
			t.Fatalf("ActiveScheme() = %q, want %q", got, OAuthElectronScheme)
		}

		opened := newBrowser()
		manager.SetBrowser(opened.open)
		done := authorize(manager, t.Context(), "alpha", OAuthRequest{
			AuthURL:  "https://auth.example/a",
			ClientID: "c",
			Redirect: "edzet",
		})
		query := opened.wait(t).Query()
		state := query.Get("state")
		if got := query.Get("redirect_uri"); got != "edzet-electron://oauth/alpha" {
			t.Fatalf("redirect_uri = %q, want edzet-electron://oauth/alpha", got)
		}

		// Non-edzet schemes and non-oauth hosts are still rejected.
		for name, link := range map[string]string{
			"https scheme":  "https://oauth/alpha?code=x&state=" + state,
			"evil scheme":   "evil://oauth/alpha?code=x&state=" + state,
			"wrong host":    "edzet-electron://plugin/alpha?code=x&state=" + state,
			"wrong plugin":  "edzet-electron://oauth/beta?code=x&state=" + state,
			"unknown state": "edzet-electron://oauth/alpha?code=x&state=unknown",
		} {
			if err := manager.HandleURL(link); err == nil {
				t.Errorf("%s (%q) was accepted", name, link)
			}
		}

		if err := manager.HandleURL("edzet-electron://oauth/alpha?code=electron-code&state=" + state); err != nil {
			t.Fatalf("HandleURL(edzet-electron): %v", err)
		}
		outcome := <-done
		if outcome.err != nil || outcome.result.Code != "electron-code" || outcome.result.RedirectURI != "edzet-electron://oauth/alpha" {
			t.Fatalf("outcome = %+v, err = %v", outcome.result, outcome.err)
		}
		// One-shot guarantee holds for edzet-electron too.
		if err := manager.HandleURL("edzet-electron://oauth/alpha?code=replay&state=" + state); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("replayed callback = %v, want ErrNotFound", err)
		}
	})

	t.Run("HandleCallback accepts edzet-electron even when default scheme active", func(t *testing.T) {
		t.Setenv(OAuthSchemeEnv, "")
		manager := NewOAuthManager(nil)
		opened := newBrowser()
		manager.SetBrowser(opened.open)
		done := authorize(manager, t.Context(), "alpha", OAuthRequest{
			AuthURL:  "https://auth.example/a",
			ClientID: "c",
			Redirect: "edzet",
		})
		query := opened.wait(t).Query()
		state := query.Get("state")
		if got := query.Get("redirect_uri"); got != "edzet://oauth/alpha" {
			t.Fatalf("redirect_uri = %q, want edzet://oauth/alpha", got)
		}
		if err := manager.HandleURL("edzet-electron://oauth/alpha?code=cross-code&state=" + state); err != nil {
			t.Fatalf("HandleURL(edzet-electron): %v", err)
		}
		outcome := <-done
		if outcome.err != nil || outcome.result.Code != "cross-code" {
			t.Fatalf("outcome = %+v, err = %v", outcome.result, outcome.err)
		}
	})
}

func TestOAuthExchangesTheCodeInGo(t *testing.T) {
	var form url.Values
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		if r.PostForm.Get("code") != "good-code" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600})
	}))
	defer provider.Close()

	manager := NewOAuthManager(func() *http.Client { return provider.Client() })
	opened := newBrowser()
	manager.SetBrowser(opened.open)
	request := OAuthRequest{AuthURL: "https://auth.example/a", TokenURL: provider.URL + "/token", ClientID: "client-1"}

	// The token endpoint must be https outside tests.
	if _, err := manager.Authorize(t.Context(), "alpha", request); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("an http token URL was accepted: %v", err)
	}
	manager.allowInsecure = true

	done := authorize(manager, t.Context(), "alpha", request)
	query := opened.wait(t).Query()
	if _, err := callback(t, query.Get("redirect_uri"), "code=good-code&state="+query.Get("state")); err != nil {
		t.Fatal(err)
	}
	outcome := <-done
	if outcome.err != nil {
		t.Fatal(outcome.err)
	}
	if outcome.result.Token["access_token"] != "access-1" || outcome.result.Code != "" || outcome.result.CodeVerifier != "" {
		t.Fatalf("result: %+v", outcome.result)
	}
	if form.Get("grant_type") != "authorization_code" || form.Get("client_id") != "client-1" ||
		form.Get("redirect_uri") != query.Get("redirect_uri") || pkceChallenge(form.Get("code_verifier")) != query.Get("code_challenge") {
		t.Fatalf("token request: %v", form)
	}

	done = authorize(manager, t.Context(), "alpha", request)
	query = opened.wait(t).Query()
	if _, err := callback(t, query.Get("redirect_uri"), "code=bad-code&state="+query.Get("state")); err != nil {
		t.Fatal(err)
	}
	if outcome := <-done; !errors.Is(outcome.err, model.ErrUnauthorized) || !strings.Contains(outcome.err.Error(), "invalid_grant") {
		t.Fatalf("a refused code signed in: %v", outcome.err)
	}
}

func TestOAuthRefusesUnsafeRequests(t *testing.T) {
	manager := NewOAuthManager(nil)
	opened := newBrowser()
	manager.SetBrowser(opened.open)
	for name, request := range map[string]OAuthRequest{
		"http auth url":  {AuthURL: "http://auth.example/a", ClientID: "c"},
		"file auth url":  {AuthURL: "file:///etc/passwd", ClientID: "c"},
		"custom scheme":  {AuthURL: "edzet://oauth/x", ClientID: "c"},
		"credentials":    {AuthURL: "https://u:p@auth.example/a", ClientID: "c"},
		"no client id":   {AuthURL: "https://auth.example/a"},
		"unknown mode":   {AuthURL: "https://auth.example/a", ClientID: "c", Redirect: "server"},
		"http token url": {AuthURL: "https://auth.example/a", ClientID: "c", TokenURL: "http://auth.example/t"},
	} {
		if _, err := manager.Authorize(t.Context(), "alpha", request); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := manager.Authorize(t.Context(), "../alpha", OAuthRequest{AuthURL: "https://auth.example/a", ClientID: "c"}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("a bad plugin id was accepted: %v", err)
	}
	if len(opened.opened) != 0 {
		t.Fatalf("a refused request opened the browser: %v", opened.opened)
	}
}

func TestOpenExternalAllowsOnlyWebLinksAndIsRateLimited(t *testing.T) {
	manager := NewOAuthManager(nil)
	if err := manager.OpenExternal("alpha", "https://example.com/"); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("a link opened without a desktop: %v", err)
	}
	opened := newBrowser()
	manager.SetBrowser(opened.open)
	now := time.Unix(1_700_000_000, 0)
	manager.now = func() time.Time { return now }

	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", "data:text/html,x", "edzet://oauth/x", "ms-settings:privacy",
		"x-apple.systempreferences:com.apple.preference", "//example.com", "example.com", "", "https://", "https://example.com/\nfile:///x"} {
		if err := manager.OpenExternal("alpha", bad); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if len(opened.opened) != 0 {
		t.Fatalf("an unsafe link reached the browser: %v", opened.opened)
	}

	for i, link := range []string{"https://example.com/docs?q=1", "http://example.com/", "HTTPS://Example.com/x"} {
		if err := manager.OpenExternal("alpha", link); err != nil {
			t.Fatalf("link %d: %v", i, err)
		}
	}
	if err := manager.OpenExternal("alpha", "https://example.com/4"); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("a fourth link in ten seconds opened: %v", err)
	}
	// Another plugin has its own allowance, and the window slides.
	if err := manager.OpenExternal("beta", "https://example.com/"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(externalOpenWindow + time.Second)
	if err := manager.OpenExternal("alpha", "https://example.com/5"); err != nil {
		t.Fatalf("the allowance did not come back: %v", err)
	}
	if len(opened.opened) != 5 {
		t.Fatalf("opened: %v", opened.opened)
	}
}
