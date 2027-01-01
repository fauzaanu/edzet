// Package updater updates Edzet from the official GitHub releases. It reads
// only fauzaanu/edzet, verifies what it downloads against the release's
// SHA-256, and replaces nothing but the installed app, with rollback. It never
// opens the vault, the database or the app data folder.
package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"edzet/internal/version"
)

// ProgressEvent is the Wails event that carries Progress.
const ProgressEvent = "updater:progress"

type State string

const (
	StateIdle        State = "idle"
	StateChecking    State = "checking"
	StateAvailable   State = "available"
	StateUpToDate    State = "up_to_date"
	StateDownloading State = "downloading"
	StateVerifying   State = "verifying"
	StateReady       State = "ready_to_restart"
	StateError       State = "error"
)

// Progress reports an install. Stage is the state it has reached.
type Progress struct {
	Stage           State `json:"stage"`
	DownloadedBytes int64 `json:"downloadedBytes"`
	TotalBytes      int64 `json:"totalBytes"`
	Percent         int   `json:"percent"`
}

type CheckResult struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseName     string `json:"releaseName"`
	ReleaseNotes    string `json:"releaseNotes"`
	ReleaseURL      string `json:"releaseUrl"`
	PublishedAt     string `json:"publishedAt"`
	AssetName       string `json:"assetName"`
	AssetSize       int64  `json:"assetSize"`
	CheckedAt       string `json:"checkedAt"`
	Error           string `json:"error"`
}

type Status struct {
	State          State        `json:"state"`
	CurrentVersion string       `json:"currentVersion"`
	Repository     string       `json:"repository"`
	Progress       Progress     `json:"progress"`
	LastCheck      *CheckResult `json:"lastCheck"`
	Error          string       `json:"error"`
	// Installable is false for development and unwritable installs, with the
	// reason in InstallNote.
	Installable bool   `json:"installable"`
	InstallNote string `json:"installNote"`
	AutoCheck   bool   `json:"autoCheck"`
}

// Options configure an Updater. The zero value is the production updater;
// every field exists so tests can run without GitHub, a bundle or a restart.
type Options struct {
	Version    string
	GOOS       string
	GOARCH     string
	Executable string
	// TestBaseURL replaces GitHub's API and download origin in tests.
	TestBaseURL string
	Transport   http.RoundTripper
	// Prereleases also offers prerelease versions. A prerelease build always
	// does.
	Prereleases bool
	Progress    func(Progress)
	Signature   func(ctx context.Context, app string) error
	Binary      func(file string) error
	Relaunch    func(path string, bundle bool) error
}

type Updater struct {
	source      *source
	current     string
	goos        string
	goarch      string
	executable  string
	prereleases bool
	target      func() (target, error)
	signature   func(context.Context, string) error
	binary      func(string) error
	relaunch    func(appDir, launchPath, stagedDir, targetVersion string, bundle bool) error
	progress    func(Progress)
	swap        swapper
	limits      limits
	maxDownload int64
	idleTimeout time.Duration

	mu             sync.Mutex
	state          State
	failure        string
	last           *CheckResult
	found          release
	step           Progress
	cancel         context.CancelFunc
	closed         bool
	wait           sync.WaitGroup
	restarts       bool
	pendingStage   string
	pendingVersion string
}

func New(options Options) *Updater {
	if options.Version == "" {
		options.Version = version.Version
	}
	if options.GOOS == "" {
		options.GOOS = runtime.GOOS
	}
	if options.GOARCH == "" {
		options.GOARCH = runtime.GOARCH
	}
	if options.Executable == "" {
		if executable, err := os.Executable(); err == nil {
			if resolved, err := filepath.EvalSymlinks(executable); err == nil {
				executable = resolved
			}
			options.Executable = executable
		}
	}
	// Only a malformed test URL can fail, and that updater then refuses it.
	src, err := newSource(options.Transport, options.TestBaseURL, options.Version)
	if err != nil {
		src, _ = newSource(options.Transport, "", options.Version)
	}
	u := &Updater{
		source: src, current: options.Version, goos: options.GOOS, goarch: options.GOARCH,
		executable: options.Executable, prereleases: options.Prereleases,
		signature: options.Signature, binary: options.Binary, progress: options.Progress,
		swap:   swapper{goos: options.GOOS, rename: os.Rename},
		limits: defaultLimits, maxDownload: MaxArchiveBytes, idleTimeout: time.Minute,
		state: StateIdle,
	}
	if strings.Contains(u.current, "-") {
		u.prereleases = true
	}
	if u.signature == nil {
		u.signature = codesignVerify
	}
	if u.binary == nil {
		u.binary = func(file string) error { return binaryFor(file, u.goos, u.goarch) }
	}
	if options.Relaunch != nil {
		u.relaunch = func(_, launchPath, _, _ string, bundle bool) error {
			return options.Relaunch(launchPath, bundle)
		}
	} else {
		u.relaunch = relaunchApp
	}
	if u.goos == "darwin" {
		u.swap.exchange = exchangePaths
	}
	u.target = sync.OnceValues(u.installTarget)
	return u
}

