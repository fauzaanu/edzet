package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/canvas"
	"edzet/internal/desktop/rpc"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/store"
)

func encodeCanvasTestJPEG(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 245, G: 247, B: 250, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func encodeCanvasTestPNG(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.SetNRGBA(0, 0, color.NRGBA{R: 26, G: 114, B: 230, A: 200})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestCanvasServiceExportImageAndPDF(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	workspace := app.NewWorkspace(db, nil)
	exports := app.NewExports(workspace, dir)

	var chosen string
	var offeredName string
	var offeredExt string
	gate := NewTestCoreGate()
	exportSvc := NewExportService(gate, exports, nil)
	svc := NewCanvasService(gate, workspace, exports, func(_ context.Context, name string, format export.FormatInfo) (string, error) {
		offeredName = name
		offeredExt = format.Extension
		return chosen, nil
	}, exportSvc)

	jpgB64 := encodeCanvasTestJPEG(t, 400, 240)
	pngB64 := encodeCanvasTestPNG(t, 320, 180)

	// JPEG export
	chosen = filepath.Join(dir, "roadmap.jpg")
	res, err := svc.ExportCanvasImageFile(ctx, "Product Roadmap", "jpeg", jpgB64)
	if err != nil || res.Path != chosen || res.Cancelled {
		t.Fatalf("ExportCanvasImageFile(jpeg) = %+v, %v", res, err)
	}
	if offeredName != "Product Roadmap.jpg" || offeredExt != ".jpg" {
		t.Fatalf("offered = (%q, %q), want (Product Roadmap.jpg, .jpg)", offeredName, offeredExt)
	}
	data, err := os.ReadFile(chosen)
	if err != nil || len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		t.Fatalf("saved JPEG invalid: len=%d err=%v", len(data), err)
	}
	if err := exportSvc.checkExportedFile(chosen); err != nil {
		t.Fatalf("JPEG export not registered in ExportService allowlist: %v", err)
	}

	// PNG export (extensionless save path auto-appends .png and registers for Open/Reveal)
	chosen = filepath.Join(dir, "board")
	wantPNGPath := filepath.Join(dir, "board.png")
	res, err = svc.ExportCanvasImageFile(ctx, "Visual / Notes", "png", pngB64)
	if err != nil || res.Path != wantPNGPath || res.Filename != "board.png" || res.Cancelled {
		t.Fatalf("ExportCanvasImageFile(png) = %+v, %v", res, err)
	}
	if offeredExt != ".png" {
		t.Fatalf("offeredExt = %q, want .png", offeredExt)
	}
	pngData, err := os.ReadFile(wantPNGPath)
	if err != nil || !bytes.HasPrefix(pngData, pngMagicHeader) {
		t.Fatalf("saved PNG invalid: len=%d err=%v", len(pngData), err)
	}
	if err := exportSvc.checkExportedFile(wantPNGPath); err != nil {
		t.Fatalf("PNG export not registered in ExportService allowlist: %v", err)
	}

	// PDF export (extensionless save path auto-appends .pdf and registers for Open/Reveal)
	chosen = filepath.Join(dir, "architecture")
	wantPDFPath := filepath.Join(dir, "architecture.pdf")
	res, err = svc.ExportCanvasPDFFile(ctx, "Architecture Map", jpgB64, 400, 240, "a4")
	if err != nil || res.Path != wantPDFPath || res.Filename != "architecture.pdf" || res.Cancelled {
		t.Fatalf("ExportCanvasPDFFile(a4) = %+v, %v", res, err)
	}
	if offeredName != "Architecture Map.pdf" || offeredExt != ".pdf" {
		t.Fatalf("offered PDF = (%q, %q)", offeredName, offeredExt)
	}
	pdfData, err := os.ReadFile(wantPDFPath)
	if err != nil || !bytes.HasPrefix(pdfData, []byte("%PDF-1.4\n")) || !bytes.Contains(pdfData, []byte("/MediaBox [0 0 841.89 595.28]")) {
		t.Fatalf("saved PDF invalid: len=%d err=%v", len(pdfData), err)
	}
	if err := exportSvc.checkExportedFile(wantPDFPath); err != nil {
		t.Fatalf("PDF export not registered in ExportService allowlist: %v", err)
	}

	// JSON Canvas export (sanitizes slash in title, auto-appends .canvas, and registers for Open/Reveal)
	project, err := db.CreateProject(ctx, model.Project{Name: "Canvas Export Tests"})
	if err != nil {
		t.Fatal(err)
	}
	board, err := svc.CreateCanvas(ctx, project.ID, nil, "System / Architecture")
	if err != nil {
		t.Fatal(err)
	}
	chosen = filepath.Join(dir, "system-arch")
	wantCanvasPath := filepath.Join(dir, "system-arch.canvas")
	res, err = svc.ExportJSONCanvasFile(ctx, board.ID, true)
	if err != nil || res.Path != wantCanvasPath || res.Filename != "system-arch.canvas" || res.Cancelled {
		t.Fatalf("ExportJSONCanvasFile = %+v, %v", res, err)
	}
	if offeredExt != ".canvas" {
		t.Fatalf("offered JSON Canvas ext = %q, want .canvas", offeredExt)
	}
	if err := exportSvc.checkExportedFile(wantCanvasPath); err != nil {
		t.Fatalf("JSON Canvas export not registered in ExportService allowlist: %v", err)
	}

	// Cancel dialog returns Cancelled=true with nil error
	chosen = ""
	res, err = svc.ExportCanvasPDFFile(ctx, "Cancelled", jpgB64, 400, 240, "canvas")
	if err != nil || !res.Cancelled || res.Path != "" {
		t.Fatalf("cancelled export = %+v, %v", res, err)
	}

	// Validation errors
	if _, err := svc.ExportCanvasImageFile(ctx, "Bad", "gif", jpgB64); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("unsupported format error = %v, want ErrValidation", err)
	}
	if _, err := svc.ExportCanvasImageFile(ctx, "Bad", "jpeg", pngB64); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("PNG bytes as JPEG error = %v, want ErrValidation", err)
	}
	if _, err := svc.ExportCanvasImageFile(ctx, "Bad", "png", jpgB64); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("JPEG bytes as PNG error = %v, want ErrValidation", err)
	}
	if _, err := svc.ExportCanvasImageFile(ctx, "Bad", "jpeg", "not!base64!"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("invalid base64 error = %v, want ErrValidation", err)
	}
	if _, err := svc.ExportCanvasPDFFile(ctx, "Bad", pngB64, 320, 180, "canvas"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("PNG bytes as PDF error = %v, want ErrValidation", err)
	}
	if _, err := svc.ExportCanvasPDFFile(ctx, "Bad", jpgB64, 0, 240, "canvas"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("zero width PDF error = %v, want ErrValidation", err)
	}
}

