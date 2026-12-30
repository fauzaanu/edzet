package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/skills"
)

type mockSkillMarketplace struct {
	registries  []skills.Registry
	browseFn    func(ctx context.Context, spec, query string, refresh bool) (skills.Catalog, error)
	previewFn   func(ctx context.Context, repo, ref, doc string) (skills.RemotePreview, error)
	installFn   func(ctx context.Context, repo, ref, doc string, overwrite bool) (skills.SkillDetail, error)
	realCatalog *skills.Marketplace
}

func (m *mockSkillMarketplace) ListSkillRegistries() ([]skills.Registry, error) {
	if m.registries != nil {
		return m.registries, nil
	}
	return m.realCatalog.ListSkillRegistries()
}

func (m *mockSkillMarketplace) BrowseSkillRegistry(ctx context.Context, spec, query string, refresh bool) (skills.Catalog, error) {
	if m.browseFn != nil {
		return m.browseFn(ctx, spec, query, refresh)
	}
	return m.realCatalog.BrowseSkillRegistry(ctx, spec, query, refresh)
}

func (m *mockSkillMarketplace) PreviewRemoteSkill(ctx context.Context, repo, ref, doc string) (skills.RemotePreview, error) {
	if m.previewFn != nil {
		return m.previewFn(ctx, repo, ref, doc)
	}
	return m.realCatalog.PreviewRemoteSkill(ctx, repo, ref, doc)
}

func (m *mockSkillMarketplace) InstallRemoteSkill(ctx context.Context, repo, ref, doc string, overwrite bool) (skills.SkillDetail, error) {
	if m.installFn != nil {
		return m.installFn(ctx, repo, ref, doc, overwrite)
	}
	return m.realCatalog.InstallRemoteSkill(ctx, repo, ref, doc, overwrite)
}

func TestSkillDiscoveryPreviewInstallAndOfflineFallback(t *testing.T) {
	loop, _, _, sm, _ := hybridLoopback(t)
	realMarket := skills.NewMarketplace(sm)
	mock := &mockSkillMarketplace{
		realCatalog: realMarket,
		registries: []skills.Registry{
			{ID: workEssentialsRegistryID, Repo: workEssentialsRegistryID, Kind: "curated", Label: "Work Essentials", Curated: true},
			{ID: skillsShRegistryID, Kind: "directory", Label: "skills.sh", Curated: true},
			{ID: "org/curated-skills", Repo: "org/curated-skills", Ref: "HEAD", Kind: "github", Label: "Curated", Curated: true},
		},
		browseFn: func(ctx context.Context, spec, query string, refresh bool) (skills.Catalog, error) {
			switch spec {
			case workEssentialsRegistryID:
				return realMarket.BrowseSkillRegistry(ctx, spec, query, refresh)
			case skillsShRegistryID:
				return skills.Catalog{
					Skills: []skills.RemoteSkill{{
						Kind:        "directory",
						Name:        "financial-modeling",
						Description: "Three-statement financial model checklist",
						Repo:        "acme/fin-skills",
						Ref:         "HEAD",
						Path:        "skills-sh:financial-modeling",
						Installs:    420,
					}},
				}, nil
			default:
				return skills.Catalog{}, &model.Error{Code: model.ErrUnavailable, Message: "GitHub is unreachable"}
			}
		},
	}
	loop.setMarketplace(mock)

	ctx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{SkillMode: ai.SkillModeAuto})
	access, revoke := loop.Grant(ctx, false, nil, func(ai.Event) {})
	defer revoke()
	session := overHTTP(t, access.URL, access.Token)

	// 1. Discover Work Essentials offline (no query, source=essentials).
	var ess discoverSkillsResult
	if err := json.Unmarshal(successful(t, session, "call_tool", `{"name":"edzet_discover_skills","arguments":{"source":"essentials","limit":5}}`), &ess); err != nil {
		t.Fatal(err)
	}
	if len(ess.Items) != 5 || ess.Total < 5 || ess.Offline {
		t.Fatalf("essentials discover = %+v", ess)
	}

	// 2. Discover across all sources with a query: returns Work Essentials + skills.sh + offline notice for unreachable curated repo.
	var combined discoverSkillsResult
	if err := json.Unmarshal(successful(t, session, "call_tool", `{"name":"edzet_discover_skills","arguments":{"query":"executive"}}`), &combined); err != nil {
		t.Fatal(err)
	}
	if !combined.Offline || combined.Notice == "" {
		t.Fatalf("expected offline notice when curated repo is unreachable: %+v", combined)
	}
	hasEssential := slices.ContainsFunc(combined.Items, func(it discoverableSkillItem) bool { return it.Name == "executive-briefs" && it.Source == "essentials" })
	hasDirectory := slices.ContainsFunc(combined.Items, func(it discoverableSkillItem) bool { return it.Name == "financial-modeling" && it.Source == "skills.sh" })
	if !hasEssential || !hasDirectory {
		t.Fatalf("expected both Work Essentials and skills.sh hits: %+v", combined.Items)
	}

	// 3. Preview a Work Essentials skill by shorthand slug id.
	var preview skills.RemotePreview
	if err := json.Unmarshal(successful(t, session, "call_tool", `{"name":"edzet_preview_discoverable_skill","arguments":{"id":"executive-briefs"}}`), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Card.Name != "executive-briefs" || strings.TrimSpace(preview.Detail.Body) == "" {
		t.Fatalf("unexpected preview: %+v", preview)
	}

	// 4. Install the Work Essentials skill into Edzet's user skills directory.
	var installed skills.SkillDetail
	if err := json.Unmarshal(successful(t, session, "call_tool", `{"name":"edzet_install_discoverable_skill","arguments":{"id":"executive-briefs"}}`), &installed); err != nil {
		t.Fatal(err)
	}
	if installed.Skill.Name != "executive-briefs" || installed.Skill.Source != skills.SourceUser || strings.TrimSpace(installed.Body) == "" {
		t.Fatalf("unexpected installed skill: %+v", installed)
	}

	// 5. Re-installing without overwrite conflicts; with overwrite=true succeeds.
	if conflict := call(t, session, "call_tool", `{"name":"edzet_install_discoverable_skill","arguments":{"id":"executive-briefs"}}`); !conflict.IsError {
		t.Fatal("expected duplicate install without overwrite to fail")
	}
	if err := json.Unmarshal(successful(t, session, "call_tool", `{"name":"edzet_install_discoverable_skill","arguments":{"id":"executive-briefs","overwrite":true}}`), &installed); err != nil {
		t.Fatal(err)
	}
}

