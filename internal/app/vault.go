package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"edzet/internal/design"
	"edzet/internal/legacy"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/store"
	"edzet/internal/vault"
	"github.com/google/uuid"
)

const (
	vaultPathKey     model.SettingKey = "vaultPath"
	recentVaultsKey  model.SettingKey = "recentVaults"
	openVaultsKey    model.SettingKey = "openVaults"
	compatibilityDir                  = ".edzet-workspaces"
)

func (w *Workspace) resolveInitVaultPath(ctx context.Context) (string, bool, error) {
	saved, err := readVaultSetting[*string](ctx, w.store, vaultPathKey)
	if err != nil {
		return "", false, err
	}
	path := legacy.Getenv("VAULT_DIR")
	if path == "" && saved != nil {
		// Only a new installation needs a default. An explicit empty path
		// means the user closed the active project.
		path = *saved
		if path == "" {
			return "", false, nil
		}
	}
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false, err
		}
		path = legacy.Directory(filepath.Join(home, "Documents"), "")
	}
	if err := os.MkdirAll(path, 0755); err != nil {
		return "", false, err
	}
	return path, true, nil
}

func (w *Workspace) InitVault(ctx context.Context) error {
	path, ok, err := w.resolveInitVaultPath(ctx)
	if err != nil || !ok {
		return err
	}
	_, err = w.openFolder(ctx, path, true)
	return err
}

// InitVaultFast resolves and activates the vault from SQLite without scanning
// or hashing files on disk, keeping startup off the blocking I/O path.
// It returns needsSync=true whenever an active vault should be reconciled
// asynchronously via SyncVaultBackground, and false when no vault is open.
func (w *Workspace) InitVaultFast(ctx context.Context) (bool, error) {
	path, ok, err := w.resolveInitVaultPath(ctx)
	if err != nil {
		return false, err
	}
	if !ok {
		w.watchRuntime().clearPendingSync()
		return false, nil
	}
	disk, err := vault.Open(path)
	if err != nil {
		return false, vaultFailure(err)
	}
	defer disk.Close()

	var notifyVault string
	var notifyFn func(string)

	w.vaultMu.Lock()
	roots, err := w.store.VaultRoots(ctx)
	if err != nil {
		w.vaultMu.Unlock()
		return false, vaultFailure(err)
	}
	var project model.Project
	var storedRoot string
	for id, candidate := range roots {
		if disk.SameRoot(candidate) {
			project, err = w.store.GetProject(ctx, id)
			if err != nil {
				w.vaultMu.Unlock()
				return false, vaultFailure(err)
			}
			storedRoot = candidate
			break
		}
	}

	pendingMigrate := false
	if project.ID == "" {
		if len(roots) == 0 {
			legacyProjects, err := w.store.ListProjects(ctx)
			if err != nil {
				w.vaultMu.Unlock()
				return false, vaultFailure(err)
			}
			if len(legacyProjects) > 0 {
				// Pre-vault database: expose the primary project from SQLite now
				// and defer file materialization to SyncVaultBackground.
				project = legacyProjects[0]
				pendingMigrate = true
			}
		}
		if !pendingMigrate {
			name := filepath.Base(disk.Path)
			err = w.store.Atomic(ctx, func(tx *store.Store) error {
				var createErr error
				project, createErr = tx.CreateProject(ctx, model.Project{Name: name})
				if createErr != nil {
					return createErr
				}
				if err := tx.SetVaultRoot(ctx, project.ID, disk.Path, false); err != nil {
					return err
				}
				return ensureVaultSettings(ctx, tx, disk)
			})
			if err != nil {
				w.vaultMu.Unlock()
				return false, vaultFailure(err)
			}
		}
	} else {
		if err := w.ensureIndexedVaultSettings(ctx, disk, project.ID, storedRoot); err != nil {
			w.vaultMu.Unlock()
			return false, vaultFailure(err)
		}
	}

	w.pendingFolders = nil
	w.pluginRevisions = nil
	w.opened = disk.Path
	w.activeProject = project.ID
	w.activeSnap.Store(&activeFolderState{Path: disk.Path, Project: project})
	w.setMediaVaultPath(disk.Path)
	w.invalidateFolderCardCache(disk.Path)
	w.snapshot = nil
	notifyVault = disk.Path
	notifyFn = w.onVaultChange
	w.vaultMu.Unlock()

	rt := w.watchRuntime()
	rt.setPendingSync(disk.Path, pendingMigrate)
	rt.notifyWake()

	if notifyFn != nil {
		notifyFn(notifyVault)
	}
	return true, nil
}

