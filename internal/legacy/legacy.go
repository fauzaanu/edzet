// Package legacy holds the names the product used before it became Edzet, and
// the fallbacks that keep data written under them reachable. Nothing here moves
// or deletes user data.
package legacy

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// BundleID is the previous macOS bundle identifier. WebKit keys the
	// webview's localStorage and IndexedDB by it.
	BundleID = "app.fusedocs.studio"
	// ProgramName is the previous executable name. WebKit uses it for webview
	// storage on Linux and for unbundled macOS builds.
	ProgramName = "fusedocs"
	// PluginManifest is the manifest name of plugins written before Edzet.
	PluginManifest = "fusedocs-plugin.json"
	// VaultDir is the earlier per-vault folder that holds vault skills.
	VaultDir = ".fusedocs"
	// StagingPrefix starts the hidden staging entries older versions left.
	StagingPrefix = ".fusedocs-"
	// MediaPrefix and PluginPrefix are the earlier webview routes, still used
	// by plugins that spell them out.
	MediaPrefix  = "/fusedocs-media/"
	PluginPrefix = "/fusedocs-plugins/"

	envPrefix = "FUSEDOCS_"
)

// Folder names the app has used, newest first. The last is an earlier spelling.
var folderNames = []string{"Edzet", "Fusedocs", "Fuse" + "Docs"}

// Getenv reads EDZET_<name>, falling back to the variable's earlier prefix.
func Getenv(name string) string {
	if value := os.Getenv("EDZET_" + name); value != "" {
		return value
	}
	return os.Getenv(envPrefix + name)
}

// Directory returns the app's folder inside parent. An existing folder keeps
// its exact name and location, so data on case-sensitive filesystems and
// absolute paths already saved in the workspace stay valid. With a marker, a
// folder that contains that file wins over one that does not, so an empty
// folder never hides a workspace. A new install gets "Edzet".
func Directory(parent, marker string) string {
	var found []string
	entries, err := os.ReadDir(parent)
	for _, name := range folderNames {
		var exists bool
		if err == nil {
			exists = slices.ContainsFunc(entries, func(entry fs.DirEntry) bool { return entry.Name() == name })
		} else {
			_, statErr := os.Stat(filepath.Join(parent, name))
			exists = statErr == nil
		}
		if exists {
			found = append(found, filepath.Join(parent, name))
		}
	}
	if marker != "" {
		for _, dir := range found {
			if _, err := os.Stat(filepath.Join(dir, marker)); !errors.Is(err, os.ErrNotExist) {
				return dir
			}
		}
	}
	if len(found) > 0 {
		return found[0]
	}
	return filepath.Join(parent, folderNames[0])
}

// AdoptDirectory copies parent/old to parent/current when current does not
// exist yet. The original stays untouched, and current appears only once the
// copy is complete.
func AdoptDirectory(parent, old, current string) error {
	target := filepath.Join(parent, current)
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	source := filepath.Join(parent, old)
	if info, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil || !info.IsDir() {
		return err
	}
	stage, err := os.MkdirTemp(parent, "."+strings.TrimPrefix(current, ".")+"-adopt-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	copied := filepath.Join(stage, "data")
	if err := os.CopyFS(copied, os.DirFS(source)); err != nil {
		return err
	}
	if err := os.Chmod(copied, 0700); err != nil {
		return err
	}
	return os.Rename(copied, target)
}
