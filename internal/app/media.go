package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"edzet/internal/convert"
	"edzet/internal/model"
	"edzet/internal/vault"
)

// OpenMediaVault captures the active vault for an operation without holding
// the workspace mutex while the caller copies or streams a file.
func (w *Workspace) OpenMediaVault() (*vault.Disk, error) {
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	return w.openMediaVault()
}

// OpenMediaFile opens a confined media file from the active vault using a
// persistent read-only *vault.Disk handle guarded by mediaMu, avoiding both
// vaultMu contention and per-request os.OpenRoot / EvalSymlinks syscalls.
func (w *Workspace) OpenMediaFile(name string) (*os.File, fs.FileInfo, vault.MediaType, string, error) {
	w.mediaMu.RLock()
	if w.mediaDisk != nil {
		file, info, media, err := w.mediaDisk.OpenMediaWithInfo(name)
		vaultPath := w.mediaPath
		w.mediaMu.RUnlock()
		return file, info, media, vaultPath, err
	}
	path := w.mediaPath
	w.mediaMu.RUnlock()
	if path == "" {
		return nil, nil, vault.MediaType{}, "", os.ErrNotExist
	}
	// Lazily open the cached media disk handle on first request.
	w.mediaMu.Lock()
	if w.mediaDisk == nil && w.mediaPath != "" {
		disk, err := vault.Open(w.mediaPath)
		if err != nil {
			w.mediaMu.Unlock()
			return nil, nil, vault.MediaType{}, "", err
		}
		if disk.Path != w.mediaPath {
			_ = disk.Close()
			w.mediaMu.Unlock()
			return nil, nil, vault.MediaType{}, "", os.ErrNotExist
		}
		w.mediaDisk = disk
	}
	if w.mediaDisk == nil {
		w.mediaMu.Unlock()
		return nil, nil, vault.MediaType{}, "", os.ErrNotExist
	}
	file, info, media, err := w.mediaDisk.OpenMediaWithInfo(name)
	vaultPath := w.mediaPath
	w.mediaMu.Unlock()
	return file, info, media, vaultPath, err
}

// setMediaVaultPath updates the cached media vault root and closes any prior handle.
func (w *Workspace) setMediaVaultPath(path string) {
	w.mediaMu.Lock()
	if w.mediaDisk != nil {
		_ = w.mediaDisk.Close()
		w.mediaDisk = nil
	}
	w.mediaPath = path
	w.mediaMu.Unlock()
}

// CloseMediaVault releases the persistent media vault handle on shutdown.
func (w *Workspace) CloseMediaVault() {
	w.setMediaVaultPath("")
}

// AssetsDir returns the canonical path to the open vault's assets/ directory,
// or an error if no vault is currently open.
func (w *Workspace) AssetsDir() (string, error) {
	w.vaultMu.Lock()
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil {
		return "", err
	}
	defer disk.Close()
	return filepath.Join(disk.Path, vault.MediaDir), nil
}

// BrowserAssetsDir returns the canonical path to the open vault's .edzet-assets/
// directory for browser downloads, verifying that an existing entry is a real
// directory (never a symlink) inside the open vault.
func (w *Workspace) BrowserAssetsDir() (string, error) {
	w.vaultMu.Lock()
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil {
		return "", err
	}
	defer disk.Close()
	return validateBrowserAssetsDir(disk.Path)
}

// BrowserAssetsDirForProject returns the canonical path to projectID's
// .edzet-assets/ directory when projectID is the open folder or a visible
// sidebar folder. When projectID is empty, it falls back to BrowserAssetsDir().
func (w *Workspace) BrowserAssetsDirForProject(ctx context.Context, projectID string) (string, error) {
	trimmed := strings.TrimSpace(projectID)
	if trimmed == "" {
		return w.BrowserAssetsDir()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	folder, err := w.SidebarFolder(ctx, trimmed)
	if err != nil {
		return "", err
	}
	disk, err := vault.Open(folder.Path)
	if err != nil {
		return "", vaultFailure(err)
	}
	defer disk.Close()
	return validateBrowserAssetsDir(disk.Path)
}

func validateBrowserAssetsDir(vaultPath string) (string, error) {
	dirPath := filepath.Join(vaultPath, vault.BrowserAssetsDir)
	if info, statErr := os.Lstat(dirPath); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", invalid("%s must be a real directory inside the vault", vault.BrowserAssetsDir)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return "", vaultFailure(statErr)
	}
	return dirPath, nil
}

