package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/browser"
	"edzet/internal/canvas"
	"edzet/internal/model"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type visualStubBrowserBackend struct {
	*mcpStubBrowserBackend
	pngData       []byte
	lastShotOpts  browser.ScreenshotOptions
	backCount     int
	forwardCount  int
	reloadCount   int
	lastReloadIC  bool
}

func newVisualStubBrowserBackend(t *testing.T, w, h int) *visualStubBrowserBackend {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 28, G: 132, B: 96, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return &visualStubBrowserBackend{
		mcpStubBrowserBackend: newMCPStubBrowserBackend(),
		pngData:               buf.Bytes(),
	}
}

func (b *visualStubBrowserBackend) GoBack(_ context.Context, _ string) error {
	b.backCount++
	return nil
}

func (b *visualStubBrowserBackend) GoForward(_ context.Context, _ string) error {
	b.forwardCount++
	return nil
}

func (b *visualStubBrowserBackend) Reload(_ context.Context, _ string, ignoreCache bool) error {
	b.reloadCount++
	b.lastReloadIC = ignoreCache
	return nil
}

func (b *visualStubBrowserBackend) CaptureScreenshot(_ context.Context, tabID string, opts browser.ScreenshotOptions) (browser.ScreenshotResult, error) {
	b.lastShotOpts = opts
	st := b.tabs[tabID]
	label := "Page Viewport"
	if opts.Selector != "" {
		label = "Hero Card"
	} else if opts.Ref != "" {
		label = "CTA Button"
	}
	return browser.ScreenshotResult{
		TabID:        tabID,
		URL:          st.URL,
		Title:        st.Title,
		Engine:       browser.EngineChromium,
		Format:       "png",
		MIMEType:     "image/png",
		Data:         b.pngData,
		Selector:     opts.Selector,
		Ref:          opts.Ref,
		ElementLabel: label,
	}, nil
}

func (b *visualStubBrowserBackend) Evaluate(_ context.Context, _ string, req browser.EvalRequest) (browser.EvalResult, error) {
	if strings.Contains(req.Expression, "kindSelectors") {
		return browser.EvalResult{
			Type: "object",
			Value: map[string]any{
				"viewportWidth":  1280.0,
				"viewportHeight": 800.0,
				"scrollWidth":    1280.0,
				"scrollHeight":   2400.0,
				"totalMatched":   2,
				"truncated":      false,
				"elements": []map[string]any{
					{
						"selector":      "#hero-card",
						"tag":           "article",
						"role":          "article",
						"label":         "Hero Card",
						"text":          "Design system showcase",
						"rect":          map[string]any{"x": 40.0, "y": 80.0, "width": 600.0, "height": 300.0, "inViewport": true},
						"styles":        map[string]any{"backgroundColor": "rgb(255, 255, 255)", "color": "rgb(24, 24, 27)", "fontSize": "16px"},
					},
					{
						"selector":      "#hero-img",
						"tag":           "img",
						"label":         "Preview Photo",
						"alt":           "Preview Photo",
						"src":           "https://cdn.example.com/photo.png?token=secret-img-tok",
						"naturalWidth":  1200,
						"naturalHeight": 600,
						"rect":          map[string]any{"x": 40.0, "y": 100.0, "width": 600.0, "height": 300.0, "inViewport": true},
					},
				},
			},
		}, nil
	}
	return b.mcpStubBrowserBackend.Evaluate(context.Background(), "", req)
}

