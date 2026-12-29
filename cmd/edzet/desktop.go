//go:build (darwin && cgo) || windows || (linux && (cgo || purego))

// The desktop app runs on macOS (AppKit and WebKit through cgo), Windows
// (WebView2, no cgo) and Linux (GTK and WebKitGTK through cgo or the purego
// loader). desktop_<os>.go supplies the per-platform window options.

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"

	"edzet/frontend"
	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/benchmark"
	"edzet/internal/browser"
	"edzet/internal/browser/cef"
	"edzet/internal/browser/webkit"
	"edzet/internal/chat"
	"edzet/internal/desktop"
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

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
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

// appIcon is the 256 px Edzet logo used by the about box and Linux windows.
//
//go:embed appicon.png
var appIcon []byte

func init() {
	application.RegisterEvent[app.DesignRenderNotice](app.DesignRenderEvent)
	application.RegisterEvent[mcp.AppearanceNotice](mcp.AppearanceEvent)
	application.RegisterEvent[model.WorkspaceChangedEvent](app.WorkspaceChanged)
	application.RegisterEvent[ai.Event](ai.RunEvent)
	application.RegisterEvent[ai.Event](mcp.FollowEvent)
	application.RegisterEvent[plugins.ChangedEvent](plugins.Changed)
	application.RegisterEvent[plugins.ToolCallEvent](plugins.ToolCall)
	application.RegisterEvent[plugins.ProviderCallEvent](plugins.ProviderCall)
	application.RegisterEvent[plugins.ProviderCancelEvent](plugins.ProviderCancel)
	application.RegisterEvent[skills.ChangedEvent](skills.Changed)
	application.RegisterEvent[updater.Progress](updater.ProgressEvent)
	application.RegisterEvent[benchmark.ProgressEvent](benchmark.ProgressEventName)
	application.RegisterEvent[dhivehi.ProgressEvent](dhivehi.ProgressEventName)
	application.RegisterEvent[chat.Changed](chat.ChangedEvent)
	application.RegisterEvent[chat.SubagentChanged](chat.SubagentEvent)
	application.RegisterEvent[browser.ChangedEvent](browser.ChangedEventName)
	application.RegisterEvent[browser.EngineProgress](browser.EngineProgressEventName)
	application.RegisterEvent[browser.AnnotationEvent](browser.AnnotationEventName)
	application.RegisterEvent[desktop.BrowserEnginesStatus](desktop.BrowserEnginesEvent)
	application.RegisterEvent[desktop.BrowserDiagnosticEvent](desktop.BrowserDiagnosticsEvent)
	application.RegisterEvent[desktop.BrowserEngineSwitchRequest](desktop.BrowserSwitchRequestEvent)
	application.RegisterEvent[desktop.BrowserEngineStatus](desktop.BrowserStatusEvent)
	application.RegisterEvent[desktop.BrowserEngineProgress](desktop.BrowserProgressEvent)
	application.RegisterEvent[desktop.BrowserTabList](desktop.BrowserTabsEvent)
	application.RegisterEvent[desktop.BrowserTab](desktop.BrowserTabUpdatedEvent)
	application.RegisterEvent[desktop.BrowserFindResult](desktop.BrowserFindResultEvent)
	application.RegisterEvent[desktop.BrowserSettings](desktop.BrowserSettingsEvent)
	application.RegisterEvent[desktop.MailMergeProgress](desktop.MailMergeProgressEvent)
	application.RegisterEvent[recorder.RecorderState](recorder.EventState)
	application.RegisterEvent[recorder.ExportProgressEvent](recorder.EventExportProgress)
}

// providerHost lets the AI runner call the plugin providers in the webview.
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

// reportDesktopError prints Wails errors to stderr, which production builds
// otherwise discard, and surfaces fatal ones (for example GTK or WebView2
// missing at runtime) in a native dialog where the platform supports one.
func reportDesktopError(err error) {
	var fatal *application.FatalError
	if errors.As(err, &fatal) && fatal.Unwrap() != nil {
		// Show the cause without the Wails crash-report banner.
		fmt.Fprintln(os.Stderr, "Edzet:", fatal.Unwrap())
		reportStartupError(fatal.Unwrap())
		return
	}
	fmt.Fprintln(os.Stderr, "Edzet:", err)
}

