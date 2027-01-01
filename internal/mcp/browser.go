package mcp

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/browser"
	"edzet/internal/browser/trail"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/vault"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Only delegated document readers with an explicit interactive grant may
// issue these additional calls. Keep evaluation, downloads and edits out.
func researchBrowserTool(name string) bool {
	switch name {
	case "edzet_browser_open", "edzet_browser_navigate", "edzet_browser_wait_for", "edzet_browser_act", "edzet_browser_history":
		return true
	}
	return false
}

func (cat *toolCatalog) browserDenied(name string) bool {
	short, ok := strings.CutPrefix(name, "edzet_browser_")
	if !ok {
		return false
	}
	if cat.run != nil {
		switch cat.run.BrowserAccess {
		case ai.BrowserDisabled:
			return true
		case ai.BrowserReadOnly:
			return !readTool("browser_" + short)
		}
	}
	return cat.readOnly && researchBrowserTool(name) && (cat.run == nil || cat.run.Depth == 0 || cat.run.ProjectID == "" || cat.run.BrowserAccess != ai.BrowserInteractive)
}

// One target per child grant, shared by search and full transports.
type browserTargetKey struct{}
type browserRunTarget struct {
	mu            sync.Mutex
	document, tab string
	tabs          map[string]struct{}
}

func (t *browserRunTarget) ownsTab(tabID string) bool {
	if t == nil || tabID == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.tabs[tabID]
	return ok
}

func childTarget(ctx context.Context) *browserRunTarget {
	t, _ := ctx.Value(browserTargetKey{}).(*browserRunTarget)
	return t
}

type browserFileInfo struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type browserStatusInput struct {
	ProfileID      string `json:"profileId,omitempty" jsonschema:"Deprecated no-op; Edzet Browser uses a single default session"`
	ProfileIDSnake string `json:"profile_id,omitempty" jsonschema:"Deprecated no-op; Edzet Browser uses a single default session"`
}

type browserStatusResult struct {
	Files           []browserFileInfo           `json:"files,omitempty"`
	Engine          browser.EngineStatus        `json:"engine"`
	Tabs            []browser.TabState          `json:"tabs"`
	ActiveTabID     string                      `json:"activeTabId,omitempty"`
	AllowAIAccess   bool                        `json:"allowAIAccess"`
	ExtensionPopup  *browser.ExtensionPopupInfo `json:"extensionPopup,omitempty"`
	RecentDownloads []browser.DownloadRecord    `json:"recentDownloads,omitempty"`
}

type browserDiagnosticsInput struct {
	TabID string `json:"tabId,omitempty" jsonschema:"Target browser tab ID; pass the returned id in parallel work"`
}

type browserDiagnosticsResult struct {
	TabID        string                    `json:"tabId"`
	Engine       browser.EngineID          `json:"engine"`
	URL          string                    `json:"url"`
	Issues       []browser.DiagnosticEvent `json:"issues"`
	HasDirtyForm bool                      `json:"hasDirtyForm"`
}

type browserSnapshotOutput struct {
	TabID       string `json:"tabId"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	ContentType string `json:"contentType,omitempty"`
	IsPDF       bool   `json:"isPdf,omitempty"`
	Epoch       uint64 `json:"epoch"`
	Text        string `json:"text,omitempty"`
	Nodes       any    `json:"nodes,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
	CapturedAt  string `json:"capturedAt"`
}

type browserSnapshotInput struct {
	TabID           string `json:"tabId,omitempty" jsonschema:"Target browser tab ID (or an open AI-authorized extension popup tabId from edzet_browser_extension_trigger or edzet_browser_status); omit to target the active webpage tab"`
	TabIDSnake      string `json:"tab_id,omitempty" jsonschema:"Alias for tabId"`
	InteractiveOnly bool   `json:"interactiveOnly,omitempty" jsonschema:"Return only interactive/referenceable accessibility nodes"`
	MaxDepth        int    `json:"maxDepth,omitempty" jsonschema:"Maximum accessibility tree depth"`
	MaxNodes        int    `json:"maxNodes,omitempty" jsonschema:"Maximum accessibility nodes to return"`
	IncludeText     *bool  `json:"includeText,omitempty" jsonschema:"Include bounded visible page text (default true)"`
}

type browserOpenInput struct {
	DocumentID     string  `json:"documentId,omitempty" jsonschema:"Open another tab in this saved Browser file (files[].id from status or documentId from open). Exclusive with newFileTitle."`
	NewFileTitle   *string `json:"newFileTitle,omitempty" jsonschema:"Supply a meaningful topic-specific name (never Untitled browser or Research) to create a separate saved Browser file for a new research stream before opening its first tab. Use once per stream, then pass documentId."`
	URL            string  `json:"url,omitempty" jsonschema:"Initial http://, https://, or about:blank URL"`
	ProfileID      string  `json:"profileId,omitempty" jsonschema:"Deprecated no-op; Edzet Browser uses a single default session"`
	ProfileIDSnake string  `json:"profile_id,omitempty" jsonschema:"Deprecated no-op; Edzet Browser uses a single default session"`
	Background     bool    `json:"background,omitempty" jsonschema:"Default false. Set true only if the user explicitly requests a background tab"`
}

type browserNavigateInput struct {
	TabID string `json:"tabId,omitempty" jsonschema:"Target browser tab ID; pass the returned id in parallel work"`
	URL   string `json:"url" jsonschema:"Destination http://, https://, or about:blank URL"`
}

