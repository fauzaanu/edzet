package mcp

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/browser"
	"edzet/internal/dhivehi"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/recorder"
	"edzet/internal/skills"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The ordinary budget includes up to 45 seconds waiting for a sub-agent.
const requestTimeout = 50 * time.Second

type imageDeadlineKey struct{}

// modeHandlers serves one catalog in both modes. AI runs use Search Mode, so
// the flat Full Mode server is only built when a request asks for it.
type modeHandlers struct {
	search   http.Handler
	cat      *toolCatalog
	observe  func(*sdk.Server)
	fullOnce sync.Once
	full     http.Handler
}

func (h *modeHandlers) forMode(mode CatalogMode) http.Handler {
	if mode != ModeFull {
		return h.search
	}
	h.fullOnce.Do(func() {
		server := serverFromCatalog(h.cat, ModeFull)
		if h.observe != nil {
			h.observe(server)
		}
		h.full = httpHandler(server)
	})
	return h.full
}

type capability struct {
	handlers *modeHandlers
	ctx      context.Context
}

type Loopback struct {
	URL       string
	Token     string
	workspace   *app.Workspace
	exports     *app.Exports
	plugins     *plugins.Manager
	skills      *skills.Manager
	marketplace skillMarketplace
	// subagents is the sub-agent runtime behind the delegation tools. See
	// SetSubagents.
	subagents  *app.Subagents
	scheduler  *app.AI
	chats      *app.Chats
	dhivehi    *dhivehi.Manager
	browser    *browser.Manager
	recorder   *recorder.Manager
	appearance *AppearanceBridge
	root       *modeHandlers
	follow     func(ai.Event)
	// rootCatalog serves the owner token. rootPluginRev tracks
	// plugins.ToolsRevision() so any plugin enable/disable/reload/remove/tool
	// sync rebuilds the root servers for both search and full modes.
	rootCatalog   *toolCatalog
	rootPluginRev int64
	// readOnlyCatalog is the shared catalog of read-only runs without
	// attachments. Catalogs are immutable once built, so runs share them and
	// keep only their own servers, token and activity observer.
	readOnlyOnce    sync.Once
	readOnlyCatalog *toolCatalog
	server          *http.Server
	cancel          context.CancelFunc
	mu              sync.Mutex
	runs            map[string]capability
}

func httpHandler(server *sdk.Server) http.Handler {
	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server },
		&sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

func newModeHandlers(cat *toolCatalog, observe func(*sdk.Server)) *modeHandlers {
	searchServer := serverFromCatalog(cat, ModeSearch)
	if observe != nil {
		observe(searchServer)
	}
	return &modeHandlers{search: httpHandler(searchServer), cat: cat, observe: observe}
}

func (l *Loopback) desktopCatalog(readOnly bool, files []ai.AttachedFile) *toolCatalog {
	cat := buildCatalogWithMarketplace(l.workspace, l.exports, l.plugins, l.skills, l.marketplace, files, readOnly, l.subagents, l.dhivehi, l.browser, l.recorder)
	cat.runtimeMode = RuntimeDesktop
	if l.appearance != nil {
		registerAppearanceTools(cat, l.appearance)
	}
	return cat
}

func (l *Loopback) agentSettings(ctx context.Context) app.AgentSettings {
	if l != nil && l.workspace != nil {
		return l.workspace.AgentSettings(ctx)
	}
	return app.DefaultAgentSettings()
}

func (l *Loopback) setMarketplace(market skillMarketplace) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.marketplace = market
	l.rootCatalog = l.desktopCatalog(false, nil)
	l.root = l.ownerHandlers()
	l.readOnlyOnce = sync.Once{}
	l.readOnlyCatalog = nil
}

// SetAppearance installs the desktop bridge before any run is granted.
func (l *Loopback) SetAppearance(bridge *AppearanceBridge) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.appearance = bridge
	l.rootCatalog = l.desktopCatalog(false, nil)
	l.root = l.ownerHandlers()
	l.readOnlyOnce = sync.Once{}
	l.readOnlyCatalog = nil
}

