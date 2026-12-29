package browser

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"edzet/internal/model"
)

const (
	runtimeDirName      = "browser-runtime"
	profilesDirName     = "browser-profiles"
	stagingDirPrefix    = ".staging-"
	installMarkerFile   = ".installed.json"
	defaultMaxDownload  = 1 << 30 // 1 GiB
	defaultMaxUnpacked  = 2 << 30 // 2 GiB
	defaultMaxEntries   = 10_000
	defaultIdleTimeout  = 60 * time.Second
	maxRuntimeRedirects = 5
	diskUsageCacheTTL   = 15 * time.Second
)

var officialRuntimeHosts = []string{
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
}

// ExtractLimits bounds archive unpacking against zip/gzip bombs.
type ExtractLimits struct {
	MaxEntries int
	MaxBytes   int64
}

// InstallerOptions configures an on-demand CEF runtime Installer.
type InstallerOptions struct {
	// AppDataDir is Edzet's application data directory (outside any vault).
	AppDataDir string
	// GOOS and GOARCH override host detection (primarily for tests).
	GOOS   string
	GOARCH string
	// Manifest optionally overrides the pinned platform manifest (useful for tests).
	Manifest *RuntimeManifest
	// SystemVersion optionally probes the version of a system- or host-managed
	// browser runtime (such as Electron's embedded Chromium) when
	// Manifest.SystemManaged is true.
	SystemVersion func() (string, error)
	// BaseURL overrides the download base URL; defaults to EDZET_BROWSER_RUNTIME_BASE_URL
	// or the official fauzaanu/edzet GitHub release origin.
	BaseURL string
	// HTTPClient optionally overrides the HTTP client (useful for tests).
	HTTPClient *http.Client
	// OnProgress is called with EngineProgress updates (mapped to browser:engine-progress).
	OnProgress func(EngineProgress)
	// BeforeUninstall is invoked by Uninstall before removing files so the Manager
	// can close tabs and shut down the running CEF engine cleanly.
	BeforeUninstall func(ctx context.Context) error
	// IdleTimeout bounds stalled download reads. Defaults to 60s.
	IdleTimeout time.Duration
	// MaxDownloadBytes bounds downloaded archive size. Defaults to 1 GiB.
	MaxDownloadBytes int64
	// ExtractLimits bounds unpacked entries and total bytes.
	ExtractLimits ExtractLimits
}

type installMarker struct {
	Version         string `json:"version"`
	ChromiumVersion string `json:"chromiumVersion"`
	Platform        string `json:"platform"`
	SHA256          string `json:"sha256"`
	InstalledAt     string `json:"installedAt"`
}

// Installer manages on-demand download, SHA-256 verification, safe extraction,
// atomic installation, integrity verification, disk accounting, and removal of
// Edzet's native Chromium (CEF) runtime.
type Installer struct {
	systemVersion    func() (string, error)
	appDataDir       string
	runtimeDir       string
	profilesDir      string
	goos             string
	goarch           string
	manifest         RuntimeManifest
	customOrigin     *url.URL
	client           *http.Client
	onProgress       func(EngineProgress)
	beforeUninstall  func(context.Context) error
	idleTimeout      time.Duration
	maxDownloadBytes int64
	extractLimits    ExtractLimits

	mu                sync.Mutex
	state             EngineState
	progress          EngineProgress
	lastErr           string
	cancel            context.CancelFunc
	uninstalling      bool
	diskUsageCached   DiskUsage
	diskUsageCachedAt time.Time
	diskUsageValid    bool
	wg                sync.WaitGroup
}

