package mcp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
)

func TestCreateToolsStayInSidebarFolders(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	first, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	loop, err := StartLoopback(w, exports, plugins.NewManager(dir, nil), skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	session := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	var document model.Document
	if err := json.Unmarshal(successful(t, session, "create_document", `{"title":"Letter"}`), &document); err != nil {
		t.Fatal(err)
	}
	if document.ProjectID != first.Workspace.ID || document.Kind != model.DocumentNote {
		t.Fatalf("default target = %+v", document)
	}
	successful(t, session, "create_folder", `{"name":"Letters"}`)
	successful(t, session, "create_presentation", `{"title":"Deck"}`)
	successful(t, session, "create_spreadsheet", `{"title":"Sheet"}`)

	// Another sidebar folder is a valid explicit target.
	if _, err := w.OpenFolder(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	successful(t, session, "create_document", `{"projectId":"`+first.Workspace.ID+`","title":"Across"}`)

	rejected := func(name, args string) {
		t.Helper()
		if result := call(t, session, name, args); !result.IsError {
			t.Errorf("%s accepted %s", name, args)
		}
	}
	rejected("create_document", `{"projectId":"unknown","title":"X"}`)
	if err := w.RemoveFolderCard(ctx, first.Path); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"create_document", "create_presentation", "create_spreadsheet"} {
		rejected(name, `{"projectId":"`+first.Workspace.ID+`","title":"Hidden"}`)
	}
	rejected("create_folder", `{"projectId":"`+first.Workspace.ID+`","name":"Hidden"}`)
}

// The queries of a real run that got zero tools and then wrote a loose HTML
// file instead of an Edzet document.
func TestSearchNeverAnswersWithNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	loop, err := StartLoopback(w, exports, plugins.NewManager(dir, nil), skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	session := overHTTP(t, loop.URL, loop.Token)

	for query, want := range map[string]string{
		"dhivehi letter A4 print-ready document letterhead": "",
		"create document pdf":                               "edzet_create_document",
		"read skill dhivehi-thaana":                         "edzet_read_skill",
		"list categories":                                   "",
		"*":                                                 "edzet_create_document",
	} {
		args, _ := json.Marshal(map[string]string{"query": query})
		raw := successful(t, session, "search_tools", string(args))
		var result searchToolsResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		if result.TotalTools == 0 || len(result.Tools)+len(result.Categories) == 0 {
			t.Errorf("%q found nothing", query)
		}
		names := result.Omitted
		for _, tool := range result.Tools {
			names = append(names, tool.Name)
		}
		if want != "" && !slices.Contains(names, want) && !strings.Contains(string(raw), `"`+want+`"`) {
			t.Errorf("%q lacks %s: %s", query, want, raw)
		}
		if len(raw) > searchResultBudget+4<<10 {
			t.Errorf("%q result is %d bytes", query, len(raw))
		}
	}
}
