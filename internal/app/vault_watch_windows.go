//go:build windows

package app

import (
	"path/filepath"
	"sync"
	"sync/atomic"

	"golang.org/x/sys/windows"
)

const windowsNotifyFilter = windows.FILE_NOTIFY_CHANGE_FILE_NAME |
	windows.FILE_NOTIFY_CHANGE_DIR_NAME |
	windows.FILE_NOTIFY_CHANGE_ATTRIBUTES |
	windows.FILE_NOTIFY_CHANGE_SIZE |
	windows.FILE_NOTIFY_CHANGE_LAST_WRITE |
	windows.FILE_NOTIFY_CHANGE_CREATION

type windowsVaultWatcher struct {
	root      string
	handle    windows.Handle
	ioEvent   windows.Handle
	stopEvent windows.Handle
	events    chan struct{}
	degraded  atomic.Bool
	closeOnce sync.Once
	done      chan struct{}
}

func newOSVaultWatcher(root string) (osVaultWatcher, error) {
	cleanRoot := filepath.Clean(root)
	pathPtr, err := windows.UTF16PtrFromString(cleanRoot)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(
		pathPtr,
		windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		return nil, err
	}
	ioEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	stopEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(ioEvent)
		_ = windows.CloseHandle(handle)
		return nil, err
	}

	w := &windowsVaultWatcher{
		root:      cleanRoot,
		handle:    handle,
		ioEvent:   ioEvent,
		stopEvent: stopEvent,
		events:    make(chan struct{}, 1),
		done:      make(chan struct{}),
	}
	go w.loop()
	return w, nil
}

func (w *windowsVaultWatcher) Events() <-chan struct{} { return w.events }

func (w *windowsVaultWatcher) Degraded() bool { return w.degraded.Load() }

func (w *windowsVaultWatcher) Close() error {
	w.closeOnce.Do(func() {
		_ = windows.SetEvent(w.stopEvent)
		<-w.done
		_ = windows.CloseHandle(w.handle)
		_ = windows.CloseHandle(w.ioEvent)
		_ = windows.CloseHandle(w.stopEvent)
	})
	return nil
}

func (w *windowsVaultWatcher) loop() {
	defer close(w.done)

	buf := make([]byte, 64*1024)
	handles := [2]windows.Handle{w.stopEvent, w.ioEvent}

	for {
		if err := windows.ResetEvent(w.ioEvent); err != nil {
			w.degraded.Store(true)
			return
		}
		var ov windows.Overlapped
		ov.HEvent = w.ioEvent

		err := windows.ReadDirectoryChanges(
			w.handle,
			&buf[0],
			uint32(len(buf)),
			true, // recursive subtree watch on vault root
			windowsNotifyFilter,
			nil,
			&ov,
			0,
		)
		if err != nil {
			w.degraded.Store(true)
			return
		}

		waitRes, waitErr := windows.WaitForMultipleObjects(handles[:], false, windows.INFINITE)
		if waitErr != nil {
			_ = windows.CancelIoEx(w.handle, &ov)
			var transferred uint32
			_ = windows.GetOverlappedResult(w.handle, &ov, &transferred, true)
			w.degraded.Store(true)
			return
		}

		switch waitRes {
		case windows.WAIT_OBJECT_0:
			// Stop requested: cancel pending overlapped I/O and wait for the kernel
			// to release references to ov and buf before exiting.
			_ = windows.CancelIoEx(w.handle, &ov)
			var transferred uint32
			_ = windows.GetOverlappedResult(w.handle, &ov, &transferred, true)
			return
		case windows.WAIT_OBJECT_0 + 1:
			var transferred uint32
			if err := windows.GetOverlappedResult(w.handle, &ov, &transferred, false); err != nil {
				if err == windows.ERROR_OPERATION_ABORTED {
					return
				}
				w.degraded.Store(true)
				return
			}
			select {
			case w.events <- struct{}{}:
			default:
			}
		default:
			_ = windows.CancelIoEx(w.handle, &ov)
			var transferred uint32
			_ = windows.GetOverlappedResult(w.handle, &ov, &transferred, true)
			w.degraded.Store(true)
			return
		}
	}
}
