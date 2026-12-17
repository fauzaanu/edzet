package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"edzet/internal/convert"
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
	switch strings.ToLower(filepath.Ext(name)) {
	case ".xlsx", ".csv", ".tsv":
		return true
	}
	return false
}

func sourceLimit(name string) int64 {
	if sheetSource(name) {
		return MaxSpreadsheetImport
	}
	if vault.IsDocument(name) || !convert.Supported(name) || (runtime.GOOS != "darwin" && strings.EqualFold(filepath.Ext(name), ".webarchive")) {
		return 0
	}
	return convert.MaxSourceBytes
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
			if !file.Type().IsRegular() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") {
				continue
			}
			limit := sourceLimit(name)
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
		if sheetSource(src.Name) {
			book, err := w.importSpreadsheet(ctx, project, src.FolderID, src.Name, data)
			return book.ID, err
		}
		doc, err := w.importDocument(ctx, opened, src.FolderID, src.Name, data)
		return doc.ID, err
	}
	return "", invalid("the source file changed or is unavailable. Refresh the project and try again")
}