// SyncVaultBackground performs full disk scan, SQLite reconciliation, watcher
// snapshot population, and VaultIndex hydration (plus any deferred first-time
// legacy migration) asynchronously after InitVaultFast.
func (w *Workspace) SyncVaultBackground(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	rt := w.watchRuntime()
	rt.syncMu.Lock()
	defer rt.syncMu.Unlock()
	return w.syncVaultBackgroundLocked(ctx, rt)
}

// TriggerVaultSync nudges an immediate safe vault reconciliation (for example,
// when the desktop window regains focus).
func (w *Workspace) TriggerVaultSync(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	rt := w.watchRuntime()
	rt.syncMu.Lock()
	defer rt.syncMu.Unlock()
	if pending, _, _ := rt.pendingState(); pending {
		return w.syncVaultBackgroundLocked(ctx, rt)
	}
	_, err := w.refreshVault(ctx, true)
	rt.notifyWake()
	return err
}

func (w *Workspace) syncVaultBackgroundLocked(ctx context.Context, rt *vaultWatchRuntime) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pending, pendingPath, pendingMigrate := rt.pendingState()
	if pending && pendingMigrate {
		w.vaultMu.Lock()
		stillSame := w.opened == pendingPath
		w.vaultMu.Unlock()
		if !stillSame {
			rt.clearPendingSyncIfPath(pendingPath)
			return nil
		}
		_, err := w.openFolder(ctx, pendingPath, true)
		return err
	}

	w.vaultMu.Lock()
	opened := w.opened
	activeProject := w.activeProject
	hasSnapshot := w.snapshot != nil && w.snapshot.path == opened && w.snapshot.project == activeProject
	changesBefore := w.changes.Load()
	w.vaultMu.Unlock()

	if opened == "" {
		rt.clearPendingSync()
		return nil
	}
	if !pending && hasSnapshot {
		_, err := w.refreshVault(ctx, true)
		return err
	}

	disk, err := vault.Open(opened)
	if err != nil {
		return vaultFailure(err)
	}
	defer disk.Close()
	if disk.Path != opened {
		return invalid("open folder now resolves to a different location")
	}

	// Scan the vault off vaultMu so concurrent reads and mutations stay unblocked.
	scanned, nextSnap, err := scanVaultFull(disk, activeProject, changesBefore)
	if err != nil {
		return vaultFailure(err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	event := change("refresh_vault")
	w.vaultMu.Lock()
	if w.opened != opened || w.activeProject != activeProject {
		w.vaultMu.Unlock()
		return nil
	}
	if w.changes.Load() != changesBefore {
		// A concurrent mutation landed during our unlocked scan; re-scan under
		// vaultMu so we never reconcile stale file bytes over a newer write.
		scanned, nextSnap, _, err = w.scanVault(disk, false)
		if err != nil {
			w.snapshot = nil
			w.vaultMu.Unlock()
			return vaultFailure(err)
		}
	}
	pendingFolders := maps.Clone(w.pendingFolders)
	err = w.store.Atomic(ctx, func(tx *store.Store) error {
		return w.resyncVault(ctx, tx, disk, activeProject, &event, pendingFolders, scanned)
	})
	if err != nil {
		w.snapshot = nil
		w.vaultMu.Unlock()
		return vaultFailure(err)
	}
	nextSnap.project = activeProject
	nextSnap.changes = w.changes.Load()
	w.snapshot = nextSnap
	w.pendingFolders = pendingFolders
	w.invalidateFolderCardCache(opened)
	w.vaultMu.Unlock()

	w.reconcileCanvasSyncAfterVaultResync(&event)

	rt.clearPendingSyncIfPath(opened)
	rt.notifyWake()

	// Hydrate VaultIndex from the already-parsed files (zero extra disk reads)
	// and publish WorkspaceChanged only if anything changed or newly loaded.
	event.Changes = w.syncIndex(&event)
	if len(event.EntityIDs) > 0 && w.events != nil {
		w.events.Publish(event.WorkspaceChangedEvent)
	}
	return nil
}

func ensureVaultSettings(ctx context.Context, tx *store.Store, disk *vault.Disk) error {
	recent, err := readVaultSetting[[]string](ctx, tx, recentVaultsKey)
	if err != nil {
		return err
	}
	recent = slices.DeleteFunc(recent, disk.SameRoot)
	recent = append([]string{disk.Path}, recent...)
	if len(recent) > 10 {
		recent = recent[:10]
	}
	cards, err := readVaultSetting[[]string](ctx, tx, openVaultsKey)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(cards, disk.SameRoot) {
		cards = append(cards, disk.Path)
		if len(cards) > 32 {
			cards = cards[len(cards)-32:]
		}
		if err := writeVaultSetting(ctx, tx, openVaultsKey, cards); err != nil {
			return err
		}
	}
	if err := writeVaultSetting(ctx, tx, vaultPathKey, disk.Path); err != nil {
		return err
	}
	return writeVaultSetting(ctx, tx, recentVaultsKey, recent)
}

func (w *Workspace) ensureIndexedVaultSettings(ctx context.Context, disk *vault.Disk, projectID, storedRoot string) error {
	savedPath, err := readVaultSetting[*string](ctx, w.store, vaultPathKey)
	if err != nil {
		return err
	}
	recent, err := readVaultSetting[[]string](ctx, w.store, recentVaultsKey)
	if err != nil {
		return err
	}
	cards, err := readVaultSetting[[]string](ctx, w.store, openVaultsKey)
	if err != nil {
		return err
	}
	needsWrite := storedRoot != disk.Path ||
		savedPath == nil || *savedPath != disk.Path ||
		len(recent) == 0 || !disk.SameRoot(recent[0]) ||
		!slices.ContainsFunc(cards, disk.SameRoot)
	if !needsWrite {
		return nil
	}
	return w.store.Atomic(ctx, func(tx *store.Store) error {
		if storedRoot != disk.Path {
			if err := tx.SetVaultRoot(ctx, projectID, disk.Path, false); err != nil {
				return err
			}
		}
		return ensureVaultSettings(ctx, tx, disk)
	})
}

func (w *Workspace) OpenFolder(ctx context.Context, path string) (model.OpenFolder, error) {
	return w.openFolder(ctx, path, false)
}

func (w *Workspace) openFolder(ctx context.Context, path string, migrate bool) (model.OpenFolder, error) {
	if strings.TrimSpace(path) == "" {
		return model.OpenFolder{}, invalid("folder path is required")
	}
	_ = w.FlushAllCanvases(ctx)
	event := change("open_folder")
	publish := false
	usePublishDirect := false
	var notifyVault string
	var notifyFn func(string)
	switchedVault := false
	w.vaultMu.Lock()
	defer func() {
		w.vaultMu.Unlock()
		if publish {
			if switchedVault {
				w.canvasSyncReset()
			} else {
				w.reconcileCanvasSyncAfterVaultResync(&event)
			}
			rt := w.watchRuntime()
			rt.clearPendingSync()
			rt.notifyWake()
			if notifyFn != nil {
				notifyFn(notifyVault)
			}
			if usePublishDirect {
				w.publish(event)
			} else {
				w.emit(event)
			}
		}
	}()

	disk, err := vault.Open(path)
	if err != nil {
		return model.OpenFolder{}, vaultFailure(err)
	}
	defer disk.Close()
	// Pre-scan outside the SQLite write transaction so we read each file once,
	// build the initial watcher snapshot, and pass parsed files into syncIndex.
	scanned, nextSnap, _, err := w.scanVault(disk, false)
	if err != nil {
		return model.OpenFolder{}, vaultFailure(err)
	}
	files := newFileChanges()
	defer files.close()
	var opened model.OpenFolder
	var migrated []string
	materialized := false
	err = w.store.Atomic(ctx, func(tx *store.Store) error {
		roots, err := tx.VaultRoots(ctx)
		if err != nil {
			return err
		}
		var project model.Project
		for id, path := range roots {
			if disk.SameRoot(path) {
				project, err = tx.GetProject(ctx, id)
				if err != nil {
					return err
				}
				break
			}
		}
		if migrate && len(roots) == 0 {
			legacy, err := tx.ListProjects(ctx)
			if err != nil {
				return err
			}
			if len(legacy) > 0 {
				materialized = true
				project = legacy[0]
				for _, old := range legacy[1:] {
					child, err := files.createCompatibilityRoot(disk, old.Name)
					if err != nil {
						return err
					}
					if err := tx.SetVaultRoot(ctx, old.ID, child, true); err != nil {
						return err
					}
					migrated = append(migrated, child)
					childDisk, err := files.open(child)
					if err != nil {
						return err
					}
					if err := files.materialize(ctx, tx, childDisk, old.ID, nil); err != nil {
						return err
					}
				}
				if err := files.materialize(ctx, tx, disk, project.ID, nil); err != nil {
					return err
				}
			}
		}
		name := filepath.Base(disk.Path)
		if project.ID == "" {
			project, err = tx.CreateProject(ctx, model.Project{Name: name})
			if err != nil {
				return err
			}
		}
		if err := tx.SetVaultRoot(ctx, project.ID, disk.Path, false); err != nil {
			return err
		}
		scanInput := scanned
		if materialized {
			scanInput = nil
		}
		if err := w.resyncVault(ctx, tx, disk, project.ID, &event, nil, scanInput); err != nil {
			return err
		}
		recent, err := readVaultSetting[[]string](ctx, tx, recentVaultsKey)
		if err != nil {
			return err
		}
		recent = slices.DeleteFunc(recent, disk.SameRoot)
		recent = append(append([]string{disk.Path}, migrated...), recent...)
		if len(recent) > 10 {
			recent = recent[:10]
		}
		cards, err := readVaultSetting[[]string](ctx, tx, openVaultsKey)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(cards, disk.SameRoot) {
			cards = append(cards, disk.Path)
			if len(cards) > 32 {
				cards = cards[len(cards)-32:]
			}
			if err := writeVaultSetting(ctx, tx, openVaultsKey, cards); err != nil {
				return err
			}
		}
		if err := writeVaultSetting(ctx, tx, vaultPathKey, disk.Path); err != nil {
			return err
		}
		if err := writeVaultSetting(ctx, tx, recentVaultsKey, recent); err != nil {
			return err
		}
		opened = model.OpenFolder{Path: disk.Path, Name: name, Workspace: project}
		return nil
	})
	if err != nil {
		return model.OpenFolder{}, vaultFailure(files.rollback(err))
	}
	switchedVault = w.opened != "" && w.opened != opened.Path
	w.pendingFolders = nil
	w.pluginRevisions = nil
	w.opened = opened.Path
	w.activeProject = opened.Workspace.ID
	w.activeSnap.Store(&activeFolderState{Path: opened.Path, Project: opened.Workspace})
	w.setMediaVaultPath(opened.Path)
	w.invalidateFolderCardCache(opened.Path)
	if !materialized && nextSnap != nil {
		w.changes.Add(1)
		nextSnap.project = opened.Workspace.ID
		nextSnap.changes = w.changes.Load()
		w.snapshot = nextSnap
		usePublishDirect = true
	} else {
		w.snapshot = nil
	}
	notifyVault = opened.Path
	notifyFn = w.onVaultChange
	event.project(w.activeProject)
	publish = true
	return opened, nil
}

// SetOnVaultChange registers a callback invoked whenever the active vault
// folder is opened or switched.
func (w *Workspace) SetOnVaultChange(fn func(vaultRoot string)) {
	w.vaultMu.Lock()
	w.onVaultChange = fn
	w.vaultMu.Unlock()
}

// SetPluginDocumentKinds registers a provider of document kinds contributed by
// enabled plugins.
func (w *Workspace) SetPluginDocumentKinds(fn func() []plugins.DocumentKindSpec) {
	w.vaultMu.Lock()
	w.pluginKinds = fn
	w.vaultMu.Unlock()
}

// ListDocumentKinds returns the built-in document kinds followed by any
// deduplicated kinds contributed by enabled plugins.
func (w *Workspace) ListDocumentKinds() []plugins.DocumentKindSpec {
	builtins := []plugins.DocumentKindSpec{
		{ID: string(model.DocumentNote), Label: "Note", Icon: "FileText"},
		{ID: string(model.DocumentArticle), Label: "Article", Icon: "Newspaper"},
		{ID: string(model.DocumentEssay), Label: "Essay", Icon: "BookOpen"},
		{ID: string(model.DocumentStory), Label: "Story", Icon: "Feather"},
		{ID: string(model.DocumentLetter), Label: "Letter", Icon: "Mail"},
	}
	seen := make(map[string]bool, len(builtins))
	for _, b := range builtins {
		seen[b.ID] = true
	}
	w.vaultMu.Lock()
	fn := w.pluginKinds
	w.vaultMu.Unlock()
	if fn == nil {
		return builtins
	}
	for _, spec := range fn() {
		id := strings.ToLower(strings.TrimSpace(spec.ID))
		if id == "" || seen[id] || !model.IsValidDocumentKind(id) {
			continue
		}
		seen[id] = true
		spec.ID = id
		builtins = append(builtins, spec)
	}
	return builtins
}

type activeFolderState struct {
	Path    string
	Project model.Project
}

// ActiveProjectSnapshot returns the currently open folder path and project
// from an in-memory atomic snapshot without acquiring vaultMu or hitting SQLite.
func (w *Workspace) ActiveProjectSnapshot() (string, model.Project, bool) {
	snap := w.activeSnap.Load()
	if snap == nil || snap.Path == "" || snap.Project.ID == "" {
		return "", model.Project{}, false
	}
	return snap.Path, snap.Project, true
}

func (w *Workspace) GetOpenFolder(ctx context.Context) (model.OpenFolder, error) {
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	project, err := w.store.GetProject(ctx, w.activeProject)
	if err != nil {
		return model.OpenFolder{}, err
	}
	return model.OpenFolder{Path: w.opened, Name: filepath.Base(w.opened), Workspace: project}, nil
}

// OpenVaultPath returns the currently open vault folder path, or empty string
// if no vault is open.
func (w *Workspace) OpenVaultPath() string {
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	return w.opened
}

func (w *Workspace) ListRecentFolders(ctx context.Context) ([]string, error) {
	return readVaultSetting[[]string](ctx, w.store, recentVaultsKey)
}

func (w *Workspace) FileChatCounts(ctx context.Context, projectID string) (map[string]int, error) {
	return w.store.FileChatCounts(ctx, projectID)
}

func (w *Workspace) ProjectCounts(ctx context.Context, ids []string) (map[string]model.ProjectCounts, error) {
	return w.store.ProjectCounts(ctx, ids)
}

const folderCardCacheTTL = 10 * time.Second

func (w *Workspace) invalidateFolderCardCache(path string) {
	w.cardCacheMu.Lock()
	if w.cardCache != nil {
		delete(w.cardCache, filepath.Clean(path))
	}
	w.cardCacheMu.Unlock()
}

// ListFolderCards returns the sidebar's opened folders in the order they were
// added. Only the active card is the open vault; the others report their
// document count from a directory listing and stay closed.
func (w *Workspace) ListFolderCards(ctx context.Context) ([]model.FolderCard, error) {
	paths, err := readVaultSetting[[]string](ctx, w.store, openVaultsKey)
	if err != nil {
		return nil, err
	}
	w.vaultMu.Lock()
	active := w.opened
	var activeCount int
	activeHasSnapshot := false
	if active != "" && w.snapshot != nil && w.snapshot.path == active {
		activeHasSnapshot = true
		for _, st := range w.snapshot.files {
			if !st.meta.Directory {
				activeCount++
			}
		}
	}
	w.vaultMu.Unlock()
	if active != "" && !slices.Contains(paths, active) {
		paths = append(paths, active)
	}
	roots, err := w.store.VaultRoots(ctx)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]string, len(roots))
	for id, path := range roots {
		ids[filepath.Clean(path)] = id
	}
	cards := make([]model.FolderCard, len(paths))
	now := time.Now()
	type probeJob struct {
		index int
		path  string
		clean string
		mtime int64
	}
	var toProbe []probeJob
	w.cardCacheMu.Lock()
	for i, path := range paths {
		clean := filepath.Clean(path)
		card := model.FolderCard{ProjectID: ids[clean], Path: path, Name: filepath.Base(path), Active: path == active}
		info, statErr := os.Stat(path)
		if statErr != nil || !info.IsDir() {
			card.Missing = true
			cards[i] = card
			if w.cardCache != nil {
				delete(w.cardCache, clean)
			}
			continue
		}
		if card.Active && activeHasSnapshot {
			card.Documents = activeCount
			cards[i] = card
			continue
		}
		mtime := info.ModTime().UnixNano()
		if w.cardCache != nil {
			if entry, ok := w.cardCache[clean]; ok && !entry.missing && entry.rootModTime == mtime && now.Sub(entry.checkedAt) < folderCardCacheTTL {
				card.Documents = entry.count
				cards[i] = card
				continue
			}
		}
		cards[i] = card
		toProbe = append(toProbe, probeJob{index: i, path: path, clean: clean, mtime: mtime})
	}
	w.cardCacheMu.Unlock()

	if len(toProbe) > 0 {
		type probeResult struct {
			job     probeJob
			count   int
			missing bool
		}
		results := make([]probeResult, len(toProbe))
		workers := min(len(toProbe), 4)
		jobs := make(chan int, len(toProbe))
		for idx := range toProbe {
			jobs <- idx
		}
		close(jobs)
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					job := toProbe[idx]
					disk, err := vault.Open(job.path)
					if err != nil {
						results[idx] = probeResult{job: job, missing: true}
						continue
					}
					count, countErr := disk.CountDocuments()
					_ = disk.Close()
					results[idx] = probeResult{job: job, count: count, missing: countErr != nil}
				}
			}()
		}
		wg.Wait()
		checkedAt := time.Now()
		w.cardCacheMu.Lock()
		if w.cardCache == nil {
			w.cardCache = make(map[string]folderCardCacheEntry, len(paths))
		}
		for _, res := range results {
			cards[res.job.index].Documents = res.count
			cards[res.job.index].Missing = res.missing
			w.cardCache[res.job.clean] = folderCardCacheEntry{
				count:       res.count,
				missing:     res.missing,
				rootModTime: res.job.mtime,
				checkedAt:   checkedAt,
			}
		}
		w.cardCacheMu.Unlock()
	}
	return cards, nil
}

