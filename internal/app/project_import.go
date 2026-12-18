package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"edzet/internal/convert"
	"edzet/internal/model"
	"edzet/internal/vault"
)

// ImportSource identifies a particular revision of a non-native project file.
// The renderer never supplies a filesystem path to the importer.
type ImportSource struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Folder   string `json:"folder"`
	FolderID string `json:"folderId"`
}

func sheetSource(name string) bool {
	return slices.Contains(sheetExtensions, strings.ToLower(filepath.Ext(name)))
}

var sheetExtensions = []string{".xlsx", ".csv", ".tsv", ".xls", ".ods"}

func ImportFilter() string {
	exts := append(convert.DefaultRegistry.Supported(), sheetExtensions...)
	exts = append(exts, ".pptx", ".odp", ".ppt")
	officeAvailable := sync.OnceValue(convert.OfficeAvailable)
	var patterns []string
	for _, ext := range exts {
		if sourceLimitWithOffice(ext, officeAvailable) > 0 {
			patterns = append(patterns, "*"+ext)
		}
	}
	return strings.Join(patterns, ";")
}

func needsOffice(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".odp", ".ppt", ".ods", ".xls":
		return true
	}
	return false
}

func sourceLimit(name string) int64 {
	return sourceLimitWithOffice(name, convert.OfficeAvailable)
}

func sourceLimitWithOffice(name string, officeAvailable func() bool) int64 {
	if needsOffice(name) {
		if !officeAvailable() {
			return 0
		}
		if sheetSource(name) {
			return MaxSpreadsheetImport
		}
		return convert.MaxBinaryBytes
	}
	if sheetSource(name) {
		return MaxSpreadsheetImport
	}
	if !strings.EqualFold(filepath.Ext(name), ".pptx") && !convert.Available(name) {
		return 0
	}
	return int64(convert.SourceLimit(name))
}

func sourceKey(project, folder string, info fs.FileInfo) string {
	revision := fmt.Appendf(nil, "%s\x00%s\x00%s\x00%d\x00%d", project, folder, info.Name(), info.Size(), info.ModTime().UnixNano())
	return fmt.Sprintf("%x", sha256.Sum256(revision))
}

// ListImportSources scans only the vault root and indexed direct folders.
func (w *Workspace) ListImportSources(ctx context.Context, project string) ([]ImportSource, error) {
	opened, err := w.GetOpenFolder(ctx)
	if err != nil {
		return nil, err
	}
	if opened.Workspace.ID != project {
		return nil, importConflict()
	}
	root, err := os.OpenRoot(opened.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := w.store.VaultEntries(ctx, project)
	if err != nil {
		return nil, err
	}
	dirs := []ImportSource{{}}
	for _, entry := range entries {
		if entry.Directory && filepath.Dir(entry.Path) == "." {
			dirs = append(dirs, ImportSource{Folder: entry.Path, FolderID: entry.ID})
		}
	}
	officeAvailable := sync.OnceValue(convert.OfficeAvailable)
	var sources []ImportSource
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := filepath.Join(".", dir.Folder)
		info, err := root.Lstat(path)
		if err != nil || !info.IsDir() {
			continue
		}
		files, err := fs.ReadDir(root.FS(), path)
		if err != nil {
			continue
		}
		for _, file := range files {
			name := file.Name()
			if !file.Type().IsRegular() || vault.IsDocument(name) || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") {
				continue
			}
			limit := sourceLimitWithOffice(name, officeAvailable)
			if limit == 0 {
				continue
			}
			stat, err := file.Info()
			if err != nil || !stat.Mode().IsRegular() || stat.Size() > limit {
				continue
			}
			sources = append(sources, ImportSource{Key: sourceKey(project, dir.FolderID, stat), Name: name, Folder: dir.Folder, FolderID: dir.FolderID})
		}
	}
	return sources, nil
}

func (w *Workspace) ImportProjectFile(ctx context.Context, project, key string) (string, error) {
	opened, err := w.GetOpenFolder(ctx)
	if err != nil {
		return "", err
	}
	if opened.Workspace.ID != project {
		return "", importConflict()
	}
	sources, err := w.ListImportSources(ctx, project)
	if err != nil {
		return "", err
	}
	for _, src := range sources {
		if src.Key != key {
			continue
		}
		root, err := os.OpenRoot(opened.Path)
		if err != nil {
			return "", err
		}
		defer root.Close()
		path := filepath.Join(src.Folder, src.Name)
		before, err := root.Lstat(path)
		if err != nil || !before.Mode().IsRegular() || sourceKey(project, src.FolderID, before) != key {
			break
		}
		file, err := root.OpenFile(path, projectReadFlags, 0)
		if err != nil {
			return "", err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !os.SameFile(before, info) || sourceKey(project, src.FolderID, info) != key {
			break
		}
		limit := sourceLimit(src.Name)
		data, err := io.ReadAll(io.LimitReader(file, limit+1))
		if err != nil {
			return "", err
		}
		after, err := file.Stat()
		if err != nil || int64(len(data)) != info.Size() || sourceKey(project, src.FolderID, after) != key {
			break
		}
		doc, err := w.importFile(ctx, opened, src.FolderID, src.Name, data)
		return doc.ID, err
	}
	return "", invalid("the source file changed or is unavailable. Refresh the project and try again")
}

func (w *Workspace) importFile(ctx context.Context, opened model.OpenFolder, folderID, filename string, data []byte) (model.Document, error) {
	if int64(len(data)) > sourceLimit(filename) {
		return model.Document{}, invalid("import source is too large or unavailable")
	}
	if !filepath.IsLocal(filename) || strings.ContainsAny(filename, "/\\:") || len(filename) > 255 {
		return model.Document{}, invalid("invalid import filename")
	}
	// Convert before opening a vault transaction. Retain the source stem so
	// collisions and editor routing match a direct OOXML import.
	ext := filepath.Ext(filename)
	legacyText := slices.Contains([]string{".doc", ".odt", ".rtf"}, strings.ToLower(ext))
	officeConverted := false
	if needsOffice(filename) || (legacyText && convert.OfficeAvailable()) {
		target, limit := ".pptx", convert.MaxBinaryBytes
		if legacyText {
			target = ".docx"
		} else if sheetSource(filename) {
			target, limit = ".xlsx", MaxSpreadsheetImport
		}
		converted, err := convert.OfficeXML(ctx, strings.ToLower(ext), data, limit)
		if err != nil {
			// Keep the existing system reader for older DOC variants, textutil
			// documents and other inputs LibreOffice cannot open.
			if legacyText && ctx.Err() == nil {
				return w.importDocument(ctx, opened, folderID, filename, data)
			}
			return model.Document{}, invalid("could not import %s: %s", filename, err)
		}
		filename = strings.TrimSuffix(filename, ext) + target
		data = converted
		officeConverted = true
	}
	if sheetSource(filename) {
		book, err := w.importSpreadsheet(ctx, opened.Workspace.ID, folderID, filename, data, officeConverted)
		if err != nil {
			return model.Document{}, err
		}
		return w.GetDocument(ctx, book.ID)
	}
	return w.importDocument(ctx, opened, folderID, filename, data)
}
