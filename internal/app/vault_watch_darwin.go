//go:build darwin

package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"

	"edzet/internal/vault"
	"golang.org/x/sys/unix"
)

const (
	darwinDirVnodeMask  = unix.NOTE_WRITE | unix.NOTE_EXTEND | unix.NOTE_ATTRIB | unix.NOTE_RENAME | unix.NOTE_DELETE | unix.NOTE_LINK | unix.NOTE_REVOKE
	darwinFileVnodeMask = unix.NOTE_WRITE | unix.NOTE_EXTEND | unix.NOTE_ATTRIB | unix.NOTE_RENAME | unix.NOTE_DELETE | unix.NOTE_REVOKE
	darwinWakeIdent     = 1
)

// darwinWatchMaxFDs caps the total number of O_EVTONLY descriptors held by a
// single vault watcher so large vaults never approach the process FD limit.
// Tests may override this value temporarily to verify graceful degradation.
var darwinWatchMaxFDs = 1024

type kqueueEntry struct {
	path  string
	fd    int
	isDir bool
	dev   int32
	ino   uint64
}

type kqueueTarget struct {
	path  string
	isDir bool
	dev   int32
	ino   uint64
}

type darwinVaultWatcher struct {
	root      string
	kq        int
	maxFDs    int
	watched   map[string]*kqueueEntry
	byFD      map[int]*kqueueEntry
	events    chan struct{}
	degraded  atomic.Bool
	fdCount   atomic.Int64
	closed    atomic.Bool
	closeOnce sync.Once
	done      chan struct{}
}

func computeDarwinMaxFDs() int {
	if override := watchMaxFDsOverride.Load(); override > 0 {
		return int(override)
	}
	capLimit := darwinWatchMaxFDs
	if capLimit <= 0 {
		capLimit = 1024
	}
	var rl unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &rl); err == nil && rl.Cur > 0 {
		budget := int(rl.Cur / 4)
		if budget < 32 {
			budget = max(1, int(rl.Cur/2))
		}
		if budget < capLimit {
			capLimit = budget
		}
	}
	return capLimit
}

func newOSVaultWatcher(root string) (osVaultWatcher, error) {
	kq, err := unix.Kqueue()
	if err != nil {
		return nil, err
	}
	unix.CloseOnExec(kq)

	// Register a user event so Close() wakes Kevent immediately without extra FDs.
	wakeReg := []unix.Kevent_t{{
		Ident:  darwinWakeIdent,
		Filter: unix.EVFILT_USER,
		Flags:  unix.EV_ADD | unix.EV_CLEAR,
	}}
	if _, err := unix.Kevent(kq, wakeReg, nil, nil); err != nil {
		_ = unix.Close(kq)
		return nil, err
	}

	w := &darwinVaultWatcher{
		root:    filepath.Clean(root),
		kq:      kq,
		maxFDs:  computeDarwinMaxFDs(),
		watched: make(map[string]*kqueueEntry),
		byFD:    make(map[int]*kqueueEntry),
		events:  make(chan struct{}, 1),
		done:    make(chan struct{}),
	}

	if err := w.rescanWatches(); err != nil {
		w.closeAllLocked()
		_ = unix.Close(kq)
		return nil, err
	}
	if _, ok := w.watched[w.root]; !ok {
		w.closeAllLocked()
		_ = unix.Close(kq)
		return nil, os.ErrNotExist
	}

	go w.loop()
	return w, nil
}

func (w *darwinVaultWatcher) Events() <-chan struct{} { return w.events }

func (w *darwinVaultWatcher) Degraded() bool { return w.degraded.Load() }

func (w *darwinVaultWatcher) openFDCount() int { return int(w.fdCount.Load()) }

func (w *darwinVaultWatcher) Close() error {
	w.closeOnce.Do(func() {
		w.closed.Store(true)
		trigger := []unix.Kevent_t{{
			Ident:  darwinWakeIdent,
			Filter: unix.EVFILT_USER,
			Fflags: unix.NOTE_TRIGGER,
		}}
		for {
			_, err := unix.Kevent(w.kq, trigger, nil, nil)
			if err == unix.EINTR {
				continue
			}
			break
		}
		<-w.done
		_ = unix.Close(w.kq)
	})
	return nil
}

func (w *darwinVaultWatcher) loop() {
	defer func() {
		w.closeAllLocked()
		w.fdCount.Store(0)
		close(w.done)
	}()

	evBuf := make([]unix.Kevent_t, 64)
	for {
		n, err := unix.Kevent(w.kq, nil, evBuf, nil)
		if err != nil {
			if err == unix.EINTR {
				if w.closed.Load() {
					return
				}
				continue
			}
			w.degraded.Store(true)
			return
		}
		if w.closed.Load() {
			return
		}

		gotEvent := false
		needRescan := false
		for i := range n {
			ev := evBuf[i]
			if ev.Filter == unix.EVFILT_USER && ev.Ident == darwinWakeIdent {
				return
			}
			if ev.Filter != unix.EVFILT_VNODE {
				continue
			}
			gotEvent = true
			entry := w.byFD[int(ev.Ident)]
			if entry == nil || entry.isDir || ev.Fflags&(unix.NOTE_DELETE|unix.NOTE_RENAME|unix.NOTE_REVOKE) != 0 {
				needRescan = true
			}
		}

		if needRescan {
			_ = w.rescanWatches()
		}
		if gotEvent {
			select {
			case w.events <- struct{}{}:
			default:
			}
		}
	}
}

