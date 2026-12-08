package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/store"
)

type hostFixture struct {
	host      *PluginHostService
	manager   *plugins.Manager
	workspace *app.Workspace
	projectID string
}

// newHost opens a vault and registers two enabled local plugins, alpha and
// beta, with different permissions.
func newHost(t *testing.T) hostFixture {
	t.Helper()
	ctx := t.Context()
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	workspace := app.NewWorkspace(db, nil)
	if err := workspace.InitVault(ctx); err != nil {
		t.Fatal(err)
	}
	folder, err := workspace.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	manager := plugins.NewManager(dir, nil)
	for id, permissions := range map[string]string{
		"alpha": `"storage","editor:read","editor:write","workspace:read","workspace:write","ui:chrome"`,
		"beta":  `"storage","editor:read","editor:write"`,
	} {
		source, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		manifest := `{"id":"` + id + `","name":"` + id + `","permissions":[` + permissions + `]}`
		for name, content := range map[string]string{"edzet-plugin.json": manifest, "index.js": "export function activate() {}\n"} {
			if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := manager.AddLocal(source); err != nil {
			t.Fatal(err)
		}
	}
	return hostFixture{host: NewPluginHostService(NewTestCoreGate(), manager, workspace), manager: manager,
		workspace: workspace, projectID: folder.Workspace.ID}
}

func (f hostFixture) token(t *testing.T, id string) string {
	t.Helper()
	session, err := f.manager.IssueSession(id)
	if err != nil {
		t.Fatal(err)
	}
	return session.Token
}

func unauthorized(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("%s: got %v, want unauthorized", what, err)
	}
}

func TestPluginHostTakesIdentityFromTheSession(t *testing.T) {
	fixture := newHost(t)
	host, ctx := fixture.host, t.Context()
	alpha, beta := fixture.token(t, "alpha"), fixture.token(t, "beta")
	document, err := host.CreateDocument(ctx, alpha, model.Document{ProjectID: fixture.projectID, Kind: model.DocumentNote, Title: "Notes", Body: "Text"})
	if err != nil {
		t.Fatal(err)
	}

	// A plugin id, a made-up token and an altered token are not sessions.
	for _, forged := range []string{"", "alpha", "beta", strings.Repeat("a", 64), alpha[:63] + "0", alpha + beta} {
		if forged == alpha {
			continue
		}
		_, err := host.GetDocument(ctx, forged, document.ID)
		unauthorized(t, "forged token "+forged, err)
		_, err = host.GetSettings(ctx, forged, "")
		unauthorized(t, "forged token "+forged+" on settings", err)
	}

	// Metadata lands under the caller's own namespace, whoever the caller is.
	if _, err := host.SetDocumentMeta(ctx, alpha, document.ID, map[string]any{"status": "draft"}); err != nil {
		t.Fatal(err)
	}
	if _, err := host.SetDocumentMeta(ctx, beta, document.ID, map[string]any{"status": "beta was here", "alpha": map[string]any{"status": "forged"}}); err != nil {
		t.Fatal(err)
	}
	if meta, err := host.GetDocumentMeta(ctx, alpha, document.ID); err != nil || !reflect.DeepEqual(meta, map[string]any{"status": "draft"}) {
		t.Fatalf("alpha's metadata after beta wrote: %v, %v", meta, err)
	}
	if meta, err := host.GetDocumentMeta(ctx, beta, document.ID); err != nil || meta["status"] != "beta was here" {
		t.Fatalf("beta's metadata: %v, %v", meta, err)
	}
	if stored, err := fixture.workspace.GetDocumentMeta(ctx, document.ID, "alpha"); err != nil || !reflect.DeepEqual(stored, map[string]any{"status": "draft"}) {
		t.Fatalf("meta.alpha on disk: %v, %v", stored, err)
	}

	// An importer's metadata is stamped under the importing plugin, never under a namespace it names.
	imported, err := host.ImportDocument(ctx, alpha, "", "Imported", "Body", "note", map[string]any{"beta": map[string]any{"owned": true}, "source": "feed"})
	if err != nil {
		t.Fatal(err)
	}
	if stored, _ := fixture.workspace.GetDocumentMeta(ctx, imported.ID, "beta"); len(stored) != 0 {
		t.Fatalf("an import wrote meta.beta: %v", stored)
	}
	if stored, err := fixture.workspace.GetDocumentMeta(ctx, imported.ID, "alpha"); err != nil || stored["source"] != "feed" {
		t.Fatalf("meta.alpha of the import: %v, %v", stored, err)
	}

	// Settings are the caller's own.
	if _, err := host.PatchSettings(ctx, alpha, map[string]any{"secretish": "alpha only"}, "global"); err != nil {
		t.Fatal(err)
	}
	if _, err := host.SetSettings(ctx, beta, map[string]any{"mine": true}); err != nil {
		t.Fatal(err)
	}
	if settings, err := host.GetSettings(ctx, beta, ""); err != nil || !reflect.DeepEqual(settings, map[string]any{"mine": true}) {
		t.Fatalf("beta's settings: %v, %v", settings, err)
	}
	if settings, err := host.GetSettings(ctx, alpha, "global"); err != nil || !reflect.DeepEqual(settings, map[string]any{"secretish": "alpha only"}) {
		t.Fatalf("alpha's settings: %v, %v", settings, err)
	}
	if err := host.ResetSettings(ctx, beta, "global"); err != nil {
		t.Fatal(err)
	}
	if settings, _ := host.GetSettings(ctx, alpha, ""); settings["secretish"] != "alpha only" {
		t.Fatalf("beta's reset reached alpha: %v", settings)
	}
}

