package desktop

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"edzet/internal/app"
	"edzet/internal/convert"
	"edzet/internal/model"
	"edzet/internal/presentations"
)

type ExportService struct {
	core
	exports   *app.Exports
	workspace *app.Workspace
	choose    app.SaveDialog
	mu        sync.RWMutex
	exported  map[string]struct{}
}

func NewExportService(gate *CoreGate, exports *app.Exports, choose app.SaveDialog) *ExportService {
	return &ExportService{core: core{gate}, exports: exports, choose: choose, exported: make(map[string]struct{})}
}

// AttachExportWorkspace wires the workspace so PPTX export can run
// ExportPPTXWithWarnings with headless SVG rasterization and return fidelity warnings.
func AttachExportWorkspace(s *ExportService, workspace *app.Workspace) {
	if s == nil {
		return
	}
	s.workspace = workspace
}

func (s *ExportService) ExportDocument(ctx context.Context, request model.ExportRequest) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	if request.Format == model.ExportPPTX && s.workspace != nil {
		return s.remember(s.exportPPTXWithWarnings(ctx, request.DocumentID))
	}
	return s.remember(s.exports.ExportWithDialog(ctx, request, s.choose))
}

func (s *ExportService) exportPPTXWithWarnings(ctx context.Context, documentID string) (model.ExportResult, error) {
	doc, deck, err := s.workspace.GetPresentation(ctx, documentID)
	if err != nil {
		return model.ExportResult{}, err
	}
	assetsDir := ""
	if vaultRoot := s.workspace.OpenVaultPath(); vaultRoot != "" {
		assetsDir = filepath.Join(vaultRoot, "assets")
	}
	opts := presentations.PPTXOptions{
		RasterizeSVG: func(svg []byte, w, h int) ([]byte, error) {
			return convert.RasterizeSVGToPNG(ctx, svg, w, h)
		},
	}
	data, warnings, err := presentations.ExportPPTXWithWarnings(deck, assetsDir, opts)
	if err != nil {
		return model.ExportResult{}, err
	}
	title := doc.Title
	if title == "" {
		title = "Presentation"
	}
	result, err := s.exports.SaveCustom(title+".pptx", data, s.choose)
	if err != nil {
		return model.ExportResult{}, err
	}
	result.Format = model.ExportPPTX
	result.MediaType = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	result.Warnings = warnings
	return result, nil
}

// ExportDocumentStyled exports with publication CSS supplied by the webview
// in place of the saved design. Plugins use it through the html:css filter.
func (s *ExportService) ExportDocumentStyled(ctx context.Context, request model.ExportRequest, css *string) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	return s.remember(s.exports.ExportStyledWithDialog(ctx, request, s.choose, css))
}

// ExportDocumentRendered exports with optional publication CSS, pre-rendered
// HTML supplied by the webview (e.g. from plugin block renderers / markdown
// hooks) and head tags plugins added through the html:head filter. Go
// sanitizes all three again, so the webview's own sanitizing is not trusted.
// A non-nil title stands in for the saved one, as the export:before filter set it.
func (s *ExportService) ExportDocumentRendered(ctx context.Context, request model.ExportRequest, css *string, renderedHTML string, headHTML string, title *string) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	return s.remember(s.exports.ExportPreparedWithDialog(ctx, request, s.choose,
		app.ExportOverrides{CSS: css, RenderedHTML: renderedHTML, HeadHTML: headHTML, Title: title}))
}

// ExportDocumentMarkdown exports Markdown or DOCX from a Markdown body the
// webview supplies after plugins filtered it (export:before and
// markdown:beforeRender). A non-nil title stands in for the saved one. The
// saved document is not changed.
func (s *ExportService) ExportDocumentMarkdown(ctx context.Context, request model.ExportRequest, body string, title *string) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	if request.Format != model.ExportMarkdown && request.Format != model.ExportDOCX {
		return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "a filtered body applies to Markdown and DOCX exports only"}
	}
	return s.remember(s.exports.ExportPreparedWithDialog(ctx, request, s.choose, app.ExportOverrides{Body: &body, Title: title}))
}

// SaveCustomExport saves base64 content from a plugin export format to the
// path the user picks in the native save dialog.
func (s *ExportService) SaveCustomExport(ctx context.Context, filename, dataBase64 string) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	if len(dataBase64) > base64.StdEncoding.EncodedLen(app.MaxCustomExport) {
		return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "export exceeds 16 MiB"}
	}
	data, err := base64.StdEncoding.Strict().DecodeString(dataBase64)
	if err != nil {
		return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "export content must be base64"}
	}
	return s.remember(s.exports.SaveCustom(filename, data, s.choose))
}

// SaveCustomExportBytes saves base64 binary content (up to 16 MiB) using the
// provided defaultName and extension through the native save dialog, returning
// the written file path (or empty string if cancelled).
func (s *ExportService) SaveCustomExportBytes(ctx context.Context, defaultName, ext, base64Data string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	result, err := s.remember(s.exports.SaveCustomBytes(defaultName, ext, base64Data, s.choose))
	if err != nil {
		return "", err
	}
	if result.Cancelled {
		return "", nil
	}
	return result.Path, nil
}

// remember allows Open and Reveal for a file written in this session.
func (s *ExportService) remember(result model.ExportResult, err error) (model.ExportResult, error) {
	if err == nil && !result.Cancelled && result.Path != "" {
		s.mu.Lock()
		s.exported[result.Path] = struct{}{}
		s.mu.Unlock()
	}
	return result, err
}

func (s *ExportService) Platform(ctx context.Context) string {
	if err := s.check(ctx); err != nil {
		return ""
	}
	return runtime.GOOS
}

func (s *ExportService) OpenExportedFile(ctx context.Context, path string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.checkExportedFile(path); err != nil {
		return err
	}
	return openExport(path, false)
}

func (s *ExportService) RevealExportedFile(ctx context.Context, path string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.checkExportedFile(path); err != nil {
		return err
	}
	return openExport(path, true)
}

func (s *ExportService) checkExportedFile(path string) error {
	s.mu.RLock()
	_, exported := s.exported[path]
	s.mu.RUnlock()
	if !exported || !filepath.IsAbs(path) {
		return fmt.Errorf("%w: path was not exported in this session", model.ErrValidation)
	}

	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%w: exported file is unavailable", model.ErrValidation)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path {
		return fmt.Errorf("%w: exported file path has changed", model.ErrValidation)
	}
	return nil
}

func (s *ExportService) PreviewHTML(ctx context.Context, documentID string, overrideCSS *string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.exports.PreviewHTML(ctx, documentID, overrideCSS)
}

func (s *ExportService) PrintDocument(ctx context.Context, documentID string) (bool, error) {
	if err := s.check(ctx); err != nil {
		return false, err
	}
	return s.exports.PrintDocument(ctx, documentID)
}
