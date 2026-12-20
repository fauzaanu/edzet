package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
)

type editProvider struct {
	pixel string
	calls chan json.RawMessage
}

func (p editProvider) Call(ctx context.Context, plugin, provider, op string, payload any, sink ai.ProviderSink) (json.RawMessage, error) {
	switch op {
	case "status":
		return json.RawMessage(`{"configured":true}`), nil
	case "models":
		return json.RawMessage(`[{"id":"edit","supportsImageOutput":true,"imageEdit":true,"supportsImageConfig":true}]`), nil
	case "image":
		raw, _ := json.Marshal(payload)
		p.calls <- raw
		img := ai.GeneratedImage{MIME: "image/png", Data: p.pixel}
		if bytes.Contains(raw, []byte("one image per request")) {
			return json.Marshal(img)
		}
		return json.Marshal(map[string]any{"mime": img.MIME, "data": img.Data, "images": []ai.GeneratedImage{img, img}, "text": "Model notes"})
	}
	return nil, fmt.Errorf("unexpected op %s", op)
}

func TestDesignEditImageLayer(t *testing.T) {
	loop, w, _, _, dir := hybridLoopback(t)
	runner := ai.NewRunner(dir, nil, nil, nil)
	defer runner.Close()
	app.NewAI(w, runner)
	var pngBytes bytes.Buffer
	photo := image.NewGray(image.Rect(0, 0, 8, 8))
	photo.SetGray(4, 4, color.Gray{255})
	if err := png.Encode(&pngBytes, photo); err != nil {
		t.Fatal(err)
	}
	pixel := base64.StdEncoding.EncodeToString(pngBytes.Bytes())
	path, err := w.ImportMediaBytes("photo.png", pixel)
	if err != nil {
		t.Fatal(err)
	}
	host := editProvider{pixel, make(chan json.RawMessage, 8)}
	runner.SetProviderHost(host, nil)
	runner.SyncPluginProviders([]ai.ProviderInfo{{PluginID: "example", ID: "paint", HarnessID: "p.example.paint", Name: "Paint", DefaultModel: "edit", Image: true}})
	var bridge *app.DesignRenderBridge
	bridge = app.NewDesignRenderBridge(func(n app.DesignRenderNotice) {
		req, err := bridge.Take(n.CallID)
		if err != nil || !strings.Contains(req, path) || !strings.Contains(req, `"maxSide":1200`) {
			t.Error("bad context render", err)
		}
		if err = bridge.Resolve(n.CallID, pixel, "image/png", ""); err != nil {
			t.Error(err)
		}
	})
	w.SetDesignRenderer(bridge)
	client := overHTTP(t, loop.URL, loop.Token)
	var doc designResult
	raw := successful(t, client, "create_design", `{"title":"Test","layers":[{"kind":"image","id":"photo","src":"`+path+`","mask":{"kind":"subject","maskSrc":"`+path+`"},"width":100,"height":100}]}`)
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	target := `{"documentId":"` + doc.ID + `","layerId":"photo",`
	edit := target + `"version":1,"operations":[{"op":"update_layer","id":"photo","patch":{"effects":{"hue":25,"temperature":60,"duotone":{"enabled":true,"intensity":0},"colorGrade":{"shadows":"#006666"}}}}]}`
	if !call(t, client, "edit_design", strings.Replace(edit, `"hue":25`, `"hue":181`, 1)).IsError {
		t.Fatal("invalid hue accepted")
	}
	successful(t, client, "edit_design", edit)
	var events []ai.Event
	loop.SetFollow(func(e ai.Event) { events = append(events, e) })
	args := target + `"harness":"p.example.paint","model":"edit","prompt":"private change","aspectRatio":"4:5","imageSize":"2K",`
	for i, options := range []string{`"version":2,"includeArtboardContext":true,"editMode":"inpaint"`, `"version":3,"outputMode":"replace","useMask":false`, `"version":4,"editMode":"decompose","planes":["Sky","Tree"],"groupName":"Landscape"`} {
		result := successful(t, client, "design_edit_image_layer", args+options+"}")
		if err = json.Unmarshal(result, &doc); err != nil || doc.Version != i+3 {
			t.Fatal(err, doc.Version)
		}
		var req struct {
			Attachments  []struct{ Name, Data string }
			ImageOptions ai.ImageOptions
		}
		if err = json.Unmarshal(<-host.calls, &req); err != nil {
			t.Fatal(err)
		}
		if req.ImageOptions.ImageSize != "2K" || req.ImageOptions.AspectRatio != "4:5" || len(req.Attachments) != []int{3, 1, 2}[i] {
			t.Fatal(req.ImageOptions, len(req.Attachments))
		}
		for j, file := range req.Attachments {
			if file.Name != []string{"Target layer.png", "Layer mask.png", "Artboard style reference.png"}[j] || file.Data != pixel {
				t.Fatal("wrong attachment", file.Name)
			}
		}
		layers := doc.Scene.Layers
		if layers[0].Effects.Hue != 25 || layers[0].Mask.MaskSrc != path {
			t.Fatal("lost style")
		}
		if i == 0 && (layers[0].Src != path || layers[1].ID != doc.LayerID) || i == 1 && (layers[0].Src == path || len(layers) != 2) || i == 2 && (layers[0].Visible || layers[1].Name != "Sky" || layers[2].Name != "Tree" || layers[3].Name != "Landscape") {
			t.Fatal("wrong image edit", i)
		}
	}
	if len(events) != 6 || !strings.Contains(events[0].Arguments, "photo") {
		t.Fatal("missing live follow")
	}
	for _, e := range events {
		if strings.Contains(e.Arguments, "private") || strings.Contains(e.Arguments, pixel) {
			t.Fatal("exposed private data")
		}
	}
	if !call(t, client, "design_edit_image_layer", args+`"version":1}`).IsError || len(host.calls) > 0 {
		t.Fatal("sent stale request")
	}

	// A model that returns only one image per request must receive the
	// original layer each time, with a different plane requested in order.
	for _, mode := range []string{"decompose", "remove_bg", "extract_layer"} {
		req := app.DesignImageRequest{
			Harness: "p.example.paint", Model: "edit", Prompt: "one image per request",
			ImageOptions: ai.ImageOptions{EditMode: mode}, Planes: []string{"Lake", "Cabin", "Trees"},
		}
		preview, err := w.GenerateDesignImages(t.Context(), doc.ID, "photo", doc.Version, req)
		want := 1
		if mode == "decompose" {
			want = len(req.Planes)
		}
		if err != nil || len(preview.Images) != want || len(host.calls) != want {
			t.Fatal(mode, len(preview.Images), len(host.calls), err)
		}
		for i, img := range preview.Images {
			var sent struct {
				Prompt      string
				Attachments []struct{ Data string }
			}
			if err = json.Unmarshal(<-host.calls, &sent); err != nil || len(sent.Attachments) != 2 || sent.Attachments[0].Data != pixel {
				t.Fatal(mode, "missing original layer", err)
			}
			if i > 0 && !strings.Contains(sent.Prompt, "isolated plane: "+req.Planes[i]) {
				t.Fatal("wrong plane order")
			}
			data, err := base64.StdEncoding.DecodeString(img.Data)
			if err != nil {
				t.Fatal(err)
			}
			plane, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			_, _, _, a := plane.At(0, 0).RGBA()
			if (a != 0) != (mode == "decompose" && i == 0) {
				t.Fatal(mode, i, "wrong backdrop alpha", a)
			}
		}
	}
}
