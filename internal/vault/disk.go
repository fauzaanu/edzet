package vault

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/legacy"
	"github.com/google/uuid"
)

type Disk struct {
	Path string
	root *os.Root
}

func Open(path string) (*Disk, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return nil, err
	}
	return &Disk{Path: canonical, root: root}, nil
}

func (d *Disk) SameRoot(path string) bool {
	if path == d.Path {
		return true
	}
	opened, err := d.root.Stat(".")
	if err != nil {
		return false
	}
	other, err := os.Stat(path)
	return err == nil && os.SameFile(opened, other)
}

func (d *Disk) Close() error { return d.root.Close() }

// checked rejects traversal and symlinks even if they resolve inside the root.
func (d *Disk) checked(path string) (fs.FileInfo, error) {
	native := filepath.FromSlash(path)
	if !filepath.IsLocal(path) || native == "." || filepath.Clean(path) != native {
		return nil, fmt.Errorf("invalid vault path %q", path)
	}
	var name string
	var info fs.FileInfo
	for _, part := range strings.Split(native, string(filepath.Separator)) {
		name = filepath.Join(name, part)
		var err error
		info, err = d.root.Lstat(name)
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("symlink in vault path %q", name)
		}
	}
	return info, nil
}

func (d *Disk) Read(path string) ([]byte, error) {
	info, err := d.checked(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file: %s", path)
	}
	return d.root.ReadFile(filepath.FromSlash(path))
}

// StagedWrite holds a temporary file that has already been written and fsynced
// inside the vault root. Callers can stage bytes outside a database write
// transaction and then Publish via a single atomic Rename or Link.
type StagedWrite struct {
	disk   *Disk
	temp   string
	native string
	create bool
	done   bool
}

// Publish atomically moves or links the staged temp file to its destination
// path. Calling Abort after a successful Publish is a no-op.
func (s *StagedWrite) Publish() error {
	if s == nil || s.done {
		return fmt.Errorf("staged write is no longer active")
	}
	if s.create {
		err := s.disk.root.Link(s.temp, s.native)
		_ = s.disk.root.Remove(s.temp)
		s.done = true
		return err
	}
	err := s.disk.root.Rename(s.temp, s.native)
	if err == nil {
		s.done = true
	}
	return err
}

// Abort removes an unpublished temporary file. Safe to call multiple times.
func (s *StagedWrite) Abort() error {
	if s == nil || s.done {
		return nil
	}
	s.done = true
	err := s.disk.root.Remove(s.temp)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (d *Disk) stageTemp(native string, mode fs.FileMode, data []byte, create bool) (*StagedWrite, error) {
	temp := filepath.Join(filepath.Dir(native), ".edzet-write-"+uuid.NewString())
	file, err := d.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return nil, err
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		_ = d.root.Remove(temp)
		return nil, err
	}
	return &StagedWrite{disk: d, temp: temp, native: native, create: create}, nil
}

// StageWrite validates path, writes data to a hidden temp file in the target
// directory, and fsyncs it without publishing it to path yet.
func (d *Disk) StageWrite(path string, data []byte, create bool) (*StagedWrite, error) {
	native := filepath.FromSlash(path)
	mode := fs.FileMode(0600)
	info, err := d.checked(path)
	switch {
	case err == nil && create:
		return nil, fs.ErrExist
	case err == nil && info.Mode().IsRegular():
		mode = info.Mode().Perm()
	case create && errors.Is(err, fs.ErrNotExist):
	default:
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("expected a regular file: %s", path)
	}
	return d.stageTemp(native, mode, data, create)
}

// StageWriteForRename validates path's parent directory and stages data to a
// hidden temp file using modeSource's permissions, ready to atomically replace
// path after modeSource is renamed to path.
func (d *Disk) StageWriteForRename(path, modeSource string, data []byte) (*StagedWrite, error) {
	native := filepath.FromSlash(path)
	if !filepath.IsLocal(path) || native == "." || filepath.Clean(path) != native {
		return nil, fmt.Errorf("invalid vault path %q", path)
	}
	if dir := filepath.ToSlash(filepath.Dir(native)); dir != "." {
		info, err := d.checked(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("expected a directory: %s", dir)
		}
	}
	mode := fs.FileMode(0600)
	if srcInfo, err := d.checked(modeSource); err != nil {
		return nil, err
	} else if srcInfo.Mode().IsRegular() {
		mode = srcInfo.Mode().Perm()
	}
	return d.stageTemp(native, mode, data, false)
}

