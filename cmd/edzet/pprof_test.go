package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type captureSlogHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *captureSlogHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureSlogHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.records = append(h.records, r.Clone())
	h.mu.Unlock()
	return nil
}
func (h *captureSlogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureSlogHandler) WithGroup(string) slog.Handler      { return h }

func TestValidateLoopbackPprofAddr(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"", "127.0.0.1:0"},
		{"   ", "127.0.0.1:0"},
		{"127.0.0.1:0", "127.0.0.1:0"},
		{"127.0.0.1:6060", "127.0.0.1:6060"},
		{"localhost:6060", "127.0.0.1:6060"},
		{"LOCALHOST:0", "127.0.0.1:0"},
		{"[::1]:0", "[::1]:0"},
	}
	for _, tc := range valid {
		got, err := validateLoopbackPprofAddr(tc.in)
		if err != nil {
			t.Errorf("validateLoopbackPprofAddr(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("validateLoopbackPprofAddr(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		":6060",
		"0.0.0.0:6060",
		"[::]:6060",
		"192.168.1.10:6060",
		"10.0.0.1:6060",
		"example.com:6060",
		"127.0.0.1",
		"127.0.0.1:99999",
		"127.0.0.1:-1",
	}
	for _, in := range invalid {
		if got, err := validateLoopbackPprofAddr(in); err == nil {
			t.Errorf("validateLoopbackPprofAddr(%q) = %q, expected error", in, got)
		}
	}
}

func TestStartPprofServerLifecycle(t *testing.T) {
	handler := &captureSlogHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() { slog.SetDefault(prev) })

	ctx, cancel := context.WithCancel(context.Background())
	boundURL, waitShutdown, err := startPprofServer(ctx, "")
	if err != nil {
		t.Fatalf("startPprofServer: %v", err)
	}
	if !strings.HasPrefix(boundURL, "http://127.0.0.1:") || !strings.HasSuffix(boundURL, "/debug/pprof/") {
		t.Fatalf("unexpected bound URL: %q", boundURL)
	}

	// Verify slog.Info logged the bound URL.
	handler.mu.Lock()
	loggedURL := ""
	for _, rec := range handler.records {
		if rec.Level == slog.LevelInfo && strings.Contains(rec.Message, "pprof") {
			rec.Attrs(func(a slog.Attr) bool {
				if a.Key == "url" {
					loggedURL = a.Value.String()
				}
				return true
			})
		}
	}
	handler.mu.Unlock()
	if loggedURL != boundURL {
		t.Fatalf("logged pprof url = %q, want %q", loggedURL, boundURL)
	}

	// Verify /debug/pprof/ serves 200 OK.
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(boundURL)
	if err != nil {
		cancel()
		waitShutdown()
		t.Fatalf("GET %s: %v", boundURL, err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "profile") {
		cancel()
		waitShutdown()
		t.Fatalf("GET %s: status=%d len=%d", boundURL, resp.StatusCode, len(body))
	}

	// Cancel context and verify clean shutdown.
	cancel()
	waitShutdown()

	if resp2, err2 := client.Get(boundURL); err2 == nil {
		resp2.Body.Close()
		t.Fatalf("expected pprof server to be shut down, got status %d", resp2.StatusCode)
	}
}

func TestStartPprofIfEnabledOptInOnly(t *testing.T) {
	t.Setenv(envEdzetPprof, "")
	t.Setenv(envEdzetPprofAddr, "0.0.0.0:6060") // would fail if enabled
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wait := startPprofIfEnabled(ctx)
	wait()
}
