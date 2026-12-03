package mcp

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"fusedocs/internal/ai"
	"fusedocs/internal/app"
	"fusedocs/internal/plugins"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const requestTimeout = 25 * time.Second

type capability struct {
	handler http.Handler
	ctx     context.Context
}

type Loopback struct {
	URL       string
	Token     string
	workspace *app.Workspace
	exports   *app.Exports
	plugins   *plugins.Manager
	root      http.Handler
	server    *http.Server
	cancel    context.CancelFunc
	mu        sync.Mutex
	runs      map[string]capability
}

func httpHandler(server *sdk.Server) http.Handler {
	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server },
		&sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

func StartLoopback(w *app.Workspace, exports *app.Exports, manager *plugins.Manager) (*Loopback, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &Loopback{URL: "http://" + listener.Addr().String() + "/mcp", Token: ai.NewToken(), workspace: w,
		exports: exports, plugins: manager, root: httpHandler(NewServer(w, exports, manager)), cancel: cancel, runs: make(map[string]capability)}
	l.server = &http.Server{Handler: l, BaseContext: func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() { _ = l.server.Serve(listener) }()
	return l, nil
}

func (l *Loopback) Grant(ctx context.Context, readOnly bool, files []ai.AttachedFile, emit func(ai.Event)) (ai.Access, func()) {
	ctx, cancel := context.WithCancel(ctx)
	token := ai.NewToken()
	server := newServer(l.workspace, l.exports, l.plugins, readOnly)
	registerAttachments(server, files)
	observeTools(server, emit, ai.TextRedactor(l.Token, token))
	l.mu.Lock()
	l.runs[token] = capability{handler: httpHandler(server), ctx: ctx}
	l.mu.Unlock()
	return ai.Access{URL: l.URL, Token: token}, func() {
		cancel()
		l.mu.Lock()
		delete(l.runs, token)
		l.mu.Unlock()
	}
}

func (l *Loopback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := strings.TrimSuffix(strings.TrimPrefix(l.URL, "http://"), "/mcp")
	if r.Host != host || len(r.Header.Values("Origin")) != 0 {
		http.Error(w, "invalid Host or Origin", http.StatusForbidden)
		return
	}
	if r.URL.Path != "/mcp" || r.URL.RawQuery != "" {
		http.NotFound(w, r)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !validToken(token) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	handler := l.root
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	if subtle.ConstantTimeCompare([]byte(token), []byte(l.Token)) != 1 {
		l.mu.Lock()
		var selected capability
		for key, grant := range l.runs {
			if subtle.ConstantTimeCompare([]byte(token), []byte(key)) == 1 {
				selected = grant
			}
		}
		l.mu.Unlock()
		if selected.handler == nil || selected.ctx.Err() != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		stop := context.AfterFunc(selected.ctx, cancel)
		defer stop()
		handler = selected.handler
	}
	r = r.WithContext(ctx)
	r.Header.Del("Authorization")
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	handler.ServeHTTP(w, r)
}

func validToken(token string) bool {
	if len(token) != 64 {
		return false
	}
	_, err := hex.DecodeString(token)
	return err == nil
}

func (l *Loopback) Close() error {
	l.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := l.server.Shutdown(ctx); err != nil {
		_ = l.server.Close()
		return err
	}
	return nil
}
