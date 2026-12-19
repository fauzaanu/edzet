package app

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/model"
)

func TestDesignVaultAndCard(t *testing.T) {
	w, _, project, root := canvasTestWorkspace(t)
	ctx := t.Context()
	guide, err := w.CreateDocument(ctx, model.Document{ProjectID: project, Title: "Guide", Kind: model.DocumentNote})
	if err != nil {
		t.Fatal(err)
	}
	s := design.NewScene("ig-portrait", 0, 0)
	s.ContextDocs = []string{guide.ID}
	s.Layers = []design.Layer{{ID: "copy", Kind: "text", Content: "Coral reef", Visible: true, Opacity: 1, Width: 500, Height: 100}}
	d, err := w.CreateDesign(ctx, project, nil, "Lagoon", s)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "Lagoon.edzet"))
	if err != nil || !strings.Contains(string(raw), "context_docs:") || strings.Contains(string(raw), "contextDocs") || strings.Contains(string(raw), "edzet_layout") {
		t.Fatal(err, string(raw))
	}
	if len(d.ContextDocs) != 1 || d.ContextDocs[0].Path != "Guide.edzet" {
		t.Fatal(d)
	}
	links, err := w.Backlinks(guide.ID)
	if err != nil || len(links) != 1 {
		t.Fatal(links, err)
	}
	if _, err := w.RefreshVault(ctx); err != nil {
		t.Fatal(err)
	}
	reloaded, err := w.GetDesign(ctx, d.ID)
	if err != nil || len(reloaded.ContextDocs) != 1 || reloaded.ContextDocs[0].ID != guide.ID {
		t.Fatal(reloaded, err)
	}
	hits, err := w.SearchDocuments(ctx, "reef", nil, 10)
	if err != nil || len(hits) != 1 || hits[0].LayerID != "copy" {
		t.Fatal(hits, err)
	}
	board, err := w.CreateCanvas(ctx, project, nil, "Collection")
	if err != nil {
		t.Fatal(err)
	}
	p, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{Type: "card", CardKind: "design", DocID: d.ID})
	if err != nil || p.Design == nil || p.Design.Artboard.Height != 1350 {
		t.Fatal(p, err)
	}
	cardBody, err := canvas.Serialize(canvas.Scene{Version: 1, Objects: []canvas.Object{
		{ID: "card", Type: canvas.TypeCard, CardKind: canvas.CardDesign, DocID: d.ID, Width: 300, Height: 400},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if refs := canvas.ExtractBacklinkDocIDs(cardBody); len(refs) != 1 || refs[0] != d.ID {
		t.Fatal(refs)
	}
	if _, err = w.ResizeDesign(ctx, d.ID, d.Version, "ig-square", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = w.SetDesignContextDocs(ctx, d.ID, d.Version, nil); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
}

func TestDesignChromiumExports(t *testing.T) {
	if os.Getenv("EDZET_PDF_BROWSER") == "" {
		t.Skip("requires configured headless Chromium")
	}
	w, e, project, _ := canvasTestWorkspace(t)
	ctx := t.Context()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	src, err := w.ImportMediaBytes("art.png", base64.StdEncoding.EncodeToString(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	s := design.NewScene("custom", 340, 220)
	s.Layers = []design.Layer{{ID: "pic", Kind: "image", Src: src, Width: 300, Height: 200, Visible: true, Opacity: 1}, {ID: "copy", Kind: "text", Content: "ދިވެހި English </script>", Visible: true, Opacity: 1, Width: 320, Height: 200, FontSize: 24}}
	d, err := w.CreateDesign(ctx, project, nil, "Preview", s)
	if err != nil {
		t.Fatal(err)
	}
	media, err := w.ListMedia(ctx)
	if err != nil || len(media) != 1 || media[0].Orphan {
		t.Fatal(media, err)
	}
	for _, format := range []string{"png", "jpeg", "webp", "pdf"} {
		r, err := e.ExportDesignFile(ctx, d.ID, format, "", 2, true)
		if err != nil {
			t.Fatal(format, err)
		}
		data, err := base64.StdEncoding.DecodeString(r.Content)
		if err != nil || len(data) < 300 {
			t.Fatal(format, err, len(data))
		}
		if format == "png" {
			im, err := png.Decode(bytes.NewReader(data))
			if err != nil || im.Bounds().Dx() != 680 {
				t.Fatal(err)
			}
		}
	}
}
