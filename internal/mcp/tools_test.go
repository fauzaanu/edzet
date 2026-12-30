package mcp

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/model"
)

func TestBackgroundProjectScoping(t *testing.T) {
	t.Parallel()
	loop, w, _, _, _ := hybridLoopback(t)
	ctx := t.Context()

	bgFolder, err := w.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fgFolder, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Create a document in foreground project so we can verify background grant
	// does not leak into or read from foreground by default.
	if _, err := w.CreateDocument(ctx, model.Document{
		ProjectID: fgFolder.Workspace.ID,
		Title:     "Foreground Secret",
		Body:      "foreground-only-keyword",
	}); err != nil {
		t.Fatal(err)
	}

	// Grant a run scoped to the background sidebar project.
	access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: bgFolder.Workspace.ID}), false, nil, nil)
	t.Cleanup(revoke)
	session := overHTTP(t, access.URL, access.Token)

	// 1. create_document without projectId targets the background project.
	var created documentWithWarnings
	if err := json.Unmarshal(successful(t, session, "create_document", `{"title":"Background Note","body":"background-only-keyword"}`), &created); err != nil {
		t.Fatal(err)
	}
	if created.ProjectID != bgFolder.Workspace.ID {
		t.Fatalf("created doc projectId = %q, want background %q", created.ProjectID, bgFolder.Workspace.ID)
	}

	// 2. list_documents without projectId lists only the background project.
	var listed page[model.Document]
	if err := json.Unmarshal(successful(t, session, "list_documents", `{}`), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Items) != 1 || listed.Items[0].ID != created.ID {
		t.Fatalf("list_documents = %+v, want only background doc %q", listed.Items, created.ID)
	}

	// 3. search_documents without projectId searches only the background project.
	var searchBG page[model.DocumentMatch]
	if err := json.Unmarshal(successful(t, session, "search_documents", `{"query":"background-only-keyword"}`), &searchBG); err != nil {
		t.Fatal(err)
	}
	if len(searchBG.Items) != 1 || searchBG.Items[0].ID != created.ID {
		t.Fatalf("search_documents background = %+v, want match %q", searchBG.Items, created.ID)
	}
	var searchFG page[model.DocumentMatch]
	if err := json.Unmarshal(successful(t, session, "search_documents", `{"query":"foreground-only-keyword"}`), &searchFG); err != nil {
		t.Fatal(err)
	}
	if len(searchFG.Items) != 0 {
		t.Fatalf("search_documents leaked foreground doc: %+v", searchFG.Items)
	}

	// 4. import_media and delete_media without projectId target the background vault.
	pngBytes := []byte{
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
	b64 := base64.StdEncoding.EncodeToString(pngBytes)
	var imp mediaImport
	if err := json.Unmarshal(successful(t, session, "call_tool", viaCallTool("edzet_import_media", `{"filename":"bg.png","dataBase64":"`+b64+`"}`)), &imp); err != nil {
		t.Fatal(err)
	}
	bgAsset := filepath.Join(bgFolder.Path, filepath.FromSlash(imp.Path))
	if _, err := os.Stat(bgAsset); err != nil {
		t.Fatalf("expected media in background vault %s: %v", bgAsset, err)
	}
	fgAsset := filepath.Join(fgFolder.Path, filepath.FromSlash(imp.Path))
	if _, err := os.Stat(fgAsset); !os.IsNotExist(err) {
		t.Fatalf("media unexpectedly written to foreground vault %s", fgAsset)
	}
	successful(t, session, "call_tool", viaCallTool("edzet_delete_media", `{"path":"`+imp.Path+`"}`))
	if _, err := os.Stat(bgAsset); !os.IsNotExist(err) {
		t.Fatalf("background media %s was not deleted", bgAsset)
	}
}
