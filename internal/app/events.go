package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
	"edzet/internal/updater"
	"edzet/internal/vault"
)

const WorkspaceChanged = "workspace:changed"

type WorkspaceChangedEvent = model.WorkspaceChangedEvent

type changeSet struct {
	WorkspaceChangedEvent
	// duplicateOf names the source document of a duplicate_document change so
	// the vault copy keeps the source file's frontmatter.
	duplicateOf string
	// media is the vault path of the media file a media change touched.
	media string
	// docs carries already-loaded documents from the write path into
	// fileChanges.sync and syncIndex so neither has to re-query SQLite.
	docs map[string]model.Document
	// parsedFiles carries already-parsed vault files from openFolder or
	// fileChanges.sync into syncIndex so it does not re-read from disk.
	parsedFiles map[string]*vault.File
}

type folderCardCacheEntry struct {
	count       int
	missing     bool
	rootModTime int64
	checkedAt   time.Time
}

type EventBus interface {
	Publish(WorkspaceChangedEvent)
}

type EventPublisher func(WorkspaceChangedEvent)

func (p EventPublisher) Publish(event WorkspaceChangedEvent) { p(event) }

type Workspace struct {
	designRenderer    *DesignRenderBridge
	designImages      *ai.Runner
	store             *store.Store
	events            EventBus
	pending           *changeSet
	vaultMu           sync.Mutex
	browserMu         sync.Mutex
	browserDocumentID string
	opened            string
	activeProject     string
	activeSnap        atomic.Pointer[activeFolderState]
	pendingFolders    map[string]bool
	files             *fileChanges
	// htmlDesign reports whether the HTML Design plugin is on. See design.go.
	htmlDesign func() bool
	// onVaultChange notifies listeners (such as plugins.Manager) when the active vault changes.
	onVaultChange func(vaultRoot string)
	// pluginKinds and pluginTemplates supply read-only plugin-bundled contributions.
	pluginKinds     func() []plugins.DocumentKindSpec
	pluginFormats   func() ([]plugins.VaultFormat, error)
	pluginRevisions map[vault.Meta]string
	pluginTemplates func() []model.Template
	// updater installs new releases. See updates.go.
	updater     *updater.Updater
	updaterOnce sync.Once
	// snapshot is the vault as the last sync found it, guarded by vaultMu.
	// changes counts published workspace changes, and vaultSyncs the sync
	// transactions the background scan ran. See vault_scan.go.
	snapshot   *vaultSnapshot
	changes    atomic.Uint64
	vaultSyncs int
	// index is the read-only vault index plugins query. See index.go.
	index VaultIndex
	// history tracks automatic edit-history checkpoints across turns and edits.
	history *historyState
	// rollbacks holds in-memory checkpoint cleanups for an in-flight batch tx.
	rollbacks *[]func()
	// mediaMu guards the persistent read-only media vault handle so HTTP media
	// requests never contend with vaultMu or call os.OpenRoot per hit.
	mediaMu   sync.RWMutex
	mediaPath string
	mediaDisk *vault.Disk
	// cardCacheMu guards short-TTL folder card document counts.
	cardCacheMu sync.Mutex
	cardCache   map[string]folderCardCacheEntry
	// scriptRuntimes manages isolated spreadsheet script runtimes under <appDataDir>/runtimes.
	scriptRuntimesMu sync.Mutex
	scriptRuntimes   *spreadsheets.RuntimeManager
	// agentSettingsMu caches live Agent & Chat limits refreshed on UpdateSettings.
	agentSettingsMu     sync.RWMutex
	agentSettingsCached bool
	agentSettings       AgentSettings
	// canvasSync provides authoritative in-memory hot canvas state and coalesced
	// background disk persistence. See canvas_sync.go.
	canvasSync *canvasSyncManager
}

func NewWorkspace(s *store.Store, events EventBus) *Workspace {
	return &Workspace{
		store:      s,
		events:     events,
		history:    newHistoryState(),
		canvasSync: newCanvasSyncManager(),
	}
}

func change(operation string) changeSet {
	return changeSet{WorkspaceChangedEvent: WorkspaceChangedEvent{Operation: operation, ProjectIDs: []string{}, DocumentIDs: []string{},
		EntityIDs: []string{}, Versions: map[string]int{}}}
}