func TestCanvasServiceExportSVG(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	workspace := app.NewWorkspace(db, nil)
	t.Cleanup(func() { _ = workspace.CloseCanvasSync(ctx) })
	exports := app.NewExports(workspace, dir)

	var chosen string
	var offeredName string
	var offeredFormat export.FormatInfo
	gate := NewTestCoreGate()
	exportSvc := NewExportService(gate, exports, nil)
	svc := NewCanvasService(gate, workspace, exports, func(_ context.Context, name string, format export.FormatInfo) (string, error) {
		offeredName = name
		offeredFormat = format
		return chosen, nil
	}, exportSvc)

	project, err := db.CreateProject(ctx, model.Project{Name: "SVG Export Tests"})
	if err != nil {
		t.Fatal(err)
	}
	board, err := svc.CreateCanvas(ctx, project.ID, nil, "System / Architecture")
	if err != nil {
		t.Fatal(err)
	}

	validSVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100"><rect width="200" height="100" fill="#fff"/></svg>`
	validXMLSVG := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"100\" height=\"50\"><text>ދިވެހި</text></svg>"

	// 1. Direct <svg> export with explicit .svg path.
	chosen = filepath.Join(dir, "architecture.svg")
	res, err := svc.ExportCanvasSVGFile(ctx, board.ID, validSVG, "Product Roadmap")
	if err != nil || res.Cancelled || res.Path != chosen || res.Filename != "architecture.svg" || res.MediaType != "image/svg+xml" {
		t.Fatalf("ExportCanvasSVGFile(direct) = %+v, %v", res, err)
	}
	if offeredName != "Product Roadmap.svg" || offeredFormat.Extension != ".svg" || offeredFormat.MediaType != "image/svg+xml" || offeredFormat.Binary {
		t.Fatalf("offered = (%q, %+v), want (Product Roadmap.svg, .svg/image/svg+xml/text)", offeredName, offeredFormat)
	}
	savedBytes, err := os.ReadFile(chosen)
	if err != nil || string(savedBytes) != validSVG {
		t.Fatalf("saved SVG mismatch: len=%d err=%v", len(savedBytes), err)
	}
	if err := exportSvc.checkExportedFile(chosen); err != nil {
		t.Fatalf("SVG export not registered in ExportService allowlist: %v", err)
	}

	// 2. XML-prefixed SVG with extensionless save path auto-appends .svg and falls back to board title when suggestedName is empty.
	chosen = filepath.Join(dir, "board-vector")
	wantAutoPath := filepath.Join(dir, "board-vector.svg")
	res, err = svc.ExportCanvasSVGFile(ctx, board.ID, "  \n"+validXMLSVG+"\n", "")
	if err != nil || res.Cancelled || res.Path != wantAutoPath || res.Filename != "board-vector.svg" || res.MediaType != "image/svg+xml" {
		t.Fatalf("ExportCanvasSVGFile(auto-append) = %+v, %v", res, err)
	}
	if offeredName != "System Architecture.svg" {
		t.Fatalf("offered fallback board title = %q, want %q", offeredName, "System Architecture.svg")
	}
	if err := exportSvc.checkExportedFile(wantAutoPath); err != nil {
		t.Fatalf("auto-appended SVG export not registered in ExportService allowlist: %v", err)
	}

	// 3. Cancelled dialog returns Cancelled=true with nil error.
	chosen = ""
	res, err = svc.ExportCanvasSVGFile(ctx, board.ID, validSVG, "Cancelled")
	if err != nil || !res.Cancelled || res.Path != "" || res.MediaType != "image/svg+xml" {
		t.Fatalf("cancelled SVG export = %+v, %v", res, err)
	}

	// 4. Typed RPC dispatch works end-to-end.
	disp := rpc.NewDispatcher(nil)
	if err := RegisterCanvasServiceTyped(disp, svc); err != nil {
		t.Fatalf("RegisterCanvasServiceTyped: %v", err)
	}
	chosen = filepath.Join(dir, "rpc-vector")
	wantRPCPath := filepath.Join(dir, "rpc-vector.svg")
	rawArgs := []json.RawMessage{
		json.RawMessage(`"` + board.ID + `"`),
		json.RawMessage(`"<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>"`),
		json.RawMessage(`"RPC Export"`),
	}
	rawOut, rpcErr := disp.Call(ctx, "CanvasService", "ExportCanvasSVGFile", rawArgs)
	if rpcErr != nil {
		t.Fatalf("RPC ExportCanvasSVGFile failed: %+v", rpcErr)
	}
	var rpcRes model.ExportResult
	if err := json.Unmarshal(rawOut, &rpcRes); err != nil {
		t.Fatalf("unmarshal RPC result: %v", err)
	}
	if rpcRes.Path != wantRPCPath || rpcRes.Filename != "rpc-vector.svg" || rpcRes.MediaType != "image/svg+xml" {
		t.Fatalf("RPC ExportCanvasSVGFile result = %+v", rpcRes)
	}
	if err := exportSvc.checkExportedFile(wantRPCPath); err != nil {
		t.Fatalf("RPC SVG export not registered in allowlist: %v", err)
	}

	// 5. Validation errors: empty, non-SVG, bad XML without <svg, non-prefix <svg, fake <svgx>, invalid UTF-8, oversized, wrong extension.
	chosen = filepath.Join(dir, "should-not-write.svg")
	oversized := `<svg xmlns="http://www.w3.org/2000/svg">` + strings.Repeat("a", MaxExportSVGBytes) + `</svg>`
	badPayloads := []struct {
		name string
		body string
	}{
		{"empty", ""},
		{"whitespace", "   \n\t  "},
		{"html", "<html><body>not svg</body></html>"},
		{"xml_without_svg", `<?xml version="1.0"?><root><child/></root>`},
		{"text_before_svg", "hello <svg></svg>"},
		{"fake_svg_tag", "<svgx></svgx>"},
		{"unclosed_svg_tag", "<svg"},
		{"invalid_utf8", string([]byte{0xff, 0xfe}) + "<svg></svg>"},
		{"nul_byte", "<svg>\x00</svg>"},
		{"oversized", oversized},
	}
	for _, tc := range badPayloads {
		if _, err := svc.ExportCanvasSVGFile(ctx, board.ID, tc.body, "Bad"); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("ExportCanvasSVGFile(%s) error = %v, want ErrValidation", tc.name, err)
		}
	}

	// Explicit mismatched extension in save dialog is rejected.
	chosen = filepath.Join(dir, "wrong.png")
	if _, err := svc.ExportCanvasSVGFile(ctx, board.ID, validSVG, "WrongExt"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ExportCanvasSVGFile(wrong ext) error = %v, want ErrValidation", err)
	}

	// Unauthorized gate rejects calls.
	strictGate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	strictSvc := NewCanvasService(strictGate, workspace, exports, nil)
	if _, err := strictSvc.ExportCanvasSVGFile(ctx, board.ID, validSVG, "Denied"); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("unauthorized ExportCanvasSVGFile error = %v, want ErrUnauthorized", err)
	}
}