func runDesktop() error {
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

	adoptWebStorage()
	if err := cef.InstallAppProtocolHook(); err != nil {
		slog.Warn("macOS CefAppProtocol hook could not be installed", "error", err)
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

	var phone *remote.Manager
	var desktopApp *application.App
	var window *application.WebviewWindow
	var browserManager *browser.Manager
	var browserService *desktop.BrowserService
	var recorderManager *recorder.Manager
	var recorderTray *recorderTrayController
	domain := app.NewWorkspace(workspace, app.EventPublisher(func(event app.WorkspaceChangedEvent) {
		if phone != nil {
			if event.Operation == "open_folder" || event.Operation == "remove_folder_card" || event.Operation == "update_project" {
				phone.FolderOpened(context.Background())
			}
			phone.NotifyWorkspaceChanged(event)
		}
		if recorderManager != nil && recorderManager.IsRecording() {
			recorderManager.RecordGoMarker(recorder.MarkerInput{
				Src:   "go",
				Type:  "view_switch",
				Zone:  "workspace",
				Label: event.Operation,
			})
		}
		if desktopApp != nil {
			desktopApp.Event.Emit(app.WorkspaceChanged, event)
		}
	}))
	if err := domain.InitVault(context.Background()); err != nil {
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}
	phone = remote.NewManager(domain, func(ctx context.Context, projectID, documentID string) error {
		if runtime.GOOS == "darwin" && ctx.Err() == nil && !window.IsVisible() {
			window.Show()
		}
		return navigateRemote(ctx, desktopApp.Event, projectID, documentID)
	}, safeMode, remote.ListenLocal, remote.NewPairingStore(dir))
	phone.SwitchProject = func(ctx context.Context, path string) (model.OpenFolder, error) {
		if runtime.GOOS == "darwin" && ctx.Err() == nil && window != nil && !window.IsVisible() {
			window.Show()
		}
		if desktopApp == nil {
			return model.OpenFolder{}, errors.New("desktop unavailable")
		}
		return switchProjectRemote(ctx, desktopApp.Event, domain, path)
	}
	updates := updater.New(updater.Options{Progress: func(progress updater.Progress) {
		if desktopApp != nil {
			desktopApp.Event.Emit(updater.ProgressEvent, progress)
		}
	}})
	domain.SetUpdater(updates)
	go updates.CleanUp()
	exports := app.NewExports(domain, dir)
	// Registry changes made over MCP reach the open webview through this event.
	browserPluginSyncCh := make(chan struct{}, 1)
	var pluginManager *plugins.Manager
	pluginManager = plugins.NewManager(dir, func(event plugins.ChangedEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(plugins.Changed, event)
			// Plugins ship skills, so any registry change can change the catalog.
			desktopApp.Event.Emit(skills.Changed, skills.ChangedEvent{Operation: "plugins"})
		}
		if event.PluginID == "" || event.PluginID == plugins.Browser {
			select {
			case browserPluginSyncCh <- struct{}{}:
			default:
			}
		}
		if (event.PluginID == "" || event.PluginID == plugins.Recorder) && pluginManager != nil && !pluginManager.RecorderEnabled() {
			if recorderManager != nil {
				if recorderManager.IsRecording() {
					_ = recorderManager.CancelRecording()
				}
				if c, ok := any(recorderManager).(interface{ CancelAllExports() }); ok {
					c.CancelAllExports()
				}
			}
			if recorderTray != nil {
				recorderTray.Destroy()
			}
		}
	})
	// A plugin tool called over MCP runs in the webview, where plugins live.
	pluginManager.SetToolDispatcher(func(call plugins.ToolCallEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(plugins.ToolCall, call)
		}
	})
	// Plugins open links and sign-in pages in the system browser, http and https only.
	pluginManager.OAuth().SetBrowser(func(target string) error {
		if desktopApp == nil {
			return errors.New("the desktop app is not ready")
		}
		return desktopApp.Browser.OpenURL(target)
	})
	if safeMode {
		pluginManager.SetSafeMode(true)
	}
	// The OpenRouter key of earlier versions moves to the plugin's secrets
	// before any plugin loads.
	pluginManager.MigrateOpenRouterKey()
	skillsManager := skills.NewManager(dir, domain.OpenVaultPath, func(event skills.ChangedEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(skills.Changed, event)
		}
	})
	// HTML Design exists only while its plugin is on, and a plugin's skills only
	// while that plugin is on. Standalone stdio MCP wires the same way.
	mcp.WirePlugins(domain, pluginManager, skillsManager)
	designBridge := app.NewDesignRenderBridge(func(notice app.DesignRenderNotice) {
		if desktopApp != nil {
			desktopApp.Event.Emit(app.DesignRenderEvent, notice)
		}
	})
	domain.SetDesignRenderer(designBridge)
	loopback, err := mcp.StartLoopback(domain, exports, pluginManager, skillsManager)
	if err != nil {
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}
	appearance := mcp.NewAppearanceBridge(func(notice mcp.AppearanceNotice) {
		if desktopApp != nil {
			desktopApp.Event.Emit(mcp.AppearanceEvent, notice)
		}
	})
	loopback.SetAppearance(appearance)
	loopback.SetFollow(func(event ai.Event) {
		if phone != nil {
			phone.NotifyFollow(event)
		}
		if recorderManager != nil && recorderManager.IsRecording() {
			markerType := "tool_start"
			if event.Status == "Done" || event.Status == "Failed" {
				markerType = "tool_end"
			}
			recorderManager.RecordGoMarker(recorder.MarkerInput{
				Src:   "go",
				Type:  markerType,
				Zone:  "workspace",
				RunID: event.RunID,
				Tool:  event.ToolName,
			})
		}
		if desktopApp != nil {
			desktopApp.Event.Emit(mcp.FollowEvent, event)
		}
	})
	// A plugin's outbound requests can never reach Edzet's own MCP server.
	pluginManager.Net().BlockLoopbackURL(loopback.URL)
	runner := ai.NewRunner(dir, loopback.Grant, func(event ai.Event) {
		if phone != nil {
			phone.NotifyRunEvent(event)
		}
		if recorderManager != nil {
			tapAIRunMarker(recorderManager, event)
		}
		desktopApp.Event.Emit(ai.RunEvent, event)
	}, workspace)
	// Plugin AI providers run in the webview. Go keeps the run, its tool grant
	// and the redaction of the plugin's secrets.
	pluginManager.SetProviderDispatcher(func(call plugins.ProviderCallEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(plugins.ProviderCall, call)
		}
	}, func(cancel plugins.ProviderCancelEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(plugins.ProviderCancel, cancel)
		}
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
		if desktopApp != nil {
			desktopApp.Event.Emit(chat.ChangedEvent, event)
		}
	})
	chats.SetDefaultSkillsForKind(skillsManager.DefaultSkillsForKind)
	subagents := app.NewSubagents(chats, runner, func(event chat.SubagentChanged) {
		if phone != nil {
			phone.NotifySubagentChanged(event)
		}
		if desktopApp != nil {
			desktopApp.Event.Emit(chat.SubagentEvent, event)
		}
	})
	assistant.SetChats(chats, subagents)
	assistant.SetOnThreadRunEnded(phone.OnThreadRunEnded)
	phone.SetSubagents(subagents)
	phone.ConfigureChat(chats, phoneAssistant{assistant, func(ctx context.Context, scope ai.Scope) error {
		if desktopApp == nil {
			return errors.New("desktop unavailable")
		}
		return requestDesktop(ctx, desktopApp.Event, scope.ProjectID, scope.DocumentID, true)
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
		if desktopApp != nil {
			desktopApp.Event.Emit(benchmark.ProgressEventName, event)
		}
	})
	dhivehiMgr, err := dhivehi.NewManager(dir, func(event dhivehi.ProgressEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(dhivehi.ProgressEventName, event)
		}
	})
	if err != nil {
		_ = loopback.Close()
		domain.CloseMediaVault()
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}
	dhivehiMgr.SetCompleter(desktop.NewDhivehiCompleter(runner))
	loopback.SetDhivehi(dhivehiMgr)
	browserSyncCtx, stopBrowserSync := context.WithCancel(context.Background())
	browserSyncDone := make(chan struct{})
	backends := browserBackends()
	findQueryForTab := func(tabID string) string {
		for _, reg := range backends {
			if q, ok := reg.Backend.(interface{ LastFindQuery(string) string }); ok {
				if query := q.LastFindQuery(tabID); query != "" {
					return query
				}
			}
		}
		return ""
	}
	if bm, bmErr := browser.NewManager(browser.ManagerOptions{
		ResolveFile:          domain.ResolveBrowserFile,
		AppDataDir:           dir,
		Backends:             backends,
		ContentRulesCompiler: webkit.CompileAdBlockRules,
		ParentWindowHandleProvider: func() uintptr {
			if window == nil {
				return 0
			}
			return uintptr(window.NativeWindow())
		},
		OnChanged: func(event browser.ChangedEvent) {
			if recorderManager != nil && recorderManager.IsRecording() {
				recorderManager.RecordGoMarker(recorder.MarkerInput{
					Src:   "go",
					Type:  "view_switch",
					Zone:  "workspace",
					Label: "browser:" + event.Operation,
				})
			}
			if desktopApp != nil {
				desktopApp.Event.Emit(browser.ChangedEventName, event)
				desktop.EmitBrowserChangedEvents(browserService, event, func(name string, payload any) {
					desktopApp.Event.Emit(name, payload)
				})
			}
		},
		OnEngineProgress: func(progress browser.EngineProgress) {
			if desktopApp != nil {
				desktopApp.Event.Emit(browser.EngineProgressEventName, progress)
				desktopApp.Event.Emit(desktop.BrowserProgressEvent, desktop.MapBrowserEngineProgress(progress))
			}
		},
		OnFindResult: func(tabID string, result browser.FindResult) {
			if desktopApp != nil {
				desktopApp.Event.Emit(desktop.BrowserFindResultEvent, desktop.BrowserFindResult{
					TabID:              tabID,
					Query:              findQueryForTab(tabID),
					ActiveMatchOrdinal: result.ActiveMatch,
					Matches:            result.Count,
					FinalUpdate:        result.Final,
				})
			}
		},
		OnAnnotation: func(event browser.AnnotationEvent) {
			if desktopApp != nil {
				desktopApp.Event.Emit(browser.AnnotationEventName, event)
			}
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
	browserService = desktop.NewBrowserService(coreGate, browserManager)
	desktop.AttachBrowserWorkspace(browserService, domain)
	desktop.AttachBrowserEventEmitter(browserService, func(name string, payload any) {
		if desktopApp != nil {
			desktopApp.Event.Emit(name, payload)
		}
	})
	recorderManager = recorder.NewManager(dir, nil, func(name string, payload any) {
		if name == recorder.EventState {
			if st, ok := payload.(recorder.RecorderState); ok && recorderTray != nil {
				recorderTray.Sync(st)
			}
		}
		if desktopApp != nil {
			desktopApp.Event.Emit(name, payload)
		}
	})
	recorderTray = newRecorderTrayController(recorderManager)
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
	// Native shells can terminate the process before Run returns. The shutdown hook
	// releases the workspace on native quit, and the defer covers startup errors.
	watchCtx, stopWatching := context.WithCancel(context.Background())
	watchDone := make(chan struct{})
	schedulesReady := make(chan struct{})
	var schedules sync.WaitGroup
	closeWorkspace := sync.OnceFunc(func() {
		phone.Close()
		updates.Close()
		stopBrowserSync()
		<-browserSyncDone
		stopWatching()
		<-watchDone
		schedules.Wait()
		if browserManager != nil {
			_ = browserManager.Close()
		}
		if recorderTray != nil {
			recorderTray.Destroy()
		}
		if recorderManager != nil {
			_ = recorderManager.Close()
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
	saveExport := func(filename string, format export.FormatInfo) (string, error) {
		return desktopApp.Dialog.SaveFile().SetFilename(filename).AddFilter(format.Extension, "*"+format.Extension).
			CanCreateDirectories(true).AttachToWindow(window).PromptForSingleSelection()
	}
	chooseDir := func(title string) (string, error) {
		d := desktopApp.Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
			CanCreateDirectories(true).AttachToWindow(window)
		if title != "" {
			d.SetTitle(title)
		}
		return d.PromptForSingleSelection()
	}
	openDataFile := func(title string, exts []string) (string, error) {
		d := desktopApp.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
			AttachToWindow(window)
		if title != "" {
			d.SetTitle(title)
		}
		if len(exts) > 0 {
			patterns := make([]string, 0, len(exts))
			for _, ext := range exts {
				ext = strings.TrimPrefix(strings.TrimSpace(ext), ".")
				if ext != "" {
					patterns = append(patterns, "*."+ext)
				}
			}
			if len(patterns) > 0 {
				d.AddFilter("Data files", strings.Join(patterns, ";"))
			}
		}
		return d.PromptForSingleSelection()
	}
	exportService := desktop.NewExportService(coreGate, exports, saveExport)
	recorderService := desktop.NewRecorderService(coreGate, recorderManager, pluginManager, saveExport, nil)
	desktop.AttachExportWorkspace(exportService, domain)
	desktop.AttachExportMailMerge(exportService, chooseDir, openDataFile, func(progress desktop.MailMergeProgress) {
		if desktopApp != nil {
			desktopApp.Event.Emit(desktop.MailMergeProgressEvent, progress)
		}
	})
	presentationService := desktop.NewPresentationService(coreGate, exports, saveExport, exportService)
	desktop.AttachPresentationDeps(presentationService, domain, pluginManager)
	workspaceService := desktop.NewWorkspaceService(coreGate, domain, appearance, func() (string, error) {
		return desktopApp.Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
			CanCreateDirectories(true).AttachToWindow(window).PromptForSingleSelection()
	}, func(kind, pattern string) (string, error) {
		return desktopApp.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
			AddFilter(kind, pattern).AttachToWindow(window).PromptForSingleSelection()
	})
	canClose := desktop.GuardPluginFileClose(workspaceService, func() {
		desktopApp.Event.Emit("plugin-file:close")
	}, func(quit bool) {
		if quit {
			desktopApp.Quit()
		} else {
			window.Close()
		}
	})
	options := application.Options{
		ShouldQuit:  func() bool { return canClose(true) },
		Name:        "Edzet",
		Description: "Dhivehi Writing Studio",
		Icon:        appIcon,
		// Wails debug logs include binding arguments such as plugin secrets.
		LogLevel:     slog.LevelInfo,
		MarshalError: marshalWorkspaceError,
		ErrorHandler: reportDesktopError,
		OnShutdown:   closeWorkspace,
		Services: []application.Service{
			application.NewService(desktop.NewRemoteService(coreGate, phone)),
			application.NewService(workspaceService),
			application.NewService(desktop.NewAIService(coreGate, assistant, func() ([]string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
					AddFilter("Chat attachments", ai.ChatAttachmentFilter()).AttachToWindow(window).PromptForMultipleSelection()
			})),
			application.NewService(desktop.NewChatService(coreGate, chats, subagents, sync.OnceFunc(func() { close(schedulesReady) }))),
			application.NewService(desktop.NewBenchmarkService(coreGate, benchManager, func() (string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
					AddFilter("Images", "*.png;*.jpg;*.jpeg;*.webp").AttachToWindow(window).PromptForSingleSelection()
			})),
			application.NewService(desktop.NewDhivehiService(coreGate, dhivehiMgr, func() (string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
					AddFilter("Dictionary packs", "*.json;*.csv;*.xml").AttachToWindow(window).PromptForSingleSelection()
			})),
			application.NewService(desktop.NewWritingService(coreGate, domain)),
			application.NewService(desktop.NewLibraryService(coreGate, domain)),
			application.NewService(desktop.NewSpreadsheetService(coreGate, domain)),
			application.NewService(desktop.NewCanvasService(coreGate, domain, exports, saveExport, exportService)),
			application.NewService(desktop.NewDesignService(coreGate, domain, exports, saveExport, exportService)),
			application.NewService(desktop.NewPluginService(coreGate, pluginManager, crashGuard, safeModeReason, func() (string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
					AttachToWindow(window).PromptForSingleSelection()
			})),
			// Plugins reach Go only through this service, with their session token.
			application.NewService(desktop.NewPluginHostService(coreGate, pluginManager, domain)),
			application.NewService(desktop.NewSkillsService(coreGate, skillsManager)),
			application.NewService(desktop.NewUpdateService(coreGate, domain, func() { desktopApp.Quit() })),
			application.NewService(exportService),
			application.NewService(presentationService),
			application.NewService(browserService),
			application.NewService(recorderService),
		},
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(frontend.Assets),
			Middleware: func(next http.Handler) http.Handler {
				// The gate comes first, ahead of the Wails runtime transport. Plugin
				// data and network I/O are served under /edzet-plugin-io/, by session token.
				pluginIO := pluginManager.Data().Middleware(pluginManager.Net().Middleware(pluginManager.Middleware(next)))
				return coreGate.Middleware(designBridge.MediaMiddleware(vault.MediaMiddlewareWithOpener(domain.OpenMediaFile, pluginIO)))
			},
		},
	}
	configurePlatform(&options, dir)
	desktopApp = application.New(options)
	windowOptions := application.WebviewWindowOptions{
		Title:     "Edzet",
		Width:     1080,
		Height:    760,
		MinWidth:  640,
		MinHeight: 480,
		URL:       "/",
		Permissions: map[application.PermissionType]application.Permission{
			application.PermissionClipboardRead: application.PermissionAllow,
			application.PermissionMicrophone:    application.PermissionAllow,
		},
	}
	// edzet:// links from the operating system. Only a sign-in that is waiting
	// for its callback accepts one; anything else is dropped.
	desktopApp.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl, func(event *application.ApplicationEvent) {
		if err := pluginManager.OAuth().HandleURL(event.Context().URL()); err != nil {
			slog.Warn("an edzet:// link was not handled", "error", err)
		}
	})
	configureWindow(&windowOptions)
	// One native window may redeem the core capability, once.
	coreGate.ArmWindow()
	window = desktopApp.Window.NewWithOptions(windowOptions)
	recorderManager.SetWindowProvider(func() uintptr {
		if window == nil {
			return 0
		}
		return uintptr(window.NativeWindow())
	})
	recorderTray.Attach(desktopApp, window)
	windowResponse := func(name string) func(func(any)) func() {
		return func(receive func(any)) func() {
			return desktopApp.Event.On(name, func(event *application.CustomEvent) {
				if event.Sender != "" && event.Sender == window.Name() {
					receive(event.Data)
				}
			})
		}
	}
	phone.Sidebar = remote.SidebarEvents(windowResponse("remote:sidebarState"), desktopApp.Event.Emit)
	phone.ModelPreferences = remote.ModelPreferenceEvents(windowResponse("remote:modelPreferenceState"), desktopApp.Event.Emit)
	if runtime.GOOS == "darwin" {
		// Wails shows hidden windows again on Dock reopen. Cmd-Q still quits.
		window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
			switch phone.Status().State {
			case "starting", "waiting", "paired", "connected", "disconnected":
				event.Cancel()
				window.Hide()
			}
		})
	}
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if event.IsCancelled() {
			return
		}
		if !canClose(false) {
			event.Cancel()
			return
		}
		if recorderManager != nil && recorderManager.IsRecording() {
			_ = recorderManager.CancelRecording()
		}
		if recorderTray != nil {
			recorderTray.Destroy()
		}
	})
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
	return desktopApp.Run()
}
