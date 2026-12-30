package app

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"edzet/internal/legacy"
)

const (
	watchDebounceWindow    = 180 * time.Millisecond
	watchMaxDebounceWindow = 1 * time.Second
	watchFallbackInterval  = 60 * time.Second
	watchDegradedInterval  = 5 * time.Second
)

// watchMaxFDsOverride lets tests exercise FD/watch-cap graceful degradation
// without opening thousands of real files. Zero means use the platform default.
var watchMaxFDsOverride atomic.Int64

// osVaultWatcher observes a vault directory tree using native OS filesystem
// notifications (kqueue on darwin, inotify on linux, ReadDirectoryChangesW on
// windows).
type osVaultWatcher interface {
	// Events returns a channel signalled non-blockingly when the OS reports a
	// filesystem change in the watched vault tree.
	Events() <-chan struct{}
	// Degraded reports true when the watcher hit an OS or FD watch limit and
	// cannot guarantee coverage of every entry, signalling WatchVault to use a
	// shorter safety fallback interval.
	Degraded() bool
	// Close stops the watcher goroutine and closes all OS handles/FDs cleanly.
	Close() error
}

// vaultWatchRuntime holds per-Workspace watcher coordination and deferred
// InitVaultFast state without altering Workspace's struct layout.
type vaultWatchRuntime struct {
	// syncMu serializes SyncVaultBackground, TriggerVaultSync, and WatchVault's
	// refresh calls. Lock order: syncMu -> VaultIndex.syncMu -> Workspace.vaultMu.
	syncMu sync.Mutex

	mu             sync.Mutex
	pendingSync    bool
	pendingMigrate bool
	pendingPath    string
	watchedRoot    string
	activeWatcher  osVaultWatcher

	wakeCh chan struct{}
}

var watchRuntimes sync.Map // map[weak.Pointer[Workspace]]*vaultWatchRuntime

func (w *Workspace) watchRuntime() *vaultWatchRuntime {
	key := weak.Make(w)
	if existing, ok := watchRuntimes.Load(key); ok {
		return existing.(*vaultWatchRuntime)
	}
	rt := &vaultWatchRuntime{
		wakeCh: make(chan struct{}, 1),
	}
	actual, loaded := watchRuntimes.LoadOrStore(key, rt)
	if !loaded {
		runtime.AddCleanup(w, func(k weak.Pointer[Workspace]) {
			watchRuntimes.Delete(k)
		}, key)
	}
	return actual.(*vaultWatchRuntime)
}

func (rt *vaultWatchRuntime) setPendingSync(path string, migrate bool) {
	rt.mu.Lock()
	rt.pendingSync = true
	rt.pendingPath = path
	rt.pendingMigrate = migrate
	rt.mu.Unlock()
}

func (rt *vaultWatchRuntime) clearPendingSync() {
	rt.mu.Lock()
	rt.pendingSync = false
	rt.pendingPath = ""
	rt.pendingMigrate = false
	rt.mu.Unlock()
}

func (rt *vaultWatchRuntime) clearPendingSyncIfPath(path string) {
	rt.mu.Lock()
	if rt.pendingPath == "" || rt.pendingPath == path {
		rt.pendingSync = false
		rt.pendingPath = ""
		rt.pendingMigrate = false
	}
	rt.mu.Unlock()
}

func (rt *vaultWatchRuntime) pendingState() (pending bool, path string, migrate bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.pendingSync, rt.pendingPath, rt.pendingMigrate
}

func (rt *vaultWatchRuntime) notifyWake() {
	select {
	case rt.wakeCh <- struct{}{}:
	default:
	}
}

func (rt *vaultWatchRuntime) setActiveWatcher(root string, watcher osVaultWatcher) {
	rt.mu.Lock()
	rt.watchedRoot = root
	rt.activeWatcher = watcher
	rt.mu.Unlock()
}

func (rt *vaultWatchRuntime) watchedState() (string, osVaultWatcher) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.watchedRoot, rt.activeWatcher
}

// isIgnoredWatchDir mirrors internal/vault/disk.go's hiddenDirectory check so
// OS watchers skip Git metadata and Edzet's own staging directories.
func isIgnoredWatchDir(name string) bool {
	return name == ".git" ||
		strings.HasPrefix(name, ".edzet-") ||
		strings.HasPrefix(name, legacy.StagingPrefix) ||
		strings.HasPrefix(name, ".dives-")
}

