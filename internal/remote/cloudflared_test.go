package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestCloudflaredHelperProcess acts as a deterministic fake cloudflared binary
// when invoked with GO_WANT_CLOUDFLARED_HELPER=1.
func TestCloudflaredHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_CLOUDFLARED_HELPER") != "1" {
		return
	}
	var args []string
	for i, a := range os.Args {
		if a == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	if recordFile := os.Getenv("CF_HELPER_RECORD"); recordFile != "" {
		rec := struct {
			Args        []string `json:"args"`
			TunnelToken string   `json:"tunnelToken"`
			HasTokenEnv bool     `json:"hasTokenEnv"`
		}{
			Args: args,
		}
		rec.TunnelToken, rec.HasTokenEnv = os.LookupEnv("TUNNEL_TOKEN")
		data, _ := json.Marshal(rec)
		_ = os.WriteFile(recordFile, data, 0o600)
	}

	scenario := os.Getenv("CF_HELPER_SCENARIO")
	switch scenario {
	case "quick_ok":
		fmt.Fprintln(os.Stderr, "INF |  https://demo-tunnel-42.trycloudflare.com  |")
		fmt.Fprintln(os.Stderr, "INF Registered tunnel connection connIndex=0")
		select {}
	case "quick_rate_limit":
		fmt.Fprintln(os.Stderr, "ERR failed to request quick Tunnel: 429 Too Many Requests")
		os.Exit(1)
	case "quick_timeout":
		// Spawn a child sleeper in the same process group to verify process-group cleanup.
		if runtime.GOOS != "windows" {
			_ = exec.Command("sleep", "60").Start()
		}
		select {}
	case "named_ok":
		fmt.Fprintln(os.Stderr, "INF Starting tunnel")
		fmt.Fprintln(os.Stderr, "INF Registered tunnel connection connIndex=0")
		select {}
	case "named_bad_token":
		tok := os.Getenv("TUNNEL_TOKEN")
		fmt.Fprintf(os.Stderr, "ERR Provided Tunnel token is not valid: %s eyJhbGciOiJIUzI1NiJ9.supersecretpayload12345.sig\n", tok)
		// Stall briefly to verify fail-fast kills child immediately rather than waiting for timeout.
		time.Sleep(10 * time.Second)
		os.Exit(1)
	case "named_crash_secret":
		tok := os.Getenv("TUNNEL_TOKEN")
		fmt.Fprintf(os.Stderr, "ERR unexpected failure with TUNNEL_TOKEN=%s and token %s\n", tok, tok)
		os.Exit(2)
	default:
		os.Exit(0)
	}
}

func makeFakeCloudflared(t *testing.T, scenario, recordFile string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell wrapper helper skipped on windows")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(t.TempDir(), "cloudflared")
	script := fmt.Sprintf("#!/bin/sh\nexport GO_WANT_CLOUDFLARED_HELPER=1\nexport CF_HELPER_SCENARIO=%q\nexport CF_HELPER_RECORD=%q\nexec %q -test.run=^TestCloudflaredHelperProcess$ -- \"$@\"\n",
		scenario, recordFile, exe)
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return scriptPath
}

