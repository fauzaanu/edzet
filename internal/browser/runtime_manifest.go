package browser

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"edzet/internal/model"
)

// Official release repository and environment overrides for browser runtime
// downloads.
const (
	RuntimeOwner      = "fauzaanu"
	RuntimeRepo       = "edzet"
	RuntimeRepository = RuntimeOwner + "/" + RuntimeRepo

	DefaultDownloadOrigin    = "https://github.com"
	EnvRuntimeBaseURL        = "EDZET_BROWSER_RUNTIME_BASE_URL"
	DefaultCEFVersion        = "134.3.9+g50230c8+chromium-134.0.6998.178"
	DefaultChromiumVersion   = "134.0.6998.178"
	DefaultRuntimeReleaseTag = "browser-runtime-v134.3.9"
)

// pinnedManifests holds the pinned CEF Chrome-runtime archive metadata for each
// supported platform. Release builds update Size and SHA256 using
// build/browser-runtime/package-runtime.sh.
var pinnedManifests = map[string]RuntimeManifest{
	"darwin/arm64": {
		Platform:        "darwin/arm64",
		CEFVersion:      DefaultCEFVersion,
		ChromiumVersion: DefaultChromiumVersion,
		ReleaseTag:      DefaultRuntimeReleaseTag,
		ArchiveName:     "Edzet-browser-runtime-macos-arm64.tar.gz",
		Size:            148_500_000,
		SHA256:          "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		BinaryRelPath:   "Chromium Embedded Framework.framework/Chromium Embedded Framework",
		HelperRelPath:   "Edzet Helper.app/Contents/MacOS/Edzet Helper",
	},
	"windows/amd64": {
		Platform:        "windows/amd64",
		CEFVersion:      DefaultCEFVersion,
		ChromiumVersion: DefaultChromiumVersion,
		ReleaseTag:      DefaultRuntimeReleaseTag,
		ArchiveName:     "Edzet-browser-runtime-windows-amd64.zip",
		Size:            156_200_000,
		SHA256:          "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		BinaryRelPath:   "libcef.dll",
		HelperRelPath:   "edzet-browser-helper.exe",
	},
	"linux/amd64": {
		Platform:        "linux/amd64",
		CEFVersion:      DefaultCEFVersion,
		ChromiumVersion: DefaultChromiumVersion,
		ReleaseTag:      DefaultRuntimeReleaseTag,
		ArchiveName:     "Edzet-browser-runtime-linux-amd64.tar.gz",
		Size:            151_800_000,
		SHA256:          "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		BinaryRelPath:   "libcef.so",
		HelperRelPath:   "edzet-browser-helper",
	},
	"linux/arm64": {
		Platform:        "linux/arm64",
		CEFVersion:      DefaultCEFVersion,
		ChromiumVersion: DefaultChromiumVersion,
		ReleaseTag:      DefaultRuntimeReleaseTag,
		ArchiveName:     "Edzet-browser-runtime-linux-arm64.tar.gz",
		Size:            149_400_000,
		SHA256:          "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		BinaryRelPath:   "libcef.so",
		HelperRelPath:   "edzet-browser-helper",
	},
}

// SupportedPlatforms returns the sorted list of OS/arch keys that ship a pinned
// CEF runtime manifest.
func SupportedPlatforms() []string {
	platforms := make([]string, 0, len(pinnedManifests))
	for k := range pinnedManifests {
		platforms = append(platforms, k)
	}
	sort.Strings(platforms)
	return platforms
}

// ManifestForPlatform resolves the pinned runtime manifest for goos/goarch,
// applying EDZET_BROWSER_RUNTIME_BASE_URL when set.
func ManifestForPlatform(goos, goarch string) (RuntimeManifest, error) {
	key := goos + "/" + goarch
	manifest, ok := pinnedManifests[key]
	if !ok {
		return RuntimeManifest{}, NewError(model.ErrUnavailable, fmt.Sprintf("Edzet Browser runtime is not available for %s", key))
	}
	resolvedURL, err := manifest.ResolveDownloadURL(os.Getenv(EnvRuntimeBaseURL))
	if err != nil {
		return RuntimeManifest{}, err
	}
	manifest.DownloadURL = resolvedURL
	return manifest, nil
}