// WatchVault watches the active vault for external filesystem changes using
// native OS notifications with debounced reconciliation and a low-frequency
// safety fallback ticker. It automatically re-attaches when the active vault
// switches and releases all OS handles when ctx is cancelled.
func (w *Workspace) WatchVault(ctx context.Context) {
	rt := w.watchRuntime()
	var watcher osVaultWatcher
	var watchedRoot string
	defer func() {
		rt.setActiveWatcher("", nil)
		if watcher != nil {
			_ = watcher.Close()
		}
	}()

	var debounceTimer *time.Timer
	var debounceC <-chan time.Time
	var debounceStart time.Time
	stopDebounce := func() {
		if debounceTimer != nil {
			if !debounceTimer.Stop() {
				select {
				case <-debounceTimer.C:
				default:
				}
			}
			debounceC = nil
		}
		debounceStart = time.Time{}
	}
	scheduleDebounce := func() {
		now := time.Now()
		delay := watchDebounceWindow
		if debounceStart.IsZero() {
			debounceStart = now
		} else {
			elapsed := now.Sub(debounceStart)
			if elapsed >= watchMaxDebounceWindow {
				// Let the already-imminent timer fire rather than starving a burst.
				if debounceC != nil {
					return
				}
				delay = time.Millisecond
			} else if remaining := watchMaxDebounceWindow - elapsed; remaining < delay {
				delay = remaining
			}
		}
		if debounceTimer == nil {
			debounceTimer = time.NewTimer(delay)
		} else {
			if !debounceTimer.Stop() {
				select {
				case <-debounceTimer.C:
				default:
				}
			}
			debounceTimer.Reset(delay)
		}
		debounceC = debounceTimer.C
	}
	defer stopDebounce()

	fallbackInterval := watchFallbackInterval
	fallbackTicker := time.NewTicker(fallbackInterval)
	defer fallbackTicker.Stop()

	setFallbackInterval := func(d time.Duration) {
		if d != fallbackInterval {
			fallbackInterval = d
			fallbackTicker.Reset(d)
		}
	}

	syncWatcherRoot := func(retryAttach bool) {
		currentRoot := w.OpenVaultPath()
		if currentRoot == watchedRoot {
			if watcher == nil && currentRoot != "" && retryAttach {
				if next, err := newOSVaultWatcher(currentRoot); err == nil {
					watcher = next
					rt.setActiveWatcher(currentRoot, watcher)
				}
			}
			if watcher != nil && !watcher.Degraded() {
				setFallbackInterval(watchFallbackInterval)
			} else if currentRoot != "" {
				setFallbackInterval(watchDegradedInterval)
			} else {
				setFallbackInterval(watchFallbackInterval)
			}
			return
		}
		if watcher != nil {
			rt.setActiveWatcher("", nil)
			_ = watcher.Close()
			watcher = nil
		}
		watchedRoot = currentRoot
		stopDebounce()
		if currentRoot == "" {
			rt.setActiveWatcher("", nil)
			setFallbackInterval(watchFallbackInterval)
			return
		}
		next, err := newOSVaultWatcher(currentRoot)
		if err != nil {
			rt.setActiveWatcher(currentRoot, nil)
			setFallbackInterval(watchDegradedInterval)
			return
		}
		watcher = next
		rt.setActiveWatcher(currentRoot, watcher)
		if watcher.Degraded() {
			setFallbackInterval(watchDegradedInterval)
		} else {
			setFallbackInterval(watchFallbackInterval)
		}
	}

	syncWatcherRoot(true)

	for {
		var watchEvents <-chan struct{}
		if watcher != nil {
			watchEvents = watcher.Events()
		}
		select {
		case <-ctx.Done():
			return
		case <-rt.wakeCh:
			syncWatcherRoot(true)
		case <-watchEvents:
			if watcher != nil && watcher.Degraded() {
				setFallbackInterval(watchDegradedInterval)
			}
			scheduleDebounce()
		case <-debounceC:
			debounceC = nil
			debounceStart = time.Time{}
			syncWatcherRoot(false)
			if watchedRoot != "" {
				w.runWatchRefresh(ctx, rt)
			}
		case <-fallbackTicker.C:
			syncWatcherRoot(true)
			if watchedRoot != "" {
				w.runWatchRefresh(ctx, rt)
			}
		}
	}
}

func (w *Workspace) runWatchRefresh(ctx context.Context, rt *vaultWatchRuntime) {
	if ctx.Err() != nil {
		return
	}
	rt.syncMu.Lock()
	defer rt.syncMu.Unlock()
	if ctx.Err() != nil {
		return
	}
	if pending, _, _ := rt.pendingState(); pending {
		_ = w.syncVaultBackgroundLocked(ctx, rt)
		return
	}
	_, _ = w.refreshVault(ctx, true)
}