// RemoveFolderCard takes a folder off the sidebar card list. It never touches
// the folder's files. Closing the active folder leaves the choice of the next
// project to the user.
func (w *Workspace) RemoveFolderCard(ctx context.Context, path string) error {
	if strings.TrimSpace(path) == "" {
		return invalid("folder path is required")
	}
	if w.OpenVaultPath() == path {
		_ = w.FlushAllCanvases(ctx)
	}
	event := change("remove_folder_card")
	w.vaultMu.Lock()
	closing := path == w.opened
	err := w.store.Atomic(ctx, func(tx *store.Store) error {
		cards, err := readVaultSetting[[]string](ctx, tx, openVaultsKey)
		if err != nil {
			return err
		}
		if closing {
			if err := writeVaultSetting(ctx, tx, vaultPathKey, ""); err != nil {
				return err
			}
		}
		kept := slices.DeleteFunc(slices.Clone(cards), func(item string) bool { return item == path })
		if len(kept) == len(cards) {
			return nil
		}
		return writeVaultSetting(ctx, tx, openVaultsKey, kept)
	})
	var notify func(string)
	if err == nil {
		event.project(w.activeProject)
		if closing {
			w.pluginRevisions = nil
			w.opened, w.activeProject = "", ""
			w.activeSnap.Store(nil)
			w.pendingFolders, w.snapshot = nil, nil
			w.setMediaVaultPath("")
			notify = w.onVaultChange
		}
		w.invalidateFolderCardCache(path)
	}
	w.vaultMu.Unlock()
	if err != nil {
		return err
	}
	if closing {
		w.canvasSyncReset()
		rt := w.watchRuntime()
		rt.clearPendingSync()
		rt.notifyWake()
	}
	if notify != nil {
		notify("")
	}
	w.emit(event)
	return nil
}

