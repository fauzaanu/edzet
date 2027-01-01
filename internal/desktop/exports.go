package desktop

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"edzet/internal/app"
	"edzet/internal/convert"
	"edzet/internal/mailmerge"
	"edzet/internal/model"
	"edzet/internal/presentations"
)

// MailMergeProgressEvent is emitted during desktop mail merge exports with
// lightweight {done, total} counters (never cell contents or paths).
const MailMergeProgressEvent = "mailmerge:progress"

// MailMergeProgress reports batch mail merge progress to the desktop webview.
type MailMergeProgress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// PickedMailMergeFile is an external data file chosen through the native open
// dialog, returned as basename + base64 without exposing raw filesystem paths.
type PickedMailMergeFile struct {
	Filename   string `json:"filename"`
	DataBase64 string `json:"dataBase64,omitempty"`
	Cancelled  bool   `json:"cancelled,omitempty"`
}

type ExportService struct {
	core
	exports           *app.Exports
	workspace         *app.Workspace
	choose            app.SaveDialog
	chooseDir         app.DirDialog
	openFile          app.OpenFileDialog
	emitMergeProgress func(MailMergeProgress)
	printHTML         func(context.Context, string) error
	mu                sync.RWMutex
	exported          map[string]struct{}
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

// AttachExportMailMerge wires native directory/file dialogs and progress event
// emission used by desktop mail merge operations.
func AttachExportMailMerge(s *ExportService, chooseDir app.DirDialog, openFile app.OpenFileDialog, emitProgress func(MailMergeProgress)) {
	if s == nil {
		return
	}
	s.chooseDir = chooseDir
	s.openFile = openFile
	s.emitMergeProgress = emitProgress
}

// AttachExportPrinter wires an optional HTML print handler (such as Electron's
// ShellBridge print.html RPC) used by PrintDocument instead of the in-process
// macOS WebKit print sheet.
func AttachExportPrinter(s *ExportService, printHTML func(context.Context, string) error) {
	if s == nil {
		return
	}
	s.printHTML = printHTML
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
	result, err := s.exports.SaveCustom(ctx, title+".pptx", data, s.choose)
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
	return s.remember(s.exports.SaveCustom(ctx, filename, data, s.choose))
}

// SaveCustomExportBytes saves base64 binary content (up to 16 MiB) using the
// provided defaultName and extension through the native save dialog, returning
// the written file path (or empty string if cancelled).
func (s *ExportService) SaveCustomExportBytes(ctx context.Context, defaultName, ext, base64Data string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	result, err := s.remember(s.exports.SaveCustomBytes(ctx, defaultName, ext, base64Data, s.choose))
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

// RememberExportedFile registers an existing regular file written during this
// session (such as a browser download saved into .edzet-assets/) so the UI can
// invoke OpenExportedFile and RevealExportedFile on it safely. Kept as a
// package function (not a method on ExportService) so it is never exposed over
// frontend RPC.
func RememberExportedFile(s *ExportService, path string) {
	if s == nil {
		return
	}
	cleaned := strings.TrimSpace(path)
	if cleaned == "" || !filepath.IsAbs(cleaned) {
		return
	}
	resolved, err := filepath.EvalSymlinks(cleaned)
	if err != nil {
		return
	}
	info, err := os.Lstat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	s.mu.Lock()
	s.exported[resolved] = struct{}{}
	s.mu.Unlock()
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
	if s.printHTML != nil {
		emptyCSS := ""
		rendered, err := s.exports.ExportStyledWithDialog(ctx, model.ExportRequest{
			DocumentID: documentID,
			Format:     model.ExportHTML,
		}, nil, &emptyCSS)
		if err != nil {
			return false, err
		}
		if err := s.printHTML(ctx, rendered.Content); err != nil {
			return false, err
		}
		return true, nil
	}
	return s.exports.PrintDocument(ctx, documentID)
}

func (s *ExportService) InspectMailMerge(ctx context.Context, req app.InspectMailMergeRequest) (app.MailMergeInspection, error) {
	if err := s.check(ctx); err != nil {
		return app.MailMergeInspection{}, err
	}
	if s.workspace == nil {
		return app.MailMergeInspection{}, &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
	}
	return s.workspace.InspectMailMerge(ctx, req)
}

func (s *ExportService) PreviewMailMergeRecord(ctx context.Context, req app.PreviewMailMergeRequest) (app.MailMergePreview, error) {
	if err := s.check(ctx); err != nil {
		return app.MailMergePreview{}, err
	}
	return s.exports.PreviewMailMergeRecord(ctx, req)
}

func (s *ExportService) ConfigureMailMerge(ctx context.Context, req app.ConfigureMailMergeRequest) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	if s.workspace == nil {
		return model.Document{}, &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
	}
	return s.workspace.ConfigureMailMerge(ctx, req)
}

func (s *ExportService) ConvertToMergeFields(ctx context.Context, req app.ConvertToMergeFieldsRequest) (app.ConvertToMergeFieldsResult, error) {
	if err := s.check(ctx); err != nil {
		return app.ConvertToMergeFieldsResult{}, err
	}
	if s.workspace == nil {
		return app.ConvertToMergeFieldsResult{}, &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
	}
	return s.workspace.ConvertToMergeFields(ctx, req)
}

// PickMailMergeSource opens a native file chooser filtered to .xlsx, .csv, and
// .tsv, reads up to 16 MiB, and returns the basename and base64 payload without
// exposing raw filesystem paths.
func (s *ExportService) PickMailMergeSource(ctx context.Context) (PickedMailMergeFile, error) {
	if err := s.check(ctx); err != nil {
		return PickedMailMergeFile{}, err
	}
	if s.openFile == nil {
		return PickedMailMergeFile{}, &model.Error{Code: model.ErrUnavailable, Message: "file picker is unavailable"}
	}
	path, err := s.openFile(ctx, "Select mail merge data file", []string{".xlsx", ".csv", ".tsv"})
	if err != nil {
		return PickedMailMergeFile{}, err
	}
	if strings.TrimSpace(path) == "" {
		return PickedMailMergeFile{Cancelled: true}, nil
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".xlsx", ".csv", ".tsv":
	default:
		return PickedMailMergeFile{}, &model.Error{Code: model.ErrValidation, Message: "select an .xlsx, .csv, or .tsv data file"}
	}
	f, err := os.Open(path)
	if err != nil {
		return PickedMailMergeFile{}, &model.Error{Code: model.ErrUnavailable, Message: "could not open selected data file"}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, app.MaxMailMergeExternalBytes+1))
	if err != nil {
		return PickedMailMergeFile{}, &model.Error{Code: model.ErrUnavailable, Message: "could not read selected data file"}
	}
	if len(data) > app.MaxMailMergeExternalBytes {
		return PickedMailMergeFile{}, &model.Error{Code: model.ErrValidation, Message: "selected data file exceeds 16 MiB"}
	}
	return PickedMailMergeFile{
		Filename:   filepath.Base(path),
		DataBase64: base64.StdEncoding.EncodeToString(data),
	}, nil
}

