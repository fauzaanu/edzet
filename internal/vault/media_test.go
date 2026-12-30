package vault_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"edzet/internal/vault"
)

func TestImportMedia(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()
	source := filepath.Join(t.TempDir(), "Recording.MP3")
	check(t, os.WriteFile(source, []byte("audio bytes"), 0600))

	first := require[string](t)(disk.ImportMediaFile(source, "audio"))
	second := require[string](t)(disk.ImportMediaBytes("Recording.MP3", base64.StdEncoding.EncodeToString([]byte("more audio"))))
	if first != "assets/Recording.mp3" || second != "assets/Recording 2.mp3" {
		t.Fatalf("unexpected media paths: %q, %q", first, second)
	}
	for name, expected := range map[string]string{first: "audio bytes", second: "more audio"} {
		data := require[[]byte](t)(os.ReadFile(filepath.Join(root, name)))
		if string(data) != expected {
			t.Errorf("%s has %q, want %q", name, data, expected)
		}
	}

	safe := require[string](t)(disk.ImportMediaBytes("  ފޮޓޯ.PNG", "aQ=="))
	if safe != "assets/ފޮޓޯ.png" {
		t.Fatalf("unsafe or unexpected filename: %q", safe)
	}

	for _, test := range []struct{ name, encoded string }{
		{"../outside.png", "aQ=="}, {"assets/../outside.png", "aQ=="}, {"/photo.png", "aQ=="},
		{`..\photo.png`, "aQ=="}, {"nested/photo.png", "aQ=="}, {"setup.command", "aQ=="},
		{"empty.png", ""}, {"malformed.png", "aQ==invalid"},
		{"large.png", strings.Repeat("A", base64.StdEncoding.EncodedLen(vault.MaxMediaBytes+1))},
	} {
		if _, err := disk.ImportMediaBytes(test.name, test.encoded); err == nil {
			t.Errorf("accepted invalid media %q", test.name)
		}
	}
	if _, err := disk.ImportMediaFile(source, "video"); err == nil {
		t.Error("accepted audio in the video picker")
	}
	entries := require[[]os.DirEntry](t)(os.ReadDir(filepath.Join(root, "assets")))
	if len(entries) != 3 {
		t.Fatalf("invalid import left files behind: %v", entries)
	}
}

func TestConcurrentMediaImport(t *testing.T) {
	t.Parallel()
	disk := require[*vault.Disk](t)(vault.Open(t.TempDir()))
	defer disk.Close()

	var group sync.WaitGroup
	paths := make(chan string, 4)
	for i := range cap(paths) {
		group.Go(func() {
			payload := fmt.Appendf(nil, "sample %d", i)
			name, err := disk.ImportMediaBytes("sample.wav", base64.StdEncoding.EncodeToString(payload))
			if err != nil {
				t.Error(err)
				return
			}
			data, err := disk.Read(name)
			if err != nil || string(data) != string(payload) {
				t.Errorf("%s: got %q, %v", name, data, err)
			}
			paths <- name
		})
	}
	group.Wait()
	close(paths)
	seen := make(map[string]bool)
	for name := range paths {
		if seen[name] {
			t.Errorf("duplicate path %q", name)
		}
		seen[name] = true
	}
}

func TestMediaSymlinks(t *testing.T) {
	t.Parallel()
	root, outside := t.TempDir(), t.TempDir()
	external := filepath.Join(outside, "outside.mp4")
	check(t, os.WriteFile(external, []byte("outside"), 0600))
	check(t, os.Symlink(outside, filepath.Join(root, "assets")))
	check(t, os.Symlink(external, filepath.Join(root, "link.mp4")))
	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()

	if _, err := disk.ImportMediaBytes("new.mp4", "aQ=="); err == nil {
		t.Error("wrote through assets symlink")
	}
	if _, err := disk.ImportMediaFile(filepath.Join(root, "link.mp4"), "video"); err == nil {
		t.Error("imported a symlink")
	}
	for _, name := range []string{"assets/outside.mp4", "link.mp4"} {
		if file, _, err := disk.OpenMedia(name); err == nil {
			file.Close()
			t.Errorf("opened symlink %q", name)
		}
	}
	if len(require[[]os.DirEntry](t)(os.ReadDir(outside))) != 1 {
		t.Fatal("import wrote outside the vault")
	}
}

