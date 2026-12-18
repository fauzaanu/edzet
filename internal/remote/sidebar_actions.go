package remote

import (
	"context"
	"errors"
	"strings"

	"edzet/internal/app"
	"edzet/internal/browser/trail"
	"edzet/internal/model"
	"edzet/internal/presentations"
)

func (s *Session) sidebarActive(ctx context.Context, ap activeProject) []byte {
	if !s.allowed() {
		return failure("denied")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	return nil
}

// Only accept row IDs from the active vault. In particular a folder is
// either the target of a folder action or a document's destination, never
// a path. Vault deletes purge staged files and cannot be undone here.
func (s *Session) sidebarAction(ctx context.Context, ap activeProject, q command) []byte {
	denied := failure("denied")
	if fail := s.sidebarActive(ctx, ap); fail != nil {
		return fail
	}
	title := strings.TrimSpace(q.Message)
	if (q.Op == "create" || q.Op == "rename") && (title == "" || len(title) > 256 || strings.ContainsAny(title, "\x00\r\n")) {
		return failure("invalid")
	}
	switch q.Op {
	case "create":
		if q.DocumentID != "" || q.Version != 0 || (q.Kind == "folder" && q.FolderID != "") {
			return denied
		}
	case "rename", "reorder":
		if (q.DocumentID == "") == (q.FolderID == "") || (q.Op == "reorder" && q.Value != "up" && q.Value != "down") {
			return denied
		}
	case "move", "duplicate":
		if q.DocumentID == "" || (q.Op == "duplicate" && q.FolderID != "") {
			return denied
		}
	default:
		return denied
	}

	var folder model.Folder
	var destination *string
	if q.FolderID != "" {
		var err error
		folder, err = s.workspace.GetFolder(ctx, q.FolderID)
		if err != nil || folder.ProjectID != ap.project.ID || folder.DeletedAt != nil || folder.ParentID != nil {
			return denied
		}
		destination = &folder.ID
	}
	if q.Op == "create" {
		return s.sidebarCreate(ctx, ap, q.Kind, title, destination)
	}
	if q.DocumentID == "" {
		if folder.Version != q.Version {
			return failure("conflict")
		}
		if q.Op == "reorder" {
			return s.sidebarReorder(ctx, ap, q, nil)
		}
		if fail := s.sidebarActive(ctx, ap); fail != nil {
			return fail
		}
		folder.Name = title
		updated, err := s.workspace.UpdateFolder(ctx, folder, q.Version)
		return s.sidebarResult(ctx, ap, "folderId", updated.ID, updated.Version, err)
	}

	// Navigation lets the desktop flush or veto. A save during navigation
	// invalidates the phone's version, including for a duplicate.
	doc, err := s.workspace.GetDocument(ctx, q.DocumentID)
	if err != nil || doc.ProjectID != ap.project.ID || doc.DeletedAt != nil || !supported(doc.Kind) {
		return denied
	}
	if fail := s.sidebarActive(ctx, ap); fail != nil {
		return fail
	}
	if doc.Version != q.Version {
		return failure("conflict")
	}
	if s.navigate(ctx, ap.project.ID, doc.ID) != nil {
		return failure("blocked")
	}
	if fail := s.sidebarActive(ctx, ap); fail != nil {
		return fail
	}
	// Each workspace mutation compares the expected version in its write transaction.
	switch q.Op {
	case "rename":
		doc.Title = title
		doc, err = s.workspace.UpdateDocument(ctx, doc, q.Version)
	case "duplicate":
		doc, err = s.workspace.DuplicateProjectDocument(ctx, ap.project.ID, doc.ID, q.Version)
		if errors.Is(err, model.ErrValidation) {
			return failure("conflict")
		}
	case "move":
		position, fail := s.sidebarPosition(ctx, ap, destination)
		if fail != nil {
			return fail
		}
		doc, err = s.workspace.MoveDocument(ctx, model.DocumentMove{
			VersionedID: model.VersionedID{ID: doc.ID, Version: q.Version},
			ProjectID:   ap.project.ID, FolderID: destination, Position: position,
		})
	case "reorder":
		return s.sidebarReorder(ctx, ap, q, doc.FolderID)
	}
	return s.sidebarResult(ctx, ap, "documentId", doc.ID, doc.Version, err)
}

func (s *Session) sidebarPosition(ctx context.Context, ap activeProject, folder *string) (int, []byte) {
	docs, err := s.workspace.ListDocuments(ctx, ap.project.ID, folder)
	position := 0
	for _, d := range docs {
		position = max(position, d.Position+1)
	}
	if fail := s.sidebarActive(ctx, ap); fail != nil {
		return 0, fail
	}
	if err != nil {
		return 0, failure("denied")
	}
	return position, nil
}

func (s *Session) sidebarCreate(ctx context.Context, ap activeProject, kind, title string, folder *string) []byte {
	switch kind {
	case "folder":
		rows, err := s.workspace.ListFolders(ctx, ap.project.ID, nil)
		if fail := s.sidebarActive(ctx, ap); fail != nil {
			return fail
		}
		if err != nil {
			return failure("denied")
		}
		item := model.Folder{ProjectID: ap.project.ID, Name: title}
		for _, row := range rows {
			item.Position = max(item.Position, row.Position+1)
		}
		f, err := s.workspace.CreateFolder(ctx, item)
		return s.sidebarResult(ctx, ap, "folderId", f.ID, f.Version, err)
	case "spreadsheet":
		if fail := s.sidebarActive(ctx, ap); fail != nil {
			return fail
		}
		wb, err := s.workspace.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{ProjectID: ap.project.ID, FolderID: folder, Title: title})
		return s.sidebarResult(ctx, ap, "documentId", wb.ID, wb.Version, err)
	case "canvas":
		if fail := s.sidebarActive(ctx, ap); fail != nil {
			return fail
		}
		board, err := s.workspace.CreateCanvas(ctx, ap.project.ID, folder, title)
		return s.sidebarResult(ctx, ap, "documentId", board.ID, int(board.Version), err)
	case "note", "presentation", "browser":
	default:
		return failure("denied")
	}
	item := model.Document{ProjectID: ap.project.ID, FolderID: folder, Title: title, Kind: model.DocumentKind(kind)}
	switch item.Kind {
	case model.DocumentPresentation:
		deck := presentations.Deck{Settings: presentations.DefaultSettings(presentations.Size16x9)}
		slide := deck.NewSlide("title")
		slide.SetPlaceholder("title", title)
		deck.Slides = []presentations.Slide{slide}
		item.Body = presentations.Serialize(deck)
	case model.DocumentBrowser:
		// Initialize a valid trail without switching the desktop's active browser file.
		item.Body = trail.SerializeStored(trail.NewDocument())
	}
	position, fail := s.sidebarPosition(ctx, ap, folder)
	if fail != nil {
		return fail
	}
	item.Position = position
	doc, err := s.workspace.CreateDocument(ctx, item)
	return s.sidebarResult(ctx, ap, "documentId", doc.ID, doc.Version, err)
}