// ExportMailMerge runs a desktop mail merge export using native dialogs,
// emitting lightweight mailmerge:progress events ({done, total}) and
// remembering exported output files for OpenExportedFile/RevealExportedFile.
func (s *ExportService) ExportMailMerge(ctx context.Context, req app.MailMergeExportRequest) (app.MailMergeExportResult, error) {
	if err := s.check(ctx); err != nil {
		return app.MailMergeExportResult{}, err
	}
	var onProgress func(done, total int, label string)
	if s.emitMergeProgress != nil {
		onProgress = func(done, total int, _ string) {
			s.emitMergeProgress(MailMergeProgress{Done: done, Total: total})
		}
	}
	result, err := s.exports.ExportMailMergeWithDialogs(ctx, req, s.choose, s.chooseDir, onProgress)
	if err != nil || result.Cancelled {
		return result, err
	}
	s.mu.Lock()
	switch result.OutputMode {
	case mailmerge.OutputCombined, mailmerge.OutputZIP:
		if result.Path != "" {
			s.exported[result.Path] = struct{}{}
		}
	case mailmerge.OutputFolder:
		if result.Path != "" {
			for _, name := range result.Files {
				s.exported[filepath.Join(result.Path, name)] = struct{}{}
			}
		}
	}
	s.mu.Unlock()
	return result, nil
}
