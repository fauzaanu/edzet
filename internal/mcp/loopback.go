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
	"fusedocs/internal/skills"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const requestTimeout = 25 * time.Second

type modeHandlers struct {
	search http.Handler
	full   http.Handler
}

func (h modeHandlers) forMode(mode CatalogMode) http.Handler {
	if mode == ModeFull {
		return h.full
	}
	return h.search
}

type capability struct {
	handlers modeHandlers
	ctx      context.Context
}

type Loopback struct {
	URL       string
	Token     string
	workspace *app.Workspace
	exports   *app.Exports
	plugins   *plugins.Manager
	skills    *skills.Manager
	root      modeHandlers
	// rootCatalog serves the owner token. rootDesign is the HTML Design state
	// the root servers were built with; they are rebuilt when it flips so a
	// full catalog never lists a turned-off plugin's tools.
	rootCatalog *toolCatalog
	rootDesign  bool
	server      *http.Server
	cancel      context.CancelFunc
	mu          sync.Mutex
	runs        map[string]capability
}

func httpHandler(server *sdk.Server) http.Handler {
	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server },
		&sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

func newModeHandlers(cat *toolCatalog, observe func(*sdk.Server)) modeHandlers {
	searchServer := serverFromCatalog(cat, ModeSearch)
	fullServer := serverFromCatalog(cat, ModeFull)
	if observe != nil {
		observe(searchServer)
		observe(fullServer)
	}
	return modeHandlers{
		search: httpHandler(searchServer),
		full:   httpHandler(fullServer),
	}
}

func StartLoopback(w *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager) (*Loopback, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	rootCatalog := buildCatalog(w, exports, manager, skillsManager, nil, false)
	l := &Loopback{
		URL:         "http://" + listener.Addr().String() + "/mcp",
		Token:       ai.NewToken(),
		workspace:   w,
		exports:     exports,
		plugins:     manager,
		skills:      skillsManager,
		root:        newModeHandlers(rootCatalog, nil),
		rootCatalog: rootCatalog,
		rootDesign:  manager.HTMLDesignEnabled(),
		cancel:      cancel,
		runs:        make(map[string]capability),
	}
	l.server = &http.Server{Handler: l, BaseContext: func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() { _ = l.server.Serve(listener) }()
	return l, nil
}

func (l *Loopback) Grant(ctx context.Context, readOnly bool, files []ai.AttachedFile, emit func(ai.Event)) (ai.Access, func()) {
	ctx, cancel := context.WithCancel(ctx)
	token := ai.NewToken()
	cat := buildCatalog(l.workspace, l.exports, l.plugins, l.skills, files, readOnly)
	redact := ai.TextRedactor(l.Token, token)
	handlers := newModeHandlers(cat, func(s *sdk.Server) {
		if emit != nil {
			observeTools(s, emit, redact)
		}
	})
	l.mu.Lock()
	l.runs[token] = capability{handlers: handlers, ctx: ctx}
	l.mu.Unlock()
	return ai.Access{URL: l.URL, Token: token}, func() {
		cancel()
		l.mu.Lock()
		delete(l.runs, token)
		l.mu.Unlock()
	}
}

func parseCatalogQuery(rawQuery string) (CatalogMode, bool) {
	switch rawQuery {
	case "", "mode=search":
		return ModeSearch, true
	case "mode=full":
		return ModeFull, true
	default:
		return "", false
	}
}

func (l *Loopback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := strings.TrimSuffix(strings.TrimPrefix(l.URL, "http://"), "/mcp")
	if r.Host != host || len(r.Header.Values("Origin")) != 0 {
		http.Error(w, "invalid Host or Origin", http.StatusForbidden)
		return
	}
	mode, okQuery := parseCatalogQuery(r.URL.RawQuery)
	if r.URL.Path != "/mcp" || !okQuery {
		http.NotFound(w, r)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !validToken(token) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	handlers := l.rootHandlers()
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
		if selected.handlers.search == nil || selected.ctx.Err() != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		stop := context.AfterFunc(selected.ctx, cancel)
		defer stop()
		handlers = selected.handlers
	}
	r = r.WithContext(ctx)
	r.Header.Del("Authorization")
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	handlers.forMode(mode).ServeHTTP(w, r)
}

// rootHandlers returns the owner's servers, rebuilt if HTML Design was toggled.
func (l *Loopback) rootHandlers() modeHandlers {
	design := l.plugins.HTMLDesignEnabled()
	l.mu.Lock()
	defer l.mu.Unlock()
	if design != l.rootDesign {
		l.root = newModeHandlers(l.rootCatalog, nil)
		l.rootDesign = design
	}
	return l.root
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