// CurrentManifest returns the pinned runtime manifest for the current host.
func CurrentManifest() (RuntimeManifest, error) {
	return ManifestForPlatform(runtime.GOOS, runtime.GOARCH)
}

// ResolveDownloadURL returns the release asset URL for the manifest. If baseURL
// is non-empty (e.g. from EDZET_BROWSER_RUNTIME_BASE_URL), it resolves
// <baseURL>/<ArchiveName>; otherwise it uses the official fauzaanu/edzet GitHub
// release URL.
func (m RuntimeManifest) ResolveDownloadURL(baseURL string) (string, error) {
	if m.ArchiveName == "" {
		return "", NewError(model.ErrValidation, "runtime manifest has no archive name")
	}
	trimmed := strings.TrimSpace(baseURL)
	if trimmed != "" {
		parsed, err := url.Parse(strings.TrimSuffix(trimmed, "/"))
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return "", NewError(model.ErrValidation, "invalid EDZET_BROWSER_RUNTIME_BASE_URL")
		}
		return strings.TrimSuffix(parsed.String(), "/") + "/" + m.ArchiveName, nil
	}
	tag := m.ReleaseTag
	if tag == "" {
		tag = DefaultRuntimeReleaseTag
	}
	return fmt.Sprintf("%s/%s/releases/download/%s/%s", DefaultDownloadOrigin, RuntimeRepository, tag, m.ArchiveName), nil
}

// ExpectedBinaryPath returns the expected absolute path to the main CEF library
// inside installDir.
func (m RuntimeManifest) ExpectedBinaryPath(installDir string) string {
	return filepath.Join(installDir, filepath.FromSlash(m.BinaryRelPath))
}

// ExpectedHelperPath returns the expected absolute path to the CEF helper
// executable inside installDir.
func (m RuntimeManifest) ExpectedHelperPath(installDir string) string {
	return filepath.Join(installDir, filepath.FromSlash(m.HelperRelPath))
}

// VerifyLayout checks that installDir contains the expected CEF binary and
// helper files for this manifest's platform, strictly confined under installDir.
func (m RuntimeManifest) VerifyLayout(installDir string) error {
	if installDir == "" {
		return NewError(model.ErrValidation, "runtime install directory is empty")
	}
	absRoot, err := filepath.Abs(installDir)
	if err != nil {
		return err
	}
	rootInfo, err := os.Stat(absRoot)
	if err != nil || !rootInfo.IsDir() {
		return NewError(ErrEngineNotInstalled, "browser runtime directory is missing")
	}

	checks := []struct {
		label      string
		rel        string
		executable bool
	}{
		{label: "CEF library", rel: m.BinaryRelPath, executable: false},
		{label: "browser helper", rel: m.HelperRelPath, executable: true},
	}

	isWindows := strings.HasPrefix(m.Platform, "windows/")
	for _, check := range checks {
		if check.rel == "" {
			return NewError(model.ErrValidation, "runtime manifest is missing "+check.label+" path")
		}
		full := filepath.Join(absRoot, filepath.FromSlash(check.rel))
		if !isWithinDir(absRoot, full) {
			return NewError(model.ErrValidation, "runtime path escapes install directory")
		}
		info, err := os.Stat(full)
		if err != nil {
			return NewError(ErrEngineNotInstalled, fmt.Sprintf("missing %s (%s)", check.label, check.rel))
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return NewError(ErrEngineNotInstalled, fmt.Sprintf("invalid %s (%s)", check.label, check.rel))
		}
		if check.executable && !isWindows && runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			return NewError(ErrEngineNotInstalled, fmt.Sprintf("%s is not executable (%s)", check.label, check.rel))
		}
	}
	return nil
}

func isWithinDir(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
