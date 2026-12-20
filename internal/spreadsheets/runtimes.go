package spreadsheets

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxRuntimeArchiveBytes  = 512 << 20 // 512 MiB download cap
	maxRuntimeExtractBytes  = 1 << 30   // 1 GiB extracted cap
	maxRuntimeExtractFiles  = 100_000
	runtimeInstallTimeout   = 10 * time.Minute
	libraryOperationTimeout = 10 * time.Minute
)

// LibraryStatus reports the allowlist metadata and install state of one library.
type LibraryStatus struct {
	ID          string `json:"id"`
	RuntimeID   string `json:"runtimeId"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Builtin     bool   `json:"builtin"`
	Installed   bool   `json:"installed"`
}

// RuntimeStatus reports the state of one script runtime and its whitelisted libraries.
type RuntimeStatus struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Version     string          `json:"version"`
	Description string          `json:"description"`
	Builtin     bool            `json:"builtin"`
	Installed   bool            `json:"installed"`
	Ready       bool            `json:"ready"`
	InstallDir  string          `json:"installDir,omitempty"`
	Error       string          `json:"error,omitempty"`
	Libraries   []LibraryStatus `json:"libraries"`
}

// ScriptRuntimeStatus is the full runtime inventory returned to the desktop UI.
type ScriptRuntimeStatus struct {
	RootDir  string          `json:"rootDir"`
	Platform string          `json:"platform"`
	Runtimes []RuntimeStatus `json:"runtimes"`
}

type runtimeManifest struct {
	RuntimeID   string   `json:"runtimeId"`
	Version     string   `json:"version"`
	Platform    string   `json:"platform"`
	SHA256      string   `json:"sha256,omitempty"`
	InstalledAt string   `json:"installedAt"`
	Libraries   []string `json:"libraries,omitempty"`
}

// RuntimeManagerOptions configures an Edzet-managed script runtime directory
// and optional test hooks.
type RuntimeManagerOptions struct {
	RootDir          string
	Platform         string // defaults to runtime.GOOS + "-" + runtime.GOARCH
	HTTPClient       *http.Client
	ArchiveResolver  func(runtimeID, platform string) (RuntimePlatformArchive, bool)
	ArchiveFetcher   func(ctx context.Context, archive RuntimePlatformArchive) (io.ReadCloser, error)
	LibraryInstaller func(ctx context.Context, runtimeDir string, spec LibrarySpec) error
	LibraryRemover   func(ctx context.Context, runtimeDir string, spec LibrarySpec) error
	SubprocessRunner func(ctx context.Context, req ScriptRequest, runtimeDir string) ScriptResult
	ScriptTimeout    time.Duration
}

// RuntimeManager installs, removes, inspects, and invokes Edzet-managed
// isolated script runtimes strictly under RootDir (<appDataDir>/runtimes).
// It never searches PATH or invokes host system python/pip/R/Rscript/go.
type RuntimeManager struct {
	mu               sync.Mutex
	rootDir          string
	platform         string
	httpClient       *http.Client
	archiveResolver  func(runtimeID, platform string) (RuntimePlatformArchive, bool)
	archiveFetcher   func(ctx context.Context, archive RuntimePlatformArchive) (io.ReadCloser, error)
	libraryInstaller func(ctx context.Context, runtimeDir string, spec LibrarySpec) error
	libraryRemover   func(ctx context.Context, runtimeDir string, spec LibrarySpec) error
	subprocessRunner func(ctx context.Context, req ScriptRequest, runtimeDir string) ScriptResult
	scriptTimeout    time.Duration
}

// NewRuntimeManager creates a manager rooted at opts.RootDir.
func NewRuntimeManager(opts RuntimeManagerOptions) *RuntimeManager {
	platform := strings.TrimSpace(opts.Platform)
	if platform == "" {
		platform = runtime.GOOS + "-" + runtime.GOARCH
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: runtimeInstallTimeout}
	}
	timeout := opts.ScriptTimeout
	if timeout <= 0 {
		timeout = defaultScriptTimeout
	}
	return &RuntimeManager{
		rootDir:          opts.RootDir,
		platform:         platform,
		httpClient:       client,
		archiveResolver:  opts.ArchiveResolver,
		archiveFetcher:   opts.ArchiveFetcher,
		libraryInstaller: opts.LibraryInstaller,
		libraryRemover:   opts.LibraryRemover,
		subprocessRunner: opts.SubprocessRunner,
		scriptTimeout:    timeout,
	}
}

// RootDir returns the managed runtimes root directory.
func (m *RuntimeManager) RootDir() string { return m.rootDir }

// RuntimeDir returns the isolated directory for one managed runtime.
func (m *RuntimeManager) RuntimeDir(runtimeID string) string {
	return filepath.Join(m.rootDir, runtimeID)
}

// Status returns the live status of Go, Python, and R runtimes plus every
// hardcoded allowlisted library.
func (m *RuntimeManager) Status(_ context.Context) ScriptRuntimeStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked()
}

func (m *RuntimeManager) statusLocked() ScriptRuntimeStatus {
	catalog := RuntimeCatalog()
	statuses := make([]RuntimeStatus, 0, len(catalog))
	for _, spec := range catalog {
		statuses = append(statuses, m.runtimeStatusLocked(spec))
	}
	return ScriptRuntimeStatus{
		RootDir:  m.rootDir,
		Platform: m.platform,
		Runtimes: statuses,
	}
}

func (m *RuntimeManager) runtimeStatusLocked(spec RuntimeSpec) RuntimeStatus {
	st := RuntimeStatus{
		ID:          spec.ID,
		Name:        spec.Name,
		Version:     spec.Version,
		Description: spec.Description,
		Builtin:     spec.Builtin,
		Libraries:   make([]LibraryStatus, 0, len(spec.Libraries)),
	}
	if spec.Builtin {
		st.Installed = true
		st.Ready = true
		for _, lib := range spec.Libraries {
			st.Libraries = append(st.Libraries, LibraryStatus{
				ID:          lib.ID,
				RuntimeID:   lib.RuntimeID,
				Name:        lib.Name,
				Version:     lib.Version,
				Description: lib.Description,
				Builtin:     true,
				Installed:   true,
			})
		}
		return st
	}

	dir := m.RuntimeDir(spec.ID)
	manifest, hasManifest := readRuntimeManifest(dir)
	binPath := m.runtimeBinaryPath(spec.ID, dir)
	installed := hasManifest && binPath != ""
	if installed {
		st.Installed = true
		st.Ready = true
		st.InstallDir = dir
	}

	installedLibs := make(map[string]bool, len(manifest.Libraries))
	for _, id := range manifest.Libraries {
		installedLibs[id] = true
	}
	for _, lib := range spec.Libraries {
		st.Libraries = append(st.Libraries, LibraryStatus{
			ID:          lib.ID,
			RuntimeID:   lib.RuntimeID,
			Name:        lib.Name,
			Version:     lib.Version,
			Description: lib.Description,
			Builtin:     lib.Builtin,
			Installed:   installed && installedLibs[lib.ID],
		})
	}
	return st
}

// InstallRuntime downloads, SHA-256 verifies, and extracts a pinned standalone
// runtime into <root>/<runtimeID>. Any checksum mismatch or extraction failure
// rolls back the staging directory cleanly.
func (m *RuntimeManager) InstallRuntime(ctx context.Context, runtimeID string) (ScriptRuntimeStatus, error) {
	spec, ok := LookupRuntimeSpec(runtimeID)
	if !ok {
		return ScriptRuntimeStatus{}, fmt.Errorf("%w: unknown runtime %q", ErrRuntimeValidation, runtimeID)
	}
	if spec.Builtin {
		return m.Status(ctx), nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(m.rootDir) == "" {
		return ScriptRuntimeStatus{}, fmt.Errorf("%w: runtime root directory is not configured", ErrRuntimeValidation)
	}
	archive, ok := m.resolveArchiveLocked(spec)
	if !ok {
		return ScriptRuntimeStatus{}, fmt.Errorf("%w: runtime %q is not supported on %s", ErrRuntimeValidation, runtimeID, m.platform)
	}
	if err := os.MkdirAll(m.rootDir, 0700); err != nil {
		return ScriptRuntimeStatus{}, fmt.Errorf("create runtimes directory: %w", err)
	}

	stageDir, err := os.MkdirTemp(m.rootDir, ".staging-"+runtimeID+"-*")
	if err != nil {
		return ScriptRuntimeStatus{}, fmt.Errorf("create staging directory: %w", err)
	}
	defer os.RemoveAll(stageDir)

	archiveFile := filepath.Join(stageDir, "archive")
	extractDir := filepath.Join(stageDir, "extracted")
	if err := os.MkdirAll(extractDir, 0700); err != nil {
		return ScriptRuntimeStatus{}, err
	}

	if err := m.fetchAndVerifyArchive(ctx, archive, archiveFile); err != nil {
		return ScriptRuntimeStatus{}, err
	}
	if err := extractArchive(archive.Format, archiveFile, extractDir); err != nil {
		return ScriptRuntimeStatus{}, fmt.Errorf("extract %s runtime: %w", runtimeID, err)
	}

	// Prepare isolated library directories inside the managed runtime root.
	switch runtimeID {
	case RuntimePython:
		if err := os.MkdirAll(filepath.Join(extractDir, "venv", "site-packages"), 0700); err != nil {
			return ScriptRuntimeStatus{}, err
		}
	case RuntimeR:
		if err := os.MkdirAll(filepath.Join(extractDir, "library"), 0700); err != nil {
			return ScriptRuntimeStatus{}, err
		}
	}

	manifest := runtimeManifest{
		RuntimeID:   runtimeID,
		Version:     spec.Version,
		Platform:    m.platform,
		SHA256:      strings.ToLower(archive.SHA256),
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := writeRuntimeManifest(extractDir, manifest); err != nil {
		return ScriptRuntimeStatus{}, err
	}

	targetDir := m.RuntimeDir(runtimeID)
	backupDir := filepath.Join(stageDir, "previous")
	hadPrevious := false
	if _, err := os.Stat(targetDir); err == nil {
		if err := os.Rename(targetDir, backupDir); err != nil {
			return ScriptRuntimeStatus{}, fmt.Errorf("replace existing %s runtime: %w", runtimeID, err)
		}
		hadPrevious = true
	}
	if err := os.Rename(extractDir, targetDir); err != nil {
		if hadPrevious {
			_ = os.Rename(backupDir, targetDir)
		}
		return ScriptRuntimeStatus{}, fmt.Errorf("install %s runtime: %w", runtimeID, err)
	}
	return m.statusLocked(), nil
}

// RemoveRuntime deletes a managed runtime directory. Built-in runtimes cannot be removed.
func (m *RuntimeManager) RemoveRuntime(ctx context.Context, runtimeID string) (ScriptRuntimeStatus, error) {
	spec, ok := LookupRuntimeSpec(runtimeID)
	if !ok {
		return ScriptRuntimeStatus{}, fmt.Errorf("%w: unknown runtime %q", ErrRuntimeValidation, runtimeID)
	}
	if spec.Builtin {
		return ScriptRuntimeStatus{}, fmt.Errorf("%w: built-in runtime %q cannot be removed", ErrRuntimeValidation, runtimeID)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	targetDir := m.RuntimeDir(runtimeID)
	if err := os.RemoveAll(targetDir); err != nil {
		return ScriptRuntimeStatus{}, fmt.Errorf("remove %s runtime: %w", runtimeID, err)
	}
	return m.statusLocked(), nil
}

// InstallLibrary installs one hardcoded, version-pinned data library into a
// managed runtime. Any library ID outside Edzet's static allowlist is rejected.
func (m *RuntimeManager) InstallLibrary(ctx context.Context, runtimeID, libraryID string) (ScriptRuntimeStatus, error) {
	libSpec, err := LookupLibrarySpec(runtimeID, libraryID)
	if err != nil {
		return ScriptRuntimeStatus{}, err
	}
	if libSpec.Builtin {
		return m.Status(ctx), nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	dir := m.RuntimeDir(runtimeID)
	manifest, hasManifest := readRuntimeManifest(dir)
	binPath := m.runtimeBinaryPath(runtimeID, dir)
	if !hasManifest || binPath == "" {
		return ScriptRuntimeStatus{}, fmt.Errorf("%w: runtime %q must be installed before installing %s", ErrRuntimeValidation, runtimeID, libSpec.ID)
	}

	if m.libraryInstaller != nil {
		if err := m.libraryInstaller(ctx, dir, libSpec); err != nil {
			return ScriptRuntimeStatus{}, err
		}
	} else {
		if err := m.installLibraryDefault(ctx, runtimeID, dir, libSpec); err != nil {
			return ScriptRuntimeStatus{}, err
		}
	}

	if !slices.Contains(manifest.Libraries, libSpec.ID) {
		manifest.Libraries = append(manifest.Libraries, libSpec.ID)
		slices.Sort(manifest.Libraries)
		if err := writeRuntimeManifest(dir, manifest); err != nil {
			return ScriptRuntimeStatus{}, err
		}
	}
	return m.statusLocked(), nil
}

// RemoveLibrary removes one allowlisted library from a managed runtime.
func (m *RuntimeManager) RemoveLibrary(ctx context.Context, runtimeID, libraryID string) (ScriptRuntimeStatus, error) {
	libSpec, err := LookupLibrarySpec(runtimeID, libraryID)
	if err != nil {
		return ScriptRuntimeStatus{}, err
	}
	if libSpec.Builtin {
		return ScriptRuntimeStatus{}, fmt.Errorf("%w: built-in library %q cannot be removed", ErrRuntimeValidation, libSpec.ID)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	dir := m.RuntimeDir(runtimeID)
	manifest, hasManifest := readRuntimeManifest(dir)
	if !hasManifest {
		return m.statusLocked(), nil
	}

	if m.libraryRemover != nil {
		if err := m.libraryRemover(ctx, dir, libSpec); err != nil {
			return ScriptRuntimeStatus{}, err
		}
	} else if binPath := m.runtimeBinaryPath(runtimeID, dir); binPath != "" {
		if err := m.removeLibraryDefault(ctx, runtimeID, dir, libSpec); err != nil {
			return ScriptRuntimeStatus{}, err
		}
	}

	manifest.Libraries = slices.DeleteFunc(manifest.Libraries, func(id string) bool { return id == libSpec.ID })
	if err := writeRuntimeManifest(dir, manifest); err != nil {
		return ScriptRuntimeStatus{}, err
	}
	return m.statusLocked(), nil
}

func (m *RuntimeManager) resolveArchiveLocked(spec RuntimeSpec) (RuntimePlatformArchive, bool) {
	if m.archiveResolver != nil {
		return m.archiveResolver(spec.ID, m.platform)
	}
	a, ok := spec.Archives[m.platform]
	return a, ok
}

func (m *RuntimeManager) fetchAndVerifyArchive(ctx context.Context, archive RuntimePlatformArchive, destPath string) error {
	var body io.ReadCloser
	var err error
	if m.archiveFetcher != nil {
		body, err = m.archiveFetcher(ctx, archive)
		if err != nil {
			return err
		}
	} else {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, archive.URL, nil)
		if reqErr != nil {
			return reqErr
		}
		resp, respErr := m.httpClient.Do(req)
		if respErr != nil {
			return respErr
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
		}
		body = resp.Body
	}
	defer body.Close()

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer out.Close()

	hasher := sha256.New()
	limited := io.LimitReader(body, maxRuntimeArchiveBytes+1)
	written, err := io.Copy(io.MultiWriter(out, hasher), limited)
	if err != nil {
		return fmt.Errorf("download runtime archive: %w", err)
	}
	if written > maxRuntimeArchiveBytes {
		return fmt.Errorf("runtime archive exceeds maximum allowed size")
	}

	gotHex := strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
	wantHex := strings.ToLower(strings.TrimSpace(archive.SHA256))
	if wantHex == "" || subtle.ConstantTimeCompare([]byte(gotHex), []byte(wantHex)) != 1 {
		return fmt.Errorf("checksum mismatch for runtime archive: got %s, want %s", gotHex, wantHex)
	}
	return nil
}

func (m *RuntimeManager) installLibraryDefault(ctx context.Context, runtimeID, runtimeDir string, spec LibrarySpec) error {
	opCtx, cancel := context.WithTimeout(ctx, libraryOperationTimeout)
	defer cancel()

	tempWork, err := os.MkdirTemp("", "edzet-lib-install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempWork)

	switch runtimeID {
	case RuntimePython:
		binPath := findPythonBinary(runtimeDir)
		if binPath == "" {
			return fmt.Errorf("managed python binary not found")
		}
		targetSite := filepath.Join(runtimeDir, "venv", "site-packages")
		if err := os.MkdirAll(targetSite, 0700); err != nil {
			return err
		}
		_, _, env := BuildPythonExecSpec(runtimeDir, tempWork)
		cmd := exec.CommandContext(opCtx, binPath,
			"-I", "-m", "pip", "install",
			"--no-user",
			"--disable-pip-version-check",
			"--isolated",
			"--target", targetSite,
			"--", spec.PackageSpec,
		)
		cmd.Dir = tempWork
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("install python library %s: %w (%s)", spec.ID, err, trimExecOutput(out))
		}
		return nil

	case RuntimeR:
		binPath := findRscriptBinary(runtimeDir)
		if binPath == "" {
			return fmt.Errorf("managed Rscript binary not found")
		}
		libDir := filepath.Join(runtimeDir, "library")
		if err := os.MkdirAll(libDir, 0700); err != nil {
			return err
		}
		_, _, env := BuildRExecSpec(runtimeDir, tempWork)
		expr := fmt.Sprintf(`install.packages(%q, lib=%q, repos="https://cloud.r-project.org", quiet=TRUE)`, spec.ID, filepath.ToSlash(libDir))
		cmd := exec.CommandContext(opCtx, binPath, "--vanilla", "-e", expr)
		cmd.Dir = tempWork
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("install R library %s: %w (%s)", spec.ID, err, trimExecOutput(out))
		}
		return nil

	default:
		return fmt.Errorf("%w: unsupported runtime %q", ErrRuntimeValidation, runtimeID)
	}
}

func (m *RuntimeManager) removeLibraryDefault(ctx context.Context, runtimeID, runtimeDir string, spec LibrarySpec) error {
	opCtx, cancel := context.WithTimeout(ctx, libraryOperationTimeout)
	defer cancel()

	tempWork, err := os.MkdirTemp("", "edzet-lib-remove-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempWork)

	switch runtimeID {
	case RuntimePython:
		targetSite := filepath.Join(runtimeDir, "venv", "site-packages")
		binPath := findPythonBinary(runtimeDir)
		if binPath == "" {
			return nil
		}
		_, _, env := BuildPythonExecSpec(runtimeDir, tempWork)
		env = append(env, "PYTHONPATH="+targetSite)
		cmd := exec.CommandContext(opCtx, binPath, "-m", "pip", "uninstall", "-y", "--", spec.ID)
		cmd.Dir = tempWork
		cmd.Env = env
		_, _ = cmd.CombinedOutput()
		return nil

	case RuntimeR:
		binPath := findRscriptBinary(runtimeDir)
		if binPath == "" {
			return nil
		}
		libDir := filepath.Join(runtimeDir, "library")
		_, _, env := BuildRExecSpec(runtimeDir, tempWork)
		expr := fmt.Sprintf(`suppressWarnings(remove.packages(%q, lib=%q))`, spec.ID, filepath.ToSlash(libDir))
		cmd := exec.CommandContext(opCtx, binPath, "--vanilla", "-e", expr)
		cmd.Dir = tempWork
		cmd.Env = env
		_, _ = cmd.CombinedOutput()
		return nil
	}
	return nil
}

func (m *RuntimeManager) runtimeBinaryPath(runtimeID, runtimeDir string) string {
	var path string
	switch runtimeID {
	case RuntimePython:
		path = findPythonBinary(runtimeDir)
	case RuntimeR:
		path = findRscriptBinary(runtimeDir)
	}
	if path == "" {
		return ""
	}
	// A managed installation may use internal symlinks, but must never
	// resolve to a host interpreter outside its runtime directory.
	root, rootErr := filepath.EvalSymlinks(m.rootDir)
	binary, binErr := filepath.EvalSymlinks(path)
	relative, relErr := filepath.Rel(filepath.Join(root, runtimeID), binary)
	if rootErr != nil || binErr != nil || relErr != nil || !filepath.IsLocal(relative) {
		return ""
	}
	info, err := os.Stat(binary)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path
}

func findPythonBinary(runtimeDir string) string {
	candidates := []string{
		filepath.Join(runtimeDir, "bin", "python3"),
		filepath.Join(runtimeDir, "bin", "python"),
		filepath.Join(runtimeDir, "python", "bin", "python3"),
		filepath.Join(runtimeDir, "python", "bin", "python"),
		filepath.Join(runtimeDir, "python.exe"),
		filepath.Join(runtimeDir, "python", "python.exe"),
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

func findRscriptBinary(runtimeDir string) string {
	candidates := []string{
		filepath.Join(runtimeDir, "bin", "Rscript"),
		filepath.Join(runtimeDir, "r", "bin", "Rscript"),
		filepath.Join(runtimeDir, "R", "bin", "Rscript"),
		filepath.Join(runtimeDir, "bin", "Rscript.exe"),
		filepath.Join(runtimeDir, "bin", "x64", "Rscript.exe"),
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

func readRuntimeManifest(dir string) (runtimeManifest, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return runtimeManifest{}, false
	}
	var m runtimeManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return runtimeManifest{}, false
	}
	return m, true
}

func writeRuntimeManifest(dir string, m runtimeManifest) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600)
}

func trimExecOutput(out []byte) string {
	s := strings.TrimSpace(string(out))
	if len(s) > 400 {
		return s[:400] + "..."
	}
	return s
}

func extractArchive(format, archivePath, destDir string) error {
	switch strings.ToLower(format) {
	case "tar.gz", "tgz":
		return extractTarGz(archivePath, destDir)
	case "zip":
		return extractZip(archivePath, destDir)
	default:
		return fmt.Errorf("unsupported archive format %q", format)
	}
}

func safeExtractPath(destDir, entryName string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(entryName))
	if clean == "." || clean == "" {
		return destDir, nil
	}
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("unsafe archive path %q", entryName)
	}
	target := filepath.Join(destDir, clean)
	rel, err := filepath.Rel(destDir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive path escapes destination: %q", entryName)
	}
	return target, nil
}

func extractTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var totalBytes int64
	files := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		files++
		if files > maxRuntimeExtractFiles {
			return fmt.Errorf("archive exceeds maximum file count")
		}
		target, err := safeExtractPath(destDir, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0755
			if mode == 0 {
				mode = 0644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			n, copyErr := io.Copy(out, io.LimitReader(tr, maxRuntimeExtractBytes-totalBytes+1))
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			totalBytes += n
			if totalBytes > maxRuntimeExtractBytes {
				return fmt.Errorf("archive exceeds maximum extracted size")
			}
		case tar.TypeSymlink:
			linkTarget := hdr.Linkname
			if filepath.IsAbs(linkTarget) {
				return fmt.Errorf("unsafe absolute symlink in archive: %q", hdr.Name)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(target), linkTarget))
			rel, err := filepath.Rel(destDir, resolved)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return fmt.Errorf("unsafe symlink escaping archive root: %q -> %q", hdr.Name, linkTarget)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(linkTarget, target); err != nil {
				return err
			}
		}
	}
}

func extractZip(archivePath, destDir string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()

	var totalBytes int64
	if len(zr.File) > maxRuntimeExtractFiles {
		return fmt.Errorf("archive exceeds maximum file count")
	}
	for _, zf := range zr.File {
		target, err := safeExtractPath(destDir, zf.Name)
		if err != nil {
			return err
		}
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			continue
		}
		if zf.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlinks are not allowed in zip runtime archives: %q", zf.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		mode := zf.Mode() & 0755
		if mode == 0 {
			mode = 0644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			rc.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, maxRuntimeExtractBytes-totalBytes+1))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		totalBytes += n
		if totalBytes > maxRuntimeExtractBytes {
			return fmt.Errorf("archive exceeds maximum extracted size")
		}
	}
	return nil
}
