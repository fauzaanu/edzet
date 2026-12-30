package skills

import (
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"edzet/internal/model"
)

const testDoc = "packs/guide/skills.md"
const testRaw = "---\nname: field-guide\ndescription: Notes from the field\nlicense: MIT\nmetadata:\n  author: Local\nextra: keep\n---\n\nInstructions.\n"

func gitBlob(name, data string) gitFile {
	return gitFile{Path: name, Mode: "100644", Type: "blob", Size: int64(len(data)), SHA: fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(data), data))))}
}

func testMarket(t *testing.T, serve http.HandlerFunc) *Marketplace {
	t.Helper()
	server := httptest.NewTLSServer(serve)
	t.Cleanup(server.Close)
	market := NewMarketplace(NewManager(t.TempDir(), nil, nil))
	market.client = server.Client()
	market.api, market.raw, market.directory = server.URL, server.URL, server.URL
	return market
}

func TestRegistryManagement(t *testing.T) {
	t.Parallel()
	m := NewMarketplace(NewManager(t.TempDir(), nil, nil))
	list, err := m.ListSkillRegistries()
	if err != nil || len(list) < 7 || list[0].ID != "edzet-work-essentials" || list[0].Kind != "curated" || list[1].ID != "skills-sh" || list[1].Kind != "directory" {
		t.Fatal(list, err)
	}
	repos := map[string]bool{}
	for _, reg := range list {
		if !reg.Curated || reg.Repo == "anthropics/skills" || reg.Repo == "vercel-labs/agent-skills" {
			t.Fatal(reg)
		}
		if reg.Kind == "github" {
			repos[reg.Repo] = true
		}
	}
	for _, repo := range []string{"anthropics/knowledge-work-plugins", "claude-office-skills/skills", "Imbad0202/academic-research-skills", "Master-cai/Research-Paper-Writing-Skills", "K-Dense-AI/scientific-agent-skills"} {
		if !repos[repo] {
			t.Errorf("missing %s", repo)
		}
	}
	if err = m.RemoveSkillRegistry(list[0].ID); err == nil {
		t.Fatal("removed curated registry")
	}
	for _, input := range []string{"owner/repo", "owner/repo@release/v1", "https://github.com/owner/repo/tree/main/packs/guide"} {
		reg, err := m.AddSkillRegistry(input, "Custom")
		if err != nil || reg.Repo != "owner/repo" || reg.ID != input {
			t.Fatal(reg, err)
		}
		saved, err := NewMarketplace(m.manager).ListSkillRegistries()
		if err != nil || len(saved) != len(list)+1 || saved[len(list)] != reg {
			t.Fatal(saved, err)
		}
		if err = m.RemoveSkillRegistry(reg.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"http://github.com/me/repo", "https://github.com:80/me/repo", "https://github.com.evil/me/repo", "https://a@github.com/me/repo", "https://github.com/me/repo?token=x", "me/repo@../escape", "me/repo@", "a/..", "a/repo/sub", "file:///temp", "https://github.com/owner/repo/tree/ref/a/../b", "https://github.com/o/r/tree/main/%2e%2e"} {
		if _, err = m.AddSkillRegistry(bad, ""); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestMarketDiscoveryCachePreviewAndInstall(t *testing.T) {
	t.Parallel()
	var calls, version atomic.Int32
	var offline, broken atomic.Bool
	const ref = "main"
	const repo = "owner/repo"
	const spec = "https://github.com/owner/repo/tree/main/packs"
	const companion = "packs/guide/references/info.md"
	ctx := t.Context()
	m := testMarket(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("expected anonymous read")
		}
		if offline.Load() {
			w.WriteHeader(429)
			return
		}
		data := fmt.Sprintf("Example %d", version.Load())
		switch r.URL.Path {
		case "/repos/owner/repo/git/trees/main":
			if r.URL.Query().Get("recursive") != "1" {
				t.Error("missing recursive flag")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": []gitFile{gitBlob(testDoc, testRaw), gitBlob(companion, data), gitBlob("packs/guide/assets/image.bin", "\x00\xff"), gitBlob("packs/guide/scripts/run.sh", "no"), gitBlob("other/SKILL.md", "irrelevant"), gitBlob("packs/invalid/SKILL.md", "missing frontmatter")}})
		case "/owner/repo/main/" + testDoc:
			fmt.Fprint(w, testRaw)
		case "/owner/repo/main/" + companion:
			if broken.Load() {
				data = "changed since preview"
			}
			fmt.Fprint(w, data)
		case "/owner/repo/main/packs/guide/assets/image.bin":
			fmt.Fprint(w, "\x00\xff")
		case "/owner/repo/main/packs/invalid/SKILL.md":
			fmt.Fprint(w, "missing frontmatter")
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	cat, err := m.BrowseSkillRegistry(ctx, spec, "FIELD", false)
	if err != nil || cat.FromCache || len(cat.Skills) != 1 || cat.Skills[0].CompanionFiles != 2 || cat.Skills[0].Installed {
		t.Fatal(cat, err)
	}
	count := calls.Load()
	cat, err = m.BrowseSkillRegistry(ctx, spec, "nothing", false)
	if err != nil || !cat.FromCache || len(cat.Skills) != 0 || calls.Load() != count {
		t.Fatal(cat, err)
	}
	offline.Store(true)
	cat, err = m.BrowseSkillRegistry(ctx, spec, "", true)
	if err != nil || !cat.FromCache || !strings.Contains(cat.CacheNotice, "rate limited") || len(cat.Skills) != 1 {
		t.Fatal(cat, err)
	}
	preview, err := NewMarketplace(m.manager).PreviewRemoteSkill(ctx, repo, ref, testDoc)
	if err != nil || preview.Detail.Raw != testRaw || len(preview.Detail.Files) != 2 || preview.RepoURL != "https://github.com/owner/repo" || preview.Detail.Skill.Metadata["author"] != "Local" {
		t.Fatal(preview, err)
	}
	offline.Store(false)
	detail, err := m.InstallRemoteSkill(ctx, repo, ref, testDoc, false)
	if err != nil {
		t.Fatal(err)
	}
	md := detail.Skill.Metadata
	if !detail.Skill.Enabled || !detail.Skill.Editable || md["edzet-source-repo"] != repo || md["edzet-source-ref"] != ref || md["edzet-source-path"] != testDoc || md["author"] != "Local" || !strings.Contains(detail.Raw, "extra: keep") {
		t.Fatal(detail)
	}
	if text, err := m.manager.ReadFile("field-guide", "references/info.md"); err != nil || text != "Example 0" {
		t.Fatal(text, err)
	}
	if data, err := os.ReadFile(filepath.Join(m.manager.dataDir, "skills", "field-guide", "assets", "image.bin")); err != nil || string(data) != "\x00\xff" {
		t.Fatal(data, err)
	}
	if _, err = m.InstallRemoteSkill(ctx, repo, ref, testDoc, false); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
	version.Store(1)
	cat, err = m.BrowseSkillRegistry(ctx, spec, "", true)
	if err != nil || !cat.Skills[0].Installed || !cat.Skills[0].UpdateAvailable || cat.Skills[0].InstalledSource != SourceUser {
		t.Fatal(cat, err)
	}
	broken.Store(true)
	if _, err = m.InstallRemoteSkill(ctx, repo, ref, testDoc, true); err == nil {
		t.Fatal("accepted modified companion")
	}
	if text, err := m.manager.ReadFile("field-guide", "references/info.md"); err != nil || text != "Example 0" {
		t.Fatal("failed update changed disk", text, err)
	}
	broken.Store(false)
	if _, err = m.manager.Toggle("field-guide", false); err != nil {
		t.Fatal(err)
	}
	if detail, err = m.InstallRemoteSkill(ctx, repo, ref, testDoc, true); err != nil || !detail.Skill.Enabled {
		t.Fatal(detail, err)
	}
	if text, err := m.manager.ReadFile("field-guide", "references/info.md"); err != nil || text != "Example 1" {
		t.Fatal(text, err)
	}
	cat, err = m.BrowseSkillRegistry(ctx, spec, "", false)
	if err != nil || cat.Skills[0].UpdateAvailable {
		t.Fatal(cat, err)
	}
}

func TestMarketRejectsUnsafeEntriesAndDownloads(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, rel, mode string
		size            int64
	}{
		{"traversal", "references/../../escape", "100644", 2},
		{"hidden", "assets/.secret", "100644", 2},
		{"link", "references/link", "120000", 2},
		{"executable", "assets/script", "100755", 2},
		{"large", "assets/big", "100644", maxAssetBytes + 1},
		{"oversized response", "assets/big", "100644", 2},
		{"doc", "", "100644", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testMarket(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/repos/") {
					tree := []gitFile{gitBlob(testDoc, testRaw)}
					if tc.rel != "" {
						tree = append(tree, gitFile{Path: "packs/guide/" + tc.rel, Type: "blob", Mode: tc.mode, Size: tc.size})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"tree": tree})
				} else if strings.HasSuffix(r.URL.Path, testDoc) && tc.name != "doc" {
					fmt.Fprint(w, testRaw)
				} else {
					_, _ = w.Write(make([]byte, maxAssetBytes+1))
				}
			})
			if _, err := m.InstallRemoteSkill(t.Context(), "owner/repo", "main", testDoc, false); err == nil {
				t.Fatal("unsafe skill installed")
			}
			if _, ok := skillNamed(t, m.manager, "field-guide"); ok {
				t.Fatal("partially installed")
			}
		})
	}
	m := testMarket(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "https://invalid.example", 302)
			return
		}
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	if _, err := m.fetch(t.Context(), m.api+"/redirect", 256); err == nil {
		t.Fatal("followed redirect")
	}
	if _, err := m.fetch(t.Context(), "http://example.org", 256); err == nil {
		t.Fatal("accepted HTTP")
	}
	for _, doc := range []string{"../SKILL.md", "a/../SKILL.md", "/a/SKILL.md", "assets/other", "x\\SKILL.md"} {
		if _, err := m.PreviewRemoteSkill(t.Context(), "owner/repo", "main", doc); err == nil {
			t.Fatal(doc)
		}
	}
}

