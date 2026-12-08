package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"edzet/internal/app"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	"edzet/internal/updater"
)

// Update tools report releases and never download or install one, in both
// catalog modes and in read-only runs.
func TestUpdateToolsOnlyReadReleases(t *testing.T) {
	var requests, downloads atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/repos/fauzaanu/edzet/releases/latest" {
			downloads.Add(1)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v9.0.0","name":"Nine","body":"Notes","assets":[{"name":"Edzet-macos-arm64.zip","size":10,
			"browser_download_url":"` + server.URL + `/fauzaanu/edzet/releases/download/v9.0.0/Edzet-macos-arm64.zip"}]}`))
	}))
	defer server.Close()

	dir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workspace := app.NewWorkspace(db, nil)
	workspace.SetUpdater(updater.New(updater.Options{Version: "0.1.0", GOOS: "darwin", GOARCH: "arm64",
		TestBaseURL: server.URL, Executable: "/tmp/go-build/edzet.test",
		Relaunch: func(string, bool) error { t.Error("MCP must never restart Edzet"); return nil }}))
	manager := plugins.NewManager(dir, nil)
	loop, err := StartLoopback(workspace, app.NewExports(workspace, dir), manager, skills.NewManager(dir, workspace.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()
	access, revoke := loop.Grant(t.Context(), true, nil, nil)
	defer revoke()

	readOnly := overHTTP(t, access.URL, access.Token)
	var status updater.Status
	if err := json.Unmarshal(successful(t, readOnly, "call_tool", `{"name":"edzet_get_update_status","arguments":{}}`), &status); err != nil {
		t.Fatal(err)
	}
	if status.State != updater.StateIdle || status.CurrentVersion != "0.1.0" || !status.AutoCheck || status.Installable || requests.Load() != 0 {
		t.Fatalf("status = %+v after %d requests", status, requests.Load())
	}
	full := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	var check updater.CheckResult
	if err := json.Unmarshal(successful(t, full, "check_updates", `{}`), &check); err != nil {
		t.Fatal(err)
	}
	if !check.UpdateAvailable || check.LatestVersion != "9.0.0" || check.ReleaseNotes != "Notes" || check.Error != "" {
		t.Fatalf("check = %+v", check)
	}
	if err := json.Unmarshal(successful(t, readOnly, "call_tool", `{"name":"edzet_get_update_status","arguments":{}}`), &status); err != nil {
		t.Fatal(err)
	}
	if status.State != updater.StateAvailable || status.LastCheck == nil || downloads.Load() != 0 {
		t.Fatalf("status = %+v, downloads %d", status, downloads.Load())
	}
	for name := range catalog(t, full) {
		if name == "edzet_install_update" || name == "edzet_restart" || name == "edzet_download_update" {
			t.Errorf("MCP offers %s", name)
		}
	}
}
