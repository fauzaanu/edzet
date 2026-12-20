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
	market.api, market.raw = server.URL, server.URL
	return market
}

func TestRegistryManagement(t *testing.T) {
	m := NewMarketplace(NewManager(t.TempDir(), nil, nil))
	list, err := m.ListSkillRegistries()
	if err != nil || len(list) < 2 || list[0].Repo != "anthropics/skills" || list[1].Repo != "vercel-labs/agent-skills" {
		t.Fatal(list, err)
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
