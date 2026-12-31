package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	backupSuffix  = ".edzet-backup"
	stagedSuffix  = ".edzet-staged"
	stagingPrefix = ".edzet-update-"
	// Windows cannot delete a running program, so it is renamed aside.
	oldSuffix = ".old"
)

// target is what an update replaces.
type target struct {
	// path is the .app bundle on macOS, the Electron app folder on packaged
	// Windows/Linux builds, or the single executable on legacy installs.
	path   string
	bundle bool
	// launch is what Restart opens (.app on macOS, Edzet.exe on Windows, edzet
	// on Linux).
	launch string
}

func isRegularFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

// locate finds the installed app this process runs from. A development or
// unusual build gets an explanation instead, so nothing is overwritten.
func locate(executable, goos string) (target, error) {
	dev := errors.New("this is a development or unpackaged build, so Edzet will not replace it; download releases from " + ReleasesPage)
	slashed := filepath.ToSlash(executable)
	isAbs := filepath.IsAbs(executable) || (goos != "windows" && strings.HasPrefix(slashed, "/"))
	if executable == "" || !isAbs || strings.Contains(slashed, "/go-build") ||
		strings.Contains(slashed, "/build/bin/") {
		return target{}, dev
	}
	switch goos {
	case "darwin":
		var app string
		dir := filepath.Dir(executable)
		parent := filepath.Dir(dir)
		switch {
		case filepath.Base(dir) == "MacOS" && filepath.Base(parent) == "Contents":
			app = filepath.Dir(parent)
		case filepath.Base(executable) == "edzet-core" &&
			filepath.Base(dir) == "bin" &&
			filepath.Base(parent) == "Resources" &&
			filepath.Base(filepath.Dir(parent)) == "Contents":
			app = filepath.Dir(filepath.Dir(parent))
		default:
			return target{}, dev
		}
		if !strings.HasSuffix(app, ".app") {
			return target{}, dev
		}
		if strings.Contains(slashed, "/AppTranslocation/") || strings.HasPrefix(slashed, "/Volumes/") {
			return target{}, errors.New("move Edzet to the Applications folder, reopen it and update again")
		}
		return target{path: app, bundle: true, launch: app}, nil
	case "linux":
		base := filepath.Base(executable)
		dir := filepath.Dir(executable)
		parent := filepath.Dir(dir)
		if base == "edzet-core" && filepath.Base(dir) == "bin" && filepath.Base(parent) == "resources" {
			appDir := filepath.Dir(parent)
			launcher := filepath.Join(appDir, "edzet")
			if appDir != filepath.Dir(appDir) && isRegularFile(launcher) {
				return target{path: appDir, bundle: true, launch: launcher}, nil
			}
			return target{}, dev
		}
		if base != "edzet" {
			return target{}, dev
		}
		if isDir(filepath.Join(dir, "resources")) {
			return target{path: dir, bundle: true, launch: executable}, nil
		}
		return target{path: executable, launch: executable}, nil
	case "windows":
		base := filepath.Base(executable)
		dir := filepath.Dir(executable)
		parent := filepath.Dir(dir)
		if strings.EqualFold(base, "edzet-core.exe") &&
			strings.EqualFold(filepath.Base(dir), "bin") &&
			strings.EqualFold(filepath.Base(parent), "resources") {
			appDir := filepath.Dir(parent)
			launcher := filepath.Join(appDir, "Edzet.exe")
			if appDir != filepath.Dir(appDir) && isRegularFile(launcher) {
				return target{path: appDir, bundle: true, launch: launcher}, nil
			}
			return target{}, dev
		}
		if !strings.EqualFold(base, "Edzet.exe") {
			return target{}, dev
		}
		if isDir(filepath.Join(dir, "resources")) {
			return target{path: dir, bundle: true, launch: executable}, nil
		}
		return target{path: executable, launch: executable}, nil
	default:
		return target{}, dev
	}
}

// copyFile copies a regular file from src to dst if dst does not exist.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

// writable reports whether updates can be staged beside the target.
func writable(t target) error {
	// Not the staging prefix, so a concurrent clean-up cannot remove it first.
	dir, err := os.MkdirTemp(filepath.Dir(t.path), ".edzet-writable-*")
	if err != nil {
		return fmt.Errorf("Edzet cannot write to %s; install the release by hand", filepath.Dir(t.path))
	}
	return os.Remove(dir)
}