func (s *Session) sidebarReorder(ctx context.Context, ap activeProject, q command, parent *string) []byte {
	order := model.SiblingOrder{ProjectID: ap.project.ID, ParentID: parent}
	key, id := "documentId", q.DocumentID
	if id == "" {
		key, id = "folderId", q.FolderID
		rows, err := s.workspace.ListFolders(ctx, ap.project.ID, nil)
		if err != nil {
			return failure("unavailable")
		}
		for _, row := range rows {
			order.Items = append(order.Items, model.VersionedID{ID: row.ID, Version: row.Version})
		}
	} else {
		rows, err := s.workspace.ListDocuments(ctx, ap.project.ID, parent)
		if err != nil {
			return failure("unavailable")
		}
		for _, row := range rows {
			order.Items = append(order.Items, model.VersionedID{ID: row.ID, Version: row.Version})
		}
	}
	for i, row := range order.Items {
		if row.ID != id {
			continue
		}
		if row.Version != q.Version {
			return failure("conflict")
		}
		j := i - 1
		if q.Value == "down" {
			j = i + 1
		}
		if j < 0 || j >= len(order.Items) {
			return failure("invalid")
		}
		order.Items[i], order.Items[j] = order.Items[j], order.Items[i]
		if fail := s.sidebarActive(ctx, ap); fail != nil {
			return fail
		}
		var err error
		if q.DocumentID == "" {
			_, err = s.workspace.ReorderFolders(ctx, order)
		} else {
			_, err = s.workspace.ReorderDocuments(ctx, order)
		}
		return s.sidebarResult(ctx, ap, key, id, q.Version+1, err)
	}
	return failure("conflict")
}

func (s *Session) sidebarResult(ctx context.Context, ap activeProject, key, id string, version int, err error) []byte {
	if fail := s.sidebarActive(ctx, ap); fail != nil {
		return fail
	}
	if errors.Is(err, model.ErrConflict) {
		return failure("conflict")
	}
	if err != nil {
		return failure("unavailable")
	}
	return encode(map[string]any{"ok": true, key: id, "version": version})
}
