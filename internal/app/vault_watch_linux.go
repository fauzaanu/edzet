//go:build linux

package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	linuxWatchMask = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MODIFY |
		unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_CLOSE_WRITE |
		unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_DONT_FOLLOW | unix.IN_ONLYDIR
	linuxMaxWatches = 4096
)

type linuxVaultWatcher struct {
	root      string
	ifd       int
	wakeR     int
	wakeW     int
	byPath    map[string]int32
	byWD      map[int32]string
	events    chan struct{}
	degraded  atomic.Bool
	closed    atomic.Bool
	closeOnce sync.Once
	done      chan struct{}
}

func newOSVaultWatcher(root string) (osVaultWatcher, error) {
	ifd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	var wakePipe [2]int
	if err := unix.Pipe2(wakePipe[:], unix.O_CLOEXEC|unix.O_NONBLOCK); err != nil {
		_ = unix.Close(ifd)
		return nil, err
	}

	w := &linuxVaultWatcher{
		root:   filepath.Clean(root),
		ifd:    ifd,
		wakeR:  wakePipe[0],
		wakeW:  wakePipe[1],
		byPath: make(map[string]int32),
		byWD:   make(map[int32]string),
		events: make(chan struct{}, 1),
		done:   make(chan struct{}),
	}

	if err := w.rescanDirs(); err != nil {
		_ = unix.Close(ifd)
		_ = unix.Close(wakePipe[0])
		_ = unix.Close(wakePipe[1])
		return nil, err
	}
	if _, ok := w.byPath[w.root]; !ok {
		_ = unix.Close(ifd)
		_ = unix.Close(wakePipe[0])
		_ = unix.Close(wakePipe[1])
		return nil, os.ErrNotExist
	}

	go w.loop()
	return w, nil
}

func (w *linuxVaultWatcher) Events() <-chan struct{} { return w.events }

func (w *linuxVaultWatcher) Degraded() bool { return w.degraded.Load() }

func (w *linuxVaultWatcher) Close() error {
	w.closeOnce.Do(func() {
		w.closed.Store(true)
		for {
			_, err := unix.Write(w.wakeW, []byte{1})
			if err == unix.EINTR {
				continue
			}
			break
		}
		<-w.done
		_ = unix.Close(w.ifd)
		_ = unix.Close(w.wakeR)
		_ = unix.Close(w.wakeW)
	})
	return nil
}

func (w *linuxVaultWatcher) loop() {
	defer close(w.done)

	pollFDs := []unix.PollFd{
		{Fd: int32(w.ifd), Events: unix.POLLIN},
		{Fd: int32(w.wakeR), Events: unix.POLLIN},
	}
	buf := make([]byte, 32*1024)

	for {
		pollFDs[0].Revents = 0
		pollFDs[1].Revents = 0
		_, err := unix.Poll(pollFDs, -1)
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
		if w.closed.Load() || pollFDs[1].Revents != 0 {
			return
		}
		if pollFDs[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
			w.degraded.Store(true)
			return
		}
		if pollFDs[0].Revents&unix.POLLIN == 0 {
			continue
		}

		gotEvent := false
		needRescan := false
		for {
			n, readErr := unix.Read(w.ifd, buf)
			if readErr != nil {
				if readErr == unix.EAGAIN || readErr == unix.EWOULDBLOCK {
					break
				}
				if readErr == unix.EINTR {
					continue
				}
				w.degraded.Store(true)
				return
			}
			if n <= 0 {
				break
			}
			offset := 0
			for offset+unix.SizeofInotifyEvent <= n {
				raw := (*unix.InotifyEvent)(unsafe.Pointer(&buf[offset]))
				step := unix.SizeofInotifyEvent + int(raw.Len)
				if step <= 0 || offset+step > n {
					break
				}
				offset += step

				mask := raw.Mask
				if mask&unix.IN_IGNORED != 0 {
					if path, ok := w.byWD[raw.Wd]; ok {
						delete(w.byWD, raw.Wd)
						if w.byPath[path] == raw.Wd {
							delete(w.byPath, path)
						}
					}
					continue
				}
				gotEvent = true
				if mask&(unix.IN_Q_OVERFLOW|unix.IN_ISDIR|unix.IN_DELETE_SELF|unix.IN_MOVE_SELF) != 0 {
					needRescan = true
				}
			}
		}

		if needRescan {
			_ = w.rescanDirs()
		}
		if gotEvent {
			select {
			case w.events <- struct{}{}:
			default:
			}
		}
	}
}

func (w *linuxVaultWatcher) rescanDirs() error {
	rootInfo, err := os.Lstat(w.root)
	if err != nil {
		w.degraded.Store(true)
		return err
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&fs.ModeSymlink != 0 {
		w.degraded.Store(true)
		return os.ErrInvalid
	}

	desired := map[string]bool{w.root: true}
	dirs := []string{w.root}
	queue := []string{w.root}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(cur)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if !de.IsDir() || de.Type()&fs.ModeSymlink != 0 {
				continue
			}
			name := de.Name()
			if isIgnoredWatchDir(name) {
				continue
			}
			full := filepath.Join(cur, name)
			info, err := os.Lstat(full)
			if err != nil || !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
				continue
			}
			desired[full] = true
			dirs = append(dirs, full)
			queue = append(queue, full)
		}
	}

	// Remove watches for deleted directories first.
	for path, wd := range w.byPath {
		if !desired[path] {
			_, _ = unix.InotifyRmWatch(w.ifd, uint32(wd))
			delete(w.byPath, path)
			delete(w.byWD, wd)
		}
	}

	maxWatches := linuxMaxWatches
	if override := watchMaxFDsOverride.Load(); override > 0 {
		maxWatches = int(override)
	}
	degraded := false
	for _, dir := range dirs {
		if _, ok := w.byPath[dir]; ok {
			continue
		}
		if len(w.byPath) >= maxWatches {
			degraded = true
			break
		}
		wd, err := unix.InotifyAddWatch(w.ifd, dir, linuxWatchMask)
		if err != nil {
			if err == unix.ENOSPC || err == unix.EMFILE || err == unix.ENFILE {
				degraded = true
				break
			}
			continue
		}
		w.byPath[dir] = int32(wd)
		w.byWD[int32(wd)] = dir
	}

	w.degraded.Store(degraded)
	return nil
}
