package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func startStdioSession(t *testing.T, dir string, mode CatalogMode) (*sdk.ClientSession, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	clientTransport, serverTransport := sdk.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() {
		done <- RunStdioWithMode(ctx, dir, mode, serverTransport)
	}()
	client := sdk.NewClient(&sdk.Implementation{Name: "external-harness", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		cancel()
		t.Fatalf("connect stdio session: %v", err)
	}
	cleanup := func() {
		_ = session.Close()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("stdio server did not shut down in time")
		}
	}
	return session, cleanup
}

func callToolText(t *testing.T, session *sdk.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := session.CallTool(t.Context(), &sdk.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	var text string
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			text += tc.Text
		}
	}
	return text, res.IsError
}

func TestMCPOnlyDesktopAndHeadlessEndToEnd(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	vaultDir := filepath.Join(dir, "vault-main")
	if err := os.MkdirAll(vaultDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Desktop-open (proxied) flow.
	lease, err := app.AcquireOwner(dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	w := app.NewWorkspace(db, nil)
	openFolder, err := w.OpenFolder(t.Context(), vaultDir)
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	WirePlugins(w, pm, sm)
	loop, err := StartLoopback(w, app.NewExports(w, dir), pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Publish(loop.URL, loop.Token); err != nil {
		t.Fatal(err)
	}

	session, stop := startStdioSession(t, dir, ModeSearch)

	// Verify edzet_get_mcp_context in desktop mode and zero token/URL leakage.
	rawCtx, isErr := callToolText(t, session, "edzet_get_mcp_context", map[string]any{})
	if isErr {
		t.Fatalf("edzet_get_mcp_context error: %s", rawCtx)
	}
	if strings.Contains(rawCtx, loop.Token) || strings.Contains(rawCtx, loop.URL) {
		t.Fatalf("edzet_get_mcp_context leaked token or loopback URL: %s", rawCtx)
	}
	var mcpCtx mcpContextResult
	if err := json.Unmarshal([]byte(rawCtx), &mcpCtx); err != nil {
		t.Fatalf("decode context: %v", err)
	}
	if mcpCtx.Mode != RuntimeDesktop || mcpCtx.CatalogMode != string(ModeSearch) || !mcpCtx.Ready {
		t.Fatalf("unexpected desktop context: %+v", mcpCtx)
	}
	if mcpCtx.ActiveFolder == nil || mcpCtx.ActiveFolder.ProjectID != openFolder.Workspace.ID {
		t.Fatalf("active folder mismatch: %+v", mcpCtx.ActiveFolder)
	}

	// Create and edit a document through the proxy.
	rawDoc, isErr := callToolText(t, session, "edzet_create_document", map[string]any{
		"title": "Desktop Proxy Note",
		"body":  "Initial desktop body",
	})
	if isErr {
		t.Fatalf("create_document error: %s", rawDoc)
	}
	var doc model.Document
	if err := json.Unmarshal([]byte(rawDoc), &doc); err != nil {
		t.Fatal(err)
	}
	// Simulate a desktop edit incrementing the document version, then test conflict protection.
	doc.Body = "Pending desktop edit"
	updated, err := w.UpdateDocument(t.Context(), doc, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	conflictOut, isErr := callToolText(t, session, "edzet_update_document", map[string]any{
		"id":      doc.ID,
		"version": doc.Version, // stale version
		"body":    "Stale overwrite",
	})
	if !isErr || !strings.Contains(conflictOut, string(model.ErrConflict)) {
		t.Fatalf("expected ErrConflict on stale edit, got isErr=%v out=%s", isErr, conflictOut)
	}
	// Valid update at current version succeeds.
	okOut, isErr := callToolText(t, session, "edzet_update_document", map[string]any{
		"id":      doc.ID,
		"version": updated.Version,
		"body":    "Merged desktop body",
	})
	if isErr {
		t.Fatalf("update_document failed: %s", okOut)
	}

	// Verify zero Edzet chat threads were created.
	page, err := app.NewChats(w, nil).ListThreads(t.Context(), chat.ListThreadsRequest{ProjectID: openFolder.Workspace.ID, AllDocuments: true, IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 0 {
		t.Fatalf("expected 0 chat threads from external MCP, got %d", len(page.Items))
	}

	stop()
	_ = loop.Close()
	_ = db.Close()
	_ = lease.Close()

	// 2. Desktop-closed (headless) flow.
	headlessSession, stopHeadless := startStdioSession(t, dir, ModeSearch)
	rawHeadlessCtx, isErr := callToolText(t, headlessSession, "edzet_get_mcp_context", map[string]any{})
	if isErr {
		t.Fatalf("headless edzet_get_mcp_context error: %s", rawHeadlessCtx)
	}
	var headlessCtx mcpContextResult
	if err := json.Unmarshal([]byte(rawHeadlessCtx), &headlessCtx); err != nil {
		t.Fatal(err)
	}
	if headlessCtx.Mode != RuntimeHeadless || !headlessCtx.Ready {
		t.Fatalf("unexpected headless context: %+v", headlessCtx)
	}
	rawHeadlessDoc, isErr := callToolText(t, headlessSession, "edzet_create_document", map[string]any{
		"title": "Headless Note",
		"body":  "Written without desktop open",
	})
	if isErr {
		t.Fatalf("headless create_document error: %s", rawHeadlessDoc)
	}
	stopHeadless()

	// Verify .edzet files exist on disk and are visible on reopen.
	entries, err := os.ReadDir(vaultDir)
	if err != nil {
		t.Fatal(err)
	}
	edzetFiles := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".edzet") {
			edzetFiles++
		}
	}
	if edzetFiles < 2 {
		t.Fatalf("expected at least 2 .edzet files on disk, got %d", edzetFiles)
	}
}

func TestMCPOnlyMultiFolderTargetingAndRejection(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	folderA := filepath.Join(dir, "folder-a")
	folderB := filepath.Join(dir, "folder-b")
	if err := os.MkdirAll(folderA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(folderB, 0o755); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := app.NewWorkspace(db, nil)
	openA, err := w.OpenFolder(t.Context(), folderA)
	if err != nil {
		t.Fatal(err)
	}
	openB, err := w.OpenFolder(t.Context(), folderB)
	if err != nil {
		t.Fatal(err)
	}
	// Switch back so folderA is active and folderB is a collapsed sidebar card.
	if _, err := w.OpenFolder(t.Context(), folderA); err != nil {
		t.Fatal(err)
	}
	subA, err := w.CreateFolder(t.Context(), model.Folder{ProjectID: openA.Workspace.ID, Name: "SubA"})
	if err != nil {
		t.Fatal(err)
	}

	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	WirePlugins(w, pm, sm)
	server := NewServerWithMode(w, app.NewExports(w, dir), pm, sm, ModeSearch)

	clientTransport, serverTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1.0.0"}, nil)
	session, err := client.Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	// 1. Explicit projectId targets folderB while folderA is active.
	out, isErr := callToolText(t, session, "edzet_create_document", map[string]any{
		"projectId": openB.Workspace.ID,
		"title":     "Pinned To B",
		"body":      "Body B",
	})
	if isErr {
		t.Fatalf("explicit projectId create failed: %s", out)
	}
	docsB, err := w.ListDocuments(t.Context(), openB.Workspace.ID, nil)
	if err != nil || len(docsB) != 1 || docsB[0].Title != "Pinned To B" {
		t.Fatalf("expected 1 doc in folderB, got %+v (err=%v)", docsB, err)
	}

	// 2. Mismatched projectId (folderB) + folderId (subA from folderA) is rejected.
	out, isErr = callToolText(t, session, "edzet_create_document", map[string]any{
		"projectId": openB.Workspace.ID,
		"folderId":  subA.ID,
		"title":     "Mismatched",
		"body":      "Should fail",
	})
	if !isErr {
		t.Fatalf("expected mismatched projectId+folderId to fail, got: %s", out)
	}

	// 3. Invalid/removed projectId is rejected cleanly.
	out, isErr = callToolText(t, session, "edzet_create_document", map[string]any{
		"projectId": "nonexistent-project-id",
		"title":     "Invalid Target",
		"body":      "Should fail",
	})
	if !isErr || !strings.Contains(out, string(model.ErrValidation)) {
		t.Fatalf("expected ErrValidation for invalid projectId, got isErr=%v out=%s", isErr, out)
	}

	// 4. edzet_import_document with explicit projectId != active folder is rejected.
	out, isErr = callToolText(t, session, "edzet_call_tool", map[string]any{
		"name": "edzet_import_document",
		"arguments": map[string]any{
			"projectId":  openB.Workspace.ID,
			"filename":   "note.md",
			"dataBase64": base64.StdEncoding.EncodeToString([]byte("# Hello")),
		},
	})
	if !isErr || !strings.Contains(out, "active open folder") {
		t.Fatalf("expected edzet_import_document to reject non-active projectId, got isErr=%v out=%s", isErr, out)
	}

	// Verify folderA still has 0 root docs and folderB still has 1 doc.
	docsA, err := w.ListDocuments(t.Context(), openA.Workspace.ID, nil)
	if err != nil || len(docsA) != 0 {
		t.Fatalf("rejected writes modified folderA: %+v", docsA)
	}
	docsB, err = w.ListDocuments(t.Context(), openB.Workspace.ID, nil)
	if err != nil || len(docsB) != 1 {
		t.Fatalf("rejected writes modified folderB: %+v", docsB)
	}

	// 5. Switch active folder to folderB while connected: omitted projectId now writes to folderB.
	if _, err := w.OpenFolder(t.Context(), folderB); err != nil {
		t.Fatal(err)
	}
	out, isErr = callToolText(t, session, "edzet_create_document", map[string]any{
		"title": "Follows Active B",
		"body":  "Now in B",
	})
	if isErr {
		t.Fatalf("create after active switch failed: %s", out)
	}
	docsB, err = w.ListDocuments(t.Context(), openB.Workspace.ID, nil)
	if err != nil || len(docsB) != 2 {
		t.Fatalf("expected 2 docs in folderB after switch, got %d", len(docsB))
	}
}

func TestMCPOnlyBoundaries(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	vaultDir := filepath.Join(dir, "vault")
	if err := os.MkdirAll(vaultDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := app.NewWorkspace(db, nil)
	if _, err := w.OpenFolder(t.Context(), vaultDir); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	WirePlugins(w, pm, sm)

	// Disable html-design plugin.
	if _, err := pm.SetEnabled("html-design", false); err != nil {
		t.Fatal(err)
	}
	// Register a webview-only (non-headless) plugin tool on an enabled bundled plugin.
	pm.SyncTools([]plugins.Tool{{
		PluginID:    "writing-assistant",
		Name:        "ui_only",
		Description: "Desktop webview only tool",
	}})

	server := NewServerWithMode(w, app.NewExports(w, dir), pm, sm, ModeSearch)
	clientTransport, serverTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1.0.0"}, nil)
	session, err := client.Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	// 1. Disabled plugin appears in boundaries.disabledPlugins and its tool is unavailable.
	rawCtx, isErr := callToolText(t, session, "edzet_get_mcp_context", map[string]any{})
	if isErr {
		t.Fatalf("edzet_get_mcp_context error: %s", rawCtx)
	}
	if !strings.Contains(rawCtx, "html-design") {
		t.Fatalf("expected html-design in disabledPlugins, got: %s", rawCtx)
	}
	out, isErr := callToolText(t, session, "edzet_call_tool", map[string]any{
		"name":      "edzet_get_document_design",
		"arguments": map[string]any{"id": "any"},
	})
	if !isErr || !strings.Contains(out, "turned off") {
		t.Fatalf("expected disabled plugin error, got isErr=%v out=%s", isErr, out)
	}

	// 2. Webview-only plugin tool in headless mode returns clear ErrUnavailable.
	out, isErr = callToolText(t, session, "edzet_call_tool", map[string]any{
		"name":      dynamicPluginToolName("writing-assistant", "ui_only"),
		"arguments": map[string]any{},
	})
	if !isErr || !strings.Contains(out, string(model.ErrUnavailable)) || !strings.Contains(out, "Edzet desktop app to be running") {
		t.Fatalf("expected desktop-only plugin ErrUnavailable, got isErr=%v out=%s", isErr, out)
	}

	// 3. Run-scoped tools return clear external-session errors.
	for _, toolName := range runScopedToolNames {
		out, isErr = callToolText(t, session, "edzet_call_tool", map[string]any{
			"name":      toolName,
			"arguments": map[string]any{},
		})
		if !isErr || !strings.Contains(out, "external MCP sessions") {
			t.Fatalf("expected external session boundary error for %s, got isErr=%v out=%s", toolName, isErr, out)
		}
	}
}

func TestMCPOnlyOwnerDisconnectAndRestartRecovery(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	vaultDir := filepath.Join(dir, "vault")
	if err := os.MkdirAll(vaultDir, 0o755); err != nil {
		t.Fatal(err)
	}

	lease, err := app.AcquireOwner(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := app.NewWorkspace(db, nil)
	if _, err := w.OpenFolder(t.Context(), vaultDir); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	WirePlugins(w, pm, sm)

	startDesktop := func() *Loopback {
		loop, err := StartLoopback(w, app.NewExports(w, dir), pm, sm)
		if err != nil {
			t.Fatal(err)
		}
		if err := lease.Publish(loop.URL, loop.Token); err != nil {
			t.Fatal(err)
		}
		return loop
	}

	loop1 := startDesktop()
	session, stop := startStdioSession(t, dir, ModeSearch)
	t.Cleanup(stop)

	// Initial read succeeds.
	if out, isErr := callToolText(t, session, "edzet_get_mcp_context", map[string]any{}); isErr {
		t.Fatalf("initial read failed: %s", out)
	}

	// Desktop exits: close loopback and remove owner descriptor.
	_ = loop1.Close()
	_ = os.Remove(filepath.Join(dir, "mcp-owner.json"))
	out, isErr := callToolText(t, session, "edzet_get_mcp_context", map[string]any{})
	if !isErr || !strings.Contains(out, "Edzet desktop exited") {
		t.Fatalf("expected desktop exited guidance, got isErr=%v out=%s", isErr, out)
	}

	// Desktop restarts on a new port: read-only call auto-reconnects and succeeds!
	loop2 := startDesktop()
	t.Cleanup(func() { _ = loop2.Close() })
	out, isErr = callToolText(t, session, "edzet_get_mcp_context", map[string]any{})
	if isErr {
		t.Fatalf("expected auto-reconnect on read after desktop restart, got: %s", out)
	}

	// Desktop restarts again: mutating call reconnects but asks caller to confirm & retry.
	_ = loop2.Close()
	loop3 := startDesktop()
	t.Cleanup(func() { _ = loop3.Close() })
	out, isErr = callToolText(t, session, "edzet_create_document", map[string]any{
		"title": "After Restart",
		"body":  "Should ask to confirm",
	})
	if !isErr || !strings.Contains(out, "Edzet desktop restarted and MCP reconnected") {
		t.Fatalf("expected restart retry guidance on mutating call, got isErr=%v out=%s", isErr, out)
	}

	// Subsequent retry on the reconnected session succeeds!
	out, isErr = callToolText(t, session, "edzet_create_document", map[string]any{
		"title": "After Restart Retry",
		"body":  "Now succeeds",
	})
	if isErr {
		t.Fatalf("expected retry after reconnect to succeed, got: %s", out)
	}
}

func TestMCPCheckConnection(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fakeExe := filepath.Join(dir, "edzet-bin")
	if err := os.WriteFile(fakeExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Missing executable.
	res := CheckConnection(t.Context(), dir, filepath.Join(dir, "missing"), ModeSearch)
	if res.OK || res.Status != "executable_unavailable" {
		t.Fatalf("expected executable_unavailable, got %+v", res)
	}

	// 2. Open a folder, then check headless ready.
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

	res = CheckConnection(t.Context(), dir, fakeExe, ModeSearch)
	if !res.OK || !res.Connected || res.Status != "ready" || res.Mode != RuntimeHeadless || res.ToolCount == 0 || res.TotalTools < res.ToolCount {
		t.Fatalf("expected headless ready, got %+v", res)
	}

	// 3. Replace the opened folder with a regular file -> InitVault cannot open it -> no_folder status.
	if err := os.RemoveAll(vaultDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vaultDir, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = CheckConnection(t.Context(), dir, fakeExe, ModeSearch)
	if res.OK || !res.Connected || res.Status != "no_folder" || res.Mode != RuntimeHeadless {
		t.Fatalf("expected headless no_folder when vault path is invalid, got %+v", res)
	}
	// Restore vaultDir for desktop check.
	if err := os.Remove(vaultDir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(vaultDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 4. Desktop running: CheckConnection proxies without competing and leaks zero secrets.
	lease, err := app.AcquireOwner(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	db2, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db2.Close() })
	w2 := app.NewWorkspace(db2, nil)
	if err := w2.InitVault(t.Context()); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w2.OpenVaultPath, nil)
	WirePlugins(w2, pm, sm)
	loop, err := StartLoopback(w2, app.NewExports(w2, dir), pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	if err := lease.Publish(loop.URL, loop.Token); err != nil {
		t.Fatal(err)
	}

	res = CheckConnection(t.Context(), dir, fakeExe, ModeSearch)
	if !res.OK || !res.Connected || res.Status != "ready" || res.Mode != RuntimeDesktop {
		t.Fatalf("expected desktop ready, got %+v", res)
	}
	encoded, _ := json.Marshal(res)
	if strings.Contains(string(encoded), loop.Token) || strings.Contains(string(encoded), loop.URL) {
		t.Fatalf("CheckConnection leaked token or URL: %s", string(encoded))
	}
}
