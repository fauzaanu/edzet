package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
)

// writtenFile records a document write so Workspace.applyWrittenToSnapshot can
// update w.snapshot accurately without a follow-up WatchVault scan.
type writtenFile struct {
	root      string
	path      string
	oldPath   string
	hash      string
	key       string
	hasCSS    bool
	hasLayout bool
	direction model.DocumentDirection
}

// The file journal reverses side effects if a domain command, a later batch
// command, or the SQLite commit fails. A staged removal stays on the same disk.
type fileChanges struct {
	disks            map[string]*vault.Disk
	undo             []func() error
	purge            []func() error
	pendingFolders   []string
	populatedFolders []string
	written          []writtenFile
	onlyDocWrites    bool
}

func newFileChanges() *fileChanges {
	return &fileChanges{disks: map[string]*vault.Disk{}, onlyDocWrites: true}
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
	f.onlyDocWrites = false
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
		if _, err := f.syncDocument(ctx, tx, disk, document, store.VaultEntry{}, nil, index, vault.File{}); err != nil {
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
	f.onlyDocWrites = false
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
			prefix := old.Path + "/"
			if strings.HasPrefix(child.Path, prefix) {
				child.Path = path + "/" + strings.TrimPrefix(child.Path, prefix)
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

func buildDocumentFile(document model.Document, snapshot model.DocumentSnapshot, path string, file vault.File) (vault.File, []byte, error) {
	var err error
	file.Body = document.Body
	if document.Kind == model.DocumentDesign {
		if scene, e := design.ParseBody(document.Body); e == nil {
			if len(scene.ContextDocs) > 0 {
				if err := file.Set("context_docs", scene.ContextDocs); err != nil {
					return vault.File{}, nil, err
				}
			} else {
				file.Delete("context_docs")
			}
			scene.ContextDocs = nil
			if file.Body, err = design.Serialize(scene); err != nil {
				return vault.File{}, nil, err
			}
		}
	}
	if document.Kind == model.DocumentPresentation {
		if err := setPresentation(&file, document.Body); err != nil {
			return vault.File{}, nil, err
		}
	}
	if document.Kind == model.DocumentSpreadsheet {
		if err := workbookToFile(&file, document.Body); err != nil {
			return vault.File{}, nil, err
		}
	}
	if document.Kind == model.DocumentBrowser {
		if err := browserToFile(&file, document.Body); err != nil {
			return vault.File{}, nil, err
		}
	}
	if err := file.SetVersion(path); err != nil {
		return vault.File{}, nil, err
	}
	fields := []struct {
		key   string
		value any
	}{
		{"id", document.ID}, {"title", document.Title},
		{"created", document.CreatedAt}, {"updated", document.UpdatedAt},
	}
	for _, field := range fields {
		if err := file.Set(field.key, field.value); err != nil {
			return vault.File{}, nil, err
		}
	}
	if err := file.SetHTMLCSS(document.HTMLCSS); err != nil {
		return vault.File{}, nil, err
	}
	if err := file.SetDirection(document.Direction); err != nil {
		return vault.File{}, nil, err
	}
	if err := file.SetLayout(model.LayoutJSON(document.Layout)); err != nil {
		return vault.File{}, nil, err
	}
	details := vaultDetails{Letter: snapshot.Letter, Outline: snapshot.Outline, Sections: snapshot.Sections}
	if document.Kind != model.DocumentNote || file.String("kind") != "" {
		if err := file.Set("kind", document.Kind); err != nil {
			return vault.File{}, nil, err
		}
	}
	// Legacy custom types are never assigned now. Keep an existing value as
	// written so files from older versions round-trip unchanged.
	if document.CustomTypeID != nil {
		if err := file.Set("custom_type_id", document.CustomTypeID); err != nil {
			return vault.File{}, nil, err
		}
	}
	if details.Letter != nil || details.Outline != nil {
		if err := file.SetDetails(path, details); err != nil {
			return vault.File{}, nil, err
		}
	}
	// New files take their direction from the content: English, left to
	// right, unless Thaana or Arabic text leads. Saved values stay as written.
	lang, dir := vault.DetectLanguage(document.Title, document.Body)
	for _, field := range []struct{ key, value string }{{"lang", lang}, {"dir", dir}} {
		if file.String(field.key) == "" {
			if err := file.Set(field.key, field.value); err != nil {
				return vault.File{}, nil, err
			}
		}
	}
	data, err := file.Bytes()
	if err != nil {
		return vault.File{}, nil, err
	}
	return file, data, nil
}

// preparedDocumentWrite holds serialized .edzet bytes, content hash, and an
// fsynced temp file prepared outside SQLite's BEGIN IMMEDIATE write transaction.
type preparedDocumentWrite struct {
	disk     *vault.Disk
	oldDisk  *vault.Disk
	old      store.VaultEntry
	path     string
	sameRoot bool
	prior    []byte
	hash     string
	file     vault.File
	staged   *vault.StagedWrite
	doc      model.Document
}

func (p *preparedDocumentWrite) abort() {
	if p != nil && p.staged != nil {
		_ = p.staged.Abort()
	}
}

// prepareDocumentWrite reads the existing vault file (checking for external
// disk edits), serializes the updated .edzet payload, hashes it, and writes +
// fsyncs a temp file on disk—all outside SQLite's write lock. Returns (nil, nil)
// when the project has no vault or must fall back to in-transaction sync.
func (f *fileChanges) prepareDocumentWrite(ctx context.Context, s *store.Store, next, current model.Document) (*preparedDocumentWrite, error) {
	// Switching into a legacy kind creates detail rows inside the write tx.
	if next.Kind != current.Kind && (next.Kind == model.DocumentLetter || next.Kind == model.DocumentStory) {
		return nil, nil
	}
	root, err := s.VaultRoot(ctx, next.ProjectID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			f.onlyDocWrites = false
			return nil, nil
		}
		return nil, err
	}
	disk, err := f.open(root)
	if err != nil {
		return nil, err
	}
	var old store.VaultEntry
	var oldDisk *vault.Disk
	if entry, err := s.VaultEntryByID(ctx, next.ID); err == nil {
		old = entry
		if old.ProjectID == next.ProjectID {
			oldDisk = disk
		} else {
			oldRoot, err := s.VaultRoot(ctx, old.ProjectID)
			if err != nil {
				return nil, err
			}
			oldDisk, err = f.open(oldRoot)
			if err != nil {
				return nil, err
			}
		}
	} else if !errors.Is(err, model.ErrNotFound) {
		return nil, err
	}
	index := map[string]store.VaultEntry{}
	if next.FolderID != nil {
		if folderEntry, err := s.VaultEntryByID(ctx, *next.FolderID); err == nil {
			index[folderEntry.ID] = folderEntry
		} else if errors.Is(err, model.ErrNotFound) {
			// Defer so tx.UpdateDocumentFrom's validateFolder reports the
			// exact store error (or parentPath reports missing vault index).
			return nil, nil
		} else {
			return nil, err
		}
	}
	parent, err := parentPath(index, next.FolderID)
	if err != nil {
		// Defer so store folder validation runs first if folder is invalid.
		return nil, nil
	}
	var prior []byte
	var file vault.File
	path := old.Path
	if old.ID != "" {
		prior, err = checkedBytes(oldDisk, old)
		if err != nil {
			return nil, err
		}
		file, err = vault.Parse(old.Path, prior)
		if err != nil {
			return nil, err
		}
	}
	sameRoot := oldDisk == disk
	titleChanged := old.ID == "" || file.Title(old.Path) != next.Title
	ext := filepath.Ext(old.Path)
	extension := ext
	if old.ID == "" {
		extension = vault.Extension
		file.Upgrade()
	}
	if titleChanged || !sameRoot || filepath.Dir(old.Path) != filepath.Clean(parent) {
		base := strings.TrimSuffix(filepath.Base(old.Path), ext)
		if titleChanged {
			base = vault.SafeName(next.Title, "Untitled")
		}
		cur := ""
		if sameRoot {
			cur = old.Path
		}
		path, err = disk.Available(parent, base, extension, cur)
		if err != nil {
			return nil, err
		}
	}
	snapshot, err := s.SavedSnapshotForDocument(ctx, next)
	if err != nil {
		return nil, err
	}
	file, data, err := buildDocumentFile(next, snapshot, path, file)
	if err != nil {
		return nil, err
	}
	hash := vault.Hash(data)
	var staged *vault.StagedWrite
	switch {
	case old.ID != "" && sameRoot && old.Path == path:
		staged, err = disk.StageWrite(path, data, false)
	case old.ID != "" && sameRoot && old.Path != path:
		staged, err = disk.StageWriteForRename(path, old.Path, data)
	default:
		staged, err = disk.StageWrite(path, data, true)
	}
	if err != nil {
		return nil, err
	}
	if !sameRoot {
		prior = nil
	}
	return &preparedDocumentWrite{
		disk:     disk,
		oldDisk:  oldDisk,
		old:      old,
		path:     path,
		sameRoot: sameRoot,
		prior:    prior,
		hash:     hash,
		file:     file,
		staged:   staged,
		doc:      next,
	}, nil
}

// publishPreparedDocument atomically publishes a pre-staged document write and
// updates vault_entries inside SQLite's write transaction with zero
// serialization, hashing, or fsync work.
func (f *fileChanges) publishPreparedDocument(ctx context.Context, tx *store.Store, active string, p *preparedDocumentWrite, event *changeSet) error {
	if !p.sameRoot && p.old.ID != "" {
		f.onlyDocWrites = false
	}
	if p.sameRoot && p.old.ID != "" && p.old.Path != p.path {
		if err := f.rename(p.disk, p.old.Path, p.path); err != nil {
			return err
		}
	}
	if err := p.staged.Publish(); err != nil {
		return err
	}
	disk, path, prior := p.disk, p.path, p.prior
	f.undo = append(f.undo, func() error {
		if prior == nil {
			return disk.Remove(path)
		}
		return disk.Write(path, prior, false)
	})
	if p.old.ID != "" && !p.sameRoot {
		if err := f.remove(p.oldDisk, p.old.Path); err != nil {
			return err
		}
	}
	key, err := p.disk.Key(p.path)
	if err != nil {
		return err
	}
	if err := tx.SetVaultEntry(ctx, store.VaultEntry{
		ID: p.doc.ID, ProjectID: p.doc.ProjectID, Path: p.path, Key: key, Hash: p.hash,
	}); err != nil {
		return err
	}
	f.written = append(f.written, writtenFile{
		root:      p.disk.Path,
		path:      p.path,
		oldPath:   p.old.Path,
		hash:      p.hash,
		key:       key,
		hasCSS:    p.doc.HTMLCSS != nil,
		hasLayout: len(p.doc.Layout) > 0,
		direction: p.doc.Direction,
	})
	event.parsedFile(p.doc.ID, p.file)
	if p.doc.FolderID != nil && p.doc.ProjectID == active {
		f.populatedFolders = append(f.populatedFolders, *p.doc.FolderID)
	}
	return nil
}

func (f *fileChanges) syncDocument(ctx context.Context, tx *store.Store, disk *vault.Disk, document model.Document, old store.VaultEntry, oldDisk *vault.Disk, index map[string]store.VaultEntry, file vault.File) (vault.File, error) {
	parent, err := parentPath(index, document.FolderID)
	if err != nil {
		return vault.File{}, err
	}
	var prior []byte
	path := old.Path
	if old.ID != "" {
		prior, err = checkedBytes(oldDisk, old)
		if err != nil {
			return vault.File{}, err
		}
		file, err = vault.Parse(old.Path, prior)
		if err != nil {
			return vault.File{}, err
		}
	}
	sameRoot := oldDisk == disk
	if !sameRoot && old.ID != "" {
		f.onlyDocWrites = false
	}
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
			return vault.File{}, err
		}
	}
	if sameRoot && old.Path != path {
		if err := f.rename(disk, old.Path, path); err != nil {
			return vault.File{}, err
		}
	}
	snapshot, err := tx.SavedSnapshotForDocument(ctx, document)
	if err != nil {
		return vault.File{}, err
	}
	file, data, err := buildDocumentFile(document, snapshot, path, file)
	if err != nil {
		return vault.File{}, err
	}
	if !sameRoot {
		prior = nil
	}
	if err := f.write(disk, path, data, prior); err != nil {
		return vault.File{}, err
	}
	if old.ID != "" && !sameRoot {
		if err := f.remove(oldDisk, old.Path); err != nil {
			return vault.File{}, err
		}
	}
	key, err := disk.Key(path)
	if err != nil {
		return vault.File{}, err
	}
	hash := vault.Hash(data)
	if err := tx.SetVaultEntry(ctx, store.VaultEntry{ID: document.ID, ProjectID: document.ProjectID, Path: path, Key: key, Hash: hash}); err != nil {
		return vault.File{}, err
	}
	f.written = append(f.written, writtenFile{
		root:      disk.Path,
		path:      path,
		oldPath:   old.Path,
		hash:      hash,
		key:       key,
		hasCSS:    document.HTMLCSS != nil,
		hasLayout: len(document.Layout) > 0,
		direction: document.Direction,
	})
	return file, nil
}