// runCatalog returns the catalog of one AI run. A run with attachments shares
// the immutable base catalog and adds only a thin overlay for edzet_read_attachment.
func (l *Loopback) runCatalog(readOnly bool, files []ai.AttachedFile) *toolCatalog {
	var base *toolCatalog
	if !readOnly {
		base = l.rootCatalog
	} else {
		l.readOnlyOnce.Do(func() {
			l.readOnlyCatalog = l.desktopCatalog(true, nil)
		})
		base = l.readOnlyCatalog
	}
	if len(files) == 0 {
		return base
	}
	overlay := *base
	overlay.entries = slices.Clip(base.entries)
	overlay.byName = maps.Clone(base.byName)
	overlay.writeNames = maps.Clone(base.writeNames)
	registerAttachments(&overlay, files)
	return &overlay
}

// SetDhivehi attaches the Dhivehi dictionary and orthography manager to the
// loopback MCP server. Call at startup before any run is granted.
func (l *Loopback) SetDhivehi(mgr *dhivehi.Manager) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dhivehi = mgr
	l.rootCatalog = l.desktopCatalog(false, nil)
	l.root = l.ownerHandlers()
	l.readOnlyOnce = sync.Once{}
	l.readOnlyCatalog = nil
}

// SetBrowser attaches the embedded browser Manager to the loopback MCP server.
// Call at startup before any run is granted.
func (l *Loopback) SetBrowser(mgr *browser.Manager) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.browser = mgr
	l.rootCatalog = l.desktopCatalog(false, nil)
	l.root = l.ownerHandlers()
	l.readOnlyOnce = sync.Once{}
	l.readOnlyCatalog = nil
}

// SetRecorder attaches the internal screen recorder Manager to the loopback MCP server.
// Call at startup before any run is granted.
func (l *Loopback) SetRecorder(mgr *recorder.Manager) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recorder = mgr
	l.rootCatalog = l.desktopCatalog(false, nil)
	l.root = l.ownerHandlers()
	l.readOnlyOnce = sync.Once{}
	l.readOnlyCatalog = nil
}

// SetSubagents gives the server the sub-agent runtime, which is built after
// the server because it needs the runner the server grants to. Call it once
// at startup, before any run is granted. The tools stay hidden from every
// caller whose grant does not allow delegation, the owner token included.
func (l *Loopback) SetSubagents(subagents *app.Subagents) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.subagents = subagents
	l.rootCatalog = l.desktopCatalog(false, nil)
	l.root = l.ownerHandlers()
}