// NewInstaller constructs an Installer rooted under opts.AppDataDir.
func NewInstaller(opts InstallerOptions) (*Installer, error) {
	if strings.TrimSpace(opts.AppDataDir) == "" {
		return nil, NewError(model.ErrValidation, "app data directory is required")
	}
	absAppData, err := filepath.Abs(opts.AppDataDir)
	if err != nil {
		return nil, err
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}

	baseURL := strings.TrimSpace(opts.BaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv(EnvRuntimeBaseURL))
	}

	var manifest RuntimeManifest
	if opts.Manifest != nil {
		manifest = *opts.Manifest
		if manifest.Platform == "" {
			manifest.Platform = goos + "/" + goarch
		}
		if manifest.DownloadURL == "" {
			resolved, err := manifest.ResolveDownloadURL(baseURL)
			if err != nil {
				return nil, err
			}
			manifest.DownloadURL = resolved
		}
	} else {
		var err error
		manifest, err = ManifestForPlatform(goos, goarch)
		if err != nil {
			return nil, err
		}
		if baseURL != "" {
			resolved, err := manifest.ResolveDownloadURL(baseURL)
			if err != nil {
				return nil, err
			}
			manifest.DownloadURL = resolved
		}
	}

	inst := &Installer{
		appDataDir:      absAppData,
		runtimeDir:      filepath.Join(absAppData, runtimeDirName),
		profilesDir:     filepath.Join(absAppData, profilesDirName),
		goos:            goos,
		goarch:          goarch,
		manifest:        manifest,
		beforeUninstall: opts.BeforeUninstall,
		state:           EngineStateNotInstalled,
	}
	if manifest.SystemManaged {
		if opts.SystemVersion != nil {
			inst.systemVersion = opts.SystemVersion
		} else {
			inst.systemVersion = webView2Version
		}
		return inst, nil
	}

	var customOrigin *url.URL
	if baseURL != "" {
		u, err := url.Parse(strings.TrimSuffix(baseURL, "/"))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, NewError(model.ErrValidation, "invalid runtime base URL")
		}
		customOrigin = u
	} else if opts.Manifest != nil && opts.Manifest.DownloadURL != "" {
		u, err := url.Parse(opts.Manifest.DownloadURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, NewError(model.ErrValidation, "invalid manifest download URL")
		}
		if !slices.Contains(officialRuntimeHosts, strings.ToLower(u.Hostname())) {
			customOrigin = u
		}
	}

	idleTimeout := opts.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = defaultIdleTimeout
	}
	maxDownload := opts.MaxDownloadBytes
	if maxDownload <= 0 {
		maxDownload = defaultMaxDownload
	}
	limits := opts.ExtractLimits
	if limits.MaxEntries <= 0 {
		limits.MaxEntries = defaultMaxEntries
	}
	if limits.MaxBytes <= 0 {
		limits.MaxBytes = defaultMaxUnpacked
	}

	inst.customOrigin = customOrigin
	inst.onProgress = opts.OnProgress
	inst.idleTimeout = idleTimeout
	inst.maxDownloadBytes = maxDownload
	inst.extractLimits = limits

	var transport http.RoundTripper
	if opts.HTTPClient != nil {
		transport = opts.HTTPClient.Transport
	}
	inst.client = &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRuntimeRedirects {
				return errors.New("too many redirects while downloading browser runtime")
			}
			return inst.checkDownloadURL(req.URL)
		},
	}

	if inst.VerifyIntegrity() == nil {
		inst.state = EngineStateReady
	}
	return inst, nil
}

// Manifest returns the pinned manifest used by this Installer.
func (i *Installer) Manifest() RuntimeManifest { return i.manifest }

// RuntimeDir returns <appData>/browser-runtime.
func (i *Installer) RuntimeDir() string { return i.runtimeDir }

// InstallDir returns <appData>/browser-runtime/<version>.
func (i *Installer) InstallDir() string {
	if i.systemVersion != nil {
		return ""
	}
	return filepath.Join(i.runtimeDir, i.manifest.CEFVersion)
}

// ProfilesDir returns <appData>/browser-profiles.
func (i *Installer) ProfilesDir() string { return i.profilesDir }

// SetBeforeUninstall configures a hook run prior to removing runtime files.
func (i *Installer) SetBeforeUninstall(fn func(ctx context.Context) error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.beforeUninstall = fn
}

// Status returns the current EngineStatus including disk usage.
func (i *Installer) Status() EngineStatus {
	usage, _ := i.DiskUsage()
	if i.systemVersion != nil {
		version, err := i.checkSystemRuntime()
		status := EngineStatus{
			Platform:        i.manifest.Platform,
			State:           EngineStateReady,
			Installed:       err == nil,
			Version:         version,
			ChromiumVersion: i.manifest.ChromiumVersion,
			ProfilesBytes:   usage.ProfilesBytes,
			PluginEnabled:   true,
		}
		if err != nil {
			status.State = EngineStateNotInstalled
			status.Error = err.Error()
		}
		status.Progress = EngineProgress{Stage: status.State, Version: version}
		return status
	}
	verified := i.VerifyIntegrity() == nil

	i.mu.Lock()
	state := i.state
	progress := i.progress
	lastErr := i.lastErr
	i.mu.Unlock()

	if !isBusyEngineState(state) {
		if verified {
			if state != EngineStateRunning {
				state = EngineStateReady
			}
		} else if state == EngineStateReady || state == EngineStateRunning {
			state = EngineStateNotInstalled
		}
	}
	progress.Stage = state
	progress.Version = i.manifest.CEFVersion

	installDir := ""
	if verified {
		installDir = i.InstallDir()
	}

	return EngineStatus{
		State:           state,
		Installed:       verified,
		Version:         i.manifest.CEFVersion,
		ChromiumVersion: i.manifest.ChromiumVersion,
		Platform:        i.manifest.Platform,
		InstallDir:      installDir,
		Progress:        progress,
		EngineBytes:     usage.EngineBytes,
		ProfilesBytes:   usage.ProfilesBytes,
		Error:           lastErr,
		PluginEnabled:   true,
	}
}