func TestRemoteCompanionLimits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		count int
		size  int64
	}{
		{maxRemoteFiles + 1, 1}, {maxBundleBytes/maxAssetBytes + 1, maxAssetBytes},
	} {
		files := make([]gitFile, tc.count)
		for i := range files {
			files[i] = gitFile{Type: "blob", Mode: "100644", Size: tc.size, Path: fmt.Sprintf("assets/%d", i)}
		}
		if _, err := companions(files[:tc.count-1], "SKILL.md"); err != nil {
			t.Fatal(err)
		}
		if _, err := companions(files, "SKILL.md"); !errors.Is(err, errOversize) {
			t.Fatalf("accepted %d files of size %d", tc.count, tc.size)
		}
	}
}

func TestWorkEssentialsOffline(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m := testMarket(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Error("offline skills requested the network")
		w.WriteHeader(503)
	})
	var events []ChangedEvent
	m.manager = NewManager(t.TempDir(), nil, func(event ChangedEvent) { events = append(events, event) })
	cat, err := m.BrowseSkillRegistry(ctx, essentialsID, "", true)
	want := []string{"language-fundamentals", "web-research-methodology", "executive-briefs", "meeting-notes-actions", "spreadsheet-modeling", "data-storytelling", "presentation-storytelling", "editorial-copyediting", "academic-literature-review", "project-proposals"}
	if err != nil || cat.FromCache || len(cat.Skills) != len(want) {
		t.Fatal(cat, err)
	}
	for i, card := range cat.Skills {
		if card.Name != want[i] || card.Kind != "curated" || card.Category == "" || card.Title == "" || card.Installed {
			t.Fatal(card)
		}
		preview, err := m.PreviewRemoteSkill(ctx, card.Repo, card.Ref, card.Path)
		if err != nil || preview.Card != card || preview.RepoURL != "" || len(preview.Detail.Body) < 1000 {
			t.Fatal(card, err)
		}
		detail, err := m.InstallRemoteSkill(ctx, card.Repo, card.Ref, card.Path, false)
		if err != nil || !detail.Skill.Enabled || detail.Skill.Metadata["edzet-source-repo"] != essentialsID || detail.Body != preview.Detail.Body {
			t.Fatal(card, err)
		}
		data, err := os.ReadFile(filepath.Join(m.manager.dataDir, "skills", card.Name, DefaultFilename))
		if err != nil || string(data) != detail.Raw {
			t.Fatal(card, err)
		}
		if skill, ok := skillNamed(t, m.manager, card.Name); !ok || skill.Source != SourceUser {
			t.Fatal(card)
		}
		if len(events) != i+1 || events[i] != (ChangedEvent{Operation: "install", Name: card.Name}) {
			t.Fatal(events)
		}
		if _, err = m.InstallRemoteSkill(ctx, card.Repo, card.Ref, card.Path, false); !errors.Is(err, model.ErrConflict) {
			t.Fatal(err)
		}
	}
	filtered, err := m.BrowseSkillRegistry(ctx, essentialsID, "Writing & Language", false)
	if err != nil || len(filtered.Skills) != 2 || !filtered.Skills[0].Installed || filtered.Skills[0].UpdateAvailable {
		t.Fatal(filtered, err)
	}
	if _, err := m.InstallRemoteSkill(ctx, essentialsID, "", "../SKILL.md", true); err == nil {
		t.Fatal("accepted unknown skill")
	}
}

