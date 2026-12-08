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
	"sync"

	"edzet/frontend"
	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/desktop"
	"edzet/internal/export"
	"edzet/internal/mcp"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	"edzet/internal/updater"
	"edzet/internal/vault"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// appIcon is the 256 px Edzet logo used by the about box and Linux windows.
//
//go:embed appicon.png
var appIcon []byte

func init() {
	application.RegisterEvent[model.WorkspaceChangedEvent](app.WorkspaceChanged)
	application.RegisterEvent[ai.Event](ai.RunEvent)
	application.RegisterEvent[plugins.ChangedEvent](plugins.Changed)
	application.RegisterEvent[plugins.ToolCallEvent](plugins.ToolCall)
	application.RegisterEvent[skills.ChangedEvent](skills.Changed)
	application.RegisterEvent[updater.Progress](updater.ProgressEvent)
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

	var desktopApp *application.App
	var window *application.WebviewWindow
	domain := app.NewWorkspace(workspace, app.EventPublisher(func(event app.WorkspaceChangedEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(app.WorkspaceChanged, event)
		}
	}))
	if err := domain.InitVault(context.Background()); err != nil {
		_ = workspace.Close()
		_ = lease.Close()
		return err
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
	pluginManager := plugins.NewManager(dir, func(event plugins.ChangedEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(plugins.Changed, event)
			// Plugins ship skills, so any registry change can change the catalog.
			desktopApp.Event.Emit(skills.Changed, skills.ChangedEvent{Operation: "plugins"})
		}
	})
	// A plugin tool called over MCP runs in the webview, where plugins live.
	pluginManager.SetToolDispatcher(func(call plugins.ToolCallEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(plugins.ToolCall, call)
		}
	})
	skillsManager := skills.NewManager(dir, domain.OpenVaultPath, func(event skills.ChangedEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(skills.Changed, event)
		}
	})
	// HTML Design exists only while its plugin is on, and a plugin's skills only
	// while that plugin is on.
	domain.SetHTMLDesign(pluginManager.HTMLDesignEnabled)
	domain.SetOnVaultChange(pluginManager.SetActiveVault)
	domain.SetPluginPacks(pluginManager.PluginTemplates, pluginManager.PluginStyles)
	domain.SetPluginDocumentKinds(pluginManager.ListDocumentKinds)
	if openVault := domain.OpenVaultPath(); openVault != "" {
		pluginManager.SetActiveVault(openVault)
	}
	skillsManager.SetOwnerEnabled(pluginManager.IsEnabled)
	skillsManager.SetPluginSkills(pluginManager.PluginSkills)
	loopback, err := mcp.StartLoopback(domain, exports, pluginManager, skillsManager)
	if err != nil {
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}
	runner := ai.NewRunner(dir, loopback.Grant, func(event ai.Event) { desktopApp.Event.Emit(ai.RunEvent, event) }, workspace)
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
	// Native shells can terminate the process before Run returns. The shutdown hook
	// releases the workspace on native quit, and the defer covers startup errors.
	watchCtx, stopWatching := context.WithCancel(context.Background())
	watchDone := make(chan struct{})
	closeWorkspace := sync.OnceFunc(func() {
		updates.Close()
		stopWatching()
		<-watchDone
		runner.Close()
		_ = loopback.Close()
		_ = workspace.Close()
		_ = lease.Close()
	})
	defer closeWorkspace()
	saveExport := func(filename string, format export.FormatInfo) (string, error) {
		return desktopApp.Dialog.SaveFile().SetFilename(filename).AddFilter(format.Extension, "*"+format.Extension).
			CanCreateDirectories(true).AttachToWindow(window).PromptForSingleSelection()
	}
	exportService := desktop.NewExportService(exports, saveExport)
	options := application.Options{
		Name:        "Edzet",
		Description: "Dhivehi Writing Studio",
		Icon:        appIcon,
		// Wails debug logs include binding arguments such as the OpenRouter key.
		LogLevel:     slog.LevelInfo,
		MarshalError: marshalWorkspaceError,
		ErrorHandler: reportDesktopError,
		OnShutdown:   closeWorkspace,
		Services: []application.Service{
			application.NewService(desktop.NewWorkspaceService(domain, func() (string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
					CanCreateDirectories(true).AttachToWindow(window).PromptForSingleSelection()
			}, func(kind, pattern string) (string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
					AddFilter(kind, pattern).AttachToWindow(window).PromptForSingleSelection()
			})),
			application.NewService(desktop.NewAIService(assistant, func() ([]string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
					AddFilter("Chat attachments", ai.ChatAttachmentFilter()).AttachToWindow(window).PromptForMultipleSelection()
			})),
			application.NewService(desktop.NewWritingService(domain)),
			application.NewService(desktop.NewLibraryService(domain)),
			application.NewService(desktop.NewSpreadsheetService(domain)),
			application.NewService(desktop.NewPluginService(pluginManager, func() (string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
					AttachToWindow(window).PromptForSingleSelection()
			})),
			application.NewService(desktop.NewSkillsService(skillsManager)),
			application.NewService(desktop.NewUpdateService(domain, func() { desktopApp.Quit() })),
			application.NewService(exportService),
			application.NewService(desktop.NewPresentationService(exports, saveExport, exportService)),
		},
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(frontend.Assets),
			Middleware: func(next http.Handler) http.Handler {
				return vault.MediaMiddleware(domain.OpenMediaVault, pluginManager.Middleware(next))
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
	}
	configureWindow(&windowOptions)
	window = desktopApp.Window.NewWithOptions(windowOptions)
	go func() {
		defer close(watchDone)
		domain.WatchVault(watchCtx)
	}()
	if err := lease.Publish(loopback.URL, loopback.Token); err != nil {
		return err
	}
	return desktopApp.Run()
}
