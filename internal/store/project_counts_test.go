package store

import (
	"testing"

	"edzet/internal/chat"
	"edzet/internal/model"
)

func TestProjectCountsMatchVisibleFilesAndChatHistory(t *testing.T) {
	t.Parallel()
	s, project := chatFixture(t)
	ctx := t.Context()
	other, err := s.CreateProject(ctx, model.Project{Name: "Empty"})
	if err != nil {
		t.Fatal(err)
	}
	folder, err := s.CreateFolder(ctx, model.Folder{ProjectID: project.ID, Name: "References"})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []model.DocumentKind{model.DocumentNote, model.DocumentLetter, model.DocumentPresentation, model.DocumentSpreadsheet, model.DocumentBrowser, model.DocumentCanvas} {
		if _, err := s.CreateDocument(ctx, model.Document{ProjectID: project.ID, FolderID: &folder.ID, Kind: kind, Title: string(kind)}); err != nil {
			t.Fatal(err)
		}
	}
	root := newThread(t, s, chat.Thread{ProjectID: project.ID, DocumentID: "doc"})
	newThread(t, s, chat.Thread{ProjectID: project.ID, ParentThreadID: root.ID})
	archived := newThread(t, s, chat.Thread{ProjectID: project.ID})
	archived.ArchivedAt = ArchiveTimestamp()
	if _, err := s.UpdateChatThread(ctx, archived); err != nil {
		t.Fatal(err)
	}
	got, err := s.ProjectCounts(ctx, []string{project.ID, other.ID})
	want := model.ProjectCounts{Documents: 2, Presentations: 1, Spreadsheets: 1, Browsers: 1, Canvases: 1, Chats: 1}
	if err != nil || len(got) != 2 || got[project.ID] != want || got[other.ID] != (model.ProjectCounts{}) {
		t.Fatalf("counts = %+v, %v", got, err)
	}
	if err := s.DeleteFolder(ctx, folder.ID, folder.Version); err != nil {
		t.Fatal(err)
	}
	got, err = s.ProjectCounts(ctx, []string{project.ID})
	if err != nil || len(got) != 1 || got[project.ID] != (model.ProjectCounts{Chats: 1}) {
		t.Fatalf("after deletion = %+v, %v", got, err)
	}
}

func TestFileChatCounts(t *testing.T) {
	t.Parallel()
	s, project := chatFixture(t)
	ctx := t.Context()
	other, err := s.CreateProject(ctx, model.Project{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	root := newThread(t, s, chat.Thread{ProjectID: project.ID, DocumentID: "file"})
	newThread(t, s, chat.Thread{ProjectID: project.ID, DocumentID: "file"})
	newThread(t, s, chat.Thread{ProjectID: project.ID, DocumentID: "file", ParentThreadID: root.ID})
	newThread(t, s, chat.Thread{ProjectID: other.ID, DocumentID: "file"})
	newThread(t, s, chat.Thread{ProjectID: project.ID})
	archived := newThread(t, s, chat.Thread{ProjectID: project.ID, DocumentID: "hidden"})
	archived.ArchivedAt = ArchiveTimestamp()
	if _, err := s.UpdateChatThread(ctx, archived); err != nil {
		t.Fatal(err)
	}
	got, err := s.FileChatCounts(ctx, project.ID)
	if err != nil || len(got) != 1 || got["file"] != 2 {
		t.Fatalf("counts = %+v, %v", got, err)
	}
}