func TestDirectorySearchPreviewInstall(t *testing.T) {
	t.Parallel()
	const doc = "plugins/research/skills/field-guide/SKILL.md"
	const file = "plugins/research/skills/field-guide/references/info.md"
	const query = "writing & research"
	var offline atomic.Bool
	var trees atomic.Int32
	ctx := t.Context()
	m := testMarket(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("expected anonymous read")
		}
		if offline.Load() {
			w.WriteHeader(429)
			return
		}
		switch r.URL.Path {
		case "/api/search":
			q := r.URL.Query()
			if q.Get("limit") != "40" || (q.Get("q") != query && q.Get("q") != "web research") {
				t.Error(q)
			}
			fmt.Fprint(w, `{"skills":[
				{"id":"owner/repo/field-guide","source":"owner/repo","skillId":"field-guide","name":"Field Guide","installs":12432},
				{"source":"owner/repo","skillId":"field-guide","name":"duplicate"},
				{"source":"other/repo","name":"field-guide"},
				{"source":"bad/repo@ref","skillId":"skip"},
				{"source":"owner/repo","skillId":"../bad"}
			]}`)
		case "/repos/owner/repo/git/trees/HEAD":
			trees.Add(1)
			tree := []gitFile{gitBlob(doc, testRaw), gitBlob(file, "Evidence"), gitBlob("other/SKILL.md", "unrelated")}
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": tree})
		case "/owner/repo/HEAD/" + doc:
			fmt.Fprint(w, testRaw)
		case "/owner/repo/HEAD/" + file:
			fmt.Fprint(w, "Evidence")
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	})
	if _, err := m.BrowseSkillRegistry(ctx, directoryID, "", false); err != nil {
		t.Fatal(err)
	}
	cat, err := m.BrowseSkillRegistry(ctx, directoryID, query, false)
	if err != nil || len(cat.Skills) != 2 || trees.Load() != 0 {
		t.Fatal(cat, err)
	}
	card := cat.Skills[0]
	if card.Name != "Field Guide" || card.Repo != "owner/repo" || card.Installs != 12432 || card.Kind != "directory" {
		t.Fatal(card)
	}
	p, err := m.PreviewRemoteSkill(ctx, card.Repo, card.Ref, card.Path)
	if err != nil || p.Card.Path != doc || p.Detail.Raw != testRaw || len(p.Detail.Files) != 1 {
		t.Fatal(p, err)
	}
	if data, err := m.ReadRemoteSkillFile(ctx, card.Repo, card.Ref, p.Card.Path, "references/info.md"); err != nil || data != "Evidence" {
		t.Fatal(data, err)
	}
	if _, err := m.ReadRemoteSkillFile(ctx, card.Repo, card.Ref, p.Card.Path, "../escape"); err == nil {
		t.Fatal("accepted traversal")
	}
	for i, location := range []string{card.Path, p.Card.Path} {
		detail, err := m.InstallRemoteSkill(ctx, card.Repo, card.Ref, location, i > 0)
		if err != nil || detail.Skill.Metadata["edzet-source-path"] != doc || detail.Skill.Metadata["edzet-source-repo"] != card.Repo || trees.Load() != 1 {
			t.Fatal(detail, err)
		}
	}
	if data, err := m.manager.ReadFile("field-guide", "references/info.md"); err != nil || data != "Evidence" {
		t.Fatal(data, err)
	}
	offline.Store(true)
	cat, err = m.BrowseSkillRegistry(ctx, directoryID, query, true)
	if err != nil || !cat.FromCache || !strings.Contains(cat.CacheNotice, "skills.sh") || len(cat.Skills) != 2 || !cat.Skills[0].Installed || cat.Skills[1].Installed {
		t.Fatal(cat, err)
	}
	if _, err = m.BrowseSkillRegistry(ctx, directoryID, "uncached", false); !errors.Is(err, model.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err = m.PreviewRemoteSkill(ctx, card.Repo, card.Ref, card.Path); err != nil {
		t.Fatal(err)
	}
}

