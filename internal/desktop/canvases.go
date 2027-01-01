package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"unicode/utf8"

	"edzet/internal/app"
	"edzet/internal/canvas"
	"edzet/internal/export"
	"edzet/internal/model"
)

// MaxExportSVGBytes caps incoming canvas SVG vector export payloads (25 MiB).
const MaxExportSVGBytes = 25 << 20

// CanvasService is the desktop's Wails binding for Edzet Canvas boards.
// Every exported method enforces the CoreGate capability check.
type CanvasService struct {
	core
	workspace *app.Workspace
	exports   *app.Exports
	choose    app.SaveDialog
	saved     *ExportService
}

func NewCanvasService(gate *CoreGate, workspace *app.Workspace, exports *app.Exports, choose app.SaveDialog, saved ...*ExportService) *CanvasService {
	var exp *ExportService
	if len(saved) > 0 {
		exp = saved[0]
	}
	return &CanvasService{
		core:      core{gate},
		workspace: workspace,
		exports:   exports,
		choose:    choose,
		saved:     exp,
	}
}

func (s *CanvasService) rememberExport(result model.ExportResult, err error) (model.ExportResult, error) {
	if s.saved != nil {
		return s.saved.remember(result, err)
	}
	return result, err
}

func (s *CanvasService) CreateCanvas(ctx context.Context, projectID string, folderID *string, title string) (app.CanvasDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.CanvasDocument{}, err
	}
	return s.workspace.CreateCanvas(ctx, projectID, folderID, title)
}

func (s *CanvasService) GetCanvas(ctx context.Context, id string) (app.CanvasDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.CanvasDocument{}, err
	}
	return s.workspace.GetCanvas(ctx, id)
}

func (s *CanvasService) SaveCanvas(ctx context.Context, id string, version int64, scene canvas.Scene) (app.CanvasSaved, error) {
	if err := s.check(ctx); err != nil {
		return app.CanvasSaved{}, err
	}
	return s.workspace.SaveCanvas(ctx, id, version, scene)
}

// FlushCanvas synchronously flushes pending in-memory edits for a canvas board
// to disk and SQLite immediately, clearing FlushError on success or returning
// the exact persistence error on failure.
func (s *CanvasService) FlushCanvas(ctx context.Context, id string) (app.CanvasSaved, error) {
	if err := s.check(ctx); err != nil {
		return app.CanvasSaved{}, err
	}
	return s.workspace.FlushCanvasSaved(ctx, id)
}

func (s *CanvasService) ApplyCanvasOps(ctx context.Context, id string, version int64, opID string, ops []canvas.Op) (app.CanvasOpResult, error) {
	if err := s.check(ctx); err != nil {
		return app.CanvasOpResult{}, err
	}
	return s.workspace.ApplyCanvasOps(ctx, id, version, opID, ops)
}

func (s *CanvasService) ResolveCardPreview(ctx context.Context, canvasID string, card canvas.Object) (app.CardPreview, error) {
	if err := s.check(ctx); err != nil {
		return app.CardPreview{}, err
	}
	return s.workspace.ResolveCardPreview(ctx, canvasID, card)
}

func (s *CanvasService) ListCardTargets(ctx context.Context, docID string) (app.CardTargetOptions, error) {
	if err := s.check(ctx); err != nil {
		return app.CardTargetOptions{}, err
	}
	return s.workspace.ListCardTargets(ctx, docID)
}

func (s *CanvasService) ImportJSONCanvas(ctx context.Context, projectID string, folderID *string, title string, rawJSON string) (app.JSONCanvasImportResult, error) {
	if err := s.check(ctx); err != nil {
		return app.JSONCanvasImportResult{}, err
	}
	return s.workspace.ImportJSONCanvas(ctx, projectID, folderID, title, rawJSON)
}

