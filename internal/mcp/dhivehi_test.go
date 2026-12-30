package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"edzet/internal/app"
	"edzet/internal/dhivehi"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
)

func TestDhivehiMCPTools(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w := app.NewWorkspace(db, nil)
	if err := w.InitVault(ctx); err != nil {
		t.Fatal(err)
	}
	exports := app.NewExports(w, dir)
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)

	dm, err := dhivehi.NewManager(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dm.Close()

	pack := `[{"word":"ދިވެހި","pos":"ނަން","def_dv":"ދިވެހިރާއްޖޭގެ ބަސް","def_en":"Dhivehi"},{"word":"ރަށް","pos":"ނަން","def_dv":"ބިން","def_en":"island"}]`
	if _, err := dm.ImportPack(ctx, "test.json", []byte(pack)); err != nil {
		t.Fatal(err)
	}

	loop, err := StartLoopback(w, exports, pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()
	loop.SetDhivehi(dm)

	// 1. Search Mode: discover under "Dhivehi language" category.
	searchSess := overHTTP(t, loop.URL, loop.Token)
	var catRes searchToolsResult
	if err := json.Unmarshal(successful(t, searchSess, "search_tools", `{"category":"Dhivehi language"}`), &catRes); err != nil {
		t.Fatal(err)
	}
	if catRes.TotalTools != 3 {
		t.Fatalf("expected 3 tools in dhivehi language category, got %+v", catRes)
	}

	// 2. Call all 3 tools via edzet_call_tool.
	var lookupOut dhivehi.LookupResult
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_lookup_dhivehi", `{"word":"ރަށަށް"}`)), &lookupOut); err != nil {
		t.Fatal(err)
	}
	if !lookupOut.Found || lookupOut.MatchedLemma != "ރަށް" {
		t.Fatalf("unexpected lookup result: %+v", lookupOut)
	}

	var searchOut searchDhivehiResult
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_search_dhivehi_dictionary", `{"query":"island"}`)), &searchOut); err != nil {
		t.Fatal(err)
	}
	if !searchOut.DictionaryReady || len(searchOut.Entries) != 1 || searchOut.Entries[0].Word != "ރަށް" {
		t.Fatalf("unexpected search result: %+v", searchOut)
	}

	var checkOut dhivehi.CheckResult
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_check_dhivehi", `{"text":"ދިވެހި ދވެހި"}`)), &checkOut); err != nil {
		t.Fatal(err)
	}
	if checkOut.Summary.OrthographyIssues != 1 {
		t.Fatalf("expected 1 orthography issue, got %+v", checkOut)
	}

	// 3. Read-only run grant must still allow all 3 Dhivehi tools.
	roAccess, revoke := loop.Grant(ctx, true, nil, nil)
	defer revoke()
	roSess := overHTTP(t, loop.URL+"?mode=full", roAccess.Token)
	roCat := catalog(t, roSess)
	for _, name := range []string{"edzet_lookup_dhivehi", "edzet_search_dhivehi_dictionary", "edzet_check_dhivehi"} {
		if _, ok := roCat[name]; !ok {
			t.Fatalf("expected read-only grant to include %s", name)
		}
	}
}
