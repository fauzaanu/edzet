package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"edzet/frontend"
	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/benchmark"
	"edzet/internal/browser"
	"edzet/internal/browser/electron"
	"edzet/internal/chat"
	"edzet/internal/desktop"
	"edzet/internal/desktop/rpc"
	"edzet/internal/dhivehi"
	"edzet/internal/export"
	"edzet/internal/mcp"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/recorder"
	"edzet/internal/remote"
	"edzet/internal/skills"
	"edzet/internal/store"
	"edzet/internal/updater"
	"edzet/internal/vault"
)

// Flush the editor before capturing the turn's context. Never navigate to
// the current desktop draft or substitute it for the phone's chosen target.
type phoneAssistant struct {
	*app.AI
	prepare func(context.Context, ai.Scope) error
}

func (a phoneAssistant) StartChat(ctx context.Context, request app.ChatRequest) (string, error) {
	if err := a.prepare(ctx, request.Scope); err != nil {
		return "", err
	}
	return a.AI.StartChat(ctx, request)
}

func (a phoneAssistant) SteerChat(ctx context.Context, request app.ChatRequest) (string, error) {
	if err := a.prepare(ctx, request.Scope); err != nil {
		return "", err
	}
	return a.AI.SteerChat(ctx, request)
}

// providerHost lets the AI runner call the plugin providers in the renderer.
type providerHost struct{ plugins *plugins.Manager }

func (h providerHost) Call(ctx context.Context, pluginID, providerID, op string, payload any, sink ai.ProviderSink) (json.RawMessage, error) {
	return h.plugins.CallProvider(ctx, pluginID, providerID, op, payload, plugins.ProviderSink(sink))
}

func marshalWorkspaceError(err error) []byte {
	var domain *model.Error
	if !errors.As(err, &domain) {
		domain = &model.Error{Code: model.ErrUnavailable, Message: "workspace operation failed"}
	}
	data, _ := json.Marshal(domain)
	return data
}

func parseFilterExtensions(pattern string) []string {
	var exts []string
	for _, part := range strings.FieldsFunc(pattern, func(r rune) bool {
		return r == ';' || r == ','
	}) {
		ext := strings.TrimSpace(part)
		ext = strings.TrimPrefix(ext, "*")
		ext = strings.TrimPrefix(ext, ".")
		if ext != "" {
			exts = append(exts, ext)
		}
	}
	return exts
}

func makeFileFilters(name, pattern string) []rpc.FileFilter {
	exts := parseFilterExtensions(pattern)
	if len(exts) == 0 {
		return nil
	}
	return []rpc.FileFilter{{Name: name, Extensions: exts}}
}

func parseValidPort(raw string) (int, bool) {
	port, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || port < 1 || port > 65535 {
		return 0, false
	}
	return port, true
}

func extractCDPBlockURLs(params json.RawMessage) []string {
	var payload struct {
		Port       int    `json:"port"`
		CDPBaseURL string `json:"cdpBaseUrl"`
	}
	if err := json.Unmarshal(params, &payload); err != nil {
		return nil
	}
	seen := map[int]struct{}{}
	var urls []string
	addPort := func(port int) {
		if port < 1 || port > 65535 {
			return
		}
		if _, ok := seen[port]; ok {
			return
		}
		seen[port] = struct{}{}
		urls = append(urls, fmt.Sprintf("http://127.0.0.1:%d", port))
	}
	addPort(payload.Port)
	if raw := strings.TrimSpace(payload.CDPBaseURL); raw != "" {
		if parsed, err := url.Parse(raw); err == nil {
			if port, ok := parseValidPort(parsed.Port()); ok {
				addPort(port)
			}
		}
	}
	return urls
}

func blockCDPLoopbackURL(cdpURL string, netProxy *plugins.NetProxy, browserMgr *browser.Manager) {
	if netProxy != nil {
		netProxy.BlockLoopbackURL(cdpURL)
	}
	if browserMgr != nil {
		if err := browserMgr.BlockLoopbackURL(cdpURL); err != nil {
			slog.Warn("could not block CDP loopback origin in browser URL policy", "error", err)
		}
	}
}

func wireCDPPortBlocking(shell *rpc.ShellBridge, netProxy *plugins.NetProxy, browserMgr *browser.Manager) {
	if port, ok := parseValidPort(os.Getenv("EDZET_CDP_PORT")); ok {
		blockCDPLoopbackURL(fmt.Sprintf("http://127.0.0.1:%d", port), netProxy, browserMgr)
	}
	if shell == nil {
		return
	}
	shell.HandleNotification("shell.cdpReady", func(params json.RawMessage) {
		for _, cdpURL := range extractCDPBlockURLs(params) {
			blockCDPLoopbackURL(cdpURL, netProxy, browserMgr)
		}
	})
}

func parseExternalHTTPURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return "", false
	}
	return parsed.String(), true
}