func (d *Disk) Write(path string, data []byte, create bool) error {
	return d.write(path, data, create, nil)
}

func (d *Disk) write(path string, data []byte, create bool, beforePublish func() error) error {
	staged, err := d.StageWrite(path, data, create)
	if err != nil {
		return err
	}
	defer staged.Abort()
	if beforePublish != nil {
		if err := beforePublish(); err != nil {
			return err
		}
	}
	return staged.Publish()
}

func (d *Disk) Mkdir(path string) error {
	if _, err := d.checked(path); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return fs.ErrExist
		}
		return err
	}
	return d.root.Mkdir(filepath.FromSlash(path), 0755)
}

func (d *Disk) Rename(from, to string) error {
	source, err := d.checked(from)
	if err != nil {
		return err
	}
	nativeFrom := filepath.FromSlash(from)
	nativeTo := filepath.FromSlash(to)
	if target, err := d.checked(to); err == nil {
		// Case-only renames on case-insensitive volumes resolve to the same
		// entry. Distinct hard links still count as occupied destinations.
		if !strings.EqualFold(nativeFrom, nativeTo) || !os.SameFile(source, target) {
			return fs.ErrExist
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return d.root.Rename(nativeFrom, nativeTo)
}

func (d *Disk) Remove(path string) error {
	if _, err := d.checked(path); err != nil {
		return err
	}
	return d.root.Remove(filepath.FromSlash(path))
}

func (d *Disk) PurgeStaged(path string) error {
	if filepath.Base(path) != path || !strings.HasPrefix(path, ".edzet-delete-") {
		return fmt.Errorf("invalid staged removal path")
	}
	return d.root.RemoveAll(path)
}

func SafeName(name, fallback string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || unicode.IsControl(r) {
			return '-'
		}
		return r
	}, name)
	name = strings.Trim(name, ". ")
	if name == "" {
		return fallback
	}
	if len(name) > 200 {
		end := 200
		for !utf8.RuneStart(name[end]) {
			end--
		}
		name = name[:end]
	}
	return name
}

func (d *Disk) Available(parent, base, extension, current string) (string, error) {
	for suffix := 1; ; suffix++ {
		name := base + extension
		if suffix > 1 {
			name = fmt.Sprintf("%s %d%s", base, suffix, extension)
		}
		path := filepath.ToSlash(filepath.Join(parent, name))
		info, err := d.checked(path)
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			// An occupied symlink is never a destination.
			if link, statErr := d.root.Lstat(filepath.FromSlash(path)); statErr == nil && link.Mode()&fs.ModeSymlink != 0 {
				continue
			}
			return "", err
		}
		if current != "" && strings.EqualFold(path, current) {
			if old, err := d.checked(current); err == nil && os.SameFile(old, info) {
				return path, nil
			}
		}
	}
}

type Entry struct {
	Path      string
	Key       string
	Directory bool
	Hash      string
	File      File
}

func Hash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func (d *Disk) Key(path string) (string, error) {
	info, err := d.checked(path)
	if err != nil {
		return "", err
	}
	return d.fileKey(filepath.FromSlash(path), info), nil
}

func (d *Disk) Scan() ([]Entry, error) {
	root := d.root.FS()
	children, err := fs.ReadDir(root, ".")
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, child := range children {
		name := child.Name()
		if !child.IsDir() {
			entries, err = d.scanDocument(entries, name, child)
			if err != nil {
				return nil, err
			}
			continue
		}
		if hiddenDirectory(name) {
			continue
		}
		files, err := fs.ReadDir(root, name)
		if err != nil {
			return nil, err
		}
		var documents []Entry
		for _, file := range files {
			documents, err = d.scanDocument(documents, filepath.ToSlash(filepath.Join(name, file.Name())), file)
			if err != nil {
				return nil, err
			}
		}
		if len(documents) == 0 {
			continue
		}
		key, err := d.Key(name)
		if err != nil {
			return nil, err
		}
		entries = append(entries, Entry{Path: name, Key: key, Directory: true})
		entries = append(entries, documents...)
	}
	return entries, nil
}

