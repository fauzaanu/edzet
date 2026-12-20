//go:build !windows

package vault

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// fileKey identifies a file by device and inode so renames keep their entry.
func (d *Disk) fileKey(_ string, info fs.FileInfo) string {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
	}
	return ""
}

func singleLink(_ *os.File, info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1
}
