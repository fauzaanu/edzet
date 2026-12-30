package vault

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// VaultAsset describes one regular file stored in .edzet-assets/ or assets/.
type VaultAsset struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Source    string `json:"source"` // "edzet-assets" | "assets"
	Ext       string `json:"ext"`
	Kind      string `json:"kind"` // "image" | "pdf" | "audio" | "video" | "archive" | "data" | "file"
	SizeBytes int64  `json:"sizeBytes"`
	ModTime   string `json:"modTime"`
	MediaURL  string `json:"mediaUrl"`
}

// FolderEntry describes one regular file in the vault root or a 1-level visible
// subfolder (excluding internal, hidden, and asset directories).
type FolderEntry struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Dir       string `json:"dir"`
	Ext       string `json:"ext"`
	SizeBytes int64  `json:"sizeBytes"`
	ModTime   string `json:"modTime"`
	Openable  bool   `json:"openable"`
	Kind      string `json:"kind"`
}

func classifyAssetKind(ext string) string {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".avif", ".bmp", ".ico", ".heic", ".heif", ".tif", ".tiff":
		return "image"
	case ".pdf":
		return "pdf"
	case ".mp3", ".wav", ".m4a", ".ogg", ".flac", ".aac", ".opus", ".wma":
		return "audio"
	case ".mp4", ".webm", ".mov", ".m4v", ".mkv", ".avi", ".ogv":
		return "video"
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar":
		return "archive"
	case ".csv", ".tsv", ".json", ".jsonl", ".xml", ".yaml", ".yml", ".xlsx", ".xls", ".ods", ".parquet", ".sql", ".sqlite", ".db":
		return "data"
	default:
		return "file"
	}
}

func isOpenableFolderFile(name string) bool {
	if IsDocument(name) {
		return true
	}
	ext := strings.ToLower(path.Ext(name))
	return ext == ".md" || ext == ".markdown"
}

func skipFolderDir(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case MediaDir, "node_modules":
		return true
	}
	return false
}

