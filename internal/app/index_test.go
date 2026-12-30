package app

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"

	"edzet/internal/model"
	"edzet/internal/store"
)

type indexFixture struct {
	w       *Workspace
	root    string
	project string
	mu      sync.Mutex
	events  []WorkspaceChangedEvent
}

func newIndexFixture(t *testing.T) *indexFixture {
	t.Helper()
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &indexFixture{}
	f.w = NewWorkspace(db, EventPublisher(func(event WorkspaceChangedEvent) {
		f.mu.Lock()
		f.events = append(f.events, event)
		f.mu.Unlock()
	}))
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	opened, err := f.w.OpenFolder(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	f.root, f.project = opened.Path, opened.Workspace.ID
	return f
}

// deltas returns the deltas published since the last call.
func (f *indexFixture) deltas() []model.VaultDelta {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []model.VaultDelta
	for _, event := range f.events {
		out = append(out, event.Changes...)
	}
	f.events = nil
	return out
}

func deltaKinds(deltas []model.VaultDelta) []string {
	out := []string{}
	for _, delta := range deltas {
		out = append(out, string(delta.Kind)+":"+delta.ID)
	}
	return out
}

func expectDeltas(t *testing.T, f *indexFixture, want ...string) []model.VaultDelta {
	t.Helper()
	got := f.deltas()
	if !slices.Equal(deltaKinds(got), want) {
		t.Fatalf("deltas = %v, want %v", deltaKinds(got), want)
	}
	return got
}

func (f *indexFixture) create(t *testing.T, title, body string, folder *string) model.Document {
	t.Helper()
	doc, err := f.w.CreateDocument(t.Context(), model.Document{ProjectID: f.project, FolderID: folder, Kind: model.DocumentNote, Title: title, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func indexedIDs(t *testing.T, w *Workspace, query model.IndexQuery) []string {
	t.Helper()
	docs, err := w.QueryIndex(query)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, doc := range docs {
		ids = append(ids, doc.ID)
	}
	slices.Sort(ids)
	return ids
}

func sorted(ids ...string) []string {
	slices.Sort(ids)
	return ids
}

func TestVaultIndexFollowsEveryMutation(t *testing.T) {
	t.Parallel()
	f := newIndexFixture(t)
	ctx, w := t.Context(), f.w
	expectDeltas(t, f, "vault_open:"+f.project)

	alpha := f.create(t, "Alpha", "# Alpha\n\nPlain text #project\n", nil)
	expectDeltas(t, f, "doc_create:"+alpha.ID)
	beta := f.create(t, "ބީޓާ", "See [[alpha]] and [[Alpha#Alpha|first]] and [[Missing]] #project #ދިވެހި\n- [ ] ބޭންކަށް ގުޅުން\n- [x] done\n", nil)
	created := expectDeltas(t, f, "doc_create:"+beta.ID)
	if created[0].NewTitle != "ބީޓާ" {
		t.Fatalf("create delta = %+v", created[0])
	}

	// Links, backlinks, unresolved links and the graph agree.
	out, err := w.OutgoingLinks(beta.ID)
	if err != nil || len(out) != 3 || out[0].ResolvedID != alpha.ID || out[1].ResolvedID != alpha.ID || out[2].ResolvedID != "" {
		t.Fatalf("outgoing = %+v, %v", out, err)
	}
	back, err := w.Backlinks(alpha.ID)
	if err != nil || len(back) != 2 || back[0].SourceID != beta.ID || back[0].SourceTitle != "ބީޓާ" || back[1].Link.Alias != "first" {
		t.Fatalf("backlinks = %+v, %v", back, err)
	}
	if unresolved := w.UnresolvedLinks(); len(unresolved) != 1 || unresolved[0].Target != "Missing" || !reflect.DeepEqual(unresolved[0].SourceIDs, []string{beta.ID}) {
		t.Fatalf("unresolved = %+v", unresolved)
	}
	graph := w.LinkGraph()
	if len(graph.Nodes) != 2 || !reflect.DeepEqual(graph.Edges, []model.GraphEdge{{Source: beta.ID, Target: alpha.ID, Count: 2}}) {
		t.Fatalf("graph = %+v", graph)
	}
	if tags := w.TagCounts(); !reflect.DeepEqual(tags, []model.TagCount{{Tag: "project", Count: 2}, {Tag: "ދިވެހި", Count: 1}}) {
		t.Fatalf("tags = %+v", tags)
	}
	open := false
	tasks := w.Tasks(model.TaskQuery{Completed: &open})
	if len(tasks) != 1 || tasks[0].DocumentID != beta.ID || tasks[0].Line != 2 || tasks[0].Text != "ބޭންކަށް ގުޅުން" {
		t.Fatalf("open tasks = %+v", tasks)
	}
	if got := indexedIDs(t, w, model.IndexQuery{Tag: "#ދިވެހި"}); !reflect.DeepEqual(got, []string{beta.ID}) {
		t.Fatalf("tag query = %v", got)
	}
	if got := indexedIDs(t, w, model.IndexQuery{HasTask: "open"}); !reflect.DeepEqual(got, []string{beta.ID}) {
		t.Fatalf("task query = %v", got)
	}

	// Update: the body change replaces the document's links and tasks.
	beta, err = w.UpdateDocument(ctx, model.Document{Record: model.Record{ID: beta.ID}, Title: beta.Title, Body: "Now only [[Missing]]\n", Kind: beta.Kind}, beta.Version)
	if err != nil {
		t.Fatal(err)
	}
	expectDeltas(t, f, "doc_update:"+beta.ID)
	if back, _ := w.Backlinks(alpha.ID); len(back) != 0 {
		t.Fatalf("stale backlinks = %+v", back)
	}
	if len(w.Tasks(model.TaskQuery{})) != 0 || len(w.LinkGraph().Edges) != 0 {
		t.Fatal("stale tasks or edges after update")
	}

	// Rename: a link by title starts to resolve.
	alpha, err = w.UpdateDocument(ctx, model.Document{Record: model.Record{ID: alpha.ID}, Title: "Missing", Body: alpha.Body, Kind: alpha.Kind}, alpha.Version)
	if err != nil {
		t.Fatal(err)
	}
	renamed := expectDeltas(t, f, "doc_rename:"+alpha.ID)
	if renamed[0].OldTitle != "Alpha" || renamed[0].NewTitle != "Missing" {
		t.Fatalf("rename delta = %+v", renamed[0])
	}
	if back, _ := w.Backlinks(alpha.ID); len(back) != 1 || len(w.UnresolvedLinks()) != 0 {
		t.Fatalf("rename did not resolve the link: %+v", back)
	}

	// Folder create and move.
	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: f.project, Name: "Drafts"})
	if err != nil {
		t.Fatal(err)
	}
	if got := expectDeltas(t, f, "folder_change:"+folder.ID); got[0].NewTitle != "Drafts" || got[0].OldTitle != "" {
		t.Fatalf("folder delta = %+v", got[0])
	}
	alpha, err = w.MoveDocument(ctx, model.DocumentMove{VersionedID: model.VersionedID{ID: alpha.ID, Version: alpha.Version}, ProjectID: f.project, FolderID: &folder.ID})
	if err != nil {
		t.Fatal(err)
	}
	moved := expectDeltas(t, f, "doc_move:"+alpha.ID)
	if moved[0].OldFolderID != "" || moved[0].NewFolderID != folder.ID {
		t.Fatalf("move delta = %+v", moved[0])
	}
	if got := indexedIDs(t, w, model.IndexQuery{FolderID: &folder.ID}); !reflect.DeepEqual(got, []string{alpha.ID}) {
		t.Fatalf("folder query = %v", got)
	}
	if got := indexedIDs(t, w, model.IndexQuery{Root: true}); !reflect.DeepEqual(got, []string{beta.ID}) {
		t.Fatalf("root query = %v", got)
	}
	// A "Folder/Title" link resolves too.
	gamma := f.create(t, "Gamma", "[[drafts/missing.edzet]]", nil)
	expectDeltas(t, f, "doc_create:"+gamma.ID)
	if out, _ := w.OutgoingLinks(gamma.ID); len(out) != 1 || out[0].ResolvedID != alpha.ID {
		t.Fatalf("folder path link = %+v", out)
	}

	// Meta: only the touched namespace is named, and it can be queried.
	if _, err := w.SetDocumentMeta(ctx, beta.ID, "kanban", map[string]any{"status": "doing", "points": 3, "labels": []any{"a", "b"}, "tags": []any{"board"}}); err != nil {
		t.Fatal(err)
	}
	meta := expectDeltas(t, f, "doc_meta:"+beta.ID)
	if !reflect.DeepEqual(meta[0].Namespaces, []string{"kanban"}) {
		t.Fatalf("meta delta = %+v", meta[0])
	}
	for name, want := range map[string]map[string]any{
		"string":   {"kanban.status": "doing"},
		"number":   {"kanban.points": float64(3)},
		"contains": {"kanban.labels": "b"},
		"any-of":   {"kanban.status": []any{"todo", "doing"}},
		"absent":   {"kanban.status": "doing", "kanban.archived": nil},
	} {
		if got := indexedIDs(t, w, model.IndexQuery{Meta: want}); !reflect.DeepEqual(got, []string{beta.ID}) {
			t.Fatalf("meta query %s = %v", name, got)
		}
	}
	if got := indexedIDs(t, w, model.IndexQuery{Meta: map[string]any{"kanban.status": "done"}}); len(got) != 0 {
		t.Fatalf("meta mismatch matched %v", got)
	}
	if got := indexedIDs(t, w, model.IndexQuery{Tag: "board"}); !reflect.DeepEqual(got, []string{beta.ID}) {
		t.Fatalf("frontmatter tag query = %v", got)
	}

	// Search narrowed by the index.
	matches, err := w.SearchDocumentsFiltered(ctx, "Missing", model.SearchFilter{Meta: map[string]any{"kanban.status": "doing"}})
	if err != nil || len(matches) != 1 || matches[0].ID != beta.ID {
		t.Fatalf("filtered search = %+v, %v", matches, err)
	}
	matches, err = w.SearchDocumentsFiltered(ctx, "", model.SearchFilter{Kinds: []string{"note"}, FolderID: &folder.ID})
	if err != nil || len(matches) != 1 || matches[0].ID != alpha.ID {
		t.Fatalf("filter-only search = %+v, %v", matches, err)
	}
	if _, err := w.SearchDocumentsFiltered(ctx, " ", model.SearchFilter{}); err == nil {
		t.Fatal("empty search without a filter was accepted")
	}

	// Media.
	path, err := w.ImportMediaBytes("pic.png", "aW1hZ2U=")
	if err != nil {
		t.Fatal(err)
	}
	expectDeltas(t, f, "media_change:"+path)
	if err := w.DeleteMedia(ctx, path, true); err != nil {
		t.Fatal(err)
	}
	expectDeltas(t, f, "media_change:"+path)

	// A batch reports every document it touched.
	if _, err := w.Batch(ctx, []model.Command{
		{Operation: "create_document", Document: &model.Document{ProjectID: f.project, Kind: model.DocumentNote, Title: "Batched", Body: "#batch"}},
		{Operation: "delete_document", Target: &model.VersionedID{ID: gamma.ID, Version: gamma.Version}},
	}); err != nil {
		t.Fatal(err)
	}
	batched := f.deltas()
	if len(batched) != 2 || batched[0].Kind != model.DeltaDocCreate || batched[0].NewTitle != "Batched" ||
		batched[1].Kind != model.DeltaDocDelete || batched[1].ID != gamma.ID || batched[1].OldTitle != "Gamma" {
		t.Fatalf("batch deltas = %+v", batched)
	}
	if _, err := w.IndexedDocument(gamma.ID); err == nil {
		t.Fatal("deleted document is still indexed")
	}

	// Deleting a folder removes its documents from the index.
	current, err := w.GetFolder(ctx, folder.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.DeleteFolder(ctx, current.ID, current.Version); err != nil {
		t.Fatal(err)
	}
	expectDeltas(t, f, "folder_change:"+folder.ID, "doc_delete:"+alpha.ID)
	if back := w.UnresolvedLinks(); len(back) != 1 || back[0].Target != "Missing" {
		t.Fatalf("unresolved after folder delete = %+v", back)
	}
}

func TestVaultIndexFollowsDiskChangesAndVaultSwitch(t *testing.T) {
	t.Parallel()
	f := newIndexFixture(t)
	ctx, w := t.Context(), f.w
	f.deltas()

	// A file written outside the app is indexed by the background scan.
	writeVaultFile(t, f.root, "External.edzet", "---\nedzet: 1\ntitle: External\ntags: [inbox]\nmeta:\n  kanban:\n    status: todo\n---\n- [ ] from disk #disk\n")
	if _, err := w.refreshVault(ctx, true); err != nil {
		t.Fatal(err)
	}
	created := f.deltas()
	if len(created) != 1 || created[0].Kind != model.DeltaDocCreate || created[0].NewTitle != "External" {
		t.Fatalf("disk create deltas = %+v", created)
	}
	id := created[0].ID
	doc, err := w.IndexedDocument(id)
	if err != nil || !reflect.DeepEqual(doc.Tags, []string{"disk", "inbox"}) || doc.OpenTasks != 1 || doc.Meta["kanban"]["status"] != "todo" {
		t.Fatalf("disk document = %+v, %v", doc, err)
	}

	// An external edit to that closed document reports update and meta.
	writeVaultFile(t, f.root, "External.edzet", "---\nedzet: 1\nid: "+id+"\ntitle: External\nmeta:\n  kanban:\n    status: done\n---\n- [x] from disk\n")
	if _, err := w.refreshVault(ctx, true); err != nil {
		t.Fatal(err)
	}
	changed := expectDeltas(t, f, "doc_update:"+id, "doc_meta:"+id)
	if !reflect.DeepEqual(changed[1].Namespaces, []string{"kanban"}) {
		t.Fatalf("disk meta delta = %+v", changed[1])
	}
	if doc, _ := w.IndexedDocument(id); doc.DoneTasks != 1 || doc.OpenTasks != 0 || len(doc.Tags) != 0 {
		t.Fatalf("disk update = %+v", doc)
	}
	// A scan that finds nothing publishes nothing.
	if _, err := w.refreshVault(ctx, true); err != nil {
		t.Fatal(err)
	}
	expectDeltas(t, f)

	// Switching vaults closes one index and opens the other: no document of
	// the first vault stays reachable.
	other, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeVaultFile(t, other, "Other.edzet", "---\nedzet: 1\ntitle: Other\n---\n[[External]]\n")
	opened, err := w.OpenFolder(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	expectDeltas(t, f, "vault_close:"+f.project, "vault_open:"+opened.Workspace.ID)
	docs, err := w.QueryIndex(model.IndexQuery{})
	if err != nil || len(docs) != 1 || docs[0].Title != "Other" || docs[0].Links[0].ResolvedID != "" {
		t.Fatalf("index after switch = %+v, %v", docs, err)
	}
	if _, err := w.IndexedDocument(id); err == nil {
		t.Fatal("a document of the closed vault is still indexed")
	}
	// A write to the closed vault's project does not enter the index.
	if _, err := w.CreateDocument(ctx, model.Document{ProjectID: f.project, Kind: model.DocumentNote, Title: "Elsewhere"}); err != nil {
		t.Fatal(err)
	}
	expectDeltas(t, f)
	if got := indexedIDs(t, w, model.IndexQuery{}); len(got) != 1 {
		t.Fatalf("other project leaked into the index: %v", got)
	}

	// Reopening rebuilds from the files.
	if _, err := w.OpenFolder(ctx, f.root); err != nil {
		t.Fatal(err)
	}
	f.deltas()
	if doc, err := w.IndexedDocument(id); err != nil || doc.Meta["kanban"]["status"] != "done" {
		t.Fatalf("rebuild lost the document: %+v, %v", doc, err)
	}
}

func TestVaultIndexQueryValidationAndSort(t *testing.T) {
	t.Parallel()
	f := newIndexFixture(t)
	w := f.w
	b := f.create(t, "b", "", nil)
	a := f.create(t, "A", "", nil)
	docs, err := w.QueryIndex(model.IndexQuery{SortBy: "title", Limit: 1})
	if err != nil || len(docs) != 1 || docs[0].ID != a.ID {
		t.Fatalf("title sort = %+v, %v", docs, err)
	}
	if got := indexedIDs(t, w, model.IndexQuery{IDs: []string{b.ID}, Kinds: []string{"note"}}); !reflect.DeepEqual(got, []string{b.ID}) {
		t.Fatalf("ids query = %v", got)
	}
	if got := indexedIDs(t, w, model.IndexQuery{Kinds: []string{"presentation"}}); len(got) != 0 {
		t.Fatalf("kind query = %v", got)
	}
	for _, bad := range []model.IndexQuery{{HasTask: "maybe"}, {SortBy: "body"}, {Limit: -1}} {
		if _, err := w.QueryIndex(bad); err == nil {
			t.Fatalf("query %+v was accepted", bad)
		}
	}
	if _, err := w.Backlinks("nope"); err == nil {
		t.Fatal("backlinks of an unknown document were answered")
	}
}

// Readers and writers share the index without a data race.
func TestVaultIndexConcurrentReadsAndWrites(t *testing.T) {
	t.Parallel()
	f := newIndexFixture(t)
	w := f.w
	seed := f.create(t, "Seed", "[[Seed]] #seed\n- [ ] one", nil)
	ctx, cancel := context.WithCancel(t.Context())
	var readers sync.WaitGroup
	for range 4 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for ctx.Err() == nil {
				_, _ = w.QueryIndex(model.IndexQuery{Tag: "seed"})
				_, _ = w.Backlinks(seed.ID)
				w.LinkGraph()
				w.TagCounts()
				w.Tasks(model.TaskQuery{})
				w.UnresolvedLinks()
			}
		}()
	}
	for i := range 20 {
		doc := f.create(t, "Doc", "[[Seed]] [[Nowhere]] #seed", nil)
		if i%2 == 0 {
			if _, err := w.DeleteDocument(t.Context(), doc.ID, doc.Version); err != nil {
				t.Fatal(err)
			}
		}
	}
	cancel()
	readers.Wait()
	if back, err := w.Backlinks(seed.ID); err != nil || len(back) != 10 {
		t.Fatalf("backlinks = %d, %v", len(back), err)
	}
}
