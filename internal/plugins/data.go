package plugins

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"edzet/internal/legacy"
	"edzet/internal/model"
)

// Every plugin owns two private folders and nothing else on the disk:
//
//	vault scope:  <vaultRoot>/.edzet/plugins/<pluginId>/
//	global scope: <appData>/plugins-data/<pluginId>/
//
// Each call names the plugin by its session alone, opens that one folder as
// an os.Root, and works on a validated relative path inside it. Heavy files
// such as speech models live here, never in the vault's assets folder.

const (
	// StoragePermission is the manifest permission plugin data needs.
	StoragePermission = "storage"

	dataPrefix          = IOPrefix + "data/"
	globalDataDirectory = "plugins-data"
	// dataTempPrefix names the unfinished files of atomic writes. Plugins can
	// neither name nor see them.
	dataTempPrefix   = ".edzet-tmp-"
	maxDataPathBytes = 1024
	maxDataSegment   = 255
	dataCopyBuffer   = 256 << 10
	// A chunked upload nobody continued for this long is dropped.
	dataUploadIdle       = 10 * time.Minute
	maxUploadsPerPlugin  = 4
	dataErrorHeader      = "X-Edzet-Data-Error"
	dataProgressInterval = 200 * time.Millisecond

	// ErrDataQuota is the code of a write the plugin's disk quota refused.
	ErrDataQuota model.ErrorCode = "quota_exceeded"
	// ErrDataChecksum is the code of a file that did not match its SHA-256.
	ErrDataChecksum model.ErrorCode = "checksum_mismatch"
)

// DataQuota caps the disk one plugin may use.
type DataQuota struct {
	// MaxVaultBytes is per plugin per vault; MaxGlobalBytes is per plugin.
	MaxVaultBytes  int64
	MaxGlobalBytes int64
	// MaxFileCount counts files and folders per scope per plugin.
	MaxFileCount int
	MaxPathDepth int
}

// DefaultDataQuota leaves room for a large speech model in the global scope.
func DefaultDataQuota() DataQuota {
	return DataQuota{MaxVaultBytes: 512 << 20, MaxGlobalBytes: 4 << 30, MaxFileCount: 10000, MaxPathDepth: 16}
}

// DataEntry is one file or folder of a plugin's data.
type DataEntry struct {
	Path       string `json:"path"`
	IsDir      bool   `json:"isDir"`
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modifiedAt"`
}

// DataUsage is what a plugin uses of one scope.
type DataUsage struct {
	UsedBytes  int64 `json:"usedBytes"`
	QuotaBytes int64 `json:"quotaBytes"`
	FileCount  int   `json:"fileCount"`
}

// DataWriteResult describes a finished write.
type DataWriteResult struct {
	Entry  DataEntry `json:"entry"`
	SHA256 string    `json:"sha256"`
}

// scopeUsage is the measured use of one plugin in one scope. reserved is what
// writes in flight have put into temporary files so far.
type scopeUsage struct {
	mu       sync.Mutex
	measured bool
	used     int64
	entries  int
	reserved int64
	writers  int
}

var dataCopyPool = sync.Pool{
	New: func() any {
		buf := make([]byte, dataCopyBuffer)
		return &buf
	},
}

type dataUpload struct {
	pluginID string
	// mu serializes the chunks of one upload.
	mu    sync.Mutex
	write *dataWrite
	timer *time.Timer
	stop  func() bool
}

// DataStore is the confined file storage of plugins.
type DataStore struct {
	sessions  *SessionManager
	globalDir string
	// vault returns the open vault folder, or "".
	vault func() string
	quota DataQuota

	mu      sync.Mutex
	usage   map[string]*scopeUsage
	uploads map[string]*dataUpload
}

// NewDataStore keeps global data under appData/plugins-data and vault data in
// the folder vault returns.
func NewDataStore(sessions *SessionManager, appData string, vault func() string, quota DataQuota) *DataStore {
	return &DataStore{sessions: sessions, globalDir: filepath.Join(appData, globalDataDirectory), vault: vault, quota: quota,
		usage: map[string]*scopeUsage{}, uploads: map[string]*dataUpload{}}
}

// SetQuota replaces the quota. Tests use it to hit the limits quickly.
func (d *DataStore) SetQuota(quota DataQuota) {
	d.mu.Lock()
	d.quota = quota
	d.mu.Unlock()
}

func (d *DataStore) limits() DataQuota {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.quota
}

func dataFailure(code model.ErrorCode, message string) error {
	return &model.Error{Code: code, Message: message}
}

var errDataMissing = dataFailure(model.ErrNotFound, "the file does not exist")

// windowsDevices are names Windows reserves in every folder.
var windowsDevices = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true}

