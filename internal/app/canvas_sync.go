package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"edzet/internal/canvas"
	"edzet/internal/model"
	"edzet/internal/store"
)

const (
	// CanvasFlushErrorOperation is the WorkspaceChangedEvent.Operation emitted
	// when a background canvas disk/SQLite flush fails so the UI never falsely
	// displays "Saved" while persistence is failing.
	CanvasFlushErrorOperation = "canvas_flush_error"

	defaultCanvasFlushDebounce = 450 * time.Millisecond
	defaultCanvasFlushMaxWait  = 2500 * time.Millisecond
	canvasFlushRetryDelay      = 1 * time.Second
	canvasFlushTimeout         = 15 * time.Second
	canvasSyncSizeCheckBytes   = 4 << 20
)

// canvasSyncManager provides an authoritative, thread-safe in-memory write
// buffer and coalesced background persistence layer for active canvas boards.
//
// Lock ordering (strictly acyclic):
//
//	entry.flushMu -> Workspace.vaultMu -> canvasSyncManager.mu -> entry.mu
//
// SaveCanvas only acquires canvasSyncManager.mu -> entry.mu, so rapid moves
// never wait on disk I/O, SQLite write locks, or an in-flight background flush.
type canvasSyncManager struct {
	mu         sync.Mutex
	entries    map[string]*hotCanvasEntry
	offsets    map[string]int64 // docID -> non-negative (effectiveVersion - dbVersion)
	debounce   time.Duration
	maxWait    time.Duration
	closed     bool
	flushCount atomic.Int64
	wg         sync.WaitGroup
}

type hotCanvasEntry struct {
	flushMu sync.Mutex

	mu               sync.Mutex
	id               string
	projectID        string
	folderID         *string
	title            string
	direction        model.DocumentDirection
	position         int
	scene            canvas.Scene
	preservedBase    canvas.Scene
	version          int64
	diskVersion      int64
	updatedAt        string
	dirty            bool
	flushing         bool
	closed           bool
	externalConflict bool
	firstDirtyAt     time.Time
	timer            *time.Timer
	gen              uint64
	lastFlushErr     error
	cachedBody       string
	cachedBodyGen    uint64
	opDone           chan struct{}
}

func newCanvasSyncManager() *canvasSyncManager {
	return &canvasSyncManager{
		entries:  make(map[string]*hotCanvasEntry),
		offsets:  make(map[string]int64),
		debounce: defaultCanvasFlushDebounce,
		maxWait:  defaultCanvasFlushMaxWait,
	}
}

func (w *Workspace) getCanvasSync() *canvasSyncManager {
	if w == nil || w.pending != nil {
		return nil
	}
	return w.canvasSync
}