func TestSkillDiscoveryGuardrailsManualReadOnlyAndToggle(t *testing.T) {
	loop, w, _, _, _ := hybridLoopback(t)

	// 1. Read-only run can discover and preview, but cannot install.
	roCtx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{SkillMode: ai.SkillModeAuto})
	roAccess, roRevoke := loop.Grant(roCtx, true, nil, func(ai.Event) {})
	defer roRevoke()
	roSession := overHTTP(t, roAccess.URL, roAccess.Token)
	successful(t, roSession, "call_tool", `{"name":"edzet_discover_skills","arguments":{"source":"essentials"}}`)
	successful(t, roSession, "call_tool", `{"name":"edzet_preview_discoverable_skill","arguments":{"id":"executive-briefs"}}`)
	if txt := errorText(t, call(t, roSession, "call_tool", `{"name":"edzet_install_discoverable_skill","arguments":{"id":"executive-briefs"}}`)); !strings.Contains(txt, "read-only") {
		t.Fatalf("read-only install should fail with read-only error, got: %s", txt)
	}

	// 2. Manual skill mode hides and refuses all 3 skill discovery tools.
	manualCtx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{SkillMode: ai.SkillModeManual})
	manualAccess, manualRevoke := loop.Grant(manualCtx, false, nil, func(ai.Event) {})
	defer manualRevoke()
	manualSession := overHTTP(t, manualAccess.URL, manualAccess.Token)
	for _, name := range skillDiscoveryTools {
		if slices.Contains(found(t, manualSession, `{"category":"skills"}`), name) {
			t.Fatalf("manual mode exposed %s in search_tools", name)
		}
		if txt := errorText(t, call(t, manualSession, "call_tool", `{"name":"`+name+`","arguments":{}}`)); !strings.Contains(txt, "Manual mode") {
			t.Fatalf("manual mode %s error = %s", name, txt)
		}
	}

	// 3. Auto skill mode: initially visible; toggling aiAllowSkillDiscovery=false hides & refuses live!
	autoCtx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{SkillMode: ai.SkillModeAuto})
	autoAccess, autoRevoke := loop.Grant(autoCtx, false, nil, func(ai.Event) {})
	defer autoRevoke()
	autoSession := overHTTP(t, autoAccess.URL, autoAccess.Token)
	for _, name := range skillDiscoveryTools {
		if !slices.Contains(found(t, autoSession, `{"category":"skills"}`), name) {
			t.Fatalf("auto mode missing %s when aiAllowSkillDiscovery=true", name)
		}
	}

	// AI runs cannot self-modify ai* settings via edzet_update_settings.
	{
		txt := errorText(t, call(t, autoSession, "call_tool", `{"name":"edzet_update_settings","arguments":{"updates":[{"key":"aiAllowSkillDiscovery","value":false,"version":0}]}}`))
		var dom model.Error
		if err := json.Unmarshal([]byte(txt), &dom); err != nil || !strings.Contains(dom.Message, "Settings → Agents & Chat") {
			t.Fatalf("AI run should not be able to modify ai* settings: %s", txt)
		}
	}

	// User disables aiAllowSkillDiscovery in Settings -> takes effect immediately on live grant!
	if _, err := w.UpdateSettings(t.Context(), []model.SettingUpdate{
		{Key: model.SettingAIAllowSkillDiscovery, Value: json.RawMessage(`false`), Version: 0},
	}); err != nil {
		t.Fatal(err)
	}
	fullDisabled := catalog(t, overHTTP(t, autoAccess.URL+"?mode=full", autoAccess.Token))
	for _, name := range skillDiscoveryTools {
		if fullDisabled[name] != "" {
			t.Fatalf("full tools/list still listed %s after disabling aiAllowSkillDiscovery", name)
		}
		if slices.Contains(found(t, autoSession, `{"category":"skills"}`), name) {
			t.Fatalf("search_tools still listed %s after disabling aiAllowSkillDiscovery", name)
		}
		txt := errorText(t, call(t, autoSession, "call_tool", `{"name":"`+name+`","arguments":{}}`))
		var dom model.Error
		if err := json.Unmarshal([]byte(txt), &dom); err != nil || !strings.Contains(dom.Message, skillDiscoveryDisabledMessage) {
			t.Fatalf("disabled %s error = %s", name, txt)
		}
	}
}