func TestPluginHostEnforcesManifestPermissions(t *testing.T) {
	fixture := newHost(t)
	host, ctx := fixture.host, t.Context()
	alpha, beta := fixture.token(t, "alpha"), fixture.token(t, "beta")
	document, err := host.CreateDocument(ctx, alpha, model.Document{ProjectID: fixture.projectID, Kind: model.DocumentNote, Title: "Notes"})
	if err != nil {
		t.Fatal(err)
	}

	// beta declares neither workspace nor media permissions.
	_, err = host.GetDocument(ctx, beta, document.ID)
	unauthorized(t, "GetDocument", err)
	_, err = host.CreateDocument(ctx, beta, model.Document{ProjectID: fixture.projectID, Kind: model.DocumentNote, Title: "No"})
	unauthorized(t, "CreateDocument", err)
	_, err = host.UpdateDocument(ctx, beta, document, document.Version)
	unauthorized(t, "UpdateDocument", err)
	_, err = host.DeleteDocument(ctx, beta, document.ID, document.Version)
	unauthorized(t, "DeleteDocument", err)
	_, err = host.SearchDocuments(ctx, beta, "Notes", model.SearchFilter{Limit: 10})
	unauthorized(t, "SearchDocuments", err)
	_, err = host.ListFolders(ctx, beta, fixture.projectID)
	unauthorized(t, "ListFolders", err)
	_, err = host.ImportDocument(ctx, beta, "", "x", "y", "note", nil)
	unauthorized(t, "ImportDocument", err)
	// alpha has workspace access but no media permission.
	_, err = host.ListMedia(ctx, alpha)
	unauthorized(t, "ListMedia", err)
	_, err = host.ImportMediaBytes(ctx, alpha, "a.png", "")
	unauthorized(t, "ImportMediaBytes", err)
	unauthorized(t, "DeleteMedia", host.DeleteMedia(ctx, alpha, "assets/a.png"))

	if found, err := host.GetDocument(ctx, alpha, document.ID); err != nil || found.Title != "Notes" {
		t.Fatalf("a permitted read: %+v, %v", found, err)
	}
	if matches, err := host.SearchDocuments(ctx, alpha, "Notes", model.SearchFilter{Limit: 10}); err != nil || len(matches) != 1 {
		t.Fatalf("a permitted search: %+v, %v", matches, err)
	}
}