// cleanDataPath accepts a slash-separated path that stays inside the plugin's
// folder on every platform. "" names the folder itself where allowRoot is set.
func cleanDataPath(raw string, quota DataQuota, allowRoot bool) (string, error) {
	if raw == "" || raw == "." {
		if allowRoot {
			return ".", nil
		}
		return "", invalid("a data path is required")
	}
	refused := invalid("the data path is not allowed: use a relative path such as models/base.bin")
	if len(raw) > maxDataPathBytes || !utf8.ValidString(raw) || strings.HasPrefix(raw, "/") ||
		strings.ContainsAny(raw, "\\:*?\"<>|\x7f") || !filepath.IsLocal(raw) || raw != path.Clean(raw) {
		return "", refused
	}
	for _, char := range raw {
		if char < 0x20 {
			return "", refused
		}
	}
	segments := strings.Split(raw, "/")
	// Only api.db may operate on SQLite files and their journals.
	if strings.EqualFold(segments[0], "db") {
		return "", invalid("the db folder is reserved for plugin databases")
	}
	if quota.MaxPathDepth > 0 && len(segments) > quota.MaxPathDepth {
		return "", invalid("the data path is nested too deeply")
	}
	for _, segment := range segments {
		lower := strings.ToLower(segment)
		base, _, _ := strings.Cut(lower, ".")
		if segment == "" || segment == "." || segment == ".." || len(segment) > maxDataSegment ||
			strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ") || strings.HasPrefix(segment, " ") ||
			strings.HasPrefix(lower, dataTempPrefix) || windowsDevices[base] {
			return "", refused
		}
	}
	// The vault scope is also where a vault's own plugins are found, so a
	// plugin can never write a manifest there.
	if lower := strings.ToLower(segments[0]); len(segments) == 1 && (lower == ManifestName || lower == legacy.PluginManifest) {
		return "", refused
	}
	return raw, nil
}

// enterDir opens one real folder below root. A link or a file in its place is
// refused, so a plugin's folder can never be redirected to another plugin's.
func enterDir(root *os.Root, name string, create bool) (*os.Root, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		if !create {
			return nil, errDataMissing
		}
		if err = root.Mkdir(name, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, dataFailure(model.ErrUnavailable, "the plugin data folder could not be created")
		}
		info, err = root.Lstat(name)
	}
	if err != nil {
		return nil, dataFailure(model.ErrUnavailable, "the plugin data folder is unavailable")
	}
	if !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
		return nil, dataFailure(model.ErrUnavailable, "the plugin data folder is not a real folder")
	}
	next, err := root.OpenRoot(name)
	if err != nil {
		return nil, dataFailure(model.ErrUnavailable, "the plugin data folder is unavailable")
	}
	return next, nil
}

// jail is the opened folder of one plugin in one scope.
type jail struct {
	root  *os.Root
	state *scopeUsage
	max   int64
	quota DataQuota
}

