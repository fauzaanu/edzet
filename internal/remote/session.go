// Package remote projects a scoped view of one running Edzet
// workspace. Pairing includes Chat and project changes within that vault.
package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"

	"edzet/internal/app"
	"edzet/internal/model"
)

type Navigate func(ctx context.Context, projectID, documentID string) error

type Session struct {
	access        *access
	workspace     *app.Workspace
	projectID     string
	path          string
	navigate      Navigate
	sidebarReader SidebarReader
	browser       BrowserDisplay
	browserMu     sync.Mutex
	lastFrame     browserTarget
	mu            sync.Mutex
	pages         *pageTransfer
}

// NewSession pins the grant before a phone can connect. A phone never chooses
// the vault, even on reconnect.
func NewSession(ctx context.Context, workspace *app.Workspace, path string, navigate Navigate) (*Session, error) {
	folder, err := workspace.GetOpenFolder(ctx)
	if err != nil || path == "" || folder.Path != path || folder.Workspace.ID == "" || navigate == nil {
		return nil, errors.New("Edzet Remote requires the authorized vault to be open")
	}
	return &Session{workspace: workspace, projectID: folder.Workspace.ID, path: path, navigate: navigate}, nil
}

type request struct {
	Op         string `json:"op"`
	ProjectID  string `json:"projectId"`
	DocumentID string `json:"documentId"`
}

type file struct {
	Metric    string             `json:"metric"`
	Language  string             `json:"language"`
	Chats     int                `json:"chats"`
	Design    bool               `json:"design"`
	ID        string             `json:"id"`
	Title     string             `json:"title"`
	Kind      model.DocumentKind `json:"kind"`
	Version   int                `json:"version"`
	FolderID  string             `json:"folderId,omitempty"`
	Folder    string             `json:"folder,omitempty"`
	UpdatedAt string             `json:"updatedAt"`
}

func encode(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil || len(data) > 1<<20 {
		return failure("too_large")
	}
	return data
}

func failure(code string) []byte {
	data, _ := json.Marshal(map[string]any{"ok": false, "error": code})
	return data
}

func supported(kind model.DocumentKind) bool {
	return model.IsValidDocumentKind(string(kind))
}

func (s *Session) active(ctx context.Context) (model.Project, bool) {
	f, err := s.workspace.GetOpenFolder(ctx)
	return f.Workspace, err == nil && ctx.Err() == nil && f.Path == s.path && f.Workspace.ID == s.projectID
}