func TestCanvasServiceFlushCanvas(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dbDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	vaultDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, dbDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	workspace := app.NewWorkspace(db, nil)
	t.Cleanup(func() { _ = workspace.CloseCanvasSync(ctx) })
	opened, err := workspace.OpenFolder(ctx, vaultDir)
	if err != nil {
		t.Fatal(err)
	}
	exports := app.NewExports(workspace, dbDir)
	gate := NewTestCoreGate()
	svc := NewCanvasService(gate, workspace, exports, nil)

	board, err := svc.CreateCanvas(ctx, opened.Workspace.ID, nil, "Flush RPC Board")
	if err != nil {
		t.Fatalf("CreateCanvas: %v", err)
	}

	// Save a pending in-memory edit and immediately flush via FlushCanvas RPC.
	scene := board.Scene.Clone()
	scene.Objects = []canvas.Object{
		{ID: "n1", Type: canvas.TypeNote, X: 42, Y: 84, Width: 200, Height: 100, Text: "Immediate flush"},
	}
	saved, err := svc.SaveCanvas(ctx, board.ID, board.Version, scene)
	if err != nil {
		t.Fatalf("SaveCanvas: %v", err)
	}
	flushed, err := svc.FlushCanvas(ctx, board.ID)
	if err != nil {
		t.Fatalf("FlushCanvas immediate: %v", err)
	}
	if flushed.ID != board.ID || flushed.Version != saved.Version || flushed.UpdatedAt == "" || flushed.FlushError != "" {
		t.Fatalf("FlushCanvas result = %+v, want id=%s version=%d clean FlushError", flushed, board.ID, saved.Version)
	}

	diskPath := filepath.Join(vaultDir, "Flush RPC Board.edzet")
	diskBytes, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("read flushed file: %v", err)
	}
	parsed := canvas.ParseBody(string(diskBytes))
	if parsed.Corrupt || len(parsed.Scene.Objects) != 1 || parsed.Scene.Objects[0].Text != "Immediate flush" {
		t.Fatalf("flushed disk content mismatch: %+v", parsed)
	}

	// Simulate disk persistence error (temporarily unavailable vault directory), then recover via Retry Save (FlushCanvas).
	// Using os.Rename instead of os.Chmod works identically on POSIX and Windows.
	offlineVaultDir := filepath.Join(t.TempDir(), "vault-offline")
	if err := os.Rename(vaultDir, offlineVaultDir); err != nil {
		t.Fatalf("move vaultDir offline: %v", err)
	}
	t.Cleanup(func() { _ = os.Rename(offlineVaultDir, vaultDir) })

	scene2 := scene.Clone()
	scene2.Objects[0].Text = "Retry after permission fix"
	saved2, err := svc.SaveCanvas(ctx, board.ID, saved.Version, scene2)
	if err != nil {
		t.Fatalf("SaveCanvas 2: %v", err)
	}
	if _, err := svc.FlushCanvas(ctx, board.ID); err == nil {
		t.Fatal("expected FlushCanvas to return persistence error while vaultDir is unavailable")
	}
	if workspace.CanvasFlushError(board.ID) == nil {
		t.Fatal("expected CanvasFlushError to be recorded after failed FlushCanvas")
	}

	// Restore vault directory and invoke FlushCanvas via the generated typed RPC dispatcher.
	if err := os.Rename(offlineVaultDir, vaultDir); err != nil {
		t.Fatalf("restore vaultDir: %v", err)
	}
	disp := rpc.NewDispatcher(nil)
	if err := RegisterCanvasServiceTyped(disp, svc); err != nil {
		t.Fatalf("RegisterCanvasServiceTyped: %v", err)
	}
	rawOut, rpcErr := disp.Call(ctx, "CanvasService", "FlushCanvas", []json.RawMessage{json.RawMessage(`"` + board.ID + `"`)})
	if rpcErr != nil {
		t.Fatalf("RPC FlushCanvas recovery failed: %+v", rpcErr)
	}
	var rpcFlushed app.CanvasSaved
	if err := json.Unmarshal(rawOut, &rpcFlushed); err != nil {
		t.Fatalf("unmarshal FlushCanvas result: %v", err)
	}
	if rpcFlushed.ID != board.ID || rpcFlushed.Version != saved2.Version || rpcFlushed.FlushError != "" {
		t.Fatalf("RPC FlushCanvas recovery = %+v, want version=%d clean FlushError", rpcFlushed, saved2.Version)
	}
	if err := workspace.CanvasFlushError(board.ID); err != nil {
		t.Fatalf("expected CanvasFlushError to clear after FlushCanvas recovery, got %v", err)
	}

	// Verify disk holds the recovered scene.
	diskBytes2, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("read recovered file: %v", err)
	}
	parsed2 := canvas.ParseBody(string(diskBytes2))
	if parsed2.Corrupt || len(parsed2.Scene.Objects) != 1 || parsed2.Scene.Objects[0].Text != "Retry after permission fix" {
		t.Fatalf("recovered disk content mismatch: %+v", parsed2)
	}

	// Validation & error cases.
	if _, err := svc.FlushCanvas(ctx, "  "); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("empty ID FlushCanvas error = %v, want ErrValidation", err)
	}
	if _, err := svc.FlushCanvas(ctx, "non-existent-id"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing ID FlushCanvas error = %v, want ErrNotFound", err)
	}
	strictGate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	strictSvc := NewCanvasService(strictGate, workspace, exports, nil)
	if _, err := strictSvc.FlushCanvas(ctx, board.ID); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("unauthorized FlushCanvas error = %v, want ErrUnauthorized", err)
	}
}