func (s *CanvasService) InspectJSONCanvasExport(ctx context.Context, id string) (canvas.JSONCanvasExportReport, error) {
	if err := s.check(ctx); err != nil {
		return canvas.JSONCanvasExportReport{}, err
	}
	return s.workspace.InspectJSONCanvasExport(ctx, id)
}

func (s *CanvasService) ExportJSONCanvas(ctx context.Context, id string, acceptLossy bool) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.workspace.ExportJSONCanvas(ctx, id, acceptLossy)
}

// ExportJSONCanvasFile exports a canvas board to JSON Canvas 1.0 and writes
// it to a user-selected path through the native save dialog.
func (s *CanvasService) ExportJSONCanvasFile(ctx context.Context, id string, acceptLossy bool) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	doc, err := s.workspace.GetCanvas(ctx, id)
	if err != nil {
		return model.ExportResult{}, err
	}
	raw, err := s.workspace.ExportJSONCanvas(ctx, id, acceptLossy)
	if err != nil {
		return model.ExportResult{}, err
	}
	filename := canvas.SanitizeExportFilename(doc.Title, ".canvas")
	res, err := s.exports.SaveCustom(ctx, filename, []byte(raw), s.choose)
	if err == nil {
		res.MediaType = "application/json"
	}
	return s.rememberExport(res, err)
}

var pngMagicHeader = []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}

func decodeCanvasImageBase64(dataBase64 string) ([]byte, error) {
	trimmed := strings.TrimSpace(dataBase64)
	if trimmed == "" {
		return nil, &model.Error{Code: model.ErrValidation, Message: "export image data is empty"}
	}
	if len(trimmed) > base64.StdEncoding.EncodedLen(canvas.MaxExportImageBytes)+4 {
		return nil, &model.Error{Code: model.ErrValidation, Message: "export image exceeds 50 MiB limit"}
	}
	raw, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, &model.Error{Code: model.ErrValidation, Message: "export image data must be valid base64"}
	}
	if len(raw) == 0 {
		return nil, &model.Error{Code: model.ErrValidation, Message: "export image data is empty"}
	}
	if len(raw) > canvas.MaxExportImageBytes {
		return nil, &model.Error{Code: model.ErrValidation, Message: "export image exceeds 50 MiB limit"}
	}
	return raw, nil
}

// ExportCanvasImageFile validates a rendered JPEG or PNG canvas snapshot and
// saves it through the native file dialog.
func (s *CanvasService) ExportCanvasImageFile(ctx context.Context, title string, format string, dataBase64 string) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	var ext string
	switch fmtNorm {
	case "jpeg", "jpg":
		ext = ".jpg"
	case "png":
		ext = ".png"
	default:
		return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "unsupported image export format (expected jpeg or png)"}
	}

	raw, err := decodeCanvasImageBase64(dataBase64)
	if err != nil {
		return model.ExportResult{}, err
	}
	if ext == ".jpg" {
		if len(raw) < 4 || raw[0] != 0xFF || raw[1] != 0xD8 {
			return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "invalid JPEG image header"}
		}
	} else {
		if len(raw) < len(pngMagicHeader) || !bytes.Equal(raw[:len(pngMagicHeader)], pngMagicHeader) {
			return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "invalid PNG image header"}
		}
	}

	filename := canvas.SanitizeExportFilename(title, ext)
	res, err := s.exports.SaveCustomMax(ctx, filename, raw, canvas.MaxExportImageBytes, s.choose)
	if err == nil {
		if ext == ".png" {
			res.MediaType = "image/png"
		} else {
			res.MediaType = "image/jpeg"
		}
	}
	return s.rememberExport(res, err)
}

