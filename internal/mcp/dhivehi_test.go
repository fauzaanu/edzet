package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/dhivehi"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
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
	WirePlugins(w, pm, sm)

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

	// 1. Off by default: Dhivehi tools are absent from tools/list, Search Mode,
	// and direct calls via edzet_call_tool return a clean disabled-plugin error.
	if pm.IsEnabled(plugins.Dhivehi) {
		t.Fatal("expected dhivehi-thaana plugin to start disabled")
	}
	fullDisabledSess := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	disabledCat := catalog(t, fullDisabledSess)
	for _, name := range dhivehiToolNames {
		if _, ok := disabledCat[name]; ok {
			t.Fatalf("expected %s to be hidden from tools/list while plugin is disabled", name)
		}
	}

	searchSess := overHTTP(t, loop.URL, loop.Token)
	var hiddenCatRes searchToolsResult
	if err := json.Unmarshal(successful(t, searchSess, "search_tools", `{"category":"Dhivehi language"}`), &hiddenCatRes); err != nil {
		t.Fatal(err)
	}
	if hiddenCatRes.TotalTools != 0 {
		t.Fatalf("expected 0 tools in dhivehi language category while disabled, got %+v", hiddenCatRes)
	}
	for _, tc := range []struct {
		name string
		args string
	}{
		{"edzet_lookup_dhivehi", `{"word":"ރަށަށް"}`},
		{"edzet_search_dhivehi_dictionary", `{"query":"island"}`},
		{"edzet_check_dhivehi", `{"text":"ދިވެހި ދވެހި"}`},
	} {
		msg := errorText(t, call(t, searchSess, "call_tool", viaCallTool(tc.name, tc.args)))
		if !strings.Contains(msg, "turned off") {
			t.Fatalf("expected disabled-plugin error for %s, got %q", tc.name, msg)
		}
	}

	// 2. Enable dhivehi-thaana plugin: all 3 tools become discoverable and callable.
	if _, err := pm.SetEnabled(plugins.Dhivehi, true); err != nil {
		t.Fatalf("enable dhivehi plugin: %v", err)
	}

	fullEnabledSess := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	enabledCat := catalog(t, fullEnabledSess)
	for _, name := range dhivehiToolNames {
		if _, ok := enabledCat[name]; !ok {
			t.Fatalf("expected %s in tools/list when plugin is enabled", name)
		}
	}

	var catRes searchToolsResult
	if err := json.Unmarshal(successful(t, searchSess, "search_tools", `{"category":"Dhivehi language"}`), &catRes); err != nil {
		t.Fatal(err)
	}
	if catRes.TotalTools != 3 {
		t.Fatalf("expected 3 tools in dhivehi language category, got %+v", catRes)
	}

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

	// 3. Read-only run grant must still allow all 3 Dhivehi tools while enabled.
	roAccess, revoke := loop.Grant(ctx, true, nil, nil)
	defer revoke()
	roSess := overHTTP(t, loop.URL+"?mode=full", roAccess.Token)
	roCat := catalog(t, roSess)
	for _, name := range dhivehiToolNames {
		if _, ok := roCat[name]; !ok {
			t.Fatalf("expected read-only grant to include %s", name)
		}
	}

	// 4. Disabling dhivehi-thaana hides and refuses all 3 tools immediately.
	// Also verify a long-lived full-mode session (as in stdio) refuses calls after disable.
	longLivedSrv := newServerWithDhivehi(w, exports, pm, sm, dm, ModeFull)
	clientT, serverT := sdk.NewInMemoryTransports()
	if _, err := longLivedSrv.Connect(ctx, serverT, nil); err != nil {
		t.Fatal(err)
	}
	longLivedClient := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1.0"}, nil)
	longLivedSess, err := longLivedClient.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer longLivedSess.Close()

	if _, err := pm.SetEnabled(plugins.Dhivehi, false); err != nil {
		t.Fatalf("disable dhivehi plugin: %v", err)
	}
	reDisabledCat := catalog(t, overHTTP(t, loop.URL+"?mode=full", loop.Token))
	for _, name := range dhivehiToolNames {
		if _, ok := reDisabledCat[name]; ok {
			t.Fatalf("expected %s to be removed from tools/list after disable", name)
		}
	}
	var reHiddenCatRes searchToolsResult
	if err := json.Unmarshal(successful(t, searchSess, "search_tools", `{"category":"Dhivehi language"}`), &reHiddenCatRes); err != nil {
		t.Fatal(err)
	}
	if reHiddenCatRes.TotalTools != 0 {
		t.Fatalf("expected 0 tools after disabling plugin, got %+v", reHiddenCatRes)
	}
	if msg := errorText(t, call(t, searchSess, "call_tool", viaCallTool("edzet_lookup_dhivehi", `{"word":"ރަށް"}`))); !strings.Contains(msg, "turned off") {
		t.Fatalf("expected disabled-plugin error after disable, got %q", msg)
	}
	if msg := errorText(t, call(t, longLivedSess, "lookup_dhivehi", `{"word":"ރަށް"}`)); !strings.Contains(msg, "turned off") {
		t.Fatalf("expected long-lived full-mode call to fail after disable, got %q", msg)
	}
}
