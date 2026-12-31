package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/browser"
	"edzet/internal/canvas"
	"edzet/internal/model"
	"edzet/internal/vault"
)

const (
	maxInlineScreenshotBytes = 8 << 20 // 8 MiB inline MCP ImageContent cap
	defaultInspectLimit      = 30
	maxInspectLimit          = 100
)

type browserScreenshotClipInput struct {
	X      float64 `json:"x" jsonschema:"Left coordinate in CSS pixels"`
	Y      float64 `json:"y" jsonschema:"Top coordinate in CSS pixels"`
	Width  float64 `json:"width" jsonschema:"Width in CSS pixels"`
	Height float64 `json:"height" jsonschema:"Height in CSS pixels"`
}

type browserScreenshotInput struct {
	TabID              string                      `json:"tabId,omitempty" jsonschema:"Target browser tab ID (or an open AI-authorized extension popup tabId from edzet_browser_extension_trigger or edzet_browser_status); defaults to the active browser tab"`
	TabIDSnake         string                      `json:"tab_id,omitempty" jsonschema:"Alias for tabId"`
	Selector           string                      `json:"selector,omitempty" jsonschema:"CSS selector of a specific DOM element to capture"`
	Ref                string                      `json:"ref,omitempty" jsonschema:"aria-ref from edzet_browser_snapshot to capture"`
	Clip               *browserScreenshotClipInput `json:"clip,omitempty" jsonschema:"Explicit CSS-pixel region {x, y, width, height} to capture"`
	FullPage           bool                        `json:"fullPage,omitempty" jsonschema:"Capture the full scrollable page (Chromium only; cannot combine with selector, ref, or clip)"`
	Padding            float64                     `json:"padding,omitempty" jsonschema:"Optional padding around an element capture in CSS pixels (0 to 200)"`
	ScrollIntoView     *bool                       `json:"scrollIntoView,omitempty" jsonschema:"Scroll target element into view before capturing (default true for selector/ref)"`
	Format             string                      `json:"format,omitempty" jsonschema:"Image format: png (default) or jpeg"`
	Quality            int                         `json:"quality,omitempty" jsonschema:"JPEG quality 1 to 100 (default 85)"`
	IncludeAnnotations bool                        `json:"includeAnnotations,omitempty" jsonschema:"Include Edzet annotation overlay pins in the capture (default false)"`
	Epoch              uint64                      `json:"epoch,omitempty" jsonschema:"Optional snapshot epoch guard to reject stale refs"`
	SaveToVault        *bool                       `json:"saveToVault,omitempty" jsonschema:"Save the captured screenshot into the open vault's assets/ folder (defaults to true when writable, false in read-only mode)"`
	Filename           string                      `json:"filename,omitempty" jsonschema:"Optional base filename when saving to vault assets/"`
}

type browserScreenshotResult struct {
	TabID         string                  `json:"tabId"`
	DocumentID    string                  `json:"documentId,omitempty"`
	URL           string                  `json:"url"`
	Title         string                  `json:"title"`
	Engine        browser.EngineID        `json:"engine"`
	TargetKind    string                  `json:"targetKind"`
	Selector      string                  `json:"selector,omitempty"`
	Ref           string                  `json:"ref,omitempty"`
	ElementLabel  string                  `json:"elementLabel,omitempty"`
	Clip          *browser.ScreenshotClip `json:"clip,omitempty"`
	Width         int                     `json:"width"`
	Height        int                     `json:"height"`
	MIMEType      string                  `json:"mimeType"`
	Bytes         int                     `json:"bytes"`
	VaultPath     string                  `json:"vaultPath,omitempty"`
	MarkdownEmbed string                  `json:"markdownEmbed,omitempty"`
	TrailNodeID   string                  `json:"trailNodeId,omitempty"`
	FaviconURL    string                  `json:"faviconUrl,omitempty"`
	CapturedAt    string                  `json:"capturedAt"`
}

type browserInspectElementsInput struct {
	TabID         string  `json:"tabId,omitempty" jsonschema:"Target browser tab ID (or an open AI-authorized extension popup tabId); defaults to the active browser tab"`
	TabIDSnake    string  `json:"tab_id,omitempty" jsonschema:"Alias for tabId"`
	Selector      string  `json:"selector,omitempty" jsonschema:"Optional CSS selector filter to narrow inspected elements"`
	Kind          string  `json:"kind,omitempty" jsonschema:"Element category filter: all (default), images, headings, sections, cards, svgs, videos, or interactive"`
	OnlyVisible   *bool   `json:"onlyVisible,omitempty" jsonschema:"Return only visible elements with non-zero bounding boxes (default true)"`
	MinWidth      float64 `json:"minWidth,omitempty" jsonschema:"Minimum bounding box width in CSS pixels"`
	MinHeight     float64 `json:"minHeight,omitempty" jsonschema:"Minimum bounding box height in CSS pixels"`
	Limit         int     `json:"limit,omitempty" jsonschema:"Maximum elements to return (default 30, max 100)"`
	IncludeStyles *bool   `json:"includeStyles,omitempty" jsonschema:"Include computed style summary (backgroundColor, color, fontFamily, fontSize, borderRadius; default true)"`
}

type inspectedElementRect struct {
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Width      float64 `json:"width"`
	Height     float64 `json:"height"`
	InViewport bool    `json:"inViewport"`
}

type inspectedElementStyles struct {
	BackgroundColor string `json:"backgroundColor,omitempty"`
	Color           string `json:"color,omitempty"`
	FontFamily      string `json:"fontFamily,omitempty"`
	FontSize        string `json:"fontSize,omitempty"`
	BorderRadius    string `json:"borderRadius,omitempty"`
}

