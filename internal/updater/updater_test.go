package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSemverCompare(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"v0.2.0", "0.1.0", 1}, {"0.1.0", "v0.1.0", 0}, {"v0.1.0", "0.1.1", -1},
		{"1.0.0", "0.99.99", 1}, {"0.10.0", "0.9.0", 1}, {"1.0.0+build.2", "1.0.0", 0},
		{"1.0.0-alpha", "1.0.0", -1}, {"1.0.0-alpha", "1.0.0-alpha.1", -1}, {"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-beta.2", "1.0.0-beta.11", -1}, {"1.0.0-rc.1", "1.0.0-beta.11", 1}, {"1.0.1-rc.1", "1.0.0", 1},
	} {
		got, err := Compare(c.a, c.b)
		if err != nil || got != c.want {
			t.Errorf("Compare(%s, %s) = %d, %v; want %d", c.a, c.b, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "1.0", "01.0.0", "1.0.0-01", "latest", "v1.0.0 ", "1.0.0-", "V1.0.0"} {
		if _, err := Compare(bad, "1.0.0"); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestAssetMatching(t *testing.T) {
	t.Parallel()
	var assets []releaseAsset
	for _, name := range []string{"SHA256SUMS.txt", "Edzet-linux-amd64.tar.gz", "Edzet-linux-arm64.tar.gz", "Edzet-windows-amd64.zip",
		"Edzet-macos-arm64.dmg", "Edzet-macos-arm64.zip", "Edzet-macos-amd64.zip", "edzet-source.zip"} {
		assets = append(assets, releaseAsset{Name: name})
	}
	for platform, want := range map[string]string{
		"darwin/arm64": "Edzet-macos-arm64.zip", "darwin/amd64": "Edzet-macos-amd64.zip",
		"linux/amd64": "Edzet-linux-amd64.tar.gz", "linux/arm64": "Edzet-linux-arm64.tar.gz",
		"windows/amd64": "Edzet-windows-amd64.zip", "windows/arm64": "", "linux/386": "", "freebsd/amd64": "",
	} {
		goos, goarch, _ := strings.Cut(platform, "/")
		got, ok := findAsset(assets, assetNames(goos, goarch)...)
		if got.Name != want || ok != (want != "") {
			t.Errorf("%s matched %q, want %q", platform, got.Name, want)
		}
	}
}

// The names CI publishes are the names the updater looks for.
func TestAssetNamesMatchCI(t *testing.T) {
	t.Parallel()
	read := func(path string) string {
		data, err := os.ReadFile(filepath.Join("..", "..", path))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	jobs := read("build/ci/jobs.sh")
	for _, want := range []string{
		"Edzet-macos-arm64.zip",
		"Edzet-macos-arm64.dmg",
		"Edzet-windows-amd64.zip",
		"Edzet-windows-amd64-setup.exe",
		"Edzet-windows-arm64.zip",
		"Edzet-windows-arm64-setup.exe",
		"SHA256SUMS.txt",
	} {
		if !strings.Contains(jobs, want) {
			t.Errorf("build/ci/jobs.sh does not produce %s", want)
		}
	}
	if !strings.Contains(read("build/linux/package.sh"), `name="Edzet-linux-$arch"`) ||
		!strings.Contains(read("build/windows/package.sh"), `name="Edzet-windows-$arch"`) {
		t.Error("package scripts no longer use the folder names the updater unpacks")
	}
}

// A multi-platform release carries both self-update archives and end-user
// installers (.dmg, .deb, -setup.exe). Even when installers appear first in
// the release JSON, every platform selects its exact self-update archive.
func TestAssetMatchingFullRelease(t *testing.T) {
	t.Parallel()
	allAssets := []string{
		"SHA256SUMS.txt",
		"Edzet-macos-arm64.dmg",
		"Edzet-linux-amd64.deb",
		"Edzet-linux-arm64.deb",
		"Edzet-windows-amd64-setup.exe",
		"Edzet-windows-arm64-setup.exe",
		"Edzet-macos-arm64.zip",
		"Edzet-linux-amd64.tar.gz",
		"Edzet-linux-arm64.tar.gz",
		"Edzet-windows-amd64.zip",
		"Edzet-windows-arm64.zip",
	}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/fauzaanu/edzet/releases/latest" {
			http.NotFound(w, r)
			return
		}
		var assets []releaseAsset
		for _, name := range allAssets {
			assets = append(assets, releaseAsset{
				Name:  name,
				State: "uploaded",
				Size:  1234,
				URL:   server.URL + "/fauzaanu/edzet/releases/download/v0.2.0/" + name,
			})
		}
		_ = json.NewEncoder(w).Encode(release{
			TagName: "v0.2.0",
			Name:    "Edzet 0.2.0",
			Assets:  assets,
		})
	}))
	defer server.Close()

	wantByPlatform := map[string]string{
		"darwin/arm64":  "Edzet-macos-arm64.zip",
		"linux/amd64":   "Edzet-linux-amd64.tar.gz",
		"linux/arm64":   "Edzet-linux-arm64.tar.gz",
		"windows/amd64": "Edzet-windows-amd64.zip",
		"windows/arm64": "Edzet-windows-arm64.zip",
	}
	for platform, want := range wantByPlatform {
		goos, goarch, _ := strings.Cut(platform, "/")
		u := New(Options{Version: "0.1.0", GOOS: goos, GOARCH: goarch, TestBaseURL: server.URL})
		result := u.Check(t.Context())
		if result.Error != "" || !result.UpdateAvailable || result.AssetName != want {
			t.Errorf("%s: Check() = {AssetName:%q UpdateAvailable:%v Error:%q}, want %q",
				platform, result.AssetName, result.UpdateAvailable, result.Error, want)
		}
	}
}

