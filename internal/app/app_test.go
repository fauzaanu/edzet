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

	"fusedocs/internal/ai"
	"fusedocs/internal/export"
	"fusedocs/internal/model"
	"fusedocs/internal/store"
)

func workspaceFixture(t *testing.T) (*Workspace, *[]WorkspaceChangedEvent, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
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

func checkError(t *testing.T, got error, code model.ErrorCode) {
	t.Helper()
	if !errors.Is(got, code) {
		t.Fatalf("want %s, got %v", code, got)
	}
}

func TestWorkspaceFoldersDocumentsAndEvents(t *testing.T) {
	ctx := t.Context()
	w, events, _ := workspaceFixture(t)
	project := must[model.Project](t)(w.CreateProject(ctx, model.Project{Name: "FuseDocs"}))
	project.Name = "Writing"
	project = must[model.Project](t)(w.UpdateProject(ctx, project, project.Version))
	p2 := must[model.Project](t)(w.CreateProject(ctx, model.Project{Name: "Elsewhere"}))
	root := must[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: project.ID, Name: "Root"}))
	sibling := must[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: project.ID, Name: "Sibling"}))
	child := must[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: project.ID, ParentID: &root.ID, Name: "Child"}))
	foreign := must[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: p2.ID, Name: "Foreign"}))
	_, err := w.MoveFolder(ctx, model.FolderMove{VersionedID: model.VersionedID{ID: root.ID, Version: root.Version}, ParentID: &child.ID})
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
	if _, err := w.DeleteProject(ctx, project.ID, project.Version); err != nil {
		t.Fatal(err)
	}
	encoded := must[[]byte](t)(json.Marshal(events))
	if strings.Contains(string(encoded), manuscript) {
		t.Fatal("manuscript leaked into workspace events")
	}
}

func TestLetterStoryAndRevisionRestore(t *testing.T) {
	ctx := t.Context()
	w, events, _ := workspaceFixture(t)
	project := must[model.Project](t)(w.CreateProject(ctx, model.Project{Name: "Writing"}))
	letter := must[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentLetter}))
	metadata := must[model.LetterMetadata](t)(w.GetLetter(ctx, letter.ID))
	if metadata.Variant != model.LetterOfficial {
		t.Fatal(metadata)
	}
	metadata.Variant = model.LetterPersonal
	metadata.Sender, metadata.Recipient, metadata.LetterDate, metadata.Subject, metadata.Closing = "މާލެ", "Reader", "2026-11-27", "Hello", "ޝުކުރިއްޔާ"
	letter = must[model.Document](t)(w.UpdateLetter(ctx, metadata, letter.Version))
	if got := must[model.LetterMetadata](t)(w.GetLetter(ctx, letter.ID)); got != metadata {
		t.Fatal(got)
	}

	story := must[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentStory, Title: "ވާހަކަ", Body: "Original"}))
	outline := model.StoryOutline{DocumentID: story.ID, Plot: "Plot", Outline: "Outline"}
	story = must[model.Document](t)(w.UpdateOutline(ctx, outline, story.Version))
	if got := must[model.StoryOutline](t)(w.GetOutline(ctx, story.ID)); got != outline {
		t.Fatal(got)
	}
	a := must[model.SectionCreated](t)(w.CreateSection(ctx, model.Section{DocumentID: story.ID, Kind: model.SectionChapter, Title: "First"}, story.Version))
	b := must[model.SectionCreated](t)(w.CreateSection(ctx, model.Section{DocumentID: story.ID, Kind: model.SectionChapter, Title: "Second", Position: 1}, a.Document.Version))
	story = must[model.Document](t)(w.MoveSection(ctx, model.SectionMove{ID: b.Section.ID, DocumentID: story.ID, Version: b.Document.Version, Position: 0}))
	story = must[model.Document](t)(w.ReorderSections(ctx, model.SectionOrder{DocumentID: story.ID, Version: story.Version, IDs: []string{a.Section.ID, b.Section.ID}}))
	revision := must[model.Revision](t)(w.CreateSnapshot(ctx, model.SnapshotRequest{
		VersionedID: model.VersionedID{ID: story.ID, Version: story.Version}, Label: "Original", Source: model.RevisionUser,
	}))
	if revision.Snapshot.Outline.Plot != "Plot" || revision.Snapshot.Sections[0].ID != a.Section.ID {
		t.Fatal(revision)
	}
	story = must[model.Document](t)(w.DeleteSection(ctx, model.SectionTarget{VersionedID: model.VersionedID{ID: a.Section.ID, Version: story.Version}, DocumentID: story.ID}))
	b.Section.Body = "Changed"
	story = must[model.Document](t)(w.UpdateSection(ctx, b.Section, story.Version))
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
	restored := must[[]model.Section](t)(w.ListSections(ctx, story.ID))
	if len(restored) != 2 || restored[0].ID != a.Section.ID || restored[1].Body != "" {
		t.Fatal(restored)
	}
	history := must[[]model.Revision](t)(w.ListRevisions(ctx, story.ID))
	if len(history) != 3 || history[1].Snapshot.Body != "Rewritten" || history[2].Snapshot.Body != "Original" {
		t.Fatal(history)
	}
	if event := (*events)[len(*events)-1]; event.Operation != "restore_revision" || !slices.Contains(event.EntityIDs, history[1].ID) {
		t.Fatal(event)
	}
}