type inspectedElement struct {
	Selector      string                  `json:"selector"`
	Tag           string                  `json:"tag"`
	Role          string                  `json:"role,omitempty"`
	Label         string                  `json:"label,omitempty"`
	Text          string                  `json:"text,omitempty"`
	Alt           string                  `json:"alt,omitempty"`
	Src           string                  `json:"src,omitempty"`
	NaturalWidth  int                     `json:"naturalWidth,omitempty"`
	NaturalHeight int                     `json:"naturalHeight,omitempty"`
	Rect          inspectedElementRect    `json:"rect"`
	Styles        *inspectedElementStyles `json:"styles,omitempty"`
}

type browserInspectElementsResult struct {
	TabID          string             `json:"tabId"`
	URL            string             `json:"url"`
	Title          string             `json:"title"`
	Engine         browser.EngineID   `json:"engine"`
	ViewportWidth  float64            `json:"viewportWidth"`
	ViewportHeight float64            `json:"viewportHeight"`
	ScrollWidth    float64            `json:"scrollWidth"`
	ScrollHeight   float64            `json:"scrollHeight"`
	TotalMatched   int                `json:"totalMatched"`
	Truncated      bool               `json:"truncated,omitempty"`
	Elements       []inspectedElement `json:"elements"`
}

type browserHistoryInput struct {
	TabID       string `json:"tabId,omitempty" jsonschema:"Target browser tab ID; defaults to the active browser tab"`
	Action      string `json:"action" jsonschema:"History action: back, forward, or reload"`
	IgnoreCache bool   `json:"ignoreCache,omitempty" jsonschema:"Bypass cache when action is reload"`
}

type browserHistoryResult struct {
	OK     bool             `json:"ok"`
	Action string           `json:"action"`
	Tab    browser.TabState `json:"tab"`
}

type browserClipToCanvasInput struct {
	TabID              string                      `json:"tabId,omitempty" jsonschema:"Target browser tab ID; defaults to the active browser tab"`
	Selector           string                      `json:"selector,omitempty" jsonschema:"CSS selector of a specific DOM element to capture"`
	Ref                string                      `json:"ref,omitempty" jsonschema:"aria-ref from edzet_browser_snapshot to capture"`
	Clip               *browserScreenshotClipInput `json:"clip,omitempty" jsonschema:"Explicit CSS-pixel region {x, y, width, height} to capture"`
	FullPage           bool                        `json:"fullPage,omitempty" jsonschema:"Capture the full scrollable page (Chromium only)"`
	Padding            float64                     `json:"padding,omitempty" jsonschema:"Optional padding around an element capture in CSS pixels (0 to 200)"`
	ScrollIntoView     *bool                       `json:"scrollIntoView,omitempty" jsonschema:"Scroll target element into view before capturing (default true for selector/ref)"`
	Format             string                      `json:"format,omitempty" jsonschema:"Image format: png (default) or jpeg"`
	Quality            int                         `json:"quality,omitempty" jsonschema:"JPEG quality 1 to 100 (default 85)"`
	IncludeAnnotations bool                        `json:"includeAnnotations,omitempty" jsonschema:"Include Edzet annotation overlay pins in the capture (default false)"`
	Epoch              uint64                      `json:"epoch,omitempty" jsonschema:"Optional snapshot epoch guard to reject stale refs"`
	Filename           string                      `json:"filename,omitempty" jsonschema:"Optional base filename for the saved image in vault assets/"`

	CanvasID       string   `json:"canvasId,omitempty" jsonschema:"Target existing Canvas document ID (required unless newCanvasTitle is provided)"`
	NewCanvasTitle string   `json:"newCanvasTitle,omitempty" jsonschema:"Create a new Canvas board with this title and place the clip onto it (exclusive with canvasId)"`
	CardMode       string   `json:"cardMode,omitempty" jsonschema:"Card presentation: snapshot (default: url card with snapshotAsset and source link metadata) or media (clean media image card for moodboards)"`
	Title          string   `json:"title,omitempty" jsonschema:"Card title (defaults to captured element label or page title)"`
	Description    string   `json:"description,omitempty" jsonschema:"Optional caption or note attached to the card"`
	X              *float64 `json:"x,omitempty" jsonschema:"Optional world X position (auto-placed cleanly without overlap when omitted)"`
	Y              *float64 `json:"y,omitempty" jsonschema:"Optional world Y position (auto-placed cleanly without overlap when omitted)"`
	Width          *float64 `json:"width,omitempty" jsonschema:"Optional card width in world units (derived from image aspect ratio when omitted)"`
	Height         *float64 `json:"height,omitempty" jsonschema:"Optional card height in world units (derived from image aspect ratio when omitted)"`
	FrameID        string   `json:"frameId,omitempty" jsonschema:"Optional parent frame ID on the target canvas"`
}

type browserClipToCanvasResult struct {
	CanvasID      string `json:"canvasId"`
	CanvasVersion int64  `json:"canvasVersion"`
	ObjectID      string `json:"objectId"`
	CardKind      string `json:"cardKind"`
	FrameID       string `json:"frameId,omitempty"`
	X             float64 `json:"x"`
	Y             float64 `json:"y"`
	Width         float64 `json:"width"`
	Height        float64 `json:"height"`
	VaultPath     string  `json:"vaultPath"`
	ImageWidth    int     `json:"imageWidth"`
	ImageHeight   int     `json:"imageHeight"`
	URL           string  `json:"url"`
	Title         string  `json:"title"`
	TargetKind    string  `json:"targetKind"`
	Selector      string  `json:"selector,omitempty"`
	ElementLabel  string  `json:"elementLabel,omitempty"`
	CapturedAt    string  `json:"capturedAt"`
}