func TestMediaHTTP(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()
	content := "0123456789"
	require[string](t)(disk.ImportMediaBytes("film test.mp4", base64.StdEncoding.EncodeToString([]byte(content))))
	require[string](t)(disk.ImportMediaBytes("sound.mp3", base64.StdEncoding.EncodeToString([]byte(content))))
	require[string](t)(disk.ImportMediaBytes("image.svg", base64.StdEncoding.EncodeToString([]byte("<svg/>"))))
	check(t, os.Symlink(filepath.Join(t.TempDir(), "external.mp3"), filepath.Join(root, "assets", "link.mp3")))

	handler := vault.MediaMiddleware(func() (*vault.Disk, error) { return vault.Open(root) },
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for _, test := range []struct{ target, mime string }{{"film%20test.mp4", "video/mp4"}, {"sound.mp3", "audio/mpeg"}} {
		req := httptest.NewRequest(http.MethodGet, vault.MediaPrefix+"assets/"+test.target, nil)
		req.Header.Set("Range", "bytes=2-5")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusPartialContent || response.Body.String() != "2345" ||
			response.Header().Get("Content-Range") != "bytes 2-5/10" || response.Header().Get("Accept-Ranges") != "bytes" ||
			response.Header().Get("Content-Type") != test.mime || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("bad range response: %d %v %q", response.Code, response.Header(), response.Body.String())
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodHead, vault.MediaPrefix+"assets/image.svg", nil))
	if response.Code != http.StatusOK || response.Body.Len() != 0 ||
		!strings.HasPrefix(response.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("bad SVG HEAD response: %d %v", response.Code, response.Header())
	}
	for _, name := range []string{"assets/%2e%2e/assets/sound.mp3", "/assets/sound.mp3", "assets/link.mp3", "assets/setup.exe"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, vault.MediaPrefix+name, nil))
		if response.Code != http.StatusNotFound {
			t.Errorf("served unsafe path %q with %d", name, response.Code)
		}
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if response.Code != http.StatusTeapot {
		t.Fatal("ordinary asset requests should reach the Wails handler")
	}
}

func TestListAndDeleteMediaConfinedToAssets(t *testing.T) {
	t.Parallel()
	root, outside := t.TempDir(), t.TempDir()
	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()
	if files := require[[]vault.MediaFile](t)(disk.ListMedia()); len(files) != 0 {
		t.Fatalf("missing assets folder must list nothing: %+v", files)
	}
	require[string](t)(disk.ImportMediaBytes("b photo.png", base64.StdEncoding.EncodeToString([]byte("image"))))
	require[string](t)(disk.ImportMediaBytes("a clip.mp4", base64.StdEncoding.EncodeToString([]byte("video bytes"))))
	external := filepath.Join(outside, "secret.png")
	check(t, os.WriteFile(external, []byte("outside"), 0600))
	check(t, os.Symlink(external, filepath.Join(root, "assets", "link.png")))
	check(t, os.WriteFile(filepath.Join(root, "assets", ".edzet-media-temp.png"), []byte("temp"), 0600))
	check(t, os.WriteFile(filepath.Join(root, "assets", "notes.txt"), []byte("text"), 0600))
	check(t, os.MkdirAll(filepath.Join(root, "assets", "nested.png"), 0755))
	check(t, os.WriteFile(filepath.Join(root, "Root.png"), []byte("root"), 0600))

	files := require[[]vault.MediaFile](t)(disk.ListMedia())
	if len(files) != 2 || files[0].Path != "assets/a clip.mp4" || files[0].Kind != "video" || files[0].Size != 11 ||
		files[1].Name != "b photo.png" || files[1].MIME != "image/png" || files[1].ModTime.IsZero() {
		t.Fatalf("media listing = %+v", files)
	}
	for _, path := range []string{"../secret.png", "assets/../Root.png", "Root.png", "assets/", "assets/link.png",
		"assets/nested.png", "assets/notes.txt", "assets/.edzet-media-temp.png", "assets/missing.png", `assets\b photo.png`, "/assets/b photo.png"} {
		if err := disk.DeleteMedia(path); err == nil {
			t.Errorf("deleted %q", path)
		}
	}
	if data := require[[]byte](t)(os.ReadFile(external)); string(data) != "outside" {
		t.Fatal("delete followed a symlink")
	}
	check(t, disk.DeleteMedia("assets/b photo.png"))
	if _, err := os.Stat(filepath.Join(root, "assets", "b photo.png")); !os.IsNotExist(err) {
		t.Fatalf("media file remains: %v", err)
	}
	if got := vault.MediaReferences("assets/b photo (1).png"); len(got) != 3 || got[0] != "assets/b photo (1).png" ||
		!slices.Contains(got, "assets/b%20photo%20%281%29.png") || !slices.Contains(got, "assets/b%20photo%20(1).png") {
		t.Fatalf("media references = %q", got)
	}
	if url := vault.MediaURL("assets/ފޮޓޯ.png"); url != "assets/%DE%8A%DE%AE%DE%93%DE%AF.png" {
		t.Fatalf("media url = %q", url)
	}
}

