package desktop

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/store"
)

func TestDesignImageEditsAreGatedAtomicAndUndoable(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := app.NewWorkspace(db, nil)
	if _, err = w.OpenFolder(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	gate, _ := NewCoreGate()
	service := NewDesignService(gate, w, nil, nil)
	if _, err = service.GenerateDesignImages(ctx, "", "", 0, app.DesignImageRequest{}); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	if _, err = service.ApplyDesignImages(ctx, "", "", 0, app.DesignImageOutput{}); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	ctx = gate.WithCore(ctx)
	img := image.NewGray(image.Rect(0, 0, 8, 8))
	img.SetGray(3, 3, color.Gray{255})
	var buf bytes.Buffer
	png.Encode(&buf, img)
	preview := ai.GeneratedImage{MIME: "image/png", Data: base64.StdEncoding.EncodeToString(buf.Bytes())}
	src, err := w.ImportMediaBytes("source.png", preview.Data)
	if err != nil {
		t.Fatal(err)
	}
	s := design.NewScene("custom", 500, 400)
	s.Layers = []design.Layer{
		{ID: "photo", Kind: "image", Name: "Photo", Width: 200, Height: 110, X: 20, Y: 45, Rotation: 25, Zoom: 1.5, Opacity: 1, Visible: true, Src: src, Mask: &design.Mask{Kind: "subject", MaskSrc: src}, Effects: &design.Effects{Hue: 23}},
		{ID: "title", Kind: "text", Width: 60, Height: 50, Visible: true, Opacity: 1},
	}
	doc, err := w.CreateDesign(ctx, "", nil, "Artwork", s)
	if err != nil {
		t.Fatal(err)
	}
	original := doc.Scene
	for _, mode := range []string{"new_layer", "replace", "cutouts"} {
		input := app.DesignImageOutput{Mode: mode, Images: []ai.GeneratedImage{preview}}
		if mode == "cutouts" {
			input.GroupName = "Scene"
			input.Names = []string{"Background", "Subject"}
			input.Images = append(input.Images, preview)
			input.KeepBackground = true
			input.HideSource = true
		}
		next, err := service.ApplyDesignImages(ctx, doc.ID, "photo", doc.Version, input)
		if err != nil {
			t.Fatal(err)
		}
		layers := next.Scene.Layers
		if layers[len(layers)-1].ID != "title" {
			t.Fatal("lost paint order")
		}
		edited := layers[0]
		if mode != "replace" {
			edited = layers[1]
		}
		if edited.Src == src || edited.Rotation != 25 || edited.X != 20 || edited.Y != 45 || edited.Width != 200 || edited.Height != 110 || edited.Zoom != 1.5 || edited.Effects.Hue != 23 {
			t.Fatal("lost alignment or style", edited)
		}
		switch mode {
		case "replace":
			if len(layers) != 2 || edited.ID != "photo" || edited.Mask.MaskSrc != src {
				t.Fatal("bad replacement")
			}
		case "new_layer":
			if len(layers) != 3 || edited.ID == "photo" || !reflect.DeepEqual(layers[0], original.Layers[0]) {
				t.Fatal("source changed")
			}
		case "cutouts":
			if len(layers) != 5 || layers[0].Visible || layers[1].Name != "Background" || layers[2].Name != "Subject" || layers[3].Kind != "group" || layers[3].Name != "Scene" || layers[1].ParentID != layers[3].ID || layers[2].ParentID != layers[3].ID || layers[2].Mask != nil || layers[2].Src == layers[1].Src {
				t.Fatal("bad cutout group", layers)
			}
		}
		if _, err = service.ApplyDesignImages(ctx, doc.ID, "photo", doc.Version, input); err == nil {
			t.Fatal("applied stale result")
		}
		doc, err = service.ApplyDesignOps(ctx, doc.ID, next.Version, next.Inverse)
		if err != nil || !reflect.DeepEqual(original, doc.Scene) {
			t.Fatal("undo", err)
		}
	}
	before, _ := w.ListMedia(ctx)
	_, err = service.ApplyDesignImages(ctx, doc.ID, "photo", doc.Version, app.DesignImageOutput{Mode: "cutouts", Images: []ai.GeneratedImage{preview, {}}, KeepBackground: true})
	after, _ := w.ListMedia(ctx)
	if err == nil || len(before) != len(after) {
		t.Fatal("failed edit left assets behind")
	}
}