func TestCloudflaredQuickTunnelReadyAndEnvStripping(t *testing.T) {
	recordFile := filepath.Join(t.TempDir(), "record.json")
	bin := makeFakeCloudflared(t, "quick_ok", recordFile)
	// Ambient TUNNEL_TOKEN in parent env MUST be stripped in Quick mode.
	t.Setenv("TUNNEL_TOKEN", "leaked-ambient-token")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	h, err := StartCloudflared(ctx, TunnelSpec{
		Mode:           ModeCloudflareQuick,
		LocalURL:       "http://127.0.0.1:18787",
		BinaryPath:     bin,
		StartupTimeout: 3 * time.Second,
		ReadyGrace:     500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("StartCloudflared quick failed: %v", err)
	}
	if h.Endpoint() != "wss://demo-tunnel-42.trycloudflare.com" {
		t.Fatalf("unexpected endpoint: %q", h.Endpoint())
	}

	data, err := os.ReadFile(recordFile)
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Args        []string `json:"args"`
		TunnelToken string   `json:"tunnelToken"`
		HasTokenEnv bool     `json:"hasTokenEnv"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	if rec.HasTokenEnv || rec.TunnelToken != "" {
		t.Fatalf("ambient TUNNEL_TOKEN leaked to Quick Tunnel child: %+v", rec)
	}
	wantArgs := []string{"tunnel", "--no-autoupdate", "--metrics", "127.0.0.1:0", "--url", "http://127.0.0.1:18787"}
	if strings.Join(rec.Args, " ") != strings.Join(wantArgs, " ") {
		t.Fatalf("unexpected args: got %v want %v", rec.Args, wantArgs)
	}

	if err := h.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	select {
	case <-h.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("handle.Done() did not close after Close()")
	}
}

func TestCloudflaredQuickTunnelStartupTimeout(t *testing.T) {
	bin := makeFakeCloudflared(t, "quick_timeout", "")
	start := time.Now()
	_, err := StartCloudflared(t.Context(), TunnelSpec{
		Mode:           ModeCloudflareQuick,
		LocalURL:       "http://127.0.0.1:18787",
		BinaryPath:     bin,
		StartupTimeout: 250 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Fatalf("startup timeout took too long to kill process group: %v", elapsed)
	}
}

func TestCloudflaredQuickTunnelRateLimit(t *testing.T) {
	bin := makeFakeCloudflared(t, "quick_rate_limit", "")
	_, err := StartCloudflared(t.Context(), TunnelSpec{
		Mode:           ModeCloudflareQuick,
		LocalURL:       "http://127.0.0.1:18787",
		BinaryPath:     bin,
		StartupTimeout: 2 * time.Second,
	})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "rate-limited") {
		t.Fatalf("expected rate-limit error, got %v", err)
	}
}

func TestCloudflaredNamedTunnelTokenOnlyInEnv(t *testing.T) {
	recordFile := filepath.Join(t.TempDir(), "record.json")
	bin := makeFakeCloudflared(t, "named_ok", recordFile)
	const secretToken = "eyJhIjoiYWJjZGVmMTIzNDU2Nzg5MCIsInQiOiJ0dW5uZWwtaWQiLCJzIjoic2VjcmV0In0="

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	h, err := StartCloudflared(ctx, TunnelSpec{
		Mode:           ModeCloudflareNamed,
		Hostname:       "https://Edzet.Example.COM/",
		Token:          secretToken,
		BinaryPath:     bin,
		StartupTimeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("StartCloudflared named failed: %v", err)
	}
	defer h.Close()

	if h.Endpoint() != "wss://edzet.example.com" {
		t.Fatalf("unexpected normalized endpoint: %q", h.Endpoint())
	}

	data, err := os.ReadFile(recordFile)
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Args        []string `json:"args"`
		TunnelToken string   `json:"tunnelToken"`
		HasTokenEnv bool     `json:"hasTokenEnv"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	for _, arg := range rec.Args {
		if strings.Contains(arg, secretToken) || strings.Contains(arg, "token") {
			t.Fatalf("secret token or --token flag appeared in argv: %v", rec.Args)
		}
	}
	wantArgs := []string{"tunnel", "--no-autoupdate", "--metrics", "127.0.0.1:0", "run"}
	if strings.Join(rec.Args, " ") != strings.Join(wantArgs, " ") {
		t.Fatalf("unexpected args: got %v want %v", rec.Args, wantArgs)
	}
	if !rec.HasTokenEnv || rec.TunnelToken != secretToken {
		t.Fatalf("TUNNEL_TOKEN env mismatch: present=%v", rec.HasTokenEnv)
	}
}

func TestCloudflaredNamedTunnelInvalidTokenFailFastAndRedacted(t *testing.T) {
	bin := makeFakeCloudflared(t, "named_bad_token", "")
	const secretToken = "cf-secret-token-should-never-appear-in-errors"

	start := time.Now()
	_, err := StartCloudflared(t.Context(), TunnelSpec{
		Mode:           ModeCloudflareNamed,
		Hostname:       "edzet.example.com",
		Token:          secretToken,
		BinaryPath:     bin,
		StartupTimeout: 10 * time.Second,
	})
	if !errors.Is(err, ErrInvalidTunnelToken) {
		t.Fatalf("expected ErrInvalidTunnelToken, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Fatalf("invalid token did not fail fast: %v", elapsed)
	}
	if strings.Contains(err.Error(), secretToken) || strings.Contains(err.Error(), "supersecretpayload") {
		t.Fatalf("secret leaked in error message: %v", err)
	}
}

func TestCloudflaredCrashLogRedactsSecrets(t *testing.T) {
	bin := makeFakeCloudflared(t, "named_crash_secret", "")
	const secretToken = "super-sensitive-tunnel-secret-9999"

	_, err := StartCloudflared(t.Context(), TunnelSpec{
		Mode:           ModeCloudflareNamed,
		Hostname:       "edzet.example.com",
		Token:          secretToken,
		BinaryPath:     bin,
		StartupTimeout: 3 * time.Second,
	})
	if err == nil {
		t.Fatal("expected crash error")
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("raw token leaked in crash error: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in crash error, got: %v", err)
	}
}

func TestNormalizeCloudflareHostnameAndCandidatePaths(t *testing.T) {
	valid := map[string]string{
		"edzet.example.com":              "wss://edzet.example.com",
		"https://edzet.example.com":      "wss://edzet.example.com",
		"https://Edzet.Example.com/":     "wss://edzet.example.com",
		"wss://edzet.example.com":        "wss://edzet.example.com",
		"wss://edzet.example.com:8443/":  "wss://edzet.example.com:8443",
		"  edzet.example.com  ":          "wss://edzet.example.com",
	}
	for in, want := range valid {
		got, err := normalizeCloudflareHostname(in)
		if err != nil || got != want {
			t.Errorf("normalizeCloudflareHostname(%q) = (%q, %v), want (%q, nil)", in, got, err, want)
		}
	}
	invalid := []string{
		"",
		"localhost",
		"http://edzet.example.com",
		"ws://edzet.example.com",
		"edzet.example.com/path",
		"https://edzet.example.com/a/..",
		"edzet.example.com?foo=bar",
		"edzet.example.com#frag",
		"user@edzet.example.com",
		"edzet.example.com:",
		"edzet.example.com:0",
		"edzet.example.com:99999",
		"edzet example.com",
	}
	for _, in := range invalid {
		if got, err := normalizeCloudflareHostname(in); err == nil {
			t.Errorf("normalizeCloudflareHostname(%q) unexpectedly succeeded: %q", in, got)
		}
	}

	darwinPaths := cloudflaredCandidatePaths("darwin", "/Users/test", func(string) string { return "" })
	if len(darwinPaths) != 4 || darwinPaths[0] != "/opt/homebrew/bin/cloudflared" {
		t.Fatalf("unexpected darwin candidate paths: %v", darwinPaths)
	}
	linuxPaths := cloudflaredCandidatePaths("linux", "/home/test", func(string) string { return "" })
	if len(linuxPaths) != 4 || linuxPaths[3] != "/snap/bin/cloudflared" {
		t.Fatalf("unexpected linux candidate paths: %v", linuxPaths)
	}
	winPaths := cloudflaredCandidatePaths("windows", "", func(k string) string {
		return map[string]string{
			"ProgramFiles":      `C:\Program Files`,
			"ProgramFiles(x86)": `C:\Program Files (x86)`,
			"LocalAppData":      `C:\Users\t\AppData\Local`,
			"USERPROFILE":       `C:\Users\t`,
		}[k]
	})
	if len(winPaths) != 4 {
		t.Fatalf("unexpected windows candidate paths: %v", winPaths)
	}
}