func TestOfficialOriginsOnly(t *testing.T) {
	t.Parallel()
	s, err := newSource(nil, "", "0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, good := range []string{"https://api.github.com/repos/x", "https://github.com/x", "https://objects.githubusercontent.com/x",
		"https://release-assets.githubusercontent.com/x?sig=1", "https://codeload.github.com/x", "https://github.com:443/x"} {
		u, _ := url.Parse(good)
		if err := s.allowed(u); err != nil {
			t.Errorf("%s refused: %v", good, err)
		}
	}
	for _, bad := range []string{"http://github.com/x", "https://example.com/x", "https://github.com.evil.test/x",
		"https://evil-github.com/x", "https://raw.githubusercontent.com/x", "https://user@github.com/x",
		"https://github.com:8443/x", "file:///etc/passwd", "http://127.0.0.1/x"} {
		u, _ := url.Parse(bad)
		if err := s.allowed(u); err == nil {
			t.Errorf("%s was allowed", bad)
		}
	}
	official := "https://github.com/fauzaanu/edzet/releases/download/v1.0.0/Edzet-macos-arm64.zip"
	if err := s.assetURL(official); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{
		"https://github.com/someone/edzet/releases/download/v1.0.0/a.zip",
		"https://github.com/fauzaanu/edzet-fork/releases/download/v1.0.0/a.zip",
		"https://github.com/fauzaanu/edzet/releases/download/../../../../other/a.zip",
		"https://github.com/fauzaanu/edzet/releases/download/%2e%2e/a.zip",
		"https://objects.githubusercontent.com/fauzaanu/edzet/releases/download/v1.0.0/a.zip",
		"http://github.com/fauzaanu/edzet/releases/download/v1.0.0/a.zip",
		"https://downloads.example.com/a.zip",
	} {
		if err := s.assetURL(bad); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestRedirectToUntrustedHostIsRefused(t *testing.T) {
	t.Parallel()
	var reached bool
	evil := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer evil.Close()
	for _, to := range []string{evil.URL + "/x", "http://github.com/x", "https://example.com/x"} {
		official := httptest.NewServer(http.RedirectHandler(to, http.StatusFound))
		u := New(Options{Version: "0.1.0", TestBaseURL: official.URL})
		result := u.Check(t.Context())
		official.Close()
		if !strings.Contains(result.Error, "outside GitHub") || result.UpdateAvailable {
			t.Errorf("redirect to %s: %+v", to, result)
		}
	}
	if reached {
		t.Fatal("the untrusted host was contacted")
	}
}

type entry struct {
	name string
	body string
	mode os.FileMode
}

func zipBytes(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buffer bytes.Buffer
	w := zip.NewWriter(&buffer)
	for _, e := range entries {
		header := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode == 0 {
			e.mode = 0o644
		}
		header.SetMode(e.mode)
		f, err := w.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(e.body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func tarBytes(t *testing.T, headers []tar.Header, bodies []string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	zipped := gzip.NewWriter(&buffer)
	w := tar.NewWriter(zipped)
	for i := range headers {
		headers[i].Size = int64(len(bodies[i]))
		if err := w.WriteHeader(&headers[i]); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(bodies[i]))
	}
	_ = w.Close()
	_ = zipped.Close()
	return buffer.Bytes()
}

func TestExtractionRefusesEscapesLinksAndBombs(t *testing.T) {
	t.Parallel()
	link := func(kind byte, to string) []byte {
		return tarBytes(t, []tar.Header{{Name: "link", Typeflag: kind, Linkname: to, Mode: 0o777}}, []string{""})
	}
	cases := map[string]struct {
		name   string
		data   []byte
		bounds limits
	}{
		"parent":     {"a.zip", zipBytes(t, entry{name: "../escape", body: "x"}), defaultLimits},
		"nested":     {"a.zip", zipBytes(t, entry{name: "Edzet.app/../../escape", body: "x"}), defaultLimits},
		"absolute":   {"a.zip", zipBytes(t, entry{name: "/tmp/escape", body: "x"}), defaultLimits},
		"backslash":  {"a.zip", zipBytes(t, entry{name: `..\escape`, body: "x"}), defaultLimits},
		"zipsymlink": {"a.zip", zipBytes(t, entry{name: "link", body: "/etc", mode: os.ModeSymlink | 0o777}), defaultLimits},
		"tarparent":  {"a.tar.gz", tarBytes(t, []tar.Header{{Name: "../escape", Typeflag: tar.TypeReg}}, []string{"x"}), defaultLimits},
		"tarsymlink": {"a.tar.gz", link(tar.TypeSymlink, "../.."), defaultLimits},
		"hardlink":   {"a.tar.gz", link(tar.TypeLink, "../escape"), defaultLimits},
		"bytes":      {"a.zip", zipBytes(t, entry{name: "big", body: strings.Repeat("x", 100)}), limits{entries: 10, bytes: 99}},
		"entries":    {"a.zip", zipBytes(t, entry{name: "a"}, entry{name: "b"}), limits{entries: 1, bytes: 10}},
		"duplicate":  {"a.zip", zipBytes(t, entry{name: "a"}, entry{name: "a"}), defaultLimits},
	}
	for label, c := range cases {
		t.Run(label, func(t *testing.T) {
			base := t.TempDir()
			dir := filepath.Join(base, "out")
			archive := filepath.Join(base, "archive")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(archive, c.data, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := extract(t.Context(), archive, c.name, dir, c.bounds); err == nil {
				t.Fatal("unsafe archive was accepted")
			}
			if _, err := os.Lstat(filepath.Join(base, "escape")); !os.IsNotExist(err) {
				t.Fatal("an entry escaped")
			}
		})
	}
	t.Run("macOS metadata is skipped", func(t *testing.T) {
		base := t.TempDir()
		archive := filepath.Join(base, "a")
		_ = os.WriteFile(archive, zipBytes(t, entry{name: "__MACOSX/x", body: "x"}, entry{name: "Edzet.app/._Contents", body: "x"},
			entry{name: "Edzet.app/Contents/ok", body: "ok", mode: 0o755 | os.ModeSetuid}), 0o600)
		dir := t.TempDir()
		if err := extract(t.Context(), archive, "a.zip", dir, defaultLimits); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(dir, "Edzet.app", "Contents", "ok"))
		if err != nil || info.Mode()&os.ModeSetuid != 0 {
			t.Fatalf("%v %v", info, err)
		}
		for _, name := range []string{"__MACOSX", "Edzet.app/._Contents"} {
			if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
				t.Errorf("%s was written", name)
			}
		}
	})
}

func plist(id, version string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>
<key>CFBundleDocumentTypes</key><array><dict><key>CFBundleIdentifier</key><string>nested</string></dict></array>
<key>CFBundleExecutable</key><string>edzet</string>
<key>CFBundleIdentifier</key><string>` + id + `</string>
<key>NSHighResolutionCapable</key><true/>
<key>CFBundleShortVersionString</key><string>` + version + `</string>
</dict></plist>`
}

func appZip(t *testing.T, id, version, program string) []byte {
	return zipBytes(t, entry{name: "Edzet.app/Contents/Info.plist", body: plist(id, version)},
		entry{name: "Edzet.app/Contents/MacOS/edzet", body: program, mode: 0o755})
}

func sum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// fixture is a fake GitHub with one release and an installed old app.
type fixture struct {
	t         *testing.T
	server    *httptest.Server
	asset     string
	data      []byte
	digest    string
	checksums string
	size      int64
	served    func(w http.ResponseWriter, r *http.Request)
	installed string
	updater   *Updater
	mu        sync.Mutex
	stages    []State
	done      chan State
	restarted []string
}

func newFixture(t *testing.T, goos string, data []byte) *fixture {
	t.Helper()
	f := &fixture{t: t, data: data, digest: "sha256:" + sum(data), size: int64(len(data)), done: make(chan State, 4)}
	f.asset = assetNames(goos, "arm64")[0]
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		download := "/fauzaanu/edzet/releases/download/v0.2.0/"
		switch r.URL.Path {
		case "/repos/fauzaanu/edzet/releases/latest":
			assets := []releaseAsset{{Name: f.asset, Size: f.size, Digest: f.digest, URL: f.server.URL + download + f.asset}}
			if f.checksums != "" {
				assets = append(assets, releaseAsset{Name: "SHA256SUMS.txt", Size: int64(len(f.checksums)), URL: f.server.URL + download + "SHA256SUMS.txt"})
			}
			_ = json.NewEncoder(w).Encode(release{TagName: "v0.2.0", Name: "Edzet 0.2.0", Body: "## New", Assets: assets,
				HTMLURL: "https://evil.example/releases"})
		case download + "SHA256SUMS.txt":
			_, _ = w.Write([]byte(f.checksums))
		case download + f.asset:
			if f.served != nil {
				f.served(w, r)
				return
			}
			_, _ = w.Write(f.data)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.server.Close)
	root := t.TempDir()
	executable := filepath.Join(root, "edzet")
	f.installed = executable
	if goos == "darwin" {
		f.installed = filepath.Join(root, "Edzet.app")
		executable = filepath.Join(f.installed, "Contents", "MacOS", "edzet")
	}
	if goos == "windows" {
		executable = filepath.Join(root, "Edzet.exe")
		f.installed = executable
	}
	if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.updater = New(Options{
		Version: "0.1.0", GOOS: goos, GOARCH: "arm64", Executable: executable, TestBaseURL: f.server.URL,
		Signature: func(context.Context, string) error { return nil },
		Binary: func(file string) error {
			data, err := os.ReadFile(file)
			if err == nil && string(data) == "corrupt" {
				err = errors.New("not a program")
			}
			return err
		},
		Relaunch: func(path string, _ bool) error { f.restarted = append(f.restarted, path); return nil },
		Progress: func(p Progress) {
			f.mu.Lock()
			f.stages = append(f.stages, p.Stage)
			f.mu.Unlock()
			if p.Stage == StateReady || p.Stage == StateError || p.Stage == StateAvailable {
				f.done <- p.Stage
			}
		},
	})
	return f
}

func (f *fixture) program() string {
	f.t.Helper()
	path := f.installed
	if strings.HasSuffix(path, ".app") {
		path = filepath.Join(path, "Contents", "MacOS", "edzet")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatalf("the app is gone: %v", err)
	}
	return string(data)
}

// install checks, starts and waits for the end of an install.
func (f *fixture) install() Status {
	f.t.Helper()
	if result := f.updater.Check(f.t.Context()); !result.UpdateAvailable {
		f.t.Fatalf("check = %+v", result)
	}
	if _, err := f.updater.Start(); err != nil {
		f.t.Fatal(err)
	}
	return f.wait()
}

func (f *fixture) wait() Status {
	f.t.Helper()
	select {
	case <-f.done:
	case <-time.After(10 * time.Second):
		f.t.Fatal("install did not finish")
	}
	return f.updater.Status()
}

// clean reports leftovers beside the installed app.
func (f *fixture) clean() {
	f.t.Helper()
	entries, err := os.ReadDir(filepath.Dir(f.installed))
	if err != nil || len(entries) != 1 {
		f.t.Fatalf("leftovers beside the app: %v %v", entries, err)
	}
}

func TestCheckStates(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "darwin", appZip(t, bundleID, "0.2.0", "new"))
	result := f.updater.Check(t.Context())
	if result.CurrentVersion != "0.1.0" || result.LatestVersion != "0.2.0" || result.AssetName != "Edzet-macos-arm64.zip" ||
		result.AssetSize != f.size || result.ReleaseURL != ReleasesPage || result.CheckedAt == "" {
		t.Fatalf("%+v", result)
	}
	if status := f.updater.Status(); status.State != StateAvailable || !status.Installable || status.Repository != "fauzaanu/edzet" {
		t.Fatalf("%+v", status)
	}
	f.updater.current = "0.2.0"
	if result := f.updater.Check(t.Context()); result.UpdateAvailable || f.updater.Status().State != StateUpToDate {
		t.Fatalf("%+v", result)
	}
	f.server.Close()
	if result := f.updater.Check(t.Context()); result.Error == "" || f.updater.Status().State != StateError {
		t.Fatalf("offline = %+v", result)
	}
	if _, err := f.updater.Start(); err == nil {
		t.Fatal("installed without a release")
	}
}

func TestNoReleaseAndPrereleaseChannel(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/fauzaanu/edzet/releases" {
			_, _ = w.Write([]byte(`[{"tag_name":"v0.2.0"},{"tag_name":"v0.3.0-rc.1","prerelease":true},
				{"tag_name":"v9.0.0","draft":true},{"tag_name":"nightly"}]`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	stable := New(Options{Version: "0.1.0", TestBaseURL: server.URL}).Check(t.Context())
	if !strings.Contains(stable.Error, "no published release") {
		t.Fatalf("%+v", stable)
	}
	pre := New(Options{Version: "0.3.0-beta", TestBaseURL: server.URL}).Check(t.Context())
	if pre.LatestVersion != "0.3.0-rc.1" || !pre.UpdateAvailable {
		t.Fatalf("%+v", pre)
	}
}

func TestInstallBundle(t *testing.T) {
	t.Parallel()
	for _, atomicSwap := range []bool{true, false} {
		data := appZip(t, bundleID, "0.2.0", "new")
		f := newFixture(t, "darwin", data)
		f.checksums = sum(data) + "  " + f.asset + "\n"
		if !atomicSwap {
			f.updater.swap.exchange = nil
		}
		status := f.install()
		if status.State != StateReady || status.Progress.Percent != 100 || status.Progress.DownloadedBytes != f.size {
			t.Fatalf("%+v", status)
		}
		if f.program() != "new" {
			t.Fatal("the app was not replaced")
		}
		f.clean()
		if !strings.Contains(strings.Join(stateNames(f.stages), " "), "downloading verifying ready_to_restart") {
			t.Fatalf("stages = %v", f.stages)
		}
		// A later check or install leaves the installed update waiting.
		if f.updater.Check(t.Context()); f.updater.Status().State != StateReady {
			t.Fatal("check lost the restart state")
		}
		if _, err := f.updater.Start(); err == nil {
			t.Fatal("installed twice")
		}
		if err := f.updater.Restart(); err != nil || len(f.restarted) != 1 || f.restarted[0] != f.installed {
			t.Fatalf("restart = %v %v", f.restarted, err)
		}
	}
}

func stateNames(states []State) []string {
	var names []string
	for _, s := range states {
		if len(names) == 0 || names[len(names)-1] != string(s) {
			names = append(names, string(s))
		}
	}
	return names
}

func TestInstallRefusals(t *testing.T) {
	t.Parallel()
	good := appZip(t, bundleID, "0.2.0", "new")
	zeros := strings.Repeat("0", 64)
	cases := map[string]struct {
		data    []byte
		prepare func(*fixture)
		want    string
	}{
		"digest mismatch":    {good, func(f *fixture) { f.digest = "sha256:" + zeros }, "does not match the release checksum"},
		"checksums mismatch": {good, func(f *fixture) { f.digest, f.checksums = "", zeros+"  "+f.asset }, "does not match the release checksum"},
		"sources disagree":   {good, func(f *fixture) { f.checksums = zeros + " *" + f.asset }, "two different checksums"},
		"no checksum":        {good, func(f *fixture) { f.digest = "" }, "no checksum"},
		"bad digest":         {good, func(f *fixture) { f.digest = "md5:abc" }, "unusable digest"},
		"short download":     {good, func(f *fixture) { f.size++ }, "incomplete"},
		"long download":      {good, func(f *fixture) { f.size-- }, "larger than"},
		"wrong bundle":       {appZip(t, "com.example.app", "0.2.0", "new"), nil, "bundle identifier"},
		"wrong version":      {appZip(t, bundleID, "0.0.9", "new"), nil, "not 0.2.0"},
		"corrupt program":    {appZip(t, bundleID, "0.2.0", "corrupt"), nil, "not a program"},
		"no app":             {zipBytes(t, entry{name: "readme"}), nil, "not an Edzet app"},
		"zip slip":           {zipBytes(t, entry{name: "../../x", body: "x"}), nil, "unsafe path"},
		"bad signature": {good, func(f *fixture) {
			f.updater.signature = func(context.Context, string) error { return errors.New("unsigned") }
		}, "unsigned"},
		"untrusted redirect": {good, func(f *fixture) {
			f.served = func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "https://example.com/payload", http.StatusFound)
			}
		}, "outside GitHub"},
	}
	for label, c := range cases {
		t.Run(label, func(t *testing.T) {
			f := newFixture(t, "darwin", c.data)
			if c.prepare != nil {
				c.prepare(f)
			}
			status := f.install()
			if status.State != StateError || !strings.Contains(status.Error, c.want) {
				t.Fatalf("%+v, want %q", status, c.want)
			}
			if f.program() != "old" {
				t.Fatal("the old app was changed")
			}
			f.clean()
			if err := f.updater.Restart(); err == nil || len(f.restarted) != 0 {
				t.Fatal("restart offered after a failure")
			}
		})
	}
}

func TestFailedSwapRollsBack(t *testing.T) {
	t.Parallel()
	// The installed copy fails verification after the swap, or a rename fails.
	secondVerify := func(f *fixture) {
		calls := 0
		f.updater.signature = func(context.Context, string) error {
			if calls++; calls > 1 {
				return errors.New("broken after the swap")
			}
			return nil
		}
	}
	for label, prepare := range map[string]func(*fixture){
		"atomic exchange": secondVerify,
		"two renames":     func(f *fixture) { secondVerify(f); f.updater.swap.exchange = nil },
		"new app cannot move in": func(f *fixture) {
			f.updater.swap.exchange = nil
			f.updater.swap.rename = func(from, to string) error {
				if to == f.installed && strings.Contains(from, stagingPrefix) {
					return errors.New("disk says no")
				}
				return os.Rename(from, to)
			}
		},
		"old app cannot move aside": func(f *fixture) {
			f.updater.swap.exchange = nil
			f.updater.swap.rename = func(string, string) error { return errors.New("read only") }
		},
	} {
		t.Run(label, func(t *testing.T) {
			f := newFixture(t, "darwin", appZip(t, bundleID, "0.2.0", "new"))
			prepare(f)
			if status := f.install(); status.State != StateError {
				t.Fatalf("%+v", status)
			}
			if f.program() != "old" {
				t.Fatal("the old app was not restored")
			}
			f.clean()
		})
	}
}

func TestInstallBinaries(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{"linux", "windows"} {
		for _, program := range []string{"new", "corrupt"} {
			var data []byte
			if goos == "linux" {
				data = tarBytes(t, []tar.Header{{Name: "Edzet-linux-arm64/", Typeflag: tar.TypeDir, Mode: 0o755},
					{Name: "Edzet-linux-arm64/edzet", Typeflag: tar.TypeReg, Mode: 0o755}}, []string{"", program})
			} else {
				data = zipBytes(t, entry{name: "Edzet-windows-arm64/Edzet.exe", body: program})
			}
			f := newFixture(t, goos, data)
			status := f.install()
			if program == "new" && (status.State != StateReady || f.program() != "new") {
				t.Fatalf("%s: %+v", goos, status)
			}
			if program == "corrupt" && (status.State != StateError || f.program() != "old") {
				t.Fatalf("%s: %+v", goos, status)
			}
			// Only Windows may keep the old program until the next start.
			if goos != "windows" {
				f.clean()
			}
		}
	}
}

func TestBinaryRollbackAfterSwap(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{"linux", "windows"} {
		dir := t.TempDir()
		installed, staged := filepath.Join(dir, "edzet"), filepath.Join(dir, "next")
		_ = os.WriteFile(installed, []byte("old"), 0o755)
		_ = os.WriteFile(staged, []byte("new"), 0o755)
		err := swapper{goos: goos, rename: os.Rename}.apply(t.Context(), target{path: installed}, staged,
			func(context.Context, string) error { return errors.New("broken") })
		data, readErr := os.ReadFile(installed)
		if err == nil || readErr != nil || string(data) != "old" {
			t.Fatalf("%s: %q %v %v", goos, data, err, readErr)
		}
		// A missing staged file leaves the program in place.
		err = swapper{goos: goos, rename: os.Rename}.apply(t.Context(), target{path: installed}, filepath.Join(dir, "missing"), nil)
		if data, _ := os.ReadFile(installed); err == nil || string(data) != "old" {
			t.Fatalf("%s: %q %v", goos, data, err)
		}
	}
}

func TestCancelDownload(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "darwin", appZip(t, bundleID, "0.2.0", "new"))
	started := make(chan struct{})
	f.served = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.FormatInt(f.size, 10))
		_, _ = w.Write(f.data[:10])
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}
	f.updater.Check(t.Context())
	if _, err := f.updater.Start(); err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := f.updater.Start(); err == nil {
		t.Fatal("two downloads at once")
	}
	f.updater.Cancel()
	status := f.wait()
	if status.State != StateAvailable || status.Error != "" || f.program() != "old" {
		t.Fatalf("%+v", status)
	}
	f.clean()
	f.updater.Close()
	if _, err := f.updater.Start(); err == nil {
		t.Fatal("started while closing")
	}
}

func TestStalledDownloadFails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "darwin", appZip(t, bundleID, "0.2.0", "new"))
	f.updater.idleTimeout = 100 * time.Millisecond
	f.served = func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}
	if status := f.install(); status.State != StateError || !strings.Contains(status.Error, "stopped responding") {
		t.Fatalf("%+v", status)
	}
}

func TestDevelopmentBuildsAreNeverReplaced(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ goos, path string }{
		{"darwin", "/Users/x/edzet/build/bin/edzet"},
		{"darwin", "/usr/local/bin/edzet"},
		{"darwin", "/var/folders/a/go-build123/b001/exe/edzet"},
		{"darwin", "/private/var/folders/a/AppTranslocation/B/d/Edzet.app/Contents/MacOS/edzet"},
		{"darwin", "/Volumes/Edzet/Edzet.app/Contents/MacOS/edzet"},
		{"linux", "/tmp/updater.test"},
		{"linux", "/home/x/edzet/build/bin/edzet"},
		{"windows", "/x/main.exe"},
		{"linux", ""},
	} {
		if found, err := locate(c.path, c.goos); err == nil {
			t.Errorf("%s %s would be replaced: %+v", c.goos, c.path, found)
		}
	}
	if found, err := locate("/Applications/Edzet.app/Contents/MacOS/edzet", "darwin"); err != nil || filepath.ToSlash(found.path) != "/Applications/Edzet.app" || !found.bundle {
		t.Fatal(found, err)
	}
	f := newFixture(t, "darwin", appZip(t, bundleID, "0.2.0", "new"))
	dev := New(Options{Version: "0.1.0", GOOS: "darwin", GOARCH: "arm64", TestBaseURL: f.server.URL, Executable: "/x/build/bin/edzet"})
	dev.Check(t.Context())
	status, err := dev.Start()
	if err == nil || !strings.Contains(err.Error(), "development") || status.Installable || status.InstallNote == "" {
		t.Fatalf("%+v %v", status, err)
	}
}

func TestCleanUpRemovesOnlyUpdateLeftovers(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "darwin", nil)
	dir := filepath.Dir(f.installed)
	for _, name := range []string{"Edzet.app.edzet-backup", "Edzet.app.edzet-staged", ".edzet-update-123", "Other.app", ".edzet-package.1"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f.updater.CleanUp()
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != ".edzet-package.1,Edzet.app,Other.app" {
		t.Fatal(names)
	}
}

func TestLocateElectronLayouts(t *testing.T) {
	t.Parallel()

	// macOS: both Contents/MacOS/Edzet and Contents/Resources/bin/edzet-core resolve to Edzet.app.
	for _, p := range []string{
		"/Applications/Edzet.app/Contents/MacOS/Edzet",
		"/Applications/Edzet.app/Contents/Resources/bin/edzet-core",
	} {
		found, err := locate(p, "darwin")
		if err != nil || filepath.ToSlash(found.path) != "/Applications/Edzet.app" ||
			!found.bundle || filepath.ToSlash(found.launch) != "/Applications/Edzet.app" {
			t.Errorf("darwin locate(%q) = %+v, %v", p, found, err)
		}
	}
	for _, p := range []string{
		"/private/var/folders/a/AppTranslocation/B/d/Edzet.app/Contents/Resources/bin/edzet-core",
		"/Volumes/Edzet/Edzet.app/Contents/Resources/bin/edzet-core",
		"/Users/x/dives/build/bin/edzet-core",
		"/Applications/Edzet.app/Contents/Resources/bin/other",
	} {
		if found, err := locate(p, "darwin"); err == nil {
			t.Errorf("darwin locate(%q) should fail, got %+v", p, found)
		}
	}

	// Windows Electron bundle: <appDir>/resources/bin/edzet-core.exe with <appDir>/Edzet.exe.
	winApp := filepath.Join(t.TempDir(), "Edzet")
	winCore := filepath.Join(winApp, "resources", "bin", "edzet-core.exe")
	winLauncher := filepath.Join(winApp, "Edzet.exe")
	if err := os.MkdirAll(filepath.Dir(winCore), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(winCore, []byte("core"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Missing Edzet.exe beside resources/ must be rejected.
	if found, err := locate(winCore, "windows"); err == nil {
		t.Errorf("windows core without Edzet.exe should fail, got %+v", found)
	}
	if err := os.WriteFile(winLauncher, []byte("electron"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, exe := range []string{winCore, winLauncher} {
		found, err := locate(exe, "windows")
		if err != nil || found.path != winApp || !found.bundle || found.launch != winLauncher {
			t.Errorf("windows locate(%q) = %+v, %v", exe, found, err)
		}
	}

	// Legacy single-file Windows Edzet.exe (no resources/ folder).
	winLegacyDir := t.TempDir()
	winLegacy := filepath.Join(winLegacyDir, "Edzet.exe")
	if err := os.WriteFile(winLegacy, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if found, err := locate(winLegacy, "windows"); err != nil || found.path != winLegacy || found.bundle || found.launch != winLegacy {
		t.Errorf("windows legacy locate = %+v, %v", found, err)
	}

	// Linux Electron bundle: <appDir>/resources/bin/edzet-core with <appDir>/edzet.
	linApp := filepath.Join(t.TempDir(), "edzet")
	linCore := filepath.Join(linApp, "resources", "bin", "edzet-core")
	linLauncher := filepath.Join(linApp, "edzet")
	if err := os.MkdirAll(filepath.Dir(linCore), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(linCore, []byte("core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if found, err := locate(linCore, "linux"); err == nil {
		t.Errorf("linux core without edzet launcher should fail, got %+v", found)
	}
	if err := os.WriteFile(linLauncher, []byte("electron"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, exe := range []string{linCore, linLauncher} {
		found, err := locate(exe, "linux")
		if err != nil || found.path != linApp || !found.bundle || found.launch != linLauncher {
			t.Errorf("linux locate(%q) = %+v, %v", exe, found, err)
		}
	}

	// Legacy single-file Linux edzet (no resources/ folder).
	linLegacy := filepath.Join(t.TempDir(), "edzet")
	if err := os.WriteFile(linLegacy, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if found, err := locate(linLegacy, "linux"); err != nil || found.path != linLegacy || found.bundle || found.launch != linLegacy {
		t.Errorf("linux legacy locate = %+v, %v", found, err)
	}
}

func TestElectronArchiveLimits(t *testing.T) {
	t.Parallel()
	// Electron 45 bundles are ~130-160 MB compressed and ~310-400 MB unpacked.
	if MaxArchiveBytes < 512<<20 {
		t.Fatalf("MaxArchiveBytes = %d, too small for Electron bundles", MaxArchiveBytes)
	}
	if MaxExtractedBytes < 1<<30 {
		t.Fatalf("MaxExtractedBytes = %d, too small for Electron bundles", MaxExtractedBytes)
	}
	if MaxExtractedEntries < 5000 {
		t.Fatalf("MaxExtractedEntries = %d, too small for Electron bundles", MaxExtractedEntries)
	}
	u := New(Options{Version: "0.7.0", GOOS: "windows", GOARCH: "amd64"})
	if u.maxDownload != MaxArchiveBytes || u.limits.bytes != MaxExtractedBytes || u.limits.entries != MaxExtractedEntries {
		t.Fatalf("updater limits mismatch: maxDownload=%d limits=%+v", u.maxDownload, u.limits)
	}
}

func TestExtractionInternalRelativeSymlinks(t *testing.T) {
	t.Parallel()
	t.Run("macOS Electron framework relative symlink allowed", func(t *testing.T) {
		archive := filepath.Join(t.TempDir(), "Edzet.zip")
		data := zipBytes(t,
			entry{name: "Edzet.app/Contents/Frameworks/Electron Framework.framework/Versions/A/Electron Framework", body: "bin", mode: 0o755},
			entry{name: "Edzet.app/Contents/Frameworks/Electron Framework.framework/Versions/Current", body: "A", mode: os.ModeSymlink | 0o777},
			entry{name: "Edzet.app/Contents/Frameworks/Electron Framework.framework/Electron Framework", body: "Versions/Current/Electron Framework", mode: os.ModeSymlink | 0o777},
		)
		if err := os.WriteFile(archive, data, 0o600); err != nil {
			t.Fatal(err)
		}
		out := t.TempDir()
		if err := extract(t.Context(), archive, "Edzet.zip", out, defaultLimits); err != nil {
			t.Fatalf("valid framework symlinks refused: %v", err)
		}
		target, err := os.Readlink(filepath.Join(out, "Edzet.app", "Contents", "Frameworks", "Electron Framework.framework", "Versions", "Current"))
		if err != nil || target != "A" {
			t.Fatalf("readlink Current = %q, %v", target, err)
		}
	})

	for label, entries := range map[string][]entry{
		"escapes root": {
			{name: "Edzet.app/Contents/bad", body: "../../../etc/passwd", mode: os.ModeSymlink | 0o777},
		},
		"escapes bundle": {
			{name: "Edzet.app/bad", body: "../Other.app/x", mode: os.ModeSymlink | 0o777},
		},
		"top-level symlink": {
			{name: "Edzet.app", body: "other", mode: os.ModeSymlink | 0o777},
		},
		"duplicate over regular file": {
			{name: "Edzet.app/Contents/f", body: "data", mode: 0o644},
			{name: "Edzet.app/Contents/f", body: "other", mode: os.ModeSymlink | 0o777},
		},
	} {
		t.Run(label, func(t *testing.T) {
			archive := filepath.Join(t.TempDir(), "bad.zip")
			if err := os.WriteFile(archive, zipBytes(t, entries...), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := extract(t.Context(), archive, "bad.zip", t.TempDir(), defaultLimits); err == nil {
				t.Fatalf("%s was accepted", label)
			}
		})
	}
}

func TestInstallElectronMacOSFromCoreBinary(t *testing.T) {
	t.Parallel()
	data := zipBytes(t,
		entry{name: "Edzet.app/Contents/Info.plist", body: plist(bundleID, "0.2.0")},
		entry{name: "Edzet.app/Contents/MacOS/edzet", body: "new-shell", mode: 0o755},
		entry{name: "Edzet.app/Contents/Resources/bin/edzet-core", body: "new-core", mode: 0o755},
		entry{name: "Edzet.app/Contents/Resources/app/package.json", body: `{"main":"dist/main.js"}`},
		entry{name: "Edzet.app/Contents/Resources/app/dist/main.js", body: "console.log('ok');"},
		entry{name: "Edzet.app/Contents/Frameworks/F.framework/Versions/A/F", body: "fw", mode: 0o755},
		entry{name: "Edzet.app/Contents/Frameworks/F.framework/Versions/Current", body: "A", mode: os.ModeSymlink | 0o777},
	)
	f := newFixture(t, "darwin", data)
	// Point executable at Contents/Resources/bin/edzet-core (real Electron runtime path).
	coreExe := filepath.Join(f.installed, "Contents", "Resources", "bin", "edzet-core")
	if err := os.MkdirAll(filepath.Dir(coreExe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(coreExe, []byte("old-core"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.updater.executable = coreExe
	f.updater.target = sync.OnceValues(f.updater.installTarget)

	status := f.install()
	if status.State != StateReady {
		t.Fatalf("status = %+v", status)
	}
	gotCore, err := os.ReadFile(coreExe)
	if err != nil || string(gotCore) != "new-core" {
		t.Fatalf("core after update = %q, %v", gotCore, err)
	}
	if err := f.updater.Restart(); err != nil || len(f.restarted) != 1 || f.restarted[0] != f.installed {
		t.Fatalf("restart = %v %v", f.restarted, err)
	}
}

func TestInstallElectronLinuxBundle(t *testing.T) {
	t.Parallel()
	makeArchive := func(launcher, core string, includeMain bool) []byte {
		headers := []tar.Header{
			{Name: "Edzet-linux-arm64/", Typeflag: tar.TypeDir, Mode: 0o755},
			{Name: "Edzet-linux-arm64/edzet", Typeflag: tar.TypeReg, Mode: 0o755},
			{Name: "Edzet-linux-arm64/resources/bin/edzet-core", Typeflag: tar.TypeReg, Mode: 0o755},
			{Name: "Edzet-linux-arm64/resources/app/package.json", Typeflag: tar.TypeReg, Mode: 0o644},
		}
		bodies := []string{"", launcher, core, `{"main":"dist/main.js"}`}
		if includeMain {
			headers = append(headers, tar.Header{Name: "Edzet-linux-arm64/resources/app/dist/main.js", Typeflag: tar.TypeReg, Mode: 0o644})
			bodies = append(bodies, "new-main")
		}
		return tarBytes(t, headers, bodies)
	}

	newLinuxBundleFixture := func(t *testing.T, data []byte) (*fixture, string, string) {
		t.Helper()
		f := newFixture(t, "linux", data)
		appDir := filepath.Join(t.TempDir(), "edzet")
		launcher := filepath.Join(appDir, "edzet")
		core := filepath.Join(appDir, "resources", "bin", "edzet-core")
		if err := os.MkdirAll(filepath.Dir(core), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(launcher, []byte("old-shell"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(core, []byte("old-core"), 0o755); err != nil {
			t.Fatal(err)
		}
		f.installed = appDir
		f.updater.executable = core
		f.updater.target = sync.OnceValues(f.updater.installTarget)
		return f, appDir, launcher
	}

	t.Run("success swaps full bundle and relaunches GUI binary", func(t *testing.T) {
		f, appDir, launcher := newLinuxBundleFixture(t, makeArchive("new-shell", "new-core", true))
		status := f.install()
		if status.State != StateReady {
			t.Fatalf("status = %+v", status)
		}
		if got, _ := os.ReadFile(launcher); string(got) != "new-shell" {
			t.Fatalf("launcher = %q", got)
		}
		if got, _ := os.ReadFile(filepath.Join(appDir, "resources", "bin", "edzet-core")); string(got) != "new-core" {
			t.Fatalf("core = %q", got)
		}
		if got, _ := os.ReadFile(filepath.Join(appDir, "resources", "app", "dist", "main.js")); string(got) != "new-main" {
			t.Fatalf("main.js = %q", got)
		}
		f.clean()
		if err := f.updater.Restart(); err != nil || len(f.restarted) != 1 || f.restarted[0] != launcher {
			t.Fatalf("restart = %v %v, want %q", f.restarted, err, launcher)
		}
	})

	t.Run("corrupt core binary leaves old bundle intact", func(t *testing.T) {
		f, _, launcher := newLinuxBundleFixture(t, makeArchive("new-shell", "corrupt", true))
		status := f.install()
		if status.State != StateError || !strings.Contains(status.Error, "core executable") {
			t.Fatalf("status = %+v", status)
		}
		if got, _ := os.ReadFile(launcher); string(got) != "old-shell" {
			t.Fatalf("launcher was modified: %q", got)
		}
		f.clean()
	})

	t.Run("missing main.js leaves old bundle intact", func(t *testing.T) {
		f, _, launcher := newLinuxBundleFixture(t, makeArchive("new-shell", "new-core", false))
		status := f.install()
		if status.State != StateError || !strings.Contains(status.Error, "main.js") {
			t.Fatalf("status = %+v", status)
		}
		if got, _ := os.ReadFile(launcher); string(got) != "old-shell" {
			t.Fatalf("launcher was modified: %q", got)
		}
		f.clean()
	})
}

func TestInstallElectronWindowsBundle(t *testing.T) {
	t.Parallel()
	makeArchive := func(launcher, core string, includeMain bool) []byte {
		entries := []entry{
			{name: "Edzet-windows-arm64/Edzet.exe", body: launcher, mode: 0o755},
			{name: "Edzet-windows-arm64/ffmpeg.dll", body: "dll"},
			{name: "Edzet-windows-arm64/resources/bin/edzet-core.exe", body: core, mode: 0o755},
			{name: "Edzet-windows-arm64/resources/app/package.json", body: `{"main":"dist/main.js"}`},
		}
		if includeMain {
			entries = append(entries, entry{name: "Edzet-windows-arm64/resources/app/dist/main.js", body: "new-main"})
		}
		return zipBytes(t, entries...)
	}

	newWindowsBundleFixture := func(t *testing.T, data []byte) (*fixture, string, string) {
		t.Helper()
		f := newFixture(t, "windows", data)
		appDir := filepath.Join(t.TempDir(), "Edzet")
		launcher := filepath.Join(appDir, "Edzet.exe")
		core := filepath.Join(appDir, "resources", "bin", "edzet-core.exe")
		if err := os.MkdirAll(filepath.Dir(core), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(launcher, []byte("old-shell"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(core, []byte("old-core"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(appDir, "Uninstall.exe"), []byte("uninstaller"), 0o755); err != nil {
			t.Fatal(err)
		}
		f.installed = appDir
		f.updater.executable = core
		f.updater.target = sync.OnceValues(f.updater.installTarget)
		return f, appDir, launcher
	}

	t.Run("stages verified bundle beside app dir, preserves Uninstall.exe, relaunches Edzet.exe", func(t *testing.T) {
		f, appDir, launcher := newWindowsBundleFixture(t, makeArchive("new-shell", "new-core", true))
		status := f.install()
		if status.State != StateReady {
			t.Fatalf("status = %+v", status)
		}
		staged := appDir + stagedSuffix
		if got, err := os.ReadFile(filepath.Join(staged, "Edzet.exe")); err != nil || string(got) != "new-shell" {
			t.Fatalf("staged Edzet.exe = %q, %v", got, err)
		}
		if got, err := os.ReadFile(filepath.Join(staged, "resources", "bin", "edzet-core.exe")); err != nil || string(got) != "new-core" {
			t.Fatalf("staged edzet-core.exe = %q, %v", got, err)
		}
		if got, err := os.ReadFile(filepath.Join(staged, "Uninstall.exe")); err != nil || string(got) != "uninstaller" {
			t.Fatalf("preserved Uninstall.exe = %q, %v", got, err)
		}
		if err := f.updater.Restart(); err != nil || len(f.restarted) != 1 || f.restarted[0] != launcher {
			t.Fatalf("restart = %v %v, want %q", f.restarted, err, launcher)
		}
	})

	t.Run("corrupt core binary leaves app dir untouched with no staged dir", func(t *testing.T) {
		f, appDir, _ := newWindowsBundleFixture(t, makeArchive("new-shell", "corrupt", true))
		status := f.install()
		if status.State != StateError || !strings.Contains(status.Error, "core executable") {
			t.Fatalf("status = %+v", status)
		}
		if _, err := os.Lstat(appDir + stagedSuffix); !os.IsNotExist(err) {
			t.Fatalf("staged folder should not remain after failure")
		}
		f.clean()
	})

	t.Run("legacy single-file install refuses full Electron bundle with installer hint", func(t *testing.T) {
		f := newFixture(t, "windows", makeArchive("new-shell", "new-core", true))
		status := f.install()
		if status.State != StateError || !strings.Contains(status.Error, "installer") {
			t.Fatalf("status = %+v, want installer hint", status)
		}
		if f.program() != "old" {
			t.Fatalf("legacy binary was altered")
		}
	})
}

// Regression test for issue #178: Windows self-updater must detach working
// directory from $INSTDIR before waiting/moving, log swap failures under TEMP,
// and keep Uninstall DisplayVersion in sync after a successful swap.
func TestWindowsRelaunchScriptSafetyAndCWDDetachment(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("relaunch_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)

	if count := strings.Count(src, "command.Dir = os.TempDir()"); count < 2 {
		t.Fatalf("expected command.Dir = os.TempDir() in both relaunch helpers, found %d", count)
	}

	setLocIdx := strings.Index(src, "Set-Location -LiteralPath $env:TEMP")
	waitIdx := strings.Index(src, "Wait-Process -Id $waitPid")
	moveIdx := strings.Index(src, "Move-Item -LiteralPath $appDir -Destination $backup")
	if setLocIdx < 0 || waitIdx < 0 || moveIdx < 0 {
		t.Fatalf("missing expected swap script steps: setLoc=%d wait=%d move=%d", setLocIdx, waitIdx, moveIdx)
	}
	if setLocIdx > waitIdx || setLocIdx > moveIdx {
		t.Fatalf("Set-Location -LiteralPath $env:TEMP must run before Wait-Process and Move-Item (setLoc=%d wait=%d move=%d)", setLocIdx, waitIdx, moveIdx)
	}

	for _, want := range []string{
		"edzet-update-error.log",
		`HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Edzet`,
		"DisplayVersion",
		"EDZET_TARGET_VERSION",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("relaunch_windows.go missing %q", want)
		}
	}
}