type browserActInput struct {
	TabID      string   `json:"tabId,omitempty" jsonschema:"Target browser tab ID (or an open AI-authorized extension popup tabId from edzet_browser_extension_trigger or edzet_browser_status)"`
	TabIDSnake string   `json:"tab_id,omitempty" jsonschema:"Alias for tabId"`
	Action     string   `json:"action" jsonschema:"Action to perform: click, fill, type, hover, select, drag, press, or scroll"`
	Ref        string   `json:"ref,omitempty" jsonschema:"aria-ref identifier from edzet_browser_snapshot"`
	Selector   string   `json:"selector,omitempty" jsonschema:"CSS selector target fallback"`
	Text       string   `json:"text,omitempty" jsonschema:"Text to type or fill when action is type or fill"`
	Key        string   `json:"key,omitempty" jsonschema:"Key name or chord when action is press (e.g. Enter, Tab, Escape, Meta+v or Cmd+v on macOS, Control+v on Windows/Linux, Shift+Enter)"`
	Value      string   `json:"value,omitempty" jsonschema:"Option value when action is select (or text fallback when action is fill)"`
	Values     []string `json:"values,omitempty" jsonschema:"Option values when action is select"`
	X          *float64 `json:"x,omitempty" jsonschema:"Optional viewport X coordinate"`
	Y          *float64 `json:"y,omitempty" jsonschema:"Optional viewport Y coordinate"`
	ToRef      string   `json:"toRef,omitempty" jsonschema:"Destination aria-ref when action is drag"`
	ToSelector string   `json:"toSelector,omitempty" jsonschema:"Destination CSS selector when action is drag"`
	ToX        *float64 `json:"toX,omitempty" jsonschema:"Destination viewport X coordinate when action is drag"`
	ToY        *float64 `json:"toY,omitempty" jsonschema:"Destination viewport Y coordinate when action is drag"`
	DeltaX     float64  `json:"deltaX,omitempty" jsonschema:"Horizontal scroll delta"`
	DeltaY     float64  `json:"deltaY,omitempty" jsonschema:"Vertical scroll delta"`
	Button     string   `json:"button,omitempty" jsonschema:"Mouse button: left, right, or middle"`
	Modifiers  []string `json:"modifiers,omitempty" jsonschema:"Keyboard modifiers: Alt, Control, Meta, Shift"`
	Submit     bool     `json:"submit,omitempty" jsonschema:"Press Enter after typing"`
	Epoch      uint64   `json:"epoch,omitempty" jsonschema:"Optional snapshot epoch guard to reject stale refs"`
	TimeoutMs  int      `json:"timeoutMs,omitempty" jsonschema:"Optional action timeout in milliseconds"`
}

type browserWaitForInput struct {
	TabID      string `json:"tabId,omitempty" jsonschema:"Target browser tab ID (or an open AI-authorized extension popup tabId from edzet_browser_extension_trigger or edzet_browser_status)"`
	TabIDSnake string `json:"tab_id,omitempty" jsonschema:"Alias for tabId"`
	Condition  string `json:"condition,omitempty" jsonschema:"Wait condition kind (selector, text, ref, url, url_regex)"`
	Selector   string `json:"selector,omitempty" jsonschema:"CSS selector to wait for"`
	Ref        string `json:"ref,omitempty" jsonschema:"aria-ref to wait for"`
	Text       string `json:"text,omitempty" jsonschema:"Visible page text substring to wait for"`
	URLPattern string `json:"urlPattern,omitempty" jsonschema:"URL substring or regular expression to wait for"`
	TimeoutMs  int    `json:"timeoutMs,omitempty" jsonschema:"Timeout in milliseconds (default 10000)"`
}

type browserEvaluateInput struct {
	TabID         string `json:"tabId,omitempty" jsonschema:"Target browser tab ID (or an open AI-authorized extension popup tabId from edzet_browser_extension_trigger or edzet_browser_status)"`
	TabIDSnake    string `json:"tab_id,omitempty" jsonschema:"Alias for tabId"`
	Expression    string `json:"expression" jsonschema:"JavaScript expression to evaluate in the page context"`
	AwaitPromise  bool   `json:"awaitPromise,omitempty" jsonschema:"Await a returned Promise"`
	ReturnByValue *bool  `json:"returnByValue,omitempty" jsonschema:"Serialize the result as JSON (default true, capped at 64 KB)"`
	TimeoutMs     int    `json:"timeoutMs,omitempty" jsonschema:"Optional evaluation timeout in milliseconds"`
}

type browserResizeInput struct {
	TabID             string  `json:"tabId,omitempty" jsonschema:"Target browser tab ID; pass the returned id in parallel work"`
	Preset            string  `json:"preset,omitempty" jsonschema:"Viewport preset: responsive, desktop, tablet, or mobile"`
	Width             int     `json:"width,omitempty" jsonschema:"Emulated viewport width in CSS pixels"`
	Height            int     `json:"height,omitempty" jsonschema:"Emulated viewport height in CSS pixels"`
	DeviceScaleFactor float64 `json:"deviceScaleFactor,omitempty" jsonschema:"Optional device pixel ratio"`
	Mobile            bool    `json:"mobile,omitempty" jsonschema:"Emulate a mobile viewport"`
}

type browserSetAppearanceInput struct {
	TabID      string `json:"tabId,omitempty" jsonschema:"Target browser tab ID; pass the returned id in parallel work"`
	Appearance string `json:"appearance" jsonschema:"Preferred color scheme: system, light, or dark"`
}