func cloneOptionalString(src *string) *string {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

func (cs *canvasSyncManager) setTimings(debounce, maxWait time.Duration) {
	cs.mu.Lock()
	if debounce > 0 {
		cs.debounce = debounce
	}
	if maxWait > 0 {
		cs.maxWait = maxWait
	}
	cs.mu.Unlock()
}

func (cs *canvasSyncManager) get(id string) *hotCanvasEntry {
	cs.mu.Lock()
	entry := cs.entries[id]
	cs.mu.Unlock()
	return entry
}

func (cs *canvasSyncManager) hasState(id string) bool {
	if cs == nil || id == "" {
		return false
	}
	cs.mu.Lock()
	_, hasEntry := cs.entries[id]
	offset := cs.offsets[id]
	cs.mu.Unlock()
	return hasEntry || offset > 0
}

func (cs *canvasSyncManager) hasDirty() bool {
	if cs == nil {
		return false
	}
	cs.mu.Lock()
	entries := make([]*hotCanvasEntry, 0, len(cs.entries))
	for _, entry := range cs.entries {
		entries = append(entries, entry)
	}
	cs.mu.Unlock()
	for _, entry := range entries {
		entry.mu.Lock()
		dirty := entry.dirty
		entry.mu.Unlock()
		if dirty {
			return true
		}
	}
	return false
}

func (cs *canvasSyncManager) offsetFor(id string) int64 {
	if cs == nil || id == "" {
		return 0
	}
	cs.mu.Lock()
	offset := cs.offsets[id]
	cs.mu.Unlock()
	return offset
}

func (cs *canvasSyncManager) effectiveVersionForDB(id string, dbVersion int64) int64 {
	return dbVersion + cs.offsetFor(id)
}

func (cs *canvasSyncManager) translateExpectedDBVersion(id string, expected int) int {
	offset := cs.offsetFor(id)
	if offset == 0 {
		return expected
	}
	return expected - int(offset)
}

func (cs *canvasSyncManager) isClosed() bool {
	cs.mu.Lock()
	closed := cs.closed
	cs.mu.Unlock()
	return closed
}

func (cs *canvasSyncManager) flushConfig() (closed bool, debounce, maxWait time.Duration) {
	cs.mu.Lock()
	closed = cs.closed
	debounce = cs.debounce
	maxWait = cs.maxWait
	cs.mu.Unlock()
	return closed, debounce, maxWait
}

// seedEntry installs or refreshes a hot entry from a cold SQLite read.
// If another goroutine already created and dirtied an entry for id, the live
// entry is preserved untouched.
func (cs *canvasSyncManager) seedEntry(doc model.Document, scene canvas.Scene) (*hotCanvasEntry, bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	offset := cs.offsets[doc.ID]
	effVersion := int64(doc.Version) + offset
	if existing := cs.entries[doc.ID]; existing != nil {
		existing.mu.Lock()
		if existing.dirty && !existing.externalConflict {
			existing.mu.Unlock()
			return existing, false
		}
		if existing.externalConflict && effVersion <= existing.version {
			effVersion = existing.version + 1
			cs.offsets[doc.ID] = effVersion - int64(doc.Version)
		}
		cloned := scene.Clone()
		existing.projectID = doc.ProjectID
		existing.folderID = cloneOptionalString(doc.FolderID)
		existing.title = doc.Title
		existing.direction = doc.Direction
		existing.position = doc.Position
		existing.scene = cloned
		existing.preservedBase = cloned
		existing.version = effVersion
		existing.diskVersion = int64(doc.Version)
		existing.updatedAt = doc.UpdatedAt
		existing.dirty = false
		existing.externalConflict = false
		existing.firstDirtyAt = time.Time{}
		existing.lastFlushErr = nil
		existing.gen++
		existing.cachedBody = doc.Body
		existing.cachedBodyGen = existing.gen
		existing.mu.Unlock()
		return existing, true
	}
	cloned := scene.Clone()
	entry := &hotCanvasEntry{
		id:            doc.ID,
		projectID:     doc.ProjectID,
		folderID:      cloneOptionalString(doc.FolderID),
		title:         doc.Title,
		direction:     doc.Direction,
		position:      doc.Position,
		scene:         cloned,
		preservedBase: cloned,
		version:       effVersion,
		diskVersion:   int64(doc.Version),
		updatedAt:     doc.UpdatedAt,
		closed:        cs.closed,
		gen:           1,
		cachedBody:    doc.Body,
		cachedBodyGen: 1,
	}
	cs.entries[doc.ID] = entry
	return entry, true
}

func (e *hotCanvasEntry) stopTimerLocked() {
	if e.timer != nil {
		e.timer.Stop()
		e.timer = nil
	}
}

func flushErrMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// CanvasFlushError returns the most recent unrecovered background disk/SQLite
// flush error for canvas id, or nil if the canvas is clean or flushed cleanly.
func (w *Workspace) CanvasFlushError(id string) error {
	cs := w.getCanvasSync()
	if cs == nil || strings.TrimSpace(id) == "" {
		return nil
	}
	entry := cs.get(id)
	if entry == nil {
		return nil
	}
	entry.mu.Lock()
	err := entry.lastFlushErr
	entry.mu.Unlock()
	return err
}

func (e *hotCanvasEntry) snapshotDocumentLocked() CanvasDocument {
	return CanvasDocument{
		ID:         e.id,
		ProjectID:  e.projectID,
		FolderID:   cloneOptionalString(e.folderID),
		Title:      e.title,
		Version:    e.version,
		UpdatedAt:  e.updatedAt,
		Scene:      e.scene.Clone(),
		FlushError: flushErrMessage(e.lastFlushErr),
	}
}

func estimateRawMapBytes(m map[string]json.RawMessage) int {
	total := 0
	for k, v := range m {
		total += len(k) + len(v) + 6
	}
	return total
}

// estimateCanvasSceneBytes returns a fast lower-bound byte estimate to decide
// whether SaveCanvas needs a synchronous Serialize check for MaxCanvasBytes.
func estimateCanvasSceneBytes(scene canvas.Scene) int {
	est := 64 + estimateRawMapBytes(scene.Extra) + estimateRawMapBytes(scene.Meta.Extra) + len(scene.Objects)*128
	for _, obj := range scene.Objects {
		est += len(obj.Text) + len(obj.Label) + len(obj.Title) + len(obj.URL) + len(obj.Asset) + len(obj.Description)
		est += len(obj.Background) + len(obj.DocID) + len(obj.FrameID)
		est += len(obj.Points) * 24
		est += estimateRawMapBytes(obj.Extra)
		if obj.Style != nil {
			est += estimateRawMapBytes(obj.Style.Extra)
		}
		if obj.From != nil {
			est += estimateRawMapBytes(obj.From.Extra)
		}
		if obj.To != nil {
			est += estimateRawMapBytes(obj.To.Extra)
		}
		if obj.Target != nil {
			est += len(obj.Target.Excerpt) + len(obj.Target.SnapshotAsset) + len(obj.Target.FaviconURL) +
				len(obj.Target.Selector) + len(obj.Target.ElementLabel) + estimateRawMapBytes(obj.Target.Extra)
		}
	}
	return est
}

func (w *Workspace) emitCanvasFlushError(projectID, docID string, version int64, err error) {
	if w == nil || w.events == nil || err == nil || strings.TrimSpace(docID) == "" {
		return
	}
	if cs := w.getCanvasSync(); cs != nil && cs.isClosed() {
		return
	}
	ev := WorkspaceChangedEvent{
		Operation:   CanvasFlushErrorOperation,
		ProjectIDs:  []string{},
		DocumentIDs: []string{docID},
		EntityIDs:   []string{docID},
		Versions:    map[string]int{docID: int(version)},
		Error:       err.Error(),
	}
	if strings.TrimSpace(projectID) != "" {
		ev.ProjectIDs = []string{projectID}
	}
	w.events.Publish(ev)
}

// scheduleCanvasFlushLocked arms or resets the coalesced flush timer for entry.
// Caller holds entry.mu; this helper never acquires cs.mu so the strict acyclic
// lock order (entry.flushMu -> Workspace.vaultMu -> cs.mu -> entry.mu) holds.
func (w *Workspace) scheduleCanvasFlushLocked(entry *hotCanvasEntry, debounce, maxWait, overrideDelay time.Duration) {
	if entry.closed {
		return
	}

	delay := overrideDelay
	if delay <= 0 {
		delay = debounce
		if !entry.firstDirtyAt.IsZero() && maxWait > 0 {
			elapsed := time.Since(entry.firstDirtyAt)
			if elapsed >= maxWait {
				if entry.timer != nil {
					return
				}
				delay = time.Millisecond
			} else if remaining := maxWait - elapsed; remaining < delay {
				delay = remaining
			}
		}
	}

	id := entry.id
	if entry.timer != nil {
		entry.timer.Stop()
	}
	entry.timer = time.AfterFunc(delay, func() {
		w.backgroundFlushCanvas(id)
	})
}

func (w *Workspace) backgroundFlushCanvas(id string) {
	cs := w.getCanvasSync()
	if cs == nil {
		return
	}
	cs.mu.Lock()
	if cs.closed {
		cs.mu.Unlock()
		return
	}
	entry := cs.entries[id]
	if entry == nil {
		cs.mu.Unlock()
		return
	}
	cs.wg.Add(1)
	cs.mu.Unlock()
	defer cs.wg.Done()

	ctx, cancel := context.WithTimeout(context.Background(), canvasFlushTimeout)
	defer cancel()
	_ = w.flushCanvasEntry(ctx, entry, false, true)
}

func isStoreClosedErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "database is closed") || errors.Is(err, context.Canceled)
}