func wireOpenHTTPURLHandler(shell *rpc.ShellBridge, events *rpc.EventHub, browserMgr *browser.Manager) {
	if shell == nil {
		return
	}
	shell.HandleNotification("app.openHttpUrl", func(params json.RawMessage) {
		var payload struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(params, &payload); err != nil {
			return
		}
		targetURL, ok := parseExternalHTTPURL(payload.URL)
		if !ok {
			slog.Warn("rejected non-http(s) URL from app.openHttpUrl", "url", payload.URL)
			return
		}
		if browserMgr == nil {
			return
		}
		go func(rawURL string) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			tab, err := browserMgr.OpenTab(ctx, browser.OpenTabOptions{URL: rawURL})
			if err != nil {
				slog.Warn("could not open external HTTP URL in Edzet Browser", "error", err)
				return
			}
			if events != nil {
				events.Emit(desktop.BrowserFocusWorkspaceEvent, map[string]any{
					"tabId": tab.ID,
					"url":   tab.URL,
				})
			}
			_ = shell.ShowWindow(ctx)
		}(targetURL)
	})
}

const recorderMarkerQueueSize = 512

// isStreamAIEvent classifies high-frequency non-terminal ai:run frames so
// EventHub routes them to its stream lane and never head-of-line blocks or
// drops critical lifecycle events (recorder:state, chat:subagent, workspace:changed,
// plugin provider cancellations, or terminal ai:run completions).
func isStreamAIEvent(name string, payload any) bool {
	if name != ai.RunEvent {
		return false
	}
	switch ev := payload.(type) {
	case ai.Event:
		return rpc.IsNonTerminalAIStream(ev.Kind, ev.Status)
	case *ai.Event:
		if ev == nil {
			return false
		}
		return rpc.IsNonTerminalAIStream(ev.Kind, ev.Status)
	case map[string]any:
		kind, _ := ev["kind"].(string)
		status, _ := ev["status"].(string)
		return rpc.IsNonTerminalAIStream(kind, status)
	default:
		return false
	}
}

// recorderMarkerQueue decouples Go-side recorder marker disk writes from hot
// callbacks (ai.Runner.emitMu, loopback.SetFollow, workspace.EventPublisher,
// browser.OnChanged) so recording markers never block AI streaming, subagent
// cancellation, or StopRecording().
type recorderMarkerQueue struct {
	mgrRef *atomic.Pointer[recorder.Manager]
	ch     chan recorder.MarkerInput
	stopCh chan struct{}
	done   chan struct{}
	once   sync.Once

	thinkMu      sync.Mutex
	thinkingRuns map[string]bool
}

func newRecorderMarkerQueue(mgrRef *atomic.Pointer[recorder.Manager]) *recorderMarkerQueue {
	q := &recorderMarkerQueue{
		mgrRef:       mgrRef,
		ch:           make(chan recorder.MarkerInput, recorderMarkerQueueSize),
		stopCh:       make(chan struct{}),
		done:         make(chan struct{}),
		thinkingRuns: make(map[string]bool),
	}
	go q.run()
	return q
}

func (q *recorderMarkerQueue) run() {
	defer close(q.done)
	for {
		select {
		case input := <-q.ch:
			if mgr := q.mgrRef.Load(); mgr != nil && mgr.IsRecording() {
				mgr.RecordGoMarker(input)
			}
		case <-q.stopCh:
			return
		}
	}
}

func (q *recorderMarkerQueue) Close() {
	q.once.Do(func() {
		close(q.stopCh)
	})
	<-q.done
}

func (q *recorderMarkerQueue) Enqueue(input recorder.MarkerInput) {
	mgr := q.mgrRef.Load()
	if mgr == nil || !mgr.IsRecording() {
		return
	}
	if input.HostTimeNs == 0 && input.TMs == nil {
		input.HostTimeNs = recorder.HostClockNowNs()
	}
	select {
	case <-q.stopCh:
		return
	default:
	}
	select {
	case q.ch <- input:
	default:
	}
}

func (q *recorderMarkerQueue) EnqueueAIRunEvent(event ai.Event) {
	mgr := q.mgrRef.Load()
	if mgr == nil || !mgr.IsRecording() {
		return
	}
	switch event.Kind {
	case "start", "run_start":
		q.thinkMu.Lock()
		delete(q.thinkingRuns, event.RunID)
		q.thinkMu.Unlock()
		q.Enqueue(recorder.MarkerInput{
			Src:   "go",
			Type:  "ai_start",
			Zone:  "chat",
			RunID: event.RunID,
		})
	case "thinking", "reasoning":
		if event.Status == "Done" || event.Status == "done" {
			q.thinkMu.Lock()
			delete(q.thinkingRuns, event.RunID)
			q.thinkMu.Unlock()
			q.Enqueue(recorder.MarkerInput{
				Src:   "go",
				Type:  "ai_thinking_end",
				Zone:  "chat",
				RunID: event.RunID,
			})
			return
		}
		// Deduplicate repeated streaming thinking chunks per run so a thinking
		// burst emits one ai_thinking_start marker instead of hundreds of disk appends.
		q.thinkMu.Lock()
		alreadyThinking := q.thinkingRuns[event.RunID]
		if !alreadyThinking {
			q.thinkingRuns[event.RunID] = true
		}
		q.thinkMu.Unlock()
		if !alreadyThinking {
			q.Enqueue(recorder.MarkerInput{
				Src:   "go",
				Type:  "ai_thinking_start",
				Zone:  "chat",
				RunID: event.RunID,
			})
		}
	case "done", "error", "cancelled":
		q.thinkMu.Lock()
		delete(q.thinkingRuns, event.RunID)
		q.thinkMu.Unlock()
		q.Enqueue(recorder.MarkerInput{
			Src:   "go",
			Type:  "ai_end",
			Zone:  "chat",
			RunID: event.RunID,
		})
	case "status":
		if !rpc.IsNonTerminalAIStream(event.Kind, event.Status) {
			q.thinkMu.Lock()
			delete(q.thinkingRuns, event.RunID)
			q.thinkMu.Unlock()
		}
	}
}