// ListFolderAssets lists all regular files inside the open vault's .edzet-assets/
// and legacy assets/ directories (any extension), sorted by modification time descending.
func (w *Workspace) ListFolderAssets(ctx context.Context) ([]vault.VaultAsset, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w.vaultMu.Lock()
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil {
		return nil, err
	}
	defer disk.Close()
	items, err := disk.ListAllAssets()
	if err != nil {
		return nil, vaultFailure(err)
	}
	return items, nil
}

// ListAllFolderFiles lists all non-internal regular files in the open vault root
// and 1-level visible subfolders.
func (w *Workspace) ListAllFolderFiles(ctx context.Context) ([]vault.FolderEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w.vaultMu.Lock()
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil {
		return nil, err
	}
	defer disk.Close()
	entries, err := disk.ListAllFolderFiles()
	if err != nil {
		return nil, vaultFailure(err)
	}
	return entries, nil
}

// ResolveVaultFile validates that relPath names a non-escaping, non-symlink
// regular file inside the open vault and returns its canonical absolute path.
func (w *Workspace) ResolveVaultFile(relPath string) (string, error) {
	w.vaultMu.Lock()
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil {
		return "", err
	}
	defer disk.Close()
	fullPath, err := disk.ConfinedFilePath(relPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", &model.Error{Code: model.ErrNotFound, Message: "vault file not found: " + relPath}
		}
		return "", invalid("invalid vault file path: %s", err.Error())
	}
	return fullPath, nil
}

// DeleteVaultAsset removes one regular file of any extension strictly confined
// to .edzet-assets/<name> or assets/<name> and emits workspace:changed.
func (w *Workspace) DeleteVaultAsset(ctx context.Context, relPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	w.vaultMu.Lock()
	disk, err := w.openMediaVault()
	project := w.activeProject
	w.vaultMu.Unlock()
	if err != nil {
		return err
	}
	defer disk.Close()
	if err := disk.DeleteAsset(relPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &model.Error{Code: model.ErrNotFound, Message: "asset file not found: " + relPath}
		}
		return invalid("could not delete asset: %s", err.Error())
	}
	event := change("delete_media")
	event.media = relPath
	event.project(project)
	w.emit(event)
	return nil
}

const (
	defaultReadAssetMaxChars    = 24_000
	defaultReadAssetPDFMaxChars = 48_000
	maxReadAssetMaxChars        = 100_000
	defaultPDFPageWindow        = 5
)

// ReadAssetRequest describes a confined, read-only read of a vault asset inside
// .edzet-assets/ or assets/.
type ReadAssetRequest struct {
	ProjectID string `json:"projectId,omitempty"`
	Path      string `json:"path"`
	StartPage int    `json:"startPage,omitempty"`
	EndPage   int    `json:"endPage,omitempty"`
	Offset    int    `json:"offset,omitempty"`
	MaxChars  int    `json:"maxChars,omitempty"`
}