func TestToolCallLimitEnforcementMainAndSubagent(t *testing.T) {
	loop, w, _, _, _ := hybridLoopback(t)

	// Configure main limit = 2, subagent limit = 1.
	if _, err := w.UpdateSettings(t.Context(), []model.SettingUpdate{
		{Key: model.SettingAIMaxToolCallsMain, Value: json.RawMessage(`2`), Version: 0},
		{Key: model.SettingAIMaxToolCallsSubagent, Value: json.RawMessage(`1`), Version: 0},
	}); err != nil {
		t.Fatal(err)
	}

	// Main-agent grant (Depth=0): 2 calls succeed, 3rd returns structured limit error.
	mainCtx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{Depth: 0, RunID: "main-1"})
	mainAccess, mainRevoke := loop.Grant(mainCtx, false, nil, func(ai.Event) {})
	defer mainRevoke()
	mainSession := overHTTP(t, mainAccess.URL, mainAccess.Token)

	successful(t, mainSession, "list_documents", `{}`)
	successful(t, mainSession, "list_folders", `{}`)
	limitErr := errorText(t, call(t, mainSession, "list_documents", `{}`))
	if !strings.Contains(limitErr, "main-agent") || !strings.Contains(limitErr, "2") || !strings.Contains(limitErr, "summarize") {
		t.Fatalf("unexpected main tool call limit error: %s", limitErr)
	}

	// Raising limit live (to 0 = unlimited) unblocks immediately on the same run.
	if _, err := w.UpdateSettings(t.Context(), []model.SettingUpdate{
		{Key: model.SettingAIMaxToolCallsMain, Value: json.RawMessage(`0`), Version: 1},
	}); err != nil {
		t.Fatal(err)
	}
	successful(t, mainSession, "list_documents", `{}`)

	// Sub-agent grant (Depth=1): 1 call succeeds, 2nd returns sub-agent limit error.
	subCtx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{Depth: 1, RunID: "sub-1"})
	subAccess, subRevoke := loop.Grant(subCtx, false, nil, func(ai.Event) {})
	defer subRevoke()
	subSession := overHTTP(t, subAccess.URL, subAccess.Token)

	successful(t, subSession, "list_documents", `{}`)
	subErr := errorText(t, call(t, subSession, "list_folders", `{}`))
	if !strings.Contains(subErr, "sub-agent") || !strings.Contains(subErr, "1") || !strings.Contains(subErr, "summarize") {
		t.Fatalf("unexpected sub-agent tool call limit error: %s", subErr)
	}

	// Verify offline skills.sh fallback when network fails on source="skills.sh".
	loop.setMarketplace(&mockSkillMarketplace{
		browseFn: func(context.Context, string, string, bool) (skills.Catalog, error) {
			return skills.Catalog{}, errors.New("offline")
		},
	})
	offlineAccess, offlineRevoke := loop.Grant(ai.WithGrantOptions(t.Context(), ai.GrantOptions{SkillMode: ai.SkillModeAuto}), false, nil, func(ai.Event) {})
	defer offlineRevoke()
	offlineSession := overHTTP(t, offlineAccess.URL, offlineAccess.Token)
	var res discoverSkillsResult
	if err := json.Unmarshal(successful(t, offlineSession, "call_tool", `{"name":"edzet_discover_skills","arguments":{"source":"skills.sh","query":"test"}}`), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Offline || !strings.Contains(res.Notice, "unreachable") {
		t.Fatalf("expected offline notice for skills.sh error: %+v", res)
	}
}
