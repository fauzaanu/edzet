package plugins

import (
	"os"
	"syscall"
)

func singleLink(file *os.File, _ os.FileInfo) bool {
	var data syscall.ByHandleFileInformation
	return syscall.GetFileInformationByHandle(syscall.Handle(file.Fd()), &data) == nil && data.NumberOfLinks == 1
}

func databaseSingleLink(root *os.Root, path string, info os.FileInfo) bool {
	f, err := root.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	actual, err := f.Stat()
	return err == nil && os.SameFile(info, actual) && singleLink(f, actual)
}