func registerBrowserVisualTools(cat *toolCatalog, mgr *browser.Manager, w *app.Workspace) {
	const category = "browser"

	toolRaw(cat, category, "browser_screenshot", "Capture a visual screenshot of a browser tab's (or an open AI-authorized Chrome extension popup's, when its tabId is passed) viewport, full page (Chromium), specific DOM element (selector or aria-ref), or CSS-pixel clip region. Returns both structured JSON metadata and an inline image for direct visual inspection, and optionally saves the full-resolution image to the open vault's assets/ folder (default true when writable).", func(ctx context.Context, _ *sdk.CallToolRequest, in browserScreenshotInput) (*sdk.CallToolResult, browserScreenshotResult, error) {
		if err := mgr.EnsureAIAccess(); err != nil {
			return nil, browserScreenshotResult{}, err
		}
		tabID, err := resolveBrowserTabID(ctx, mgr, pickBrowserTabID(in.TabID, in.TabIDSnake))
		if err != nil {
			return nil, browserScreenshotResult{}, err
		}
		if t := childTarget(ctx); t != nil {
			run, hasRun := ai.GrantOptionsFromContext(ctx)
			if (!hasRun || run.BrowserAccess != ai.BrowserReadOnly) && !t.ownsTab(tabID) {
				return nil, browserScreenshotResult{}, browser.NewError(model.ErrValidation, "sub-agents may only capture screenshots on tabs they opened")
			}
		}

		run, hasRun := ai.GrantOptionsFromContext(ctx)
		isReadOnly := cat.readOnly || (hasRun && run.BrowserAccess == ai.BrowserReadOnly)
		saveToVault := !isReadOnly
		if in.SaveToVault != nil {
			saveToVault = *in.SaveToVault
		}
		if saveToVault && isReadOnly {
			return nil, browserScreenshotResult{}, browser.NewError(model.ErrValidation, "saveToVault=true is not allowed in read-only mode; pass saveToVault=false to inspect a screenshot without writing to the vault")
		}

		var assetsDir string
		if saveToVault {
			_, folderPath, _, err := browserProjectFolder(ctx, w)
			if err != nil {
				return nil, browserScreenshotResult{}, err
			}
			assetsDir = filepath.Join(folderPath, vault.MediaDir)
		}

		shotOpts := browser.ScreenshotOptions{
			Selector:           in.Selector,
			Ref:                in.Ref,
			FullPage:           in.FullPage,
			Padding:            in.Padding,
			ScrollIntoView:     in.ScrollIntoView,
			Format:             in.Format,
			Quality:            in.Quality,
			IncludeAnnotations: in.IncludeAnnotations,
			Epoch:              in.Epoch,
		}
		if in.Clip != nil {
			shotOpts.Clip = &browser.ScreenshotClip{
				X:      in.Clip.X,
				Y:      in.Clip.Y,
				Width:  in.Clip.Width,
				Height: in.Clip.Height,
			}
		}

		shot, err := mgr.AgentCaptureScreenshot(ctx, tabID, shotOpts)
		if err != nil {
			return nil, browserScreenshotResult{}, err
		}

		var vaultPath, markdownEmbed string
		if saveToVault {
			vp, savedName, saveErr := mgr.SaveScreenshotToVault(ctx, assetsDir, in.Filename, shot)
			if saveErr != nil {
				return nil, browserScreenshotResult{}, saveErr
			}
			vaultPath = vp
			w.NotifyMediaAdded(vaultPath)
			alt := strings.TrimSpace(shot.ElementLabel)
			if alt == "" {
				alt = strings.TrimSpace(shot.Title)
			}
			if alt == "" {
				alt = savedName
			}
			markdownEmbed = formatScreenshotMarkdown(alt, vaultPath)
		}

		var trailNodeID, faviconURL string
		if !browser.IsExtensionPopupTabID(tabID) {
			trailNodeID, faviconURL = lookupTabTrailMetadata(ctx, w, mgr, tabID)
		}
		out := browserScreenshotResult{
			TabID:         shot.TabID,
			DocumentID:    shot.DocumentID,
			URL:           shot.URL,
			Title:         shot.Title,
			Engine:        shot.Engine,
			TargetKind:    shot.TargetKind,
			Selector:      shot.Selector,
			Ref:           shot.Ref,
			ElementLabel:  shot.ElementLabel,
			Clip:          shot.Clip,
			Width:         shot.Width,
			Height:        shot.Height,
			MIMEType:      shot.MIMEType,
			Bytes:         shot.Bytes,
			VaultPath:     vaultPath,
			MarkdownEmbed: markdownEmbed,
			TrailNodeID:   trailNodeID,
			FaviconURL:    faviconURL,
			CapturedAt:    shot.CapturedAt,
		}

		res, err := buildMultimodalToolResult(out, shot.Data, shot.MIMEType)
		if err != nil {
			return nil, browserScreenshotResult{}, err
		}
		return res, out, nil
	})

	tool(cat, category, "browser_inspect_elements", "Inspect visible visual and structural elements on a browser tab (or an open AI-authorized Chrome extension popup when its tabId is passed) (images, headings, sections, cards, SVGs, videos, interactive controls) with unique CSS selectors ready for edzet_browser_screenshot or edzet_browser_clip_to_canvas, bounding rects, viewport/scroll metrics, and optional computed styles. Read-only.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserInspectElementsInput) (browserInspectElementsResult, error) {
		if err := mgr.EnsureAIAccess(); err != nil {
			return browserInspectElementsResult{}, err
		}
		tabID, err := resolveBrowserTabID(ctx, mgr, pickBrowserTabID(in.TabID, in.TabIDSnake))
		if err != nil {
			return browserInspectElementsResult{}, err
		}
		if t := childTarget(ctx); t != nil {
			run, hasRun := ai.GrantOptionsFromContext(ctx)
			if (!hasRun || run.BrowserAccess != ai.BrowserReadOnly) && !t.ownsTab(tabID) {
				return browserInspectElementsResult{}, browser.NewError(model.ErrValidation, "sub-agents may only inspect elements on tabs they opened")
			}
		}

		kind := strings.ToLower(strings.TrimSpace(in.Kind))
		if kind == "" {
			kind = "all"
		}
		switch kind {
		case "all", "images", "headings", "sections", "cards", "svgs", "videos", "interactive":
		default:
			return browserInspectElementsResult{}, browser.NewError(model.ErrValidation, fmt.Sprintf("unsupported element kind %q", in.Kind))
		}
		if in.Limit < 0 || in.Limit > maxInspectLimit {
			return browserInspectElementsResult{}, browser.NewError(model.ErrValidation, fmt.Sprintf("limit must be between 1 and %d", maxInspectLimit))
		}
		limit := in.Limit
		if limit == 0 {
			limit = defaultInspectLimit
		}
		if math.IsNaN(in.MinWidth) || math.IsInf(in.MinWidth, 0) || in.MinWidth < 0 ||
			math.IsNaN(in.MinHeight) || math.IsInf(in.MinHeight, 0) || in.MinHeight < 0 {
			return browserInspectElementsResult{}, browser.NewError(model.ErrValidation, "minWidth and minHeight must be finite non-negative numbers")
		}
		onlyVisible := true
		if in.OnlyVisible != nil {
			onlyVisible = *in.OnlyVisible
		}
		includeStyles := true
		if in.IncludeStyles != nil {
			includeStyles = *in.IncludeStyles
		}

		script, err := buildInspectElementsJS(strings.TrimSpace(in.Selector), kind, onlyVisible, in.MinWidth, in.MinHeight, limit, includeStyles)
		if err != nil {
			return browserInspectElementsResult{}, err
		}

		evalRes, err := mgr.AgentEvaluate(ctx, tabID, browser.EvalRequest{
			Expression:    script,
			ReturnByValue: true,
			TimeoutMs:     5000,
		})
		if err != nil {
			return browserInspectElementsResult{}, err
		}

		var tabURL, tabTitle string
		tabEngine := browser.EngineChromium
		if browser.IsExtensionPopupTabID(tabID) {
			if popup, pErr := mgr.GetAIExtensionPopup(ctx); pErr == nil && popup.Open && popup.TabID == tabID {
				tabURL = popup.URL
				tabTitle = popup.Title
				if tabTitle == "" {
					tabTitle = popup.Name
				}
			}
		} else {
			tab, err := mgr.GetTab(tabID)
			if err != nil {
				return browserInspectElementsResult{}, err
			}
			tabURL = tab.URL
			tabTitle = tab.Title
			tabEngine = tab.Engine
		}

		var payload struct {
			ViewportWidth  float64            `json:"viewportWidth"`
			ViewportHeight float64            `json:"viewportHeight"`
			ScrollWidth    float64            `json:"scrollWidth"`
			ScrollHeight   float64            `json:"scrollHeight"`
			TotalMatched   int                `json:"totalMatched"`
			Truncated      bool               `json:"truncated"`
			Elements       []inspectedElement `json:"elements"`
			Error          string             `json:"error"`
		}
		if evalRes.Value != nil {
			if raw, mErr := json.Marshal(evalRes.Value); mErr == nil {
				_ = json.Unmarshal(raw, &payload)
			}
		}
		if payload.Error != "" {
			return browserInspectElementsResult{}, browser.NewError(model.ErrValidation, payload.Error)
		}
		if payload.Elements == nil {
			payload.Elements = []inspectedElement{}
		}
		for i := range payload.Elements {
			if payload.Elements[i].Src != "" {
				payload.Elements[i].Src = browser.RedactURL(payload.Elements[i].Src)
			}
		}
		return browserInspectElementsResult{
			TabID:          tabID,
			URL:            browser.RedactURL(tabURL),
			Title:          tabTitle,
			Engine:         tabEngine,
			ViewportWidth:  payload.ViewportWidth,
			ViewportHeight: payload.ViewportHeight,
			ScrollWidth:    payload.ScrollWidth,
			ScrollHeight:   payload.ScrollHeight,
			TotalMatched:   payload.TotalMatched,
			Truncated:      payload.Truncated,
			Elements:       payload.Elements,
		}, nil
	})

	tool(cat, category, "browser_history", "Navigate browser tab history: go back, go forward, or reload (optionally bypassing cache).", func(ctx context.Context, _ *sdk.CallToolRequest, in browserHistoryInput) (browserHistoryResult, error) {
		if err := mgr.EnsureAIAccess(); err != nil {
			return browserHistoryResult{}, err
		}
		action := strings.ToLower(strings.TrimSpace(in.Action))
		switch action {
		case "back", "forward", "reload":
		default:
			return browserHistoryResult{}, browser.NewError(model.ErrValidation, fmt.Sprintf("unsupported history action %q (expected back, forward, or reload)", in.Action))
		}
		tabID, err := resolveBrowserTabID(ctx, mgr, in.TabID)
		if err != nil {
			return browserHistoryResult{}, err
		}
		if t := childTarget(ctx); t != nil && !t.ownsTab(tabID) {
			return browserHistoryResult{}, browser.NewError(model.ErrValidation, "sub-agents may only control history on tabs they opened")
		}
		if err := mgr.SelectAgentTab(ctx, tabID); err != nil {
			return browserHistoryResult{}, err
		}
		switch action {
		case "back":
			err = mgr.GoBack(ctx, tabID)
		case "forward":
			err = mgr.GoForward(ctx, tabID)
		case "reload":
			err = mgr.Reload(ctx, tabID, in.IgnoreCache)
		}
		if err != nil {
			return browserHistoryResult{}, err
		}
		tab, err := mgr.GetTab(tabID)
		if err != nil {
			return browserHistoryResult{}, err
		}
		return browserHistoryResult{
			OK:     true,
			Action: action,
			Tab:    redactTabState(tab),
		}, nil
	})

	toolRaw(cat, category, "browser_clip_to_canvas", "Capture a browser screenshot (viewport, full page, DOM element via selector/ref, or clip region), save it to vault assets/, and pin it onto an existing or new Canvas board with aspect-ratio-preserving sizing, non-overlapping auto-placement, and live workspace following.", func(ctx context.Context, _ *sdk.CallToolRequest, in browserClipToCanvasInput) (*sdk.CallToolResult, browserClipToCanvasResult, error) {
		if err := mgr.EnsureAIAccess(); err != nil {
			return nil, browserClipToCanvasResult{}, err
		}
		if w == nil {
			return nil, browserClipToCanvasResult{}, &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
		}
		canvasID := strings.TrimSpace(in.CanvasID)
		newTitle := strings.TrimSpace(in.NewCanvasTitle)
		if (canvasID == "" && newTitle == "") || (canvasID != "" && newTitle != "") {
			return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrValidation, "specify either canvasId or newCanvasTitle")
		}
		cardMode := strings.ToLower(strings.TrimSpace(in.CardMode))
		if cardMode == "" {
			cardMode = "snapshot"
		}
		if cardMode != "snapshot" && cardMode != "media" {
			return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrValidation, fmt.Sprintf("unsupported cardMode %q (expected snapshot or media)", in.CardMode))
		}
		if in.Width != nil && (math.IsNaN(*in.Width) || math.IsInf(*in.Width, 0) || *in.Width < 24 || *in.Width > 4000) {
			return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrValidation, "width must be between 24 and 4000")
		}
		if in.Height != nil && (math.IsNaN(*in.Height) || math.IsInf(*in.Height, 0) || *in.Height < 24 || *in.Height > 4000) {
			return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrValidation, "height must be between 24 and 4000")
		}
		if in.X != nil && (math.IsNaN(*in.X) || math.IsInf(*in.X, 0)) {
			return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrValidation, "x must be a finite number")
		}
		if in.Y != nil && (math.IsNaN(*in.Y) || math.IsInf(*in.Y, 0)) {
			return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrValidation, "y must be a finite number")
		}

		tabID, err := resolveBrowserTabID(ctx, mgr, in.TabID)
		if err != nil {
			return nil, browserClipToCanvasResult{}, err
		}
		if t := childTarget(ctx); t != nil && !t.ownsTab(tabID) {
			return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrValidation, "sub-agents may only clip screenshots from tabs they opened")
		}

		// Validate canvas & project boundary BEFORE taking the screenshot or writing assets.
		projectID, folderPath, _, err := browserProjectFolder(ctx, w)
		if err != nil {
			return nil, browserClipToCanvasResult{}, err
		}
		var targetCanvas app.CanvasDocument
		if canvasID != "" {
			targetCanvas, err = w.GetCanvas(ctx, canvasID)
			if err != nil {
				return nil, browserClipToCanvasResult{}, err
			}
			if targetCanvas.ProjectID != projectID {
				return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrValidation, "canvas belongs to another project")
			}
			if fid := strings.TrimSpace(in.FrameID); fid != "" {
				frame := findCanvasObject(targetCanvas.Scene, fid)
				if frame == nil {
					return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("frame %q not found on canvas", in.FrameID))
				}
				if frame.Type != canvas.TypeFrame {
					return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrValidation, fmt.Sprintf("object %q is not a canvas frame", in.FrameID))
				}
			}
		} else if strings.TrimSpace(in.FrameID) != "" {
			return nil, browserClipToCanvasResult{}, browser.NewError(model.ErrValidation, "frameId cannot be used with newCanvasTitle")
		}

		assetsDir := filepath.Join(folderPath, vault.MediaDir)

		shotOpts := browser.ScreenshotOptions{
			Selector:           in.Selector,
			Ref:                in.Ref,
			FullPage:           in.FullPage,
			Padding:            in.Padding,
			ScrollIntoView:     in.ScrollIntoView,
			Format:             in.Format,
			Quality:            in.Quality,
			IncludeAnnotations: in.IncludeAnnotations,
			Epoch:              in.Epoch,
		}
		if in.Clip != nil {
			shotOpts.Clip = &browser.ScreenshotClip{
				X:      in.Clip.X,
				Y:      in.Clip.Y,
				Width:  in.Clip.Width,
				Height: in.Clip.Height,
			}
		}

		shot, err := mgr.AgentCaptureScreenshot(ctx, tabID, shotOpts)
		if err != nil {
			return nil, browserClipToCanvasResult{}, err
		}

		vaultPath, _, err := mgr.SaveScreenshotToVault(ctx, assetsDir, in.Filename, shot)
		if err != nil {
			return nil, browserClipToCanvasResult{}, err
		}
		w.NotifyMediaAdded(vaultPath)

		if canvasID == "" {
			targetCanvas, err = w.CreateCanvas(ctx, projectID, nil, newTitle)
			if err != nil {
				return nil, browserClipToCanvasResult{}, err
			}
			canvasID = targetCanvas.ID
		} else {
			// Refresh latest scene & version right before applying ops.
			targetCanvas, err = w.GetCanvas(ctx, canvasID)
			if err != nil {
				return nil, browserClipToCanvasResult{}, err
			}
		}

		var trailNodeID, faviconURL string
		if !browser.IsExtensionPopupTabID(tabID) {
			trailNodeID, faviconURL = lookupTabTrailMetadata(ctx, w, mgr, tabID)
		}
		title := strings.TrimSpace(in.Title)
		if title == "" {
			title = strings.TrimSpace(shot.ElementLabel)
		}
		if title == "" {
			title = strings.TrimSpace(shot.Title)
		}
		if title == "" && shot.URL != "" {
			if u, uErr := url.Parse(shot.URL); uErr == nil && u.Host != "" {
				title = u.Host
			} else {
				title = shot.URL
			}
		}
		if title == "" {
			title = "Browser clip"
		}

		description := strings.TrimSpace(in.Description)
		cardW, cardH := computeClipCardSize(shot.Width, shot.Height, cardMode, description != "")
		if in.Width != nil {
			cardW = math.Round(*in.Width)
		}
		if in.Height != nil {
			cardH = math.Round(*in.Height)
		}

		frameID := strings.TrimSpace(in.FrameID)
		cardX, cardY := computeAutoPlacement(targetCanvas.Scene, frameID, cardW, cardH)
		if in.X != nil {
			cardX = math.Round(*in.X)
		}
		if in.Y != nil {
			cardY = math.Round(*in.Y)
		}

		objectID := "card_" + uuid.NewString()[:8]
		cardTarget := &canvas.CardTarget{
			BrowserDocID: shot.DocumentID,
			TrailNodeID:  trailNodeID,
			FaviconURL:   faviconURL,
			CapturedAt:   shot.CapturedAt,
			Selector:     shot.Selector,
			ElementLabel: shot.ElementLabel,
		}

		var cardObj canvas.Object
		if cardMode == "media" {
			cardTarget.MediaKind = "image"
			cardObj = canvas.Object{
				ID:          objectID,
				Type:        canvas.TypeCard,
				X:           cardX,
				Y:           cardY,
				Width:       cardW,
				Height:      cardH,
				FrameID:     frameID,
				CardKind:    canvas.CardMedia,
				Asset:       vaultPath,
				URL:         shot.URL,
				Title:       title,
				Description: description,
				Target:      cardTarget,
			}
		} else {
			cardTarget.SnapshotAsset = vaultPath
			if description != "" {
				cardTarget.Excerpt = description
			}
			cardObj = canvas.Object{
				ID:          objectID,
				Type:        canvas.TypeCard,
				X:           cardX,
				Y:           cardY,
				Width:       cardW,
				Height:      cardH,
				FrameID:     frameID,
				CardKind:    canvas.CardURL,
				URL:         shot.URL,
				Title:       title,
				Description: description,
				Target:      cardTarget,
			}
		}

		applied, err := w.ApplyCanvasOps(ctx, canvasID, targetCanvas.Version, "", []canvas.Op{
			{Op: canvas.OpAddObject, Object: &cardObj},
		})
		if err != nil {
			return nil, browserClipToCanvasResult{}, err
		}

		out := browserClipToCanvasResult{
			CanvasID:      applied.ID,
			CanvasVersion: applied.Version,
			ObjectID:      objectID,
			CardKind:      cardObj.CardKind,
			FrameID:       frameID,
			X:             cardX,
			Y:             cardY,
			Width:         cardW,
			Height:        cardH,
			VaultPath:     vaultPath,
			ImageWidth:    shot.Width,
			ImageHeight:   shot.Height,
			URL:           shot.URL,
			Title:         title,
			TargetKind:    shot.TargetKind,
			Selector:      shot.Selector,
			ElementLabel:  shot.ElementLabel,
			CapturedAt:    shot.CapturedAt,
		}
		res, err := buildMultimodalToolResult(out, shot.Data, shot.MIMEType)
		if err != nil {
			return nil, browserClipToCanvasResult{}, err
		}
		return res, out, nil
	})
}