// installTarget finds what an update would replace and checks once that it
// can be written.
func (u *Updater) installTarget() (target, error) {
	found, err := locate(u.executable, u.goos)
	if err != nil {
		return target{}, err
	}
	return found, writable(found)
}

// CleanUp removes leftovers of an earlier update beside the installed app.
func (u *Updater) CleanUp() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.busy() || u.state == StateReady {
		return
	}
	if found, err := locate(u.executable, u.goos); err == nil {
		cleanLeftovers(found)
	}
}

func (u *Updater) busy() bool { return u.state == StateDownloading || u.state == StateVerifying }

func (u *Updater) Status() Status {
	_, targetErr := u.target()
	u.mu.Lock()
	defer u.mu.Unlock()
	status := Status{State: u.state, CurrentVersion: u.current, Repository: Repository, Progress: u.step,
		Error: u.failure, Installable: targetErr == nil}
	if targetErr != nil {
		status.InstallNote = targetErr.Error()
	}
	status.Progress.Stage = u.state
	if u.last != nil {
		last := *u.last
		status.LastCheck = &last
	}
	return status
}

func bounded(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "…"
}

func (u *Updater) result(found release) (CheckResult, error) {
	result := CheckResult{CurrentVersion: u.current}
	current, err := parseSemver(u.current)
	if err != nil {
		return result, err
	}
	latest, err := parseSemver(found.TagName)
	if err != nil {
		return result, err
	}
	result.LatestVersion = strings.TrimPrefix(found.TagName, "v")
	result.UpdateAvailable = latest.compare(current) > 0
	result.ReleaseName = bounded(found.Name, 200)
	result.ReleaseNotes = bounded(found.Body, maxNotes)
	result.PublishedAt = found.PublishedAt
	result.ReleaseURL = ReleasesPage
	if strings.HasPrefix(found.HTMLURL, downloadBase+"/"+Repository+"/releases/") {
		result.ReleaseURL = found.HTMLURL
	}
	if asset, ok := findAsset(found.Assets, assetNames(u.goos, u.goarch)...); ok {
		result.AssetName, result.AssetSize = asset.Name, asset.Size
	}
	return result, nil
}

// Check asks GitHub for the newest release. A failure is reported in the
// result. While an update installs or waits for a restart, the last result is
// returned unchanged.
func (u *Updater) Check(ctx context.Context) CheckResult {
	u.mu.Lock()
	if u.last != nil && (u.busy() || u.state == StateReady) {
		defer u.mu.Unlock()
		return *u.last
	}
	u.state, u.failure = StateChecking, ""
	u.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	found, err := u.source.latest(ctx, u.prereleases)
	var result CheckResult
	if err == nil {
		result, err = u.result(found)
	}
	if err != nil {
		result = CheckResult{CurrentVersion: u.current, ReleaseURL: ReleasesPage, Error: bounded(err.Error(), 300)}
	}
	result.CheckedAt = time.Now().UTC().Format(time.RFC3339)

	u.mu.Lock()
	defer u.mu.Unlock()
	if u.busy() || u.state == StateReady {
		return result
	}
	u.last, u.found = &result, found
	switch {
	case result.Error != "":
		u.state, u.failure = StateError, result.Error
	case result.UpdateAvailable:
		u.state = StateAvailable
	default:
		u.state = StateUpToDate
	}
	return result
}

// Start begins downloading and installing the update found by Check, in the
// background. Progress events follow it to ready_to_restart, error or, when
// cancelled, back to available.
func (u *Updater) Start() (Status, error) {
	found, err := u.target()
	if err != nil {
		return u.Status(), err
	}
	ctx, cancel := context.WithCancel(context.Background())
	asset, err := u.begin(cancel)
	if err != nil {
		cancel()
		return u.Status(), err
	}
	go func() {
		defer u.wait.Done()
		defer cancel()
		u.finish(u.install(ctx, found, asset))
	}()
	return u.Status(), nil
}