func TestPluginHostRefusesRevokedSessionsAndUngatedCalls(t *testing.T) {
	fixture := newHost(t)
	host, ctx := fixture.host, t.Context()
	alpha := fixture.token(t, "alpha")
	document, err := host.CreateDocument(ctx, alpha, model.Document{ProjectID: fixture.projectID, Kind: model.DocumentNote, Title: "Notes"})
	if err != nil {
		t.Fatal(err)
	}

	// Disabling the plugin ends its session for everything but saving its own state.
	if _, err := fixture.manager.SetEnabled("alpha", false); err != nil {
		t.Fatal(err)
	}
	_, err = host.GetDocument(ctx, alpha, document.ID)
	unauthorized(t, "read with a revoked session", err)
	_, err = host.SetDocumentMeta(ctx, alpha, document.ID, map[string]any{"late": true})
	unauthorized(t, "metadata write with a revoked session", err)
	if _, err := host.PatchSettings(ctx, alpha, map[string]any{"savedOnDeactivate": true}, "global"); err != nil {
		t.Fatalf("deactivate() could not save state: %v", err)
	}

	// The token of the old code does not come back to life with the plugin.
	if _, err := fixture.manager.SetEnabled("alpha", true); err != nil {
		t.Fatal(err)
	}
	_, err = host.GetDocument(ctx, alpha, document.ID)
	unauthorized(t, "old token after re-enable", err)
	fresh := fixture.token(t, "alpha")
	if _, err := host.GetDocument(ctx, fresh, document.ID); err != nil {
		t.Fatal(err)
	}
	fixture.manager.Sessions().RevokeToken(fresh)
	_, err = host.GetDocument(ctx, fresh, document.ID)
	unauthorized(t, "explicitly revoked token", err)

	// A valid session is not enough without the core capability on the call.
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	strict := NewPluginHostService(gate, fixture.manager, fixture.workspace)
	live := fixture.token(t, "alpha")
	_, err = strict.GetDocument(context.Background(), live, document.ID)
	unauthorized(t, "session without the core capability", err)
	if _, err := strict.GetDocument(gate.WithCore(context.Background()), live, document.ID); err != nil {
		t.Fatal(err)
	}
}

func TestHostSecretsAreScopedToTheSession(t *testing.T) {
	f := newHost(t)
	ctx := t.Context()
	alpha, beta := f.token(t, "alpha"), f.token(t, "beta")

	if err := f.host.SetSecret(ctx, alpha, "apiKey", "alpha-secret-value"); err != nil {
		t.Fatal(err)
	}
	if err := f.host.SetSecret(ctx, beta, "apiKey", "beta-secret-value"); err != nil {
		t.Fatal(err)
	}
	if value, err := f.host.GetSecret(ctx, alpha, "apiKey"); err != nil || value == nil || *value != "alpha-secret-value" {
		t.Fatalf("alpha's own secret: %v, %v", value, err)
	}
	if value, err := f.host.GetSecret(ctx, beta, "apiKey"); err != nil || value == nil || *value != "beta-secret-value" {
		t.Fatalf("beta's own secret: %v, %v", value, err)
	}
	// A key cannot name another plugin's account, and beta cannot delete alpha's secret.
	for _, crafted := range []string{"alpha:apiKey", "../alpha/apiKey", "alpha.apiKey"} {
		if value, err := f.host.GetSecret(ctx, beta, crafted); value != nil {
			t.Fatalf("beta read %q: %v, %v", crafted, *value, err)
		}
	}
	if err := f.host.DeleteSecret(ctx, beta, "apiKey"); err != nil {
		t.Fatal(err)
	}
	if has, err := f.host.HasSecret(ctx, alpha, "apiKey"); err != nil || !has {
		t.Fatalf("beta's delete reached alpha: %v, %v", has, err)
	}
	if keys, err := f.host.ListSecretKeys(ctx, beta); err != nil || len(keys) != 0 {
		t.Fatalf("beta lists %v, %v", keys, err)
	}
	if value, err := f.host.GetSecret(ctx, alpha, "missing"); err != nil || value != nil {
		t.Fatalf("an absent secret: %v, %v", value, err)
	}

	// No token, a forged token and a revoked session are all refused.
	_, err := f.host.GetSecret(ctx, "alpha", "apiKey")
	unauthorized(t, "a plugin id as token", err)
	unauthorized(t, "a forged token", f.host.SetSecret(ctx, strings.Repeat("0", 64), "apiKey", "x"))
	f.manager.Sessions().RevokePlugin("alpha")
	_, err = f.host.GetSecret(ctx, alpha, "apiKey")
	unauthorized(t, "a revoked session", err)
}