// The same WebView2 loader used to create a Windows browser must find a
// runtime. Recheck on every request so a repair is picked up without restart.
func (i *Installer) checkSystemRuntime() (string, error) {
	version, err := i.systemVersion()
	if err != nil || strings.TrimSpace(version) == "" {
		return "", NewError(ErrEngineNotInstalled, "Install or repair Microsoft Edge WebView2 Runtime in Windows, then check again.")
	}
	return version, nil
}

// VerifyIntegrity validates the installed runtime directory, marker metadata,
// and platform binary/helper layout.
func (i *Installer) VerifyIntegrity() error {
	_, err := i.VerifyIntegrityCount()
	return err
}

// VerifyIntegrityCount validates the installed runtime directory, marker
// metadata, and platform binary/helper layout, returning the number of files
// verified.
func (i *Installer) VerifyIntegrityCount() (int, error) {
	if i.systemVersion != nil {
		_, err := i.checkSystemRuntime()
		return 0, err
	}
	if IsUnpublishedSHA256(i.manifest.SHA256) {
		return 0, NewError(ErrEngineNotInstalled, "browser runtime is not installed")
	}
	installDir := i.InstallDir()
	markerData, err := os.ReadFile(filepath.Join(installDir, installMarkerFile))
	if err != nil {
		return 0, NewError(ErrEngineNotInstalled, "browser runtime is not installed")
	}
	var marker installMarker
	if err := json.Unmarshal(markerData, &marker); err != nil {
		return 0, NewError(ErrEngineNotInstalled, "browser runtime metadata is corrupted")
	}
	checked := 1
	if marker.Version != i.manifest.CEFVersion ||
		marker.Platform != i.manifest.Platform ||
		!strings.EqualFold(marker.SHA256, i.manifest.SHA256) {
		return checked, NewError(ErrEngineNotInstalled, "installed browser runtime does not match the pinned manifest")
	}
	layoutChecked, err := i.manifest.VerifyLayoutCount(installDir)
	return checked + layoutChecked, err
}

// InstalledVersion returns the CEF version recorded in the installed runtime
// marker for the current platform, or "" when no runtime is installed.
func (i *Installer) InstalledVersion() string {
	if i.systemVersion != nil {
		version, _ := i.checkSystemRuntime()
		return version
	}
	if marker, ok := i.readMarkerFile(filepath.Join(i.InstallDir(), installMarkerFile)); ok && marker.Platform == i.manifest.Platform {
		return marker.Version
	}
	entries, err := os.ReadDir(i.runtimeDir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), stagingDirPrefix) {
			continue
		}
		if marker, ok := i.readMarkerFile(filepath.Join(i.runtimeDir, entry.Name(), installMarkerFile)); ok &&
			marker.Platform == i.manifest.Platform && marker.Version != "" {
			return marker.Version
		}
	}
	return ""
}

// UpdateAvailable reports whether a previously installed runtime version
// differs from the pinned manifest CEFVersion. Returns false when equal or
// uninstalled.
func (i *Installer) UpdateAvailable() bool {
	if i.systemVersion != nil {
		return false
	}
	installed := i.InstalledVersion()
	if installed == "" {
		return false
	}
	return installed != i.manifest.CEFVersion
}

func (i *Installer) readMarkerFile(markerPath string) (installMarker, bool) {
	data, err := os.ReadFile(markerPath)
	if err != nil {
		return installMarker{}, false
	}
	var marker installMarker
	if err := json.Unmarshal(data, &marker); err != nil {
		return installMarker{}, false
	}
	return marker, true
}

// InvalidateDiskUsageCache forces the next DiskUsage call to re-scan disk.
func (i *Installer) InvalidateDiskUsageCache() {
	i.mu.Lock()
	i.diskUsageValid = false
	i.mu.Unlock()
}