// begin claims the one install slot for the release Check found.
func (u *Updater) begin(cancel context.CancelFunc) (releaseAsset, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case u.closed:
		return releaseAsset{}, errors.New("Edzet is closing")
	case u.busy():
		return releaseAsset{}, errors.New("the update is already downloading")
	case u.state == StateReady:
		return releaseAsset{}, errors.New("the update is installed; restart Edzet to finish")
	case u.last == nil || !u.last.UpdateAvailable:
		return releaseAsset{}, errors.New("check for updates first")
	}
	asset, ok := findAsset(u.found.Assets, u.last.AssetName)
	if !ok {
		return releaseAsset{}, fmt.Errorf("this release has no download for %s/%s", u.goos, u.goarch)
	}
	u.state, u.failure, u.cancel = StateDownloading, "", cancel
	u.step = Progress{Stage: StateDownloading, TotalBytes: asset.Size}
	u.wait.Add(1)
	return asset, nil
}

func (u *Updater) finish(err error) {
	u.mu.Lock()
	u.cancel = nil
	switch {
	case err == nil:
		u.state = StateReady
		u.step.Percent, u.step.DownloadedBytes = 100, u.step.TotalBytes
	case errors.Is(err, context.Canceled):
		u.state, u.step = StateAvailable, Progress{}
	default:
		u.state, u.failure = StateError, bounded(err.Error(), 400)
	}
	u.step.Stage = u.state
	step := u.step
	u.mu.Unlock()
	u.emit(step)
}

func (u *Updater) emit(step Progress) {
	if u.progress != nil {
		u.progress(step)
	}
}

func (u *Updater) stage(state State) {
	u.mu.Lock()
	u.state, u.step.Stage = state, state
	step := u.step
	u.mu.Unlock()
	u.emit(step)
}

