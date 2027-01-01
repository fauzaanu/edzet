package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"edzet/internal/browser/trail"
	"edzet/internal/export"
	"edzet/internal/model"

	"github.com/google/uuid"
)

const MaxInlineExport = 8 << 20

type Exports struct {
	workspace    *Workspace
	workspaceDir string
}

type SaveDialog func(ctx context.Context, filename string, format export.FormatInfo) (string, error)

func NewExports(workspace *Workspace, workspaceDir string) *Exports {
	return &Exports{workspace: workspace, workspaceDir: workspaceDir}
}

// ExportDocument returns bounded inline content or writes a new artifact to
// the workspace-owned exports directory.
func (s *Exports) ExportDocument(ctx context.Context, request model.ExportRequest) (model.ExportResult, error) {
	return s.export(ctx, request, nil, nil)
}

// ExportWithDialog grants a path directly from the desktop's native chooser.
func (s *Exports) ExportWithDialog(ctx context.Context, request model.ExportRequest, choose SaveDialog) (model.ExportResult, error) {
	return s.ExportStyledWithDialog(ctx, request, choose, nil)
}

// ExportStyledWithDialog exports like ExportWithDialog. A non-nil overrideCSS
// replaces the publication CSS for this export only, which is how desktop
// plugins extend it through the html:css filter. The CSS passes the same
// sanitizer. While HTML Design is off the saved design is never the base.
func (s *Exports) ExportStyledWithDialog(ctx context.Context, request model.ExportRequest, choose SaveDialog, overrideCSS *string) (model.ExportResult, error) {
	return s.ExportRenderedWithDialog(ctx, request, choose, overrideCSS, "")
}

// ExportRenderedWithDialog exports like ExportStyledWithDialog, additionally
// forwarding pre-rendered HTML (from plugin block renderers / markdown hooks)
// into export.Document.RenderedHTML.
func (s *Exports) ExportRenderedWithDialog(ctx context.Context, request model.ExportRequest, choose SaveDialog, overrideCSS *string, renderedHTML string) (model.ExportResult, error) {
	return s.ExportPreparedWithDialog(ctx, request, choose, ExportOverrides{CSS: overrideCSS, RenderedHTML: renderedHTML})
}

// MaxExportBody bounds a Markdown body the webview supplies for one export.
const MaxExportBody = 16 << 20

// ExportOverrides holds what the desktop's export pipeline changed for one
// export, after plugins ran their filters. The saved document is never
// touched. Every field passes the same checks and sanitizers as saved content.
type ExportOverrides struct {
	// CSS replaces the publication CSS when not nil.
	CSS *string
	// RenderedHTML replaces the rendered body of HTML and PDF output.
	RenderedHTML string
	// HeadHTML adds head tags to HTML and PDF output. Only inert meta and link tags survive.
	HeadHTML string
	// Body replaces the Markdown body when not nil, which Markdown and DOCX output read.
	Body *string
	// Title replaces the document title when not nil, in the output and its suggested filename.
	Title *string
}

// ExportPreparedWithDialog exports the saved document with the overrides of
// the desktop's export pipeline applied.
func (s *Exports) ExportPreparedWithDialog(ctx context.Context, request model.ExportRequest, choose SaveDialog, overrides ExportOverrides) (model.ExportResult, error) {
	if overrides.Body != nil && len(*overrides.Body) > MaxExportBody {
		return model.ExportResult{}, invalid("export body exceeds 16 MiB")
	}
	if overrides.Title != nil {
		title := strings.Join(strings.Fields(*overrides.Title), " ")
		if len(title) > 300 {
			return model.ExportResult{}, invalid("export title exceeds 300 characters")
		}
		overrides.Title = &title
	}
	if request.Destination == "" {
		return s.exportWith(ctx, request, choose, overrides)
	}
	dir, err := filepath.Abs(s.workspaceDir)
	if err != nil {
		return model.ExportResult{}, err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return model.ExportResult{}, err
	}
	result, err := s.exportWith(ctx, request, choose, overrides)
	if err == nil {
		result.Path = filepath.Join(dir, "exports", filepath.FromSlash(request.Destination))
	}
	return result, err
}