func TestDirectoryInvalidResponsesAndAmbiguity(t *testing.T) {
	t.Parallel()
	m := testMarket(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search":
			fmt.Fprint(w, `{"error":"invalid response"}`)
		case "/repos/owner/repo/git/trees/HEAD":
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": []gitFile{gitBlob("a/guide/SKILL.md", testRaw), gitBlob("b/guide/SKILL.md", testRaw)}})
		default:
			t.Error(r.URL.Path)
		}
	})
	if _, err := m.BrowseSkillRegistry(t.Context(), directoryID, "writing", false); err == nil {
		t.Fatal("accepted malformed response")
	}
	for _, id := range []string{"guide", "missing", "../escape", "bad:name:tail"} {
		if _, err := m.InstallRemoteSkill(t.Context(), "owner/repo", "HEAD", directoryPrefix+id, false); err == nil {
			t.Fatal(id)
		}
	}
}

func TestMarketplacePreservesStructuredMetadata(t *testing.T) {
	t.Parallel()
	raw := strings.Replace(testRaw, "  author: Local", "  author: Local\n  related_skills: [reading, writing]\n  review:\n    status: active", 1)
	m := testMarket(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": []gitFile{gitBlob(testDoc, raw)}})
			return
		}
		fmt.Fprint(w, raw)
	})
	detail, err := m.InstallRemoteSkill(t.Context(), "owner/repo", "HEAD", testDoc, false)
	if err != nil || detail.Skill.Metadata["author"] != "Local" || !strings.Contains(detail.Raw, "[reading, writing]") || !strings.Contains(detail.Raw, "status: active") {
		t.Fatal(detail, err)
	}
	if _, ok := detail.Skill.Metadata["related_skills"]; ok {
		t.Fatal("structured value in scalar index")
	}
}