// ListAllAssets lists regular files from both .edzet-assets/ and legacy assets/
// with any extension, skipping hidden/temporary files, folders, and symlinks.
// Results are sorted by modification time descending, then filename ascending.
func (d *Disk) ListAllAssets() ([]VaultAsset, error) {
	type timedAsset struct {
		asset   VaultAsset
		modTime time.Time
	}
	sources := []struct {
		dir    string
		source string
	}{
		{BrowserAssetsDir, "edzet-assets"},
		{MediaDir, "assets"},
	}

	var collected []timedAsset
	for _, src := range sources {
		root, err := d.openAssetDir(src.dir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			// Never follow a symlinked asset folder; skip it safely.
			continue
		}
		entries, readErr := fs.ReadDir(root.FS(), ".")
		if readErr != nil {
			_ = root.Close()
			return nil, readErr
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == "" || strings.HasPrefix(name, ".") || !entry.Type().IsRegular() {
				continue
			}
			info, statErr := root.Lstat(name)
			if statErr != nil || !info.Mode().IsRegular() {
				continue
			}
			relPath := src.dir + "/" + name
			ext := strings.ToLower(path.Ext(name))
			mediaURL := ""
			if _, ok := MediaPath(name); ok {
				mediaURL = MediaPrefix + MediaURL(relPath)
			}
			collected = append(collected, timedAsset{
				asset: VaultAsset{
					Path:      relPath,
					Name:      name,
					Source:    src.source,
					Ext:       ext,
					Kind:      classifyAssetKind(ext),
					SizeBytes: info.Size(),
					ModTime:   info.ModTime().UTC().Format(time.RFC3339),
					MediaURL:  mediaURL,
				},
				modTime: info.ModTime(),
			})
		}
		_ = root.Close()
	}

	slices.SortFunc(collected, func(a, b timedAsset) int {
		if c := b.modTime.Compare(a.modTime); c != 0 {
			return c
		}
		if c := cmp.Compare(strings.ToLower(a.asset.Name), strings.ToLower(b.asset.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.asset.Path, b.asset.Path)
	})

	result := make([]VaultAsset, len(collected))
	for i, item := range collected {
		result[i] = item.asset
	}
	return result, nil
}

// ListAllFolderFiles lists all non-internal regular files in the open vault
// root and 1-level visible subfolders, skipping hidden/internal directories
// (.git, .edzet, .edzet-assets, assets, node_modules), dotfiles, and symlinks.
func (d *Disk) ListAllFolderFiles() ([]FolderEntry, error) {
	rootFS := d.root.FS()
	children, err := fs.ReadDir(rootFS, ".")
	if err != nil {
		return nil, err
	}

	entries := []FolderEntry{}
	appendFile := func(dir, name string, entry fs.DirEntry) {
		if name == "" || strings.HasPrefix(name, ".") || !entry.Type().IsRegular() {
			return
		}
		relPath := name
		if dir != "" {
			relPath = dir + "/" + name
		}
		info, statErr := d.checked(relPath)
		if statErr != nil || !info.Mode().IsRegular() {
			return
		}
		ext := strings.ToLower(path.Ext(name))
		openable := isOpenableFolderFile(name)
		kind := classifyAssetKind(ext)
		if openable {
			kind = "edzet"
		}
		entries = append(entries, FolderEntry{
			Path:      relPath,
			Name:      name,
			Dir:       dir,
			Ext:       ext,
			SizeBytes: info.Size(),
			ModTime:   info.ModTime().UTC().Format(time.RFC3339),
			Openable:  openable,
			Kind:      kind,
		})
	}

	for _, child := range children {
		name := child.Name()
		if !child.IsDir() {
			appendFile("", name, child)
			continue
		}
		if skipFolderDir(name) {
			continue
		}
		if _, err := d.checked(name); err != nil {
			continue
		}
		subEntries, subErr := fs.ReadDir(rootFS, name)
		if subErr != nil {
			continue
		}
		for _, sub := range subEntries {
			if sub.IsDir() {
				continue
			}
			appendFile(name, sub.Name(), sub)
		}
	}

	slices.SortFunc(entries, func(a, b FolderEntry) int {
		if c := cmp.Compare(strings.ToLower(a.Dir), strings.ToLower(b.Dir)); c != 0 {
			return c
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.Path, b.Path)
	})
	return entries, nil
}

// DeleteAsset removes one regular file of any extension strictly confined to
// assets/<name> or .edzet-assets/<name>. Symlinks, hidden files, nested paths,
// and traversal are rejected.
func (d *Disk) DeleteAsset(relative string) error {
	dir, name, ok := assetDirAndName(relative)
	if !ok {
		return errors.New("asset path must name a file directly inside assets/ or .edzet-assets/")
	}
	assets, err := d.openAssetDir(dir)
	if err != nil {
		return err
	}
	defer assets.Close()
	info, err := assets.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("only regular asset files can be deleted")
	}
	return assets.Remove(name)
}

// ConfinedFilePath validates that relPath names a non-escaping, non-symlink
// regular file inside the open vault via os.Root plus canonical path verification,
// returning its absolute canonical filesystem path.
func (d *Disk) ConfinedFilePath(relPath string) (string, error) {
	if relPath == "" || strings.ContainsAny(relPath, "\\:\x00") || path.Clean(relPath) != relPath || !filepath.IsLocal(relPath) {
		return "", fmt.Errorf("invalid vault path %q", relPath)
	}
	info, err := d.checked(relPath)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("expected a regular file: %s", relPath)
	}
	fullPath := filepath.Join(d.Path, filepath.FromSlash(relPath))
	resolved, err := filepath.EvalSymlinks(fullPath)
	if err != nil {
		return "", err
	}
	prefix := d.Path + string(filepath.Separator)
	if resolved != fullPath || !strings.HasPrefix(resolved, prefix) {
		return "", fmt.Errorf("path escapes vault root: %s", relPath)
	}
	actual, err := os.Lstat(resolved)
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(info, actual) {
		return "", fmt.Errorf("vault file changed or is not regular: %s", relPath)
	}
	return resolved, nil
}
