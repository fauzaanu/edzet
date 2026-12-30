package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"edzet/internal/browser/cdp"
)

type pdfTestCDP struct {
	*cookieMockCDP
	snapshotResult SnapshotResult
}

func (p *pdfTestCDP) Snapshot(_ context.Context, _, _ string, _ SnapshotOptions) (SnapshotResult, error) {
	p.cookieMockCDP.mu.Lock()
	res := p.snapshotResult
	p.cookieMockCDP.mu.Unlock()
	return res, nil
}

func TestFormatPDFSnapshotText(t *testing.T) {
	t.Parallel()

	t.Run("all pages fit cleanly", func(t *testing.T) {
		text, truncated := formatPDFSnapshotText([]string{"Intro paragraph", "Methods section"}, cdp.MaxVisibleTextBytes)
		if truncated {
			t.Fatalf("expected truncated=false")
		}
		want := "--- Page 1 of 2 ---\nIntro paragraph\n\n--- Page 2 of 2 ---\nMethods section"
		if text != want {
			t.Fatalf("got %q, want %q", text, want)
		}
	})

	t.Run("scanned image-only PDF emits clear guidance", func(t *testing.T) {
		text, truncated := formatPDFSnapshotText([]string{"", "   \n  "}, cdp.MaxVisibleTextBytes)
		if truncated {
			t.Fatalf("expected truncated=false for scanned PDF")
		}
		if text != scannedPDFSnapshotMessage {
			t.Fatalf("got %q, want %q", text, scannedPDFSnapshotMessage)
		}
	})

	t.Run("multi-page truncation fits budget and directs to download + read_asset", func(t *testing.T) {
		pages := []string{
			strings.Repeat("Page one content. ", 400),
			strings.Repeat("Page two content. ", 400),
			strings.Repeat("Page three content. ", 400),
			strings.Repeat("Page four content. ", 400),
		}
		text, truncated := formatPDFSnapshotText(pages, cdp.MaxVisibleTextBytes)
		if !truncated {
			t.Fatalf("expected truncated=true")
		}
		if len(text) > cdp.MaxVisibleTextBytes {
			t.Fatalf("len(text) = %d exceeds %d", len(text), cdp.MaxVisibleTextBytes)
		}
		if !utf8.ValidString(text) {
			t.Fatalf("truncated text is not valid UTF-8")
		}
		if !strings.Contains(text, "--- Page 1 of 4 ---") {
			t.Fatalf("missing page 1 marker: %q", text[:min(len(text), 120)])
		}
		if !strings.Contains(text, "edzet_browser_download") || !strings.Contains(text, "edzet_read_asset") {
			t.Fatalf("missing download/read_asset guidance in truncation note: %q", text[max(0, len(text)-240):])
		}
	})

	t.Run("oversized page 1 truncates UTF-8 safely", func(t *testing.T) {
		thaanaPage := strings.Repeat("ދިވެހި ", 3000)
		text, truncated := formatPDFSnapshotText([]string{thaanaPage, "Page 2"}, cdp.MaxVisibleTextBytes)
		if !truncated {
			t.Fatalf("expected truncated=true")
		}
		if len(text) > cdp.MaxVisibleTextBytes {
			t.Fatalf("len(text) = %d exceeds %d", len(text), cdp.MaxVisibleTextBytes)
		}
		if !utf8.ValidString(text) {
			t.Fatalf("output is not valid UTF-8")
		}
		if !strings.Contains(text, "edzet_read_asset") {
			t.Fatalf("missing edzet_read_asset note")
		}
	})
}

