package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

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
	dirPath := filepath.Join(disk.Path, vault.BrowserAssetsDir)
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

// NotifyMediaAdded emits a workspace:changed media delta so open vault Files
// and Media views refresh automatically when an asset is saved directly into
// assets/ (such as by an embedded browser download).
func (w *Workspace) NotifyMediaAdded(vaultPath string) {
	w.vaultMu.Lock()
	project := w.activeProject
	opened := w.opened
	w.vaultMu.Unlock()
	if opened == "" || strings.TrimSpace(vaultPath) == "" {
		return
	}
	event := change("import_media")
	event.media = vaultPath
	event.project(project)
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