// DiskUsage returns separate byte counts for the browser runtime and profiles,
// using a short TTL cache invalidated on install, uninstall, and profile
// mutations.
func (i *Installer) DiskUsage() (DiskUsage, error) {
	i.mu.Lock()
	if i.diskUsageValid && time.Since(i.diskUsageCachedAt) < diskUsageCacheTTL {
		cached := i.diskUsageCached
		i.mu.Unlock()
		return cached, nil
	}
	i.mu.Unlock()

	var engineBytes int64
	if i.systemVersion == nil {
		var err error
		engineBytes, err = dirSizeBytes(i.runtimeDir)
		if err != nil {
			return DiskUsage{}, err
		}
	}
	profilesBytes, err := dirSizeBytes(i.profilesDir)
	if err != nil {
		return DiskUsage{}, err
	}
	usage := DiskUsage{
		EngineBytes:   engineBytes,
		ProfilesBytes: profilesBytes,
		TotalBytes:    engineBytes + profilesBytes,
	}

	i.mu.Lock()
	i.diskUsageCached = usage
	i.diskUsageCachedAt = time.Now()
	i.diskUsageValid = true
	i.mu.Unlock()
	return usage, nil
}

// Install downloads, SHA-256 verifies, extracts, and atomically installs the
// pinned CEF runtime. Any failure, corruption, or cancellation cleans up its
// staging directory so zero partial files are left behind.
func (i *Installer) Install(ctx context.Context) (EngineStatus, error) {
	if i.systemVersion != nil {
		status := i.Status()
		if !status.Installed {
			return status, NewError(ErrEngineNotInstalled, status.Error)
		}
		return status, nil
	}
	if i.VerifyIntegrity() == nil {
		return i.Status(), nil
	}
	if IsUnpublishedSHA256(i.manifest.SHA256) {
		err := NewError(model.ErrUnavailable, fmt.Sprintf("browser runtime release archive for %s is not published yet; set %s or configure a signed runtime manifest", i.manifest.Platform, EnvRuntimeBaseURL))
		i.mu.Lock()
		i.lastErr = err.Message
		i.mu.Unlock()
		return i.Status(), err
	}

	runCtx, cancel := context.WithCancel(ctx)
	i.mu.Lock()
	if isBusyEngineState(i.state) || i.uninstalling {
		i.mu.Unlock()
		cancel()
		return i.Status(), NewError(model.ErrBusy, "browser runtime installation or uninstall is already in progress")
	}
	i.state = EngineStateDownloading
	i.lastErr = ""
	i.progress = EngineProgress{
		Stage:      EngineStateDownloading,
		Version:    i.manifest.CEFVersion,
		TotalBytes: i.manifest.Size,
		Percent:    0,
		Message:    "Downloading Edzet Browser runtime",
	}
	i.cancel = cancel
	i.wg.Add(1)
	initial := i.progress
	i.mu.Unlock()

	defer func() {
		cancel()
		i.wg.Done()
	}()

	i.emitProgress(initial)

	err := i.runInstall(runCtx)
	i.InvalidateDiskUsageCache()

	i.mu.Lock()
	i.cancel = nil
	switch {
	case err == nil:
		i.state = EngineStateReady
		i.lastErr = ""
		i.progress = EngineProgress{
			Stage:           EngineStateReady,
			Version:         i.manifest.CEFVersion,
			DownloadedBytes: i.progress.TotalBytes,
			TotalBytes:      i.progress.TotalBytes,
			Percent:         100,
			Message:         "Edzet Browser runtime is ready",
		}
	case errors.Is(err, context.Canceled):
		i.state = EngineStateNotInstalled
		i.lastErr = ""
		i.progress = EngineProgress{
			Stage:   EngineStateNotInstalled,
			Version: i.manifest.CEFVersion,
			Message: "Download cancelled",
		}
	default:
		msg := RedactError(err)
		i.state = EngineStateError
		i.lastErr = msg
		i.progress = EngineProgress{
			Stage:   EngineStateError,
			Version: i.manifest.CEFVersion,
			Error:   msg,
		}
	}
	finalProgress := i.progress
	i.mu.Unlock()

	i.emitProgress(finalProgress)
	return i.Status(), err
}