// flushCanvasEntry persists the latest coalesced in-memory scene for entry to
// SQLite and the vault file in a single write. When drainAll is true, it loops
// until no newer in-memory edits remain dirty. When rearmOnErr is true,
// transient persistence failures re-arm the background retry timer.
func (w *Workspace) flushCanvasEntry(ctx context.Context, entry *hotCanvasEntry, drainAll, rearmOnErr bool) error {
	cs := w.getCanvasSync()
	if cs == nil || entry == nil {
		return nil
	}

	entry.flushMu.Lock()
	defer entry.flushMu.Unlock()

	for {
		entry.mu.Lock()
		entry.stopTimerLocked()
		if entry.externalConflict {
			entry.mu.Unlock()
			return &model.Error{Code: model.ErrConflict, Message: "the canvas changed since it was opened"}
		}
		if !entry.dirty {
			entry.firstDirtyAt = time.Time{}
			entry.lastFlushErr = nil
			entry.mu.Unlock()
			return nil
		}
		snapScene := entry.scene
		projectID := entry.projectID
		targetVersion := entry.version
		expectedDBVersion := entry.diskVersion
		updatedAt := entry.updatedAt
		snapGen := entry.gen
		cachedBody := ""
		if entry.cachedBodyGen == snapGen && entry.cachedBody != "" {
			cachedBody = entry.cachedBody
		}
		entry.flushing = true
		entry.mu.Unlock()

		stored := cachedBody
		if stored == "" {
			var err error
			stored, err = canvas.Serialize(snapScene)
			if err != nil {
				entry.mu.Lock()
				entry.flushing = false
				entry.lastFlushErr = err
				entry.mu.Unlock()
				w.emitCanvasFlushError(projectID, entry.id, targetVersion, err)
				return invalid("%s", err)
			}
		}

		updated, event, syncedSnapshot, err := w.persistCanvasBody(ctx, entry.id, stored, int(expectedDBVersion), updatedAt, int(targetVersion))
		if err != nil {
			closed, debounce, maxWait := cs.flushConfig()
			entry.mu.Lock()
			entry.flushing = false
			entry.lastFlushErr = err
			if errors.Is(err, model.ErrConflict) {
				entry.externalConflict = true
				entry.firstDirtyAt = time.Time{}
			} else if errors.Is(err, model.ErrNotFound) || isStoreClosedErr(err) {
				entry.firstDirtyAt = time.Time{}
			} else if entry.dirty && rearmOnErr && !closed && !entry.closed {
				w.scheduleCanvasFlushLocked(entry, debounce, maxWait, canvasFlushRetryDelay)
			}
			entry.mu.Unlock()
			w.emitCanvasFlushError(projectID, entry.id, targetVersion, err)
			return err
		}

		cs.flushCount.Add(1)

		var moreDirty bool
		cs.mu.Lock()
		entry.mu.Lock()
		newDBVer := int64(updated.Version)
		newOffset := targetVersion - newDBVer
		if newOffset < 0 {
			newOffset = 0
		}
		cs.offsets[entry.id] = newOffset
		entry.diskVersion = newDBVer
		entry.title = updated.Title
		entry.folderID = cloneOptionalString(updated.FolderID)
		entry.direction = updated.Direction
		entry.position = updated.Position
		entry.flushing = false
		entry.lastFlushErr = nil
		if entry.cachedBodyGen < snapGen {
			entry.cachedBody = stored
			entry.cachedBodyGen = snapGen
		}
		if entry.gen == snapGen {
			entry.dirty = false
			entry.firstDirtyAt = time.Time{}
			moreDirty = false
		} else {
			entry.firstDirtyAt = time.Now()
			moreDirty = true
			if !drainAll && !cs.closed && entry.dirty && !entry.externalConflict {
				w.scheduleCanvasFlushLocked(entry, cs.debounce, cs.maxWait, 0)
			}
		}
		entry.mu.Unlock()
		cs.mu.Unlock()

		if syncedSnapshot {
			w.publish(event)
		} else {
			w.emit(event)
		}

		if !moreDirty || !drainAll {
			return nil
		}
	}
}

