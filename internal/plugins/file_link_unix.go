//go:build !windows

package plugins

import (
	"os"
	"syscall"
)

func singleLink(_ *os.File, info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1
}

// Opening and closing another descriptor for a live SQLite file may release
// its process-wide POSIX locks. On Unix, Lstat already supplies the link count.
func databaseSingleLink(_ *os.Root, _ string, info os.FileInfo) bool {
	return singleLink(nil, info)
}