func addID(ids *[]string, id string) {
	if id != "" && !slices.Contains(*ids, id) {
		*ids = append(*ids, id)
	}
}

// emit publishes a change made through the app. The next background scan
// then checks the vault against the database again.
func (w *Workspace) emit(event changeSet) []model.VaultDelta {
	w.changes.Add(1)
	return w.publish(event)
}

// publish updates the vault index for a committed change, then announces the
// change with the typed deltas the index found. No caller holds vaultMu.
func (w *Workspace) publish(event changeSet) []model.VaultDelta {
	event.Changes = w.syncIndex(&event)
	if w.events != nil {
		w.events.Publish(event.WorkspaceChangedEvent)
	}
	return event.Changes
}

func (w *Workspace) record(event changeSet) {
	for _, id := range event.ProjectIDs {
		addID(&w.pending.ProjectIDs, id)
	}
	for _, id := range event.DocumentIDs {
		addID(&w.pending.DocumentIDs, id)
	}
	for _, id := range event.EntityIDs {
		addID(&w.pending.EntityIDs, id)
	}
	for id, version := range event.Versions {
		w.pending.Versions[id] = version
	}
	for id, doc := range event.docs {
		if w.pending.docs == nil {
			w.pending.docs = map[string]model.Document{}
		}
		w.pending.docs[id] = doc
	}
	for id, file := range event.parsedFiles {
		if w.pending.parsedFiles == nil {
			w.pending.parsedFiles = map[string]*vault.File{}
		}
		w.pending.parsedFiles[id] = file
	}
}

func (w *Workspace) mutate(ctx context.Context, operation string, fn func(*store.Store, *changeSet) error) error {
	_, err := w.mutateWithChange(ctx, operation, fn)
	return err
}

func (w *Workspace) mutateWithChange(ctx context.Context, operation string, fn func(*store.Store, *changeSet) error) (WorkspaceChangedEvent, error) {
	event := change(operation)
	if w.pending != nil {
		if err := fn(w.store, &event); err != nil {
			return WorkspaceChangedEvent{}, err
		}
		if w.files != nil {
			if err := w.files.sync(ctx, w.store, w.activeProject, &event); err != nil {
				return WorkspaceChangedEvent{}, vaultFailure(err)
			}
		}
		w.record(event)
		return event.WorkspaceChangedEvent, nil
	}
	var syncedSnapshot bool
	if err := w.atomicSync(ctx, &syncedSnapshot, func(tx *store.Store, files *fileChanges) error {
		if err := fn(tx, &event); err != nil || files == nil {
			return err
		}
		return vaultFailure(files.sync(ctx, tx, w.activeProject, &event))
	}); err != nil {
		return WorkspaceChangedEvent{}, err
	}
	if syncedSnapshot {
		event.Changes = w.publish(event)
	} else {
		event.Changes = w.emit(event)
	}
	return event.WorkspaceChangedEvent, nil
}

func (e *changeSet) entity(id string, version int) {
	addID(&e.EntityIDs, id)
	if version > 0 {
		e.Versions[id] = version
	}
}

func (e *changeSet) project(id string) { addID(&e.ProjectIDs, id) }

func (e *changeSet) scope(id *string) {
	if id != nil {
		e.project(*id)
	}
}

func (e *changeSet) document(d model.Document) {
	e.project(d.ProjectID)
	addID(&e.DocumentIDs, d.ID)
	e.entity(d.ID, d.Version)
	if e.docs == nil {
		e.docs = map[string]model.Document{}
	}
	e.docs[d.ID] = d
}

func (e *changeSet) parsedFile(id string, f vault.File) {
	if e.parsedFiles == nil {
		e.parsedFiles = map[string]*vault.File{}
	}
	cp := f
	e.parsedFiles[id] = &cp
}

func (e *changeSet) folder(f model.Folder) {
	e.project(f.ProjectID)
	e.entity(f.ID, f.Version)
}

func (e *changeSet) descendants(ctx context.Context, tx *store.Store, project string, root *string) error {
	folders, documents, err := tx.DescendantIDs(ctx, project, root)
	if err != nil {
		return err
	}
	for _, id := range folders {
		e.entity(id, 0)
	}
	for _, id := range documents {
		addID(&e.DocumentIDs, id)
		e.entity(id, 0)
	}
	return nil
}

