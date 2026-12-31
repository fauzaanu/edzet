package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/testutil"
)

var appDBTemplate testutil.WorkspaceDBTemplate

func openSeededStore(t testing.TB, dir string) *store.Store {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "workspace.sqlite")); os.IsNotExist(err) {
		appDBTemplate.Seed(t, dir, func(ctx context.Context, d string) error {
			s, err := store.Open(ctx, d)
			if err != nil {
				return err
			}
			return s.Close()
		})
	}
	s, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func workspaceFixture(t *testing.T) (*Workspace, *[]WorkspaceChangedEvent, string) {
	t.Helper()
	dir := t.TempDir()
	s := openSeededStore(t, dir)
	t.Cleanup(func() { _ = s.Close() })
	events := []WorkspaceChangedEvent{}
	w := NewWorkspace(s, EventPublisher(func(event WorkspaceChangedEvent) {
		// A synchronous read would deadlock if the store still owned its connection.
		if _, err := s.ListProjects(context.Background()); err != nil {
			t.Error(err)
		}
		events = append(events, event)
	}))
	return w, &events, dir
}

func must[T any](t *testing.T) func(T, error) T {
	t.Helper()
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

// createProject registers a workspace row directly. Vault folders create
// workspaces in the app; there is no project creation service.
func createProject(t *testing.T, w *Workspace, name string) model.Project {
	t.Helper()
	return must[model.Project](t)(w.store.CreateProject(t.Context(), model.Project{Name: name}))
}

func checkError(t *testing.T, got error, code model.ErrorCode) {
	t.Helper()
	if !errors.Is(got, code) {
		t.Fatalf("want %s, got %v", code, got)
	}
}

func TestWorkspaceFoldersDocumentsAndEvents(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, events, _ := workspaceFixture(t)
	project := createProject(t, w, "Edzet")
	project.Name = "Writing"
	project = must[model.Project](t)(w.UpdateProject(ctx, project, project.Version))
	p2 := createProject(t, w, "Elsewhere")
	root := must[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: project.ID, Name: "Root"}))
	sibling := must[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: project.ID, Name: "Sibling"}))
	child := root
	foreign := must[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: p2.ID, Name: "Foreign"}))
	_, err := w.MoveFolder(ctx, model.FolderMove{VersionedID: model.VersionedID{ID: root.ID, Version: root.Version}, ParentID: &sibling.ID})
	checkError(t, err, model.ErrValidation)
	_, err = w.MoveFolder(ctx, model.FolderMove{VersionedID: model.VersionedID{ID: root.ID, Version: root.Version}, ParentID: &foreign.ID})
	checkError(t, err, model.ErrValidation)
	order := model.SiblingOrder{ProjectID: project.ID, Items: []model.VersionedID{{ID: sibling.ID, Version: sibling.Version}}}
	_, err = w.ReorderFolders(ctx, order)
	checkError(t, err, model.ErrValidation)
	order.Items = append(order.Items, model.VersionedID{ID: root.ID, Version: root.Version})
	sorted := must[[]model.Folder](t)(w.ReorderFolders(ctx, order))
	if sorted[0].ID != sibling.ID || sorted[1].Position != 1 {
		t.Fatal(sorted)
	}
	root = sorted[1]

	const manuscript = "ދިވެހި Secret manuscript text"
	var doc model.Document
	for _, kind := range []model.DocumentKind{model.DocumentLetter, model.DocumentStory, model.DocumentEssay, model.DocumentArticle, model.DocumentNote} {
		doc = must[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: project.ID, FolderID: &child.ID, Kind: kind, Body: manuscript}))
	}
	doc.Title = "ނޯޓު"
	doc = must[model.Document](t)(w.UpdateDocument(ctx, doc, doc.Version))
	_, err = w.UpdateDocument(ctx, doc, doc.Version-1)
	checkError(t, err, model.ErrConflict)
	moved := must[model.Document](t)(w.MoveDocument(ctx, model.DocumentMove{
		VersionedID: model.VersionedID{ID: doc.ID, Version: doc.Version}, ProjectID: p2.ID, FolderID: &foreign.ID,
	}))
	event := (*events)[len(*events)-1]
	if !slices.Contains(event.ProjectIDs, project.ID) || !slices.Contains(event.ProjectIDs, p2.ID) || event.Versions[moved.ID] != moved.Version {
		t.Fatal(event)
	}
	docs := must[[]model.Document](t)(w.ReorderDocuments(ctx, model.SiblingOrder{ProjectID: p2.ID, ParentID: &foreign.ID, Items: []model.VersionedID{{ID: moved.ID, Version: moved.Version}}}))
	if len(docs) != 1 || docs[0].Version != moved.Version+1 {
		t.Fatal(docs)
	}
	if _, err := w.DeleteDocument(ctx, docs[0].ID, docs[0].Version); err != nil {
		t.Fatal(err)
	}
	hidden := must[[]model.Document](t)(w.ListDocuments(ctx, project.ID, &child.ID))
	if len(hidden) != 4 {
		t.Fatalf("folder documents = %d", len(hidden))
	}
	if _, err := w.DeleteFolder(ctx, root.ID, root.Version); err != nil {
		t.Fatal(err)
	}
	event = (*events)[len(*events)-1]
	for _, item := range hidden {
		if !slices.Contains(event.DocumentIDs, item.ID) {
			t.Errorf("event omitted hidden document %s", item.ID)
		}
		_, err := w.GetDocument(ctx, item.ID)
		checkError(t, err, model.ErrNotFound)
	}
	encoded := must[[]byte](t)(json.Marshal(events))
	if strings.Contains(string(encoded), manuscript) {
		t.Fatal("manuscript leaked into workspace events")
	}
}

