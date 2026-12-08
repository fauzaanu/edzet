package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
)

// The file journal reverses side effects if a domain command, a later batch
// command, or the SQLite commit fails. A staged removal stays on the same disk.
type fileChanges struct {
	disks            map[string]*vault.Disk
	undo             []func() error
	purge            []func() error
	pendingFolders   []string
	populatedFolders []string
}

func newFileChanges() *fileChanges {
	return &fileChanges{disks: map[string]*vault.Disk{}}
}

func (f *fileChanges) open(path string) (*vault.Disk, error) {
	if disk := f.disks[path]; disk != nil {
		return disk, nil
	}
	disk, err := vault.Open(path)
	if err != nil {
		return nil, err
	}
	if disk.Path != path {
		_ = disk.Close()
		return nil, invalid("registered folder now resolves to a different location")
	}
	f.disks[path] = disk
	return disk, nil
}

func (f *fileChanges) close() {
	for _, disk := range f.disks {
		_ = disk.Close()
	}
}

func (f *fileChanges) rollback(cause error) error {
	for i := len(f.undo) - 1; i >= 0; i-- {
		cause = errors.Join(cause, f.undo[i]())
	}
	return cause
}

func (f *fileChanges) commit() {
	for _, purge := range f.purge {
		_ = purge() // hidden staging remains recoverable if cleanup fails
	}
}

func (f *fileChanges) mkdir(disk *vault.Disk, path string) error {
	if err := disk.Mkdir(path); err != nil {
		return err
	}
	f.undo = append(f.undo, func() error { return disk.Remove(path) })
	return nil
}

func (f *fileChanges) rename(disk *vault.Disk, old, next string) error {
	if old == next {
		return nil
	}
	if err := disk.Rename(old, next); err != nil {
		return err
	}
	f.undo = append(f.undo, func() error { return disk.Rename(next, old) })
	return nil
}

func (f *fileChanges) remove(disk *vault.Disk, path string) error {
	staged := stagedName()
	if err := f.rename(disk, path, staged); err != nil {
		return err
	}
	f.purge = append(f.purge, func() error { return disk.PurgeStaged(staged) })
	return nil
}

func (f *fileChanges) write(disk *vault.Disk, path string, data, prior []byte) error {
	if err := disk.Write(path, data, prior == nil); err != nil {
		return err
	}
	f.undo = append(f.undo, func() error {
		if prior == nil {
			return disk.Remove(path)
		}
		return disk.Write(path, prior, false)
	})
	return nil
}

func (f *fileChanges) createCompatibilityRoot(disk *vault.Disk, name string) (string, error) {
	if err := f.mkdir(disk, compatibilityDir); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	path, err := disk.Available(compatibilityDir, vault.SafeName(name, "Workspace"), "", "")
	if err != nil {
		return "", err
	}
	if err := f.mkdir(disk, path); err != nil {
		return "", err
	}
	return filepath.Join(disk.Path, path), nil
}

func (f *fileChanges) materialize(ctx context.Context, tx *store.Store, disk *vault.Disk, project string, parent *string) error {
	folders, err := tx.ListFolders(ctx, project, parent)
	if err != nil {
		return err
	}
	entries, err := tx.VaultEntries(ctx, project)
	if err != nil {
		return err
	}
	index := map[string]store.VaultEntry{}
	for _, entry := range entries {
		index[entry.ID] = entry
	}
	for _, folder := range folders {
		if err := f.syncFolder(ctx, tx, disk, folder, index); err != nil {
			return err
		}
		if err := f.materialize(ctx, tx, disk, project, &folder.ID); err != nil {
			return err
		}
	}
	documents, err := tx.ListDocuments(ctx, project, parent)
	if err != nil {
		return err
	}
	for _, document := range documents {
		if err := f.syncDocument(ctx, tx, disk, document, store.VaultEntry{}, nil, index, vault.File{}); err != nil {
			return err
		}
	}
	return nil
}

func parentPath(index map[string]store.VaultEntry, parent *string) (string, error) {
	if parent == nil {
		return "", nil
	}
	if entry := index[*parent]; entry.Directory {
		return entry.Path, nil
	}
	return "", invalid("folder is missing from the vault index")
}

func (f *fileChanges) syncFolder(ctx context.Context, tx *store.Store, disk *vault.Disk, folder model.Folder, index map[string]store.VaultEntry) error {
	parent, err := parentPath(index, folder.ParentID)
	if err != nil {
		return err
	}
	old := index[folder.ID]
	path, err := disk.Available(parent, vault.SafeName(folder.Name, "Folder"), "", old.Path)
	if err != nil {
		return err
	}
	if old.ID == "" {
		if err := f.mkdir(disk, path); err != nil {
			return err
		}
	} else if old.Path != path {
		if err := f.rename(disk, old.Path, path); err != nil {
			return err
		}
		for _, child := range index {
			prefix := old.Path + string(filepath.Separator)
			if strings.HasPrefix(child.Path, prefix) {
				child.Path = filepath.ToSlash(filepath.Join(path, strings.TrimPrefix(child.Path, prefix)))
				index[child.ID] = child
				if err := tx.SetVaultEntry(ctx, child); err != nil {
					return err
				}
			}
		}
	}
	key, err := disk.Key(path)
	if err != nil {
		return err
	}
	entry := store.VaultEntry{ID: folder.ID, ProjectID: folder.ProjectID, Path: path, Key: key, Directory: true}
	if folder.Name != filepath.Base(path) {
		if err := tx.SetVaultFolderName(ctx, folder.ID, filepath.Base(path)); err != nil {
			return err
		}
	}
	index[folder.ID] = entry
	return tx.SetVaultEntry(ctx, entry)
}

