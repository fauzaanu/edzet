package vault

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"edzet/internal/model"
)

// Match the media limit so the encoded request fits the Wails transport.
const MaxPluginFileBytes = 16 << 20

// Plugin paths are portable, vault-relative names in the root or a single
// visible folder. Reject invalid input before cleaning or joining anything.
func ValidPluginPath(name string) bool {
	if !fs.ValidPath(name) || !filepath.IsLocal(name) || strings.Count(name, "/") > 1 ||
		strings.ContainsAny(name, "\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		strings.EqualFold(path.Dir(name), "assets") || IsDocument(name) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	return true
}

// ScanPluginFiles is separate from ScanMeta. A custom file never becomes
// a document entry or goes through Parse, even in a folder with no documents.
func (d *Disk) ScanPluginFiles(match func(string) bool) ([]Meta, error) {
	var files []Meta
	err := fs.WalkDir(d.root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if entry.IsDir() {
			if strings.Contains(name, "/") || !ValidPluginPath(name+"/file") {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !ValidPluginPath(name) || !match(name) {
			return nil
		}
		info, err := d.checked(name)
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		files = append(files, Meta{Path: name, Key: d.fileKey(filepath.FromSlash(name), info), Size: info.Size(), ModTime: info.ModTime().UnixNano()})
		return nil
	})
	return files, err
}

func (d *Disk) ReadPluginFile(name string) ([]byte, fs.FileInfo, error) {
	if !ValidPluginPath(name) {
		return nil, nil, fs.ErrInvalid
	}
	info, err := d.checked(name)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fs.ErrInvalid
	}
	file, err := d.root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	// Refuse hard-link aliases of databases, hidden files or files outside the vault.
	if err != nil || !os.SameFile(info, opened) || !singleLink(file, opened) {
		return nil, nil, fs.ErrInvalid
	}
	if opened.Size() > MaxPluginFileBytes {
		return nil, nil, tooLarge()
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxPluginFileBytes+1))
	if len(data) > MaxPluginFileBytes {
		return nil, nil, tooLarge()
	}
	return data, opened, err
}

func tooLarge() error {
	return &model.Error{Code: model.ErrValidation, Message: "Plugin files are limited to 16 MiB."}
}

func (d *Disk) CheckPluginRevision(name, expected string) error {
	data, _, err := d.ReadPluginFile(name)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && Hash(data) != expected) {
		return &model.Error{Code: model.ErrConflict, Message: "The file changed on disk. Your edits have not been saved."}
	}
	return err
}

func (d *Disk) WritePluginFile(ctx context.Context, name string, data []byte, create bool, expected string) error {
	if !ValidPluginPath(name) {
		return fs.ErrInvalid
	}
	if len(data) > MaxPluginFileBytes {
		return tooLarge()
	}
	if !create && expected == "" {
		return fs.ErrInvalid
	}
	err := d.write(name, data, create, func() error {
		// Recheck after syncing the temporary file, immediately before rename.
		if !create {
			if err := d.CheckPluginRevision(name, expected); err != nil {
				return err
			}
		}
		return ctx.Err()
	})
	if !create && errors.Is(err, fs.ErrNotExist) {
		return &model.Error{Code: model.ErrConflict, Message: "The file was removed from disk."}
	}
	return err
}