func TestHostOpenExternalAndOAuthNeedTheirGrants(t *testing.T) {
	f := newHost(t)
	ctx := t.Context()
	alpha := f.token(t, "alpha")
	var opened []string
	f.manager.OAuth().SetBrowser(func(url string) error {
		opened = append(opened, url)
		return nil
	})

	for _, unsafe := range []string{"file:///etc/passwd", "javascript:alert(1)", "edzet://oauth/alpha", "data:text/html,x"} {
		if err := f.host.OpenExternal(ctx, alpha, unsafe); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("%q: %v", unsafe, err)
		}
	}
	if err := f.host.OpenExternal(ctx, alpha, "https://example.com/help"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(opened, []string{"https://example.com/help"}) {
		t.Fatalf("opened: %v", opened)
	}
	unauthorized(t, "a forged token", f.host.OpenExternal(ctx, "nope", "https://example.com/"))

	// Neither test plugin declares "network", so neither may start a sign-in.
	_, err := f.host.OAuthAuthorize(ctx, alpha, plugins.OAuthRequest{AuthURL: "https://auth.example/a", ClientID: "c"})
	unauthorized(t, "sign-in without the network permission", err)
	if len(opened) != 1 {
		t.Fatalf("a refused sign-in opened the browser: %v", opened)
	}
}

func TestHostDataIsConfinedToTheCallingPlugin(t *testing.T) {
	fixture := newHost(t)
	host, ctx := fixture.host, t.Context()
	vaultPath := fixture.workspace.OpenVaultPath()
	fixture.manager.SetActiveVault(vaultPath)
	sessions := map[string]*plugins.PluginSession{}
	for _, id := range []string{"alpha", "beta"} {
		session, err := fixture.manager.IssueSession(id)
		if err != nil {
			t.Fatal(err)
		}
		sessions[id] = session
	}
	alpha, beta := sessions["alpha"].Token, sessions["beta"].Token
	store := fixture.manager.Data()
	for _, scope := range []string{plugins.ScopeGlobal, plugins.ScopeVault} {
		for path, content := range map[string]string{"models/base.bin": "model", "state.json": "{}"} {
			if _, err := store.Write(ctx, sessions["alpha"], scope, path, strings.NewReader(content), "", nil); err != nil {
				t.Fatal(err)
			}
		}
		// The owner sees its files.
		entry, err := host.DataStat(ctx, alpha, scope, "models/base.bin")
		if err != nil || entry == nil || entry.Size != 5 || entry.IsDir {
			t.Fatalf("%s stat: %+v, %v", scope, entry, err)
		}
		entries, err := host.DataList(ctx, alpha, scope, "", true)
		if err != nil || len(entries) != 3 {
			t.Fatalf("%s list: %+v, %v", scope, entries, err)
		}
		if usage, err := host.DataUsage(ctx, alpha, scope); err != nil || usage.UsedBytes != 7 || usage.FileCount != 3 || usage.QuotaBytes <= 0 {
			t.Fatalf("%s usage: %+v, %v", scope, usage, err)
		}
		// Another plugin's token reaches only its own, empty folder.
		if entry, err := host.DataStat(ctx, beta, scope, "models/base.bin"); err != nil || entry != nil {
			t.Fatalf("beta saw alpha's %s file: %+v, %v", scope, entry, err)
		}
		if entries, err := host.DataList(ctx, beta, scope, "", true); err != nil || len(entries) != 0 {
			t.Fatalf("beta listed alpha's %s data: %+v, %v", scope, entries, err)
		}
		if usage, err := host.DataUsage(ctx, beta, scope); err != nil || usage.UsedBytes != 0 {
			t.Fatalf("beta's %s usage: %+v, %v", scope, usage, err)
		}
		if err := host.DataRemove(ctx, beta, scope, "models", true); err != nil {
			t.Fatal(err)
		}
		if err := host.DataRename(ctx, beta, scope, "state.json", "stolen.json"); err == nil {
			t.Fatalf("beta renamed alpha's %s file", scope)
		}
		// No path leads out of the folder.
		for _, bad := range []string{"../alpha/state.json", "/etc/hosts", `..\alpha`, "a\x00b", "models/../../alpha"} {
			if _, err := host.DataStat(ctx, beta, scope, bad); !errors.Is(err, model.ErrValidation) {
				t.Fatalf("%s stat %q: %v", scope, bad, err)
			}
			if _, err := host.DataList(ctx, beta, scope, bad, true); !errors.Is(err, model.ErrValidation) {
				t.Fatalf("%s list %q: %v", scope, bad, err)
			}
			if err := host.DataRemove(ctx, beta, scope, bad, true); !errors.Is(err, model.ErrValidation) {
				t.Fatalf("%s remove %q: %v", scope, bad, err)
			}
			if err := host.DataMkdir(ctx, beta, scope, bad); !errors.Is(err, model.ErrValidation) {
				t.Fatalf("%s mkdir %q: %v", scope, bad, err)
			}
			if err := host.DataRename(ctx, beta, scope, bad, "x"); !errors.Is(err, model.ErrValidation) {
				t.Fatalf("%s rename %q: %v", scope, bad, err)
			}
		}
		// The owner's own changes work.
		if err := host.DataMkdir(ctx, alpha, scope, "cache/tiles"); err != nil {
			t.Fatal(err)
		}
		if err := host.DataRename(ctx, alpha, scope, "state.json", "cache/state.json"); err != nil {
			t.Fatal(err)
		}
		if err := host.DataRemove(ctx, alpha, scope, "models", true); err != nil {
			t.Fatal(err)
		}
		entries, err = host.DataList(ctx, alpha, scope, "", true)
		if err != nil || len(entries) != 3 || entries[1].Path != "cache/state.json" {
			t.Fatalf("%s list after changes: %+v, %v", scope, entries, err)
		}
	}
	// The vault scope lives in the open vault, under the plugin's own id.
	if _, err := os.Stat(filepath.Join(vaultPath, ".edzet", "plugins", "alpha", "cache", "state.json")); err != nil {
		t.Fatal(err)
	}

	// Forged tokens, ungated calls and revoked sessions are refused.
	for _, forged := range []string{"", "alpha", strings.Repeat("a", 64)} {
		_, err := host.DataList(ctx, forged, plugins.ScopeGlobal, "", true)
		unauthorized(t, "forged token on data", err)
		unauthorized(t, "forged token on data remove", host.DataRemove(ctx, forged, plugins.ScopeGlobal, "cache", true))
	}
	fixture.manager.Sessions().RevokeToken(alpha)
	_, err := host.DataStat(ctx, alpha, plugins.ScopeGlobal, "cache/state.json")
	unauthorized(t, "revoked session on data", err)
	unauthorized(t, "revoked session on data usage", func() error { _, err := host.DataUsage(ctx, alpha, plugins.ScopeGlobal); return err }())
}