// Cancel aborts an in-progress runtime download or extraction.
func (i *Installer) Cancel() {
	i.mu.Lock()
	cancel := i.cancel
	i.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Wait blocks until any active runtime installation goroutine has exited.
func (i *Installer) Wait() {
	i.wg.Wait()
}

// Uninstall cancels any active download, invokes the BeforeUninstall hook to
// stop tabs/engine gracefully, removes <appData>/browser-runtime/, and removes
// <appData>/browser-profiles/ only when deleteProfiles is true.
func (i *Installer) Uninstall(ctx context.Context, deleteProfiles bool) error {
	if i.systemVersion != nil {
		return NewError(model.ErrUnavailable, "Windows manages the Microsoft Edge WebView2 Runtime.")
	}
	i.mu.Lock()
	if i.uninstalling {
		i.mu.Unlock()
		return NewError(model.ErrBusy, "browser runtime uninstall is already in progress")
	}
	i.uninstalling = true
	cancel := i.cancel
	hook := i.beforeUninstall
	i.mu.Unlock()

	defer func() {
		i.InvalidateDiskUsageCache()
		i.mu.Lock()
		i.uninstalling = false
		i.mu.Unlock()
	}()

	if cancel != nil {
		cancel()
	}
	i.wg.Wait()

	if hook != nil {
		if err := hook(ctx); err != nil {
			return err
		}
	}

	if err := os.RemoveAll(i.runtimeDir); err != nil {
		return fmt.Errorf("remove browser runtime: %w", err)
	}
	if deleteProfiles {
		if err := os.RemoveAll(i.profilesDir); err != nil {
			return fmt.Errorf("remove browser profiles: %w", err)
		}
	}

	i.InvalidateDiskUsageCache()
	i.mu.Lock()
	i.state = EngineStateNotInstalled
	i.lastErr = ""
	i.progress = EngineProgress{
		Stage:   EngineStateNotInstalled,
		Version: i.manifest.CEFVersion,
		Message: "Browser runtime removed",
	}
	prog := i.progress
	i.mu.Unlock()

	i.emitProgress(prog)
	return nil
}

func (i *Installer) runInstall(ctx context.Context) error {
	if IsUnpublishedSHA256(i.manifest.SHA256) {
		return NewError(model.ErrUnavailable, fmt.Sprintf("browser runtime release archive for %s is not published yet; set %s or configure a signed runtime manifest", i.manifest.Platform, EnvRuntimeBaseURL))
	}
	expectedSum, ok := parseSHA256Hex(i.manifest.SHA256)
	if !ok {
		return NewError(model.ErrValidation, "runtime manifest has an invalid SHA-256 digest")
	}
	if !strings.HasSuffix(i.manifest.ArchiveName, ".tar.gz") && !strings.HasSuffix(i.manifest.ArchiveName, ".zip") {
		return NewError(model.ErrValidation, "unsupported runtime archive format: "+i.manifest.ArchiveName)
	}
	if i.manifest.Size < 0 || i.manifest.Size > i.maxDownloadBytes {
		return NewError(model.ErrValidation, "runtime manifest size exceeds allowed bounds")
	}

	if err := os.MkdirAll(i.runtimeDir, 0o700); err != nil {
		return fmt.Errorf("create runtime directory: %w", err)
	}
	i.cleanStaleStaging()

	staging, err := os.MkdirTemp(i.runtimeDir, stagingDirPrefix+"*")
	if err != nil {
		return fmt.Errorf("create runtime staging directory: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(staging)
	}()

	archivePath := filepath.Join(staging, "download")
	gotSum, err := i.downloadArchive(ctx, archivePath)
	if err != nil {
		return contextOrErr(ctx, err)
	}

	i.setStage(EngineStateVerifying, "Verifying SHA-256 checksum")
	if gotSum != expectedSum {
		return NewError(model.ErrValidation, "downloaded browser runtime failed SHA-256 verification")
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	i.setStage(EngineStateExtracting, "Extracting Edzet Browser runtime")
	extractDir := filepath.Join(staging, "extracted")
	if err := os.MkdirAll(extractDir, 0o700); err != nil {
		return err
	}
	if err := extractRuntimeArchive(ctx, archivePath, i.manifest.ArchiveName, extractDir, i.extractLimits); err != nil {
		return contextOrErr(ctx, err)
	}

	payloadDir, err := i.resolvePayloadDir(extractDir)
	if err != nil {
		return err
	}

	marker := installMarker{
		Version:         i.manifest.CEFVersion,
		ChromiumVersion: i.manifest.ChromiumVersion,
		Platform:        i.manifest.Platform,
		SHA256:          expectedSum,
		InstalledAt:     time.Now().UTC().Format(time.RFC3339),
	}
	markerBytes, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(payloadDir, installMarkerFile), markerBytes, 0o600); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	targetDir := i.InstallDir()
	return atomicSwapDir(payloadDir, targetDir, filepath.Join(staging, "previous"))
}

func (i *Installer) resolvePayloadDir(extractDir string) (string, error) {
	if err := i.manifest.VerifyLayout(extractDir); err == nil {
		return extractDir, nil
	}
	// Support archives containing a single top-level wrapper folder.
	entries, err := os.ReadDir(extractDir)
	if err == nil {
		var dirs []os.DirEntry
		for _, entry := range entries {
			if entry.IsDir() {
				dirs = append(dirs, entry)
			}
		}
		if len(dirs) == 1 && len(entries) == 1 {
			candidate := filepath.Join(extractDir, dirs[0].Name())
			if err := i.manifest.VerifyLayout(candidate); err == nil {
				return candidate, nil
			}
		}
	}
	return "", i.manifest.VerifyLayout(extractDir)
}

func (i *Installer) downloadArchive(ctx context.Context, dest string) (string, error) {
	parsedURL, err := url.Parse(i.manifest.DownloadURL)
	if err != nil {
		return "", NewError(model.ErrValidation, "invalid runtime download URL")
	}
	if err := i.checkDownloadURL(parsedURL); err != nil {
		return "", err
	}

	dlCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stalledErr := errors.New("browser runtime download stalled")
	idle := time.AfterFunc(i.idleTimeout, func() { cancel(stalledErr) })
	defer idle.Stop()

	fail := func(err error) (string, error) {
		if errors.Is(context.Cause(dlCtx), stalledErr) {
			return "", stalledErr
		}
		return "", err
	}

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", "Edzet-Browser-Installer/1")

	res, err := i.client.Do(req)
	if err != nil {
		return fail(fmt.Errorf("could not download browser runtime: %w", err))
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("browser runtime download failed with HTTP %d", res.StatusCode)
	}

	expectedTotal := i.manifest.Size
	if expectedTotal <= 0 && res.ContentLength > 0 {
		expectedTotal = res.ContentLength
	}
	if expectedTotal > i.maxDownloadBytes {
		return "", NewError(model.ErrValidation, "browser runtime download exceeds maximum size")
	}

	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	defer out.Close()

	hasher := sha256.New()
	buf := make([]byte, 128<<10)
	var written int64
	lastPercent := -1

	for {
		n, readErr := res.Body.Read(buf)
		if n > 0 {
			idle.Reset(i.idleTimeout)
			written += int64(n)
			if written > i.maxDownloadBytes {
				return "", NewError(model.ErrValidation, "browser runtime download exceeded size limit")
			}
			if i.manifest.Size > 0 && written > i.manifest.Size {
				return "", NewError(model.ErrValidation, "downloaded browser runtime is larger than manifest specifies")
			}
			hasher.Write(buf[:n])
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				return "", wErr
			}
			if expectedTotal > 0 {
				percent := int(written * 100 / expectedTotal)
				if percent > 100 {
					percent = 100
				}
				if percent != lastPercent {
					lastPercent = percent
					i.updateDownloadProgress(written, expectedTotal, percent)
				}
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return fail(fmt.Errorf("browser runtime download interrupted: %w", readErr))
		}
	}

	if i.manifest.Size > 0 && written != i.manifest.Size {
		return "", NewError(model.ErrValidation, fmt.Sprintf("downloaded browser runtime is incomplete (%d of %d bytes)", written, i.manifest.Size))
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func (i *Installer) checkDownloadURL(u *url.URL) error {
	if u == nil {
		return NewError(model.ErrValidation, "empty runtime download URL")
	}
	if i.customOrigin != nil && u.Scheme == i.customOrigin.Scheme && u.Host == i.customOrigin.Host && u.User == nil {
		return nil
	}
	if u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") ||
		!slices.Contains(officialRuntimeHosts, strings.ToLower(u.Hostname())) {
		return NewError(ErrURLBlocked, fmt.Sprintf("refused runtime download outside official hosts: %s://%s", u.Scheme, u.Host))
	}
	return nil
}

func (i *Installer) updateDownloadProgress(downloaded, total int64, percent int) {
	i.mu.Lock()
	i.progress.Stage = EngineStateDownloading
	i.progress.Version = i.manifest.CEFVersion
	i.progress.DownloadedBytes = downloaded
	i.progress.TotalBytes = total
	i.progress.Percent = percent
	step := i.progress
	i.mu.Unlock()
	i.emitProgress(step)
}

func (i *Installer) setStage(stage EngineState, message string) {
	i.mu.Lock()
	i.state = stage
	i.progress.Stage = stage
	i.progress.Version = i.manifest.CEFVersion
	i.progress.Message = message
	step := i.progress
	i.mu.Unlock()
	i.emitProgress(step)
}

func (i *Installer) emitProgress(step EngineProgress) {
	if i.onProgress != nil {
		i.onProgress(step)
	}
}

func (i *Installer) cleanStaleStaging() {
	entries, err := os.ReadDir(i.runtimeDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), stagingDirPrefix) {
			_ = os.RemoveAll(filepath.Join(i.runtimeDir, entry.Name()))
		}
	}
}

func atomicSwapDir(src, dst, backup string) error {
	if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
		return os.Rename(src, dst)
	} else if err != nil {
		return err
	}

	_ = os.RemoveAll(backup)
	if err := os.Rename(dst, backup); err != nil {
		return fmt.Errorf("move previous runtime aside: %w", err)
	}
	if err := os.Rename(src, dst); err != nil {
		_ = os.Rename(backup, dst)
		return fmt.Errorf("swap new runtime into place: %w", err)
	}
	_ = os.RemoveAll(backup)
	return nil
}

func isBusyEngineState(state EngineState) bool {
	return state == EngineStateDownloading || state == EngineStateVerifying || state == EngineStateExtracting
}

func contextOrErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func parseSHA256Hex(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	decoded, err := hex.DecodeString(trimmed)
	if err != nil || len(decoded) != 32 {
		return "", false
	}
	return strings.ToLower(trimmed), true
}

func dirSizeBytes(root string) (int64, error) {
	info, err := os.Lstat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if !info.IsDir() {
		return info.Size(), nil
	}
	var total int64
	err = filepath.WalkDir(root, func(_ string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		total += fi.Size()
		return nil
	})
	return total, err
}

// runtimeExtractor unpacks tar.gz and zip archives strictly inside an os.Root,
// rejecting path traversal, absolute paths, and symlink escapes.
type runtimeExtractor struct {
	root    *os.Root
	dir     string
	limits  ExtractLimits
	entries int
	written int64
}

func cleanArchivePath(raw string) (string, error) {
	name := strings.TrimSuffix(raw, "/")
	name = strings.TrimPrefix(name, "./")
	if name == "" || name == "." {
		return "", nil
	}
	if strings.ContainsAny(name, "\\:\x00") ||
		path.IsAbs(name) ||
		strings.HasPrefix(name, "/") ||
		path.Clean(name) != name ||
		name == ".." ||
		strings.HasPrefix(name, "../") {
		return "", NewError(model.ErrValidation, fmt.Sprintf("unsafe path in runtime archive: %q", raw))
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", NewError(model.ErrValidation, fmt.Sprintf("path traversal in runtime archive: %q", raw))
		}
		if part == "__MACOSX" || strings.HasPrefix(part, "._") {
			return "", nil
		}
	}
	return name, nil
}