func (w *darwinVaultWatcher) closeAllLocked() {
	for path, entry := range w.watched {
		_ = unix.Close(entry.fd)
		delete(w.byFD, entry.fd)
		delete(w.watched, path)
	}
	w.fdCount.Store(0)
}

func (w *darwinVaultWatcher) removeWatch(entry *kqueueEntry) {
	if entry == nil {
		return
	}
	_ = unix.Close(entry.fd)
	delete(w.byFD, entry.fd)
	delete(w.watched, entry.path)
}

func (w *darwinVaultWatcher) addWatch(target kqueueTarget) error {
	fd, err := unix.Open(target.path, unix.O_EVTONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	mask := uint32(darwinFileVnodeMask)
	if target.isDir {
		mask = darwinDirVnodeMask
	}
	change := []unix.Kevent_t{{
		Ident:  uint64(fd),
		Filter: unix.EVFILT_VNODE,
		Flags:  unix.EV_ADD | unix.EV_CLEAR,
		Fflags: mask,
	}}
	if _, err := unix.Kevent(w.kq, change, nil, nil); err != nil {
		_ = unix.Close(fd)
		return err
	}
	entry := &kqueueEntry{
		path:  target.path,
		fd:    fd,
		isDir: target.isDir,
		dev:   target.dev,
		ino:   target.ino,
	}
	w.watched[target.path] = entry
	w.byFD[fd] = entry
	return nil
}

// evictOneFileWatch frees one file watch FD so a newly created directory can be
// watched within the FD budget.
func (w *darwinVaultWatcher) evictOneFileWatch() bool {
	for _, entry := range w.watched {
		if !entry.isDir {
			w.removeWatch(entry)
			return true
		}
	}
	return false
}

func statDevIno(info fs.FileInfo) (int32, uint64, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return 0, 0, false
	}
	return st.Dev, st.Ino, true
}

// rescanWatches reconciles open kqueue vnode descriptors against the live
// directory tree under w.root. Directories are always prioritized over files;
// document files are also watched with O_EVTONLY so in-place writes (which do
// not touch the parent directory vnode on macOS) fire immediately.
func (w *darwinVaultWatcher) rescanWatches() error {
	rootInfo, err := os.Lstat(w.root)
	if err != nil {
		w.closeAllLocked()
		w.degraded.Store(true)
		return err
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&fs.ModeSymlink != 0 {
		w.closeAllLocked()
		w.degraded.Store(true)
		return os.ErrInvalid
	}
	rootDev, rootIno, _ := statDevIno(rootInfo)

	dirs := []kqueueTarget{{path: w.root, isDir: true, dev: rootDev, ino: rootIno}}
	var files []kqueueTarget
	desired := map[string]kqueueTarget{
		w.root: dirs[0],
	}

	// Breadth-first walk without following symlinks and skipping ignored dirs.
	queue := []string{w.root}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(cur)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if de.Type()&fs.ModeSymlink != 0 {
				continue
			}
			name := de.Name()
			full := filepath.Join(cur, name)
			if de.IsDir() {
				if isIgnoredWatchDir(name) {
					continue
				}
				info, err := os.Lstat(full)
				if err != nil || !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
					continue
				}
				dev, ino, _ := statDevIno(info)
				t := kqueueTarget{path: full, isDir: true, dev: dev, ino: ino}
				dirs = append(dirs, t)
				desired[full] = t
				queue = append(queue, full)
				continue
			}
			if !de.Type().IsRegular() || !vault.IsDocument(name) {
				continue
			}
			info, err := os.Lstat(full)
			if err != nil || !info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0 {
				continue
			}
			dev, ino, _ := statDevIno(info)
			t := kqueueTarget{path: full, isDir: false, dev: dev, ino: ino}
			files = append(files, t)
			desired[full] = t
		}
	}

	// Drop deleted or replaced-inode entries first to free FDs.
	for path, existing := range w.watched {
		want, ok := desired[path]
		if !ok || existing.isDir != want.isDir || existing.dev != want.dev || existing.ino != want.ino {
			w.removeWatch(existing)
		}
	}

	degraded := false

	// Attach directory watches first.
	for _, dir := range dirs {
		if _, ok := w.watched[dir.path]; ok {
			continue
		}
		if len(w.watched) >= w.maxFDs {
			if !w.evictOneFileWatch() {
				degraded = true
				continue
			}
			degraded = true
		}
		if err := w.addWatch(dir); err != nil {
			if err == unix.EMFILE || err == unix.ENFILE {
				degraded = true
				break
			}
		}
	}

	// Attach document file watches within the remaining FD budget.
	for _, file := range files {
		if _, ok := w.watched[file.path]; ok {
			continue
		}
		if len(w.watched) >= w.maxFDs {
			degraded = true
			break
		}
		if err := w.addWatch(file); err != nil {
			if err == unix.EMFILE || err == unix.ENFILE {
				degraded = true
				break
			}
		}
	}

	w.degraded.Store(degraded)
	w.fdCount.Store(int64(len(w.watched)))
	return nil
}