// cleanLeftovers removes what an earlier update could not: its backup, any
// abandoned staged folder, the replaced Windows program and staging folders.
func cleanLeftovers(t target) {
	// A backup is only a leftover while the app itself is in place.
	if _, err := os.Lstat(t.path); err != nil {
		return
	}
	_ = os.RemoveAll(t.path + backupSuffix)
	_ = os.RemoveAll(t.path + stagedSuffix)
	if !t.bundle {
		_ = os.Remove(t.path + oldSuffix)
	}
	entries, err := os.ReadDir(filepath.Dir(t.path))
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), stagingPrefix) {
			_ = os.RemoveAll(filepath.Join(filepath.Dir(t.path), entry.Name()))
		}
	}
}

// swapper replaces the target with a staged copy on the same filesystem.
type swapper struct {
	goos   string
	rename func(from, to string) error
	// exchange swaps two paths in one step, where the system can.
	exchange func(a, b string) error
}

// apply moves staged into place. verify then checks the installed copy; any
// failure puts the previous app back.
func (s swapper) apply(ctx context.Context, t target, staged string, verify func(context.Context, string) error) error {
	if t.bundle {
		return s.bundle(ctx, t, staged, verify)
	}
	return s.binary(ctx, t, staged, verify)
}

func (s swapper) bundle(ctx context.Context, t target, staged string, verify func(context.Context, string) error) error {
	// An atomic exchange never leaves the app's path empty.
	if s.exchange != nil && s.exchange(staged, t.path) == nil {
		if err := verify(ctx, t.path); err != nil {
			if undo := s.exchange(staged, t.path); undo != nil {
				// Keep the previous app out of the staging folder's removal.
				kept := t.path + backupSuffix
				if s.rename(staged, kept) != nil {
					kept = staged
				}
				return fmt.Errorf("%w; the previous app is at %s", err, kept)
			}
			return err
		}
		// The previous app now sits in the staging folder, which is removed.
		return nil
	}
	backup := t.path + backupSuffix
	if err := os.RemoveAll(backup); err != nil {
		return err
	}
	if err := s.rename(t.path, backup); err != nil {
		return fmt.Errorf("could not move the current app aside: %w", err)
	}
	restore := func(cause error) error {
		if err := s.rename(backup, t.path); err != nil {
			return fmt.Errorf("%w; restore the previous app by renaming %s", cause, backup)
		}
		return cause
	}
	if err := s.rename(staged, t.path); err != nil {
		return restore(fmt.Errorf("could not move the new app into place: %w", err))
	}
	if err := verify(ctx, t.path); err != nil {
		if moveErr := s.rename(t.path, staged); moveErr != nil {
			if removeErr := os.RemoveAll(t.path); removeErr != nil {
				return fmt.Errorf("%w; the previous app is at %s", err, backup)
			}
		}
		return restore(err)
	}
	_ = os.RemoveAll(backup)
	return nil
}

func (s swapper) binary(ctx context.Context, t target, staged string, verify func(context.Context, string) error) error {
	backup := t.path + backupSuffix
	if s.goos == "windows" {
		backup = t.path + oldSuffix
	}
	if err := os.Remove(backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("could not clear an earlier backup: %w", err)
	}
	// On Unix a hard link keeps the old program while the rename replaces it
	// in one step. Windows has to move the running program out of the way.
	linked := s.goos != "windows" && os.Link(t.path, backup) == nil
	if !linked {
		if err := s.rename(t.path, backup); err != nil {
			return fmt.Errorf("could not move the current program aside: %w", err)
		}
	}
	restore := func(cause error) error {
		if err := s.rename(backup, t.path); err != nil {
			return fmt.Errorf("%w; restore the previous program from %s", cause, backup)
		}
		return cause
	}
	if err := s.rename(staged, t.path); err != nil {
		cause := fmt.Errorf("could not move the new program into place: %w", err)
		if linked {
			_ = os.Remove(backup)
			return cause
		}
		return restore(cause)
	}
	if err := verify(ctx, t.path); err != nil {
		if s.goos == "windows" {
			_ = os.Remove(t.path)
		}
		return restore(err)
	}
	_ = os.Remove(backup) // Fails on Windows until the old program exits.
	return nil
}