// open returns the calling plugin's folder in scope. With create unset it
// answers errDataMissing while the plugin has stored nothing yet.
func (d *DataStore) open(session *PluginSession, scope string, create bool) (*jail, error) {
	if session == nil || !ValidID(session.PluginID) {
		return nil, sessionRefused("plugin session is not valid")
	}
	if !session.HasPermission(StoragePermission) {
		return nil, sessionRefused("plugin " + session.PluginID + ` needs the "storage" permission`)
	}
	quota := d.limits()
	var steps []string
	var base string
	result := &jail{quota: quota}
	switch scope {
	case ScopeGlobal:
		base, result.max = d.globalDir, quota.MaxGlobalBytes
		if create {
			if err := os.MkdirAll(base, 0700); err != nil {
				return nil, dataFailure(model.ErrUnavailable, "the plugin data folder could not be created")
			}
		}
	case ScopeVault:
		if base = d.vault(); base == "" {
			return nil, invalid("no vault is open, so there is no vault data")
		}
		steps, result.max = []string{vaultConfigDir, vaultPluginsDir}, quota.MaxVaultBytes
	default:
		return nil, invalid(`the data scope must be "vault" or "global"`)
	}
	root, err := os.OpenRoot(base)
	if errors.Is(err, fs.ErrNotExist) && !create {
		return nil, errDataMissing
	}
	if err != nil {
		return nil, dataFailure(model.ErrUnavailable, "the plugin data folder is unavailable")
	}
	for _, step := range append(steps, session.PluginID) {
		next, err := enterDir(root, step, create)
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	key := scope + "\x00" + base + "\x00" + session.PluginID
	d.mu.Lock()
	if result.state = d.usage[key]; result.state == nil {
		result.state = &scopeUsage{}
		d.usage[key] = result.state
	}
	d.mu.Unlock()
	result.root = root
	return result, nil
}

func (j *jail) close() { _ = j.root.Close() }

func isDataTemp(name string) bool { return strings.HasPrefix(strings.ToLower(name), dataTempPrefix) }

// maxBytes validates session, permission, and scope and returns the byte quota
// for that scope without touching the disk.
func (d *DataStore) maxBytes(session *PluginSession, scope string) (int64, error) {
	if session == nil || !ValidID(session.PluginID) {
		return 0, sessionRefused("plugin session is not valid")
	}
	if !session.HasPermission(StoragePermission) {
		return 0, sessionRefused("plugin " + session.PluginID + ` needs the "storage" permission`)
	}
	quota := d.limits()
	switch scope {
	case ScopeGlobal:
		return quota.MaxGlobalBytes, nil
	case ScopeVault:
		if d.vault() == "" {
			return 0, invalid("no vault is open, so there is no vault data")
		}
		return quota.MaxVaultBytes, nil
	default:
		return 0, invalid(`the data scope must be "vault" or "global"`)
	}
}

// measure walks the folder when no write is in flight, and removes the
// temporary files an earlier crash left behind. The caller holds state.mu.
func (j *jail) measure() {
	if j.state.writers > 0 {
		return
	}
	var used int64
	entries := 0
	var stale []string
	_ = fs.WalkDir(j.root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return nil
		}
		if strings.EqualFold(name, "db") && entry.IsDir() {
			return fs.SkipDir
		}
		if isDataTemp(entry.Name()) && !entry.IsDir() {
			stale = append(stale, name)
			return nil
		}
		entries++
		if entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				used += info.Size()
			}
		}
		return nil
	})
	for _, name := range stale {
		_ = j.root.Remove(filepath.FromSlash(name))
	}
	j.state.used, j.state.entries, j.state.reserved, j.state.measured = used, entries, 0, true
}

// ensureMeasured runs measure lazily once per scope (or after a recursive
// remove invalidated the incremental counters). The caller holds state.mu.
func (j *jail) ensureMeasured() {
	if j.state.measured || j.state.writers > 0 {
		return
	}
	j.measure()
}

// countMissingDirs returns how many new directory entries MkdirAll(rel) will
// create inside root.
func countMissingDirs(root *os.Root, rel string) int {
	if rel == "" || rel == "." {
		return 0
	}
	segments := strings.Split(rel, "/")
	for i := range segments {
		if _, err := root.Lstat(filepath.FromSlash(strings.Join(segments[:i+1], "/"))); errors.Is(err, fs.ErrNotExist) {
			return len(segments) - i
		}
	}
	return 0
}

// noLinks refuses a path that crosses or names a symbolic link, or that goes
// through a file. os.Root already stops a link from leaving the folder.
func (j *jail) noLinks(rel string) error {
	if rel == "." {
		return nil
	}
	segments := strings.Split(rel, "/")
	for index := range segments {
		info, err := j.root.Lstat(filepath.FromSlash(strings.Join(segments[:index+1], "/")))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return dataFailure(model.ErrUnavailable, "the plugin data could not be read")
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return invalid("the data path is not allowed: it crosses a link")
		}
		if index < len(segments)-1 && !info.IsDir() {
			return invalid("the data path goes through a file")
		}
	}
	return nil
}

func dataEntry(rel string, info fs.FileInfo) DataEntry {
	entry := DataEntry{Path: rel, IsDir: info.IsDir(), ModifiedAt: info.ModTime().UTC().Format(time.RFC3339)}
	if info.Mode().IsRegular() {
		entry.Size = info.Size()
	}
	return entry
}

// resolve opens the plugin's folder and validates one path in it.
func (d *DataStore) resolve(session *PluginSession, scope, raw string, create, allowRoot bool) (*jail, string, error) {
	rel, err := cleanDataPath(raw, d.limits(), allowRoot)
	if err != nil {
		// A plugin without the permission learns nothing about paths.
		if session == nil || !session.HasPermission(StoragePermission) {
			_, err = d.open(session, scope, false)
		}
		return nil, "", err
	}
	j, err := d.open(session, scope, create)
	if err != nil {
		return nil, "", err
	}
	if err := j.noLinks(rel); err != nil {
		j.close()
		return nil, "", err
	}
	return j, rel, nil
}

