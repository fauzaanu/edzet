package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/design/masking"
)

func TestDesignToolsFollowOnlyCoordinates(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	var events []ai.Event
	loop.SetFollow(func(e ai.Event) { events = append(events, e) })
	client := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	var d designResult
	raw := successful(t, client, "create_design", `{"title":"Private","layers":[{"kind":"text","id":"copy","content":"Private","width":600,"height":100}]}`)
	if err := json.Unmarshal(raw, &d); err != nil || d.ID == "" {
		t.Fatalf("create %s: %v", raw, err)
	}
	if len(events) != 2 || events[1].Scope.DocumentID != d.ID || !strings.Contains(events[1].Arguments, "copy") {
		t.Fatal(events)
	}
	successful(t, client, "get_design", `{"documentId":"`+d.ID+`","layerId":"copy"}`)
	successful(t, client, "edit_design", `{"documentId":"`+d.ID+`","version":1,"operations":[{"op":"update_layer","id":"copy","patch":{"content":"Private edit"}}]}`)
	if len(events) != 6 {
		t.Fatal(events)
	}
	for i, e := range events {
		if strings.Contains(e.Arguments, "Private") || !strings.Contains(e.Arguments, "copy") || i > 1 && !strings.Contains(e.Arguments, d.ID) {
			t.Fatal(e)
		}
	}
	successful(t, client, "lint_design", `{"documentId":"`+d.ID+`","background":true}`)
	if len(events) != 6 {
		t.Fatal("followed background request")
	}
	if os.Getenv("EDZET_PDF_BROWSER") != "" {
		result := call(t, client, "preview_design", `{"documentId":"`+d.ID+`","showSafeZones":true}`)
		if result.IsError || len(result.Content) == 0 {
			t.Fatal("preview request failed")
		}
		img, ok := result.Content[0].(*sdk.ImageContent)
		if !ok || img.MIMEType != "image/png" {
			t.Fatal("expected inline PNG")
		}
		config, err := png.DecodeConfig(bytes.NewReader(img.Data))
		if err != nil || config.Width != 1080 || config.Height != 1080 {
			t.Fatal(config, err)
		}
	}
}

func TestDirectDesignBridge(t *testing.T) {
	loop, w, _, _, _ := hybridLoopback(t)
	t.Setenv("EDZET_PDF_BROWSER", "disabled")
	client := overHTTP(t, loop.URL, loop.Token)
	var d designResult
	if err := json.Unmarshal(successful(t, client, "create_design", `{"title":"Test","presetId":"ig-story"}`), &d); err != nil {
		t.Fatal(err)
	}
	const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jLNsAAAAASUVORK5CYII="
	var bridge *app.DesignRenderBridge
	bridge = app.NewDesignRenderBridge(func(notice app.DesignRenderNotice) {
		req, err := bridge.Take(notice.CallID)
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := bridge.Take(notice.CallID); err == nil {
			t.Error("reused render request")
		}
		var input struct {
			MaxSide, Scale     int
			Transparent, Zones bool
			Format             string
		}
		if err := json.Unmarshal([]byte(req), &input); err != nil || input.Format != "png" || input.Zones != (input.MaxSide == 1200) || input.Transparent != (input.Scale == 2) {
			t.Error(input, err)
		}
		if err := bridge.Resolve(notice.CallID, pixel, "image/png", ""); err != nil {
			t.Error(err)
		}
		if err := bridge.Resolve(notice.CallID, pixel, "image/png", ""); err == nil {
			t.Error("accepted stale reply")
		}
	})
	w.SetDesignRenderer(bridge)
	result := call(t, client, "preview_design", `{"documentId":"`+d.ID+`","showSafeZones":true}`)
	if result.IsError || len(result.Content) != 2 || result.Content[0].(*sdk.ImageContent).MIMEType != "image/png" {
		t.Fatal("missing image")
	}
	summary := result.Content[1].(*sdk.TextContent).Text
	if !strings.Contains(summary, `"height":1920`) || !strings.Contains(summary, `"layerCount":0`) || strings.Contains(summary, pixel) {
		t.Fatal(summary)
	}
	exported := successful(t, client, "export_design", `{"documentId":"`+d.ID+`","scale":2,"transparent":true}`)
	if !bytes.Contains(exported, []byte(pixel)) {
		t.Fatal("wrong snapshot")
	}
}

