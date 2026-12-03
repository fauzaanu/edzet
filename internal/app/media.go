package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"fusedocs/internal/model"
	"fusedocs/internal/vault"
)

// OpenMediaVault captures the active vault for an operation without holding
// the workspace mutex while the caller copies or streams a file.
func (w *Workspace) OpenMediaVault() (*vault.Disk, error) {
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	return w.openMediaVault()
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

func (w *Workspace) importMedia(expectedVault string, copyFile func(*vault.Disk) (string, error)) (string, error) {
	w.vaultMu.Lock()
	if expectedVault != "" && w.opened != expectedVault {
		w.vaultMu.Unlock()
		return "", &model.Error{Code: model.ErrConflict, Message: "the active vault changed during media selection"}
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
	files, err := disk.ListMedia()
	if err != nil {
		return nil, vaultFailure(err)
	}
	documents, err := w.projectDocuments(ctx, project)
	if err != nil {
		return nil, err
	}
	items := make([]model.MediaItem, 0, len(files))
	for _, file := range files {
		item := model.MediaItem{Path: file.Path, Name: file.Name, Size: file.Size, Kind: file.Kind, MIME: file.MIME,
			ModifiedAt: file.ModTime.UTC().Format(time.RFC3339), DocumentIDs: mediaUsers(file.Path, documents)}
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
	if !force {
		documents, err := w.projectDocuments(ctx, project)
		if err != nil {
			return err
		}
		if users := mediaUsers(path, documents); len(users) > 0 {
			return &model.Error{Code: model.ErrConflict, Message: fmt.Sprintf("%s is used by %d document(s); confirm to delete it anyway", path, len(users))}
		}
	}
	if err := disk.DeleteMedia(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &model.Error{Code: model.ErrNotFound, Message: "media file not found: " + path}
		}
		return invalid("could not delete media: %s", err.Error())
	}
	event := change("delete_media")
	event.project(project)
	w.emit(event)
	return nil
}

func (w *Workspace) projectDocuments(ctx context.Context, project string) ([]model.Document, error) {
	documents, err := w.store.ListDocuments(ctx, project, nil)
	if err != nil {
		return nil, err
	}
	folders, err := w.store.ListFolders(ctx, project, nil)
	if err != nil {
		return nil, err
	}
	for _, folder := range folders {
		inside, err := w.store.ListDocuments(ctx, project, &folder.ID)
		if err != nil {
			return nil, err
		}
		documents = append(documents, inside...)
	}
	return documents, nil
}

func mediaUsers(path string, documents []model.Document) []string {
	forms := vault.MediaReferences(path)
	users := []string{}
	for _, document := range documents {
		for _, form := range forms {
			if strings.Contains(document.Body, form) {
				users = append(users, document.ID)
				break
			}
		}
	}
	return users
}
