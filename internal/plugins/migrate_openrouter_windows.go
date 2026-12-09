package plugins

import (
	"errors"
	"io/fs"
	"os"
)

// Windows has no O_NOFOLLOW, so links are refused before and after opening.
func openKeyFile(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("expected a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) {
		_ = file.Close()
		return nil, errors.New("file changed while opening")
	}
	return file, nil
}

// privateKeyFile relies on the per-user profile ACL of the app data folder.
func privateKeyFile(info fs.FileInfo) bool { return info.Mode().IsRegular() }