// install downloads into a private temporary folder, verifies, unpacks beside
// the installed app and swaps. Nothing is replaced until every check passed.
func (u *Updater) install(ctx context.Context, installed target, asset releaseAsset) error {
	if err := u.source.assetURL(asset.URL); err != nil {
		return err
	}
	if !strings.HasSuffix(asset.Name, ".zip") && !strings.HasSuffix(asset.Name, ".tar.gz") {
		return errors.New("Edzet cannot install " + asset.Name + " itself; download it from the release page")
	}
	if asset.Size <= 0 || asset.Size > u.maxDownload {
		return errors.New("the release download has an implausible size")
	}
	u.mu.Lock()
	assets, wanted := u.found.Assets, u.last.LatestVersion
	u.mu.Unlock()
	sum, err := u.source.expectedSum(ctx, assets, asset)
	if err != nil {
		return contextOr(ctx, err)
	}
	private, err := os.MkdirTemp("", "edzet-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(private)
	archive := filepath.Join(private, "download")
	got, err := u.download(ctx, asset, archive)
	if err != nil {
		return contextOr(ctx, err)
	}
	u.stage(StateVerifying)
	if got != sum {
		return errors.New("the download does not match the release checksum")
	}
	cleanLeftovers(installed)
	// Same filesystem as the app, so the swap is a rename.
	staging, err := os.MkdirTemp(filepath.Dir(installed.path), stagingPrefix+"*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	if err := extract(ctx, archive, asset.Name, staging, u.limits); err != nil {
		return contextOr(ctx, err)
	}
	var staged string
	var verify func(context.Context, string) error
	switch {
	case installed.bundle && u.goos == "darwin":
		staged = filepath.Join(staging, "Edzet.app")
		if err := u.checkBundle(ctx, staged, wanted); err != nil {
			return contextOr(ctx, err)
		}
		verify = u.signature
	case installed.bundle:
		staged = filepath.Join(staging, "Edzet-"+u.goos+"-"+u.goarch)
		if err := u.checkAppDir(staged); err != nil {
			return err
		}
		if u.goos == "windows" {
			// Preserve NSIS Uninstall.exe when updating an installer-managed folder.
			oldUninstaller := filepath.Join(installed.path, "Uninstall.exe")
			if isRegularFile(oldUninstaller) {
				_ = copyFile(oldUninstaller, filepath.Join(staged, "Uninstall.exe"))
			}
			// Windows locks open directories while Electron and edzet-core run,
			// so stage beside the app folder and let the relaunch helper swap
			// immediately after Edzet exits.
			if err := ctx.Err(); err != nil {
				return err
			}
			deferred := installed.path + stagedSuffix
			if err := os.RemoveAll(deferred); err != nil {
				return fmt.Errorf("could not clear an earlier staged update: %w", err)
			}
			if err := u.swap.rename(staged, deferred); err != nil {
				return fmt.Errorf("could not stage the new app beside %s: %w", installed.path, err)
			}
			if err := u.checkAppDir(deferred); err != nil {
				_ = os.RemoveAll(deferred)
				return err
			}
			u.mu.Lock()
			u.pendingStage = deferred
			u.pendingVersion = wanted
			u.mu.Unlock()
			return nil
		}
		verify = func(_ context.Context, dir string) error { return u.checkAppDir(dir) }
	default:
		folder := filepath.Join(staging, "Edzet-"+u.goos+"-"+u.goarch)
		if isDir(filepath.Join(folder, "resources")) {
			return errors.New("this release requires the full Edzet installer; download it from " + ReleasesPage)
		}
		name := "edzet"
		if u.goos == "windows" {
			name = "Edzet.exe"
		}
		staged = filepath.Join(folder, name)
		if err := u.checkExecutable(staged); err != nil {
			return err
		}
		verify = func(_ context.Context, file string) error { return u.checkExecutable(file) }
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// The swap runs to completion: cancelling it halfway helps nobody.
	return u.swap.apply(context.WithoutCancel(ctx), installed, staged, verify)
}

func contextOr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// download streams the asset to file and returns its SHA-256. A transfer that
// stops sending is abandoned; there is no limit on total time.
func (u *Updater) download(ctx context.Context, asset releaseAsset, file string) (string, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stalled := errors.New("the download stopped responding")
	idle := time.AfterFunc(u.idleTimeout, func() { cancel(stalled) })
	defer idle.Stop()
	fail := func(err error) (string, error) {
		if errors.Is(context.Cause(ctx), stalled) {
			return "", stalled
		}
		return "", err
	}
	res, err := u.source.get(ctx, asset.URL, "application/octet-stream")
	if err != nil {
		return fail(fmt.Errorf("could not download the update: %w", err))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("could not download the update (%d)", res.StatusCode)
	}
	out, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	defer out.Close()
	hash := sha256.New()
	buffer := make([]byte, 128<<10)
	var total int64
	last := -1
	for {
		n, err := res.Body.Read(buffer)
		if n > 0 {
			idle.Reset(u.idleTimeout)
			if total += int64(n); total > asset.Size {
				return "", errors.New("the download is larger than the release says")
			}
			hash.Write(buffer[:n])
			if _, err := out.Write(buffer[:n]); err != nil {
				return "", err
			}
			if percent := int(total * 100 / asset.Size); percent != last {
				last = percent
				u.mu.Lock()
				u.step.DownloadedBytes, u.step.Percent = total, percent
				step := u.step
				u.mu.Unlock()
				u.emit(step)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fail(errors.New("the download was interrupted"))
		}
	}
	if total != asset.Size {
		return "", errors.New("the download is incomplete")
	}
	return hex.EncodeToString(hash.Sum(nil)), out.Close()
}

// Cancel stops a download or verification. Once the swap has begun it runs to
// its end.
func (u *Updater) Cancel() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.cancel != nil {
		u.cancel()
	}
}

// Restart arranges for the updated app to open after this process exits. The
// caller then quits.
func (u *Updater) Restart() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.state != StateReady {
		return errors.New("no installed update is waiting for a restart")
	}
	if u.restarts {
		return nil
	}
	found, err := locate(u.executable, u.goos)
	if err != nil {
		return err
	}
	targetVersion := u.pendingVersion
	if targetVersion == "" && u.last != nil {
		targetVersion = u.last.LatestVersion
	}
	if err := u.relaunch(found.path, found.launch, u.pendingStage, targetVersion, found.bundle); err != nil {
		return fmt.Errorf("could not restart Edzet; quit and reopen it: %w", err)
	}
	u.restarts = true
	return nil
}

// Close cancels any download and waits for the install to settle, so the app
// never exits halfway through a swap.
func (u *Updater) Close() {
	u.mu.Lock()
	u.closed = true
	u.mu.Unlock()
	u.Cancel()
	u.wait.Wait()
}