// Stat describes one file or folder, or returns nil when there is none.
func (d *DataStore) Stat(session *PluginSession, scope, raw string) (*DataEntry, error) {
	j, rel, err := d.resolve(session, scope, raw, false, false)
	if err == errDataMissing {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer j.close()
	info, err := j.root.Lstat(filepath.FromSlash(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, dataFailure(model.ErrUnavailable, "the plugin data could not be read")
	}
	entry := dataEntry(rel, info)
	return &entry, nil
}

// List returns the entries of a folder, sorted by path. "" lists the top.
func (d *DataStore) List(session *PluginSession, scope, raw string, recursive bool) ([]DataEntry, error) {
	entries := []DataEntry{}
	j, rel, err := d.resolve(session, scope, raw, false, true)
	if err == errDataMissing {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	defer j.close()
	info, err := j.root.Lstat(filepath.FromSlash(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return entries, nil
	}
	if err != nil || !info.IsDir() {
		return nil, invalid("the data path is not a folder")
	}
	err = fs.WalkDir(j.root.FS(), rel, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == rel {
			return nil
		}
		if strings.EqualFold(name, "db") && entry.IsDir() {
			return fs.SkipDir
		}
		if entry.Type()&fs.ModeSymlink != 0 || isDataTemp(entry.Name()) {
			return nil
		}
		if info, err := entry.Info(); err == nil {
			entries = append(entries, dataEntry(name, info))
		}
		if entry.IsDir() && !recursive {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, dataFailure(model.ErrUnavailable, "the plugin data could not be listed")
	}
	slices.SortFunc(entries, func(a, b DataEntry) int { return strings.Compare(a.Path, b.Path) })
	return entries, nil
}

// Usage reports the disk a plugin uses in one scope, and its quota.
func (d *DataStore) Usage(session *PluginSession, scope string) (DataUsage, error) {
	j, err := d.open(session, scope, false)
	if err == errDataMissing {
		quota := d.limits()
		if scope == ScopeVault {
			return DataUsage{QuotaBytes: quota.MaxVaultBytes}, nil
		}
		return DataUsage{QuotaBytes: quota.MaxGlobalBytes}, nil
	}
	if err != nil {
		return DataUsage{}, err
	}
	defer j.close()
	j.state.mu.Lock()
	defer j.state.mu.Unlock()
	j.measure()
	return DataUsage{UsedBytes: j.state.used + j.state.reserved, QuotaBytes: j.max, FileCount: j.state.entries}, nil
}

// Mkdir creates a folder and the folders above it.
func (d *DataStore) Mkdir(session *PluginSession, scope, raw string) error {
	j, rel, err := d.resolve(session, scope, raw, true, false)
	if err != nil {
		return err
	}
	defer j.close()
	j.state.mu.Lock()
	defer j.state.mu.Unlock()
	j.ensureMeasured()
	created := countMissingDirs(j.root, rel)
	if created > 0 && j.quota.MaxFileCount > 0 && j.state.entries+j.state.writers+created > j.quota.MaxFileCount {
		return dataFailure(ErrDataQuota, "this plugin stores too many files")
	}
	if err := j.root.MkdirAll(filepath.FromSlash(rel), 0700); err != nil {
		if created > 0 {
			j.state.measured = false
		}
		return invalid("the folder could not be created")
	}
	if created > 0 && j.state.measured {
		j.state.entries += created
	}
	return nil
}

// Remove deletes a file, or a folder: an empty one, or with recursive
// everything in it. Removing what is not there succeeds.
func (d *DataStore) Remove(session *PluginSession, scope, raw string, recursive bool) error {
	rel, err := cleanDataPath(raw, d.limits(), false)
	if err != nil {
		if session == nil || !session.HasPermission(StoragePermission) {
			_, err = d.open(session, scope, false)
		}
		return err
	}
	j, err := d.open(session, scope, false)
	if err == errDataMissing {
		return nil
	}
	if err != nil {
		return err
	}
	defer j.close()
	// A link in the last place is removed itself; one on the way is refused.
	if parent := path.Dir(rel); parent != "." {
		if err := j.noLinks(parent); err != nil {
			return err
		}
		if info, err := j.root.Lstat(filepath.FromSlash(parent)); err == nil && !info.IsDir() {
			return nil
		}
	}
	name := filepath.FromSlash(rel)
	info, err := j.root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return dataFailure(model.ErrUnavailable, "the plugin data could not be removed")
	}
	if info.IsDir() && recursive {
		err = j.root.RemoveAll(name)
	} else if err = j.root.Remove(name); err != nil && info.IsDir() {
		return invalid("the folder is not empty; remove it with recursive")
	}
	if err != nil {
		return dataFailure(model.ErrUnavailable, "the plugin data could not be removed")
	}
	j.state.mu.Lock()
	if j.state.measured {
		if info.IsDir() && recursive {
			j.state.measured = false
		} else {
			j.state.entries--
			if info.Mode().IsRegular() {
				j.state.used -= info.Size()
			}
			if j.state.entries < 0 || j.state.used < 0 {
				j.state.measured = false
			}
		}
	}
	j.state.mu.Unlock()
	return nil
}

// Rename moves a file or folder inside the same scope. It never replaces.
func (d *DataStore) Rename(session *PluginSession, scope, from, to string) error {
	j, source, err := d.resolve(session, scope, from, false, false)
	if err != nil {
		return err
	}
	defer j.close()
	target, err := cleanDataPath(to, j.quota, false)
	if err != nil {
		return err
	}
	if err := j.noLinks(target); err != nil {
		return err
	}
	if _, err := j.root.Lstat(filepath.FromSlash(source)); err != nil {
		return errDataMissing
	}
	if _, err := j.root.Lstat(filepath.FromSlash(target)); err == nil {
		return dataFailure(model.ErrConflict, "something already exists at the new path")
	}
	if target == source || strings.HasPrefix(target, source+"/") {
		return invalid("a folder cannot move into itself")
	}
	j.state.mu.Lock()
	j.ensureMeasured()
	created := countMissingDirs(j.root, path.Dir(target))
	if created > 0 && j.quota.MaxFileCount > 0 && j.state.entries+j.state.writers+created > j.quota.MaxFileCount {
		j.state.mu.Unlock()
		return dataFailure(ErrDataQuota, "this plugin stores too many files")
	}
	if err := j.root.MkdirAll(filepath.FromSlash(path.Dir(target)), 0700); err != nil {
		if created > 0 {
			j.state.measured = false
		}
		j.state.mu.Unlock()
		return invalid("the folder could not be created")
	}
	if created > 0 && j.state.measured {
		j.state.entries += created
	}
	j.state.mu.Unlock()
	if err := j.root.Rename(filepath.FromSlash(source), filepath.FromSlash(target)); err != nil {
		return dataFailure(model.ErrUnavailable, "the plugin data could not be renamed")
	}
	return nil
}

// OpenFile opens one regular file for reading. The caller closes it.
func (d *DataStore) OpenFile(session *PluginSession, scope, raw string) (*os.File, fs.FileInfo, error) {
	j, rel, err := d.resolve(session, scope, raw, false, false)
	if err != nil {
		return nil, nil, err
	}
	defer j.close()
	file, err := j.root.Open(filepath.FromSlash(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, errDataMissing
	}
	if err != nil {
		return nil, nil, dataFailure(model.ErrUnavailable, "the file could not be opened")
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, nil, invalid("the data path is not a file")
	}
	return file, info, nil
}

// ---- Atomic, quota-checked writes ----

// dataWrite is one file being written to a temporary sibling. Commit renames
// it into place; Abort removes it. Either one ends the write.
type dataWrite struct {
	jail    *jail
	rel     string
	temp    string
	file    *os.File
	hash    hash.Hash
	credit  int64
	isNew   bool
	written int64
	once    sync.Once
}

// beginWrite reserves a file slot and creates the temporary file.
func (d *DataStore) beginWrite(session *PluginSession, scope, raw string) (*dataWrite, error) {
	j, rel, err := d.resolve(session, scope, raw, true, false)
	if err != nil {
		return nil, err
	}
	name := filepath.FromSlash(rel)
	var credit int64
	info, statErr := j.root.Lstat(name)
	isNew := statErr != nil
	switch {
	case statErr == nil && info.IsDir():
		j.close()
		return nil, invalid("the data path is a folder")
	case statErr == nil:
		// The file this write replaces no longer counts once it is done.
		credit = info.Size()
	}
	dir := path.Dir(rel)
	j.state.mu.Lock()
	j.ensureMeasured()
	createdDirs := countMissingDirs(j.root, dir)
	needed := createdDirs
	if isNew {
		needed++
	}
	if needed > 0 && j.quota.MaxFileCount > 0 && j.state.entries+j.state.writers+needed > j.quota.MaxFileCount {
		j.state.mu.Unlock()
		j.close()
		return nil, dataFailure(ErrDataQuota, "this plugin stores too many files")
	}
	if createdDirs > 0 {
		if err := j.root.MkdirAll(filepath.FromSlash(dir), 0700); err != nil {
			j.state.measured = false
			j.state.mu.Unlock()
			j.close()
			return nil, dataFailure(model.ErrUnavailable, "the folder could not be created")
		}
		if j.state.measured {
			j.state.entries += createdDirs
		}
	}
	j.state.writers++
	if j.state.writers > 1 {
		// Concurrent writers in the same scope can target the same path,
		// so re-measure lazily on the next quota check instead of drifting.
		j.state.measured = false
	}
	j.state.mu.Unlock()
	write := &dataWrite{jail: j, rel: rel, hash: sha256.New(), credit: credit, isNew: isNew}
	fail := func(message string) (*dataWrite, error) {
		write.Abort()
		return nil, dataFailure(model.ErrUnavailable, message)
	}
	suffix := make([]byte, 12)
	if _, err := rand.Read(suffix); err != nil {
		return fail("the file could not be written")
	}
	temp := path.Join(dir, dataTempPrefix+hex.EncodeToString(suffix))
	file, err := j.root.OpenFile(filepath.FromSlash(temp), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fail("the file could not be written")
	}
	write.temp, write.file = temp, file
	return write, nil
}

// Write appends to the temporary file, refusing the byte that would pass the quota.
func (w *dataWrite) Write(data []byte) (int, error) {
	size := int64(len(data))
	state := w.jail.state
	state.mu.Lock()
	if state.used+state.reserved+size-w.credit > w.jail.max {
		state.mu.Unlock()
		return 0, dataFailure(ErrDataQuota, "this plugin's storage is full")
	}
	state.reserved += size
	w.written += size
	state.mu.Unlock()
	n, err := w.file.Write(data)
	w.hash.Write(data[:n])
	if err != nil {
		return n, dataFailure(model.ErrUnavailable, "the file could not be written")
	}
	return n, nil
}

// end releases the reservation. committed says the file is now in place.
func (w *dataWrite) end(committed bool) {
	state := w.jail.state
	state.mu.Lock()
	state.reserved -= w.written
	if committed {
		state.used += w.written - w.credit
		if w.isNew && state.measured {
			state.entries++
		}
		if state.used < 0 {
			state.measured = false
		}
	}
	state.writers--
	state.mu.Unlock()
	w.jail.close()
}

// Abort drops the write and its temporary file.
func (w *dataWrite) Abort() {
	w.once.Do(func() {
		if w.file != nil {
			_ = w.file.Close()
			_ = w.jail.root.Remove(filepath.FromSlash(w.temp))
		}
		w.end(false)
	})
}

// Commit checks the optional SHA-256 and moves the file into place.
func (w *dataWrite) Commit(expectedSHA256 string) (DataWriteResult, error) {
	var result DataWriteResult
	err := errors.New("the write already ended")
	w.once.Do(func() {
		name, temp := filepath.FromSlash(w.rel), filepath.FromSlash(w.temp)
		sum := hex.EncodeToString(w.hash.Sum(nil))
		err = errors.Join(w.file.Sync(), w.file.Close())
		switch expected := strings.ToLower(strings.TrimSpace(expectedSHA256)); {
		case err != nil:
			err = dataFailure(model.ErrUnavailable, "the file could not be written")
		case expected != "" && expected != sum:
			err = dataFailure(ErrDataChecksum, "the file does not match its SHA-256 checksum")
		default:
			// The folders were checked when the write began; check again now.
			if err = w.jail.noLinks(w.rel); err == nil {
				if info, statErr := w.jail.root.Lstat(name); statErr == nil && info.IsDir() {
					err = invalid("the data path is a folder")
				} else if err = w.jail.root.Rename(temp, name); err != nil {
					err = dataFailure(model.ErrUnavailable, "the file could not be written")
				}
			}
		}
		if err != nil {
			_ = w.jail.root.Remove(temp)
			w.end(false)
			return
		}
		if info, statErr := w.jail.root.Lstat(name); statErr == nil {
			result = DataWriteResult{Entry: dataEntry(w.rel, info), SHA256: sum}
		}
		w.end(true)
	})
	return result, err
}

// validSHA256 accepts an empty checksum, which asks for no check.
func validSHA256(expected string) bool {
	expected = strings.TrimSpace(expected)
	decoded, err := hex.DecodeString(expected)
	return expected == "" || err == nil && len(decoded) == sha256.Size
}

// copyInto streams source into the write, stopping when ctx ends.
func copyInto(ctx context.Context, write *dataWrite, source io.Reader, progress func(int64)) error {
	bufPtr := dataCopyPool.Get().(*[]byte)
	defer dataCopyPool.Put(bufPtr)
	buffer := *bufPtr
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := source.Read(buffer)
		if n > 0 {
			if _, writeErr := write.Write(buffer[:n]); writeErr != nil {
				return writeErr
			}
			if progress != nil {
				progress(write.written)
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// Write streams source into one file of the calling plugin. The file appears
// whole or not at all: a failure, a full quota, a wrong checksum or the end
// of ctx or of the session leaves nothing behind.
func (d *DataStore) Write(ctx context.Context, session *PluginSession, scope, raw string, source io.Reader,
	expectedSHA256 string, progress func(int64)) (DataWriteResult, error) {
	if !validSHA256(expectedSHA256) {
		return DataWriteResult{}, invalid("the SHA-256 checksum is 64 hexadecimal characters")
	}
	write, err := d.beginWrite(session, scope, raw)
	if err != nil {
		return DataWriteResult{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(session.Ctx, cancel)()
	if err := copyInto(ctx, write, source, progress); err != nil {
		write.Abort()
		if session.Ctx.Err() != nil {
			return DataWriteResult{}, sessionRefused("the plugin was unloaded")
		}
		return DataWriteResult{}, err
	}
	return write.Commit(expectedSHA256)
}

// RemovePlugin deletes a removed plugin's global data, so a later plugin with
// the same id starts empty. Vault data stays with its vault.
func (d *DataStore) RemovePlugin(pluginID string) error {
	if !ValidID(pluginID) {
		return invalid("plugin id is not valid")
	}
	root, err := os.OpenRoot(d.globalDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return dataFailure(model.ErrUnavailable, "the plugin data could not be removed")
	}
	defer root.Close()
	if err := root.RemoveAll(pluginID); err != nil {
		return dataFailure(model.ErrUnavailable, "the plugin data could not be removed")
	}
	key := ScopeGlobal + "\x00" + d.globalDir + "\x00" + pluginID
	d.mu.Lock()
	delete(d.usage, key)
	d.mu.Unlock()
	return nil
}

// ---- Chunked uploads, for webviews that cannot stream a request body ----

// BeginUpload starts a write that arrives in several requests.
func (d *DataStore) BeginUpload(session *PluginSession, scope, raw string) (string, error) {
	d.mu.Lock()
	open := 0
	for _, upload := range d.uploads {
		if upload.pluginID == session.PluginID {
			open++
		}
	}
	d.mu.Unlock()
	if open >= maxUploadsPerPlugin {
		return "", dataFailure(model.ErrBusy, "this plugin has too many unfinished uploads")
	}
	write, err := d.beginWrite(session, scope, raw)
	if err != nil {
		return "", err
	}
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		write.Abort()
		return "", dataFailure(model.ErrUnavailable, "the upload could not be started")
	}
	id := hex.EncodeToString(token)
	upload := &dataUpload{pluginID: session.PluginID, write: write}
	drop := func() { d.dropUpload(id) }
	upload.timer = time.AfterFunc(dataUploadIdle, drop)
	// The upload ends with the plugin: on disable, reload and uninstall.
	upload.stop = context.AfterFunc(session.Ctx, drop)
	d.mu.Lock()
	d.uploads[id] = upload
	d.mu.Unlock()
	return id, nil
}

// takeUpload returns an upload only to the plugin that began it.
func (d *DataStore) takeUpload(session *PluginSession, id string, remove bool) (*dataUpload, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	upload := d.uploads[id]
	if upload == nil || upload.pluginID != session.PluginID {
		return nil, dataFailure(model.ErrNotFound, "the upload does not exist or has ended")
	}
	if remove {
		delete(d.uploads, id)
		upload.timer.Stop()
		upload.stop()
	}
	return upload, nil
}

func (d *DataStore) dropUpload(id string) {
	d.mu.Lock()
	upload := d.uploads[id]
	delete(d.uploads, id)
	d.mu.Unlock()
	if upload != nil {
		upload.timer.Stop()
		upload.stop()
		upload.mu.Lock()
		upload.write.Abort()
		upload.mu.Unlock()
	}
}

// AppendUpload adds the next chunk. offset must be the bytes received so far.
// A chunk that fails ends the whole upload.
func (d *DataStore) AppendUpload(ctx context.Context, session *PluginSession, id string, offset int64, chunk io.Reader) (int64, error) {
	upload, err := d.takeUpload(session, id, false)
	if err != nil {
		return 0, err
	}
	upload.mu.Lock()
	defer upload.mu.Unlock()
	if offset != upload.write.written {
		return upload.write.written, dataFailure(model.ErrConflict, "the upload chunk is out of order")
	}
	upload.timer.Reset(dataUploadIdle)
	if err := copyInto(ctx, upload.write, chunk, nil); err != nil {
		go d.dropUpload(id)
		if errors.Is(err, ErrDataQuota) {
			return 0, err
		}
		return 0, dataFailure(model.ErrUnavailable, "the upload was interrupted")
	}
	return upload.write.written, nil
}

// CommitUpload finishes an upload and puts the file in place.
func (d *DataStore) CommitUpload(session *PluginSession, id, expectedSHA256 string) (DataWriteResult, error) {
	upload, err := d.takeUpload(session, id, true)
	if err != nil {
		return DataWriteResult{}, err
	}
	upload.mu.Lock()
	defer upload.mu.Unlock()
	return upload.write.Commit(expectedSHA256)
}

// AbortUpload drops an upload of the calling plugin.
func (d *DataStore) AbortUpload(session *PluginSession, id string) {
	if _, err := d.takeUpload(session, id, false); err == nil {
		d.dropUpload(id)
	}
}

// ---- /edzet-plugin-io/data/{scope}/{path} ----

func dataStatus(err error) (int, string) {
	var typed *model.Error
	if !errors.As(err, &typed) {
		return http.StatusInternalServerError, "unavailable"
	}
	switch typed.Code {
	case model.ErrValidation:
		return http.StatusBadRequest, "invalid_path"
	case model.ErrNotFound:
		return http.StatusNotFound, "not_found"
	case model.ErrUnauthorized:
		return http.StatusUnauthorized, "unauthorized"
	case model.ErrConflict:
		return http.StatusConflict, "conflict"
	case model.ErrBusy:
		return http.StatusTooManyRequests, "busy"
	case ErrDataQuota:
		return http.StatusRequestEntityTooLarge, string(ErrDataQuota)
	case ErrDataChecksum:
		return http.StatusUnprocessableEntity, string(ErrDataChecksum)
	}
	return http.StatusServiceUnavailable, "unavailable"
}

func writeDataError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(dataErrorHeader, code)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message, "code": code})
}

func failData(w http.ResponseWriter, err error) {
	status, code := dataStatus(err)
	message := "the plugin data request failed"
	var typed *model.Error
	if errors.As(err, &typed) {
		message = typed.Message
	}
	writeDataError(w, status, code, message)
}

// Middleware serves /edzet-plugin-io/data/ and passes every other request
// on. Each request names its plugin by the session header alone, and needs
// the "storage" permission.
func (d *DataStore) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, dataPrefix)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		session, err := d.sessions.Resolve(r.Header.Get(SessionHeader))
		if err != nil {
			writeDataError(w, http.StatusUnauthorized, "unauthorized", "plugin session is not valid")
			return
		}
		if !session.HasPermission(StoragePermission) {
			writeDataError(w, http.StatusForbidden, "forbidden", "plugin "+session.PluginID+` needs the "storage" permission`)
			return
		}
		scope, rel, _ := strings.Cut(rest, "/")
		query := r.URL.Query()
		upload := query.Get("upload")
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			d.serveFile(w, r, session, scope, rel)
		case http.MethodPut:
			if upload != "" {
				offset, err := strconv.ParseInt(query.Get("offset"), 10, 64)
				if err != nil || offset < 0 {
					writeDataError(w, http.StatusBadRequest, "invalid_request", "an upload chunk needs its offset")
					return
				}
				written, err := d.AppendUpload(r.Context(), session, upload, offset, r.Body)
				if err != nil {
					failData(w, err)
					return
				}
				writeNetJSON(w, map[string]int64{"received": written})
				return
			}
			if quotaBytes, err := d.maxBytes(session, scope); err == nil && r.ContentLength > quotaBytes {
				failData(w, dataFailure(ErrDataQuota, "this plugin's storage is full"))
				return
			}
			result, err := d.Write(r.Context(), session, scope, rel, r.Body, query.Get("sha256"), nil)
			if err != nil {
				if r.Context().Err() != nil {
					return
				}
				var typed *model.Error
				if !errors.As(err, &typed) {
					err = dataFailure(model.ErrUnavailable, "the upload was interrupted")
				}
				failData(w, err)
				return
			}
			writeNetJSON(w, result)
		case http.MethodPost:
			switch {
			case upload == "start":
				id, err := d.BeginUpload(session, scope, rel)
				if err != nil {
					failData(w, err)
					return
				}
				writeNetJSON(w, map[string]string{"uploadId": id})
			case upload != "":
				result, err := d.CommitUpload(session, upload, query.Get("sha256"))
				if err != nil {
					failData(w, err)
					return
				}
				writeNetJSON(w, result)
			default:
				writeDataError(w, http.StatusBadRequest, "invalid_request", "the request is not valid")
			}
		case http.MethodDelete:
			if upload != "" {
				d.AbortUpload(session, upload)
			} else if err := d.Remove(session, scope, rel, query.Get("recursive") == "1"); err != nil {
				failData(w, err)
				return
			}
			writeNetJSON(w, map[string]bool{"ok": true})
		default:
			w.Header().Set("Allow", "GET, HEAD, PUT, POST, DELETE")
			writeDataError(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
		}
	})
}

// serveFile streams one file. http.ServeContent answers Range requests, so a
// plugin can read a large model in pieces without holding it in memory.
func (d *DataStore) serveFile(w http.ResponseWriter, r *http.Request, session *PluginSession, scope, rel string) {
	file, info, err := d.OpenFile(session, scope, rel)
	if err != nil {
		failData(w, err)
		return
	}
	defer file.Close()
	// Plugin data is never rendered as a page by the webview.
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", info.ModTime(), file)
}