func checkedBytes(disk *vault.Disk, entry store.VaultEntry) ([]byte, error) {
	if entry.Directory {
		key, err := disk.Key(entry.Path)
		if err == nil && key == entry.Key {
			return nil, nil
		}
	} else {
		data, err := disk.Read(entry.Path)
		if err == nil && vault.Hash(data) == entry.Hash {
			return data, nil
		}
	}
	return nil, &model.Error{Code: model.ErrConflict, Message: "file or folder changed on disk: " + entry.Path}
}

func (f *fileChanges) syncDocument(ctx context.Context, tx *store.Store, disk *vault.Disk, document model.Document, old store.VaultEntry, oldDisk *vault.Disk, index map[string]store.VaultEntry, file vault.File) error {
	parent, err := parentPath(index, document.FolderID)
	if err != nil {
		return err
	}
	var prior []byte
	path := old.Path
	if old.ID != "" {
		prior, err = checkedBytes(oldDisk, old)
		if err != nil {
			return err
		}
		file, err = vault.Parse(old.Path, prior)
		if err != nil {
			return err
		}
	}
	sameRoot := oldDisk == disk
	titleChanged := old.ID == "" || file.Title(old.Path) != document.Title
	// An existing document keeps its extension and format keys. New files use
	// the current format, even when copied from an earlier one.
	ext := filepath.Ext(old.Path)
	extension := ext
	if old.ID == "" {
		extension = vault.Extension
		file.Upgrade()
	}
	if titleChanged || !sameRoot || filepath.Dir(old.Path) != filepath.Clean(parent) {
		base := strings.TrimSuffix(filepath.Base(old.Path), ext)
		if titleChanged {
			base = vault.SafeName(document.Title, "Untitled")
		}
		current := ""
		if sameRoot {
			current = old.Path
		}
		path, err = disk.Available(parent, base, extension, current)
		if err != nil {
			return err
		}
	}
	if sameRoot && old.Path != path {
		if err := f.rename(disk, old.Path, path); err != nil {
			return err
		}
	}
	snapshot, err := tx.SavedSnapshot(ctx, document.ID)
	if err != nil {
		return err
	}
	file.Body = document.Body
	if document.Kind == model.DocumentPresentation {
		if err := setPresentation(&file, document.Body); err != nil {
			return err
		}
	}
	if document.Kind == model.DocumentSpreadsheet {
		if err := workbookToFile(&file, document.Body); err != nil {
			return err
		}
	}
	if err := file.SetVersion(path); err != nil {
		return err
	}
	fields := []struct {
		key   string
		value any
	}{
		{"id", document.ID}, {"title", document.Title},
		{"created", document.CreatedAt}, {"updated", document.UpdatedAt},
	}
	if document.StyleID != nil || file.String("style_id") != "" {
		fields = append(fields, struct {
			key   string
			value any
		}{"style_id", document.StyleID})
	}
	for _, field := range fields {
		if err := file.Set(field.key, field.value); err != nil {
			return err
		}
	}
	if err := file.SetHTMLCSS(document.HTMLCSS); err != nil {
		return err
	}
	if err := file.SetDirection(document.Direction); err != nil {
		return err
	}
	details := vaultDetails{Letter: snapshot.Letter, Outline: snapshot.Outline, Sections: snapshot.Sections}
	if document.Kind != model.DocumentNote || file.String("kind") != "" {
		if err := file.Set("kind", document.Kind); err != nil {
			return err
		}
	}
	// Legacy custom types are never assigned now. Keep an existing value as
	// written so files from older versions round-trip unchanged.
	if document.CustomTypeID != nil {
		if err := file.Set("custom_type_id", document.CustomTypeID); err != nil {
			return err
		}
	}
	if details.Letter != nil || details.Outline != nil {
		if err := file.SetDetails(path, details); err != nil {
			return err
		}
	}
	// New files take their direction from the content: English, left to
	// right, unless Thaana or Arabic text leads. Saved values stay as written.
	lang, dir := vault.DetectLanguage(document.Title, document.Body)
	for _, field := range []struct{ key, value string }{{"lang", lang}, {"dir", dir}} {
		if file.String(field.key) == "" {
			if err := file.Set(field.key, field.value); err != nil {
				return err
			}
		}
	}
	data, err := file.Bytes()
	if err != nil {
		return err
	}
	if !sameRoot {
		prior = nil
	}
	if err := f.write(disk, path, data, prior); err != nil {
		return err
	}
	if old.ID != "" && !sameRoot {
		if err := f.remove(oldDisk, old.Path); err != nil {
			return err
		}
	}
	key, err := disk.Key(path)
	if err != nil {
		return err
	}
	return tx.SetVaultEntry(ctx, store.VaultEntry{ID: document.ID, ProjectID: document.ProjectID, Path: path, Key: key, Hash: vault.Hash(data)})
}

