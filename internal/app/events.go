package app

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"

	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/store"
	"edzet/internal/updater"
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
}

type EventBus interface {
	Publish(WorkspaceChangedEvent)
}

type EventPublisher func(WorkspaceChangedEvent)

func (p EventPublisher) Publish(event WorkspaceChangedEvent) { p(event) }

type Workspace struct {
	store             *store.Store
	events            EventBus
	pending           *changeSet
	vaultMu           sync.Mutex
	browserMu         sync.Mutex
	browserDocumentID string
	opened            string
	activeProject     string
	pendingFolders    map[string]bool
	files             *fileChanges
	// htmlDesign reports whether the HTML Design plugin is on. See design.go.
	htmlDesign func() bool
	// onVaultChange notifies listeners (such as plugins.Manager) when the active vault changes.
	onVaultChange func(vaultRoot string)
	// pluginKinds and pluginTemplates supply read-only plugin-bundled contributions.
	pluginKinds     func() []plugins.DocumentKindSpec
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
}

func NewWorkspace(s *store.Store, events EventBus) *Workspace {
	return &Workspace{store: s, events: events, history: newHistoryState()}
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
	if err := w.atomic(ctx, func(tx *store.Store, files *fileChanges) error {
		if err := fn(tx, &event); err != nil || files == nil {
			return err
		}
		return vaultFailure(files.sync(ctx, tx, w.activeProject, &event))
	}); err != nil {
		return WorkspaceChangedEvent{}, err
	}
	event.Changes = w.emit(event)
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
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	var files *fileChanges
	if w.opened != "" {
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
	if len(files.pendingFolders) > 0 && w.pendingFolders == nil {
		w.pendingFolders = make(map[string]bool)
	}
	for _, id := range files.pendingFolders {
		w.pendingFolders[id] = true
	}
	for _, id := range files.populatedFolders {
		delete(w.pendingFolders, id)
	}
	return nil
}