// validateSymlinkTarget permits only safe internal relative symlinks (such as
// macOS .framework internal symlinks like Versions/Current -> A) and rejects
// any absolute path or escaping target.
func validateSymlinkTarget(entryName, linkTarget string) error {
	if linkTarget == "" || strings.ContainsAny(linkTarget, "\\:\x00") {
		return NewError(model.ErrValidation, fmt.Sprintf("unsafe symlink target in runtime archive: %q", linkTarget))
	}
	if path.IsAbs(linkTarget) || strings.HasPrefix(linkTarget, "/") {
		return NewError(model.ErrValidation, fmt.Sprintf("absolute symlink target rejected: %q", linkTarget))
	}
	for _, part := range strings.Split(linkTarget, "/") {
		if part == ".." {
			return NewError(model.ErrValidation, fmt.Sprintf("escaping symlink target rejected: %q", linkTarget))
		}
	}
	resolved := path.Clean(path.Join(path.Dir(entryName), linkTarget))
	if resolved == ".." || strings.HasPrefix(resolved, "../") || path.IsAbs(resolved) {
		return NewError(model.ErrValidation, fmt.Sprintf("symlink escapes archive root: %q -> %q", entryName, linkTarget))
	}
	return nil
}

// ensureNoSymlinkAncestors rejects writing through any previously extracted
// symlink directory component.
func (x *runtimeExtractor) ensureNoSymlinkAncestors(relPath string) error {
	dir := path.Dir(relPath)
	if dir == "." || dir == "" {
		return nil
	}
	cur := ""
	for _, part := range strings.Split(dir, "/") {
		if cur == "" {
			cur = part
		} else {
			cur = cur + "/" + part
		}
		info, err := x.root.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return NewError(model.ErrValidation, fmt.Sprintf("archive entry traverses symlink %q", cur))
		}
	}
	return nil
}