// persistCanvasBody writes a serialized canvas body to SQLite and the vault
// file using the same prepared atomic write path as UpdateDocument, while
// annotating the published WorkspaceChangedEvent with effectiveVersion.
func (w *Workspace) persistCanvasBody(
	ctx context.Context,
	id string,
	storedBody string,
	expectedDBVersion int,
	updatedAt string,
	effectiveVersion int,
) (model.Document, changeSet, bool, error) {
	event := change("update_document")
	var result model.Document
	var plan autoSnapshotPlan
	var syncedSnapshot bool

	if updatedAt == "" {
		updatedAt = store.NowTimestamp()
	}

	err := func() error {
		w.vaultMu.Lock()
		defer w.vaultMu.Unlock()

		current, err := w.store.GetDocument(ctx, id)
		if err != nil {
			return err
		}
		if current.Kind != model.DocumentCanvas {
			return notCanvas()
		}
		if current.Version != expectedDBVersion {
			return &model.Error{Code: model.ErrConflict, Message: fmt.Sprintf("expected version %d, found %d", expectedDBVersion, current.Version)}
		}

		item := current
		item.Body = storedBody
		next := effectiveUpdatedDocument(current, item)
		next.UpdatedAt = updatedAt
		next.Version = current.Version + 1

		var files *fileChanges
		if w.opened != "" {
			files = newFileChanges()
			defer files.close()
		} else if paths, err := readVaultSetting[[]string](ctx, w.store, openVaultsKey); err == nil && len(paths) > 0 {
			files = newFileChanges()
			defer files.close()
		}

		var prepared *preparedDocumentWrite
		if files != nil {
			prepared, err = files.prepareDocumentWrite(ctx, w.store, next, current)
			if err != nil {
				return vaultFailure(err)
			}
			defer prepared.abort()
		}

		txErr := w.store.Atomic(ctx, func(tx *store.Store) error {
			verInfo, err := tx.GetDocumentVersion(ctx, id)
			if err != nil {
				return err
			}
			if verInfo.Version != current.Version {
				if verInfo.Version != expectedDBVersion {
					return &model.Error{Code: model.ErrConflict, Message: fmt.Sprintf("expected version %d, found %d", expectedDBVersion, verInfo.Version)}
				}
				prepared.abort()
				prepared = nil
				current, err = tx.GetDocument(ctx, id)
				if err != nil {
					return err
				}
				item = current
				item.Body = storedBody
				next = effectiveUpdatedDocument(current, item)
				next.UpdatedAt = updatedAt
				next.Version = current.Version + 1
			}
			plan, err = w.beforeDocumentMutation(ctx, tx, &event, current, next, false)
			if err != nil {
				return err
			}
			result, err = tx.UpdateDocumentFrom(ctx, current, item, expectedDBVersion, updatedAt)
			if err != nil {
				return err
			}
			if err := w.afterDocumentMutation(ctx, tx, &event, result, plan); err != nil {
				return err
			}
			publishedDoc := result
			if effectiveVersion > publishedDoc.Version {
				publishedDoc.Version = effectiveVersion
			}
			event.document(publishedDoc)
			if files == nil {
				return nil
			}
			if prepared != nil {
				prepared.doc = result
				return vaultFailure(files.publishPreparedDocument(ctx, tx, w.activeProject, prepared, &event))
			}
			return vaultFailure(files.sync(ctx, tx, w.activeProject, &event))
		})
		if txErr != nil {
			plan.rollback()
			if files != nil {
				return files.rollback(txErr)
			}
			return txErr
		}
		if files != nil {
			files.commit()
			for root := range files.disks {
				w.invalidateFolderCardCache(root)
			}
			if len(files.pendingFolders) > 0 && w.pendingFolders == nil {
				w.pendingFolders = make(map[string]bool)
			}
			for _, fid := range files.pendingFolders {
				w.pendingFolders[fid] = true
			}
			for _, fid := range files.populatedFolders {
				delete(w.pendingFolders, fid)
			}
			if w.applyWrittenToSnapshot(files) {
				w.changes.Add(1)
				w.snapshot.changes = w.changes.Load()
				syncedSnapshot = true
			}
		}
		return nil
	}()
	if err != nil {
		return model.Document{}, changeSet{}, false, err
	}
	return result, event, syncedSnapshot, nil
}