func (w *Workspace) atomic(ctx context.Context, fn func(*store.Store, *fileChanges) error) error {
	return w.atomicSync(ctx, nil, fn)
}

func (w *Workspace) atomicSync(ctx context.Context, syncedSnapshot *bool, fn func(*store.Store, *fileChanges) error) error {
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	var files *fileChanges
	if w.opened != "" {
		files = newFileChanges()
		defer files.close()
	} else if paths, err := readVaultSetting[[]string](ctx, w.store, openVaultsKey); err == nil && len(paths) > 0 {
		files = newFileChanges()
		defer files.close()
	}
	err := w.store.Atomic(ctx, func(tx *store.Store) error { return fn(tx, files) })
	if files == nil {
		return err
	}
	if err != nil {
		return files.rollback(err)
	}
	files.commit()
	for root := range files.disks {
		w.invalidateFolderCardCache(root)
	}
	if len(files.pendingFolders) > 0 && w.pendingFolders == nil {
		w.pendingFolders = make(map[string]bool)
	}
	for _, id := range files.pendingFolders {
		w.pendingFolders[id] = true
	}
	for _, id := range files.populatedFolders {
		delete(w.pendingFolders, id)
	}
	if syncedSnapshot != nil && w.applyWrittenToSnapshot(files) {
		w.changes.Add(1)
		w.snapshot.changes = w.changes.Load()
		*syncedSnapshot = true
	}
	return nil
}

// applyWrittenToSnapshot updates w.snapshot in-place when files only wrote
// documents in the active vault and w.snapshot was already current. Returns
// true when WatchVault does not need to re-read Edzet's own writes.
// The caller holds w.vaultMu.
func (w *Workspace) applyWrittenToSnapshot(files *fileChanges) bool {
	if w.snapshot == nil || w.snapshot.path != w.opened || w.snapshot.project != w.activeProject {
		return false
	}
	if w.snapshot.changes != w.changes.Load() || !files.onlyDocWrites || len(files.written) == 0 {
		return false
	}
	// Verify every written file lives in the active vault and its parent dir is tracked.
	for _, wr := range files.written {
		if wr.root != w.snapshot.path {
			return false
		}
		dir := filepath.ToSlash(filepath.Dir(wr.path))
		if w.snapshot.files[dir] == nil {
			return false
		}
		if wr.oldPath != "" && wr.oldPath != wr.path {
			oldDir := filepath.ToSlash(filepath.Dir(wr.oldPath))
			if w.snapshot.files[oldDir] == nil {
				return false
			}
		}
	}
	for _, wr := range files.written {
		info, err := os.Lstat(filepath.Join(wr.root, filepath.FromSlash(wr.path)))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
		if wr.oldPath != "" && wr.oldPath != wr.path {
			delete(w.snapshot.files, wr.oldPath)
			oldDir := filepath.ToSlash(filepath.Dir(wr.oldPath))
			if dirInfo, err := os.Lstat(filepath.Join(wr.root, filepath.FromSlash(oldDir))); err == nil {
				st := w.snapshot.files[oldDir]
				st.meta.ModTime = dirInfo.ModTime().UnixNano()
				st.selfWritten = true
			} else {
				return false
			}
		}
		w.snapshot.files[wr.path] = &fileState{
			meta: vault.Meta{
				Path:    wr.path,
				Key:     wr.key,
				Size:    info.Size(),
				ModTime: info.ModTime().UnixNano(),
			},
			known:       true,
			hash:        wr.hash,
			css:         wr.hasCSS,
			layout:      wr.hasLayout,
			direction:   wr.direction,
			selfWritten: true,
		}
		dir := filepath.ToSlash(filepath.Dir(wr.path))
		if dirInfo, err := os.Lstat(filepath.Join(wr.root, filepath.FromSlash(dir))); err == nil {
			st := w.snapshot.files[dir]
			st.meta.ModTime = dirInfo.ModTime().UnixNano()
			st.selfWritten = true
		} else {
			return false
		}
	}
	return true
}