// ExportCanvasPDFFile wraps a rendered JPEG canvas snapshot in a single-page
// PDF 1.4 document and saves it through the native file dialog.
func (s *CanvasService) ExportCanvasPDFFile(ctx context.Context, title string, jpegBase64 string, widthPx int, heightPx int, pageMode string) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	jpegBytes, err := decodeCanvasImageBase64(jpegBase64)
	if err != nil {
		return model.ExportResult{}, err
	}
	pdfBytes, err := canvas.BuildImagePDF(jpegBytes, widthPx, heightPx, pageMode)
	if err != nil {
		return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: err.Error()}
	}
	filename := canvas.SanitizeExportFilename(title, ".pdf")
	// PDF overhead is ~1 KiB over the JPEG stream; allow a tiny margin above MaxExportImageBytes.
	res, err := s.exports.SaveCustomMax(ctx, filename, pdfBytes, canvas.MaxExportImageBytes+(64<<10), s.choose)
	if err == nil {
		res.Format = model.ExportPDF
		res.MediaType = "application/pdf"
	}
	return s.rememberExport(res, err)
}

func isSVGTagBoundary(b byte) bool {
	return b == '>' || b == '/' || b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func hasSVGOpenTagAt(s string) bool {
	if len(s) < 5 || !strings.EqualFold(s[:4], "<svg") || !isSVGTagBoundary(s[4]) {
		return false
	}
	return strings.IndexByte(s[4:], '>') >= 0
}

func containsSVGOpenTag(s string) bool {
	lower := strings.ToLower(s)
	offset := 0
	for {
		idx := strings.Index(lower[offset:], "<svg")
		if idx < 0 {
			return false
		}
		pos := offset + idx
		if hasSVGOpenTagAt(s[pos:]) {
			return true
		}
		offset = pos + 4
	}
}

func validateCanvasSVG(svgContent string) ([]byte, error) {
	if len(svgContent) > MaxExportSVGBytes {
		return nil, &model.Error{Code: model.ErrValidation, Message: "export SVG exceeds 25 MiB limit"}
	}
	if !utf8.ValidString(svgContent) || strings.IndexByte(svgContent, 0) >= 0 {
		return nil, &model.Error{Code: model.ErrValidation, Message: "export SVG content must be valid UTF-8"}
	}
	trimmed := strings.TrimSpace(strings.TrimPrefix(svgContent, "\uFEFF"))
	if trimmed == "" {
		return nil, &model.Error{Code: model.ErrValidation, Message: "export SVG content is empty"}
	}
	validPrefix := hasSVGOpenTagAt(trimmed)
	if !validPrefix && len(trimmed) >= 5 && strings.EqualFold(trimmed[:5], "<?xml") {
		validPrefix = containsSVGOpenTag(trimmed)
	}
	if !validPrefix {
		return nil, &model.Error{Code: model.ErrValidation, Message: "export SVG content must start with <svg or <?xml containing <svg"}
	}
	return []byte(svgContent), nil
}

// ExportCanvasSVGFile validates a rendered UTF-8 SVG vector canvas export and
// saves it through the native file dialog with .svg extension handling and
// ExportService allowlist registration.
func (s *CanvasService) ExportCanvasSVGFile(ctx context.Context, id string, svgContent string, suggestedName string) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	raw, err := validateCanvasSVG(svgContent)
	if err != nil {
		return model.ExportResult{}, err
	}
	title := strings.TrimSpace(suggestedName)
	if title == "" && strings.TrimSpace(id) != "" && s.workspace != nil {
		if doc, err := s.workspace.GetCanvas(ctx, id); err == nil {
			title = doc.Title
		}
	}
	filename := canvas.SanitizeExportFilename(title, ".svg")
	chooseSVG := s.choose
	if chooseSVG != nil {
		baseChoose := s.choose
		chooseSVG = func(ctx context.Context, name string, format export.FormatInfo) (string, error) {
			format.Extension = ".svg"
			format.MediaType = "image/svg+xml"
			format.Binary = false
			return baseChoose(ctx, name, format)
		}
	}
	res, err := s.exports.SaveCustomMax(ctx, filename, raw, MaxExportSVGBytes, chooseSVG)
	if err == nil {
		res.MediaType = "image/svg+xml"
	}
	return s.rememberExport(res, err)
}