func TestFolderNestingRejectedEverywhere(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, events, _ := workspaceFixture(t)
	project := createProject(t, w, "Flat")
	top := must[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: project.ID, Name: "Top"}))
	other := must[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: project.ID, Name: "Other", ParentID: new(string)}))
	if other.ParentID != nil {
		t.Fatalf("an empty parentId must mean the vault root: %+v", other)
	}
	before := len(*events)
	_, err := w.CreateFolder(ctx, model.Folder{ProjectID: project.ID, Name: "Nested", ParentID: &top.ID})
	checkError(t, err, model.ErrValidation)
	if !strings.Contains(err.Error(), "cannot be nested") {
		t.Fatalf("unclear nesting error: %v", err)
	}
	other.ParentID = &top.ID
	_, err = w.UpdateFolder(ctx, other, other.Version)
	checkError(t, err, model.ErrValidation)
	_, err = w.MoveFolder(ctx, model.FolderMove{VersionedID: model.VersionedID{ID: other.ID, Version: other.Version}, ParentID: &top.ID})
	checkError(t, err, model.ErrValidation)
	_, err = w.ReorderFolders(ctx, model.SiblingOrder{ProjectID: project.ID, ParentID: &top.ID})
	checkError(t, err, model.ErrValidation)
	_, err = w.Batch(ctx, []model.Command{
		{Operation: "create_folder", Folder: &model.Folder{ProjectID: project.ID, Name: "Fine"}},
		{Operation: "create_folder", Folder: &model.Folder{ProjectID: project.ID, Name: "Nested", ParentID: &top.ID}},
	})
	var domain *model.Error
	if !errors.As(err, &domain) || domain.Code != model.ErrValidation || domain.CommandIndex == nil || *domain.CommandIndex != 1 {
		t.Fatalf("batch nesting error: %v", err)
	}
	_, err = w.Batch(ctx, []model.Command{{Operation: "move_folder", FolderMove: &model.FolderMove{VersionedID: model.VersionedID{ID: other.ID, Version: other.Version}, ParentID: &top.ID}}})
	checkError(t, err, model.ErrValidation)
	if len(*events) != before || len(must[[]model.Folder](t)(w.ListFolders(ctx, project.ID, nil))) != 2 {
		t.Fatal("rejected nesting changed the workspace")
	}
	other.ParentID = nil
	other.Name = "Renamed"
	if renamed := must[model.Folder](t)(w.UpdateFolder(ctx, other, other.Version)); renamed.Name != "Renamed" || renamed.ParentID != nil {
		t.Fatal(renamed)
	}
}

