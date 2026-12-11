package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/store"
)

func TestRunMCPCheckCLI(t *testing.T) {
	dir := t.TempDir()
	fakeExe := filepath.Join(dir, "edzet")
	if err := os.WriteFile(fakeExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Missing executable -> non-zero error, valid JSON output.
	var buf bytes.Buffer
	err := runMCPCheck(t.Context(), dir, filepath.Join(dir, "missing"), []string{"--json"}, &buf)
	if err == nil {
		t.Fatalf("expected error when executable is missing")
	}
	var res model.MCPCheckResult
	if decErr := json.Unmarshal(buf.Bytes(), &res); decErr != nil {
		t.Fatalf("invalid JSON output: %v\n%s", decErr, buf.String())
	}
	if res.Status != "executable_unavailable" || res.Connected || res.OK {
		t.Fatalf("unexpected executable_unavailable result: %+v", res)
	}

	// 2. Open a folder -> ready in both JSON and human-readable modes.
	vaultDir := filepath.Join(dir, "vault")
	if err := os.MkdirAll(vaultDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	w := app.NewWorkspace(db, nil)
	if _, err := w.OpenFolder(t.Context(), vaultDir); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	buf.Reset()
	if err := runMCPCheck(t.Context(), dir, fakeExe, []string{"--json", "--full"}, &buf); err != nil {
		t.Fatalf("expected ready --json --full, got err=%v out=%s", err, buf.String())
	}
	if err := json.Unmarshal(buf.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.Status != "ready" || res.CatalogMode != "full" {
		t.Fatalf("unexpected ready full result: %+v", res)
	}

	buf.Reset()
	if err := runMCPCheck(t.Context(), dir, fakeExe, nil, &buf); err != nil {
		t.Fatalf("expected ready text output, got err=%v out=%s", err, buf.String())
	}
	if !strings.Contains(buf.String(), "Status: ready") {
		t.Fatalf("unexpected text output: %s", buf.String())
	}
}