func buildMultimodalToolResult(structured any, imgData []byte, imgMIME string) (*sdk.CallToolResult, error) {
	encoded, err := json.Marshal(structured)
	if err != nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "failed to encode tool result"}
	}
	content := []sdk.Content{
		&sdk.TextContent{Text: string(encoded)},
	}
	if previewData, previewMIME := prepareInlineScreenshotPreview(imgData, imgMIME); len(previewData) > 0 && previewMIME != "" {
		content = append(content, &sdk.ImageContent{
			Data:     previewData,
			MIMEType: previewMIME,
		})
	}
	return &sdk.CallToolResult{
		Content:           content,
		StructuredContent: structured,
	}, nil
}

// prepareInlineScreenshotPreview returns an inline PNG or JPEG byte slice guaranteed
// to be <= maxInlineScreenshotBytes (8 MiB) and match http.DetectContentType.
// If the original exceeds 8 MiB, it re-encodes / downscales a JPEG preview while
// leaving the full-resolution file on disk untouched.
func prepareInlineScreenshotPreview(data []byte, mimeType string) ([]byte, string) {
	if len(data) == 0 {
		return nil, ""
	}
	detected := http.DetectContentType(data)
	if (detected == "image/png" || detected == "image/jpeg") && len(data) <= maxInlineScreenshotBytes {
		return data, detected
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		return nil, ""
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ""
	}
	cur := src
	for attempt := 0; attempt < 6; attempt++ {
		var buf bytes.Buffer
		quality := 82
		if attempt >= 2 {
			quality = 74
		}
		if err := jpeg.Encode(&buf, cur, &jpeg.Options{Quality: quality}); err == nil {
			out := buf.Bytes()
			if len(out) <= maxInlineScreenshotBytes && http.DetectContentType(out) == "image/jpeg" {
				return out, "image/jpeg"
			}
		}
		b := cur.Bounds()
		nextW := int(math.Max(1, math.Round(float64(b.Dx())*0.75)))
		nextH := int(math.Max(1, math.Round(float64(b.Dy())*0.75)))
		if nextW == b.Dx() && nextH == b.Dy() {
			break
		}
		cur = downscaleImage(cur, nextW, nextH)
	}
	return nil, ""
}