func (f *fileChanges) sync(ctx context.Context, tx *store.Store, active string, event *changeSet) error {
	switch event.Operation {
	case "create_folder", "update_folder", "move_folder", "delete_folder",
		"create_document", "update_document", "move_document", "delete_document", "duplicate_document",
		"apply_template", "restore_revision", "apply_inline_action":
	default:
		f.onlyDocWrites = false
		return nil
	}
	// Fast path for single-document updates: point PK lookups instead of
	// scanning every vault_roots and vault_entries row in the project.
	if (event.Operation == "update_document" || event.Operation == "create_document" || event.Operation == "apply_inline_action") && len(event.DocumentIDs) == 1 {
		id := event.DocumentIDs[0]
		row, ok := event.docs[id]
		if !ok {
			var err error
			row, err = tx.GetDocument(ctx, id)
			if err != nil {
				return err
			}
			event.document(row)
		}
		root, err := tx.VaultRoot(ctx, row.ProjectID)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				f.onlyDocWrites = false
				return nil
			}
			return err
		}
		disk, err := f.open(root)
		if err != nil {
			return err
		}
		var old store.VaultEntry
		var oldDisk *vault.Disk
		if entry, err := tx.VaultEntryByID(ctx, row.ID); err == nil {
			old = entry
			if old.ProjectID == row.ProjectID {
				oldDisk = disk
			} else {
				oldRoot, err := tx.VaultRoot(ctx, old.ProjectID)
				if err != nil {
					return err
				}
				oldDisk, err = f.open(oldRoot)
				if err != nil {
					return err
				}
			}
		} else if !errors.Is(err, model.ErrNotFound) {
			return err
		}
		index := map[string]store.VaultEntry{}
		if row.FolderID != nil {
			if folderEntry, err := tx.VaultEntryByID(ctx, *row.FolderID); err == nil {
				index[folderEntry.ID] = folderEntry
			} else if !errors.Is(err, model.ErrNotFound) {
				return err
			}
		}
		written, err := f.syncDocument(ctx, tx, disk, row, old, oldDisk, index, vault.File{})
		if err != nil {
			return err
		}
		event.parsedFile(row.ID, written)
		if row.FolderID != nil && row.ProjectID == active {
			f.populatedFolders = append(f.populatedFolders, *row.FolderID)
		}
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
		f.onlyDocWrites = false
		return f.deleteEntries(ctx, tx, roots, existing, event)
	}
	if event.Operation == "create_folder" || event.Operation == "update_folder" || event.Operation == "move_folder" {
		f.onlyDocWrites = false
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
		row, ok := event.docs[id]
		if !ok {
			var err error
			row, err = tx.GetDocument(ctx, id)
			if err != nil {
				return err
			}
			event.document(row)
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
		written, err := f.syncDocument(ctx, tx, disk, row, old, oldDisk, indexes[row.ProjectID], base)
		if err != nil {
			return err
		}
		event.parsedFile(row.ID, written)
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
		if row.ID == root.ID || (root.Directory && strings.HasPrefix(row.Path, root.Path+"/")) {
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
