package vault_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"edzet/internal/vault"
)

func TestMediaMiddlewareETagAnd304(t *testing.T) {
	t.Parallel()
	root1 := t.TempDir()
	disk1 := require[*vault.Disk](t)(vault.Open(root1))
	defer disk1.Close()
	require[string](t)(disk1.ImportMediaBytes("photo.png", base64.StdEncoding.EncodeToString([]byte("png-bytes-1"))))

	root2 := t.TempDir()
	disk2 := require[*vault.Disk](t)(vault.Open(root2))
	defer disk2.Close()
	require[string](t)(disk2.ImportMediaBytes("photo.png", base64.StdEncoding.EncodeToString([]byte("png-bytes-1"))))

	activeRoot := root1
	handler := vault.MediaMiddleware(func() (*vault.Disk, error) { return vault.Open(activeRoot) }, http.NotFoundHandler())

	// First request returns 200 with Cache-Control: private, no-cache and strong ETag.
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, vault.MediaPrefix+"assets/photo.png", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("first GET = %d, want 200", rec1.Code)
	}
	if cc := rec1.Header().Get("Cache-Control"); cc != "private, no-cache" {
		t.Fatalf("Cache-Control = %q, want %q", cc, "private, no-cache")
	}
	etag1 := rec1.Header().Get("ETag")
	if etag1 == "" {
		t.Fatal("expected non-empty ETag")
	}

	// Second request with If-None-Match returns 304 with empty body.
	req2 := httptest.NewRequest(http.MethodGet, vault.MediaPrefix+"assets/photo.png", nil)
	req2.Header.Set("If-None-Match", etag1)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotModified || rec2.Body.Len() != 0 {
		t.Fatalf("conditional GET = %d (len=%d), want 304 empty", rec2.Code, rec2.Body.Len())
	}

	// Switching vaults produces a distinct ETag (preventing cross-vault stale cache hits).
	activeRoot = root2
	req3 := httptest.NewRequest(http.MethodGet, vault.MediaPrefix+"assets/photo.png", nil)
	req3.Header.Set("If-None-Match", etag1)
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || rec3.Header().Get("ETag") == etag1 {
		t.Fatalf("vault switch must invalidate ETag: code=%d etag=%q (old=%q)", rec3.Code, rec3.Header().Get("ETag"), etag1)
	}
}