func TestAgentSnapshotPDFExtractionCookiesAndURLPolicy(t *testing.T) {
	t.Parallel()

	var sawCookie atomic.Value
	fakePDFBytes := []byte("%PDF-1.4\n%fake-test-pdf\n%%EOF\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawCookie.Store(r.Header.Get("Cookie"))
		switch r.URL.Path {
		case "/paper.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write(fakePDFBytes)
		case "/scanned.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write(fakePDFBytes)
		case "/landing.pdf":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body>Please sign in</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mockBE := newMockBackend()
	mockCDP := &pdfTestCDP{cookieMockCDP: newCookieMockCDP()}
	mockCDP.cookies[srv.URL] = []Cookie{{Name: "session_id", Value: "tok-123"}}

	mgr, err := NewManager(ManagerOptions{
		AppDataDir:  t.TempDir(),
		ResolveFile: func(context.Context, string, string) (string, string, error) { return "proj-1", "doc-1", nil },
		Backend:     mockBE,
		CDP:         mockCDP,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	ctx := t.Context()

	// 1. Open a PDF tab detected via document.contentType === application/pdf.
	tab, err := mgr.OpenTab(ctx, OpenTabOptions{
		URL:       srv.URL + "/paper.pdf",
		FromAgent: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	mockBE.mu.Lock()
	mockBE.endpoints[tab.ID] = "ws://127.0.0.1:9222/devtools/page/pdf"
	mockBE.mu.Unlock()

	mgr.pdfExtractor = func(_ context.Context, data []byte) ([]string, error) {
		if string(data) != string(fakePDFBytes) {
			t.Fatalf("unexpected PDF payload: %q", data)
		}
		return []string{"Abstract: Coral reefs of Maldives.", "Results: High biodiversity."}, nil
	}
	mockCDP.snapshotResult = SnapshotResult{
		URL:         srv.URL + "/paper.pdf",
		ContentType: "application/pdf",
		IsPDF:       true,
		Text:        "",
	}

	snap, err := mgr.AgentSnapshot(ctx, tab.ID, SnapshotOptions{IncludeText: true})
	if err != nil {
		t.Fatalf("AgentSnapshot: %v", err)
	}
	if !snap.IsPDF || snap.ContentType != "application/pdf" {
		t.Fatalf("expected PDF snapshot flags, got %+v", snap)
	}
	if gotCookie, _ := sawCookie.Load().(string); gotCookie != "session_id=tok-123" {
		t.Fatalf("PDF fetch cookie = %q, want session_id=tok-123", gotCookie)
	}
	if !strings.Contains(snap.Text, "--- Page 1 of 2 ---") || !strings.Contains(snap.Text, "Abstract: Coral reefs of Maldives.") || !strings.Contains(snap.Text, "--- Page 2 of 2 ---") {
		t.Fatalf("unexpected PDF snapshot text: %q", snap.Text)
	}
	if snap.Title != "paper.pdf" {
		t.Fatalf("expected fallback filename title paper.pdf, got %q", snap.Title)
	}

	// 2. Scanned image-only PDF emits the exact scanned-PDF guidance.
	mgr.pdfExtractor = func(_ context.Context, _ []byte) ([]string, error) {
		return []string{"", ""}, nil
	}
	mockCDP.snapshotResult = SnapshotResult{
		URL:   srv.URL + "/scanned.pdf",
		IsPDF: true,
		Text:  "",
	}
	scannedSnap, err := mgr.AgentSnapshot(ctx, tab.ID, SnapshotOptions{IncludeText: true})
	if err != nil {
		t.Fatalf("AgentSnapshot scanned: %v", err)
	}
	if scannedSnap.Text != scannedPDFSnapshotMessage {
		t.Fatalf("scanned snapshot text = %q, want %q", scannedSnap.Text, scannedPDFSnapshotMessage)
	}

	// 3. Non-PDF response at a .pdf URL does not clobber snapshot state.
	mockCDP.snapshotResult = SnapshotResult{
		URL:  srv.URL + "/landing.pdf",
		Text: "",
	}
	htmlSnap, err := mgr.AgentSnapshot(ctx, tab.ID, SnapshotOptions{IncludeText: true})
	if err != nil {
		t.Fatalf("AgentSnapshot html landing: %v", err)
	}
	if htmlSnap.IsPDF || htmlSnap.Text != "" {
		t.Fatalf("expected non-PDF HTML response to leave snapshot untouched, got %+v", htmlSnap)
	}

	// 4. URLPolicy blocks fetching PDFs from blocked loopback origins (no request made).
	var blockedHits atomic.Int32
	blockedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		blockedHits.Add(1)
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(fakePDFBytes)
	}))
	defer blockedSrv.Close()

	if err := mgr.BlockLoopbackURL(blockedSrv.URL); err != nil {
		t.Fatal(err)
	}
	mockCDP.snapshotResult = SnapshotResult{
		URL:         blockedSrv.URL + "/secret.pdf",
		ContentType: "application/pdf",
		IsPDF:       true,
		Text:        "",
	}
	blockedSnap, err := mgr.AgentSnapshot(ctx, tab.ID, SnapshotOptions{IncludeText: true})
	if err != nil {
		t.Fatalf("AgentSnapshot blocked: %v", err)
	}
	if blockedHits.Load() != 0 {
		t.Fatalf("URLPolicy was bypassed: blocked server received %d requests", blockedHits.Load())
	}
	if blockedSnap.Text != "" {
		t.Fatalf("blocked PDF should not populate text, got %q", blockedSnap.Text)
	}
}
