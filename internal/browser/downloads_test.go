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
		if p, ok := cfg.OnBeforeDownload(tab.ID, blocked, "evil.pdf"); ok || p != "" {
			t.Fatalf("expected blocked download for %q, got (%q, %v)", blocked, p, ok)
		}
	}

	// 2. Traversal suggestedName is sanitized and confined inside vault assets/, with collision-safe reservations.
	dest1, ok1 := cfg.OnBeforeDownload(tab.ID, "https://example.com/files/doc.pdf", "../../doc.pdf")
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
	dest2, ok2 := cfg.OnBeforeDownload(tab.ID, "https://example.com/files/doc.pdf", "doc.pdf")
	if !ok2 || filepath.Base(dest2) != "doc-2.pdf" {
		t.Fatalf("expected collision-safe concurrent dest2 doc-2.pdf, got (%q, %v)", dest2, ok2)
	}

	// Simulate CEF writing dest1 and reporting completion; dest2 canceled.
	if err := os.WriteFile(dest1, []byte("pdf-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.OnDownloadUpdated(tab.ID, dest2, "canceled", 0)
	cfg.OnDownloadUpdated(tab.ID, dest1, "complete", 9)

	// Re-reserving after dest2 was canceled can reuse doc-2.pdf (since dest2 wasn't written to disk).
	dest3, ok3 := cfg.OnBeforeDownload(tab.ID, "https://example.com/files/doc.pdf", "doc.pdf")
	if !ok3 || filepath.Base(dest3) != "doc-2.pdf" {
		t.Fatalf("expected canceled slot doc-2.pdf reusable, got (%q, %v)", dest3, ok3)
	}
	cfg.OnDownloadUpdated(tab.ID, dest3, "canceled", 0)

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
	if gotEv == nil || gotEv.Filename != "doc.pdf" || gotEv.VaultPath != "assets/doc.pdf" || gotEv.SizeBytes != 9 {
		t.Fatalf("unexpected download_completed event: %+v", gotEv)
	}

	// 3. When no vault is open, downloads are safely canceled.
	currentAssets = ""
	if p, ok := cfg.OnBeforeDownload(tab.ID, "https://example.com/ok.pdf", "ok.pdf"); ok || p != "" {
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

	dest, ok := cfg.OnBeforeDownload(tab.ID, "https://example.com/archive.zip", "archive.zip")
	if !ok || filepath.Base(filepath.Dir(dest)) != ".edzet-assets" || filepath.Base(dest) != "archive.zip" {
		t.Fatalf("unexpected native dest: (%q, %v)", dest, ok)
	}
	if err := os.WriteFile(dest, []byte("PK\x03\x04"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.OnDownloadUpdated(tab.ID, dest, "complete", 4)

	mu.Lock()
	got := append([]string(nil), completedPaths...)
	mu.Unlock()
	if len(got) != 1 || got[0] != ".edzet-assets/archive.zip" {
		t.Fatalf("OnDownloadCompleted = %v, want [.edzet-assets/archive.zip]", got)
	}
}