func TestMediaSymlinkedAssetsFolderIsNotListed(t *testing.T) {
	t.Parallel()
	root, outside := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(outside, "photo.png"), []byte("outside"), 0600))
	check(t, os.Symlink(outside, filepath.Join(root, "assets")))
	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()
	if _, err := disk.ListMedia(); err == nil {
		t.Fatal("listed media through an assets symlink")
	}
	if err := disk.DeleteMedia("assets/photo.png"); err == nil {
		t.Fatal("deleted media through an assets symlink")
	}
	if _, err := os.Stat(filepath.Join(outside, "photo.png")); err != nil {
		t.Fatal("outside file was removed")
	}
}

func TestBrowserAssetsMediaSupport(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	browserDir := filepath.Join(root, vault.BrowserAssetsDir)
	check(t, os.MkdirAll(browserDir, 0o755))
	check(t, os.WriteFile(filepath.Join(browserDir, "chart.png"), []byte("png-data"), 0o600))
	check(t, os.WriteFile(filepath.Join(browserDir, ".edzet-download-tmp.png"), []byte("tmp"), 0o600))
	check(t, os.MkdirAll(filepath.Join(browserDir, "nested"), 0o755))
	check(t, os.WriteFile(filepath.Join(browserDir, "nested", "deep.png"), []byte("deep"), 0o600))
	extFile := filepath.Join(outside, "secret.png")
	check(t, os.WriteFile(extFile, []byte("secret"), 0o600))
	check(t, os.Symlink(extFile, filepath.Join(browserDir, "link.png")))

	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()

	// MediaName accepts .edzet-assets/<name> and rejects traversal, nested, hidden, unsupported.
	gotName := require[string](t)(vault.MediaName(".edzet-assets/chart.png"))
	if gotName != "chart.png" {
		t.Fatalf("MediaName = %q, want chart.png", gotName)
	}
	for _, bad := range []string{
		".edzet-assets/", ".edzet-assets/.edzet-download-tmp.png", ".edzet-assets/nested/deep.png",
		".edzet-assets/../chart.png", ".edzet-assets/report.pdf", "other/chart.png",
	} {
		if _, err := vault.MediaName(bad); err == nil {
			t.Errorf("MediaName accepted %q", bad)
		}
	}

	// MediaURL preserves .edzet-assets/ prefix.
	if got := vault.MediaURL(".edzet-assets/my chart (1).png"); got != ".edzet-assets/my%20chart%20%281%29.png" {
		t.Fatalf("MediaURL = %q", got)
	}

	// OpenMedia & OpenMediaWithInfo open confined files in .edzet-assets/ and reject symlinks/nested/hidden.
	f, info, mt, err := disk.OpenMediaWithInfo(".edzet-assets/chart.png")
	if err != nil {
		t.Fatalf("OpenMediaWithInfo(.edzet-assets/chart.png): %v", err)
	}
	_ = f.Close()
	if info.Size() != 8 || mt.MIME != "image/png" {
		t.Fatalf("unexpected OpenMediaWithInfo metadata: size=%d mt=%+v", info.Size(), mt)
	}
	for _, bad := range []string{
		".edzet-assets/link.png",
		".edzet-assets/.edzet-download-tmp.png",
		".edzet-assets/nested/deep.png",
		".edzet-assets/../chart.png",
	} {
		if badFile, _, err := disk.OpenMedia(bad); err == nil {
			_ = badFile.Close()
			t.Errorf("OpenMedia opened unsafe path %q", bad)
		}
	}

	// MediaMiddleware serves .edzet-assets/ images over HTTP.
	handler := vault.MediaMiddleware(func() (*vault.Disk, error) { return vault.Open(root) },
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, vault.MediaPrefix+".edzet-assets/chart.png", nil))
	if resp.Code != http.StatusOK || resp.Body.String() != "png-data" || resp.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("unexpected HTTP response for .edzet-assets/chart.png: %d %q", resp.Code, resp.Body.String())
	}

	// DeleteMedia removes regular media in .edzet-assets/ and rejects symlinks.
	if err := disk.DeleteMedia(".edzet-assets/link.png"); err == nil {
		t.Fatal("DeleteMedia removed symlink in .edzet-assets/")
	}
	check(t, disk.DeleteMedia(".edzet-assets/chart.png"))
	if _, err := os.Stat(filepath.Join(browserDir, "chart.png")); !os.IsNotExist(err) {
		t.Fatalf("chart.png still exists: %v", err)
	}
	if _, err := os.Stat(extFile); err != nil {
		t.Fatal("outside symlink target was removed")
	}
}