func (x *runtimeExtractor) addEntry(ctx context.Context, rawName string, mode os.FileMode, linkTarget string, body io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	x.entries++
	if x.entries > x.limits.MaxEntries {
		return NewError(model.ErrValidation, "runtime archive contains too many entries")
	}
	name, err := cleanArchivePath(rawName)
	if err != nil || name == "" {
		return err
	}
	if err := x.ensureNoSymlinkAncestors(name); err != nil {
		return err
	}
	if mode.IsDir() {
		return x.root.MkdirAll(name, 0o755)
	}
	if mode&os.ModeSymlink != 0 {
		if err := validateSymlinkTarget(name, linkTarget); err != nil {
			return err
		}
		if parent := path.Dir(name); parent != "." {
			if err := x.root.MkdirAll(parent, 0o755); err != nil {
				return err
			}
		}
		return x.root.Symlink(filepath.FromSlash(linkTarget), name)
	}
	if !mode.IsRegular() {
		return NewError(model.ErrValidation, fmt.Sprintf("runtime archive contains unsupported special file: %q", rawName))
	}
	if parent := path.Dir(name); parent != "." {
		if err := x.root.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	perm := os.FileMode(0o644)
	if mode&0o111 != 0 {
		perm = 0o755
	}
	file, err := x.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("extract %q: %w", rawName, err)
	}
	defer file.Close()

	remaining := x.limits.MaxBytes - x.written
	n, err := io.Copy(file, io.LimitReader(body, remaining+1))
	x.written += n
	if err != nil {
		return err
	}
	if n > remaining {
		return NewError(model.ErrValidation, "runtime archive exceeds unpacked size limit")
	}
	return file.Close()
}

