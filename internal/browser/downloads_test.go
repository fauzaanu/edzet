package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type cookieMockCDP struct {
	*mockCDP
	mu      sync.Mutex
	cookies map[string][]Cookie
	queries []string
}

func newCookieMockCDP() *cookieMockCDP {
	return &cookieMockCDP{
		mockCDP: newMockCDP(),
		cookies: make(map[string][]Cookie),
	}
}

func (c *cookieMockCDP) GetCookies(_ context.Context, _, _, targetURL string) ([]Cookie, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queries = append(c.queries, targetURL)
	for prefix, list := range c.cookies {
		if strings.HasPrefix(targetURL, prefix) {
			return append([]Cookie(nil), list...), nil
		}
	}
	return nil, nil
}

// minimalValidPNG is a valid 1x1 PNG header + bytes recognized by http.DetectContentType.
var minimalValidPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func TestSanitizeDownloadFilename(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		raw      string
		mimeType string
		want     string
	}{
		{
			name:     "path traversal stripped",
			raw:      "../../etc/passwd",
			mimeType: "text/plain",
			want:     "passwd.txt",
		},
		{
			name:     "windows path traversal stripped",
			raw:      `..\..\secret\report.PDF`,
			mimeType: "application/pdf",
			want:     "report.pdf",
		},
		{
			name:     "only traversal dots falls back",
			raw:      "../../..",
			mimeType: "image/png",
			want:     "download.png",
		},
		{
			name:     "leading dots stripped",
			raw:      "...hidden.env",
			mimeType: "",
			want:     "hidden.env",
		},
		{
			name:     "control chars and nul stripped",
			raw:      "bad\x00file\r\nname.csv",
			mimeType: "text/csv",
			want:     "badfilename.csv",
		},
		{
			name:     "windows reserved device name prefixed",
			raw:      "CON.pdf",
			mimeType: "application/pdf",
			want:     "download-CON.pdf",
		},
		{
			name:     "infer extension from mime",
			raw:      "chart",
			mimeType: "image/webp",
			want:     "chart.webp",
		},
		{
			name:     "dhivehi thaana preserved",
			raw:      "ދިވެހި-ރިޕޯޓް.pdf",
			mimeType: "application/pdf",
			want:     "ދިވެހި-ރިޕޯޓް.pdf",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeDownloadFilename(tc.raw, tc.mimeType)
			if got != tc.want {
				t.Fatalf("SanitizeDownloadFilename(%q, %q) = %q, want %q", tc.raw, tc.mimeType, got, tc.want)
			}
			if strings.ContainsAny(got, `/\`) || strings.HasPrefix(got, ".") || strings.Contains(got, "..") {
				t.Fatalf("sanitized filename %q is unsafe", got)
			}
		})
	}
}

func TestDownloadAssetStreamingCookiesSniffingCollisionsAndRedirects(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	assetsDir := filepath.Join(t.TempDir(), "assets")

	// Mock blocked MCP server to prove URLPolicy blocks both direct and redirected hits.
	mcpHits := 0
	blockedMCP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mcpHits++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("secret-mcp"))
	}))
	defer blockedMCP.Close()

	// Secondary origin to prove cross-origin redirects never leak origin A's cookies.
	var secondOriginCookie string
	secondOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondOriginCookie = r.Header.Get("Cookie")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("redirected-ok"))
	}))
	defer secondOrigin.Close()

	var (
		gotCookie  string
		gotReferer string
		gotUA      string
	)
	const largeSize = 10 * 1024 * 1024 // 10 MiB (> 8 MiB to prove uncapped streaming)
	largeChunk := bytes.Repeat([]byte("EDZET-STREAM-0123456789ABCDEF---"), 1024) // 32 KiB
	largeHash := sha256.New()
	for remaining := largeSize; remaining > 0; {
		n := len(largeChunk)
		if remaining < n {
			n = remaining
		}
		largeHash.Write(largeChunk[:n])
		remaining -= n
	}
	wantLargeSHA := largeHash.Sum(nil)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/img":
			gotCookie = r.Header.Get("Cookie")
			gotReferer = r.Header.Get("Referer")
			gotUA = r.Header.Get("User-Agent")
			// Intentionally generic Content-Type so MIME sniffer must detect image/png.
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(minimalValidPNG)
		case "/report":
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", `attachment; filename="Q4-Report.pdf"`)
			_, _ = w.Write([]byte("%PDF-1.7\nhello pdf\n"))
		case "/large.bin":
			w.Header().Set("Content-Type", "application/octet-stream")
			for remaining := largeSize; remaining > 0; {
				n := len(largeChunk)
				if remaining < n {
					n = remaining
				}
				if _, err := w.Write(largeChunk[:n]); err != nil {
					return
				}
				remaining -= n
			}
		case "/redirect-to-mcp":
			http.Redirect(w, r, blockedMCP.URL+"/mcp", http.StatusFound)
		case "/redirect-to-file":
			w.Header().Set("Location", "file:///etc/passwd")
			w.WriteHeader(http.StatusFound)
		case "/redirect-cross-origin":
			http.Redirect(w, r, secondOrigin.URL+"/final.txt", http.StatusFound)
		case "/abort-midstream":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", "1000000")
			_, _ = w.Write([]byte("partial-data"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			// Hijack & drop connection abruptly to simulate mid-stream failure.
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	be := newMockBackend()
	cdp := newCookieMockCDP()
	cdp.cookies[srv.URL] = []Cookie{
		{Name: "session_id", Value: "super_secret_cookie_value"},
	}

	var (
		evMu   sync.Mutex
		events []ChangedEvent
	)
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  dir,
		Backend:     be,
		CDP:         cdp,
		OnChanged: func(ev ChangedEvent) {
			evMu.Lock()
			events = append(events, ev)
			evMu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	if err := mgr.BlockLoopbackURL(blockedMCP.URL); err != nil {
		t.Fatal(err)
	}

	// Open a tab on srv.URL so cookies and Referer are attached.
	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: srv.URL + "/gallery?token=secret_query_tok"})
	if err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	be.endpoints[tab.ID] = "ws://127.0.0.1:9222/devtools/page/dl"
	be.mu.Unlock()

	// 1. Sniffed PNG download with session cookies, Referer, and clean Markdown image embed.
	imgRes, err := mgr.DownloadAsset(ctx, DownloadRequest{
		URL:       srv.URL + "/img?api_key=leak_me_not",
		TabID:     tab.ID,
		AssetsDir: assetsDir,
	})
	if err != nil {
		t.Fatalf("DownloadAsset(img): %v", err)
	}
	if imgRes.MimeType != "image/png" || imgRes.Filename != "img.png" || imgRes.VaultPath != "assets/img.png" {
		t.Fatalf("unexpected img DownloadResult: %+v", imgRes)
	}
	if imgRes.Markdown != "![img](assets/img.png)" {
		t.Fatalf("unexpected image markdown: %q", imgRes.Markdown)
	}
	if imgRes.SizeBytes != int64(len(minimalValidPNG)) {
		t.Fatalf("sizeBytes = %d, want %d", imgRes.SizeBytes, len(minimalValidPNG))
	}
	if strings.Contains(imgRes.URL, "leak_me_not") || strings.Contains(imgRes.FinalURL, "leak_me_not") {
		t.Fatalf("DownloadResult leaked URL query secret: %+v", imgRes)
	}
	if !strings.Contains(gotCookie, "session_id=super_secret_cookie_value") {
		t.Fatalf("expected CDP session cookie attached, got %q", gotCookie)
	}
	if !strings.HasPrefix(gotReferer, srv.URL+"/gallery") {
		t.Fatalf("expected safe Referer header, got %q", gotReferer)
	}
	if !strings.Contains(gotUA, "Chrome/") || strings.Contains(gotUA, "Edzet") {
		t.Fatalf("unexpected User-Agent: %q", gotUA)
	}
	diskBytes, err := os.ReadFile(filepath.Join(assetsDir, imgRes.Filename))
	if err != nil || !bytes.Equal(diskBytes, minimalValidPNG) {
		t.Fatalf("saved PNG bytes mismatch: err=%v len=%d", err, len(diskBytes))
	}

	// Verify browser:changed event emitted with safe metadata and ZERO cookies/secrets.
	evMu.Lock()
	var dlEvent *ChangedEvent
	for i := range events {
		if events[i].Operation == "download_completed" {
			evCopy := events[i]
			dlEvent = &evCopy
		}
	}
	evMu.Unlock()
	if dlEvent == nil || dlEvent.Filename != "img.png" || dlEvent.VaultPath != "assets/img.png" || dlEvent.SizeBytes != int64(len(minimalValidPNG)) {
		t.Fatalf("unexpected download_completed event: %+v", dlEvent)
	}

	// 2. Content-Disposition filename + collision-safe unique naming (Q4-Report.pdf, Q4-Report-2.pdf).
	pdf1, err := mgr.DownloadAsset(ctx, DownloadRequest{URL: srv.URL + "/report", AssetsDir: assetsDir})
	if err != nil {
		t.Fatalf("DownloadAsset(report 1): %v", err)
	}
	if pdf1.Filename != "Q4-Report.pdf" || pdf1.Markdown != "[Q4-Report.pdf](assets/Q4-Report.pdf)" {
		t.Fatalf("unexpected pdf1 result: %+v", pdf1)
	}
	pdf2, err := mgr.DownloadAsset(ctx, DownloadRequest{URL: srv.URL + "/report", AssetsDir: assetsDir})
	if err != nil {
		t.Fatalf("DownloadAsset(report 2): %v", err)
	}
	if pdf2.Filename != "Q4-Report-2.pdf" || pdf2.VaultPath != "assets/Q4-Report-2.pdf" {
		t.Fatalf("expected collision-safe filename Q4-Report-2.pdf, got %+v", pdf2)
	}

	// 3. Explicit filename with path traversal is confined inside assets/.
	travRes, err := mgr.DownloadAsset(ctx, DownloadRequest{
		URL:       srv.URL + "/report",
		Filename:  "../../escape-attempt.pdf",
		AssetsDir: assetsDir,
	})
	if err != nil {
		t.Fatalf("DownloadAsset(traversal): %v", err)
	}
	if travRes.Filename != "escape-attempt.pdf" || travRes.VaultPath != "assets/escape-attempt.pdf" {
		t.Fatalf("expected sanitized filename inside assets/, got %+v", travRes)
	}
	if _, err := os.Stat(filepath.Join(assetsDir, "escape-attempt.pdf")); err != nil {
		t.Fatalf("expected file inside assets/: %v", err)
	}

	// 4. Cross-origin redirect strips origin A's cookies.
	secondOriginCookie = "should-be-cleared"
	if _, err := mgr.DownloadAsset(ctx, DownloadRequest{
		URL:       srv.URL + "/redirect-cross-origin",
		TabID:     tab.ID,
		AssetsDir: assetsDir,
	}); err != nil {
		t.Fatalf("DownloadAsset(cross-origin): %v", err)
	}
	if secondOriginCookie != "" {
		t.Fatalf("cross-origin redirect leaked Cookie header: %q", secondOriginCookie)
	}

	// 5. URLPolicy blocks direct and redirected loopback MCP and file:// / javascript: / about:blank.
	for _, blocked := range []string{
		blockedMCP.URL + "/mcp",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"about:blank",
		srv.URL + "/redirect-to-mcp",
		srv.URL + "/redirect-to-file",
	} {
		if _, err := mgr.DownloadAsset(ctx, DownloadRequest{URL: blocked, AssetsDir: assetsDir}); !errors.Is(err, ErrURLBlocked) {
			t.Fatalf("expected ErrURLBlocked for %q, got %v", blocked, err)
		}
	}
	if mcpHits != 0 {
		t.Fatalf("blocked MCP server was contacted %d times!", mcpHits)
	}

	// 6. Uncapped large streaming download (10 MiB) verifies exact size & SHA-256.
	largeRes, err := mgr.DownloadAsset(ctx, DownloadRequest{
		URL:       srv.URL + "/large.bin",
		AssetsDir: assetsDir,
	})
	if err != nil {
		t.Fatalf("DownloadAsset(large): %v", err)
	}
	if largeRes.SizeBytes != largeSize {
		t.Fatalf("large download size = %d, want %d", largeRes.SizeBytes, largeSize)
	}
	f, err := os.Open(filepath.Join(assetsDir, largeRes.Filename))
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()
	if !bytes.Equal(h.Sum(nil), wantLargeSHA) {
		t.Fatalf("large streamed file SHA-256 mismatch")
	}

	// 7. Mid-stream abort cleans up temp file cleanly.
	if _, err := mgr.DownloadAsset(ctx, DownloadRequest{
		URL:       srv.URL + "/abort-midstream",
		AssetsDir: assetsDir,
	}); err == nil {
		t.Fatalf("expected error on aborted mid-stream download")
	}
	entries, err := os.ReadDir(assetsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".edzet-download-") {
			t.Fatalf("leftover temporary download file found: %s", e.Name())
		}
	}

	// 8. Symlinked assets directory is rejected.
	outsideDir := t.TempDir()
	symlinkAssets := filepath.Join(t.TempDir(), "assets")
	if err := os.Symlink(outsideDir, symlinkAssets); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.DownloadAsset(ctx, DownloadRequest{
		URL:       srv.URL + "/img",
		AssetsDir: symlinkAssets,
	}); err == nil {
		t.Fatalf("expected symlinked assets directory to be rejected")
	}

	// 9. Graceful download with NO open tabs (no cookies/CDP needed).
	if err := mgr.CloseTab(ctx, tab.ID); err != nil {
		t.Fatal(err)
	}
	noTabRes, err := mgr.DownloadAsset(ctx, DownloadRequest{
		URL:       srv.URL + "/report",
		Filename:  "no-tab.pdf",
		AssetsDir: assetsDir,
	})
	if err != nil || noTabRes.Filename != "no-tab.pdf" {
		t.Fatalf("expected graceful download without open tabs, got res=%+v err=%v", noTabRes, err)
	}

	// 10. AgentDownloadAsset enforces ai_disabled.
	s := mgr.GetSettings()
	s.AllowAIAccess = false
	if _, err := mgr.UpdateSettings(s); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AgentDownloadAsset(ctx, DownloadRequest{URL: srv.URL + "/img", AssetsDir: assetsDir}); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("expected ErrAIDisabled, got %v", err)
	}
}

func TestManagerNativeCEFDownloadCallbacks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	vaultAssets := filepath.Join(t.TempDir(), "assets")
	currentAssets := vaultAssets

	var (
		mu             sync.Mutex
		changedEvents  []ChangedEvent
		completedPaths []string
	)
	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     be,
		DownloadDirProvider: func() string {
			return currentAssets
		},
		OnDownloadCompleted: func(vaultPath, _ string, _ int64) {
			mu.Lock()
			completedPaths = append(completedPaths, vaultPath)
			mu.Unlock()
		},
		OnChanged: func(ev ChangedEvent) {
			mu.Lock()
			changedEvents = append(changedEvents, ev)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	if err := mgr.BlockLoopbackURL("http://127.0.0.1:54321/mcp"); err != nil {
		t.Fatal(err)
	}
	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}

	be.mu.Lock()
	cfg := be.cfg
	be.mu.Unlock()
	if cfg.OnBeforeDownload == nil || cfg.OnDownloadUpdated == nil {
		t.Fatalf("expected OnBeforeDownload and OnDownloadUpdated wired in BackendConfig")
	}

	// 1. Blocked URLs are rejected.
	for _, blocked := range []string{"http://localhost:54321/mcp", "file:///etc/passwd", "javascript:alert(1)", "about:blank"} {
		if p, ok := cfg.OnBeforeDownload(BeforeDownloadRequest{TabID: tab.ID, URL: blocked, SuggestedName: "evil.pdf"}); ok || p != "" {
			t.Fatalf("expected blocked download for %q, got (%q, %v)", blocked, p, ok)
		}
	}

	// 2. Traversal suggestedName is sanitized and confined inside vault assets/, with collision-safe reservations.
	dest1, ok1 := cfg.OnBeforeDownload(BeforeDownloadRequest{TabID: tab.ID, URL: "https://example.com/files/doc.pdf", SuggestedName: "../../doc.pdf"})
	if !ok1 || filepath.Base(dest1) != "doc.pdf" {
		t.Fatalf("unexpected dest1: (%q, %v)", dest1, ok1)
	}
	canonAssets, err := filepath.EvalSymlinks(vaultAssets)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(dest1) != canonAssets {
		t.Fatalf("dest1 escaped assets dir: got %q, want dir %q", dest1, canonAssets)
	}

	// Second concurrent reservation for same filename gets doc-2.pdf.
	dest2, ok2 := cfg.OnBeforeDownload(BeforeDownloadRequest{TabID: tab.ID, URL: "https://example.com/files/doc.pdf", SuggestedName: "doc.pdf"})
	if !ok2 || filepath.Base(dest2) != "doc-2.pdf" {
		t.Fatalf("expected collision-safe concurrent dest2 doc-2.pdf, got (%q, %v)", dest2, ok2)
	}

	// Simulate CEF writing dest1 and reporting completion; dest2 canceled.
	if err := os.WriteFile(dest1, []byte("pdf-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.OnDownloadUpdated(DownloadUpdateEvent{TabID: tab.ID, FullPath: dest2, State: "canceled"})
	cfg.OnDownloadUpdated(DownloadUpdateEvent{TabID: tab.ID, FullPath: dest1, State: "complete", ReceivedBytes: 9})

	// Re-reserving after dest2 was canceled can reuse doc-2.pdf (since dest2 wasn't written to disk).
	dest3, ok3 := cfg.OnBeforeDownload(BeforeDownloadRequest{TabID: tab.ID, URL: "https://example.com/files/doc.pdf", SuggestedName: "doc.pdf"})
	if !ok3 || filepath.Base(dest3) != "doc-2.pdf" {
		t.Fatalf("expected canceled slot doc-2.pdf reusable, got (%q, %v)", dest3, ok3)
	}
	cfg.OnDownloadUpdated(DownloadUpdateEvent{TabID: tab.ID, FullPath: dest3, State: "canceled"})

	// Verify browser:changed and OnDownloadCompleted fired for dest1.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(completedPaths)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	gotCompleted := append([]string(nil), completedPaths...)
	var gotEv *ChangedEvent
	for i := range changedEvents {
		if changedEvents[i].Operation == "download_completed" {
			evCopy := changedEvents[i]
			gotEv = &evCopy
		}
	}
	mu.Unlock()
	if len(gotCompleted) != 1 || gotCompleted[0] != "assets/doc.pdf" {
		t.Fatalf("unexpected OnDownloadCompleted paths: %v", gotCompleted)
	}
	if gotEv == nil || gotEv.Filename != "doc.pdf" || gotEv.VaultPath != "assets/doc.pdf" || gotEv.SizeBytes != 9 || gotEv.FullPath != dest1 {
		t.Fatalf("unexpected download_completed event: %+v", gotEv)
	}

	// 3. When no vault is open, downloads are safely canceled.
	currentAssets = ""
	if p, ok := cfg.OnBeforeDownload(BeforeDownloadRequest{TabID: tab.ID, URL: "https://example.com/ok.pdf", SuggestedName: "ok.pdf"}); ok || p != "" {
		t.Fatalf("expected download canceled when no vault open, got (%q, %v)", p, ok)
	}
}

func TestDownloadAssetIntoEdzetAssetsDir(t *testing.T) {
	ctx := context.Background()
	vaultRoot := t.TempDir()
	browserAssetsDir := filepath.Join(vaultRoot, ".edzet-assets")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/chart.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(minimalValidPNG)
		case "/brief.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.7\nbrief\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var (
		mu             sync.Mutex
		completedPaths []string
	)
	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     be,
		DownloadDirProvider: func() string {
			return browserAssetsDir
		},
		OnDownloadCompleted: func(vaultPath, _ string, _ int64) {
			mu.Lock()
			completedPaths = append(completedPaths, vaultPath)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	// 1. DownloadAsset uses DownloadDirProvider (.edzet-assets) and emits .edzet-assets/ paths & markdown.
	imgRes, err := mgr.DownloadAsset(ctx, DownloadRequest{URL: srv.URL + "/chart.png"})
	if err != nil {
		t.Fatalf("DownloadAsset(chart.png): %v", err)
	}
	if imgRes.VaultPath != ".edzet-assets/chart.png" || imgRes.Markdown != "![chart](.edzet-assets/chart.png)" {
		t.Fatalf("unexpected img DownloadResult: %+v", imgRes)
	}
	if _, err := os.Stat(filepath.Join(browserAssetsDir, "chart.png")); err != nil {
		t.Fatalf("chart.png missing in .edzet-assets: %v", err)
	}

	pdfRes, err := mgr.DownloadAsset(ctx, DownloadRequest{URL: srv.URL + "/brief.pdf"})
	if err != nil {
		t.Fatalf("DownloadAsset(brief.pdf): %v", err)
	}
	if pdfRes.VaultPath != ".edzet-assets/brief.pdf" || pdfRes.Markdown != "[brief.pdf](.edzet-assets/brief.pdf)" {
		t.Fatalf("unexpected pdf DownloadResult: %+v", pdfRes)
	}

	// 2. Native CEF download callbacks also target .edzet-assets/ and emit .edzet-assets/<name>.
	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	cfg := be.cfg
	be.mu.Unlock()

	dest, ok := cfg.OnBeforeDownload(BeforeDownloadRequest{TabID: tab.ID, URL: "https://example.com/archive.zip", SuggestedName: "archive.zip"})
	if !ok || filepath.Base(filepath.Dir(dest)) != ".edzet-assets" || filepath.Base(dest) != "archive.zip" {
		t.Fatalf("unexpected native dest: (%q, %v)", dest, ok)
	}
	if err := os.WriteFile(dest, []byte("PK\x03\x04"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.OnDownloadUpdated(DownloadUpdateEvent{TabID: tab.ID, FullPath: dest, State: "complete", ReceivedBytes: 4})

	mu.Lock()
	got := append([]string(nil), completedPaths...)
	mu.Unlock()
	if len(got) != 1 || got[0] != ".edzet-assets/archive.zip" {
		t.Fatalf("OnDownloadCompleted = %v, want [.edzet-assets/archive.zip]", got)
	}
}

func TestNativeDownloadsAlwaysTargetTabProjectOrCurrentFolderEdzetAssets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	projARoot := t.TempDir()
	projBRoot := t.TempDir()
	projAAssets := filepath.Join(projARoot, ".edzet-assets")
	projBAssets := filepath.Join(projBRoot, ".edzet-assets")

	// Intentionally do NOT pre-create .edzet-assets/ in either folder so we verify auto-creation!
	var (
		mu      sync.Mutex
		saved   []DownloadRecord
		events  []ChangedEvent
	)
	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: func(_ context.Context, project, doc string) (string, string, error) {
			if project == "" {
				project = "proj-b"
			}
			if doc == "" {
				doc = "doc-" + project
			}
			return project, doc, nil
		},
		AppDataDir: t.TempDir(),
		Backend:    be,
		DownloadDirProvider: func() string {
			return projBAssets
		},
		DownloadDirForProjectProvider: func(projectID string) string {
			switch projectID {
			case "proj-a":
				return projAAssets
			case "proj-b":
				return projBAssets
			default:
				return ""
			}
		},
		OnDownloadSaved: func(rec DownloadRecord) {
			mu.Lock()
			saved = append(saved, rec)
			mu.Unlock()
		},
		OnChanged: func(ev ChangedEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	if err := mgr.BlockLoopbackURL("http://127.0.0.1:54321/mcp"); err != nil {
		t.Fatal(err)
	}

	tabA, err := mgr.OpenTab(ctx, OpenTabOptions{
		ProjectID:  "proj-a",
		DocumentID: "doc-proj-a",
		URL:        "https://faisanet.mib.com.mv/statements",
	})
	if err != nil {
		t.Fatal(err)
	}

	be.mu.Lock()
	cfg := be.cfg
	be.mu.Unlock()

	// 1. Tab A blob: CSV export with extensionless UUID suggestedName + MIME type with charset
	// MUST auto-create proj-a/.edzet-assets/ and preserve .csv extension!
	beforeSeq := mgr.DownloadSequence()
	dest1, ok1 := cfg.OnBeforeDownload(BeforeDownloadRequest{
		TabID:         tabA.ID,
		URL:           "blob:https://faisanet.mib.com.mv/a1b2c3d4-e5f6-7890-abcd-ef1234567890",
		PageURL:       "https://faisanet.mib.com.mv/statements",
		SuggestedName: "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
		MimeType:      "text/csv; charset=utf-8",
	})
	if !ok1 {
		t.Fatalf("expected blob: CSV download to be allowed")
	}
	canonA, err := filepath.EvalSymlinks(projAAssets)
	if err != nil {
		t.Fatalf("expected proj-a .edzet-assets to be auto-created: %v", err)
	}
	if filepath.Dir(dest1) != canonA {
		t.Fatalf("download saved to %q, want dir %q (tab project .edzet-assets)", dest1, canonA)
	}
	if filepath.Base(dest1) != "a1b2c3d4-e5f6-7890-abcd-ef1234567890.csv" {
		t.Fatalf("expected .csv extension preserved on blob UUID filename, got %q", filepath.Base(dest1))
	}

	if err := os.WriteFile(dest1, []byte("Date,Amount\n2026-01-01,500\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.OnDownloadUpdated(DownloadUpdateEvent{
		TabID:         tabA.ID,
		FullPath:      dest1,
		Filename:      filepath.Base(dest1),
		MimeType:      "text/csv",
		State:         "complete",
		ReceivedBytes: 27,
	})

	// 2. data: CSV download with empty suggestedName & empty mimeType infers .csv from data: URI
	dest2, ok2 := cfg.OnBeforeDownload(BeforeDownloadRequest{
		TabID:   tabA.ID,
		URL:     "data:text/csv;charset=utf-8,Date,Amount%0A2026-01-02,200",
		PageURL: "https://faisanet.mib.com.mv/statements",
	})
	if !ok2 || filepath.Base(dest2) != "download.csv" || filepath.Dir(dest2) != canonA {
		t.Fatalf("unexpected data: CSV dest: (%q, %v)", dest2, ok2)
	}
	if err := os.WriteFile(dest2, []byte("Date,Amount\n2026-01-02,200\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.OnDownloadUpdated(DownloadUpdateEvent{TabID: tabA.ID, FullPath: dest2, State: "complete", ReceivedBytes: 27})

	// 3. Duplicate filename gets -2 suffix
	dest3, ok3 := cfg.OnBeforeDownload(BeforeDownloadRequest{
		TabID:         tabA.ID,
		URL:           "data:text/csv;base64,YSxi",
		PageURL:       "https://faisanet.mib.com.mv/statements",
		SuggestedName: "download.csv",
	})
	if !ok3 || filepath.Base(dest3) != "download-2.csv" {
		t.Fatalf("expected duplicate suffix download-2.csv, got (%q, %v)", dest3, ok3)
	}
	cfg.OnDownloadUpdated(DownloadUpdateEvent{TabID: tabA.ID, FullPath: dest3, State: "canceled"})

	// 4. Unbound tab (no matching project dir) falls back to foreground folder .edzet-assets/
	destB, okB := cfg.OnBeforeDownload(BeforeDownloadRequest{
		TabID:         "unbound-tab",
		URL:           "https://example.com/statement.csv",
		SuggestedName: "statement.csv",
		MimeType:      "text/csv",
	})
	if !okB {
		t.Fatalf("expected unbound tab download to fall back to foreground folder .edzet-assets")
	}
	canonB, err := filepath.EvalSymlinks(projBAssets)
	if err != nil {
		t.Fatalf("expected proj-b .edzet-assets to be auto-created: %v", err)
	}
	if filepath.Dir(destB) != canonB || filepath.Base(destB) != "statement.csv" {
		t.Fatalf("unexpected foreground fallback dest: %q (want dir %q)", destB, canonB)
	}
	if err := os.WriteFile(destB, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.OnDownloadUpdated(DownloadUpdateEvent{TabID: "unbound-tab", FullPath: destB, State: "complete", ReceivedBytes: 2})

	// 5. Blocked blob:http://127.0.0.1:54321/... is rejected and emits download_failed!
	if p, ok := cfg.OnBeforeDownload(BeforeDownloadRequest{
		TabID:         tabA.ID,
		URL:           "blob:http://127.0.0.1:54321/secret",
		SuggestedName: "secret.csv",
	}); ok || p != "" {
		t.Fatalf("expected blocked loopback blob download, got (%q, %v)", p, ok)
	}

	// Verify RecentDownloads, DownloadsSince, OnDownloadSaved, and download_failed event.
	since := mgr.DownloadsSince(beforeSeq, tabA.ID)
	if len(since) != 4 {
		t.Fatalf("expected 4 tracked downloads for tabA, got %d: %+v", len(since), since)
	}
	if since[0].State != "complete" || since[0].VaultPath != ".edzet-assets/a1b2c3d4-e5f6-7890-abcd-ef1234567890.csv" || since[0].ProjectID != "proj-a" {
		t.Fatalf("unexpected first download record: %+v", since[0])
	}
	if since[3].State != "blocked" || !strings.Contains(since[3].Error, "blocked by policy") {
		t.Fatalf("unexpected blocked download record: %+v", since[3])
	}

	projARecent := mgr.RecentDownloads("", "proj-a")
	if len(projARecent) != 4 || projARecent[0].State != "blocked" {
		t.Fatalf("unexpected proj-a recent downloads (newest-first): %+v", projARecent)
	}

	mu.Lock()
	gotSaved := append([]DownloadRecord(nil), saved...)
	var gotFailed bool
	var gotCompletedFullPath string
	for _, ev := range events {
		if ev.Operation == "download_failed" && ev.State == "blocked" && ev.Error != "" {
			gotFailed = true
		}
		if ev.Operation == "download_completed" && ev.FullPath == dest1 {
			gotCompletedFullPath = ev.FullPath
		}
	}
	mu.Unlock()
	if len(gotSaved) != 3 {
		t.Fatalf("expected 3 OnDownloadSaved callbacks, got %d: %+v", len(gotSaved), gotSaved)
	}
	if gotCompletedFullPath != dest1 {
		t.Fatalf("expected download_completed event with FullPath=%q", dest1)
	}
	if !gotFailed {
		t.Fatalf("expected download_failed event for blocked blob loopback URL")
	}

	// 6. Symlink .edzet-assets is strictly rejected!
	symlinkVault := t.TempDir()
	outside := t.TempDir()
	symlinkAssets := filepath.Join(symlinkVault, ".edzet-assets")
	if err := os.Symlink(outside, symlinkAssets); err != nil {
		t.Fatal(err)
	}
	symMgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     newMockBackend(),
		DownloadDirProvider: func() string {
			return symlinkAssets
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer symMgr.Close()
	if p, ok := symMgr.handleBeforeDownload(BeforeDownloadRequest{
		URL:           "https://example.com/a.csv",
		SuggestedName: "a.csv",
	}); ok || p != "" {
		t.Fatalf("expected symlink .edzet-assets to be rejected, got (%q, %v)", p, ok)
	}
}