// FlushCanvas flushes any pending in-memory edits for a single canvas board
// immediately to SQLite and disk.
func (w *Workspace) FlushCanvas(ctx context.Context, id string) error {
	cs := w.getCanvasSync()
	if cs == nil || strings.TrimSpace(id) == "" {
		return nil
	}
	entry := cs.get(id)
	if entry == nil {
		return nil
	}
	return w.flushCanvasEntry(ctx, entry, true, true)
}

// FlushCanvasSaved flushes any pending in-memory edits for canvas id
// immediately to SQLite and disk, clearing any recovered FlushError and
// returning the authoritative saved version metadata (or the exact persistence
// error on failure).
func (w *Workspace) FlushCanvasSaved(ctx context.Context, id string) (CanvasSaved, error) {
	if strings.TrimSpace(id) == "" {
		return CanvasSaved{}, invalid("canvas id is required")
	}
	cs := w.getCanvasSync()
	if cs != nil {
		if entry := cs.get(id); entry != nil {
			if err := w.flushCanvasEntry(ctx, entry, true, true); err != nil {
				return CanvasSaved{}, err
			}
			entry.mu.Lock()
			saved := CanvasSaved{
				ID:         entry.id,
				Version:    entry.version,
				UpdatedAt:  entry.updatedAt,
				FlushError: flushErrMessage(entry.lastFlushErr),
			}
			entry.mu.Unlock()
			return saved, nil
		}
	}
	doc, err := w.canvasDoc(ctx, id)
	if err != nil {
		return CanvasSaved{}, err
	}
	return CanvasSaved{
		ID:        doc.ID,
		Version:   int64(doc.Version),
		UpdatedAt: doc.UpdatedAt,
	}, nil
}

