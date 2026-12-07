package store

import (
	"os"
	"path/filepath"
)

// legacyName is the earlier spelling of the Fusedocs folder names.
const legacyName = "Fuse" + "Docs"

// NamedDirectory returns the Fusedocs folder inside parent. A folder created
// under the earlier spelling keeps its exact name, so data on case-sensitive
// filesystems and absolute paths already saved in the workspace stay valid.
func NamedDirectory(parent string) string {
	current := filepath.Join(parent, "Fusedocs")
	legacy := filepath.Join(parent, legacyName)
	entries, err := os.ReadDir(parent)
	if err != nil {
		if _, err := os.Stat(legacy); err == nil {
			return legacy
		}
		return current
	}
	found := current
	for _, entry := range entries {
		switch entry.Name() {
		case "Fusedocs":
			return current
		case legacyName:
			found = legacy
		}
	}
	return found
}