func runDesktop() error {
	pprofCtx, stopPprof := context.WithCancel(context.Background())
	waitPprof := startPprofIfEnabled(pprofCtx)
	defer func() {
		stopPprof()
		waitPprof()
	}()

	dir, err := store.DefaultDirectory()
	if err != nil {
		return err
	}
	lease, err := app.AcquireOwner(dir)
	if err != nil {
		return err
	}
	workspace, err := store.Open(context.Background(), dir)
	if err != nil {
		_ = lease.Close()
		return err
	}

	// Only Edzet's own frontend may call the bound Go services. See desktop.CoreGate.
	coreGate, err := desktop.NewCoreGate()
	if err != nil {
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}
	// EDZET_DEV=1 lets a dev server reload the page. Never set it for normal use.
	if os.Getenv("EDZET_DEV") == "1" {
		coreGate.AllowReloads()
	}

	events := rpc.NewEventHub(coreGate)
	events.SetStreamClassifier(isStreamAIEvent)
	shellBridge, err := rpc.NewShellBridge()
	if err != nil {
		_ = events.Close()
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}

	// Two boots in a row that never became healthy start this one in Safe Mode.
	// A guard file that cannot be written must not stop Edzet from starting.
	crashGuard := plugins.NewCrashGuard(dir)
	safeMode, guardErr := crashGuard.Begin(safeModeRequested)
	if guardErr != nil {
		slog.Warn("startup guard could not be saved", "error", guardErr)
	}
	safeModeReason := ""
	if safeMode {
		safeModeReason = desktop.SafeModeCrashGuard
		if safeModeRequested {
			safeModeReason = desktop.SafeModeRequested
		}
	}

	var phoneRef atomic.Pointer[remote.Manager]
	var browserManager *browser.Manager
	var browserServiceRef atomic.Pointer[desktop.BrowserService]
	var recorderRef atomic.Pointer[recorder.Manager]
	markerQueue := newRecorderMarkerQueue(&recorderRef)
	defer markerQueue.Close()

	showWindowIfMac := func(ctx context.Context) {
		if runtime.GOOS == "darwin" && !headlessRequested && ctx.Err() == nil && shellBridge.Connected() {
			showCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			_ = shellBridge.ShowWindow(showCtx)
		}
	}

	domain := app.NewWorkspace(workspace, app.EventPublisher(func(event app.WorkspaceChangedEvent) {
		if phone := phoneRef.Load(); phone != nil {
			if event.Operation == "open_folder" || event.Operation == "remove_folder_card" || event.Operation == "update_project" {
				phone.FolderOpened(context.Background())
			}
			phone.NotifyWorkspaceChanged(event)
		}
		markerQueue.Enqueue(recorder.MarkerInput{
			Src:   "go",
			Type:  "view_switch",
			Zone:  "workspace",
			Label: event.Operation,
		})
		events.Emit(app.WorkspaceChanged, event)
	}))
	if err := domain.InitVault(context.Background()); err != nil {
		_ = events.Close()
		_ = shellBridge.Close()
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}

	phone := remote.NewManager(domain, func(ctx context.Context, projectID, documentID string) error {
		showWindowIfMac(ctx)
		return navigateRemote(ctx, events, projectID, documentID)
	}, safeMode, remote.ListenLocal, remote.NewPairingStore(dir))
	phone.SwitchProject = func(ctx context.Context, path string) (model.OpenFolder, error) {
		showWindowIfMac(ctx)
		return switchProjectRemote(ctx, events, domain, path)
	}
	phoneRef.Store(phone)

	updates := updater.New(updater.Options{Progress: func(progress updater.Progress) {
		events.Emit(updater.ProgressEvent, progress)
	}})
	domain.SetUpdater(updates)
	go updates.CleanUp()

	exports := app.NewExports(domain, dir)
	// Registry changes made over MCP reach the open renderer through this event.
	browserPluginSyncCh := make(chan struct{}, 1)
	recorderPluginSyncCh := make(chan struct{}, 1)
	var pluginManager *plugins.Manager
	pluginManager = plugins.NewManager(dir, func(event plugins.ChangedEvent) {
		events.Emit(plugins.Changed, event)
		// Plugins ship skills, so any registry change can change the catalog.
		events.Emit(skills.Changed, skills.ChangedEvent{Operation: "plugins"})
		if event.PluginID == "" || event.PluginID == plugins.Browser {
			select {
			case browserPluginSyncCh <- struct{}{}:
			default:
			}
		}
		if event.PluginID == "" || event.PluginID == plugins.Recorder {
			select {
			case recorderPluginSyncCh <- struct{}{}:
			default:
			}
		}
	})
	// A plugin tool called over MCP runs in the renderer, where plugins live.
	pluginManager.SetToolDispatcher(func(call plugins.ToolCallEvent) {
		events.Emit(plugins.ToolCall, call)
	})
	// Plugins open links and sign-in pages in the system browser, http and https only.
	pluginManager.OAuth().SetBrowser(func(target string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return shellBridge.OpenExternal(ctx, target)
	})
	if safeMode {
		pluginManager.SetSafeMode(true)
	}
	// The OpenRouter key of earlier versions moves to the plugin's secrets
	// before any plugin loads.
	pluginManager.MigrateOpenRouterKey()

	skillsManager := skills.NewManager(dir, domain.OpenVaultPath, func(event skills.ChangedEvent) {
		events.Emit(skills.Changed, event)
	})
	// HTML Design exists only while its plugin is on, and a plugin's skills only
	// while that plugin is on. Standalone stdio MCP wires the same way.
	mcp.WirePlugins(domain, pluginManager, skillsManager)

	designBridge := app.NewDesignRenderBridge(func(notice app.DesignRenderNotice) {
		events.Emit(app.DesignRenderEvent, notice)
	})
	domain.SetDesignRenderer(designBridge)

	loopback, err := mcp.StartLoopback(domain, exports, pluginManager, skillsManager)
	if err != nil {
		_ = events.Close()
		_ = shellBridge.Close()
		domain.CloseMediaVault()
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}
	appearance := mcp.NewAppearanceBridge(func(notice mcp.AppearanceNotice) {
		events.Emit(mcp.AppearanceEvent, notice)
	})
	loopback.SetAppearance(appearance)
	loopback.SetFollow(func(event ai.Event) {
		if p := phoneRef.Load(); p != nil {
			p.NotifyFollow(event)
		}
		markerType := "tool_start"
		if event.Status == "Done" || event.Status == "Failed" {
			markerType = "tool_end"
		}
		markerQueue.Enqueue(recorder.MarkerInput{
			Src:   "go",
			Type:  markerType,
			Zone:  "workspace",
			RunID: event.RunID,
			Tool:  event.ToolName,
		})
		events.Emit(mcp.FollowEvent, event)
	})
	// A plugin's outbound requests can never reach Edzet's own MCP server.
	pluginManager.Net().BlockLoopbackURL(loopback.URL)

	runner := ai.NewRunner(dir, loopback.Grant, func(event ai.Event) {
		if p := phoneRef.Load(); p != nil {
			p.NotifyRunEvent(event)
		}
		markerQueue.EnqueueAIRunEvent(event)
		events.Emit(ai.RunEvent, event)
	}, workspace)
	// Plugin AI providers run in the renderer. Go keeps the run, its tool grant
	// and the redaction of the plugin's secrets.
	pluginManager.SetProviderDispatcher(func(call plugins.ProviderCallEvent) {
		events.Emit(plugins.ProviderCall, call)
	}, func(cancel plugins.ProviderCancelEvent) {
		events.Emit(plugins.ProviderCancel, cancel)
	})
	runner.SetProviderHost(providerHost{pluginManager}, pluginManager.ProviderSecrets)
	pluginManager.OnProvidersChanged(func(list []plugins.Provider) {
		providers := make([]ai.ProviderInfo, len(list))
		for i, provider := range list {
			providers[i] = ai.ProviderInfo(provider)
		}
		runner.SyncPluginProviders(providers)
	})

	assistant := app.NewAI(domain, runner)
	// Inject currently enabled Level-1 skills into minimal AI prompts.
	assistant.SetSkills(func() []ai.SkillSummary {
		list, err := skillsManager.EnabledSkills()
		if err != nil {
			return nil
		}
		result := make([]ai.SkillSummary, len(list))
		for i, item := range list {
			result[i] = ai.SkillSummary{Name: item.Name, Description: item.Description}
		}
		return result
	})
	assistant.SetSkillReader(func(name string) (string, error) {
		detail, err := skillsManager.Get(name)
		return detail.Body, err
	})

	// Chat threads live in SQLite. A chat run may delegate to sub-agents on
	// any available provider, and their results wake the chat that started them.
	chats := app.NewChats(domain, func(event chat.Changed) {
		if phone != nil {
			phone.NotifyChatChanged(event)
		}
		events.Emit(chat.ChangedEvent, event)
	})
	chats.SetDefaultSkillsForKind(skillsManager.DefaultSkillsForKind)
	subagents := app.NewSubagents(chats, runner, func(event chat.SubagentChanged) {
		if phone != nil {
			phone.NotifySubagentChanged(event)
		}
		events.Emit(chat.SubagentEvent, event)
	})
	assistant.SetChats(chats, subagents)
	assistant.SetOnThreadRunEnded(phone.OnThreadRunEnded)
	phone.SetSubagents(subagents)
	phone.ConfigureChat(chats, phoneAssistant{assistant, func(ctx context.Context, scope ai.Scope) error {
		return requestDesktop(ctx, events, scope.ProjectID, scope.DocumentID, true)
	}})
	loopback.SetSubagents(subagents)
	loopback.SetScheduler(assistant, chats)
	// No run survives a restart: the sub-agents a previous session left
	// running are settled as failed before any run can start.
	if _, err := subagents.Recover(context.Background()); err != nil {
		slog.Warn("sub-agent tasks of the previous session were not settled", "error", err)
	}

	// dv-bench keeps its datasets and results in app data, never in a vault.
	benchManager := benchmark.NewManager(dir, desktop.NewBenchmarkExecutor(runner), func(event benchmark.ProgressEvent) {
		events.Emit(benchmark.ProgressEventName, event)
	})
	dhivehiMgr, err := dhivehi.NewManager(dir, func(event dhivehi.ProgressEvent) {
		events.Emit(dhivehi.ProgressEventName, event)
	})
	if err != nil {
		benchManager.Close()
		runner.Close()
		_ = loopback.Close()
		_ = events.Close()
		_ = shellBridge.Close()
		domain.CloseMediaVault()
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}
	dhivehiMgr.SetCompleter(desktop.NewDhivehiCompleter(runner))
	loopback.SetDhivehi(dhivehiMgr)

	distFS, err := fs.Sub(frontend.Assets, "dist")
	if err != nil {
		benchManager.Close()
		_ = dhivehiMgr.Close()
		runner.Close()
		_ = loopback.Close()
		_ = events.Close()
		_ = shellBridge.Close()
		domain.CloseMediaVault()
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}

	// CoreGate wraps the entire RPC/HTTP mux in rpc.NewServer; AssetMiddleware
	// runs inside CoreGate for static frontend, media, and plugin I/O routes
	// without intercepting /edzet-rpc/* or /edzet-shell/ws.
	server, err := rpc.NewServer(rpc.Config{
		CoreGate:     coreGate,
		AssetHandler: rpc.SPAFileServer(distFS),
		AssetMiddleware: func(next http.Handler) http.Handler {
			pluginIO := pluginManager.Data().Middleware(pluginManager.Net().Middleware(pluginManager.Middleware(next)))
			return designBridge.MediaMiddleware(vault.MediaMiddlewareWithOpener(domain.OpenMediaFile, pluginIO))
		},
		MarshalError: marshalWorkspaceError,
		Events:       events,
		Shell:        shellBridge,
	})
	if err != nil {
		benchManager.Close()
		_ = dhivehiMgr.Close()
		runner.Close()
		_ = loopback.Close()
		_ = events.Close()
		_ = shellBridge.Close()
		domain.CloseMediaVault()
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}

	// A plugin's outbound requests can never reach Edzet's own RPC server either.
	pluginManager.Net().BlockLoopbackURL(server.URL())

	browserSyncCtx, stopBrowserSync := context.WithCancel(context.Background())
	browserSyncDone := make(chan struct{})
	electronBackend := electron.NewBackend(server.Shell())
	if bm, bmErr := browser.NewManager(browser.ManagerOptions{
		ResolveFile: domain.ResolveBrowserFile,
		AppDataDir:  dir,
		Backend:     electronBackend,
		CDP:         electronBackend.CDPProvider(),
		OnChanged: func(event browser.ChangedEvent) {
			markerQueue.Enqueue(recorder.MarkerInput{
				Src:   "go",
				Type:  "view_switch",
				Zone:  "workspace",
				Label: "browser:" + event.Operation,
			})
			server.Events().Emit(browser.ChangedEventName, event)
			desktop.EmitBrowserChangedEvents(browserServiceRef.Load(), event, func(name string, payload any) {
				server.Events().Emit(name, payload)
			})
		},
		OnFindResult: func(tabID string, result browser.FindResult) {
			server.Events().Emit(desktop.BrowserFindResultEvent, desktop.BrowserFindResult{
				TabID:              tabID,
				Query:              electronBackend.LastFindQuery(tabID),
				ActiveMatchOrdinal: result.ActiveMatch,
				Matches:            result.Count,
				FinalUpdate:        result.Final,
			})
		},
		OnAnnotation: func(event browser.AnnotationEvent) {
			server.Events().Emit(browser.AnnotationEventName, event)
		},
		DownloadDirProvider: func() string {
			assetsDir, err := domain.AssetsDir()
			if err != nil {
				return ""
			}
			return assetsDir
		},
		OnDownloadCompleted: func(vaultPath, _ string, _ int64) {
			domain.NotifyMediaAdded(vaultPath)
		},
	}); bmErr != nil {
		slog.Warn("embedded browser manager is unavailable on this host", "error", bmErr)
		close(browserSyncDone)
	} else {
		browserManager = bm
		phone.Browser = bm
		if err := browserManager.BlockLoopbackURL(loopback.URL); err != nil {
			slog.Warn("could not block MCP loopback origin in browser URL policy", "error", err)
		}
		if err := browserManager.BlockLoopbackURL(server.URL()); err != nil {
			slog.Warn("could not block RPC loopback origin in browser URL policy", "error", err)
		}
		_ = browserManager.SetPluginEnabled(context.Background(), pluginManager.IsEnabled(plugins.Browser))
		loopback.SetBrowser(browserManager)
		assistant.SetBrowserAccess(func() ai.BrowserAccess {
			if !pluginManager.BrowserEnabled() || !bm.GetSettings().AllowAIAccess {
				return ai.BrowserDisabled
			}
			return ai.BrowserInteractive
		})
		go func(mgr *browser.Manager) {
			defer close(browserSyncDone)
			for {
				select {
				case <-browserSyncCtx.Done():
					return
				case <-browserPluginSyncCh:
					_ = mgr.SetPluginEnabled(browserSyncCtx, pluginManager.IsEnabled(plugins.Browser))
				}
			}
		}(bm)
	}

	// Block Electron's Chromium DevTools Protocol loopback port in both the
	// plugin network proxy and the embedded browser URL policy (at startup via
	// EDZET_CDP_PORT and dynamically when Electron reports shell.cdpReady).
	wireCDPPortBlocking(server.Shell(), pluginManager.Net(), browserManager)

	browserService := desktop.NewBrowserService(coreGate, browserManager)
	browserServiceRef.Store(browserService)
	desktop.AttachBrowserWorkspace(browserService, domain)
	desktop.AttachBrowserEventEmitter(browserService, func(name string, payload any) {
		server.Events().Emit(name, payload)
	})
	desktop.AttachBrowserDefaultHandler(browserService, func(ctx context.Context) (desktop.DefaultBrowserStatus, error) {
		st, err := server.Shell().GetDefaultBrowserStatus(ctx)
		if err != nil {
			return desktop.DefaultBrowserStatus{}, err
		}
		return desktop.DefaultBrowserStatus{
			IsDefault: st.IsDefault,
			Supported: st.Supported,
			Platform:  st.Platform,
		}, nil
	}, func(ctx context.Context) (desktop.SetDefaultBrowserResult, error) {
		res, err := server.Shell().SetAsDefaultBrowser(ctx)
		if err != nil {
			return desktop.SetDefaultBrowserResult{}, err
		}
		return desktop.SetDefaultBrowserResult{
			IsDefault:      res.IsDefault,
			OpenedSettings: res.OpenedSettings,
		}, nil
	})

	recorderManager := recorder.NewManager(dir, nil, func(name string, payload any) {
		server.Events().Emit(name, payload)
		if name == recorder.EventState {
			if st, ok := payload.(recorder.RecorderState); ok {
				desktop.SyncRecorderTray(server.Shell(), st)
			}
		}
	})
	recorderRef.Store(recorderManager)
	if recorderManager.Capabilities().Supported {
		if err := recorderManager.StartMediaServer(); err != nil {
			slog.Warn("recorder preview media server could not start", "error", err)
		} else if mediaURL := recorderManager.MediaBaseURL(); mediaURL != "" {
			pluginManager.Net().BlockLoopbackURL(mediaURL)
			if browserManager != nil {
				if err := browserManager.BlockLoopbackURL(mediaURL); err != nil {
					slog.Warn("could not block recorder media origin in browser URL policy", "error", err)
				}
			}
		}
	}
	loopback.SetRecorder(recorderManager)

	recorderSyncCtx, stopRecorderSync := context.WithCancel(context.Background())
	recorderSyncDone := make(chan struct{})
	go syncRecorderPluginLifecycle(recorderSyncCtx, recorderPluginSyncCh, pluginManager, recorderManager, server.Shell(), recorderSyncDone)

	watchCtx, stopWatching := context.WithCancel(context.Background())
	watchDone := make(chan struct{})
	schedulesReady := make(chan struct{})
	var schedules sync.WaitGroup

	// Defer server.Shutdown before closeWorkspace so LIFO order tears down
	// workspace resources (including browserManager.Close) before closing HTTP/WS.
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	closeWorkspace := sync.OnceFunc(func() {
		phone.Close()
		updates.Close()
		stopBrowserSync()
		<-browserSyncDone
		stopRecorderSync()
		<-recorderSyncDone
		stopWatching()
		<-watchDone
		schedules.Wait()
		if browserManager != nil {
			_ = browserManager.Close()
		}
		markerQueue.Close()
		if recorderManager != nil {
			_ = recorderManager.Close()
			desktop.SyncRecorderTray(server.Shell(), recorder.RecorderState{State: recorder.StateIdle})
		}
		benchManager.Close()
		_ = dhivehiMgr.Close()
		runner.Close()
		_ = loopback.Close()
		domain.CloseMediaVault()
		_ = workspace.Close()
		_ = lease.Close()
	})
	defer closeWorkspace()

	openSingle := func(opts rpc.OpenFileDialogOptions) (string, error) {
		paths, err := server.Shell().OpenFileDialog(context.Background(), opts)
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return paths[0], nil
	}
	saveExport := func(filename string, format export.FormatInfo) (string, error) {
		return server.Shell().SaveFileDialog(context.Background(), rpc.SaveFileDialogOptions{
			Filename:             filename,
			Filters:              makeFileFilters(format.Extension, "*"+format.Extension),
			CanCreateDirectories: true,
		})
	}
	chooseDir := func(title string) (string, error) {
		return openSingle(rpc.OpenFileDialogOptions{
			Title:                title,
			CanChooseFiles:       false,
			CanChooseDirectories: true,
			CanCreateDirectories: true,
		})
	}
	openDataFile := func(title string, exts []string) (string, error) {
		var filters []rpc.FileFilter
		cleaned := make([]string, 0, len(exts))
		for _, ext := range exts {
			ext = strings.TrimPrefix(strings.TrimSpace(ext), ".")
			if ext != "" {
				cleaned = append(cleaned, ext)
			}
		}
		if len(cleaned) > 0 {
			filters = []rpc.FileFilter{{Name: "Data files", Extensions: cleaned}}
		}
		return openSingle(rpc.OpenFileDialogOptions{
			Title:          title,
			Filters:        filters,
			CanChooseFiles: true,
		})
	}

	exportService := desktop.NewExportService(coreGate, exports, saveExport)
	desktop.AttachExportWorkspace(exportService, domain)
	desktop.AttachExportMailMerge(exportService, chooseDir, openDataFile, func(progress desktop.MailMergeProgress) {
		server.Events().Emit(desktop.MailMergeProgressEvent, progress)
	})
	desktop.AttachExportPrinter(exportService, server.Shell().PrintHTML)
	presentationService := desktop.NewPresentationService(coreGate, exports, saveExport, exportService)
	desktop.AttachPresentationDeps(presentationService, domain, pluginManager)
	desktop.AttachPresentationPrinter(presentationService, server.Shell().PrintHTML)
	recorderService := desktop.NewRecorderService(coreGate, recorderManager, pluginManager, saveExport, nil)
	desktop.AttachRecorderShell(recorderService, server.Shell())
	workspaceService := desktop.NewWorkspaceService(coreGate, domain, appearance, func() (string, error) {
		return openSingle(rpc.OpenFileDialogOptions{
			CanChooseFiles:       false,
			CanChooseDirectories: true,
			CanCreateDirectories: true,
		})
	}, func(kind, pattern string) (string, error) {
		return openSingle(rpc.OpenFileDialogOptions{
			CanChooseFiles: true,
			Filters:        makeFileFilters(kind, pattern),
		})
	})

	quitCh := make(chan struct{})
	var triggerQuitOnce sync.Once
	triggerQuit := func() {
		triggerQuitOnce.Do(func() { close(quitCh) })
	}
	requestQuit := func() {
		if server.Shell().Connected() {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = server.Shell().QuitApp(ctx)
				triggerQuit()
			}()
			return
		}
		triggerQuit()
	}

	canClose := desktop.GuardPluginFileClose(workspaceService, func() {
		server.Events().Emit("plugin-file:close")
	}, func(quit bool) {
		if quit {
			requestQuit()
		} else if server.Shell().Connected() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = server.Shell().CloseWindow(ctx)
		}
	})

	services := []any{
		desktop.NewRemoteService(coreGate, phone),
		workspaceService,
		desktop.NewAIService(coreGate, assistant, func() ([]string, error) {
			return server.Shell().OpenFileDialog(context.Background(), rpc.OpenFileDialogOptions{
				CanChooseFiles: true,
				AllowMultiple:  true,
				Filters:        makeFileFilters("Chat attachments", ai.ChatAttachmentFilter()),
			})
		}),
		desktop.NewChatService(coreGate, chats, subagents, sync.OnceFunc(func() { close(schedulesReady) })),
		desktop.NewBenchmarkService(coreGate, benchManager, func() (string, error) {
			return openSingle(rpc.OpenFileDialogOptions{
				CanChooseFiles: true,
				Filters:        makeFileFilters("Images", "*.png;*.jpg;*.jpeg;*.webp"),
			})
		}),
		desktop.NewDhivehiService(coreGate, dhivehiMgr, func() (string, error) {
			return openSingle(rpc.OpenFileDialogOptions{
				CanChooseFiles: true,
				Filters:        makeFileFilters("Dictionary packs", "*.json;*.csv;*.xml"),
			})
		}),
		desktop.NewWritingService(coreGate, domain),
		desktop.NewLibraryService(coreGate, domain),
		desktop.NewSpreadsheetService(coreGate, domain),
		desktop.NewCanvasService(coreGate, domain, exports, saveExport, exportService),
		desktop.NewDesignService(coreGate, domain, exports, saveExport, exportService),
		desktop.NewPluginService(coreGate, pluginManager, crashGuard, safeModeReason, func() (string, error) {
			return openSingle(rpc.OpenFileDialogOptions{
				CanChooseFiles:       false,
				CanChooseDirectories: true,
			})
		}),
		// Plugins reach Go only through this service, with their session token.
		desktop.NewPluginHostService(coreGate, pluginManager, domain),
		desktop.NewSkillsService(coreGate, skillsManager),
		desktop.NewUpdateService(coreGate, domain, requestQuit),
		exportService,
		presentationService,
		browserService,
		recorderService,
	}
	for _, svc := range services {
		if err := server.RegisterService(svc); err != nil {
			return err
		}
	}

	// edzet:// links from the operating system. Only a sign-in that is waiting
	// for its callback accepts one; anything else is dropped.
	server.Shell().HandleNotification("app.openUrl", func(params json.RawMessage) {
		var payload struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(params, &payload); err != nil || strings.TrimSpace(payload.URL) == "" {
			return
		}
		if err := pluginManager.OAuth().HandleURL(payload.URL); err != nil {
			slog.Warn("an edzet:// link was not handled", "error", err)
		}
	})

	// http:// and https:// links when Edzet Electron is the OS default browser.
	wireOpenHTTPURLHandler(server.Shell(), server.Events(), browserManager)

	server.Shell().HandleRequest("window.closing", func(_ context.Context, _ json.RawMessage) (any, error) {
		if runtime.GOOS == "darwin" {
			switch phone.Status().State {
			case "starting", "waiting", "paired", "connected", "disconnected":
				go func() {
					hideCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					_ = server.Shell().HideWindow(hideCtx)
				}()
				return map[string]bool{"allow": false}, nil
			}
		}
		allow := canClose(false)
		if allow && recorderManager != nil && recorderManager.IsRecording() {
			_ = recorderManager.CancelRecording()
			desktop.SyncRecorderTray(server.Shell(), recorder.RecorderState{State: recorder.StateIdle})
		}
		return map[string]bool{"allow": allow}, nil
	})

	server.Shell().HandleRequest("app.beforeQuit", func(_ context.Context, _ json.RawMessage) (any, error) {
		return map[string]bool{"allow": canClose(true)}, nil
	})

	windowResponse := func(name string) func(func(any)) func() {
		return func(receive func(any)) func() {
			return server.Events().On(name, func(ev rpc.Event) {
				if ev.Sender != "" {
					receive(ev.Data)
				}
			})
		}
	}
	phone.Sidebar = remote.SidebarEvents(windowResponse("remote:sidebarState"), server.Events().Emit)
	phone.ModelPreferences = remote.ModelPreferenceEvents(windowResponse("remote:modelPreferenceState"), server.Events().Emit)

	phone.Restore(watchCtx)
	go func() {
		defer close(watchDone)
		domain.WatchVault(watchCtx)
	}()
	if err := lease.Publish(loopback.URL, loopback.Token); err != nil {
		return err
	}
	schedules.Go(func() {
		select {
		case <-watchCtx.Done():
		case <-schedulesReady:
			assistant.RunSchedules(watchCtx)
		}
	})

	// One native window may redeem the core capability, once.
	coreGate.ArmWindow()

	// Emit the startup handshake JSON line to stdout so the Electron launcher
	// learns the loopback HTTP URL, Shell WS URL, and secret without blocking.
	handshakeBytes, err := json.Marshal(server.Handshake())
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(os.Stdout, "%s\n", handshakeBytes); err != nil {
		return err
	}

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	select {
	case <-sigCtx.Done():
	case <-quitCh:
	}

	closeWorkspace()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelShutdown()
	_ = server.Shutdown(shutdownCtx)
	return nil
}

// syncRecorderPluginLifecycle reacts asynchronously to plugin registry changes
// so the pluginManager onChange callback never re-enters pluginManager.mu.
func syncRecorderPluginLifecycle(
	ctx context.Context,
	syncCh <-chan struct{},
	pluginManager *plugins.Manager,
	recorderManager *recorder.Manager,
	shell *rpc.ShellBridge,
	done chan<- struct{},
) {
	defer close(done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-syncCh:
			if pluginManager == nil || pluginManager.RecorderEnabled() {
				continue
			}
			if recorderManager != nil {
				if recorderManager.IsRecording() {
					_ = recorderManager.CancelRecording()
				}
				recorderManager.CancelAllExports()
			}
			if shell != nil {
				desktop.SyncRecorderTray(shell, recorder.RecorderState{State: recorder.StateIdle})
			}
		}
	}
}