// hiddenDirectory skips Git's folder and the app's own staging folders,
// including those older versions left behind.
func hiddenDirectory(name string) bool {
	return name == ".git" || slices.ContainsFunc([]string{".edzet-", legacy.StagingPrefix, ".dives-"},
		func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}

// CountDocuments counts the documents Scan would list, from directory names
// alone, so a folder card can show its size without reading every file.
func (d *Disk) CountDocuments() (int, error) {
	root := d.root.FS()
	children, err := fs.ReadDir(root, ".")
	if err != nil {
		return 0, err
	}
	count := 0
	for _, child := range children {
		name := child.Name()
		if !child.IsDir() {
			if child.Type().IsRegular() && IsDocument(name) {
				count++
			}
			continue
		}
		if hiddenDirectory(name) {
			continue
		}
		files, err := fs.ReadDir(root, name)
		if err != nil {
			return 0, err
		}
		for _, file := range files {
			if file.Type().IsRegular() && IsDocument(file.Name()) {
				count++
			}
		}
	}
	return count, nil
}

func (d *Disk) scanDocument(entries []Entry, path string, entry fs.DirEntry) ([]Entry, error) {
	if !entry.Type().IsRegular() || !IsDocument(path) {
		return entries, nil
	}
	document, err := d.ReadEntry(path)
	if err != nil {
		return nil, err
	}
	return append(entries, document), nil
}

// ReadEntry reads, parses and hashes one document. The path is checked once
// and the file key comes from that same check.
func (d *Disk) ReadEntry(path string) (Entry, error) {
	info, err := d.checked(path)
	if err != nil {
		return Entry{}, err
	}
	if !info.Mode().IsRegular() {
		return Entry{}, fmt.Errorf("expected a regular file: %s", path)
	}
	native := filepath.FromSlash(path)
	data, err := d.root.ReadFile(native)
	if err != nil {
		return Entry{}, err
	}
	file, err := Parse(path, data)
	if err != nil {
		return Entry{}, err
	}
	return Entry{Path: path, Key: d.fileKey(native, info), Hash: Hash(data), File: file}, nil
}

// Meta describes a document or a folder from its directory entry alone: no
// content is read, parsed or hashed.
type Meta struct {
	Path      string
	Key       string
	Directory bool
	Size      int64
	// ModTime is the modification time in nanoseconds since the Unix epoch.
	ModTime int64
}

// ScanMeta lists what Scan would read, in the same order, without opening a
// document. It also lists folders that hold no document, and the vault root
// as ".", so a caller can tell from modification times alone that nothing
// was added, removed or renamed. Symlinks are skipped exactly as in Scan.
func (d *Disk) ScanMeta() ([]Meta, error) {
	rootInfo, err := d.root.Stat(".")
	if err != nil {
		return nil, err
	}
	root := d.root.FS()
	children, err := fs.ReadDir(root, ".")
	if err != nil {
		return nil, err
	}
	metas := []Meta{{Path: ".", Directory: true, ModTime: rootInfo.ModTime().UnixNano()}}
	document := func(path string, entry fs.DirEntry) error {
		if !entry.Type().IsRegular() || !IsDocument(path) {
			return nil
		}
		// The entry was just listed as a regular file inside a real folder
		// of the confined root, so its own lstat describes it. Reads still
		// check every path component.
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected a regular file: %s", path)
		}
		metas = append(metas, Meta{Path: path, Key: d.fileKey(filepath.FromSlash(path), info), Size: info.Size(), ModTime: info.ModTime().UnixNano()})
		return nil
	}
	for _, child := range children {
		name := child.Name()
		if !child.IsDir() {
			if err := document(name, child); err != nil {
				return nil, err
			}
			continue
		}
		if hiddenDirectory(name) {
			continue
		}
		info, err := d.checked(name)
		if err != nil {
			return nil, err
		}
		metas = append(metas, Meta{Path: name, Key: d.fileKey(name, info), Directory: true, ModTime: info.ModTime().UnixNano()})
		files, err := fs.ReadDir(root, name)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			if err := document(filepath.ToSlash(filepath.Join(name, file.Name())), file); err != nil {
				return nil, err
			}
		}
	}
	return metas, nil
}