func TestDesignCatalogAndInspectMedia(t *testing.T) {
	t.Parallel()
	loop, w, _, _, _ := hybridLoopback(t)
	read, revoke := loop.Grant(t.Context(), true, nil, nil)
	defer revoke()
	client := overHTTP(t, read.URL, read.Token)
	var cat designCatalog
	if err := json.Unmarshal(successful(t, client, "design_catalog", `{"iconQuery":"SUN","iconLimit":1}`), &cat); err != nil || len(cat.Icons) != 1 || cat.Icons[0] != "sun" || cat.IconCount < 2 || cat.Schema["operations"] == nil || cat.Presets["ig-square"].Width != 1080 || len(cat.SafeZones) == 0 {
		t.Fatal(err, cat.Icons)
	}
	for _, format := range []string{"png", "jpeg"} {
		var buf bytes.Buffer
		width := 80
		if format == "jpeg" {
			width = 1600
		}
		img := image.NewRGBA(image.Rect(0, 0, width, width/2))
		if format == "jpeg" {
			if err := jpeg.Encode(&buf, img, nil); err != nil {
				t.Fatal(err)
			}
		} else if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		path, err := w.ImportMediaBytes("photo."+format, base64.StdEncoding.EncodeToString(buf.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		res := call(t, client, "inspect_media", `{"path":"`+path+`"}`)
		if res.IsError || len(res.Content) != 2 {
			t.Fatal("no inline preview")
		}
		var meta mediaInspection
		if err := json.Unmarshal([]byte(res.Content[1].(*sdk.TextContent).Text), &meta); err != nil || meta.Path != path || meta.Width != width || meta.Height != width/2 || meta.Bytes != int64(buf.Len()) || meta.AspectRatio != 2 || meta.MIMEType != "image/"+format {
			t.Fatal(meta, err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(res.Content[0].(*sdk.ImageContent).Data))
		if err != nil || cfg.Width != min(width, 1280) {
			t.Fatal(cfg, err)
		}
	}
	for _, path := range []string{"../assets/photo.png", "assets/../photo.png", "assets/nested/photo.png", "photo.png"} {
		if !call(t, client, "inspect_media", `{"path":"`+path+`"}`).IsError {
			t.Fatal(path)
		}
	}
}

func TestMaskToolsFollowAndRefine(t *testing.T) {
	t.Parallel()
	loop, w, _, _, _ := hybridLoopback(t)
	var events []ai.Event
	loop.SetFollow(func(e ai.Event) { events = append(events, e) })
	client := overHTTP(t, loop.URL, loop.Token)
	img := image.NewGray(image.Rect(0, 0, 160, 120))
	for y := 25; y < 95; y++ {
		for x := 30; x < 130; x++ {
			img.Pix[y*160+x] = 255
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path, err := w.ImportMediaBytes("photo.png", base64.StdEncoding.EncodeToString(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	var d designResult
	if err := json.Unmarshal(successful(t, client, "create_design", `{"title":"Mask","layers":[{"id":"photo","kind":"image","src":"`+path+`","width":160,"height":120}]}`), &d); err != nil {
		t.Fatal(err)
	}
	target := `{"documentId":"` + d.ID + `","layerId":"photo"`
	_ = call(t, client, "detect_mask_targets", target+`}`)
	var cut app.MaskResult
	if err := json.Unmarshal(successful(t, client, "mask_layer", target+`,"version":1,"target":"subject","mode":"tolerance","feather":3}`), &cut); err != nil || !strings.HasPrefix(cut.MaskSrc, "assets/mask-") || cut.Coverage <= 0 || cut.Design.Version != 2 {
		t.Fatal(err, cut)
	}
	if err := json.Unmarshal(successful(t, client, "refine_mask_edge", target+`,"version":2,"expand":-2,"feather":1,"contrast":1.5}`), &d); err != nil || d.Version != 3 || d.Scene.Layers[0].Mask.MaskSrc == cut.MaskSrc || d.Scene.Layers[0].Mask.Feather != 3 {
		t.Fatal(err, d)
	}
	if len(events) != 8 {
		t.Fatal(events)
	}
	for i, name := range []string{"detect_mask_targets", "mask_layer", "refine_mask_edge"} {
		event := events[2+i*2]
		if event.ToolName != "edzet_"+name || event.Status != "Running" || !strings.Contains(event.Arguments, d.ID) || !strings.Contains(event.Arguments, "photo") || strings.Contains(event.Arguments, "version") {
			t.Fatal(event)
		}
	}
	brush, err := w.RefineMaskBrush(t.Context(), d.ID, d.Version, "photo", []masking.BrushStroke{{Mode: "erase", Radius: 8, Hardness: 1, Points: []masking.Point{{X: 80, Y: 60}}}})
	if err != nil || brush.Version != 4 || brush.Scene.Layers[0].Mask.MaskSrc == d.Scene.Layers[0].Mask.MaskSrc {
		t.Fatal(brush, err)
	}
	src := brush.Scene.Layers[0].Mask.MaskSrc
	if err = w.DeleteMedia(t.Context(), src, false); err == nil {
		t.Fatal("deleted a referenced mask")
	}
	items, err := w.ListMedia(t.Context())
	if err != nil || len(items) != 4 {
		t.Fatal(items, err)
	}
	for _, item := range items {
		if item.Path == src && item.Orphan {
			t.Fatal(item)
		}
	}
	if !call(t, client, "mask_layer", target+`,"version":1,"target":"subject","mode":"tolerance"}`).IsError {
		t.Fatal("stale edit")
	}
	if items, _ := w.ListMedia(t.Context()); len(items) != 4 {
		t.Fatal("leaked matte")
	}
}

func TestMediaGrantStaysInItsProject(t *testing.T) {
	t.Parallel()
	loop, w, _, _, _ := hybridLoopback(t)
	ctx := t.Context()
	original, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.ImportMediaBytes("original.mp3", "YQ=="); err != nil {
		t.Fatal(err)
	}
	access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: original.Workspace.ID, RunID: "media"}), true, nil, nil)
	defer revoke()
	client := overHTTP(t, access.URL, access.Token)
	other, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.ImportMediaBytes("other.mp3", "YQ=="); err != nil {
		t.Fatal(err)
	}
	if listed := string(successful(t, client, "list_media", "{}")); !strings.Contains(listed, "original.mp3") || strings.Contains(listed, "other.mp3") {
		t.Fatal(listed)
	}
	successful(t, client, "inspect_media", `{"path":"assets/original.mp3"}`)
	if !call(t, client, "inspect_media", `{"path":"assets/other.mp3","projectId":"`+other.Workspace.ID+`"}`).IsError {
		t.Fatal("inspected another project")
	}
}