// ReadAssetResult returns bounded extracted text (or metadata for binary files)
// from a vault asset in .edzet-assets/ or assets/.
type ReadAssetResult struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	SizeBytes  int64  `json:"sizeBytes"`
	TotalPages int    `json:"totalPages,omitempty"`
	StartPage  int    `json:"startPage,omitempty"`
	EndPage    int    `json:"endPage,omitempty"`
	Offset     int    `json:"offset,omitempty"`
	NextOffset int    `json:"nextOffset,omitempty"`
	TotalChars int    `json:"totalChars,omitempty"`
	Text       string `json:"text,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Note       string `json:"note,omitempty"`
}

// ReadVaultAsset reads text from a single regular file strictly confined to
// .edzet-assets/<name> or assets/<name> via os.Root, supporting page-ranged PDF
// extraction, DOCX conversion, UTF-8 text/structured files, and binary metadata.
func (w *Workspace) ReadVaultAsset(ctx context.Context, req ReadAssetRequest) (ReadAssetResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ReadAssetResult{}, err
	}
	dir, name, relPath, ok := parseVaultAssetPath(req.Path)
	if !ok {
		return ReadAssetResult{}, invalid("asset path must name a file directly inside .edzet-assets/ or assets/")
	}

	disk, err := w.openAssetVaultDisk(ctx, req.ProjectID)
	if err != nil {
		return ReadAssetResult{}, err
	}
	defer disk.Close()

	// Validate full non-symlink confinement inside the vault root first.
	if _, err := disk.ConfinedFilePath(relPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ReadAssetResult{}, &model.Error{Code: model.ErrNotFound, Message: "asset file not found: " + relPath}
		}
		return ReadAssetResult{}, invalid("invalid asset path: %s", err.Error())
	}

	assetDirPath := filepath.Join(disk.Path, dir)
	assetDirInfo, err := os.Lstat(assetDirPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ReadAssetResult{}, &model.Error{Code: model.ErrNotFound, Message: "asset file not found: " + relPath}
		}
		return ReadAssetResult{}, vaultFailure(err)
	}
	if assetDirInfo.Mode()&os.ModeSymlink != 0 || !assetDirInfo.IsDir() {
		return ReadAssetResult{}, invalid("%s must be a real directory inside the vault", dir)
	}

	root, err := os.OpenRoot(assetDirPath)
	if err != nil {
		return ReadAssetResult{}, vaultFailure(err)
	}
	defer root.Close()

	info, err := root.Lstat(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ReadAssetResult{}, &model.Error{Code: model.ErrNotFound, Message: "asset file not found: " + relPath}
		}
		return ReadAssetResult{}, vaultFailure(err)
	}
	if !info.Mode().IsRegular() {
		return ReadAssetResult{}, invalid("asset must be a regular file: %s", relPath)
	}

	f, err := root.Open(name)
	if err != nil {
		return ReadAssetResult{}, vaultFailure(err)
	}
	defer f.Close()

	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return ReadAssetResult{}, invalid("asset file changed during read: %s", relPath)
	}

	sizeBytes := actual.Size()
	ext := strings.ToLower(path.Ext(name))
	base := ReadAssetResult{
		Path:      relPath,
		Name:      name,
		SizeBytes: sizeBytes,
	}

	switch {
	case ext == ".pdf":
		return readPDFAsset(ctx, f, base, req)
	case ext == ".docx":
		return readDOCXAsset(ctx, f, base, req)
	case isReadableTextAssetExt(ext):
		return readTextAsset(f, base, req)
	default:
		kind := classifyBinaryAssetKind(ext)
		base.Kind = kind
		if kind == "image" {
			base.Note = fmt.Sprintf("Binary image asset (%d bytes). Text extraction is not applicable; use edzet_inspect_media for images under assets/.", sizeBytes)
		} else {
			base.Note = fmt.Sprintf("Binary %s asset (%d bytes). Text extraction is not supported for this file type.", kind, sizeBytes)
		}
		return base, nil
	}
}

func (w *Workspace) openAssetVaultDisk(ctx context.Context, projectID string) (*vault.Disk, error) {
	trimmed := strings.TrimSpace(projectID)
	if trimmed != "" {
		folder, err := w.SidebarFolder(ctx, trimmed)
		if err != nil {
			return nil, err
		}
		return vault.Open(folder.Path)
	}
	w.vaultMu.Lock()
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	return disk, err
}

func parseVaultAssetPath(raw string) (dir, name, relPath string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(trimmed, vault.BrowserAssetsDir+"/"):
		dir = vault.BrowserAssetsDir
		name = strings.TrimPrefix(trimmed, vault.BrowserAssetsDir+"/")
	case strings.HasPrefix(trimmed, vault.MediaDir+"/"):
		dir = vault.MediaDir
		name = strings.TrimPrefix(trimmed, vault.MediaDir+"/")
	default:
		return "", "", "", false
	}
	if name == "" || strings.HasPrefix(name, ".") || path.Base(name) != name || strings.ContainsAny(name, "/\\:\x00") {
		return "", "", "", false
	}
	return dir, name, dir + "/" + name, true
}

func readPDFAsset(ctx context.Context, f *os.File, base ReadAssetResult, req ReadAssetRequest) (ReadAssetResult, error) {
	base.Kind = "pdf"
	if base.SizeBytes > convert.MaxBinaryBytes {
		return ReadAssetResult{}, invalid("PDF asset exceeds %d MiB limit", convert.MaxBinaryBytes>>20)
	}
	data, err := io.ReadAll(io.LimitReader(f, convert.MaxBinaryBytes+1))
	if err != nil {
		return ReadAssetResult{}, vaultFailure(err)
	}
	if len(data) > convert.MaxBinaryBytes {
		return ReadAssetResult{}, invalid("PDF asset exceeds %d MiB limit", convert.MaxBinaryBytes>>20)
	}
	pages, err := convert.ExtractPDFPagesContext(ctx, data)
	if err != nil {
		return ReadAssetResult{}, invalid("could not extract text from PDF: %s", err.Error())
	}

	totalPages := len(pages)
	base.TotalPages = totalPages

	hasText := false
	for _, p := range pages {
		if strings.TrimSpace(p) != "" {
			hasText = true
			break
		}
	}
	if !hasText {
		base.Note = "PDF has no selectable text (scanned image PDF); open it in Edzet Browser and use edzet_browser_screenshot to inspect pages visually."
		return base, nil
	}

	if req.StartPage < 0 || req.EndPage < 0 {
		return ReadAssetResult{}, invalid("startPage and endPage must be positive 1-indexed page numbers")
	}
	startPage := req.StartPage
	if startPage == 0 {
		startPage = 1
	}
	if startPage > totalPages {
		return ReadAssetResult{}, invalid("startPage %d exceeds PDF page count (%d)", startPage, totalPages)
	}
	endPage := req.EndPage
	if endPage == 0 {
		endPage = min(startPage+defaultPDFPageWindow-1, totalPages)
	}
	if endPage < startPage {
		return ReadAssetResult{}, invalid("endPage (%d) cannot be less than startPage (%d)", endPage, startPage)
	}
	if endPage > totalPages {
		endPage = totalPages
	}

	maxChars := req.MaxChars
	if maxChars < 0 {
		return ReadAssetResult{}, invalid("maxChars must be positive")
	}
	if maxChars == 0 {
		maxChars = defaultReadAssetPDFMaxChars
	}
	if maxChars > maxReadAssetMaxChars {
		maxChars = maxReadAssetMaxChars
	}

	var b strings.Builder
	actualEnd := startPage - 1
	charTruncated := false
	writtenRunes := 0
	for p := startPage; p <= endPage; p++ {
		body := strings.TrimSpace(pages[p-1])
		if body == "" {
			body = "[Page has no selectable text]"
		}
		block := fmt.Sprintf("--- Page %d of %d ---\n%s", p, totalPages, body)
		sep := ""
		if b.Len() > 0 {
			sep = "\n\n"
		}
		blockRunes := utf8.RuneCountInString(sep) + utf8.RuneCountInString(block)
		if b.Len() > 0 && writtenRunes+blockRunes > maxChars {
			charTruncated = true
			break
		}
		if b.Len() == 0 && blockRunes > maxChars {
			b.WriteString(sliceRunes(block, 0, maxChars))
			actualEnd = p
			charTruncated = true
			break
		}
		b.WriteString(sep)
		b.WriteString(block)
		writtenRunes += blockRunes
		actualEnd = p
	}

	base.StartPage = startPage
	base.EndPage = actualEnd
	base.Text = b.String()
	base.Truncated = actualEnd < totalPages || charTruncated
	if charTruncated && actualEnd < totalPages {
		base.Note = fmt.Sprintf("Output capped at %d characters; continue with startPage=%d.", maxChars, actualEnd+1)
	}
	return base, nil
}

func readDOCXAsset(ctx context.Context, f *os.File, base ReadAssetResult, req ReadAssetRequest) (ReadAssetResult, error) {
	base.Kind = "docx"
	if base.SizeBytes > convert.MaxBinaryBytes {
		return ReadAssetResult{}, invalid("DOCX asset exceeds %d MiB limit", convert.MaxBinaryBytes>>20)
	}
	data, err := io.ReadAll(io.LimitReader(f, convert.MaxBinaryBytes+1))
	if err != nil {
		return ReadAssetResult{}, vaultFailure(err)
	}
	if len(data) > convert.MaxBinaryBytes {
		return ReadAssetResult{}, invalid("DOCX asset exceeds %d MiB limit", convert.MaxBinaryBytes>>20)
	}
	file, err := convert.Document(ctx, base.Name, data, func(string, []byte) (string, error) {
		return "", nil
	})
	if err != nil {
		return ReadAssetResult{}, invalid("could not extract text from DOCX: %s", err.Error())
	}
	return paginateAssetText(base, file.Body, req)
}

func readTextAsset(f *os.File, base ReadAssetResult, req ReadAssetRequest) (ReadAssetResult, error) {
	if base.SizeBytes > convert.MaxSourceBytes {
		return ReadAssetResult{}, invalid("text asset exceeds %d MiB limit", convert.MaxSourceBytes>>20)
	}
	data, err := io.ReadAll(io.LimitReader(f, convert.MaxSourceBytes+1))
	if err != nil {
		return ReadAssetResult{}, vaultFailure(err)
	}
	if len(data) > convert.MaxSourceBytes {
		return ReadAssetResult{}, invalid("text asset exceeds %d MiB limit", convert.MaxSourceBytes>>20)
	}
	if bytes.IndexByte(data, 0) >= 0 {
		base.Kind = "binary"
		base.Note = fmt.Sprintf("File contains binary NUL bytes (%d bytes) and cannot be read as UTF-8 text.", base.SizeBytes)
		return base, nil
	}
	text := string(data)
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "\uFFFD")
	}
	base.Kind = "text"
	return paginateAssetText(base, text, req)
}

func paginateAssetText(base ReadAssetResult, full string, req ReadAssetRequest) (ReadAssetResult, error) {
	if req.Offset < 0 || req.MaxChars < 0 {
		return ReadAssetResult{}, invalid("offset and maxChars must be nonnegative")
	}
	maxChars := req.MaxChars
	if maxChars == 0 {
		maxChars = defaultReadAssetMaxChars
	}
	if maxChars > maxReadAssetMaxChars {
		maxChars = maxReadAssetMaxChars
	}
	runes := []rune(full)
	totalChars := len(runes)
	start := min(req.Offset, totalChars)
	end := min(start+maxChars, totalChars)
	base.Offset = start
	base.TotalChars = totalChars
	base.Text = string(runes[start:end])
	if end < totalChars {
		base.Truncated = true
		base.NextOffset = end
	}
	return base, nil
}

func sliceRunes(s string, start, length int) string {
	runes := []rune(s)
	if start >= len(runes) || length <= 0 {
		return ""
	}
	end := min(start+length, len(runes))
	return string(runes[start:end])
}

func isReadableTextAssetExt(ext string) bool {
	switch ext {
	case ".txt", ".md", ".markdown", ".edzet",
		".csv", ".tsv", ".json", ".jsonl", ".xml", ".yaml", ".yml",
		".bib", ".ris", ".csl", ".html", ".htm",
		".css", ".js", ".ts", ".py", ".sql", ".log", ".ini", ".toml":
		return true
	default:
		return false
	}
}

func classifyBinaryAssetKind(ext string) string {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".avif", ".bmp", ".ico", ".heic", ".heif", ".tif", ".tiff":
		return "image"
	case ".mp3", ".wav", ".m4a", ".ogg", ".flac", ".aac", ".opus", ".wma":
		return "audio"
	case ".mp4", ".webm", ".mov", ".m4v", ".mkv", ".avi", ".ogv":
		return "video"
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar":
		return "archive"
	default:
		return "binary"
	}
}

// NotifyMediaAdded emits a workspace:changed media delta so open vault Files
// and Media views refresh automatically when an asset is saved directly into
// .edzet-assets/ or assets/ (such as by an embedded browser download).
func (w *Workspace) NotifyMediaAdded(vaultPath string) {
	w.NotifyMediaAddedForProject("", vaultPath)
}

// NotifyMediaAddedForProject emits a workspace:changed media delta for the
// specified project (or the active open project when projectID is empty) so
// sidebar Files/Assets views refresh immediately for the right folder.
func (w *Workspace) NotifyMediaAddedForProject(projectID, vaultPath string) {
	if strings.TrimSpace(vaultPath) == "" {
		return
	}
	w.vaultMu.Lock()
	activeProject := w.activeProject
	opened := w.opened
	w.vaultMu.Unlock()

	targetProject := strings.TrimSpace(projectID)
	if targetProject == "" {
		if opened == "" {
			return
		}
		targetProject = activeProject
	}
	event := change("import_media")
	event.media = vaultPath
	event.project(targetProject)
	w.emit(event)
}

func (w *Workspace) openMediaVault() (*vault.Disk, error) {
	if w.opened != "" {
		disk, err := vault.Open(w.opened)
		if err == nil {
			if disk.Path == w.opened {
				return disk, nil
			}
			_ = disk.Close()
		}
	}
	return nil, &model.Error{Code: model.ErrUnavailable, Message: "open a vault to use local media"}
}

func (w *Workspace) ImportMediaFile(expectedVault, filename, kind string) (string, error) {
	return w.importMedia(expectedVault, func(disk *vault.Disk) (string, error) {
		return disk.ImportMediaFile(filename, kind)
	})
}

func (w *Workspace) ImportMediaBytes(filename, dataBase64 string) (string, error) {
	return w.importMedia("", func(disk *vault.Disk) (string, error) {
		return disk.ImportMediaBytes(filename, dataBase64)
	})
}

func (w *Workspace) sidebarFolderByPath(ctx context.Context, path string) (model.FolderCard, bool) {
	clean := filepath.Clean(path)
	cards, err := w.ListFolderCards(ctx)
	if err != nil {
		return model.FolderCard{}, false
	}
	for _, card := range cards {
		if !card.Missing && filepath.Clean(card.Path) == clean {
			return card, true
		}
	}
	return model.FolderCard{}, false
}

func (w *Workspace) ImportMediaBytesForProject(ctx context.Context, projectID, filename, dataBase64 string) (string, error) {
	folder, err := w.SidebarFolder(ctx, projectID)
	if err != nil {
		return "", err
	}
	disk, err := vault.Open(folder.Path)
	if err != nil {
		return "", err
	}
	defer disk.Close()
	path, err := disk.ImportMediaBytes(filename, dataBase64)
	if err != nil {
		return "", invalid("could not import media. Check the file type, size and vault permissions.")
	}
	event := change("import_media")
	event.media = path
	event.project(projectID)
	w.emit(event)
	return path, nil
}

func (w *Workspace) importMedia(expectedVault string, copyFile func(*vault.Disk) (string, error)) (string, error) {
	w.vaultMu.Lock()
	if expectedVault != "" && w.opened != expectedVault {
		w.vaultMu.Unlock()
		card, ok := w.sidebarFolderByPath(context.Background(), expectedVault)
		if !ok {
			return "", &model.Error{Code: model.ErrConflict, Message: "the active vault changed during media selection"}
		}
		disk, err := vault.Open(card.Path)
		if err != nil {
			return "", err
		}
		defer disk.Close()
		path, err := copyFile(disk)
		if err != nil {
			return "", invalid("could not import media. Check the file type, size and vault permissions.")
		}
		event := change("import_media")
		event.media = path
		event.project(card.ProjectID)
		w.emit(event)
		return path, nil
	}
	disk, err := w.openMediaVault()
	project := w.activeProject
	w.vaultMu.Unlock()
	if err != nil {
		return "", err
	}
	defer disk.Close()
	path, err := copyFile(disk)
	if err != nil {
		return "", invalid("could not import media. Check the file type, size and vault permissions.")
	}
	event := change("import_media")
	event.media = path
	event.project(project)
	w.emit(event)
	return path, nil
}

// ListMedia reports the media files in the open vault's assets folder with
// the documents whose Markdown references each file. Orphan media is
// referenced by no document.
func (w *Workspace) ListMedia(ctx context.Context) ([]model.MediaItem, error) {
	w.vaultMu.Lock()
	disk, err := w.openMediaVault()
	project := w.activeProject
	w.vaultMu.Unlock()
	if err != nil {
		return nil, err
	}
	defer disk.Close()
	return w.listDiskMedia(ctx, disk, project)
}

// ListProjectMedia keeps a chat's media list pinned to its own project even
// if the user switches the active folder during the run.
func (w *Workspace) ListProjectMedia(ctx context.Context, project string) ([]model.MediaItem, error) {
	folder, err := w.SidebarFolder(ctx, project)
	if err != nil {
		return nil, err
	}
	disk, err := vault.Open(folder.Path)
	if err != nil {
		return nil, err
	}
	defer disk.Close()
	return w.listDiskMedia(ctx, disk, project)
}

func (w *Workspace) listDiskMedia(ctx context.Context, disk *vault.Disk, project string) ([]model.MediaItem, error) {
	files, err := disk.ListMedia()
	if err != nil {
		return nil, vaultFailure(err)
	}
	paths := make([]string, len(files))
	for i, file := range files {
		paths[i] = file.Path
	}
	users, err := w.mediaUsers(ctx, project, paths)
	if err != nil {
		return nil, err
	}
	items := make([]model.MediaItem, 0, len(files))
	for i, file := range files {
		item := model.MediaItem{Path: file.Path, Name: file.Name, Size: file.Size, Kind: file.Kind, MIME: file.MIME,
			ModifiedAt: file.ModTime.UTC().Format(time.RFC3339), DocumentIDs: users[i]}
		item.Orphan = len(item.DocumentIDs) == 0
		items = append(items, item)
	}
	return items, nil
}

// DeleteMedia removes one file from the open vault's assets folder. A file
// that documents still reference is kept unless force is true.
func (w *Workspace) DeleteMedia(ctx context.Context, path string, force bool) error {
	if _, err := vault.MediaName(path); err != nil {
		return invalid("%s", err.Error())
	}
	w.vaultMu.Lock()
	disk, err := w.openMediaVault()
	project := w.activeProject
	w.vaultMu.Unlock()
	if err != nil {
		return err
	}
	defer disk.Close()
	return w.deleteDiskMedia(ctx, disk, project, path, force)
}

// DeleteMediaForProject removes one file from a sidebar project's assets
// folder. A file that documents still reference is kept unless force is true.
func (w *Workspace) DeleteMediaForProject(ctx context.Context, projectID, path string, force bool) error {
	if _, err := vault.MediaName(path); err != nil {
		return invalid("%s", err.Error())
	}
	folder, err := w.SidebarFolder(ctx, projectID)
	if err != nil {
		return err
	}
	disk, err := vault.Open(folder.Path)
	if err != nil {
		return err
	}
	defer disk.Close()
	return w.deleteDiskMedia(ctx, disk, projectID, path, force)
}

func (w *Workspace) deleteDiskMedia(ctx context.Context, disk *vault.Disk, project, path string, force bool) error {
	if !force {
		// SQLite checks the bodies; none is loaded to delete one file.
		users, err := w.store.CountDocumentsContaining(ctx, project, vault.MediaReferences(path))
		if err != nil {
			return err
		}
		if users > 0 {
			return &model.Error{Code: model.ErrConflict, Message: fmt.Sprintf("%s is used by %d document(s); confirm to delete it anyway", path, users)}
		}
	}
	if err := disk.DeleteMedia(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &model.Error{Code: model.ErrNotFound, Message: "media file not found: " + path}
		}
		return invalid("could not delete media: %s", err.Error())
	}
	event := change("delete_media")
	event.media = path
	event.project(project)
	w.emit(event)
	return nil
}

// mediaMarker starts every spelling of a media reference.
const mediaMarker = vault.MediaDir + "/"

// mediaUsers returns, for each media path, the ids of the documents whose
// Markdown references it, in sidebar order. One query loads only the bodies
// that mention the assets folder, and each body is read once: every place it
// names the assets folder is looked up among the spellings of all the files.
func (w *Workspace) mediaUsers(ctx context.Context, project string, paths []string) ([][]string, error) {
	users := make([][]string, len(paths))
	for i := range users {
		users[i] = []string{}
	}
	if len(paths) == 0 {
		return users, nil
	}
	spellings := map[string][]int{} // reference spelling -> the files it names
	var lengths []int
	for i, path := range paths {
		for _, form := range vault.MediaReferences(path) {
			if !strings.HasPrefix(form, mediaMarker) {
				return nil, invalid("media path must be inside %s", mediaMarker)
			}
			if _, seen := spellings[form]; !seen && !slices.Contains(lengths, len(form)) {
				lengths = append(lengths, len(form))
			}
			if !slices.Contains(spellings[form], i) {
				spellings[form] = append(spellings[form], i)
			}
		}
	}
	documents, err := w.store.ListDocumentBodies(ctx, project, mediaMarker)
	if err != nil {
		return nil, err
	}
	for _, document := range documents {
		body := document.Body
		for at := strings.Index(body, mediaMarker); at >= 0; {
			rest := body[at:]
			for _, length := range lengths {
				if length > len(rest) {
					continue
				}
				for _, file := range spellings[rest[:length]] {
					if list := users[file]; len(list) == 0 || list[len(list)-1] != document.ID {
						users[file] = append(list, document.ID)
					}
				}
			}
			next := strings.Index(rest[1:], mediaMarker)
			if next < 0 {
				break
			}
			at += next + 1
		}
	}
	return users, nil
}