func TestRevisionRestoreKeepsLegacyDetails(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, events, _ := workspaceFixture(t)
	project := createProject(t, w, "Writing")
	raw := must[[]byte](t)(json.Marshal(model.DocumentSnapshot{Kind: model.DocumentStory, Title: "ވާހަކަ", Body: "Original",
		Outline: &model.StoryOutline{Plot: "Plot", Outline: "Outline"}, Sections: []model.Section{{Kind: model.SectionChapter, Title: "First", Body: "One"}}}))
	template := must[model.Template](t)(w.CreateTemplate(ctx, model.Template{ProjectID: &project.ID, Kind: model.DocumentStory, Name: "Story", Content: raw}))
	story := must[model.Document](t)(w.ApplyTemplate(ctx, model.TemplateApplication{TemplateID: template.ID, ProjectID: project.ID}))
	revision := must[model.Revision](t)(w.CreateSnapshot(ctx, model.SnapshotRequest{
		VersionedID: model.VersionedID{ID: story.ID, Version: story.Version}, Label: "Original", Source: model.RevisionUser,
	}))
	if revision.Snapshot.Outline == nil || revision.Snapshot.Outline.Plot != "Plot" || len(revision.Snapshot.Sections) != 1 {
		t.Fatal(revision)
	}
	preview := must[model.Revision](t)(w.GetRevision(ctx, revision.ID))
	if preview.Snapshot.Body != "Original" || preview.Label != "Original" {
		t.Fatal(preview)
	}
	story.Body = "Rewritten"
	story = must[model.Document](t)(w.UpdateDocument(ctx, story, story.Version))
	restore := model.RestoreRequest{VersionedID: model.VersionedID{ID: story.ID, Version: story.Version - 1}, RevisionID: revision.ID}
	_, err := w.RestoreRevision(ctx, restore)
	checkError(t, err, model.ErrConflict)
	if history := must[[]model.Revision](t)(w.ListRevisions(ctx, story.ID)); len(history) != 1 {
		t.Fatal(history)
	}
	restore.Version++
	story = must[model.Document](t)(w.RestoreRevision(ctx, restore))
	if story.Body != "Original" || story.Version != restore.Version+1 {
		t.Fatal(story)
	}
	history := must[[]model.Revision](t)(w.ListRevisions(ctx, story.ID))
	if len(history) != 2 || history[1].Snapshot.Body != "Rewritten" || history[0].Snapshot.Body != "Original" ||
		len(history[0].Snapshot.Sections) != 1 || history[0].Snapshot.Sections[0].Body != "One" {
		t.Fatal(history)
	}
	restoredSnap := must[model.DocumentSnapshot](t)(w.store.SavedSnapshot(ctx, story.ID))
	if len(restoredSnap.Sections) != 1 || restoredSnap.Sections[0].Body != "One" || restoredSnap.Outline == nil || restoredSnap.Outline.Plot != "Plot" {
		t.Fatal(restoredSnap)
	}
	if event := (*events)[len(*events)-1]; event.Operation != "restore_revision" || !slices.Contains(event.EntityIDs, history[1].ID) {
		t.Fatal(event)
	}
}

