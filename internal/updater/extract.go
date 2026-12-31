package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

const (
	// MaxArchiveBytes caps compressed release downloads. Electron 45 bundles
	// are ~120-160 MB compressed, so 1 GiB leaves generous headroom while
	// rejecting implausible payloads.
	MaxArchiveBytes int64 = 1 << 30
	// MaxExtractedBytes caps total uncompressed bytes written from an archive.
	// Electron 45 bundles unpack to ~310-400 MB.
	MaxExtractedBytes int64 = 2 << 30
	// MaxExtractedEntries caps file/directory/symlink entries in an archive.
	MaxExtractedEntries = 10000

	maxSymlinkTargetBytes = 4096
)

type limits struct {
	entries int
	bytes   int64
}

var defaultLimits = limits{entries: MaxExtractedEntries, bytes: MaxExtractedBytes}

type deferredSymlink struct {
	name   string
	target string
}

// extractor writes archive entries inside one directory through os.Root, so
// no entry can reach outside it. Hard links and special files are refused;
// relative symlinks are allowed only when they stay strictly inside the same
// top-level bundle directory (needed by macOS Electron frameworks) and are
// created after every regular file has been written.
type extractor struct {
	root     *os.Root
	limits   limits
	entries  int
	written  int64
	symlinks []deferredSymlink
}

// entryName validates an archive path. It returns "" for macOS metadata that
// ditto adds and the app bundle must not contain.
func entryName(raw string) (string, error) {
	name := strings.TrimSuffix(raw, "/")
	if name == "" || strings.ContainsAny(name, "\\:\x00") || path.IsAbs(name) || path.Clean(name) != name ||
		name == ".." || strings.HasPrefix(name, "../") || name == "." {
		return "", fmt.Errorf("unsafe path in release archive: %q", raw)
	}
	for _, part := range strings.Split(name, "/") {
		if part == "__MACOSX" || strings.HasPrefix(part, "._") {
			return "", nil
		}
	}
	return name, nil
}

// validateSymlink ensures a symlink is nested inside a bundle folder and its
// relative target resolves strictly within that same top-level folder.
func validateSymlink(name, target string) error {
	if target == "" || strings.ContainsAny(target, "\\:\x00") || path.IsAbs(target) || strings.HasPrefix(target, "/") {
		return fmt.Errorf("release archive contains an unsafe symlink: %q", name)
	}
	top, _, nested := strings.Cut(name, "/")
	if !nested || top == "" {
		return fmt.Errorf("release archive contains a top-level symlink: %q", name)
	}
	resolved := path.Clean(path.Join(path.Dir(name), target))
	if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") || path.IsAbs(resolved) {
		return fmt.Errorf("release archive symlink escapes root: %q", name)
	}
	resolvedTop, _, _ := strings.Cut(resolved, "/")
	if resolvedTop != top {
		return fmt.Errorf("release archive symlink escapes bundle: %q", name)
	}
	return nil
}

func (x *extractor) addSymlink(ctx context.Context, rawName, target string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if x.entries++; x.entries > x.limits.entries {
		return errors.New("release archive has too many files")
	}
	name, err := entryName(rawName)
	if err != nil || name == "" {
		return err
	}
	if err := validateSymlink(name, target); err != nil {
		return err
	}
	x.symlinks = append(x.symlinks, deferredSymlink{name: name, target: target})
	return nil
}

func (x *extractor) applySymlinks(ctx context.Context) error {
	for _, link := range x.symlinks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if dir := path.Dir(link.name); dir != "." {
			if err := x.root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		if _, err := x.root.Lstat(link.name); err == nil {
			return fmt.Errorf("could not unpack %q: duplicate entry", link.name)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := x.root.Symlink(link.target, link.name); err != nil {
			return fmt.Errorf("could not unpack symlink %q: %w", link.name, err)
		}
	}
	return nil
}

func (x *extractor) add(ctx context.Context, rawName string, mode os.FileMode, body io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if x.entries++; x.entries > x.limits.entries {
		return errors.New("release archive has too many files")
	}
	name, err := entryName(rawName)
	if err != nil || name == "" {
		return err
	}
	if mode.IsDir() {
		return x.root.MkdirAll(name, 0o755)
	}
	if !mode.IsRegular() {
		return fmt.Errorf("release archive contains a link or special file: %q", rawName)
	}
	if dir := path.Dir(name); dir != "." {
		if err := x.root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	perm := os.FileMode(0o644)
	if mode&0o111 != 0 {
		perm = 0o755
	}
	file, err := x.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("could not unpack %q: %w", rawName, err)
	}
	defer file.Close()
	// Count what is really written; declared sizes can lie.
	left := x.limits.bytes - x.written
	n, err := io.Copy(file, io.LimitReader(body, left+1))
	x.written += n
	if err != nil {
		return err
	}
	if n > left {
		return errors.New("release archive is too large when unpacked")
	}
	return file.Close()
}

// extract unpacks a .zip or .tar.gz archive into the empty directory dir.
func extract(ctx context.Context, archive, name, dir string, bounds limits) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	x := &extractor{root: root, limits: bounds}
	switch {
	case strings.HasSuffix(name, ".zip"):
		reader, err := zip.OpenReader(archive)
		if err != nil {
			return errors.New("release archive is not a readable zip")
		}
		defer reader.Close()
		for _, entry := range reader.File {
			mode := entry.Mode()
			if strings.HasSuffix(entry.Name, "/") {
				mode |= os.ModeDir
			}
			body, err := entry.Open()
			if err != nil {
				return err
			}
			if mode&os.ModeSymlink != 0 {
				rawTarget, readErr := io.ReadAll(io.LimitReader(body, maxSymlinkTargetBytes+1))
				body.Close()
				if readErr != nil {
					return readErr
				}
				if len(rawTarget) > maxSymlinkTargetBytes {
					return fmt.Errorf("release archive symlink target is too long: %q", entry.Name)
				}
				if err := x.addSymlink(ctx, entry.Name, string(rawTarget)); err != nil {
					return err
				}
				continue
			}
			err = x.add(ctx, entry.Name, mode, body)
			body.Close()
			if err != nil {
				return err
			}
		}
		return x.applySymlinks(ctx)
	case strings.HasSuffix(name, ".tar.gz"):
		file, err := os.Open(archive)
		if err != nil {
			return err
		}
		defer file.Close()
		zipped, err := gzip.NewReader(file)
		if err != nil {
			return errors.New("release archive is not a readable tar.gz")
		}
		defer zipped.Close()
		reader := tar.NewReader(zipped)
		for {
			header, err := reader.Next()
			if errors.Is(err, io.EOF) {
				return x.applySymlinks(ctx)
			}
			if err != nil {
				return errors.New("release archive is damaged")
			}
			if header.Typeflag == tar.TypeSymlink {
				if err := x.addSymlink(ctx, header.Name, header.Linkname); err != nil {
					return err
				}
				continue
			}
			mode := header.FileInfo().Mode()
			switch header.Typeflag {
			case tar.TypeReg, tar.TypeDir:
			default:
				mode |= os.ModeIrregular
			}
			if err := x.add(ctx, header.Name, mode, reader); err != nil {
				return err
			}
		}
	}
	return errors.New("Edzet cannot install " + name + " itself; download it from the release page")
}