func TestBrowserVisualInspectionScreenshotHistoryAndClipToCanvasE2E(t *testing.T) {
	t.Parallel()
	backend := newVisualStubBrowserBackend(t, 600, 300)
	var (
		browserFollowEvents []browser.ChangedEvent
		workspaceFollow     []ai.Event
	)
	loop, _, _ := setupBrowserMCPWithEvents(t, backend, func(ev browser.ChangedEvent) {
		if ev.AgentProjectID != "" {
			browserFollowEvents = append(browserFollowEvents, ev)
		}
	})
	loop.SetFollow(func(ev ai.Event) {
		workspaceFollow = append(workspaceFollow, ev)
	})

	searchSess := overHTTP(t, loop.URL, loop.Token)
	fullSess := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	// 1. Open a browser tab with sensitive query token.
	var opened browser.TabState
	if err := json.Unmarshal(successful(t, searchSess, "browser_open", `{"newFileTitle":"Visual Inspiration","url":"https://design.example.com/gallery?token=super-secret-url"}`), &opened); err != nil {
		t.Fatal(err)
	}

	// 2. Inspect page elements — verify selectors, metrics, styles, URL/src redaction, and live follow.
	browserFollowEvents = nil
	workspaceFollow = nil
	var inspected browserInspectElementsResult
	if err := json.Unmarshal(successful(t, searchSess, "browser_inspect_elements", `{"tabId":"`+opened.ID+`","kind":"cards"}`), &inspected); err != nil {
		t.Fatal(err)
	}
	if len(inspected.Elements) != 2 || inspected.Elements[0].Selector != "#hero-card" || inspected.ViewportWidth != 1280 || inspected.ScrollHeight != 2400 {
		t.Fatalf("unexpected inspect_elements result: %+v", inspected)
	}
	if strings.Contains(inspected.URL, "super-secret-url") || strings.Contains(inspected.Elements[1].Src, "secret-img-tok") {
		t.Fatalf("inspect_elements leaked query secrets: url=%q src=%q", inspected.URL, inspected.Elements[1].Src)
	}
	if len(browserFollowEvents) == 0 {
		t.Fatal("expected edzet_browser_inspect_elements to follow browser tab live")
	}

	// 3. Screenshot an inspected element — verify BOTH TextContent JSON + ImageContent + vault save.
	browserFollowEvents = nil
	workspaceFollow = nil
	shotCallRes := call(t, searchSess, "browser_screenshot", `{"tabId":"`+opened.ID+`","selector":"#hero-card","padding":12,"filename":"hero-showcase"}`)
	if shotCallRes.IsError {
		t.Fatalf("browser_screenshot failed: %+v", shotCallRes)
	}
	if len(shotCallRes.Content) != 2 {
		t.Fatalf("expected 2 content parts (TextContent + ImageContent), got %d", len(shotCallRes.Content))
	}
	txtPart, ok := shotCallRes.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("expected Content[0] TextContent, got %T", shotCallRes.Content[0])
	}
	imgPart, ok := shotCallRes.Content[1].(*sdk.ImageContent)
	if !ok || imgPart.MIMEType != "image/png" || http.DetectContentType(imgPart.Data) != "image/png" {
		t.Fatalf("expected valid PNG ImageContent in Content[1], got %T (%v)", shotCallRes.Content[1], imgPart)
	}
	var shotMeta browserScreenshotResult
	if err := json.Unmarshal([]byte(txtPart.Text), &shotMeta); err != nil {
		t.Fatal(err)
	}
	if shotMeta.TargetKind != "element" || shotMeta.Width != 600 || shotMeta.Height != 300 || !strings.HasPrefix(shotMeta.VaultPath, "assets/") || !strings.Contains(shotMeta.MarkdownEmbed, shotMeta.VaultPath) {
		t.Fatalf("unexpected screenshot metadata: %+v", shotMeta)
	}
	if strings.Contains(shotMeta.URL, "super-secret-url") {
		t.Fatalf("screenshot URL not redacted: %q", shotMeta.URL)
	}
	if len(browserFollowEvents) == 0 {
		t.Fatal("expected edzet_browser_screenshot to follow browser tab live")
	}
	for _, ev := range workspaceFollow {
		if strings.Contains(ev.Arguments, "#hero-card") || strings.Contains(ev.Arguments, "hero-showcase") {
			t.Fatalf("browser_screenshot leaked arguments into desktop follow event: %+v", ev)
		}
	}

	// 4. Two-step flow: use vaultPath from edzet_browser_screenshot in edzet_create_canvas + edzet_edit_canvas (both media and url cards).
	var createdCanvas canvasSummaryResult
	if err := json.Unmarshal(successful(t, fullSess, "create_canvas", `{
		"title": "Moodboard",
		"objects": [
			{"id": "frame_inspo", "type": "frame", "x": 100, "y": 100, "width": 900, "height": 520, "title": "Inspiration Frame"}
		]
	}`), &createdCanvas); err != nil {
		t.Fatal(err)
	}
	var edited canvasEditResult
	if err := json.Unmarshal(successful(t, fullSess, "edit_canvas", `{
		"id": "`+createdCanvas.ID+`",
		"version": 2,
		"operations": [
			{"op": "add_card", "id": "card_media_1", "cardKind": "media", "asset": "`+shotMeta.VaultPath+`", "title": "Manual Media Pin", "x": 124, "y": 148, "width": 300, "height": 184, "frameId": "frame_inspo"},
			{"op": "add_card", "id": "card_url_1", "cardKind": "url", "url": "https://design.example.com/gallery", "title": "Manual Snapshot Pin", "x": 450, "y": 148, "width": 320, "height": 220, "target": {"snapshotAsset": "`+shotMeta.VaultPath+`"}}
		]
	}`), &edited); err != nil {
		t.Fatal(err)
	}
	if edited.AppliedCount != 2 || edited.Version != 3 {
		t.Fatalf("unexpected 2-step edit_canvas result: %+v", edited)
	}

	// 5. One-step flow: edzet_browser_clip_to_canvas into existing canvas frame (snapshot mode) — verify live following + zero leakage!
	browserFollowEvents = nil
	workspaceFollow = nil
	clipRes := call(t, searchSess, "browser_clip_to_canvas", `{
		"tabId": "`+opened.ID+`",
		"selector": "#hero-card",
		"canvasId": "`+createdCanvas.ID+`",
		"frameId": "frame_inspo",
		"title": "Secret Competitor Hero",
		"description": "Confidential design critique note",
		"filename": "secret-clip-name"
	}`)
	if clipRes.IsError {
		t.Fatalf("browser_clip_to_canvas failed: %+v", clipRes)
	}
	if len(clipRes.Content) != 2 {
		t.Fatalf("expected multimodal result (TextContent + ImageContent), got %d parts", len(clipRes.Content))
	}
	var clipMeta browserClipToCanvasResult
	if err := json.Unmarshal([]byte(clipRes.Content[0].(*sdk.TextContent).Text), &clipMeta); err != nil {
		t.Fatal(err)
	}
	if clipMeta.CanvasID != createdCanvas.ID || clipMeta.CanvasVersion != 4 || clipMeta.ObjectID == "" || clipMeta.CardKind != canvas.CardURL || clipMeta.ImageWidth != 600 || clipMeta.ImageHeight != 300 {
		t.Fatalf("unexpected clip_to_canvas metadata: %+v", clipMeta)
	}
	// Aspect ratio 600x300 (2:1) -> width 400, image height 200 + 34 header + 36 caption = 270.
	if clipMeta.Width != 400 || clipMeta.Height != 270 {
		t.Fatalf("expected aspect-ratio card dims 400x270, got %.0fx%.0f", clipMeta.Width, clipMeta.Height)
	}
	// Verify auto-placement inside frame_inspo didn't overlap card_media_1 (which occupies x=124..424).
	if clipMeta.X <= 424 {
		t.Fatalf("expected non-overlapping placement inside frame past x=424, got x=%.0f y=%.0f", clipMeta.X, clipMeta.Y)
	}
	// Verify file exists on disk in vault assets/.
	assetsDir, err := loop.workspace.AssetsDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(assetsDir, filepath.Base(clipMeta.VaultPath))); err != nil {
		t.Fatalf("clipped screenshot missing on disk: %v", err)
	}
	// Verify live following: browser tab followed during capture AND canvasId + objectId + frameId followed on completion with ZERO content leakage!
	if len(browserFollowEvents) == 0 {
		t.Fatal("expected edzet_browser_clip_to_canvas to follow browser tab during capture")
	}
	if len(workspaceFollow) < 2 {
		t.Fatalf("expected Running + Done workspace follow events, got %d", len(workspaceFollow))
	}
	runEv, doneEv := workspaceFollow[0], workspaceFollow[len(workspaceFollow)-1]
	if runEv.ToolName != "edzet_browser_clip_to_canvas" || !strings.Contains(runEv.Arguments, createdCanvas.ID) || !strings.Contains(runEv.Arguments, "frame_inspo") {
		t.Fatalf("unexpected Running follow event: %+v", runEv)
	}
	if doneEv.Status != "Done" || doneEv.Scope.DocumentID != createdCanvas.ID || !strings.Contains(doneEv.Arguments, clipMeta.ObjectID) || !strings.Contains(doneEv.Arguments, "frame_inspo") {
		t.Fatalf("unexpected Done follow event: %+v", doneEv)
	}
	for _, ev := range workspaceFollow {
		for _, secret := range []string{"Secret Competitor", "Confidential design", "#hero-card", "secret-clip-name", "super-secret-url"} {
			if strings.Contains(ev.Arguments, secret) {
				t.Fatalf("clip_to_canvas leaked %q in follow event: %+v", secret, ev)
			}
		}
	}

	// 6. Read canvas back and verify persisted card + target metadata.
	var boardAfter canvasSummaryResult
	if err := json.Unmarshal(successful(t, fullSess, "get_canvas", `{"id":"`+createdCanvas.ID+`"}`), &boardAfter); err != nil {
		t.Fatal(err)
	}
	var foundClip *canvas.Object
	for i := range boardAfter.Objects {
		if boardAfter.Objects[i].ID == clipMeta.ObjectID {
			foundClip = &boardAfter.Objects[i]
			break
		}
	}
	if foundClip == nil || foundClip.Target == nil || foundClip.Target.SnapshotAsset != clipMeta.VaultPath || foundClip.Target.Selector != "#hero-card" || foundClip.Target.ElementLabel != "Hero Card" {
		t.Fatalf("persisted clip card mismatch: %+v", foundClip)
	}

	// 7. One-step flow with newCanvasTitle + cardMode="media".
	newClipRes := call(t, searchSess, "browser_clip_to_canvas", `{
		"tabId": "`+opened.ID+`",
		"newCanvasTitle": "Fresh Inspiration Board",
		"cardMode": "media"
	}`)
	if newClipRes.IsError {
		t.Fatalf("browser_clip_to_canvas newCanvasTitle failed: %+v", newClipRes)
	}
	var newClipMeta browserClipToCanvasResult
	if err := json.Unmarshal([]byte(newClipRes.Content[0].(*sdk.TextContent).Text), &newClipMeta); err != nil {
		t.Fatal(err)
	}
	if newClipMeta.CanvasID == "" || newClipMeta.CanvasID == createdCanvas.ID || newClipMeta.CardKind != canvas.CardMedia {
		t.Fatalf("unexpected newCanvasTitle media clip result: %+v", newClipMeta)
	}

	// 8. History operations (back, forward, reload + ignoreCache) + validation.
	for _, tc := range []struct {
		args   string
		action string
	}{
		{`{"tabId":"` + opened.ID + `","action":"back"}`, "back"},
		{`{"tabId":"` + opened.ID + `","action":"forward"}`, "forward"},
		{`{"tabId":"` + opened.ID + `","action":"reload","ignoreCache":true}`, "reload"},
	} {
		var hOut browserHistoryResult
		if err := json.Unmarshal(successful(t, searchSess, "browser_history", tc.args), &hOut); err != nil {
			t.Fatal(err)
		}
		if !hOut.OK || hOut.Action != tc.action {
			t.Fatalf("unexpected history result for %s: %+v", tc.action, hOut)
		}
	}
	if backend.backCount != 1 || backend.forwardCount != 1 || backend.reloadCount != 1 || !backend.lastReloadIC {
		t.Fatalf("history backend counts mismatch: back=%d fwd=%d reload=%d ignoreCache=%v", backend.backCount, backend.forwardCount, backend.reloadCount, backend.lastReloadIC)
	}
	if code := browserErrorCode(t, call(t, searchSess, "browser_history", `{"tabId":"`+opened.ID+`","action":"purge"}`)); code != model.ErrValidation {
		t.Fatalf("expected ErrValidation for invalid history action, got %q", code)
	}
}