type browserDialogInput struct {
	TabID      string `json:"tabId,omitempty" jsonschema:"Target browser tab ID; pass the returned id in parallel work"`
	Accept     bool   `json:"accept" jsonschema:"True to accept/OK the JavaScript dialog, false to dismiss/Cancel"`
	PromptText string `json:"promptText,omitempty" jsonschema:"Input text for a prompt() dialog"`
}

type browserCloseInput struct {
	TabID      string `json:"tabId,omitempty" jsonschema:"Target browser tab ID (or an open AI-authorized extension popup tabId) to close"`
	TabIDSnake string `json:"tab_id,omitempty" jsonschema:"Alias for tabId"`
}

type browserDownloadInput struct {
	URL        string `json:"url" jsonschema:"http:// or https:// URL of the asset or file to download"`
	TabID      string `json:"tab_id,omitempty" jsonschema:"Optional browser tab ID whose session cookies and Referer should be used; pass the returned id in parallel work"`
	TabIDCamel string `json:"tabId,omitempty" jsonschema:"Alias for tab_id"`
	Filename   string `json:"filename,omitempty" jsonschema:"Optional desired filename (sanitized and saved inside the open vault's .edzet-assets/ folder)"`
}

type browserListAnnotationsInput struct {
	DocumentID string `json:"documentId,omitempty" jsonschema:"Browser workspace document ID (kind: browser); omit to inspect the matching or most recent browser file in the open vault"`
	NodeID     string `json:"nodeId,omitempty" jsonschema:"Optional Trail node ID filter (e.g. n1)"`
}