func (w *Workspace) RefreshVault(ctx context.Context) (WorkspaceChangedEvent, error) {
	return w.refreshVault(ctx, false)
}

// refreshVault brings the database in line with the open folder. The
// background scan (keepPending) first compares file sizes, modification times
// and identities with the last sync, and returns without reading a file or
// opening a transaction when nothing changed. Otherwise only the files that
// changed are read, before the transaction opens. An explicit refresh reads
// every file again.
func (w *Workspace) refreshVault(ctx context.Context, keepPending bool) (WorkspaceChangedEvent, error) {
	event := change("refresh_vault")
	publish := false
	w.vaultMu.Lock()
	defer func() {
		w.vaultMu.Unlock()
		if publish {
			w.reconcileCanvasSyncAfterVaultResync(&event)
			// Not emit: the scan's own findings do not make its snapshot stale.
			w.publish(event)
		}
	}()
	if w.opened == "" {
		return event.WorkspaceChangedEvent, nil
	}
	disk, err := vault.Open(w.opened)
	if err != nil {
		return event.WorkspaceChangedEvent, vaultFailure(err)
	}
	defer disk.Close()
	if disk.Path != w.opened {
		return event.WorkspaceChangedEvent, invalid("open folder now resolves to a different location")
	}
	scanned, next, unchanged, err := w.scanVault(disk, keepPending)
	if err != nil {
		w.snapshot = nil
		return WorkspaceChangedEvent{}, vaultFailure(err)
	}
	if unchanged {
		return event.WorkspaceChangedEvent, nil
	}
	var pending map[string]bool
	if keepPending {
		pending = maps.Clone(w.pendingFolders)
	}
	w.vaultSyncs++
	err = w.store.Atomic(ctx, func(tx *store.Store) error {
		return w.resyncVault(ctx, tx, disk, w.activeProject, &event, pending, scanned)
	})
	if err != nil {
		w.snapshot = nil
		return WorkspaceChangedEvent{}, vaultFailure(err)
	}
	w.snapshot = next
	w.pendingFolders = pending
	publish = len(event.EntityIDs) > 0
	return event.WorkspaceChangedEvent, nil
}