// MaxCustomExport bounds content the desktop webview hands over for saving.
const MaxCustomExport = 16 << 20

var customExtension = regexp.MustCompile(`^\.[a-z0-9]{1,10}$`)

// SaveCustom writes content produced in the desktop webview, such as a plugin
// export format, to the path the user picks in the native save dialog.
func (s *Exports) SaveCustom(ctx context.Context, filename string, data []byte, choose SaveDialog) (model.ExportResult, error) {
	return s.SaveCustomMax(ctx, filename, data, MaxCustomExport, choose)
}

// normalizeSelectedExportPath validates a native save-dialog destination against
// expectedExt. When the user enters a filename without any extension (e.g.
// "board" instead of "board.png"), expectedExt is appended cleanly. Matching
// extensions are accepted case-insensitively (.jpg and .jpeg are treated as
// equivalent), while a different explicit extension is rejected.
func normalizeSelectedExportPath(destination, expectedExt string) (string, error) {
	if destination == "" {
		return "", nil
	}
	expected := strings.ToLower(strings.TrimSpace(expectedExt))
	if expected == "" {
		return destination, nil
	}
	actual := filepath.Ext(destination)
	if actual == "" {
		base := filepath.Base(destination)
		if strings.HasSuffix(destination, string(os.PathSeparator)) || base == "" || base == "." || base == ".." || base == string(os.PathSeparator) {
			return "", invalid("selected filename must use extension %s", expected)
		}
		return destination + expected, nil
	}
	if strings.EqualFold(actual, expected) {
		return destination, nil
	}
	if (expected == ".jpg" && strings.EqualFold(actual, ".jpeg")) ||
		(expected == ".jpeg" && strings.EqualFold(actual, ".jpg")) {
		return destination, nil
	}
	return "", invalid("selected filename must use extension %s", expected)
}

// SaveCustomMax writes content up to maxBytes to the path the user picks in
// the native save dialog.
func (s *Exports) SaveCustomMax(ctx context.Context, filename string, data []byte, maxBytes int, choose SaveDialog) (model.ExportResult, error) {
	extension := strings.ToLower(filepath.Ext(filename))
	if !customExtension.MatchString(extension) {
		return model.ExportResult{}, invalid("export filename needs a short alphanumeric extension")
	}
	if maxBytes <= 0 {
		maxBytes = MaxCustomExport
	}
	if len(data) > maxBytes {
		return model.ExportResult{}, invalid("export exceeds %d MiB", maxBytes>>20)
	}
	if choose == nil {
		return model.ExportResult{}, &model.Error{Code: model.ErrUnavailable, Message: "save dialog is unavailable"}
	}
	format := export.FormatInfo{Extension: extension, MediaType: "application/octet-stream", Binary: true}
	result := model.ExportResult{MediaType: format.MediaType,
		Filename: suggestedName(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))) + extension}
	destination, err := choose(ctx, result.Filename, format)
	if err != nil {
		return model.ExportResult{}, err
	}
	if destination == "" {
		result.Cancelled = true
		return result, nil
	}
	destination, err = normalizeSelectedExportPath(destination, extension)
	if err != nil {
		return model.ExportResult{}, err
	}
	if err := writeSelectedExport(destination, data); err != nil {
		return model.ExportResult{}, err
	}
	result.Path = destination
	result.Filename = filepath.Base(destination)
	return result, nil
}