func (f *fileChanges) sync(ctx context.Context, tx *store.Store, active string, event *changeSet) error {
	switch event.Operation {
	case "create_folder", "update_folder", "move_folder", "delete_folder",
		"create_document", "update_document", "move_document", "delete_document", "duplicate_document",
		"apply_template", "restore_revision", "apply_inline_action", "delete_style":
	default:
		return nil
	}
	roots, err := tx.VaultRoots(ctx)
	if err != nil {
		return err
	}
	indexes := map[string]map[string]store.VaultEntry{}
	existing := map[string]store.VaultEntry{}
	for _, project := range event.ProjectIDs {
		rows, err := tx.VaultEntries(ctx, project)
		if err != nil {
			return err
		}
		index := map[string]store.VaultEntry{}
		for _, row := range rows {
			index[row.ID], existing[row.ID] = row, row
		}
		indexes[project] = index
	}
	if event.Operation == "delete_document" || event.Operation == "delete_folder" {
		return f.deleteEntries(ctx, tx, roots, existing, event)
	}
	if event.Operation == "create_folder" || event.Operation == "update_folder" || event.Operation == "move_folder" {
		row, err := tx.GetFolder(ctx, event.EntityIDs[0])
		if err != nil {
			return err
		}
		disk, err := f.open(roots[row.ProjectID])
		if err != nil {
			return err
		}
		if old := existing[row.ID]; old.ID != "" {
			if _, err := checkedBytes(disk, old); err != nil {
				return err
			}
		}
		if err := f.syncFolder(ctx, tx, disk, row, indexes[row.ProjectID]); err != nil {
			return err
		}
		if event.Operation == "create_folder" && row.ProjectID == active && row.ParentID == nil {
			f.pendingFolders = append(f.pendingFolders, row.ID)
		}
		return nil
	}
	for _, id := range event.DocumentIDs {
		row, err := tx.GetDocument(ctx, id)
		if err != nil {
			return err
		}
		disk, err := f.open(roots[row.ProjectID])
		if err != nil {
			return err
		}
		old := existing[row.ID]
		var oldDisk *vault.Disk
		if old.ID != "" {
			oldDisk, err = f.open(roots[old.ProjectID])
			if err != nil {
				return err
			}
		}
		base, err := f.duplicateBase(event, row.ID, roots, existing)
		if err != nil {
			return err
		}
		if err := f.syncDocument(ctx, tx, disk, row, old, oldDisk, indexes[row.ProjectID], base); err != nil {
			return err
		}
		if row.FolderID != nil && row.ProjectID == active {
			f.populatedFolders = append(f.populatedFolders, *row.FolderID)
		}
	}
	return nil
}

// duplicateBase parses the source file of a duplicate so the copy keeps its
// frontmatter, such as tags and keys written by other tools. syncDocument
// replaces identity, title and timestamps.
func (f *fileChanges) duplicateBase(event *changeSet, id string, roots map[string]string, existing map[string]store.VaultEntry) (vault.File, error) {
	source := existing[event.duplicateOf]
	if event.Operation != "duplicate_document" || source.ID == "" || source.Directory || existing[id].ID != "" {
		return vault.File{}, nil
	}
	disk, err := f.open(roots[source.ProjectID])
	if err != nil {
		return vault.File{}, err
	}
	data, err := checkedBytes(disk, source)
	if err != nil {
		return vault.File{}, err
	}
	return vault.Parse(source.Path, data)
}

func (f *fileChanges) deleteEntries(ctx context.Context, tx *store.Store, roots map[string]string, existing map[string]store.VaultEntry, event *changeSet) error {
	var root store.VaultEntry
	for _, id := range event.EntityIDs {
		if row := existing[id]; row.ID != "" && (root.ID == "" || len(row.Path) < len(root.Path)) {
			root = row
		}
	}
	if root.ID == "" {
		return fmt.Errorf("deleted item missing from vault index")
	}
	if root.Directory {
		absolute := filepath.Join(roots[root.ProjectID], root.Path)
		for _, path := range roots {
			if path == absolute || strings.HasPrefix(path, absolute+string(filepath.Separator)) {
				return invalid("this folder contains another registered workspace")
			}
		}
	}
	disk, err := f.open(roots[root.ProjectID])
	if err != nil {
		return err
	}
	for _, row := range existing {
		if row.ID == root.ID || (root.Directory && strings.HasPrefix(row.Path, root.Path+string(filepath.Separator))) {
			if _, err := checkedBytes(disk, row); err != nil {
				return err
			}
			if err := tx.HideVaultEntry(ctx, row); err != nil {
				return err
			}
		}
	}
	return f.remove(disk, root.Path)
}
