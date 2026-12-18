package app

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"edzet/internal/convert"
	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
	"github.com/google/uuid"
)

// ImportDocument reads a user-selected desktop file. expectedVault is captured
// before showing the picker so a vault switch cannot redirect the import.
func (w *Workspace) ImportDocument(ctx context.Context, folderID, sourcePath, expectedVault string) (model.Document, error) {
	opened, err := w.GetOpenFolder(ctx)
	if err != nil {
		return model.Document{}, err
	}
	if expectedVault != "" && opened.Path != expectedVault {
		return model.Document{}, importConflict()
	}
	filename := filepath.Base(sourcePath)
	if !filepath.IsAbs(sourcePath) || filepath.Clean(sourcePath) != sourcePath || sourceLimit(filename) == 0 {
		return model.Document{}, invalid("select a supported document file")
	}
	data, err := readImportSource(sourcePath)
	if err != nil {
		return model.Document{}, err
	}
	return w.importFile(ctx, opened, folderID, filename, data)
}

func readImportSource(path string) ([]byte, error) {
	// Open the selected path once. O_NOFOLLOW rejects a substituted symlink,
	// while O_NONBLOCK ensures a substituted FIFO cannot hang the application.
	file, err := openRegularNoFollow(path)
	if err != nil {
		return nil, invalid("could not open the selected document as a regular file")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, invalid("select a regular document file")
	}
	limit := sourceLimit(path)
	if info.Size() > limit {
		return nil, invalid("file exceeds %d MiB", limit>>20)
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, invalid("could not read the selected document")
	}
	return data, nil
}

func (w *Workspace) ImportDocumentBytes(ctx context.Context, folderID, filename, dataBase64 string) (model.Document, error) {
	return w.ImportDocumentBytesInProject(ctx, "", folderID, filename, dataBase64)
}

