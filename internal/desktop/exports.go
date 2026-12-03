package desktop

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"fusedocs/internal/app"
	"fusedocs/internal/model"
)

type ExportService struct {
	exports  *app.Exports
	choose   app.SaveDialog
	mu       sync.RWMutex
	exported map[string]struct{}
}

func NewExportService(exports *app.Exports, choose app.SaveDialog) *ExportService {
	return &ExportService{exports: exports, choose: choose, exported: make(map[string]struct{})}
}

func (s *ExportService) ExportDocument(ctx context.Context, request model.ExportRequest) (model.ExportResult, error) {
	return s.remember(s.exports.ExportWithDialog(ctx, request, s.choose))
}

// ExportDocumentStyled exports with publication CSS supplied by the webview
// in place of the saved design. Plugins use it through the html:css filter.
func (s *ExportService) ExportDocumentStyled(ctx context.Context, request model.ExportRequest, css *string) (model.ExportResult, error) {
	return s.remember(s.exports.ExportStyledWithDialog(ctx, request, s.choose, css))
}

// SaveCustomExport saves base64 content from a plugin export format to the
// path the user picks in the native save dialog.
func (s *ExportService) SaveCustomExport(filename, dataBase64 string) (model.ExportResult, error) {
	if len(dataBase64) > base64.StdEncoding.EncodedLen(app.MaxCustomExport) {
		return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "export exceeds 16 MiB"}
	}
	data, err := base64.StdEncoding.Strict().DecodeString(dataBase64)
	if err != nil {
		return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "export content must be base64"}
	}
	return s.remember(s.exports.SaveCustom(filename, data, s.choose))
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

func (s *ExportService) Platform() string {
	return runtime.GOOS
}

func (s *ExportService) OpenExportedFile(path string) error {
	if err := s.checkExportedFile(path); err != nil {
		return err
	}
	return openExport(path, false)
}

func (s *ExportService) RevealExportedFile(path string) error {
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
	return s.exports.PreviewHTML(ctx, documentID, overrideCSS)
}

func (s *ExportService) PrintDocument(ctx context.Context, documentID string) (bool, error) {
	return s.exports.PrintDocument(ctx, documentID)
}