func TestMultilingualSkillDescriptionLimit(t *testing.T) {
	t.Parallel()
	description := strings.Repeat("ދި", 512)
	raw, err := renderSkillDocument("research", description, "", "", nil, nil, "Read the sources.")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parseSkillDocument(raw); err != nil {
		t.Fatal(err)
	}
	if _, err = parseSkillDocument(strings.Replace(raw, description, description+"!", 1)); err == nil {
		t.Fatal("accepted a description over 1024 characters")
	}
}

func TestDirectoryFolderAndRootFallbacks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		locator, doc string
		mismatch     bool
	}{
		{"alias:field-guide", "collection/field-guide/SKILL.md", false},
		{"field-guide", "SKILL.md", false},
		{"unrelated", "SKILL.md", true},
	} {
		t.Run(tc.locator, func(t *testing.T) {
			m := testMarket(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/owner/repo/git/trees/HEAD":
					_ = json.NewEncoder(w).Encode(map[string]any{"tree": []gitFile{gitBlob(tc.doc, testRaw)}})
				case "/owner/repo/HEAD/" + tc.doc:
					fmt.Fprint(w, testRaw)
				default:
					t.Error(r.URL.Path)
				}
			})
			detail, err := m.InstallRemoteSkill(t.Context(), "owner/repo", "HEAD", directoryPrefix+tc.locator, false)
			if (err != nil) != tc.mismatch || err == nil && detail.Skill.Metadata["edzet-source-path"] != tc.doc {
				t.Fatal(detail, err)
			}
		})
	}
}