// SaveCustomBytes decodes a base64 binary payload (up to 16 MiB) and writes it
// via SaveCustom using the normalized defaultName + ext.
func (s *Exports) SaveCustomBytes(ctx context.Context, defaultName, ext, base64Data string, choose SaveDialog) (model.ExportResult, error) {
	ext = strings.TrimSpace(ext)
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	ext = strings.ToLower(ext)
	if !customExtension.MatchString(ext) {
		return model.ExportResult{}, invalid("export extension must be a short alphanumeric extension")
	}
	if len(base64Data) > base64.StdEncoding.EncodedLen(MaxCustomExport) {
		return model.ExportResult{}, invalid("export exceeds 16 MiB")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(base64Data)
	if err != nil {
		return model.ExportResult{}, invalid("export content must be base64")
	}
	base := strings.TrimSuffix(filepath.Base(strings.TrimSpace(defaultName)), filepath.Ext(strings.TrimSpace(defaultName)))
	if base == "" || base == "." || base == "/" {
		base = "export"
	}
	return s.SaveCustom(ctx, base+ext, data, choose)
}

func (s *Exports) export(ctx context.Context, request model.ExportRequest, choose SaveDialog, overrideCSS *string) (model.ExportResult, error) {
	return s.exportWith(ctx, request, choose, ExportOverrides{CSS: overrideCSS})
}

func (s *Exports) exportWith(ctx context.Context, request model.ExportRequest, choose SaveDialog, overrides ExportOverrides) (model.ExportResult, error) {
	format, err := export.Format(request.Format)
	if err != nil {
		return model.ExportResult{}, err
	}
	destination := request.Destination
	if destination != "" && (!safeRelative(destination) || !strings.EqualFold(filepath.Ext(destination), format.Extension)) {
		return model.ExportResult{}, invalid("destination must be a relative export filename with extension %s", format.Extension)
	}
	// A designed PDF is part of HTML Design.
	if request.Format == model.ExportHTMLPDF {
		if err := s.workspace.RequireHTMLDesign(); err != nil {
			return model.ExportResult{}, err
		}
	}
	document, err := s.savedExportWith(ctx, request.DocumentID, overrides.Body, overrides.Title)
	if err != nil {
		return model.ExportResult{}, err
	}
	if document.Media != nil {
		defer document.Media.Close()
	}
	if err := exportKindAllowed(document.Kind, request.Format); err != nil {
		return model.ExportResult{}, err
	}
	if strings.TrimSpace(overrides.RenderedHTML) != "" {
		document.RenderedHTML = overrides.RenderedHTML
	}
	s.applyDesign(&document, overrides.CSS)
	result := model.ExportResult{Format: request.Format, Filename: suggestedName(document.Title) + format.Extension, MediaType: format.MediaType}
	selected := destination == "" && choose != nil
	if selected {
		destination, err = choose(ctx, result.Filename, format)
		if err != nil {
			return model.ExportResult{}, err
		}
		if destination == "" {
			result.Cancelled = true
			return result, nil
		}
		destination, err = normalizeSelectedExportPath(destination, format.Extension)
		if err != nil {
			return model.ExportResult{}, err
		}
	}
	data, warnings, err := export.RenderWithWarnings(ctx, document, request.Format, overrides.HeadHTML)
	if err != nil {
		return model.ExportResult{}, err
	}
	result.Warnings = warnings
	switch {
	case selected:
		err = writeSelectedExport(destination, data)
	case destination != "":
		err = s.writeWorkspaceExport(destination, data)
	default:
		if len(data) > MaxInlineExport {
			return model.ExportResult{}, invalid("export is too large to return inline")
		}
		result.Encoding = "utf-8"
		result.Content = string(data)
		if format.Binary {
			result.Encoding = "base64"
			result.Content = base64.StdEncoding.EncodeToString(data)
		}
	}
	if err != nil {
		return model.ExportResult{}, err
	}
	result.Path = destination
	if destination != "" {
		result.Filename = filepath.Base(destination)
	}
	return result, nil
}

// PreviewHTML renders the HTML Design preview. A nil override uses the saved
// design. It belongs to HTML Design and fails while the plugin is off.
func (s *Exports) PreviewHTML(ctx context.Context, id string, overrideCSS *string) (string, error) {
	if err := s.workspace.RequireHTMLDesign(); err != nil {
		return "", err
	}
	document, err := s.savedExport(ctx, id)
	if err != nil {
		return "", err
	}
	if document.Media != nil {
		defer document.Media.Close()
	}
	s.applyDesign(&document, overrideCSS)
	markup, _, err := export.RenderWithWarnings(ctx, document, model.ExportHTML, "")
	return string(markup), err
}

func (s *Exports) PrintDocument(ctx context.Context, id string) (bool, error) {
	document, err := s.savedExport(ctx, id)
	if err != nil {
		return false, err
	}
	if document.Media != nil {
		defer document.Media.Close()
	}
	document.HTMLCSS = nil
	markup, _, err := export.RenderWithWarnings(ctx, document, model.ExportHTML, "")
	if err != nil {
		return false, err
	}
	return export.PrintHTML(markup)
}

func (s *Exports) savedExport(ctx context.Context, id string) (export.Document, error) {
	return s.savedExportWith(ctx, id, nil, nil)
}

// savedExportWith reads the saved snapshot. A non-nil body or title stands in
// for the saved one in this export only.
func (s *Exports) savedExportWith(ctx context.Context, id string, body, title *string) (export.Document, error) {
	w := s.workspace
	w.vaultMu.Lock()
	snapshot, err := w.store.SavedSnapshot(ctx, id)
	if err != nil {
		w.vaultMu.Unlock()
		return export.Document{}, err
	}
	if body != nil {
		snapshot.Body = *body
	}
	if snapshot.Kind == model.DocumentBrowser {
		_, snapshot.Body, _ = trail.SplitStored(snapshot.Body)
	}
	if title != nil {
		snapshot.Title = *title
	}
	document := export.FromSnapshot(snapshot)
	document.Typography = export.Typography{
		Dhivehi:    readFontSetting(ctx, w, model.SettingDhivehiFontFamily),
		English:    readFontSetting(ctx, w, model.SettingEnglishFontFamily),
		LineHeight: readNumberSetting(ctx, w, model.SettingLineHeight),
	}
	document.Date = time.Now().Format("2006-01-02")
	if w.opened != "" {
		item, err := w.store.GetDocument(ctx, id)
		if err != nil {
			w.vaultMu.Unlock()
			return export.Document{}, err
		}
		// An export of a document from a different project must not resolve
		// relative paths against whoever opened this vault most recently.
		if item.ProjectID == w.activeProject {
			document.Media, _ = w.openMediaVault()
		}
	}
	w.vaultMu.Unlock()
	if hasLayout(snapshot.Kind) {
		if rawCitations, err := w.GetDocumentMeta(ctx, id, "citations"); err == nil && len(rawCitations) > 0 {
			document.Citations = export.CitationsFromRaw(rawCitations)
		}
	}
	return document, nil
}

// exportKindAllowed keeps decks and spreadsheets on their own export tools:
// the document engines would flatten them into one long page. Presentations
// still export as Markdown and HTML here, which export_presentation uses.
func exportKindAllowed(kind model.DocumentKind, format model.ExportFormat) error {
	switch kind {
	case model.DocumentSpreadsheet:
		switch format {
		case model.ExportMarkdown, model.ExportHTML, model.ExportDOCX, model.ExportPDF, model.ExportHTMLPDF, model.ExportPPTX:
			return &model.Error{Code: model.ErrValidation, Message: "Spreadsheets export as XLSX, CSV or TSV. Use edzet_export_spreadsheet."}
		}
	case model.DocumentPresentation:
		switch format {
		case model.ExportDOCX, model.ExportPDF, model.ExportHTMLPDF:
			return &model.Error{Code: model.ErrValidation, Message: "Presentations export as PowerPoint, Markdown or HTML. Use edzet_export_presentation."}
		}
	case model.DocumentBrowser:
		switch format {
		case model.ExportDOCX, model.ExportPDF, model.ExportHTMLPDF, model.ExportPPTX:
			return &model.Error{Code: model.ErrValidation, Message: "Browser workspaces export as Markdown or HTML."}
		}
	case model.DocumentDesign:
		return invalid("Use edzet_export_design for PNG, JPEG, WebP or PDF")
	case model.DocumentCanvas:
		switch format {
		case model.ExportMarkdown, model.ExportHTML, model.ExportDOCX, model.ExportPDF, model.ExportHTMLPDF, model.ExportPPTX:
			return &model.Error{Code: model.ErrValidation, Message: "Canvases export as JSON Canvas (.canvas). Use canvas export."}
		}
	}
	return nil
}

func readNumberSetting(ctx context.Context, w *Workspace, key model.SettingKey) float64 {
	setting, err := w.store.GetSetting(ctx, key)
	if err != nil {
		return 0
	}
	var n float64
	if err := json.Unmarshal(setting.Value, &n); err != nil || n < 0.5 || n > 5 {
		return 0
	}
	return n
}

func readFontSetting(ctx context.Context, w *Workspace, key model.SettingKey) string {
	setting, err := w.store.GetSetting(ctx, key)
	if err != nil {
		return ""
	}
	var name string
	if err := json.Unmarshal(setting.Value, &name); err != nil {
		return ""
	}
	return name
}

func suggestedName(title string) string {
	var name strings.Builder
	for _, r := range title {
		if strings.ContainsRune("/\\:*?\"<>|", r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if name.Len() > 150 {
			break
		}
		name.WriteRune(r)
	}
	result := strings.Trim(name.String(), " .")
	if result == "" {
		return "Edzet"
	}
	return result
}

func safeRelative(path string) bool {
	native := filepath.FromSlash(path)
	return filepath.IsLocal(path) && native == filepath.Clean(path) && native != "." &&
		!strings.ContainsAny(path, "\\:\x00")
}

func (s *Exports) writeWorkspaceExport(path string, data []byte) error {
	path = filepath.FromSlash(path)
	// The workspace owner supplied this trusted base at startup.
	workspace, err := os.OpenRoot(s.workspaceDir)
	if err != nil {
		return err
	}
	defer workspace.Close()
	if err := workspace.Mkdir("exports", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	root, err := openExportDirectory(workspace, "exports")
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := openExportDirectory(root, filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return writeExportFile(dir, filepath.Base(path), data, false)
}

func writeSelectedExport(path string, data []byte) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return invalid("invalid native save path")
	}
	volume := filepath.VolumeName(path)
	rootPath := volume + string(os.PathSeparator)
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return err
	}
	defer root.Close()
	relative, err := filepath.Rel(rootPath, filepath.Dir(path))
	if err != nil {
		return err
	}
	dir, err := openExportDirectory(root, relative)
	if err != nil {
		return err
	}
	defer dir.Close()
	return writeExportFile(dir, filepath.Base(path), data, true)
}

func openExportDirectory(root *os.Root, relative string) (*os.Root, error) {
	dir, err := root.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	if relative == "." {
		return dir, nil
	}
	for _, component := range strings.Split(relative, string(os.PathSeparator)) {
		info, err := dir.Lstat(component)
		if err != nil {
			dir.Close()
			return nil, err
		}
		if !info.IsDir() {
			dir.Close()
			return nil, invalid("export directory must be a real directory")
		}
		next, err := dir.OpenRoot(component)
		dir.Close()
		if err != nil {
			return nil, err
		}
		dir = next
	}
	return dir, nil
}

func writeExportFile(dir *os.Root, name string, data []byte, overwrite bool) error {
	info, err := dir.Lstat(name)
	switch {
	case err == nil && (!overwrite || !info.Mode().IsRegular()):
		return invalid("export destination already exists or is not a regular file")
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return err
	}
	temporary := ".edzet-" + uuid.NewString()
	file, err := dir.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(temporary)
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if overwrite {
		return dir.Rename(temporary, name)
	}
	if err := dir.Link(temporary, name); errors.Is(err, os.ErrExist) {
		return invalid("export destination already exists")
	} else {
		return err
	}
}