// Plugin files that are not media belong in plugin data. The vault's assets
// folder keeps refusing them.
func TestVaultAssetsStillRefuseNonMedia(t *testing.T) {
	fixture := newHost(t)
	payload := base64.StdEncoding.EncodeToString([]byte("not media"))
	for _, name := range []string{"model.bin", "runtime.wasm", "paper.pdf", "backup.zip", "MODEL.BIN", "tool.exe"} {
		if path, err := fixture.workspace.ImportMediaBytes(name, payload); err == nil {
			t.Fatalf("assets accepted %s as %s", name, path)
		}
	}
	media, err := fixture.workspace.ListMedia(t.Context())
	if err != nil || len(media) != 0 {
		t.Fatalf("assets after refused imports: %+v, %v", media, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(fixture.workspace.OpenVaultPath(), "assets")); len(entries) != 0 {
		t.Fatalf("files reached assets: %v", entries)
	}
}

func TestHostVaultIndexNeedsWorkspaceRead(t *testing.T) {
	fixture := newHost(t)
	host, ctx := fixture.host, t.Context()
	alpha, beta := fixture.token(t, "alpha"), fixture.token(t, "beta")
	target, err := host.CreateDocument(ctx, alpha, model.Document{ProjectID: fixture.projectID, Kind: model.DocumentNote, Title: "ބަޖެޓް", Body: "Numbers"})
	if err != nil {
		t.Fatal(err)
	}
	source, err := host.CreateDocument(ctx, alpha, model.Document{ProjectID: fixture.projectID, Kind: model.DocumentNote, Title: "Plan",
		Body: "See [[ބަޖެޓް]] and [[Later]] #ދިވެހި\n- [ ] ask\n- [x] done\n"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.SetDocumentMeta(ctx, alpha, source.ID, map[string]any{"status": "doing"}); err != nil {
		t.Fatal(err)
	}

	// beta holds a live session without workspace:read; forged and revoked tokens hold nothing.
	for name, token := range map[string]string{"beta": beta, "forged": strings.Repeat("a", 64), "empty": ""} {
		_, err := host.QueryIndex(ctx, token, model.IndexQuery{})
		unauthorized(t, name+" QueryIndex", err)
		_, err = host.GetLinks(ctx, token, "graph", "")
		unauthorized(t, name+" GetLinks", err)
		_, err = host.GetTags(ctx, token)
		unauthorized(t, name+" GetTags", err)
		_, err = host.GetTasks(ctx, token, model.TaskQuery{})
		unauthorized(t, name+" GetTasks", err)
		_, err = host.SearchDocuments(ctx, token, "", model.SearchFilter{Kinds: []string{"note"}})
		unauthorized(t, name+" SearchDocuments", err)
	}
	// A valid session is not enough without the core capability on the call.
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	strict := NewPluginHostService(gate, fixture.manager, fixture.workspace)
	_, err = strict.QueryIndex(context.Background(), alpha, model.IndexQuery{})
	unauthorized(t, "QueryIndex without the core capability", err)
	_, err = strict.GetTasks(context.Background(), alpha, model.TaskQuery{})
	unauthorized(t, "GetTasks without the core capability", err)

	docs, err := host.QueryIndex(ctx, alpha, model.IndexQuery{Meta: map[string]any{"alpha.status": "doing"}, HasTask: "open"})
	if err != nil || len(docs) != 1 || docs[0].ID != source.ID || docs[0].Links[0].ResolvedID != target.ID || docs[0].OpenTasks != 1 {
		t.Fatalf("QueryIndex = %+v, %v", docs, err)
	}
	links, err := host.GetLinks(ctx, alpha, "backlinks", target.ID)
	if err != nil || len(links.Backlinks) != 1 || links.Backlinks[0].SourceID != source.ID {
		t.Fatalf("backlinks = %+v, %v", links, err)
	}
	if links, err = host.GetLinks(ctx, alpha, "outgoing", source.ID); err != nil || len(links.Outgoing) != 2 {
		t.Fatalf("outgoing = %+v, %v", links, err)
	}
	if links, err = host.GetLinks(ctx, alpha, "unresolved", ""); err != nil || len(links.Unresolved) != 1 || links.Unresolved[0].Target != "Later" {
		t.Fatalf("unresolved = %+v, %v", links, err)
	}
	if links, err = host.GetLinks(ctx, alpha, "graph", ""); err != nil || links.Graph == nil || len(links.Graph.Nodes) != 2 || len(links.Graph.Edges) != 1 {
		t.Fatalf("graph = %+v, %v", links, err)
	}
	if _, err := host.GetLinks(ctx, alpha, "sql", ""); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("unknown links request: %v", err)
	}
	if tags, err := host.GetTags(ctx, alpha); err != nil || !reflect.DeepEqual(tags, []model.TagCount{{Tag: "ދިވެހި", Count: 1}}) {
		t.Fatalf("tags = %+v, %v", tags, err)
	}
	done := true
	if tasks, err := host.GetTasks(ctx, alpha, model.TaskQuery{Completed: &done}); err != nil || len(tasks) != 1 || tasks[0].Text != "done" || tasks[0].DocumentID != source.ID {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
	matches, err := host.SearchDocuments(ctx, alpha, "ask", model.SearchFilter{Meta: map[string]any{"alpha.status": "doing"}})
	if err != nil || len(matches) != 1 || matches[0].ID != source.ID {
		t.Fatalf("meta search = %+v, %v", matches, err)
	}
	if matches, err = host.SearchDocuments(ctx, alpha, "ask", model.SearchFilter{Meta: map[string]any{"alpha.status": "done"}}); err != nil || len(matches) != 0 {
		t.Fatalf("meta search mismatch = %+v, %v", matches, err)
	}

	// A revoked session loses the index with everything else.
	fixture.manager.Sessions().RevokeToken(alpha)
	_, err = host.QueryIndex(ctx, alpha, model.IndexQuery{})
	unauthorized(t, "revoked QueryIndex", err)
}