type browserTrailNode struct {
	ID       string `json:"id"`
	ParentID string `json:"parentId,omitempty"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	Active   bool   `json:"active,omitempty"`
}

type browserListAnnotationsResult struct {
	DocumentID  string                    `json:"documentId"`
	Title       string                    `json:"title"`
	Version     int                       `json:"version"`
	Meta        trail.BrowserSettingsMeta `json:"meta"`
	Nodes       []browserTrailNode        `json:"nodes"`
	Annotations []trail.Annotation        `json:"annotations"`
}

type browserAddAnnotationInput struct {
	DocumentID   string `json:"documentId,omitempty" jsonschema:"Browser workspace document ID (kind: browser); omit to target the matching or most recent browser file in the open vault"`
	NodeID       string `json:"nodeId,omitempty" jsonschema:"Trail node ID to attach the annotation to; defaults to the file's active node"`
	Body         string `json:"body" jsonschema:"Annotation note body text"`
	Quote        string `json:"quote,omitempty" jsonschema:"Optional highlighted quote text"`
	Selector     string `json:"selector,omitempty" jsonschema:"Optional CSS selector anchoring the annotation to a DOM element"`
	ElementLabel string `json:"elementLabel,omitempty" jsonschema:"Optional human-readable element label"`
	Exact        string `json:"exact,omitempty" jsonschema:"Optional exact anchor text"`
	Prefix       string `json:"prefix,omitempty" jsonschema:"Optional preceding text context"`
	Suffix       string `json:"suffix,omitempty" jsonschema:"Optional following text context"`
	Color        string `json:"color,omitempty" jsonschema:"Highlight color: amber, blue, green, rose, or violet (default amber)"`
	PageLevel    *bool  `json:"pageLevel,omitempty" jsonschema:"Mark as a page-level note (defaults to true when no selector, quote, or exact text is provided)"`
}

type browserAddAnnotationResult struct {
	DocumentID string           `json:"documentId"`
	Version    int              `json:"version"`
	Annotation trail.Annotation `json:"annotation"`
}

type browserExtensionsListInput struct{}

type browserExtensionItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	AllowAIChat bool   `json:"allow_ai_chat"`
	HasPopup    bool   `json:"has_popup"`
	HasOptions  bool   `json:"has_options"`
}

type browserExtensionsListResult struct {
	Extensions []browserExtensionItem `json:"extensions"`
}

type browserExtensionTriggerInput struct {
	ExtensionID      string `json:"extension_id,omitempty" jsonschema:"Chrome extension ID from edzet_browser_extensions_list"`
	ExtensionIDCamel string `json:"extensionId,omitempty" jsonschema:"Alias for extension_id"`
}

func pickBrowserTabID(primary, fallback string) string {
	if trimmed := strings.TrimSpace(primary); trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(fallback)
}

func resolveBrowserTabID(ctx context.Context, mgr *browser.Manager, tabID string) (string, error) {
	trimmed := strings.TrimSpace(tabID)
	if browser.IsExtensionPopupTabID(trimmed) {
		return trimmed, nil
	}
	if trimmed == "" {
		if t := childTarget(ctx); t != nil {
			t.mu.Lock()
			trimmed = t.tab
			t.mu.Unlock()
			if trimmed == "" {
				return "", browser.NewError(model.ErrValidation, "pass tabId or open a research tab first")
			}
		}
	}
	if trimmed == "" {
		trimmed = mgr.ActiveTabID()
	}
	if trimmed != "" {
		if run, ok := ai.GrantOptionsFromContext(ctx); ok && run.ProjectID != "" {
			tab, err := mgr.GetTab(trimmed)
			if err != nil {
				return "", err
			}
			if tab.ProjectID != run.ProjectID {
				return "", browser.NewError(model.ErrValidation, "browser tab belongs to another project")
			}
		}
		return trimmed, nil
	}
	return "", browser.NewError(model.ErrValidation, "tabId is required (no active browser tab)")
}

func redactTabState(tab browser.TabState) browser.TabState {
	tab.URL = browser.RedactURL(tab.URL)
	if tab.FaviconURL != "" {
		tab.FaviconURL = browser.RedactURL(tab.FaviconURL)
	}
	if tab.Dialog != nil && tab.Dialog.URL != "" {
		d := *tab.Dialog
		d.URL = browser.RedactURL(d.URL)
		tab.Dialog = &d
	}
	return tab
}

// browserProjectFolder resolves the project ID and folder path a browser tool
// targets and reports whether it is a background sidebar project (different
// from the foreground open folder).
func browserProjectFolder(ctx context.Context, w *app.Workspace) (projectID string, folderPath string, isBackground bool, err error) {
	if w == nil {
		return "", "", false, &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
	}
	opened, openErr := w.GetOpenFolder(ctx)
	if run, ok := ai.GrantOptionsFromContext(ctx); ok && run.ProjectID != "" {
		if openErr == nil && opened.Workspace.ID == run.ProjectID {
			return opened.Workspace.ID, opened.Path, false, nil
		}
		sidebarFolder, err := w.SidebarFolder(ctx, run.ProjectID)
		if err != nil {
			return "", "", false, browser.NewError(model.ErrValidation, "open the matching project before browsing")
		}
		return sidebarFolder.Workspace.ID, sidebarFolder.Path, true, nil
	}
	if openErr != nil {
		return "", "", false, openErr
	}
	return opened.Workspace.ID, opened.Path, false, nil
}

// browserProject resolves the project a browser tool targets and reports
// whether it is a background sidebar project (different from the foreground
// open folder).
func browserProject(ctx context.Context, w *app.Workspace) (projectID string, isBackground bool, err error) {
	projectID, _, isBackground, err = browserProjectFolder(ctx, w)
	return projectID, isBackground, err
}

func resolveBrowserFile(ctx context.Context, w *app.Workspace, mgr *browser.Manager, docID string) (app.BrowserFileDocument, error) {
	if w == nil {
		return app.BrowserFileDocument{}, &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
	}
	if err := mgr.EnsureAIAccess(); err != nil {
		return app.BrowserFileDocument{}, err
	}
	project, _, err := browserProject(ctx, w)
	if err != nil {
		return app.BrowserFileDocument{}, err
	}
	if t := childTarget(ctx); t != nil && docID == "" {
		t.mu.Lock()
		docID = t.document
		t.mu.Unlock()
	}
	if trimmed := strings.TrimSpace(docID); trimmed != "" {
		doc, err := w.GetBrowserFile(ctx, trimmed)
		if err == nil && doc.ProjectID != project {
			return app.BrowserFileDocument{}, browser.NewError(model.ErrValidation, "browser file belongs to another project")
		}
		return doc, err
	}
	files, err := w.ListBrowserFiles(ctx, project)
	if err != nil {
		return app.BrowserFileDocument{}, err
	}
	if len(files) == 0 {
		return app.BrowserFileDocument{}, &model.Error{Code: model.ErrNotFound, Message: "no browser workspace files found in the open vault"}
	}

	// A URL can occur in several browser files. Use the native tab's binding.
	if mgr != nil && mgr.ActiveTabID() != "" {
		if tab, err := mgr.GetTab(mgr.ActiveTabID()); err == nil && tab.ProjectID == files[0].ProjectID {
			return w.GetBrowserFile(ctx, tab.DocumentID)
		}
	}
	sort.SliceStable(files, func(i, j int) bool {
		return files[i].UpdatedAt > files[j].UpdatedAt
	})
	return w.GetBrowserFile(ctx, files[0].ID)
}

func registerBrowserTools(cat *toolCatalog) {
	if cat.browser == nil {
		return
	}
	const category = "browser"
	mgr := cat.browser
	w := cat.workspace

	tool(cat, category, "browser_status", "Call first for all browsing, web research and source verification inside Edzet. Check engine.installed, engine.state, allowAIAccess, files, tabs, and extensionPopup (present when an AI-authorized Chrome extension popup is currently open, carrying its tabId). Each Browser file supports multiple tabs and saves its own Trail. If unavailable, use permitted built-in web search immediately if available. Empty tabs are normal.", func(ctx context.Context, _ *sdk.CallToolRequest, _ browserStatusInput) (browserStatusResult, error) {
		settings := mgr.GetSettings()
		allowAI := settings.AllowAIAccess
		if !allowAI {
			return browserStatusResult{
				Engine:        mgr.EngineStatus(),
				Tabs:          []browser.TabState{},
				ActiveTabID:   "",
				AllowAIAccess: false,
			}, nil
		}
		run, _ := ai.GrantOptionsFromContext(ctx)
		project := run.ProjectID
		var files []browserFileInfo
		if w != nil {
			resolved, _, err := browserProject(ctx, w)
			if err != nil {
				return browserStatusResult{}, err
			}
			project = resolved
			saved, err := w.ListBrowserFiles(ctx, project)
			if err != nil {
				return browserStatusResult{}, err
			}
			for _, file := range saved {
				files = append(files, browserFileInfo{ID: file.ID, Title: file.Title})
			}
		}
		rawTabs, selected, _ := mgr.TabSnapshot()
		tabs := make([]browser.TabState, 0, len(rawTabs))
		activeID := ""
		for _, t := range rawTabs {
			if t.ProjectID != project {
				continue
			}
			if t.ID == selected {
				activeID = t.ID
			}
			tabs = append(tabs, redactTabState(t))
		}
		var extPopup *browser.ExtensionPopupInfo
		if popup, err := mgr.GetAIExtensionPopup(ctx); err == nil && popup.Open && popup.AllowAIChat && browser.IsExtensionPopupTabID(popup.TabID) {
			popup.URL = browser.RedactURL(popup.URL)
			pCopy := popup
			extPopup = &pCopy
		}
		recentDownloads := mgr.RecentDownloads("", project)
		if len(recentDownloads) > 10 {
			recentDownloads = recentDownloads[:10]
		}
		return browserStatusResult{
			Engine:          mgr.EngineStatus(),
			Tabs:            tabs,
			Files:           files,
			ActiveTabID:     activeID,
			AllowAIAccess:   true,
			ExtensionPopup:  extPopup,
			RecentDownloads: recentDownloads,
		}, nil
	})

	tool(cat, category, "browser_diagnostics", "Inspect sanitized media/codec and page diagnostics and unsaved form state for a browser tab. Read-only.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserDiagnosticsInput) (browserDiagnosticsResult, error) {
		if !mgr.PluginEnabled() {
			return browserDiagnosticsResult{}, browser.NewError(browser.ErrPluginDisabled, "the Browser plugin is disabled")
		}
		if err := mgr.EnsureAIAccess(); err != nil {
			return browserDiagnosticsResult{}, err
		}
		tabID, err := resolveBrowserTabID(ctx, mgr, in.TabID)
		if err != nil {
			return browserDiagnosticsResult{}, err
		}
		if t := childTarget(ctx); t != nil {
			run, hasRun := ai.GrantOptionsFromContext(ctx)
			if (!hasRun || run.BrowserAccess != ai.BrowserReadOnly) && !t.ownsTab(tabID) {
				return browserDiagnosticsResult{}, browser.NewError(model.ErrValidation, "sub-agents may only inspect diagnostics on tabs they opened")
			}
		}
		diag, err := mgr.AgentGetTabDiagnostics(ctx, tabID)
		if err != nil {
			return browserDiagnosticsResult{}, err
		}
		issues := diag.Issues
		if issues == nil {
			issues = []browser.DiagnosticEvent{}
		}
		return browserDiagnosticsResult{
			TabID:        diag.TabID,
			Engine:       diag.Engine,
			URL:          browser.RedactURL(diag.URL),
			Issues:       issues,
			HasDirtyForm: diag.HasDirtyForm,
		}, nil
	})

	tool(cat, category, "browser_snapshot", "Capture a structured accessibility tree with generation-scoped aria-refs and bounded visible text from a browser tab (or an open AI-authorized Chrome extension popup when its tabId from edzet_browser_extension_trigger or edzet_browser_status is passed). Automatically extracts paginated text from open PDF tabs. Read-only.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserSnapshotInput) (browserSnapshotOutput, error) {
		tabID, err := resolveBrowserTabID(ctx, mgr, pickBrowserTabID(in.TabID, in.TabIDSnake))
		if err != nil {
			return browserSnapshotOutput{}, err
		}
		includeText := true
		if in.IncludeText != nil {
			includeText = *in.IncludeText
		}
		res, err := mgr.AgentSnapshot(ctx, tabID, browser.SnapshotOptions{
			InteractiveOnly: in.InteractiveOnly,
			MaxDepth:        in.MaxDepth,
			MaxNodes:        in.MaxNodes,
			IncludeText:     includeText,
		})
		if err != nil {
			return browserSnapshotOutput{}, err
		}
		var nodes any
		if len(res.Nodes) > 0 {
			nodes = res.Nodes
		}
		return browserSnapshotOutput{
			TabID:       res.TabID,
			URL:         browser.RedactURL(res.URL),
			Title:       res.Title,
			ContentType: res.ContentType,
			IsPDF:       res.IsPDF,
			Epoch:       res.Epoch,
			Text:        res.Text,
			Nodes:       nodes,
			Truncated:   res.Truncated,
			CapturedAt:  res.CapturedAt,
		}, nil
	})

	tool(cat, category, "browser_open", "Open and show each source or search engine URL in Edzet Browser (http://, https://, or about:blank). Omit background for normal research, including multiple sources. Use documentId for multiple tabs in a Browser file or newFileTitle for a separate saved Trail per parallel agent. Before browsing, supply a descriptive newFileTitle or reuse a named file by documentId. Only named files can be reused implicitly. Reuse the returned documentId and pass id as tabId. Requires installed engine and AI access.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserOpenInput) (browser.TabState, error) {
		title, id := "", strings.TrimSpace(in.DocumentID)
		if in.NewFileTitle != nil {
			title = strings.TrimSpace(*in.NewFileTitle)
		}
		if (in.DocumentID != "" && id == "") || (in.NewFileTitle != nil && title == "") || (title != "" && id != "") {
			return browser.TabState{}, browser.NewError(model.ErrValidation, "specify either documentId or newFileTitle, without blank values")
		}
		t := childTarget(ctx)
		if t != nil {
			t.mu.Lock()
			defer t.mu.Unlock()
			if title == "" && id == "" {
				id = t.document
				if id == "" {
					return browser.TabState{}, browser.NewError(model.ErrValidation, "start with a descriptive newFileTitle or named documentId")
				}
			}
		}
		opts := browser.OpenTabOptions{
			URL:        in.URL,
			Background: in.Background,
			FromAgent:  true,
			DocumentID: id,
		}
		if w != nil {
			if _, bg, err := browserProject(ctx, w); err == nil && bg {
				opts.Background = true
			}
		}
		if title != "" {
			if err := app.ValidateResearchTitle(title); err != nil {
				return browser.TabState{}, err
			}
			if w == nil {
				return browser.TabState{}, browser.NewError(model.ErrUnavailable, "workspace is unavailable")
			}
			opts.PrepareFile = func(ctx context.Context, project string) (string, string, error) {
				return w.NewBrowserTarget(ctx, project, title)
			}
		}
		tab, err := mgr.OpenTab(ctx, opts)
		if err == nil && t != nil {
			t.document, t.tab = tab.DocumentID, tab.ID
			if t.tabs == nil {
				t.tabs = make(map[string]struct{})
			}
			t.tabs[tab.ID] = struct{}{}
		}
		return tab, err
	})

	tool(cat, category, "browser_navigate", "Navigate an open browser tab to an http://, https://, or about:blank URL. Rejected when AI browser access is disabled or the URL is blocked.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserNavigateInput) (browser.TabState, error) {
		tabID, err := resolveBrowserTabID(ctx, mgr, in.TabID)
		if err != nil {
			return browser.TabState{}, err
		}
		return mgr.AgentNavigate(ctx, tabID, in.URL)
	})

	tool(cat, category, "browser_act", "Perform an interactive action (click, fill, type, hover, select, drag, press, scroll) on a browser tab (or an open AI-authorized Chrome extension popup when its tabId is passed) using an aria-ref from edzet_browser_snapshot, CSS selector, or coordinates. When a click or keypress triggers a browser download into .edzet-assets/, the returned downloads array reports the saved filename, vaultPath, sizeBytes, and state.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserActInput) (browser.ActionResult, error) {
		tabID, err := resolveBrowserTabID(ctx, mgr, pickBrowserTabID(in.TabID, in.TabIDSnake))
		if err != nil {
			return browser.ActionResult{}, err
		}
		beforeSeq := mgr.DownloadSequence()
		res, err := mgr.AgentAct(ctx, tabID, browser.ActionRequest{
			Action:     in.Action,
			Ref:        in.Ref,
			Selector:   in.Selector,
			Text:       in.Text,
			Key:        in.Key,
			Value:      in.Value,
			Values:     in.Values,
			X:          in.X,
			Y:          in.Y,
			ToRef:      in.ToRef,
			ToSelector: in.ToSelector,
			ToX:        in.ToX,
			ToY:        in.ToY,
			DeltaX:     in.DeltaX,
			DeltaY:     in.DeltaY,
			Button:     in.Button,
			Modifiers:  in.Modifiers,
			Submit:     in.Submit,
			Epoch:      in.Epoch,
			TimeoutMs:  in.TimeoutMs,
		})
		if err != nil {
			return browser.ActionResult{}, err
		}
		var initialSettle time.Duration
		switch strings.ToLower(strings.TrimSpace(in.Action)) {
		case "click", "press":
			initialSettle = 150 * time.Millisecond
		}
		if dls := mgr.WaitForDownloadsSince(ctx, beforeSeq, tabID, initialSettle, 1200*time.Millisecond); len(dls) > 0 {
			res.Downloads = dls
		}
		return res, nil
	})

	tool(cat, category, "browser_wait_for", "Wait for a selector, aria-ref, visible text substring, or URL pattern on a browser tab (or an open AI-authorized Chrome extension popup when its tabId is passed) until matched or timeout expires.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserWaitForInput) (operationResult, error) {
		tabID, err := resolveBrowserTabID(ctx, mgr, pickBrowserTabID(in.TabID, in.TabIDSnake))
		if err != nil {
			return operationResult{}, err
		}
		err = mgr.AgentWaitFor(ctx, tabID, browser.WaitRequest{
			Condition:  in.Condition,
			Selector:   in.Selector,
			Ref:        in.Ref,
			Text:       in.Text,
			URLPattern: in.URLPattern,
			TimeoutMs:  in.TimeoutMs,
		})
		return operationResult{OK: err == nil}, err
	})

	tool(cat, category, "browser_evaluate", "Evaluate a bounded JavaScript expression in a browser tab (or an open AI-authorized Chrome extension popup when its tabId is passed; return value serialized as JSON, capped at 64 KB). When evaluation triggers a browser download into .edzet-assets/, the returned downloads array reports the saved file.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserEvaluateInput) (browser.EvalResult, error) {
		tabID, err := resolveBrowserTabID(ctx, mgr, pickBrowserTabID(in.TabID, in.TabIDSnake))
		if err != nil {
			return browser.EvalResult{}, err
		}
		returnByValue := true
		if in.ReturnByValue != nil {
			returnByValue = *in.ReturnByValue
		}
		beforeSeq := mgr.DownloadSequence()
		res, err := mgr.AgentEvaluate(ctx, tabID, browser.EvalRequest{
			Expression:    in.Expression,
			AwaitPromise:  in.AwaitPromise,
			ReturnByValue: returnByValue,
			TimeoutMs:     in.TimeoutMs,
		})
		if err != nil {
			return browser.EvalResult{}, err
		}
		if res.Exception == "" {
			if dls := mgr.WaitForDownloadsSince(ctx, beforeSeq, tabID, 150*time.Millisecond, 1200*time.Millisecond); len(dls) > 0 {
				res.Downloads = dls
			}
		}
		return res, nil
	})

	tool(cat, category, "browser_resize", "Resize or apply a responsive device viewport preset on a browser tab.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserResizeInput) (browser.TabState, error) {
		tabID, err := resolveBrowserTabID(ctx, mgr, in.TabID)
		if err != nil {
			return browser.TabState{}, err
		}
		if err := mgr.SelectAgentTab(ctx, tabID); err != nil {
			return browser.TabState{}, err
		}
		if !browser.AgentBinding(ctx) {
			ctx = browser.WithAgentProject(ctx, "")
		}
		viewport := browser.ViewportSetting{
			Preset:            strings.TrimSpace(in.Preset),
			Width:             in.Width,
			Height:            in.Height,
			DeviceScaleFactor: in.DeviceScaleFactor,
			Mobile:            in.Mobile,
		}
		if viewport.Width == 0 && viewport.Height == 0 {
			switch strings.ToLower(viewport.Preset) {
			case browser.AgentViewportMobile, browser.AgentViewportTablet:
				canonical := browser.ViewportSettingForAgentPreset(viewport.Preset)
				if viewport.DeviceScaleFactor > 0 {
					canonical.DeviceScaleFactor = viewport.DeviceScaleFactor
				}
				viewport = canonical
			case browser.AgentViewportDesktop, "responsive":
				viewport = browser.ViewportSetting{Preset: "responsive"}
			}
		}
		if err := mgr.SetViewport(ctx, tabID, viewport); err != nil {
			return browser.TabState{}, err
		}
		return mgr.GetTab(tabID)
	})

	tool(cat, category, "browser_set_appearance", "Emulate prefers-color-scheme (system, light, or dark) on a browser tab.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserSetAppearanceInput) (browser.TabState, error) {
		tabID, err := resolveBrowserTabID(ctx, mgr, in.TabID)
		if err != nil {
			return browser.TabState{}, err
		}
		if err := mgr.SelectAgentTab(ctx, tabID); err != nil {
			return browser.TabState{}, err
		}
		if !browser.AgentBinding(ctx) {
			ctx = browser.WithAgentProject(ctx, "")
		}
		if err := mgr.SetAppearance(ctx, tabID, browser.Appearance(strings.ToLower(strings.TrimSpace(in.Appearance)))); err != nil {
			return browser.TabState{}, err
		}
		return mgr.GetTab(tabID)
	})

	tool(cat, category, "browser_dialog", "Accept or dismiss an open JavaScript alert, confirm, or prompt dialog on a browser tab. HTTP authentication prompts remain human-only.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserDialogInput) (operationResult, error) {
		tabID, err := resolveBrowserTabID(ctx, mgr, in.TabID)
		if err != nil {
			return operationResult{}, err
		}
		err = mgr.AgentHandleDialog(ctx, tabID, in.Accept, in.PromptText)
		return operationResult{OK: err == nil}, err
	})

	tool(cat, category, "browser_close", "Close an open browser tab (or close an open AI-authorized Chrome extension popup by passing its tabId without touching webpage tabs).", func(ctx context.Context, _ *sdk.CallToolRequest, in browserCloseInput) (operationResult, error) {
		tabID, err := resolveBrowserTabID(ctx, mgr, pickBrowserTabID(in.TabID, in.TabIDSnake))
		if err != nil {
			return operationResult{}, err
		}
		if err := mgr.EnsureAIAccess(); err != nil {
			return operationResult{}, err
		}
		err = mgr.CloseTab(ctx, tabID)
		return operationResult{OK: err == nil}, err
	})

	tool(cat, category, "browser_download", "Download a media asset or file (image, PDF, CSV, video, audio, etc.) from an http:// or https:// URL into the open vault's .edzet-assets/ folder using the active browser tab's session cookies and URL policy (no size cap). Returns its vault path, MIME type, size, and Markdown embed/link.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserDownloadInput) (browser.DownloadResult, error) {
		if err := mgr.EnsureAIAccess(); err != nil {
			return browser.DownloadResult{}, err
		}
		if w == nil {
			return browser.DownloadResult{}, &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
		}
		projectID, folderPath, _, err := browserProjectFolder(ctx, w)
		if err != nil {
			return browser.DownloadResult{}, err
		}
		assetsDir := filepath.Join(folderPath, vault.BrowserAssetsDir)
		tabID := strings.TrimSpace(in.TabID)
		if tabID == "" {
			tabID = strings.TrimSpace(in.TabIDCamel)
		}
		if run, ok := ai.GrantOptionsFromContext(ctx); ok && run.ProjectID != "" {
			if tabID != "" || mgr.ActiveTabID() != "" {
				tabID, err = resolveBrowserTabID(ctx, mgr, tabID)
				if err != nil {
					return browser.DownloadResult{}, err
				}
			}
		}
		res, err := mgr.AgentDownloadAsset(ctx, browser.DownloadRequest{
			URL:       in.URL,
			TabID:     tabID,
			ProjectID: projectID,
			Filename:  in.Filename,
			AssetsDir: assetsDir,
		})
		if err != nil {
			return browser.DownloadResult{}, err
		}
		w.NotifyMediaAddedForProject(projectID, res.VaultPath)
		return res, nil
	})

	tool(cat, category, "browser_list_annotations", "Read the Trail tree and page/element annotations from a kind: browser workspace file (or the active/most recent browser file in the open vault). Read-only.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserListAnnotationsInput) (browserListAnnotationsResult, error) {
		doc, err := resolveBrowserFile(ctx, w, mgr, in.DocumentID)
		if err != nil {
			return browserListAnnotationsResult{}, err
		}
		anns := doc.Document.Annotations
		if nodeFilter := strings.TrimSpace(in.NodeID); nodeFilter != "" {
			anns = doc.Document.AnnotationsForNode(nodeFilter)
		}
		if anns == nil {
			anns = []trail.Annotation{}
		}
		nodes := make([]browserTrailNode, 0, len(doc.Document.Nodes))
		for _, n := range doc.Document.Nodes {
			nodes = append(nodes, browserTrailNode{
				ID:       n.ID,
				ParentID: n.ParentID,
				Title:    n.Title,
				URL:      n.URL,
				Active:   n.Active,
			})
		}
		return browserListAnnotationsResult{
			DocumentID:  doc.ID,
			Title:       doc.Title,
			Version:     doc.Version,
			Meta:        doc.Document.Meta,
			Nodes:       nodes,
			Annotations: anns,
		}, nil
	})

	tool(cat, category, "browser_add_annotation", "Add a page-level or selector-anchored annotation to a kind: browser workspace file.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserAddAnnotationInput) (browserAddAnnotationResult, error) {
		if strings.TrimSpace(in.Body) == "" {
			return browserAddAnnotationResult{}, &model.Error{Code: model.ErrValidation, Message: "annotation body is required"}
		}
		doc, err := resolveBrowserFile(ctx, w, mgr, in.DocumentID)
		if err != nil {
			return browserAddAnnotationResult{}, err
		}
		var added trail.Annotation
		updated, err := w.EditBrowserFile(ctx, doc.ID, doc.Version, func(tdoc *trail.Document) error {
			nodeID := strings.TrimSpace(in.NodeID)
			if nodeID == "" {
				nodeID = tdoc.Meta.ActiveNode
			}
			if nodeID == "" && len(tdoc.Nodes) > 0 {
				nodeID = tdoc.Nodes[0].ID
			}
			if nodeID == "" {
				return &model.Error{Code: model.ErrValidation, Message: "browser workspace has no trail nodes to attach an annotation to"}
			}
			pageLevel := strings.TrimSpace(in.Selector) == "" && strings.TrimSpace(in.Quote) == "" && strings.TrimSpace(in.Exact) == ""
			if in.PageLevel != nil {
				pageLevel = *in.PageLevel
			}
			var addErr error
			added, addErr = tdoc.AddAnnotation(trail.Annotation{
				NodeID:       nodeID,
				Selector:     strings.TrimSpace(in.Selector),
				Exact:        in.Exact,
				ElementLabel: strings.TrimSpace(in.ElementLabel),
				Prefix:       in.Prefix,
				Suffix:       in.Suffix,
				Color:        in.Color,
				PageLevel:    pageLevel,
				Quote:        in.Quote,
				Body:         strings.TrimSpace(in.Body),
			})
			return addErr
		})
		if err != nil {
			return browserAddAnnotationResult{}, err
		}
		return browserAddAnnotationResult{
			DocumentID: updated.ID,
			Version:    updated.Version,
			Annotation: added,
		}, nil
	})

	tool(cat, category, "browser_extensions_list", "List installed Chrome extensions in Edzet Browser with their enabled and allow_ai_chat opt-in status. Read-only.", func(ctx context.Context, _ *sdk.CallToolRequest, _ browserExtensionsListInput) (browserExtensionsListResult, error) {
		items, err := mgr.ListExtensions(ctx)
		if err != nil {
			return browserExtensionsListResult{}, err
		}
		out := make([]browserExtensionItem, 0, len(items))
		for _, item := range items {
			out = append(out, browserExtensionItem{
				ID:          item.ID,
				Name:        item.Name,
				Version:     item.Version,
				Description: item.Description,
				Enabled:     item.Enabled,
				AllowAIChat: item.AllowAIChat,
				HasPopup:    item.HasPopup,
				HasOptions:  item.HasOptions,
			})
		}
		return browserExtensionsListResult{Extensions: out}, nil
	})

	tool(cat, category, "browser_extension_trigger", "Trigger an installed Chrome extension (opening its popup or options page for inspection/interaction) by extension_id. Requires the user to have explicitly enabled Allow AI Chat for that extension in Browser Extensions. Pass the returned tabId to edzet_browser_snapshot, edzet_browser_act, edzet_browser_screenshot, edzet_browser_wait_for, edzet_browser_evaluate, or edzet_browser_close to inspect and interact with the open extension popup.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserExtensionTriggerInput) (browser.ExtensionTriggerResult, error) {
		extID := strings.TrimSpace(in.ExtensionID)
		if extID == "" {
			extID = strings.TrimSpace(in.ExtensionIDCamel)
		}
		if extID == "" {
			return browser.ExtensionTriggerResult{}, browser.NewError(model.ErrValidation, "extension_id is required")
		}
		res, err := mgr.TriggerExtension(ctx, extID)
		if err != nil {
			return browser.ExtensionTriggerResult{}, err
		}
		if res.URL != "" {
			res.URL = browser.RedactURL(res.URL)
		}
		return res, nil
	})

	registerBrowserVisualTools(cat, mgr, w)
	cat.gate(plugins.Browser, browserToolNames...)
}

// The embedded browser is a core desktop capability. Keep the default
// direct catalog and the plugin gate in sync.
var browserToolNames = []string{
	"edzet_browser_status",
	"edzet_browser_diagnostics",
	"edzet_browser_snapshot",
	"edzet_browser_screenshot",
	"edzet_browser_inspect_elements",
	"edzet_browser_history",
	"edzet_browser_clip_to_canvas",
	"edzet_browser_open",
	"edzet_browser_navigate",
	"edzet_browser_act",
	"edzet_browser_wait_for",
	"edzet_browser_evaluate",
	"edzet_browser_resize",
	"edzet_browser_set_appearance",
	"edzet_browser_dialog",
	"edzet_browser_close",
	"edzet_browser_download",
	"edzet_browser_list_annotations",
	"edzet_browser_add_annotation",
	"edzet_browser_extensions_list",
	"edzet_browser_extension_trigger",
}