func TestSearchAndDuplicateDocuments(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, events, _ := workspaceFixture(t)
	project := createProject(t, w, "Search")
	folder := must[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: project.ID, Name: "Drafts"}))
	css := "main { color: teal; }"
	source := must[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: project.ID, FolderID: &folder.ID, Kind: model.DocumentEssay,
		Title: "Monsoon", Body: "Rain over the lagoon.", HTMLCSS: &css}))
	must[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentNote, Title: "Lagoon map", Body: "Islands"}))

	hits := must[[]model.DocumentMatch](t)(w.SearchDocuments(ctx, "LAGOON", nil, 0))
	if len(hits) != 2 || !hits[0].TitleMatch || hits[1].ID != source.ID || !hits[1].BodyMatch || !strings.Contains(hits[1].Snippet, "lagoon") {
		t.Fatalf("search = %+v", hits)
	}
	empty := ""
	if scoped := must[[]model.DocumentMatch](t)(w.SearchDocuments(ctx, "lagoon", &folder.ID, 5)); len(scoped) != 1 || scoped[0].ID != source.ID {
		t.Fatalf("folder search = %+v", scoped)
	}
	if all := must[[]model.DocumentMatch](t)(w.SearchDocuments(ctx, "lagoon", &empty, 5)); len(all) != 2 {
		t.Fatalf("empty folder id must search everywhere: %+v", all)
	}
	if none := must[[]model.DocumentMatch](t)(w.SearchDocuments(ctx, "absent", nil, 0)); none == nil || len(none) != 0 {
		t.Fatalf("no results must be an empty list: %#v", none)
	}
	_, err := w.SearchDocuments(ctx, " ", nil, 0)
	checkError(t, err, model.ErrValidation)

	copied := must[model.Document](t)(w.DuplicateDocument(ctx, source.ID))
	if copied.ID == source.ID || copied.Title != "Monsoon (Copy)" || copied.Body != source.Body || copied.Kind != source.Kind ||
		copied.FolderID == nil || *copied.FolderID != folder.ID || copied.StyleID != nil ||
		copied.HTMLCSS == nil || *copied.HTMLCSS != css || copied.Position <= source.Position {
		t.Fatalf("duplicate = %+v", copied)
	}
	if event := (*events)[len(*events)-1]; event.Operation != "duplicate_document" || !slices.Contains(event.DocumentIDs, copied.ID) {
		t.Fatal(event)
	}
	again := must[model.Document](t)(w.DuplicateDocument(ctx, source.ID))
	if again.Title != "Monsoon (Copy 2)" {
		t.Fatal(again.Title)
	}
	result := must[WorkspaceChangedEvent](t)(w.Batch(ctx, []model.Command{{Operation: "duplicate_document", Target: &model.VersionedID{ID: copied.ID}}}))
	if len(result.DocumentIDs) != 1 || len(must[[]model.Document](t)(w.ListDocuments(ctx, project.ID, &folder.ID))) != 4 {
		t.Fatalf("batch duplicate = %+v", result)
	}
	_, err = w.DuplicateDocument(ctx, "missing")
	checkError(t, err, model.ErrNotFound)
	_, err = w.DuplicateDocument(ctx, "")
	checkError(t, err, model.ErrValidation)
}