// FlushAllCanvases flushes every dirty in-memory canvas board to SQLite and disk.
func (w *Workspace) FlushAllCanvases(ctx context.Context) error {
	return w.flushAllCanvases(ctx, true)
}

func (w *Workspace) flushAllCanvases(ctx context.Context, rearmOnErr bool) error {
	cs := w.getCanvasSync()
	if cs == nil {
		return nil
	}
	cs.mu.Lock()
	entries := make([]*hotCanvasEntry, 0, len(cs.entries))
	for _, entry := range cs.entries {
		entries = append(entries, entry)
	}
	cs.mu.Unlock()

	var errs []error
	for _, entry := range entries {
		entry.mu.Lock()
		dirty := entry.dirty
		entry.mu.Unlock()
		if !dirty {
			continue
		}
		if err := w.flushCanvasEntry(ctx, entry, true, rearmOnErr); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// CloseCanvasSync flushes all dirty canvases, stops background timers, and waits
// for any in-flight background flush goroutines to exit cleanly before shutdown.
func (w *Workspace) CloseCanvasSync(ctx context.Context) error {
	cs := w.getCanvasSync()
	if cs == nil {
		return nil
	}
	flushErr := w.flushAllCanvases(ctx, false)
	cs.mu.Lock()
	cs.closed = true
	for _, entry := range cs.entries {
		entry.mu.Lock()
		entry.closed = true
		entry.stopTimerLocked()
		entry.mu.Unlock()
	}
	cs.mu.Unlock()
	cs.wg.Wait()
	return flushErr
}

// canvasSyncReset drops cached hot canvas entries (typically when switching or
// closing a vault after flushing).
func (w *Workspace) canvasSyncReset() {
	cs := w.getCanvasSync()
	if cs == nil {
		return
	}
	cs.mu.Lock()
	for id, entry := range cs.entries {
		entry.mu.Lock()
		entry.stopTimerLocked()
		entry.mu.Unlock()
		delete(cs.entries, id)
	}
	clear(cs.offsets)
	cs.mu.Unlock()
}

// canvasSyncAfterExternalWrite updates hot cache metadata and returns the
// authoritative effective version after an external Workspace mutation
// (UpdateDocument, MoveDocument, RestoreRevision).
func (w *Workspace) canvasSyncAfterExternalWrite(doc model.Document, bodyChanged bool) int {
	cs := w.getCanvasSync()
	if cs == nil {
		return doc.Version
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	offset := cs.offsets[doc.ID]
	entry := cs.entries[doc.ID]
	effVersion := int64(doc.Version) + offset
	if entry != nil {
		entry.mu.Lock()
		if effVersion <= entry.version {
			effVersion = entry.version + 1
			cs.offsets[doc.ID] = effVersion - int64(doc.Version)
		}
		if bodyChanged {
			entry.stopTimerLocked()
			entry.mu.Unlock()
			delete(cs.entries, doc.ID)
			return int(effVersion)
		}
		entry.diskVersion = int64(doc.Version)
		entry.version = effVersion
		entry.title = doc.Title
		entry.folderID = cloneOptionalString(doc.FolderID)
		entry.direction = doc.Direction
		entry.position = doc.Position
		entry.updatedAt = doc.UpdatedAt
		entry.externalConflict = false
		entry.mu.Unlock()
	}
	return int(effVersion)
}

// canvasSyncAfterDelete removes a deleted canvas from the hot cache and returns
// its adjusted event version.
func (w *Workspace) canvasSyncAfterDelete(id string, rawVersion int) int {
	cs := w.getCanvasSync()
	if cs == nil {
		return rawVersion
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	offset := cs.offsets[id]
	if entry := cs.entries[id]; entry != nil {
		entry.mu.Lock()
		entry.stopTimerLocked()
		entry.mu.Unlock()
		delete(cs.entries, id)
	}
	delete(cs.offsets, id)
	if rawVersion > 0 {
		return rawVersion + int(offset)
	}
	return rawVersion
}

// reconcileCanvasSyncAfterVaultResync reconciles hot canvas cache entries with
// external disk changes imported by resyncVault and adjusts event.Versions so
// clients always observe strictly monotonic effective versions.
func (w *Workspace) reconcileCanvasSyncAfterVaultResync(event *changeSet) {
	cs := w.getCanvasSync()
	if cs == nil || event == nil || len(event.DocumentIDs) == 0 {
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, id := range event.DocumentIDs {
		entry := cs.entries[id]
		offset := cs.offsets[id]
		if entry == nil && offset == 0 {
			continue
		}
		doc, hasDoc := event.docs[id]
		if !hasDoc {
			// Deleted or hidden on disk.
			if entry != nil {
				entry.mu.Lock()
				entry.stopTimerLocked()
				entry.mu.Unlock()
				delete(cs.entries, id)
			}
			delete(cs.offsets, id)
			continue
		}
		effVersion := int64(doc.Version) + offset
		if entry != nil {
			entry.mu.Lock()
			if int64(doc.Version) == entry.diskVersion && !entry.dirty {
				entry.mu.Unlock()
				continue
			}
			if effVersion <= entry.version {
				effVersion = entry.version + 1
				cs.offsets[id] = effVersion - int64(doc.Version)
			}
			if entry.dirty {
				// Disk changed externally while we have unsaved in-memory edits:
				// stop auto-flush so we never clobber the external edit and flag conflict.
				entry.stopTimerLocked()
				entry.externalConflict = true
				entry.mu.Unlock()
			} else {
				entry.stopTimerLocked()
				entry.mu.Unlock()
				delete(cs.entries, id)
			}
		}
		doc.Version = int(effVersion)
		event.docs[id] = doc
		event.Versions[id] = int(effVersion)
	}
}

// overlayCanvasDoc overlays authoritative in-memory version, timestamp, and
// (when includeBody is true and dirty) serialized canvas body onto doc.
func (w *Workspace) overlayCanvasDoc(doc *model.Document, includeBody bool) {
	cs := w.getCanvasSync()
	if cs == nil || doc == nil || doc.Kind != model.DocumentCanvas {
		return
	}
	cs.mu.Lock()
	entry := cs.entries[doc.ID]
	offset := cs.offsets[doc.ID]
	cs.mu.Unlock()

	if entry == nil {
		if offset > 0 {
			doc.Version += int(offset)
		}
		return
	}

	entry.mu.Lock()
	if entry.dirty && !entry.externalConflict {
		doc.Version = int(entry.version)
		doc.UpdatedAt = entry.updatedAt
		if includeBody {
			if entry.cachedBodyGen == entry.gen && entry.cachedBody != "" {
				doc.Body = entry.cachedBody
				entry.mu.Unlock()
				return
			}
			snap := entry.scene
			snapGen := entry.gen
			entry.mu.Unlock()
			if serialized, err := canvas.Serialize(snap); err == nil {
				doc.Body = serialized
				entry.mu.Lock()
				if entry.gen == snapGen {
					entry.cachedBody = serialized
					entry.cachedBodyGen = snapGen
				}
				entry.mu.Unlock()
			}
			return
		}
		entry.mu.Unlock()
		return
	}
	if int64(doc.Version) == entry.diskVersion {
		doc.Version = int(entry.version)
		if entry.updatedAt != "" {
			doc.UpdatedAt = entry.updatedAt
		}
	} else if offset > 0 {
		doc.Version += int(offset)
	}
	entry.mu.Unlock()
}

func (w *Workspace) overlayCanvasDocs(docs []model.Document, includeBody bool) {
	cs := w.getCanvasSync()
	if cs == nil || len(docs) == 0 {
		return
	}
	cs.mu.Lock()
	empty := len(cs.entries) == 0 && len(cs.offsets) == 0
	cs.mu.Unlock()
	if empty {
		return
	}
	for i := range docs {
		if docs[i].Kind == model.DocumentCanvas {
			w.overlayCanvasDoc(&docs[i], includeBody)
		}
	}
}

func (w *Workspace) overlayCanvasVersionInfo(info *store.DocumentVersionInfo) {
	cs := w.getCanvasSync()
	if cs == nil || info == nil || info.Kind != model.DocumentCanvas {
		return
	}
	cs.mu.Lock()
	entry := cs.entries[info.ID]
	offset := cs.offsets[info.ID]
	cs.mu.Unlock()

	if entry == nil {
		if offset > 0 {
			info.Version += int(offset)
		}
		return
	}

	entry.mu.Lock()
	if entry.dirty && !entry.externalConflict {
		info.Version = int(entry.version)
		info.UpdatedAt = entry.updatedAt
	} else if int64(info.Version) == entry.diskVersion {
		info.Version = int(entry.version)
		if entry.updatedAt != "" {
			info.UpdatedAt = entry.updatedAt
		}
	} else if offset > 0 {
		info.Version += int(offset)
	}
	entry.mu.Unlock()
}
