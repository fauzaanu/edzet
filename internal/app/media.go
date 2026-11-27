package app

import (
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