func TestLibrarySettingsAndBatch(t *testing.T) {
	ctx := t.Context()
	w, events, _ := workspaceFixture(t)
	project := must[model.Project](t)(w.CreateProject(ctx, model.Project{Name: "Library"}))
	style := must[model.StyleProfile](t)(w.CreateStyle(ctx, model.StyleProfile{ProjectID: &project.ID, Name: "މާތް", Register: model.RegisterFormal}))
	style.Instructions = "Formal style"
	style = must[model.StyleProfile](t)(w.UpdateStyle(ctx, style, style.Version))
	project.DefaultStyleID = &style.ID
	project = must[model.Project](t)(w.UpdateProject(ctx, project, project.Version))
	entry := must[model.GlossaryEntry](t)(w.CreateGlossaryEntry(ctx, model.GlossaryEntry{Term: "ދިވެހި"}))
	entry.Definition = "Dhivehi"
	entry = must[model.GlossaryEntry](t)(w.UpdateGlossaryEntry(ctx, entry, entry.Version))
	ref := must[model.ReferenceNote](t)(w.CreateReference(ctx, model.ReferenceNote{ProjectID: &project.ID, Title: "Source"}))
	ref.Excerpt = "Reference"
	ref = must[model.ReferenceNote](t)(w.UpdateReference(ctx, ref, ref.Version))
	raw := must[[]byte](t)(json.Marshal(model.DocumentSnapshot{Kind: model.DocumentStory, Title: "ވާހަކަ", StyleID: &style.ID,
		Outline: &model.StoryOutline{Plot: "Opening"}, Sections: []model.Section{{Kind: model.SectionChapter, Title: "Chapter", Body: "ދިވެހި"}},
	}))
	template := must[model.Template](t)(w.CreateTemplate(ctx, model.Template{ProjectID: &project.ID, Kind: model.DocumentStory, Name: "Story", Content: raw}))
	template.Name = "Story template"
	template = must[model.Template](t)(w.UpdateTemplate(ctx, template, template.Version))
	doc := must[model.Document](t)(w.ApplyTemplate(ctx, model.TemplateApplication{TemplateID: template.ID, ProjectID: project.ID}))
	if doc.Title != "ވާހަކަ" || len(must[[]model.Section](t)(w.ListSections(ctx, doc.ID))) != 1 {
		t.Fatal(doc)
	}
	if err := w.DeleteTemplate(ctx, template.ID, template.Version); err != nil {
		t.Fatal(err)
	}
	if err := w.DeleteGlossaryEntry(ctx, entry.ID, entry.Version); err != nil {
		t.Fatal(err)
	}
	if err := w.DeleteReference(ctx, ref.ID, ref.Version); err != nil {
		t.Fatal(err)
	}
	if err := w.DeleteStyle(ctx, style.ID, style.Version); err != nil {
		t.Fatal(err)
	}

	settings := must[[]model.Setting](t)(w.GetSettings(ctx))
	if len(settings) != 7 {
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
	if size := readSetting(model.SettingFontSize); string(size.Value) != "20" || size.Version != 0 {
		t.Fatal(size)
	}
	_, err = w.UpdateSettings(ctx, []model.SettingUpdate{
		{Key: model.SettingFontFamily, Value: json.RawMessage(`"A_Waheed"`)},
		{Key: model.SettingCustomFonts, Value: json.RawMessage(`["A_Waheed","Georgia"]`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.UpdateSettings(ctx, []model.SettingUpdate{
		{Key: model.SettingFontFamily, Value: json.RawMessage(`"Georgia; color: red"`), Version: 1},
	})
	checkError(t, err, model.ErrValidation)
	if font := readSetting(model.SettingFontFamily); string(font.Value) != `"A_Waheed"` || font.Version != 1 {
		t.Fatal(font)
	}
	if fonts := readSetting(model.SettingCustomFonts); string(fonts.Value) != `["A_Waheed","Georgia"]` || fonts.Version != 1 {
		t.Fatal(fonts)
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
}

func TestExportDestinations(t *testing.T) {
	ctx := t.Context()
	w, _, dir := workspaceFixture(t)
	project := must[model.Project](t)(w.CreateProject(ctx, model.Project{Name: "Exports"}))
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
	result = must[model.ExportResult](t)(exports.ExportWithDialog(ctx, request, func(_ string, _ export.FormatInfo) (string, error) {
		return filepath.Join(selected, "desktop.html"), nil
	}))
	if !filepath.IsAbs(result.Path) {
		t.Fatal(result)
	}
	if _, err := os.Stat(result.Path); err != nil {
		t.Fatal(err)
	}
}

func TestCustomContentTypeScopeVersionsAndAIContext(t *testing.T) {
	w, changes, _ := workspaceFixture(t)
	ctx := t.Context()
	project := must[model.Project](t)(w.CreateProject(ctx, model.Project{Name: "Research"}))
	other := must[model.Project](t)(w.CreateProject(ctx, model.Project{Name: "Other"}))
	item := must[model.ContentType](t)(w.CreateContentType(ctx, model.ContentType{ProjectID: &project.ID, Name: "Report"}))
	if len(must[[]model.ContentType](t)(w.ListContentTypes(ctx, &other.ID))) != 0 {
		t.Fatal("project-local type leaked into another project")
	}
	document := model.Document{ProjectID: other.ID, Kind: model.DocumentKindCustom, CustomTypeID: &item.ID}
	if _, err := w.CreateDocument(ctx, document); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("cross-project creation: %v", err)
	}
	document.ProjectID = project.ID
	document = must[model.Document](t)(w.CreateDocument(ctx, document))
	if _, err := w.MoveDocument(ctx, model.DocumentMove{VersionedID: model.VersionedID{ID: document.ID, Version: document.Version}, ProjectID: other.ID}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("cross-project move: %v", err)
	}
	item.ProjectID, item.Description = nil, "Summarize the findings."
	if _, err := w.UpdateContentType(ctx, item, item.Version+1); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale update: %v", err)
	}
	item = must[model.ContentType](t)(w.UpdateContentType(ctx, item, item.Version))
	change := (*changes)[len(*changes)-1]
	if change.Operation != "update_content_type" || change.Versions[item.ID] != item.Version || !slices.Contains(change.ProjectIDs, project.ID) {
		t.Fatalf("change event: %+v", change)
	}
	if len(must[[]model.ContentType](t)(w.ListContentTypes(ctx, &other.ID))) != 1 {
		t.Fatal("shared type should be visible to other projects")
	}
	context := must[ai.WritingContext](t)((&AI{workspace: w}).writingContext(ctx, ai.Scope{ProjectID: project.ID, DocumentID: document.ID}))
	if context.ContentType == nil || context.ContentType.Description != item.Description {
		t.Fatalf("custom type missing from writing context: %+v", context)
	}
	scopeChange := item
	scopeChange.ProjectID = &other.ID
	if _, err := w.UpdateContentType(ctx, scopeChange, item.Version); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("scope change that would hide the type: %v", err)
	}
	if err := w.DeleteContentType(ctx, item.ID, item.Version); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("delete in-use type: %v", err)
	}
	document.Kind, document.CustomTypeID = model.DocumentNote, nil
	must[model.Document](t)(w.UpdateDocument(ctx, document, document.Version))
	if err := w.DeleteContentType(ctx, item.ID, item.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := w.GetContentType(ctx, item.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("deleted type still visible: %v", err)
	}
	document.Kind, document.CustomTypeID = model.DocumentKindCustom, &item.ID
	if _, err := w.CreateDocument(ctx, document); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("deleted type was assignable: %v", err)
	}
}
