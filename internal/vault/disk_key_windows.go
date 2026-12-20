//go:build windows

package vault

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// fileKey identifies a file by volume serial and NTFS file index, the Windows
// equivalent of device and inode, so renames keep their entry.
func (d *Disk) fileKey(path string, _ fs.FileInfo) string {
	file, err := d.root.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	var data syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(file.Fd()), &data); err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", data.VolumeSerialNumber, uint64(data.FileIndexHigh)<<32|uint64(data.FileIndexLow))
}

func singleLink(file *os.File, _ fs.FileInfo) bool {
	var data syscall.ByHandleFileInformation
	return syscall.GetFileInformationByHandle(syscall.Handle(file.Fd()), &data) == nil && data.NumberOfLinks == 1
}