func StartLoopback(w *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager) (*Loopback, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	var market skillMarketplace
	if skillsManager != nil {
		market = skills.NewMarketplace(skillsManager)
	}
	rootCatalog := buildCatalogWithMarketplace(w, exports, manager, skillsManager, market, nil, false, nil, nil, nil, nil)
	rootCatalog.runtimeMode = RuntimeDesktop
	l := &Loopback{
		URL:           "http://" + listener.Addr().String() + "/mcp",
		Token:         ai.NewToken(),
		workspace:     w,
		exports:       exports,
		plugins:       manager,
		skills:        skillsManager,
		marketplace:   market,
		root:          newModeHandlers(rootCatalog, nil),
		rootCatalog:   rootCatalog,
		rootPluginRev: manager.ToolsRevision(),
		cancel:        cancel,
		runs:          make(map[string]capability),
	}
	l.server = &http.Server{Handler: l, BaseContext: func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 60 * time.Second,
		IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() { _ = l.server.Serve(listener) }()
	return l, nil
}

func (l *Loopback) Grant(ctx context.Context, readOnly bool, files []ai.AttachedFile, emit func(ai.Event)) (ai.Access, func()) {
	ctx, cancel := context.WithCancel(ctx)
	token := ai.NewToken()
	redact := ai.TextRedactor(l.Token, token)
	cat := l.runCatalog(readOnly, files)
	var trackedRunID string
	depth := 0
	if options, ok := ai.GrantOptionsFromContext(ctx); ok {
		depth = options.Depth
		cat = cat.forRun(options)
		l.registerSchedules(cat, redact)
		if !readOnly && options.RunID != "" && l.workspace != nil {
			kind := "chat"
			if options.Depth > 0 {
				kind = "subagent"
			}
			l.workspace.BeginAIRun(model.MutationActor{
				Source:         model.RevisionAI,
				Kind:           kind,
				RunID:          options.RunID,
				ThreadID:       options.ThreadID,
				ParentThreadID: options.ParentThreadID,
				ParentRunID:    options.ParentRunID,
				Harness:        options.Harness,
				Model:          options.Model,
				Prompt:         options.PromptSummary,
			}, options.ProjectID, options.DocumentID)
			trackedRunID = options.RunID
		}
	}
	var toolCalls atomic.Int64
	baseObserve := l.observer(cat, emit, redact)
	observe := func(server *sdk.Server) {
		l.applyToolCallLimit(server, depth, &toolCalls)
		if baseObserve != nil {
			baseObserve(server)
		}
	}
	handlers := newModeHandlers(cat, observe)
	l.mu.Lock()
	l.runs[token] = capability{handlers: handlers, ctx: ctx}
	l.mu.Unlock()
	return ai.Access{URL: l.URL, Token: token}, func() {
		cancel()
		l.mu.Lock()
		delete(l.runs, token)
		noActiveRuns := len(l.runs) == 0
		browserMgr := l.browser
		l.mu.Unlock()
		if trackedRunID != "" && l.workspace != nil {
			l.workspace.UnregisterActiveRun(trackedRunID)
		}
		if noActiveRuns && browserMgr != nil {
			browserMgr.ReleaseAllAICDP()
		}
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
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	var handlers *modeHandlers
	if subtle.ConstantTimeCompare([]byte(token), []byte(l.Token)) == 1 {
		handlers = l.rootHandlers()
	} else {
		l.mu.Lock()
		var selected capability
		for key, grant := range l.runs {
			if subtle.ConstantTimeCompare([]byte(token), []byte(key)) == 1 {
				selected = grant
			}
		}
		l.mu.Unlock()
		if selected.handlers == nil || selected.ctx.Err() != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		stop := context.AfterFunc(selected.ctx, cancel)
		defer stop()
		handlers = selected.handlers
	}
	// Compute live tool call timeout from AgentSettings, always leaving headroom
	// for wait-mode sub-agent calls. Only a validated image edit can extend both
	// deadlines further. Disconnects and grant revocation still cancel via ctx.
	cfg := l.agentSettings(ctx)
	timeout := time.Duration(cfg.ToolTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = requestTimeout
	}
	if minWait := time.Duration(cfg.SubagentMaxWaitMs)*time.Millisecond + 5*time.Second; minWait > timeout {
		timeout = minWait
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout + 10*time.Second))
	timer := time.AfterFunc(timeout, cancel)
	defer timer.Stop()
	ctx = context.WithValue(ctx, imageDeadlineKey{}, func() {
		ext := max(timeout, ai.MCPToolTimeout)
		timer.Reset(ext)
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(ext + 10*time.Second))
	})
	r = r.WithContext(ctx)
	r.Header.Del("Authorization")
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	handlers.forMode(mode).ServeHTTP(w, r)
}

// rootHandlers returns the owner's servers, rebuilt whenever the plugin tool
// catalog revision changes.
func (l *Loopback) rootHandlers() *modeHandlers {
	rev := l.plugins.ToolsRevision()
	l.mu.Lock()
	defer l.mu.Unlock()
	if rev != l.rootPluginRev {
		l.root = l.ownerHandlers()
		l.rootPluginRev = rev
	}
	return l.root
}

func (l *Loopback) applyToolCallLimit(server *sdk.Server, depth int, counter *atomic.Int64) {
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, request sdk.Request) (sdk.Result, error) {
			call, ok := request.(*sdk.CallToolRequest)
			if !ok || method != "tools/call" || !strings.HasPrefix(call.Params.Name, "edzet_") {
				return next(ctx, method, request)
			}
			cfg := l.agentSettings(ctx)
			limit := cfg.MaxToolCallsMain
			roleLabel := "main-agent"
			if depth >= 1 {
				limit = cfg.MaxToolCallsSubagent
				roleLabel = "sub-agent"
			}
			if limit > 0 {
				for {
					cur := counter.Load()
					if cur >= int64(limit) {
						return toolErrorResult(domainError(&model.Error{
							Code: model.ErrValidation,
							Message: fmt.Sprintf(
								"Tool call limit reached: this %s run has used all %d configured Edzet MCP tool calls (Settings → Agents & Chat). Do not call more tools; summarize your progress and conclude your response now.",
								roleLabel, limit,
							),
						}).Error()), nil
					}
					if counter.CompareAndSwap(cur, cur+1) {
						break
					}
				}
			}
			return next(ctx, method, request)
		}
	})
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
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := l.server.Shutdown(ctx); err != nil {
		_ = l.server.Close()
		return err
	}
	return nil
}