// ImportDocumentBytesInProject pins a byte import to the intended active
// project. The import transaction checks the same folder again before writing.
func (w *Workspace) ImportDocumentBytesInProject(ctx context.Context, projectID, folderID, filename, dataBase64 string) (model.Document, error) {
	opened, err := w.GetOpenFolder(ctx)
	if err != nil {
		return model.Document{}, err
	}
	if projectID != "" && (opened.Path == "" || opened.Workspace.ID != projectID) {
		return model.Document{}, invalid("edzet_import_document only supports the active open folder; switch folders in Edzet or omit projectId after confirming activeFolder via edzet_get_mcp_context")
	}
	if projectID != "" && !convert.Supported(filename) {
		return model.Document{}, invalid("select a supported document file")
	}
	limit := sourceLimit(filename)
	if limit == 0 {
		if needsOffice(filename) {
			return model.Document{}, invalid("install LibreOffice to import this file, or save it as PPTX or XLSX first")
		}
		return model.Document{}, invalid("unsupported or unavailable import format")
	}
	if len(dataBase64) > base64.StdEncoding.EncodedLen(int(limit)) {
		return model.Document{}, invalid("file exceeds %d MiB", limit>>20)
	}
	if strings.ContainsAny(dataBase64, "\r\n") {
		return model.Document{}, invalid("document data must be standard base64")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(dataBase64)
	if err != nil {
		return model.Document{}, invalid("document data must be standard base64")
	}
	return w.importFile(ctx, opened, folderID, filename, data)
}

func importConflict() error {
	return &model.Error{Code: model.ErrConflict, Message: "the active vault changed during document import"}
}

func (w *Workspace) importDocument(ctx context.Context, opened model.OpenFolder, folderID, filename string, data []byte) (model.Document, error) {
	if len(folderID) > 128 {
		return model.Document{}, invalid("invalid destination folder ID")
	}
	type asset struct {
		path string
		data []byte
	}
	var assets []asset
	save := func(name string, data []byte) (string, error) {
		relative := "assets/" + uuid.NewString() + filepath.Ext(name)
		assets = append(assets, asset{relative, data})
		return relative, nil
	}
	kind := model.DocumentNote
	var file vault.File
	var err error
	if strings.EqualFold(filepath.Ext(filename), ".pptx") {
		kind = model.DocumentPresentation
		file.Body, err = convert.Presentation(ctx, data, save)
	} else {
		file, err = convert.Document(ctx, filename, data, save)
	}
	if err != nil {
		return model.Document{}, invalid("could not import document: %s", err)
	}
	// These fields belong to the new workspace row. Keep unrelated YAML
	// properties and use the new row's identity on future vault scans.
	for _, key := range []string{"kind", "style_id", "custom_type_id", vault.DetailsKey} {
		if file.Has(key) {
			if err := file.Set(key, nil); err != nil {
				return model.Document{}, err
			}
		}
	}
	event := change("import_document")
	var result model.Document
	err = w.atomic(ctx, func(tx *store.Store, files *fileChanges) error {
		if files == nil || w.opened != opened.Path || w.activeProject != opened.Workspace.ID {
			return importConflict()
		}
		disk, err := files.open(opened.Path)
		if err != nil {
			return vaultFailure(err)
		}
		entries, err := tx.VaultEntries(ctx, w.activeProject)
		if err != nil {
			return err
		}
		index := make(map[string]store.VaultEntry, len(entries))
		for _, entry := range entries {
			index[entry.ID] = entry
		}
		if folderID != "" {
			entry := index[folderID]
			if !entry.Directory || filepath.Dir(entry.Path) != "." {
				return invalid("choose a direct subfolder of the active vault")
			}
			if _, err := checkedBytes(disk, entry); err != nil {
				return err
			}
		}
		siblings, err := tx.ListDocuments(ctx, w.activeProject, optionalString(folderID))
		if err != nil {
			return err
		}
		position := 0
		if len(siblings) > 0 {
			position = siblings[len(siblings)-1].Position + 1
		}
		result, err = tx.CreateDocument(ctx, model.Document{
			ProjectID: w.activeProject, FolderID: optionalString(folderID), Kind: kind,
			Title: file.Title(filename), Body: file.Body, HTMLCSS: file.HTMLCSS(), Direction: file.Direction(), Layout: layoutMap(file.Layout()), Position: position,
		})
		if err != nil {
			return err
		}
		if len(assets) > 0 {
			if err := files.mkdir(disk, "assets"); err != nil && !errors.Is(err, fs.ErrExist) {
				return vaultFailure(err)
			}
			for _, item := range assets {
				if err := files.write(disk, item.path, item.data, nil); err != nil {
					return vaultFailure(err)
				}
			}
		}
		if _, err := files.syncDocument(ctx, tx, disk, result, store.VaultEntry{}, nil, index, file); err != nil {
			return vaultFailure(err)
		}
		if folderID != "" {
			files.populatedFolders = append(files.populatedFolders, folderID)
		}
		event.document(result)
		return nil
	})
	if err != nil {
		return model.Document{}, err
	}
	w.emit(event)
	return result, nil
}

// ImportPluginDocument creates a new .edzet document in the active vault from
// content produced by a plugin importer, preserving normalized kind and
// optional namespaced frontmatter metadata.
func (w *Workspace) ImportPluginDocument(ctx context.Context, folderID, title, content, kind string, meta map[string]any) (model.Document, error) {
	if len(folderID) > 128 {
		return model.Document{}, invalid("invalid destination folder ID")
	}
	opened, err := w.GetOpenFolder(ctx)
	if err != nil {
		return model.Document{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Untitled"
	}
	normalizedKind := model.NormalizeDocumentKind(kind)
	file := vault.File{Body: content}
	for ns, raw := range meta {
		ns = strings.TrimSpace(ns)
		if ns == "" {
			continue
		}
		values, ok := raw.(map[string]any)
		if !ok {
			return model.Document{}, invalid("metadata for namespace %q must be an object", ns)
		}
		if err := file.SetMeta(ns, values); err != nil {
			return model.Document{}, invalid("%s", err)
		}
	}
	event := change("import_plugin_document")
	var result model.Document
	err = w.atomic(ctx, func(tx *store.Store, files *fileChanges) error {
		if files == nil || w.opened != opened.Path || w.activeProject != opened.Workspace.ID {
			return importConflict()
		}
		disk, err := files.open(opened.Path)
		if err != nil {
			return vaultFailure(err)
		}
		entries, err := tx.VaultEntries(ctx, w.activeProject)
		if err != nil {
			return err
		}
		index := make(map[string]store.VaultEntry, len(entries))
		for _, entry := range entries {
			index[entry.ID] = entry
		}
		if folderID != "" {
			entry := index[folderID]
			if !entry.Directory || filepath.Dir(entry.Path) != "." {
				return invalid("choose a direct subfolder of the active vault")
			}
			if _, err := checkedBytes(disk, entry); err != nil {
				return err
			}
		}
		siblings, err := tx.ListDocuments(ctx, w.activeProject, optionalString(folderID))
		if err != nil {
			return err
		}
		position := 0
		if len(siblings) > 0 {
			position = siblings[len(siblings)-1].Position + 1
		}
		result, err = tx.CreateDocument(ctx, model.Document{
			ProjectID: w.activeProject,
			FolderID:  optionalString(folderID),
			Kind:      normalizedKind,
			Title:     title,
			Body:      content,
			Position:  position,
		})
		if err != nil {
			return err
		}
		if _, err := files.syncDocument(ctx, tx, disk, result, store.VaultEntry{}, nil, index, file); err != nil {
			return vaultFailure(err)
		}
		if folderID != "" {
			files.populatedFolders = append(files.populatedFolders, folderID)
		}
		event.document(result)
		return nil
	})
	if err != nil {
		return model.Document{}, err
	}
	w.emit(event)
	return result, nil
}