func downscaleImage(src image.Image, dstW, dstH int) image.Image {
	srcB := src.Bounds()
	srcW := srcB.Dx()
	srcH := srcB.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	if srcW <= 0 || srcH <= 0 {
		return dst
	}
	for y := 0; y < dstH; y++ {
		sy := srcB.Min.Y + (y*srcH)/dstH
		for x := 0; x < dstW; x++ {
			sx := srcB.Min.X + (x*srcW)/dstW
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

func formatScreenshotMarkdown(alt, vaultPath string) string {
	cleanAlt := strings.NewReplacer("[", `\[`, "]", `\]`, "\n", " ", "\r", " ").Replace(strings.TrimSpace(alt))
	if cleanAlt == "" {
		cleanAlt = "Screenshot"
	}
	name := strings.TrimPrefix(vaultPath, "assets/")
	var encoded strings.Builder
	for i := 0; i < len(name); i++ {
		b := name[i]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') ||
			b == '-' || b == '_' || b == '.' || b == '~' || b >= 0x80 {
			encoded.WriteByte(b)
		} else {
			fmt.Fprintf(&encoded, "%%%02X", b)
		}
	}
	return fmt.Sprintf("![%s](assets/%s)", cleanAlt, encoded.String())
}

func lookupTabTrailMetadata(ctx context.Context, w *app.Workspace, mgr *browser.Manager, tabID string) (trailNodeID, faviconURL string) {
	tab, err := mgr.GetTab(tabID)
	if err != nil {
		return "", ""
	}
	if tab.FaviconURL != "" {
		faviconURL = browser.RedactURL(tab.FaviconURL)
	}
	if w != nil && strings.TrimSpace(tab.DocumentID) != "" {
		if bdoc, gErr := w.GetBrowserFile(ctx, tab.DocumentID); gErr == nil {
			if bdoc.Document.Meta.ActiveNode != "" {
				trailNodeID = bdoc.Document.Meta.ActiveNode
			} else if len(bdoc.Document.Nodes) > 0 {
				trailNodeID = bdoc.Document.Nodes[len(bdoc.Document.Nodes)-1].ID
			}
		}
	}
	return trailNodeID, faviconURL
}

func findCanvasObject(scene canvas.Scene, id string) *canvas.Object {
	for i := range scene.Objects {
		if scene.Objects[i].ID == id {
			return &scene.Objects[i]
		}
	}
	return nil
}

func computeClipCardSize(imgW, imgH int, cardMode string, hasCaption bool) (float64, float64) {
	if imgW <= 0 || imgH <= 0 {
		if cardMode == "media" {
			return 280, 210
		}
		return 320, 224
	}
	ratio := float64(imgW) / float64(imgH)
	var cardW float64
	switch {
	case imgW < 240 && imgH < 240:
		cardW = math.Max(180, math.Min(280, float64(imgW)))
	case ratio >= 2.0:
		cardW = 400
	case ratio >= 1.2:
		cardW = 340
	case ratio >= 0.85:
		cardW = 300
	default:
		cardW = 260
	}
	imgFrameH := cardW / ratio
	if imgFrameH < 100 {
		imgFrameH = 100
	} else if imgFrameH > 480 {
		imgFrameH = 480
	}
	chromeH := 34.0
	if cardMode == "snapshot" && hasCaption {
		chromeH += 36.0
	}
	cardH := math.Max(120, math.Round(imgFrameH+chromeH))
	return math.Round(cardW), cardH
}

func computeAutoPlacement(scene canvas.Scene, frameID string, cardW, cardH float64) (float64, float64) {
	const gap = 24.0
	if frameID != "" {
		if frame := findCanvasObject(scene, frameID); frame != nil {
			padX := 24.0
			padTop := 48.0
			var siblings []canvas.Object
			for _, obj := range scene.Objects {
				if obj.FrameID == frameID && obj.ID != frameID {
					siblings = append(siblings, obj)
				}
			}
			if len(siblings) == 0 {
				return math.Round(frame.X + padX), math.Round(frame.Y + padTop)
			}
			maxRight := frame.X + padX
			topY := frame.Y + padTop
			for _, sib := range siblings {
				r := sib.X + sib.Width
				if r > maxRight {
					maxRight = r
				}
			}
			candX := maxRight + gap
			candY := topY
			if frame.Width > 0 && candX+cardW > frame.X+frame.Width-padX {
				maxBottom := frame.Y + padTop
				for _, sib := range siblings {
					b := sib.Y + sib.Height
					if b > maxBottom {
						maxBottom = b
					}
				}
				candX = frame.X + padX
				candY = maxBottom + gap
			}
			return math.Round(candX), math.Round(candY)
		}
	}

	if len(scene.Objects) == 0 {
		return 120, 120
	}
	minY := math.Inf(1)
	maxRight := math.Inf(-1)
	for _, obj := range scene.Objects {
		if obj.Type == canvas.TypeConnector {
			continue
		}
		if obj.Y < minY {
			minY = obj.Y
		}
		if obj.X+obj.Width > maxRight {
			maxRight = obj.X + obj.Width
		}
	}
	if math.IsInf(minY, 1) || math.IsInf(maxRight, -1) {
		return 120, 120
	}
	return math.Round(maxRight + 48), math.Round(minY)
}

func buildInspectElementsJS(selector, kind string, onlyVisible bool, minW, minH float64, limit int, includeStyles bool) (string, error) {
	cfgJSON, err := json.Marshal(map[string]any{
		"selector":      selector,
		"kind":          kind,
		"onlyVisible":   onlyVisible,
		"minWidth":      minW,
		"minHeight":     minH,
		"limit":         limit,
		"includeStyles": includeStyles,
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`(() => {
  const cfg = %s;
  const OVERLAY_ID = 'edzet-annotation-overlay-root';
  const vw = window.innerWidth || document.documentElement.clientWidth || 0;
  const vh = window.innerHeight || document.documentElement.clientHeight || 0;
  const sw = Math.max(document.documentElement.scrollWidth || 0, document.body ? document.body.scrollWidth || 0 : 0, vw);
  const sh = Math.max(document.documentElement.scrollHeight || 0, document.body ? document.body.scrollHeight || 0 : 0, vh);

  const kindSelectors = {
    all: 'img, picture, figure, svg, video, canvas, h1, h2, h3, header, main, section, article, aside, nav, [role="banner"], [role="main"], [role="region"], [role="article"], [class*="card"], [class*="hero"], [class*="grid"], button, a[href]',
    images: 'img, picture, figure',
    headings: 'h1, h2, h3, h4, [role="heading"]',
    sections: 'header, main, section, article, aside, footer, nav, [role="banner"], [role="main"], [role="region"]',
    cards: 'article, figure, [class*="card"], [class*="tile"], [class*="panel"], [class*="item"], [role="article"]',
    svgs: 'svg',
    videos: 'video, iframe[src*="youtube"], iframe[src*="vimeo"]',
    interactive: 'a[href], button, input, select, textarea, [role="button"], [role="link"]'
  };

  const query = cfg.selector ? cfg.selector : (kindSelectors[cfg.kind] || kindSelectors.all);
  let nodeList;
  try {
    nodeList = document.querySelectorAll(query);
  } catch (e) {
    return { error: 'invalid CSS selector: ' + String((e && e.message) || e) };
  }

  function cssEscape(str) {
    if (typeof CSS !== 'undefined' && typeof CSS.escape === 'function') return CSS.escape(str);
    return String(str).replace(/([^\w-])/g, '\\$1');
  }

  function uniqueSelector(el) {
    if (!el || el.nodeType !== 1) return '';
    if (el.id) {
      const idSel = '#' + cssEscape(el.id);
      try {
        if (document.querySelectorAll(idSel).length === 1) return idSel;
      } catch (_) {}
    }
    const testId = el.getAttribute('data-testid') || el.getAttribute('data-test-id');
    if (testId) {
      const attrSel = '[data-testid="' + testId.replace(/"/g, '\\"') + '"]';
      try {
        if (document.querySelectorAll(attrSel).length === 1) return attrSel;
      } catch (_) {}
    }
    const parts = [];
    let cur = el;
    let depth = 0;
    while (cur && cur.nodeType === 1 && depth < 6) {
      const tag = cur.tagName.toLowerCase();
      if (tag === 'html' || tag === 'body') {
        parts.unshift(tag);
        break;
      }
      if (cur.id) {
        const idSel = '#' + cssEscape(cur.id);
        parts.unshift(idSel);
        const candidate = parts.join(' > ');
        try {
          if (document.querySelectorAll(candidate).length === 1) return candidate;
        } catch (_) {}
        break;
      }
      let seg = tag;
      const parent = cur.parentElement;
      if (parent) {
        let sameTag = 0;
        let idx = 0;
        for (let i = 0; i < parent.children.length; i++) {
          const sib = parent.children[i];
          if (sib.tagName === cur.tagName) {
            sameTag++;
            if (sib === cur) idx = sameTag;
          }
        }
        if (sameTag > 1 && idx > 0) seg += ':nth-of-type(' + idx + ')';
      }
      parts.unshift(seg);
      const candidate = parts.join(' > ');
      try {
        if (document.querySelectorAll(candidate).length === 1) return candidate;
      } catch (_) {}
      cur = parent;
      depth++;
    }
    return parts.join(' > ');
  }

  const out = [];
  let matched = 0;
  for (let i = 0; i < nodeList.length; i++) {
    const el = nodeList[i];
    if (!el || el.nodeType !== 1) continue;
    if (el.id === OVERLAY_ID || (el.closest && el.closest('#' + OVERLAY_ID))) continue;
    const rect = el.getBoundingClientRect();
    const cs = typeof getComputedStyle === 'function' ? getComputedStyle(el) : null;
    const visible = rect.width > 0 && rect.height > 0 && (!cs || (cs.display !== 'none' && cs.visibility !== 'hidden' && cs.opacity !== '0'));
    if (cfg.onlyVisible && !visible) continue;
    if (rect.width < cfg.minWidth || rect.height < cfg.minHeight) continue;

    matched++;
    if (out.length >= cfg.limit) continue;

    const tag = el.tagName.toLowerCase();
    const role = el.getAttribute('role') || '';
    const alt = el.getAttribute('alt') || '';
    const ariaLabel = el.getAttribute('aria-label') || el.getAttribute('title') || '';
    const rawText = (el.innerText || el.textContent || '').replace(/\s+/g, ' ').trim();
    const text = rawText.slice(0, 120);
    const label = (ariaLabel || alt || rawText.slice(0, 64) || (el.id ? tag + '#' + el.id : tag)).slice(0, 80);
    let src = '';
    if (tag === 'img' || tag === 'video' || tag === 'iframe') {
      src = el.currentSrc || el.getAttribute('src') || '';
      if (src && !/^https?:\/\//i.test(src) && !/^data:/i.test(src)) {
        try { src = new URL(src, document.baseURI).href; } catch (_) {}
      }
      if (/^data:/i.test(src)) src = 'data:...';
    }
    const inViewport = rect.bottom > 0 && rect.right > 0 && rect.top < vh && rect.left < vw;
    const item = {
      selector: uniqueSelector(el),
      tag: tag,
      rect: {
        x: Math.round(rect.left * 10) / 10,
        y: Math.round(rect.top * 10) / 10,
        width: Math.round(rect.width * 10) / 10,
        height: Math.round(rect.height * 10) / 10,
        inViewport: inViewport
      }
    };
    if (role) item.role = role;
    if (label) item.label = label;
    if (text && text !== label) item.text = text;
    if (alt) item.alt = alt.slice(0, 120);
    if (src) item.src = src.slice(0, 300);
    if (tag === 'img' && el.naturalWidth) {
      item.naturalWidth = el.naturalWidth;
      item.naturalHeight = el.naturalHeight || 0;
    }
    if (cfg.includeStyles && cs) {
      const st = {};
      if (cs.backgroundColor && cs.backgroundColor !== 'rgba(0, 0, 0, 0)' && cs.backgroundColor !== 'transparent') st.backgroundColor = cs.backgroundColor;
      if (cs.color) st.color = cs.color;
      if (cs.fontFamily) st.fontFamily = cs.fontFamily.slice(0, 80);
      if (cs.fontSize) st.fontSize = cs.fontSize;
      if (cs.borderRadius && cs.borderRadius !== '0px') st.borderRadius = cs.borderRadius;
      if (Object.keys(st).length > 0) item.styles = st;
    }
    out.push(item);
  }
  return {
    viewportWidth: vw,
    viewportHeight: vh,
    scrollWidth: sw,
    scrollHeight: sh,
    totalMatched: matched,
    truncated: matched > out.length,
    elements: out
  };
})()`, string(cfgJSON)), nil
}
