package app

import (
	"path/filepath"
	"time"

	"edzet/internal/model"
	"edzet/internal/vault"
)

// racyWindow is how recent a modification time must be before it is no longer
// trusted to tell an edit from no edit. A file written twice within the clock
// resolution of its filesystem can keep its size and time, so a recently
// written file is read again until it has been quiet for this long.
const racyWindow = 2 * time.Second

// fileState is what the last sync learned about one file or folder.
type fileState struct {
	meta vault.Meta
	// known marks hash, css and direction as read from the file.
	known     bool
	hash      string
	css       bool
	layout    bool
	direction model.DocumentDirection
	// selfWritten marks an exact stat recorded from Edzet's own atomic write,
	// so WatchVault does not re-read Edzet's own save inside racyWindow.
	selfWritten bool
}

// vaultSnapshot is the open folder as one sync found it.
type vaultSnapshot struct {
	path, project string
	// changes is the count of published workspace changes the sync covers.
	changes uint64
	// taken is when the scan started, in nanoseconds since the Unix epoch.
	taken int64
	files map[string]*fileState
	// racy marks a snapshot that holds a recently modified file or folder.
	racy bool
}

// scannedEntry is a vault entry for a sync. cached is set for a document
// whose size, modification time and identity match the last sync: its content
// was not read, and its hash and design come from that sync.
type scannedEntry struct {
	vault.Entry
	cached *fileState
}

// load reads a document that was taken from the last sync.
func (e *scannedEntry) load(disk *vault.Disk) error {
	if e.cached == nil || e.Directory {
		return nil
	}
	entry, err := disk.ReadEntry(e.Path)
	if err != nil {
		return err
	}
	e.cached.hash, e.cached.css, e.cached.layout, e.cached.direction = entry.Hash, entry.File.HTMLCSS() != nil, entry.File.Layout() != nil, entry.File.Direction()
	e.Entry, e.cached = entry, nil
	return nil
}

// design reports whether the document saves a design and a layout, and its
// direction.
func (e *scannedEntry) design() (css, layout bool, direction model.DocumentDirection) {
	if e.cached != nil {
		return e.cached.css, e.cached.layout, e.cached.direction
	}
	return e.File.HTMLCSS() != nil, e.File.Layout() != nil, e.File.Direction()
}

// scanVaultFull lists and reads every document in disk without touching
// Workspace state, so callers can run the full disk scan outside vaultMu.
func scanVaultFull(disk *vault.Disk, project string, changes uint64) ([]scannedEntry, *vaultSnapshot, error) {
	taken := time.Now().UnixNano()
	metas, err := disk.ScanMeta()
	if err != nil {
		return nil, nil, err
	}
	next := &vaultSnapshot{
		path:    disk.Path,
		project: project,
		changes: changes,
		taken:   taken,
		files:   make(map[string]*fileState, len(metas)),
	}
	racyAfter := taken - int64(racyWindow)
	for _, meta := range metas {
		if meta.ModTime >= racyAfter {
			next.racy = true
		}
	}
	entries := make([]scannedEntry, 0, len(metas))
	var folder *vault.Meta // a folder is listed once it is known to hold a document
	for i := range metas {
		meta := metas[i]
		state := &fileState{meta: meta}
		next.files[meta.Path] = state
		if meta.Directory {
			folder = nil
			if meta.Path != "." {
				folder = &metas[i]
			}
			continue
		}
		if folder != nil && filepath.Dir(meta.Path) == folder.Path {
			entries = append(entries, scannedEntry{Entry: vault.Entry{Path: folder.Path, Key: folder.Key, Directory: true}})
			folder = nil
		}
		entry, err := disk.ReadEntry(meta.Path)
		if err != nil {
			return nil, nil, err
		}
		state.known, state.hash, state.css, state.layout, state.direction = true, entry.Hash, entry.File.HTMLCSS() != nil, entry.File.Layout() != nil, entry.File.Direction()
		entries = append(entries, scannedEntry{Entry: entry})
	}
	return entries, next, nil
}

// scanVault lists the open folder for a sync. With reuse it compares the
// folder with the last sync by directory entries alone. unchanged reports
// that no file or folder was added, removed, renamed or modified and that
// nothing was changed through the app, so there is nothing to sync. Otherwise
// the entries are returned in vault.Disk.Scan order, reading only the
// documents that changed. next is the snapshot to keep once the sync succeeds.
func (w *Workspace) scanVault(disk *vault.Disk, reuse bool) (entries []scannedEntry, next *vaultSnapshot, unchanged bool, err error) {
	var previous *vaultSnapshot
	if reuse && w.snapshot != nil && w.snapshot.path == disk.Path && w.snapshot.project == w.activeProject {
		previous = w.snapshot
	}
	if previous == nil {
		entries, next, err = scanVaultFull(disk, w.activeProject, w.changes.Load())
		return entries, next, false, err
	}
	taken := time.Now().UnixNano()
	metas, err := disk.ScanMeta()
	if err != nil {
		return nil, nil, false, err
	}
	next = &vaultSnapshot{path: disk.Path, project: w.activeProject, changes: w.changes.Load(), taken: taken,
		files: make(map[string]*fileState, len(metas))}
	same := len(previous.files) == len(metas)
	racyAfter := taken - int64(racyWindow)
	for _, meta := range metas {
		old := previous.files[meta.Path]
		if old == nil || old.meta != meta {
			same = false
		}
		// A modification time ahead of the clock is never trusted, unless
		// this exact stat was produced by Edzet's own write.
		if meta.ModTime >= racyAfter && (old == nil || !old.selfWritten || old.meta != meta) {
			next.racy = true
		}
	}
	if same && !previous.racy && previous.changes == next.changes {
		return nil, previous, true, nil
	}

	entries = make([]scannedEntry, 0, len(metas))
	var folder *vault.Meta // a folder is listed once it is known to hold a document
	for i := range metas {
		meta := metas[i]
		state := &fileState{meta: meta}
		next.files[meta.Path] = state
		if meta.Directory {
			folder = nil
			if meta.Path != "." {
				folder = &metas[i]
			}
			continue
		}
		if folder != nil && filepath.Dir(meta.Path) == folder.Path {
			entries = append(entries, scannedEntry{Entry: vault.Entry{Path: folder.Path, Key: folder.Key, Directory: true}})
			folder = nil
		}
		// Reuse what the last sync read, unless the file was modified
		// too recently then for its size and time to prove it unchanged.
		if old := previous.files[meta.Path]; old != nil && old.known && old.meta == meta && meta.ModTime < previous.taken-int64(racyWindow) {
			state.known, state.hash, state.css, state.layout, state.direction = true, old.hash, old.css, old.layout, old.direction
			entries = append(entries, scannedEntry{Entry: vault.Entry{Path: meta.Path, Key: meta.Key, Hash: old.hash}, cached: state})
			continue
		}
		entry, err := disk.ReadEntry(meta.Path)
		if err != nil {
			return nil, nil, false, err
		}
		state.known, state.hash, state.css, state.layout, state.direction = true, entry.Hash, entry.File.HTMLCSS() != nil, entry.File.Layout() != nil, entry.File.Direction()
		entries = append(entries, scannedEntry{Entry: entry})
	}
	return entries, next, false, nil
}
