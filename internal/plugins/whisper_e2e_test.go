package plugins

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/model"
)

// TestWhisperVoiceInputPluginEndToEnd walks the whole flow of a voice-input
// plugin that downloads a speech model and streams it into a WASM runtime,
// with no window and no real network:
//
//	rate-limited download -> SHA-256 check -> the plugin's own global data
//	folder -> streamed Range reads -> other plugins and the host file system
//	refused -> disable, re-enable and uninstall end sessions and downloads.
func TestWhisperVoiceInputPluginEndToEnd(t *testing.T) {
	t.Parallel()
	const whisper, snoop = "whisper-voice", "snoop"
	manager, _ := newManager(t)
	for _, manifest := range []string{
		`{"id":"whisper-voice","name":"Whisper Voice","permissions":["editor:write","ui:chrome","network","storage"]}`,
		`{"id":"snoop","name":"Snoop","permissions":["network","storage"]}`,
	} {
		if _, err := manager.AddLocal(writePlugin(t, manifest, nil)); err != nil {
			t.Fatal(err)
		}
	}
	vault, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(vault, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	manager.SetActiveVault(vault)
	issue := func(id string) *PluginSession {
		t.Helper()
		session, err := manager.IssueSession(id)
		if err != nil {
			t.Fatal(err)
		}
		return session
	}
	session, other := issue(whisper), issue(snoop)

	// The model host: an ordinary file server, and one path that stalls.
	modelBytes := pattern(5<<20 + 321)
	modelSum := sha(modelBytes)
	var hits atomic.Int32
	stalled := make(chan struct{}, 4)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/ggml-small-q5.bin":
			w.Header().Set("Content-Length", strconv.Itoa(len(modelBytes)))
			_, _ = w.Write(modelBytes)
		case "/stall.bin":
			_, _ = w.Write(modelBytes[:1<<20])
			w.(http.Flusher).Flush()
			stalled <- struct{}{}
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	// Edzet's plugin I/O endpoints, served the way the asset server chains them.
	proxy, store := manager.Net(), manager.Data()
	pluginIO := httptest.NewServer(store.Middleware(proxy.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))))
	defer pluginIO.Close()
	f := netFixture{manager: manager, proxy: proxy, handler: pluginIO.Config.Handler}
	get := func(token, target string, headers ...string) (*http.Response, []byte) {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, pluginIO.URL+target, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set(SessionHeader, token)
		for index := 0; index+1 < len(headers); index += 2 {
			request.Header.Set(headers[index], headers[index+1])
		}
		response, err := pluginIO.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response, body
	}
	download := func(path, target, checksum string) DownloadRequest {
		return DownloadRequest{NetRequest: NetRequest{URL: upstream.URL + path}, Scope: ScopeGlobal, Path: target, ExpectedSHA256: checksum}
	}
	const modelPath = "models/ggml-small-q5.bin"
	globalDir := filepath.Join(manager.dir, globalDataDirectory)
	onDisk := filepath.Join(globalDir, whisper, "models", "ggml-small-q5.bin")

	// 1. Rate limit: the bucket holds two downloads, enforced in Go per plugin.
	now := time.Unix(1_800_000_000, 0)
	proxy.now = func() time.Time { return now }
	proxy.limits.Burst, proxy.limits.RequestsPerMinute = 2, 60

	// 2. SHA-256: a tampered model is refused and leaves nothing behind.
	if _, failed := downloadEvents(t, f.post(t, "download", session.Token, download("/ggml-small-q5.bin", modelPath, sha([]byte("tampered"))))); failed.Type != "error" || failed.Code != string(ErrDataChecksum) {
		t.Fatalf("a tampered model ended with %+v", failed)
	}
	if _, err := os.Stat(onDisk); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a tampered model was kept: %v", err)
	}
	events, done := downloadEvents(t, f.post(t, "download", session.Token, download("/ggml-small-q5.bin", modelPath, modelSum)))
	if done.Type != "done" || done.SHA256 != modelSum || done.Size != int64(len(modelBytes)) || done.Path != modelPath ||
		events[0].Type != "progress" || events[0].Total != int64(len(modelBytes)) {
		t.Fatalf("model download: first %+v, last %+v", events[0], done)
	}
	before := hits.Load()
	if limited := f.post(t, "download", session.Token, download("/ggml-small-q5.bin", "models/again.bin", modelSum)); limited.Code != http.StatusTooManyRequests || netCode(t, limited) != "rate_limited" {
		t.Fatalf("a third download in the same window answered %d %s", limited.Code, limited.Body.String())
	}
	if hits.Load() != before {
		t.Fatal("a rate-limited download still reached the model host")
	}
	// The limit is per plugin: another plugin's bucket is untouched.
	if _, done = downloadEvents(t, f.post(t, "download", other.Token, download("/ggml-small-q5.bin", "own/model.bin", modelSum))); done.Type != "done" {
		t.Fatalf("the other plugin's download: %+v", done)
	}

	// 3. Storage: the model sits only in the plugin's own global data folder.
	if saved, err := os.ReadFile(onDisk); err != nil || !bytes.Equal(saved, modelBytes) {
		t.Fatalf("the stored model differs: %d bytes, %v", len(saved), err)
	}
	if got := tree(t, globalDir); !slices.Equal(got, []string{snoop + "/own/model.bin", whisper + "/" + modelPath}) {
		t.Fatalf("global plugin data: %v", got)
	}
	if got := tree(t, vault); len(got) != 0 {
		t.Fatalf("the model download touched the vault (assets/ included): %v", got)
	}
	if usage, err := store.Usage(session, ScopeGlobal); err != nil || usage.UsedBytes != int64(len(modelBytes)) || usage.QuotaBytes < usage.UsedBytes {
		t.Fatalf("usage after the download: %+v, %v", usage, err)
	}
	noTempFiles(t, globalDir, vault)

	// 4. Streaming: the worker reads the model in Range chunks, never whole in memory.
	modelURL := dataURL(ScopeGlobal, modelPath)
	hash, received := sha256.New(), 0
	const chunk = 1 << 20
	for offset := 0; offset < len(modelBytes); offset += chunk {
		end := min(offset+chunk, len(modelBytes))
		response, body := get(session.Token, modelURL, "Range", fmt.Sprintf("bytes=%d-%d", offset, end-1))
		want := fmt.Sprintf("bytes %d-%d/%d", offset, end-1, len(modelBytes))
		if response.StatusCode != http.StatusPartialContent || response.Header.Get("Content-Range") != want || len(body) != end-offset {
			t.Fatalf("Range read at %d: %d %q, %d bytes", offset, response.StatusCode, response.Header.Get("Content-Range"), len(body))
		}
		hash.Write(body)
		received += len(body)
	}
	if received != len(modelBytes) || hex.EncodeToString(hash.Sum(nil)) != modelSum {
		t.Fatalf("the streamed model differs: %d bytes", received)
	}
	if response, body := get(session.Token, modelURL); response.StatusCode != http.StatusOK || !bytes.Equal(body, modelBytes) ||
		response.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("whole read: %d, %d bytes", response.StatusCode, len(body))
	}

	// 5. Isolation: another plugin cannot reach the model by token or by path.
	if response, body := get(other.Token, modelURL); response.StatusCode != http.StatusNotFound {
		t.Fatalf("another plugin read the model: %d, %d bytes", response.StatusCode, len(body))
	}
	if entries, err := store.List(other, ScopeGlobal, "", true); err != nil || len(entries) != 2 || entries[0].Path != "own" || entries[1].Path != "own/model.bin" {
		t.Fatalf("another plugin's listing: %+v, %v", entries, err)
	}
	now = now.Add(time.Minute)
	before = hits.Load()
	for _, path := range []string{"../" + whisper + "/" + modelPath, "../../plugins.json", "/etc/hosts", `..\` + whisper + `\x.bin`, "models/../../escape.bin"} {
		if file, _, err := store.OpenFile(other, ScopeGlobal, path); err == nil {
			file.Close()
			t.Fatalf("read outside the plugin folder: %s", path)
		}
		if _, err := store.Write(t.Context(), other, ScopeGlobal, path, bytes.NewReader([]byte("x")), "", nil); err == nil {
			t.Fatalf("wrote outside the plugin folder: %s", path)
		}
		if got := f.post(t, "download", other.Token, download("/ggml-small-q5.bin", path, "")); got.Code != http.StatusBadRequest || netCode(t, got) != "invalid_path" {
			t.Fatalf("download to %q answered %d %s", path, got.Code, got.Body.String())
		}
	}
	if hits.Load() != before {
		t.Fatal("a refused download still reached the model host")
	}
	// Local files are not a download source either.
	if got := f.post(t, "request", session.Token, NetRequest{URL: "file:///etc/hosts"}); got.Code == http.StatusOK {
		t.Fatalf("a file: URL was fetched: %s", got.Body.String())
	}

	// 6. Host file system: a link planted in the plugin folder leads nowhere.
	hostDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hostFile := filepath.Join(hostDir, "id_ed25519")
	if err := os.WriteFile(hostFile, []byte("host secret"), 0600); err != nil {
		t.Fatal(err)
	}
	links := map[string]string{"host": hostDir, "key": hostFile, "sibling": filepath.Join("..", snoop)}
	linked := true
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(globalDir, whisper, name)); err != nil {
			linked = false
			t.Log("symbolic links are not available:", err)
			break
		}
	}
	if linked {
		for _, path := range []string{"host/id_ed25519", "key", "sibling/own/model.bin"} {
			if response, body := get(session.Token, dataURL(ScopeGlobal, path)); response.StatusCode == http.StatusOK {
				t.Fatalf("read through the link %s: %q", path, body)
			}
			if _, done := downloadOutcome(f.post(t, "download", session.Token, download("/ggml-small-q5.bin", path, ""))); done.Type == "done" {
				t.Fatalf("downloaded through the link %s", path)
			}
			now = now.Add(time.Minute)
		}
		if data, _ := os.ReadFile(hostFile); string(data) != "host secret" {
			t.Fatalf("the host file changed: %q", data)
		}
		if got := tree(t, hostDir); !slices.Equal(got, []string{"id_ed25519"}) {
			t.Fatalf("the host folder changed: %v", got)
		}
		if saved, _ := os.ReadFile(filepath.Join(globalDir, snoop, "own", "model.bin")); !bytes.Equal(saved, modelBytes) {
			t.Fatal("the other plugin's file changed")
		}
		for name := range links {
			if err := store.Remove(session, ScopeGlobal, name, true); err != nil {
				t.Fatalf("remove the link %s: %v", name, err)
			}
		}
	}

	// 7. Teardown: disabling the plugin ends its session and a download in flight.
	now = now.Add(time.Minute)
	started := make(chan struct{})
	answer := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		answer <- f.post(t, "download", session.Token, download("/stall.bin", "models/partial.bin", ""), started)
	}()
	select {
	case <-stalled:
	case <-time.After(5 * time.Second):
		t.Fatal("the download never started")
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the download stream never began")
	}
	if _, err := manager.SetEnabled(whisper, false); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-answer:
		if _, failed := downloadEvents(t, got); failed.Type != "error" || failed.Code != "revoked" {
			t.Fatalf("the download in flight ended with %+v", failed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("disabling the plugin did not end its download")
	}
	if _, err := manager.Sessions().Resolve(session.Token); !errors.Is(err, model.ErrUnauthorized) || session.Ctx.Err() == nil {
		t.Fatalf("disabling kept the session alive: %v", err)
	}
	if response, _ := get(session.Token, modelURL); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a revoked session read the model: %d", response.StatusCode)
	}
	if got := f.post(t, "download", session.Token, download("/ggml-small-q5.bin", "models/late.bin", "")); got.Code != http.StatusUnauthorized {
		t.Fatalf("a revoked session started a download: %d", got.Code)
	}
	if _, err := manager.IssueSession(whisper); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("a disabled plugin got a session: %v", err)
	}
	if limiter := proxy.limiter(whisper); limiter.running != 0 {
		t.Fatalf("ended downloads still hold %d slots", limiter.running)
	}
	noTempFiles(t, globalDir, vault)
	// Disabling keeps the model, and the other plugin is unaffected.
	if got := tree(t, globalDir); !slices.Equal(got, []string{snoop + "/own/model.bin", whisper + "/" + modelPath}) {
		t.Fatalf("global plugin data after disabling: %v", got)
	}
	if response, _ := get(other.Token, dataURL(ScopeGlobal, "own/model.bin")); response.StatusCode != http.StatusOK {
		t.Fatalf("the other plugin lost its session: %d", response.StatusCode)
	}

	// Enabling again issues a fresh session; the old token stays dead.
	if _, err := manager.SetEnabled(whisper, true); err != nil {
		t.Fatal(err)
	}
	fresh := issue(whisper)
	if fresh.Token == session.Token {
		t.Fatal("a new session reused the revoked token")
	}
	if response, body := get(fresh.Token, modelURL, "Range", "bytes=-4096"); response.StatusCode != http.StatusPartialContent ||
		!bytes.Equal(body, modelBytes[len(modelBytes)-4096:]) {
		t.Fatalf("the model after enabling again: %d, %d bytes", response.StatusCode, len(body))
	}
	if response, _ := get(session.Token, modelURL); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("the old token works again: %d", response.StatusCode)
	}

	// Uninstalling ends the session and deletes the plugin's global data only.
	if err := manager.Remove(whisper); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Sessions().Resolve(fresh.Token); !errors.Is(err, model.ErrUnauthorized) || fresh.Ctx.Err() == nil {
		t.Fatalf("uninstalling kept the session alive: %v", err)
	}
	if response, _ := get(fresh.Token, modelURL); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("an uninstalled plugin read its model: %d", response.StatusCode)
	}
	if got := tree(t, globalDir); !slices.Equal(got, []string{snoop + "/own/model.bin"}) {
		t.Fatalf("global plugin data after uninstalling: %v", got)
	}
	if got := tree(t, vault); len(got) != 0 {
		t.Fatalf("the vault changed: %v", got)
	}
}

// downloadOutcome is downloadEvents for a download that may be refused before it starts.
func downloadOutcome(recorder *httptest.ResponseRecorder) (events []DownloadEvent, last DownloadEvent) {
	if recorder.Code != http.StatusOK {
		return nil, DownloadEvent{Type: "error", Code: strconv.Itoa(recorder.Code)}
	}
	for _, line := range bytes.Split(bytes.TrimSpace(recorder.Body.Bytes()), []byte("\n")) {
		var event DownloadEvent
		if jsonErr := json.Unmarshal(line, &event); jsonErr == nil {
			events = append(events, event)
			last = event
		}
	}
	return events, last
}
