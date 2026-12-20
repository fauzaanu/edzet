package app

import (
	"context"
	"encoding/base64"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/vault"
)

// Both paths are relative to the active vault. Host paths never cross this API.
type PluginVaultFile struct {
	Path         string `json:"path"`
	RelativePath string `json:"relativePath"`
	Name         string `json:"name"`
	Extension    string `json:"extension"`
	FormatID     string `json:"formatId"`
	PluginID     string `json:"pluginId"`
	Size         int64  `json:"size"`
	ModTime      string `json:"modTime"`
	Revision     string `json:"revision"`
}

type PluginFileContent struct {
	File   PluginVaultFile `json:"file"`
	Base64 string          `json:"base64"`
}

func (w *Workspace) SetPluginFileFormats(provider func() ([]plugins.VaultFormat, error)) {
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	w.pluginFormats = provider
}

func fileMetadata(format plugins.VaultFormat, name string, size int64, modified time.Time, revision string) PluginVaultFile {
	return PluginVaultFile{Path: name, RelativePath: name, Name: path.Base(name), Extension: format.Spec.Extension(name),
		PluginID: format.PluginID, FormatID: format.Spec.ID, Size: size, ModTime: modified.UTC().Format(time.RFC3339Nano), Revision: revision}
}

// A registered child project is a separate vault even if it is one level down.
func (w *Workspace) pluginFolders(ctx context.Context) (map[string]bool, error) {
	roots, err := w.store.VaultRoots(ctx)
	if err != nil {
		return nil, err
	}
	excluded := map[string]bool{}
	for _, root := range roots {
		if strings.EqualFold(filepath.Dir(root), w.opened) {
			excluded[strings.ToLower(filepath.Base(root))] = true
		}
	}
	return excluded, nil
}

func (w *Workspace) pluginDisk() (*vault.Disk, error) {
	disk, err := vault.Open(w.opened)
	if err != nil {
		return nil, invalid("vault is unavailable")
	}
	if disk.Path != w.opened {
		disk.Close()
		return nil, invalid("vault path changed")
	}
	return disk, nil
}

func (w *Workspace) ListPluginFiles(ctx context.Context, project string) ([]PluginVaultFile, error) {
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	if project == "" || project != w.activeProject || w.opened == "" {
		return nil, invalid("project is no longer open")
	}
	if w.pluginFormats == nil {
		return nil, nil
	}
	formats, err := w.pluginFormats()
	if err != nil || len(formats) == 0 {
		return nil, err
	}
	excluded, err := w.pluginFolders(ctx)
	if err != nil {
		return nil, err
	}
	disk, err := w.pluginDisk()
	if err != nil {
		return nil, err
	}
	defer disk.Close()
	owners := map[string]plugins.VaultFormat{}
	metas, err := disk.ScanPluginFiles(func(name string) bool {
		if excluded[strings.ToLower(path.Dir(name))] {
			return false
		}
		for _, format := range formats {
			if format.Spec.Extension(name) != "" {
				owners[name] = format
				return true
			}
		}
		return false
	})
	if err != nil {
		return nil, vaultFailure(err)
	}
	files := make([]PluginVaultFile, 0, len(metas))
	revisions := make(map[vault.Meta]string, len(metas))
	for _, meta := range metas {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		revision := w.pluginRevisions[meta]
		if meta.Size <= vault.MaxPluginFileBytes && (revision == "" || time.Since(time.Unix(0, meta.ModTime)) < racyWindow) {
			data, _, err := disk.ReadPluginFile(meta.Path)
			if err != nil {
				continue
			}
			revision = vault.Hash(data)
		}
		revisions[meta] = revision
		files = append(files, fileMetadata(owners[meta.Path], meta.Path, meta.Size, time.Unix(0, meta.ModTime), revision))
	}
	w.pluginRevisions = revisions
	return files, nil
}

// PluginFiles is constructed by the desktop host from a checked session and
// its registered format. All path checks and I/O run under the vault switch lock.
type PluginFiles struct {
	Workspace *Workspace
	Session   *plugins.PluginSession
	Spec      plugins.FileFormatSpec
}

func (f PluginFiles) access(ctx context.Context, write bool, names []string, fn func(*vault.Disk) error) error {
	w := f.Workspace
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	s := f.Session
	if s == nil || s.Ctx.Err() != nil || s.VaultPath == "" || s.VaultPath != w.opened ||
		!s.HasPermission("workspace:read") || (write && !s.HasPermission("workspace:write")) {
		return &model.Error{Code: model.ErrUnauthorized, Message: "No access to files in this vault."}
	}
	excluded, err := w.pluginFolders(ctx)
	if err != nil {
		return err
	}
	for _, name := range names {
		if !vault.ValidPluginPath(name) || excluded[strings.ToLower(path.Dir(name))] || f.Spec.Extension(name) == "" {
			return invalid("expected a file of the registered format in the active vault")
		}
	}
	disk, err := w.pluginDisk()
	if err != nil {
		return err
	}
	defer disk.Close()
	return vaultFailure(fn(disk))
}

func (f PluginFiles) read(disk *vault.Disk, name string) (PluginVaultFile, []byte, error) {
	data, info, err := disk.ReadPluginFile(name)
	if err != nil {
		return PluginVaultFile{}, nil, err
	}
	format := plugins.VaultFormat{PluginID: f.Session.PluginID, Spec: f.Spec}
	return fileMetadata(format, name, info.Size(), info.ModTime(), vault.Hash(data)), data, nil
}

func (f PluginFiles) Read(ctx context.Context, name string) (out PluginFileContent, err error) {
	err = f.access(ctx, false, []string{name}, func(disk *vault.Disk) error {
		file, data, err := f.read(disk, name)
		if err != nil {
			return err
		}
		out = PluginFileContent{File: file, Base64: base64.StdEncoding.EncodeToString(data)}
		return nil
	})
	return
}

func (f PluginFiles) Write(ctx context.Context, name, encoded, expected string, create bool) (out PluginVaultFile, err error) {
	err = f.access(ctx, true, []string{name}, func(disk *vault.Disk) error {
		if len(encoded) > base64.StdEncoding.EncodedLen(vault.MaxPluginFileBytes) {
			return invalid("Plugin files are limited to 16 MiB.")
		}
		data, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil || (!f.Spec.Binary && !utf8.Valid(data)) {
			return invalid("invalid file data for this format")
		}
		if err := disk.WritePluginFile(f.Session.Ctx, name, data, create, expected); err != nil {
			return err
		}
		out, _, err = f.read(disk, name)
		if err == nil && out.Revision != vault.Hash(data) {
			return &model.Error{Code: model.ErrConflict, Message: "The file changed again on disk."}
		}
		return err
	})
	return
}

func (f PluginFiles) Move(ctx context.Context, name, to, expected string) (out PluginVaultFile, err error) {
	err = f.access(ctx, true, []string{name, to}, func(disk *vault.Disk) error {
		if f.Spec.Extension(name) != f.Spec.Extension(to) {
			return invalid("keep the original extension")
		}
		if err := disk.CheckPluginRevision(name, expected); err != nil {
			return err
		}
		if err := disk.Rename(name, to); err != nil {
			return err
		}
		out, _, err = f.read(disk, to)
		return err
	})
	return
}

func (f PluginFiles) Delete(ctx context.Context, name, expected string) error {
	return f.access(ctx, true, []string{name}, func(disk *vault.Disk) error {
		if err := disk.CheckPluginRevision(name, expected); err != nil {
			return err
		}
		return disk.Remove(name)
	})
}
