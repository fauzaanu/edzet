package browser

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"edzet/internal/model"
)

type archiveEntry struct {
	name       string
	body       []byte
	mode       os.FileMode
	isDir      bool
	isSymlink  bool
	linkTarget string
}

func buildTarGz(t *testing.T, entries []archiveEntry) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{
			Name: e.name,
			Mode: int64(e.mode),
		}
		switch {
		case e.isDir:
			hdr.Typeflag = tar.TypeDir
			if hdr.Mode == 0 {
				hdr.Mode = 0o755
			}
		case e.isSymlink:
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = e.linkTarget
			hdr.Mode = 0o777
		default:
			hdr.Typeflag = tar.TypeReg
			hdr.Size = int64(len(e.body))
			if hdr.Mode == 0 {
				hdr.Mode = 0o644
			}
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header %s: %v", e.name, err)
		}
		if !e.isDir && !e.isSymlink && len(e.body) > 0 {
			if _, err := tw.Write(e.body); err != nil {
				t.Fatalf("tar write %s: %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

func buildZip(t *testing.T, entries []archiveEntry) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:   e.name,
			Method: zip.Deflate,
		}
		switch {
		case e.isDir:
			if !strings.HasSuffix(hdr.Name, "/") {
				hdr.Name += "/"
			}
			hdr.SetMode(os.ModeDir | 0o755)
		case e.isSymlink:
			hdr.SetMode(os.ModeSymlink | 0o777)
		default:
			mode := e.mode
			if mode == 0 {
				mode = 0o644
			}
			hdr.SetMode(mode)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zip create %s: %v", e.name, err)
		}
		if e.isSymlink {
			if _, err := w.Write([]byte(e.linkTarget)); err != nil {
				t.Fatalf("zip write symlink %s: %v", e.name, err)
			}
		} else if !e.isDir && len(e.body) > 0 {
			if _, err := w.Write(e.body); err != nil {
				t.Fatalf("zip write %s: %v", e.name, err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

func TestManifestForPlatformsAndEnvOverride(t *testing.T) {
	platforms := SupportedPlatforms()
	if len(platforms) != 5 {
		t.Fatalf("expected 5 supported platforms, got %v", platforms)
	}

	t.Setenv(EnvRuntimeBaseURL, "")
	mac, err := ManifestForPlatform("darwin", "arm64")
	if err != nil {
		t.Fatalf("ManifestForPlatform darwin/arm64: %v", err)
	}
	if !strings.HasPrefix(mac.DownloadURL, "https://github.com/fauzaanu/edzet/releases/download/") {
		t.Fatalf("unexpected default download URL: %s", mac.DownloadURL)
	}
	if mac.ArchiveName != "Edzet-browser-runtime-macos-arm64.tar.gz" {
		t.Fatalf("unexpected mac archive name: %s", mac.ArchiveName)
	}

	t.Setenv(EnvRuntimeBaseURL, "http://127.0.0.1:9999/mirror/")
	lin, err := ManifestForPlatform("linux", "arm64")
	if err != nil {
		t.Fatalf("ManifestForPlatform linux/arm64 with env override: %v", err)
	}
	if lin.DownloadURL != "http://127.0.0.1:9999/mirror/Edzet-browser-runtime-linux-arm64.tar.gz" {
		t.Fatalf("unexpected overridden URL: %s", lin.DownloadURL)
	}

	if _, err := ManifestForPlatform("plan9", "386"); err == nil {
		t.Fatalf("expected error for unsupported platform")
	}
}

func TestInstallerDownloadVerifySwapAndUninstall(t *testing.T) {
	payload, sum := buildTarGz(t, []archiveEntry{
		{name: "Chromium Embedded Framework.framework/Versions/A/Chromium Embedded Framework", body: []byte("fake-cef-binary"), mode: 0o755},
		{name: "Chromium Embedded Framework.framework/Versions/Current", isSymlink: true, linkTarget: "A"},
		{name: "Chromium Embedded Framework.framework/Chromium Embedded Framework", isSymlink: true, linkTarget: "Versions/Current/Chromium Embedded Framework"},
		{name: "Edzet Helper.app/Contents/MacOS/Edzet Helper", body: []byte("#!/bin/sh\necho ok\n"), mode: 0o755},
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Edzet-browser-runtime-macos-arm64.tar.gz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	appData := t.TempDir()
	// Seed a profile file so DiskUsage reports separate engineBytes and profilesBytes.
	profFile := filepath.Join(appData, "browser-profiles", "default", "cookies.db")
	if err := os.MkdirAll(filepath.Dir(profFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profFile, bytes.Repeat([]byte("c"), 512), 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var stages []EngineState
	manifest := RuntimeManifest{
		Platform:        "darwin/arm64",
		CEFVersion:      "134.3.9-test",
		ChromiumVersion: "134.0.6998.178",
		ArchiveName:     "Edzet-browser-runtime-macos-arm64.tar.gz",
		Size:            int64(len(payload)),
		SHA256:          sum,
		BinaryRelPath:   "Chromium Embedded Framework.framework/Chromium Embedded Framework",
		HelperRelPath:   "Edzet Helper.app/Contents/MacOS/Edzet Helper",
	}

	beforeCalled := false
	inst, err := NewInstaller(InstallerOptions{
		AppDataDir: appData,
		GOOS:       "darwin",
		GOARCH:     "arm64",
		Manifest:   &manifest,
		BaseURL:    srv.URL,
		OnProgress: func(p EngineProgress) {
			mu.Lock()
			stages = append(stages, p.Stage)
			mu.Unlock()
		},
		BeforeUninstall: func(context.Context) error {
			beforeCalled = true
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewInstaller: %v", err)
	}

	if st := inst.Status(); st.Installed || st.State != EngineStateNotInstalled {
		t.Fatalf("expected not_installed initially, got %+v", st)
	}

	st, err := inst.Install(context.Background())
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if !st.Installed || st.State != EngineStateReady {
		t.Fatalf("expected ready installed status, got %+v", st)
	}
	if err := inst.VerifyIntegrity(); err != nil {
		t.Fatalf("VerifyIntegrity failed after install: %v", err)
	}

	// Verify progress included downloading, verifying, extracting, and ready.
	mu.Lock()
	gotStages := append([]EngineState(nil), stages...)
	mu.Unlock()
	for _, wantStage := range []EngineState{EngineStateDownloading, EngineStateVerifying, EngineStateExtracting, EngineStateReady} {
		found := false
		for _, s := range gotStages {
			if s == wantStage {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected progress stage %q in %v", wantStage, gotStages)
		}
	}

	// Verify zero leftover staging directories.
	entries, err := os.ReadDir(inst.RuntimeDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), stagingDirPrefix) {
			t.Fatalf("found leftover staging dir: %s", e.Name())
		}
	}

	usage, err := inst.DiskUsage()
	if err != nil {
		t.Fatalf("DiskUsage: %v", err)
	}
	if usage.EngineBytes <= 0 || usage.ProfilesBytes != 512 || usage.TotalBytes != usage.EngineBytes+usage.ProfilesBytes {
		t.Fatalf("unexpected DiskUsage: %+v", usage)
	}

	// Uninstall with deleteProfiles=false keeps profile data intact.
	if err := inst.Uninstall(context.Background(), false); err != nil {
		t.Fatalf("Uninstall(false): %v", err)
	}
	if !beforeCalled {
		t.Fatalf("expected BeforeUninstall hook to run")
	}
	if _, err := os.Stat(inst.RuntimeDir()); !os.IsNotExist(err) {
		t.Fatalf("expected runtime dir to be removed")
	}
	if _, err := os.Stat(profFile); err != nil {
		t.Fatalf("expected profile data to survive Uninstall(false): %v", err)
	}

	// Reinstall and uninstall with deleteProfiles=true removes profiles too.
	if _, err := inst.Install(context.Background()); err != nil {
		t.Fatalf("reinstall failed: %v", err)
	}
	if err := inst.Uninstall(context.Background(), true); err != nil {
		t.Fatalf("Uninstall(true): %v", err)
	}
	if _, err := os.Stat(inst.ProfilesDir()); !os.IsNotExist(err) {
		t.Fatalf("expected profiles dir to be removed on Uninstall(true)")
	}
}

func TestInstallerZipWindowsArchive(t *testing.T) {
	payload, sum := buildZip(t, []archiveEntry{
		{name: "Edzet-browser-runtime-windows-amd64/libcef.dll", body: []byte("MZ-fake-dll"), mode: 0o644},
		{name: "Edzet-browser-runtime-windows-amd64/edzet-browser-helper.exe", body: []byte("MZ-fake-exe"), mode: 0o755},
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	manifest := RuntimeManifest{
		Platform:        "windows/amd64",
		CEFVersion:      "134.3.9-win",
		ChromiumVersion: "134.0.6998.178",
		ArchiveName:     "Edzet-browser-runtime-windows-amd64.zip",
		Size:            int64(len(payload)),
		SHA256:          sum,
		BinaryRelPath:   "libcef.dll",
		HelperRelPath:   "edzet-browser-helper.exe",
	}

	inst, err := NewInstaller(InstallerOptions{
		AppDataDir: t.TempDir(),
		GOOS:       "windows",
		GOARCH:     "amd64",
		Manifest:   &manifest,
		BaseURL:    srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := inst.Install(context.Background())
	if err != nil || !st.Installed {
		t.Fatalf("zip Install failed: st=%+v err=%v", st, err)
	}
}

func TestInstallerRejectsCorruptedSHA256AndLeavesNoPartials(t *testing.T) {
	payload, _ := buildTarGz(t, []archiveEntry{
		{name: "libcef.so", body: []byte("elf-fake"), mode: 0o755},
		{name: "edzet-browser-helper", body: []byte("elf-helper"), mode: 0o755},
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	manifest := RuntimeManifest{
		Platform:        "linux/amd64",
		CEFVersion:      "134.3.9-badsum",
		ChromiumVersion: "134.0.6998.178",
		ArchiveName:     "Edzet-browser-runtime-linux-amd64.tar.gz",
		Size:            int64(len(payload)),
		SHA256:          strings.Repeat("a", 64),
		BinaryRelPath:   "libcef.so",
		HelperRelPath:   "edzet-browser-helper",
	}

	inst, err := NewInstaller(InstallerOptions{
		AppDataDir: t.TempDir(),
		GOOS:       "linux",
		GOARCH:     "amd64",
		Manifest:   &manifest,
		BaseURL:    srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := inst.Install(context.Background()); err == nil {
		t.Fatalf("expected SHA-256 mismatch error")
	}
	if inst.VerifyIntegrity() == nil {
		t.Fatalf("expected integrity check to fail")
	}
	entries, err := os.ReadDir(inst.RuntimeDir())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected zero partial files in runtime dir after failed install, found %d", len(entries))
	}
}

func TestInstallerCancelMidDownloadLeavesNoPartials(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1048576")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte("x"), 4096))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		close(started)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	manifest := RuntimeManifest{
		Platform:        "linux/amd64",
		CEFVersion:      "134.3.9-cancel",
		ChromiumVersion: "134.0.6998.178",
		ArchiveName:     "Edzet-browser-runtime-linux-amd64.tar.gz",
		Size:            1048576,
		SHA256:          strings.Repeat("b", 64),
		BinaryRelPath:   "libcef.so",
		HelperRelPath:   "edzet-browser-helper",
	}

	inst, err := NewInstaller(InstallerOptions{
		AppDataDir: t.TempDir(),
		GOOS:       "linux",
		GOARCH:     "amd64",
		Manifest:   &manifest,
		BaseURL:    srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, iErr := inst.Install(ctx)
		errCh <- iErr
	}()

	<-started
	cancel()

	if err := <-errCh; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	entries, err := os.ReadDir(inst.RuntimeDir())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected zero partial files after cancel, found %d", len(entries))
	}
}

func TestInstallerRejectsPathTraversalAndSymlinkEscapes(t *testing.T) {
	badCases := []struct {
		name    string
		entries []archiveEntry
	}{
		{
			name: "dotdot traversal",
			entries: []archiveEntry{
				{name: "../escaped.txt", body: []byte("pwn"), mode: 0o644},
			},
		},
		{
			name: "absolute path",
			entries: []archiveEntry{
				{name: "/etc/evil.txt", body: []byte("pwn"), mode: 0o644},
			},
		},
		{
			name: "absolute symlink escape",
			entries: []archiveEntry{
				{name: "link", isSymlink: true, linkTarget: "/etc/passwd"},
			},
		},
		{
			name: "relative symlink escape",
			entries: []archiveEntry{
				{name: "sub/link", isSymlink: true, linkTarget: "../../outside"},
			},
		},
		{
			name: "write through symlink ancestor",
			entries: []archiveEntry{
				{name: "real", isDir: true},
				{name: "alias", isSymlink: true, linkTarget: "real"},
				{name: "alias/evil.txt", body: []byte("pwn"), mode: 0o644},
			},
		},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			payload, sum := buildTarGz(t, tc.entries)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write(payload)
			}))
			defer srv.Close()

			manifest := RuntimeManifest{
				Platform:        "linux/amd64",
				CEFVersion:      "134.3.9-sec",
				ChromiumVersion: "134.0.6998.178",
				ArchiveName:     "Edzet-browser-runtime-linux-amd64.tar.gz",
				Size:            int64(len(payload)),
				SHA256:          sum,
				BinaryRelPath:   "libcef.so",
				HelperRelPath:   "edzet-browser-helper",
			}

			appData := t.TempDir()
			inst, err := NewInstaller(InstallerOptions{
				AppDataDir: appData,
				GOOS:       "linux",
				GOARCH:     "amd64",
				Manifest:   &manifest,
				BaseURL:    srv.URL,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := inst.Install(context.Background()); err == nil {
				t.Fatalf("expected unsafe archive %q to be rejected", tc.name)
			}
			entries, _ := os.ReadDir(inst.RuntimeDir())
			if len(entries) != 0 {
				t.Fatalf("expected clean runtime dir after rejecting %q, found %d entries", tc.name, len(entries))
			}
		})
	}
}

func TestInstallerRefusesUnpublishedManifestSHA256(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Refuse an unpublished CEF archive, even with a custom mirror.
	inst, err := NewInstaller(InstallerOptions{
		AppDataDir: t.TempDir(),
		GOOS:       "linux",
		GOARCH:     "amd64",
		BaseURL:    srv.URL,
	})
	if err != nil {
		t.Fatalf("NewInstaller: %v", err)
	}
	if !IsUnpublishedSHA256(inst.Manifest().SHA256) {
		t.Fatalf("expected pinned manifest SHA256 to be unpublished, got %q", inst.Manifest().SHA256)
	}
	_, err = inst.Install(context.Background())
	if !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable for unpublished manifest, got %v", err)
	}
	if !strings.Contains(err.Error(), "not published yet") {
		t.Fatalf("unexpected unpublished error message: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected zero HTTP requests for unpublished manifest, got %d", hits.Load())
	}
}

func TestInstallerUninstallBlocksConcurrentInstallAndCachesDiskUsage(t *testing.T) {
	payload, sum := buildTarGz(t, []archiveEntry{
		{name: "libcef.so", body: []byte("elf-fake"), mode: 0o755},
		{name: "edzet-browser-helper", body: []byte("elf-helper"), mode: 0o755},
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	appData := t.TempDir()
	manifest := RuntimeManifest{
		Platform:        "linux/amd64",
		CEFVersion:      "134.3.9-cache",
		ChromiumVersion: "134.0.6998.178",
		ArchiveName:     "Edzet-browser-runtime-linux-amd64.tar.gz",
		Size:            int64(len(payload)),
		SHA256:          sum,
		BinaryRelPath:   "libcef.so",
		HelperRelPath:   "edzet-browser-helper",
	}

	uninstallStarted := make(chan struct{})
	uninstallRelease := make(chan struct{})
	inst, err := NewInstaller(InstallerOptions{
		AppDataDir: appData,
		GOOS:       "linux",
		GOARCH:     "amd64",
		Manifest:   &manifest,
		BaseURL:    srv.URL,
		BeforeUninstall: func(context.Context) error {
			close(uninstallStarted)
			<-uninstallRelease
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// UpdateAvailable is false when uninstalled.
	if inst.UpdateAvailable() {
		t.Fatalf("expected UpdateAvailable == false when uninstalled")
	}

	if _, err := inst.Install(context.Background()); err != nil {
		t.Fatalf("Install: %v", err)
	}

	// VerifyIntegrityCount reports 3 verified files (marker + libcef.so + helper).
	checked, err := inst.VerifyIntegrityCount()
	if err != nil || checked != 3 {
		t.Fatalf("VerifyIntegrityCount = (%d, %v), want (3, nil)", checked, err)
	}
	if inst.UpdateAvailable() {
		t.Fatalf("expected UpdateAvailable == false when installed version matches manifest")
	}

	// DiskUsage caches within TTL and refreshes immediately on InvalidateDiskUsageCache.
	u1, err := inst.DiskUsage()
	if err != nil || u1.EngineBytes == 0 {
		t.Fatalf("DiskUsage 1: %+v, %v", u1, err)
	}
	extraFile := filepath.Join(inst.ProfilesDir(), "default", "extra.dat")
	if err := os.MkdirAll(filepath.Dir(extraFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extraFile, bytes.Repeat([]byte("z"), 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	uCached, _ := inst.DiskUsage()
	if uCached.ProfilesBytes != u1.ProfilesBytes {
		t.Fatalf("expected cached DiskUsage within TTL, got %d vs %d", uCached.ProfilesBytes, u1.ProfilesBytes)
	}
	inst.InvalidateDiskUsageCache()
	uFresh, _ := inst.DiskUsage()
	if uFresh.ProfilesBytes != 2048 {
		t.Fatalf("expected refreshed DiskUsage=2048 after invalidate, got %d", uFresh.ProfilesBytes)
	}

	// UpdateAvailable detects older installed marker version.
	newerManifest := manifest
	newerManifest.CEFVersion = "135.0.0-new"
	newerInst, err := NewInstaller(InstallerOptions{
		AppDataDir: appData,
		GOOS:       "linux",
		GOARCH:     "amd64",
		Manifest:   &newerManifest,
		BaseURL:    srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !newerInst.UpdateAvailable() {
		t.Fatalf("expected UpdateAvailable == true when older runtime marker exists")
	}

	// Uninstall blocks concurrent Install with model.ErrBusy.
	// Remove marker first so Install doesn't short-circuit on VerifyIntegrity() == nil.
	_ = os.Remove(filepath.Join(inst.InstallDir(), installMarkerFile))
	uninstallErrCh := make(chan error, 1)
	go func() {
		uninstallErrCh <- inst.Uninstall(context.Background(), false)
	}()
	<-uninstallStarted

	if _, err := inst.Install(context.Background()); !errors.Is(err, model.ErrBusy) {
		t.Fatalf("expected ErrBusy for Install racing Uninstall, got %v", err)
	}
	close(uninstallRelease)
	if err := <-uninstallErrCh; err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	inst.Wait()
}

func TestWindowsUsesSystemWebView2WithoutArchives(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			t.Setenv(EnvRuntimeBaseURL, "invalid CEF mirror")
			inst, err := NewInstaller(InstallerOptions{AppDataDir: t.TempDir(), GOOS: "windows", GOARCH: arch})
			if err != nil {
				t.Fatal(err)
			}
			m := inst.Manifest()
			if !m.SystemManaged || m.DownloadURL != "" || m.ArchiveName != "" || m.Size != 0 || inst.InstallDir() != "" || inst.systemVersion == nil {
				t.Fatalf("expected system runtime, got %+v", m)
			}
			for _, probe := range []func() (string, error){
				func() (string, error) { return "", nil },
				func() (string, error) { return "", errors.New("loader failure") },
			} {
				inst.systemVersion = probe
				status, err := inst.Install(t.Context())
				if !errors.Is(err, ErrEngineNotInstalled) || status.State != EngineStateNotInstalled || status.Installed || !strings.Contains(status.Error, "WebView2") {
					t.Fatalf("missing system engine: %+v, %v", status, err)
				}
			}
			// Checking again after Windows repairs the runtime must not require
			// restarting Edzet, downloading an archive or creating a marker.
			const version = "152.0.1.2"
			inst.systemVersion = func() (string, error) { return version, nil }
			status, err := inst.Install(t.Context())
			if err != nil || !status.Installed || status.State != EngineStateReady || status.Version != version || status.InstallDir != "" || status.Error != "" || inst.UpdateAvailable() || inst.InstalledVersion() != version {
				t.Fatalf("repaired system engine: %+v, %v", status, err)
			}
			if err := inst.VerifyIntegrity(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(inst.RuntimeDir()); !os.IsNotExist(err) {
				t.Fatalf("unexpected private runtime directory: %v", err)
			}
			if err := os.MkdirAll(inst.ProfilesDir(), 0700); err != nil {
				t.Fatal(err)
			}
			if err := inst.Uninstall(t.Context(), true); !errors.Is(err, model.ErrUnavailable) {
				t.Fatalf("uninstall system runtime: %v", err)
			}
			if _, err := os.Stat(inst.ProfilesDir()); err != nil {
				t.Fatalf("uninstall touched profiles: %v", err)
			}
		})
	}
}