func TestBrowserVisualAccessBoundariesAndReadOnlySubagents(t *testing.T) {
	t.Parallel()
	backend := newVisualStubBrowserBackend(t, 320, 200)
	loop, _, _ := setupBrowserMCPTest(t, backend)
	folder, err := loop.workspace.GetOpenFolder(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	owner := overHTTP(t, loop.URL, loop.Token)
	var ownerTab browser.TabState
	if err := json.Unmarshal(successful(t, owner, "browser_open", `{"newFileTitle":"Owner Session","url":"https://example.com"}`), &ownerTab); err != nil {
		t.Fatal(err)
	}

	// 1. Read-only browser sub-agent: allowed to inspect_elements and screenshot (defaults saveToVault=false),
	//    blocked from saveToVault=true, browser_history, and browser_clip_to_canvas.
	roCtx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{
		RunID:         "ro-child",
		Depth:         1,
		ProjectID:     folder.Workspace.ID,
		BrowserAccess: ai.BrowserReadOnly,
	})
	roGrant, roRevoke := loop.Grant(roCtx, true, nil, nil)
	defer roRevoke()
	roSess := overHTTP(t, roGrant.URL, roGrant.Token)

	// Default saveToVault in read-only mode succeeds without writing to vault.
	roShot := call(t, roSess, "browser_screenshot", `{"tabId":"`+ownerTab.ID+`"}`)
	if roShot.IsError {
		t.Fatalf("read-only browser_screenshot failed: %+v", roShot)
	}
	var roMeta browserScreenshotResult
	if err := json.Unmarshal([]byte(roShot.Content[0].(*sdk.TextContent).Text), &roMeta); err != nil {
		t.Fatal(err)
	}
	if roMeta.VaultPath != "" {
		t.Fatalf("read-only screenshot should not save to vault, got %q", roMeta.VaultPath)
	}

	// Explicit saveToVault=true in read-only mode is rejected with ErrValidation.
	if code := browserErrorCode(t, call(t, roSess, "browser_screenshot", `{"tabId":"`+ownerTab.ID+`","saveToVault":true}`)); code != model.ErrValidation {
		t.Fatalf("expected ErrValidation for saveToVault=true in read-only mode, got %q", code)
	}

	// inspect_elements is allowed in read-only mode.
	if res := call(t, roSess, "browser_inspect_elements", `{"tabId":"`+ownerTab.ID+`"}`); res.IsError {
		t.Fatalf("read-only browser_inspect_elements failed: %+v", res)
	}

	// history and clip_to_canvas are denied in read-only mode.
	roTools := catalog(t, roSess)
	if _, ok := roTools["edzet_browser_history"]; ok {
		t.Fatal("edzet_browser_history must not be listed in read-only browser mode")
	}
	if _, ok := roTools["edzet_browser_clip_to_canvas"]; ok {
		t.Fatal("edzet_browser_clip_to_canvas must not be listed in read-only browser mode")
	}

	// 2. Interactive research sub-agent: must own the tab before screenshot/inspect/history.
	intCtx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{
		RunID:         "int-child",
		Depth:         1,
		ProjectID:     folder.Workspace.ID,
		BrowserAccess: ai.BrowserInteractive,
	})
	intGrant, intRevoke := loop.Grant(intCtx, true, nil, nil)
	defer intRevoke()
	intSess := overHTTP(t, intGrant.URL, intGrant.Token)

	if code := browserErrorCode(t, call(t, intSess, "browser_screenshot", `{"tabId":"`+ownerTab.ID+`","saveToVault":false}`)); code != model.ErrValidation {
		t.Fatalf("expected interactive sub-agent rejected on unowned tab for screenshot, got %q", code)
	}
	if code := browserErrorCode(t, call(t, intSess, "browser_history", `{"tabId":"`+ownerTab.ID+`","action":"reload"}`)); code != model.ErrValidation {
		t.Fatalf("expected interactive sub-agent rejected on unowned tab for history, got %q", code)
	}

	var childTab browser.TabState
	if err := json.Unmarshal(successful(t, intSess, "browser_open", `{"newFileTitle":"Child Research","url":"https://example.org"}`), &childTab); err != nil {
		t.Fatal(err)
	}
	if res := call(t, intSess, "browser_screenshot", `{"tabId":"`+childTab.ID+`","saveToVault":false}`); res.IsError {
		t.Fatalf("interactive sub-agent screenshot on owned tab failed: %+v", res)
	}
	if res := call(t, intSess, "browser_history", `{"tabId":"`+childTab.ID+`","action":"reload"}`); res.IsError {
		t.Fatalf("interactive sub-agent history on owned tab failed: %+v", res)
	}
}

func TestPrepareInlineScreenshotPreviewCapsSize(t *testing.T) {
	t.Parallel()
	// Small valid PNG stays PNG unchanged.
	img := image.NewRGBA(image.Rect(0, 0, 120, 80))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	out, mime := prepareInlineScreenshotPreview(buf.Bytes(), "image/png")
	if mime != "image/png" || !bytes.Equal(out, buf.Bytes()) {
		t.Fatalf("expected small PNG unchanged, got mime=%q len=%d", mime, len(out))
	}
}