func readVaultSetting[T any](ctx context.Context, db *store.Store, key model.SettingKey) (T, error) {
	var value T
	saved, err := db.GetSetting(ctx, key)
	if errors.Is(err, model.ErrNotFound) {
		return value, nil
	}
	if err != nil {
		return value, err
	}
	err = json.Unmarshal(saved.Value, &value)
	return value, err
}

func writeVaultSetting(ctx context.Context, tx *store.Store, key model.SettingKey, value any) error {
	current, err := tx.GetSetting(ctx, key)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil || string(data) == string(current.Value) {
		return err
	}
	_, err = tx.UpdateSetting(ctx, key, data, current.Version)
	return err
}

func vaultFailure(err error) error {
	if err == nil {
		return nil
	}
	var domain *model.Error
	if errors.As(err, &domain) {
		return domain
	}
	return &model.Error{Code: model.ErrUnavailable, Message: err.Error()}
}

// resyncVault applies a scan of the folder to the database. scanned is the
// scan made before the transaction opened; nil scans the folder here, reading
// every file.
func (w *Workspace) resyncVault(ctx context.Context, tx *store.Store, disk *vault.Disk, project string, event *changeSet, pending map[string]bool, scanned []scannedEntry) (resErr error) {
	var rollbacks []func()
	defer func() {
		if resErr != nil {
			for i := len(rollbacks) - 1; i >= 0; i-- {
				rollbacks[i]()
			}
		}
	}()
	if scanned == nil {
		entries, err := disk.Scan()
		if err != nil {
			return err
		}
		scanned = make([]scannedEntry, len(entries))
		for i, entry := range entries {
			scanned[i] = scannedEntry{Entry: entry}
		}
	}
	saved, err := tx.VaultEntries(ctx, project)
	if err != nil {
		return err
	}
	byPath, byKey, byID := map[string]store.VaultEntry{}, map[string]store.VaultEntry{}, map[string]store.VaultEntry{}
	for _, entry := range saved {
		byPath[entry.Path], byID[entry.ID] = entry, entry
		if entry.Key != "" {
			byKey[entry.Key] = entry
		}
	}
	present := make(map[string]bool, len(scanned))
	for _, entry := range scanned {
		present[entry.Path] = true
	}
	used, parents := map[string]bool{}, map[string]string{}
	for _, item := range scanned {
		old := byPath[item.Path]
		// A file the index does not know by path is identified by its
		// frontmatter, so it is read even if it looked unchanged.
		if old.ID == "" {
			if err := item.load(disk); err != nil {
				return err
			}
		}
		preferred := ""
		if item.cached == nil {
			preferred = item.File.String("id")
		}
		if old.ID == "" && preferred != "" && !present[byID[preferred].Path] {
			old = byID[preferred]
		}
		if old.ID == "" && !present[byKey[item.Key].Path] {
			old = byKey[item.Key]
		}
		if used[old.ID] || old.Directory != item.Directory {
			old = store.VaultEntry{}
		}
		hasCSS, hasLayout, direction := item.design()
		// Older indexes may already know the file hash but have no cached CSS, layout or direction.
		if old.ID != "" && old.Path == item.Path && old.Hash == item.Hash &&
			(!hasCSS || old.HTMLCSSIndexed) && (!hasLayout || old.LayoutIndexed) &&
			(direction == model.DirectionAuto || old.Direction == string(direction)) {
			used[old.ID] = true
			if item.Directory {
				parents[item.Path] = old.ID
			} else if item.cached == nil {
				event.parsedFile(old.ID, item.File)
			}
			if item.Key != old.Key {
				old.Key = item.Key
				if err := tx.SetVaultEntry(ctx, old); err != nil {
					return err
				}
			}
			continue
		}
		// The index is behind this file, so its content is needed.
		if err := item.load(disk); err != nil {
			return err
		}
		if !item.Directory {
			preferred = item.File.String("id")
		}
		css := item.File.HTMLCSS()
		direction = item.File.Direction()
		parent := optionalString(parents[filepath.Dir(item.Path)])
		entry := store.VaultEntry{ProjectID: project, Path: item.Path, Key: item.Key, Hash: item.Hash, Directory: item.Directory}
		if item.Directory {
			folder, err := tx.ImportVaultFolder(ctx, model.Folder{Record: model.Record{ID: old.ID}, ProjectID: project,
				ParentID: parent, Name: filepath.Base(item.Path)})
			if err != nil {
				return err
			}
			event.folder(folder)
			entry.ID, parents[item.Path] = folder.ID, folder.ID
		} else {
			row := model.Document{Record: model.Record{ID: old.ID, CreatedAt: item.File.String("created"), UpdatedAt: item.File.String("updated")},
				ProjectID: project, FolderID: parent, Title: item.File.Title(item.Path), Body: item.File.Body,
				Kind: model.NormalizeDocumentKind(item.File.String("kind")), StyleID: optionalString(item.File.String("style_id")),
				CustomTypeID: optionalString(item.File.String("custom_type_id")), HTMLCSS: css, Direction: direction, Layout: layoutMap(item.File.Layout())}
			switch row.Kind {
			case model.DocumentDesign:
				if scene, e := design.ParseBody(row.Body); e == nil {
					scene.ContextDocs = nil
					if _, err := item.File.Decode("context_docs", &scene.ContextDocs); err != nil {
						return fmt.Errorf("%s: invalid context_docs: %w", item.Path, err)
					}
					if row.Body, err = design.Serialize(scene); err != nil {
						return err
					}
				}
			case model.DocumentPresentation:
				body, err := presentationBody(item.File)
				if err != nil {
					return fmt.Errorf("%s: %w", item.Path, err)
				}
				row.Body = body
			case model.DocumentSpreadsheet:
				if row.Body, err = workbookFromFile(item.File); err != nil {
					return fmt.Errorf("%s: %w", item.Path, err)
				}
			case model.DocumentBrowser:
				row.Body = browserFromFile(item.File)
			}
			if old.ID != "" {
				row.Version = 1 // identifies an existing indexed row
			}
			var details vaultDetails
			var snapshot *model.DocumentSnapshot
			if found, err := item.File.Details(item.Path, &details); err != nil {
				return fmt.Errorf("%s: invalid writing details: %w", item.Path, err)
			} else if found {
				snapshot = &model.DocumentSnapshot{Letter: details.Letter, Outline: details.Outline, Sections: details.Sections}
			}
			if old.ID != "" && old.Hash != item.Hash {
				if existing, getErr := tx.GetDocument(ctx, old.ID); getErr == nil {
					rb, snapErr := w.ensureExternalVaultBefore(ctx, tx, event, project, existing, row)
					if snapErr != nil {
						return snapErr
					}
					if rb != nil {
						rollbacks = append(rollbacks, rb)
					}
				}
			}
			document, err := tx.ImportVaultDocument(ctx, row, preferred, snapshot)
			if err != nil {
				return err
			}
			entry.ID = document.ID
			event.document(document)
			event.parsedFile(document.ID, item.File)
		}
		used[entry.ID] = true
		if err := tx.SetVaultEntry(ctx, entry); err != nil {
			return err
		}
	}
	for id := range pending {
		if byID[id].ID == "" {
			delete(pending, id)
		}
	}
	// Retain new top-level folders through background scans until they gain
	// a document, disappear from disk, or the user explicitly refreshes.
	for _, old := range saved {
		if pending[old.ID] && old.Directory && !used[old.ID] && filepath.Dir(old.Path) == "." {
			if _, err := checkedBytes(disk, old); err == nil {
				continue
			}
		}
		delete(pending, old.ID)
		if used[old.ID] {
			continue
		}
		if err := tx.HideVaultEntry(ctx, old); err != nil {
			return err
		}
		event.project(project)
		event.entity(old.ID, 0)
		if !old.Directory {
			addID(&event.DocumentIDs, old.ID)
		}
	}
	return nil
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

type vaultDetails struct {
	Letter   *model.LetterMetadata `yaml:"letter,omitempty"`
	Outline  *model.StoryOutline   `yaml:"outline,omitempty"`
	Sections []model.Section       `yaml:"sections,omitempty"`
}

func stagedName() string { return ".edzet-delete-" + uuid.NewString() }