func TestLibrarySettingsAndBatch(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, events, _ := workspaceFixture(t)
	project := createProject(t, w, "Library")
	raw := must[[]byte](t)(json.Marshal(model.DocumentSnapshot{Kind: model.DocumentStory, Title: "ވާހަކަ", StyleID: new("retired-style"),
		Outline: &model.StoryOutline{Plot: "Opening"}, Sections: []model.Section{{Kind: model.SectionChapter, Title: "Chapter", Body: "ދިވެހި"}},
	}))
	template := must[model.Template](t)(w.CreateTemplate(ctx, model.Template{ProjectID: &project.ID, Kind: model.DocumentStory, Name: "Story", Content: raw}))
	template.Name = "Story template"
	template = must[model.Template](t)(w.UpdateTemplate(ctx, template, template.Version))
	doc := must[model.Document](t)(w.ApplyTemplate(ctx, model.TemplateApplication{TemplateID: template.ID, ProjectID: project.ID}))
	if doc.Title != "ވާހަކަ" || doc.Kind != model.DocumentStory {
		t.Fatal(doc)
	}
	if err := w.DeleteTemplate(ctx, template.ID, template.Version); err != nil {
		t.Fatal(err)
	}

	settings := must[[]model.Setting](t)(w.GetSettings(ctx))
	if len(settings) != len(settingDefaults) {
		t.Fatal(settings)
	}
	_, err := w.UpdateSettings(ctx, []model.SettingUpdate{{Key: model.SettingFontSize, Value: json.RawMessage(`22`)}, {Key: "token", Value: json.RawMessage(`"private"`)}})
	checkError(t, err, model.ErrValidation)
	readSetting := func(key model.SettingKey) model.Setting {
		for _, setting := range must[[]model.Setting](t)(w.GetSettings(ctx)) {
			if setting.Key == key {
				return setting
			}
		}
		t.Fatalf("missing setting %s", key)
		return model.Setting{}
	}
	if color := readSetting(model.SettingAccentColor); string(color.Value) != `"#087450"` || color.Version != 0 {
		t.Fatal(color)
	}
	must[[]model.Setting](t)(w.UpdateSettings(ctx, []model.SettingUpdate{{Key: model.SettingAccentColor, Value: json.RawMessage(`"#00CcaA"`)}}))
	for _, bad := range []string{`null`, `123`, `"red"`, `"#abc"`, `"#123456ff"`, `"#xyz123"`, `"1234567"`} {
		_, err = w.UpdateSettings(ctx, []model.SettingUpdate{{Key: model.SettingAccentColor, Value: json.RawMessage(bad), Version: 1}})
		checkError(t, err, model.ErrValidation)
	}
	if color := readSetting(model.SettingAccentColor); string(color.Value) != `"#00CcaA"` || color.Version != 1 {
		t.Fatal(color)
	}
	for _, key := range []model.SettingKey{model.SettingActiveProjectColor, model.SettingInactiveProjectColor} {
		if color := readSetting(key); string(color.Value) != `""` || color.Version != 0 {
			t.Fatal(color)
		}
		must[[]model.Setting](t)(w.UpdateSettings(ctx, []model.SettingUpdate{{Key: key, Value: json.RawMessage(`"#AbC123"`)}}))
		_, err = w.UpdateSettings(ctx, []model.SettingUpdate{{Key: key, Value: json.RawMessage(`"red"`), Version: 1}})
		checkError(t, err, model.ErrValidation)
		if color := readSetting(key); string(color.Value) != `"#AbC123"` || color.Version != 1 {
			t.Fatal(color)
		}
		must[[]model.Setting](t)(w.UpdateSettings(ctx, []model.SettingUpdate{{Key: key, Value: json.RawMessage(`""`), Version: 1}}))
	}
	if size := readSetting(model.SettingFontSize); string(size.Value) != "20" || size.Version != 0 {
		t.Fatal(size)
	}
	_, err = w.UpdateSettings(ctx, []model.SettingUpdate{
		{Key: model.SettingDhivehiFontFamily, Value: json.RawMessage(`"A_Waheed"`)},
		{Key: model.SettingEnglishFontFamily, Value: json.RawMessage(`"Georgia"`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.UpdateSettings(ctx, []model.SettingUpdate{
		{Key: model.SettingDhivehiFontFamily, Value: json.RawMessage(`"Georgia; color: red"`), Version: 1},
	})
	checkError(t, err, model.ErrValidation)
	if font := readSetting(model.SettingDhivehiFontFamily); string(font.Value) != `"A_Waheed"` || font.Version != 1 {
		t.Fatal(font)
	}
	if font := readSetting(model.SettingEnglishFontFamily); string(font.Value) != `"Georgia"` || font.Version != 1 {
		t.Fatal(font)
	}
	_, err = w.UpdateSettings(ctx, []model.SettingUpdate{
		{Key: model.SettingEnglishFontFamily, Value: json.RawMessage(`""`), Version: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if font := readSetting(model.SettingEnglishFontFamily); string(font.Value) != `""` || font.Version != 2 {
		t.Fatal(font)
	}

	before := len(*events)
	command := model.Command{Operation: "create_document", Document: &model.Document{ProjectID: project.ID, Kind: model.DocumentNote, Title: "Batch"}}
	_, err = w.Batch(ctx, []model.Command{command, {Operation: "batch"}})
	checkError(t, err, model.ErrValidation)
	var domain *model.Error
	if !errors.As(err, &domain) || domain.CommandIndex == nil || *domain.CommandIndex != 1 || len(*events) != before || len(must[[]model.Document](t)(w.ListDocuments(ctx, project.ID, nil))) != 1 {
		t.Fatalf("rollback failed: %v", err)
	}
	result := must[WorkspaceChangedEvent](t)(w.Batch(ctx, []model.Command{command, {Operation: "update_settings", Settings: []model.SettingUpdate{
		{Key: model.SettingFontSize, Value: json.RawMessage(`22`)},
	}}}))
	if len(*events) != before+1 || result.Operation != "batch" || len(result.DocumentIDs) != 1 || result.Versions["fontSize"] != 1 {
		t.Fatal(result)
	}
	for _, removed := range []model.Command{
		{Operation: "create_project", Project: &model.Project{Name: "Legacy"}},
		{Operation: "delete_project", Target: &model.VersionedID{ID: project.ID, Version: project.Version}},
		{Operation: "create_glossary_entry", Target: &model.VersionedID{ID: "x"}},
		{Operation: "update_letter", Target: &model.VersionedID{ID: doc.ID}},
		{Operation: "create_section", Target: &model.VersionedID{ID: doc.ID}},
	} {
		_, err := w.Batch(ctx, []model.Command{removed})
		checkError(t, err, model.ErrValidation)
	}
	if _, err := w.GetProject(ctx, project.ID); err != nil {
		t.Fatalf("removed operation changed the project: %v", err)
	}
}

func TestExportDestinations(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, dir := workspaceFixture(t)
	project := createProject(t, w, "Exports")
	doc := must[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentNote, Body: "ދިވެހި"}))
	exports := NewExports(w, dir)
	request := model.ExportRequest{DocumentID: doc.ID, Format: model.ExportHTML}
	result := must[model.ExportResult](t)(exports.ExportDocument(ctx, request))
	if !strings.Contains(result.Content, "ދިވެހި") || result.Encoding != "utf-8" {
		t.Fatal(result)
	}
	for _, path := range []string{"../escape.html", "sub/../escape.html", "/tmp/escape.html", "invalid.md"} {
		request.Destination = path
		_, err := exports.ExportDocument(ctx, request)
		checkError(t, err, model.ErrValidation)
	}
	request.Destination = "saved.html"
	result = must[model.ExportResult](t)(exports.ExportDocument(ctx, request))
	if result.Path != request.Destination {
		t.Fatal(result)
	}
	_, err := exports.ExportDocument(ctx, request)
	checkError(t, err, model.ErrValidation)
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "exports", "link")); err != nil {
		t.Fatal(err)
	}
	request.Destination = "link/escape.html"
	_, err = exports.ExportDocument(ctx, request)
	checkError(t, err, model.ErrValidation)
	request.Destination = ""
	selected := must[string](t)(filepath.EvalSymlinks(t.TempDir()))
	result = must[model.ExportResult](t)(exports.ExportWithDialog(ctx, request, func(_ context.Context, _ string, _ export.FormatInfo) (string, error) {
		return filepath.Join(selected, "desktop.html"), nil
	}))
	if !filepath.IsAbs(result.Path) {
		t.Fatal(result)
	}
	if _, err := os.Stat(result.Path); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyCustomDocumentsAndPlainAIContext(t *testing.T) {
	t.Parallel()
	w, _, _ := workspaceFixture(t)
	ctx := t.Context()
	project := createProject(t, w, "Research")
	// Older databases may hold custom types; documents that use them stay editable.
	item := must[model.ContentType](t)(w.store.ContentTypes().Create(ctx, model.ContentType{ProjectID: &project.ID, Name: "Report", Description: "Legacy"}))
	document := must[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentKindCustom, CustomTypeID: &item.ID}))
	context := must[ai.WritingContext](t)((&AI{workspace: w}).writingContext(ctx, ai.Scope{ProjectID: project.ID, DocumentID: document.ID}, nil))
	if context.Kind != model.DocumentKindCustom {
		t.Fatalf("writing context lost the document kind: %+v", context)
	}
	document.Body = "Edited"
	document = must[model.Document](t)(w.UpdateDocument(ctx, document, document.Version))
	if document.Kind != model.DocumentKindCustom || document.CustomTypeID == nil {
		t.Fatalf("legacy custom document lost its type: %+v", document)
	}
	document.Kind = model.DocumentNote
	document = must[model.Document](t)(w.UpdateDocument(ctx, document, document.Version))
	if document.Kind != model.DocumentNote || document.CustomTypeID != nil {
		t.Fatalf("switching to a built-in kind must drop the legacy type: %+v", document)
	}
}