func (s *Session) Handle(ctx context.Context, data []byte) []byte {
	var req command
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if len(data) > 64<<10 || dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		return failure("invalid")
	}
	if req.Op != "chunk" {
		s.clearPages(ctx)
	}
	switch req.Op {
	case "rename", "duplicate", "move", "reorder":
		if req.Offset != 0 || req.Version <= 0 {
			return failure("invalid")
		}
		return s.action(ctx, req)
	}
	if req.Op == "chatUpload" && req.Version == 0 {
		return s.action(ctx, req)
	}
	if req.Op != "chunk" && (req.Version != 0 || req.Offset != 0) {
		return failure("invalid")
	}
	switch req.Op {
	case "threads", "newChat", "messages", "send", "stop", "create",
		"chatSettings", "chatRename", "chatArchive", "chatRestore", "chatArchived":
		return s.action(ctx, req)
	case "browser":
		return s.browserDisplay(ctx, req)
	case "sidebar":
		return s.sidebar(ctx, req, s.sidebarReader)
	case "list":
		if req.ProjectID != "" || req.DocumentID != "" {
			return failure("invalid")
		}
	case "search":
		if req.ProjectID != s.projectID || req.DocumentID != "" {
			return failure("denied")
		}
	case "open", "source", "html", "workbook", "preview", "pages", "design", "chunk":
		if req.ProjectID != s.projectID || req.DocumentID == "" {
			s.clearPages(ctx)
			return failure("denied")
		}
	default:
		return failure("invalid")
	}
	project, ok := s.active(ctx)
	if !ok {
		s.clearPages(ctx)
		return failure("denied")
	}
	if req.Op == "chunk" {
		return s.nextPages(ctx, req.DocumentID, req.Version, req.Offset)
	}
	// Only list/search need every body. Resolve a single file through the
	// same visibility and top-level folder constraints as the sidebar.
	var docs []model.Document
	if req.Op == "list" || req.Op == "search" {
		var err error
		docs, err = s.workspace.ListProjectDocuments(ctx, s.projectID)
		if err != nil {
			return failure("unavailable")
		}
	} else {
		d, ok := s.visibleDocument(ctx, req.DocumentID)
		if !ok {
			return failure("denied")
		}
		docs = []model.Document{d}
	}
	if _, ok := s.active(ctx); !ok {
		return failure("denied")
	}
	if req.Op == "search" {
		return s.searchFiles(ctx, docs, req.Message)
	}
	names := map[string]string{}
	folderRows := []map[string]any{}
	var counts map[string]int
	if req.Op == "list" {
		counts, _ = s.workspace.FileChatCounts(ctx, s.projectID)
		folders, err := s.workspace.ListFolders(ctx, s.projectID, nil)
		if err != nil {
			return failure("unavailable")
		}
		for _, folder := range folders {
			if folder.ProjectID == s.projectID && folder.ParentID == nil && folder.DeletedAt == nil {
				names[folder.ID] = folder.Name
				folderRows = append(folderRows, map[string]any{"id": folder.ID, "name": folder.Name, "version": folder.Version})
			}
		}
	}
	files := make([]file, 0, len(docs))
	for _, d := range docs {
		if d.ProjectID != s.projectID || d.DeletedAt != nil || !supported(d.Kind) {
			continue
		}
		if req.Op == "list" {
			item := file{Metric: metric(d), Language: language(d), Chats: counts[d.ID], Design: s.hasDesign(d), ID: d.ID, Title: d.Title, Kind: d.Kind, Version: d.Version, UpdatedAt: d.UpdatedAt}
			if d.FolderID != nil {
				item.FolderID = *d.FolderID
				item.Folder = names[*d.FolderID]
			}
			files = append(files, item)
			continue
		}
		if d.ID != req.DocumentID {
			continue
		}
		if req.Op == "design" && !s.hasDesign(d) {
			return failure("denied")
		}
		if req.Op == "design" || req.Op == "pages" {
			if d.Kind == model.DocumentPresentation && req.Op == "pages" {
				data, err := s.workspace.RemoteSlides(ctx, s.projectID, d.ID, d.Version)
				if err != nil || len(data) == 0 {
					return failure("unavailable")
				}
				return s.transferPages(ctx, d, data)
			}
			if req.Op == "pages" {
				d.HTMLCSS = nil
			}
			return s.startPages(ctx, d)
		}
		if req.Op != "open" {
			var reply []byte
			switch req.Op {
			case "preview":
				if d.Kind == model.DocumentBrowser {
					reply = browserPreview(d)
				} else {
					reply = preview(ctx, d)
				}
			case "source":
				reply = markdownSource(d)
			case "html":
				reply = s.htmlPreview(ctx, d)
			case "workbook":
				if d.Kind != model.DocumentSpreadsheet {
					return failure("denied")
				}
				reply = s.startWorkbook(ctx, d)
			default:
				return failure("invalid")
			}
			// A renderer can finish after an edit, deletion or project switch.
			current, visible := s.visibleDocument(ctx, d.ID)
			if _, ok := s.active(ctx); !ok || !visible || current.Version != d.Version || current.Kind != d.Kind {
				return failure("denied")
			}
			return reply
		}
		if s.navigate(ctx, s.projectID, d.ID) != nil {
			return failure("blocked")
		}
		if _, ok := s.active(ctx); !ok {
			return failure("denied")
		}
		return []byte(`{"ok":true}`)
	}
	if req.Op != "list" {
		return failure("denied")
	}
	summary, _ := s.workspace.ProjectCounts(ctx, []string{s.projectID})
	if _, ok := s.active(ctx); !ok {
		return failure("denied")
	}
	return encode(map[string]any{"ok": true, "chats": summary[s.projectID].Chats, "projectId": s.projectID, "projectName": project.Name, "actions": s.allowed(), "folders": folderRows, "files": files})
}

func (s *Session) hasDesign(d model.Document) bool {
	return markdownKind(d.Kind) && d.HTMLCSS != nil && s.workspace.HTMLDesignEnabled()
}

func (s *Session) visibleDocument(ctx context.Context, id string) (model.Document, bool) {
	d, err := s.workspace.GetDocument(ctx, id)
	if err != nil || d.ProjectID != s.projectID || d.DeletedAt != nil || !supported(d.Kind) {
		return model.Document{}, false
	}
	if d.FolderID != nil {
		f, err := s.workspace.GetFolder(ctx, *d.FolderID)
		if err != nil || f.ProjectID != s.projectID || f.ParentID != nil || f.DeletedAt != nil {
			return model.Document{}, false
		}
	}
	return d, true
}