func extractRuntimeArchive(ctx context.Context, archivePath, archiveName, destDir string, limits ExtractLimits) error {
	root, err := os.OpenRoot(destDir)
	if err != nil {
		return err
	}
	defer root.Close()

	x := &runtimeExtractor{
		root:   root,
		dir:    destDir,
		limits: limits,
	}

	switch {
	case strings.HasSuffix(archiveName, ".zip"):
		zr, err := zip.OpenReader(archivePath)
		if err != nil {
			return NewError(model.ErrValidation, "runtime archive is not a readable zip")
		}
		defer zr.Close()
		for _, entry := range zr.File {
			mode := entry.Mode()
			if strings.HasSuffix(entry.Name, "/") {
				mode |= os.ModeDir
			}
			rc, err := entry.Open()
			if err != nil {
				return err
			}
			var linkTarget string
			if mode&os.ModeSymlink != 0 {
				data, rErr := io.ReadAll(io.LimitReader(rc, 4096))
				rc.Close()
				if rErr != nil {
					return rErr
				}
				linkTarget = string(data)
				err = x.addEntry(ctx, entry.Name, mode, linkTarget, nil)
			} else {
				err = x.addEntry(ctx, entry.Name, mode, "", rc)
				rc.Close()
			}
			if err != nil {
				return err
			}
		}
		return nil

	case strings.HasSuffix(archiveName, ".tar.gz"):
		f, err := os.Open(archivePath)
		if err != nil {
			return err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return NewError(model.ErrValidation, "runtime archive is not a readable tar.gz")
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return NewError(model.ErrValidation, "runtime tar.gz archive is damaged")
			}
			mode := hdr.FileInfo().Mode()
			switch hdr.Typeflag {
			case tar.TypeReg, tar.TypeRegA:
			case tar.TypeDir:
				mode |= os.ModeDir
			case tar.TypeSymlink:
				mode = os.ModeSymlink
			case tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName, tar.TypeGNULongLink:
				continue
			default:
				mode |= os.ModeIrregular
			}
			if err := x.addEntry(ctx, hdr.Name, mode, hdr.Linkname, tr); err != nil {
				return err
			}
		}
	default:
		return NewError(model.ErrValidation, "unsupported runtime archive format: "+archiveName)
	}
}
