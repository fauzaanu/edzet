package vault_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"fusedocs/internal/vault"
)

func TestImportMedia(t *testing.T) {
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
