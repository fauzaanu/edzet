package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"edzet/internal/browser"
	"edzet/internal/browser/trail"
	"edzet/internal/model"
	"edzet/internal/vault"
)

// Browser workspaces are documents of kind "browser". On disk (.edzet), their
// frontmatter holds active_node, zoom, appearance, and viewport alongside
// standard Edzet keys while the file body is clean Trail & Annotations
// Markdown. In SQLite, the settings travel in a single-line stored header
// stripped on vault sync, export, revision preview, and indexing.

// browserFromFile joins a browser vault file's frontmatter settings and clean
// Markdown body into the stored SQLite body.
func browserFromFile(file vault.File) string {
	meta := file.BrowserMeta()
	if meta.ActiveNode == "" {
		if parsed, err := trail.ParseMarkdown(file.Body); err == nil && parsed.Meta.ActiveNode != "" {
			meta.ActiveNode = parsed.Meta.ActiveNode
		}
	}
	return trail.JoinStored(meta, file.Body)
}

// browserToFile splits a stored browser body into YAML frontmatter settings
// and clean Markdown body. If stored carries no settings header (for example,
// a direct Markdown update), existing frontmatter settings on file are
// preserved and active_node is reconciled with the Markdown Trail.
func browserToFile(file *vault.File, stored string) error {
	meta, markdown, hasHeader := trail.SplitStored(stored)
	if !hasHeader {
		meta = file.BrowserMeta()
		if parsed, err := trail.ParseMarkdown(markdown); err == nil {
			meta.ActiveNode = parsed.Meta.ActiveNode
		}
	} else if meta.ActiveNode == "" {
		if parsed, err := trail.ParseMarkdown(markdown); err == nil && parsed.Meta.ActiveNode != "" {
			meta.ActiveNode = parsed.Meta.ActiveNode
		}
	}
	file.Body = markdown
	return file.SetBrowserMeta(meta)
}

// BrowserFileSummary describes a kind: browser document without its full trail
// or annotation bodies.
type BrowserFileSummary struct {
	ID              string  `json:"id"`
	ProjectID       string  `json:"projectId"`
	FolderID        *string `json:"folderId"`
	Title           string  `json:"title"`
	Version         int     `json:"version"`
	UpdatedAt       string  `json:"updatedAt"`
	ActiveNode      string  `json:"activeNode,omitempty"`
	ActiveURL       string  `json:"activeUrl,omitempty"`
	NodeCount       int     `json:"nodeCount"`
	AnnotationCount int     `json:"annotationCount"`
}

// BrowserFileDocument pairs a persisted kind: browser document's metadata with
// its parsed Trail & Annotations model.
type BrowserFileDocument struct {
	ID        string         `json:"id"`
	ProjectID string         `json:"projectId"`
	FolderID  *string        `json:"folderId"`
	Title     string         `json:"title"`
	Version   int            `json:"version"`
	UpdatedAt string         `json:"updatedAt"`
	Document  trail.Document `json:"document"`
}

// CreateBrowserFileRequest creates a new kind: browser .edzet file in the vault
// root or a folder.
type CreateBrowserFileRequest struct {
	ProjectID  string                     `json:"projectId,omitempty"`
	FolderID   *string                    `json:"folderId,omitempty"`
	Title      string                     `json:"title,omitempty"`
	InitialURL string                     `json:"initialUrl,omitempty"`
	PageTitle  string                     `json:"pageTitle,omitempty"`
	Meta       *trail.BrowserSettingsMeta `json:"meta,omitempty"`
}

// ExtractBrowserNodeRequest extracts a single TrailNode and its annotations
// into a standalone kind: browser file in the same folder.
type ExtractBrowserNodeRequest struct {
	DocumentID string `json:"documentId"`
	NodeID     string `json:"nodeId"`
	Title      string `json:"title,omitempty"`
}

func (w *Workspace) browserDocument(ctx context.Context, id string) (model.Document, trail.Document, error) {
	if strings.TrimSpace(id) == "" {
		return model.Document{}, trail.Document{}, invalid("browser document id is required")
	}
	doc, err := w.GetDocument(ctx, id)
	if err != nil {
		return model.Document{}, trail.Document{}, err
	}
	if doc.Kind != model.DocumentBrowser {
		return model.Document{}, trail.Document{}, invalid("document %s is not a browser workspace", id)
	}
	parsed, err := trail.Parse(doc.Body)
	if err != nil {
		return model.Document{}, trail.Document{}, invalid("%s", err.Error())
	}
	return doc, parsed, nil
}

func toBrowserFileDocument(doc model.Document, parsed trail.Document) BrowserFileDocument {
	return BrowserFileDocument{
		ID:        doc.ID,
		ProjectID: doc.ProjectID,
		FolderID:  doc.FolderID,
		Title:     doc.Title,
		Version:   doc.Version,
		UpdatedAt: doc.UpdatedAt,
		Document:  parsed,
	}
}

// ListBrowserFiles lists all kind: browser documents in projectID (or the open
// vault when projectID is empty), in sidebar order.
func (w *Workspace) ListBrowserFiles(ctx context.Context, projectID string) ([]BrowserFileSummary, error) {
	if projectID == "" {
		opened, err := w.GetOpenFolder(ctx)
		if err != nil {
			return nil, err
		}
		projectID = opened.Workspace.ID
	}
	docs, err := w.ListProjectDocuments(ctx, projectID)
	if err != nil {
		return nil, err
	}
	result := []BrowserFileSummary{}
	for _, doc := range docs {
		if doc.Kind != model.DocumentBrowser {
			continue
		}
		summary := BrowserFileSummary{
			ID:        doc.ID,
			ProjectID: doc.ProjectID,
			FolderID:  doc.FolderID,
			Title:     doc.Title,
			Version:   doc.Version,
			UpdatedAt: doc.UpdatedAt,
		}
		if parsed, err := trail.Parse(doc.Body); err == nil {
			summary.ActiveNode = parsed.Meta.ActiveNode
			summary.NodeCount = len(parsed.Nodes)
			summary.AnnotationCount = len(parsed.Annotations)
			if active := parsed.ActiveNode(); active != nil {
				summary.ActiveURL = active.URL
			}
		}
		result = append(result, summary)
	}
	return result, nil
}

// GetBrowserFile loads a kind: browser document and its parsed Trail & Annotations.
func (w *Workspace) GetBrowserFile(ctx context.Context, id string) (BrowserFileDocument, error) {
	doc, parsed, err := w.browserDocument(ctx, id)
	if err != nil {
		return BrowserFileDocument{}, err
	}
	return toBrowserFileDocument(doc, parsed), nil
}

// ValidateResearchTitle rejects generic defaults, including numbered copies.
// Compare a normalized key only, preserving the user's original script and spelling.
func ValidateResearchTitle(title string) error {
	key := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, title)
	switch strings.TrimRightFunc(key, unicode.IsNumber) {
	case "", "untitled", "untitledbrowser", "untitledbrowserfile", "untitleddocument", "newbrowser", "newtab", "newfile", "browser", "browserfile", "research", "webresearch", "search", "blank", "aboutblank", "test", "placeholder":
		return invalid("use a descriptive newFileTitle for this research topic or a named Browser documentId")
	}
	return nil
}

// EnsureBrowserDocument serializes implicit opens from the toolbar and tools.
// An explicit id is a strict binding: never redirect a stale tab to another file.
func (w *Workspace) EnsureBrowserDocument(ctx context.Context, projectID, documentID string) (BrowserFileDocument, error) {
	return w.ensureBrowserDocument(ctx, projectID, documentID, "", true)
}

func (w *Workspace) ensureBrowserDocument(ctx context.Context, projectID, documentID, newTitle string, selectFile bool) (BrowserFileDocument, error) {
	w.browserMu.Lock()
	defer w.browserMu.Unlock()
	var targetPath string
	var isBackground bool
	opened, err := w.GetOpenFolder(ctx)
	if err == nil && opened.Path != "" && (projectID == "" || projectID == opened.Workspace.ID) {
		projectID = opened.Workspace.ID
		targetPath = opened.Path
	} else if projectID != "" {
		sidebar, sErr := w.SidebarFolder(ctx, projectID)
		if sErr != nil || sidebar.Path == "" {
			return BrowserFileDocument{}, invalid("open the matching project before browsing")
		}
		projectID = sidebar.Workspace.ID
		targetPath = sidebar.Path
		isBackground = true
		selectFile = false
	} else {
		if err != nil {
			return BrowserFileDocument{}, err
		}
		return BrowserFileDocument{}, invalid("open the matching project before browsing")
	}
	if documentID == "" && newTitle == "" {
		files, err := w.ListBrowserFiles(ctx, projectID)
		if err != nil {
			return BrowserFileDocument{}, err
		}
		newest := ""
		for _, file := range files {
			if browser.AgentBinding(ctx) && ValidateResearchTitle(file.Title) != nil {
				continue
			}
			if file.ID == w.browserDocumentID {
				documentID = file.ID
				break
			}
			if documentID == "" || file.UpdatedAt > newest {
				documentID, newest = file.ID, file.UpdatedAt
			}
		}
	}
	var doc BrowserFileDocument
	if documentID == "" {
		if browser.AgentBinding(ctx) {
			if err := ValidateResearchTitle(newTitle); err != nil {
				return BrowserFileDocument{}, err
			}
		}
		doc, err = w.createBrowserFile(ctx, CreateBrowserFileRequest{ProjectID: projectID, Title: newTitle})
	} else {
		doc, err = w.GetBrowserFile(ctx, documentID)
	}
	if err != nil {
		return BrowserFileDocument{}, err
	}
	if browser.AgentBinding(ctx) {
		if err := ValidateResearchTitle(doc.Title); err != nil {
			return BrowserFileDocument{}, err
		}
	}
	if doc.ProjectID != projectID {
		return BrowserFileDocument{}, invalid("browser file belongs to another project")
	}
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	if !isBackground && (w.activeProject != projectID || w.opened != targetPath) {
		return BrowserFileDocument{}, invalid("open project changed while preparing browser")
	}
	entry, err := w.store.VaultDocumentEntry(ctx, projectID, doc.ID)
	if err != nil {
		return BrowserFileDocument{}, err
	}
	disk, err := vault.Open(targetPath)
	if err != nil {
		return BrowserFileDocument{}, err
	}
	defer disk.Close()
	if _, err = checkedBytes(disk, entry); err != nil {
		return BrowserFileDocument{}, err
	}
	if selectFile {
		w.browserDocumentID = doc.ID
	}
	return doc, nil
}

// NewBrowserTarget saves a separate Trail without changing the selected file.
func (w *Workspace) NewBrowserTarget(ctx context.Context, projectID, title string) (string, string, error) {
	if err := ValidateResearchTitle(title); err != nil {
		return "", "", err
	}
	doc, err := w.ensureBrowserDocument(ctx, projectID, "", strings.TrimSpace(title), false)
	return doc.ProjectID, doc.ID, err
}

// ResolveBrowserFile binds a native tab to the durable workspace document.
func (w *Workspace) ResolveBrowserFile(ctx context.Context, projectID, documentID string) (string, string, error) {
	// Background redirects must not change which file the next tab uses.
	doc, err := w.ensureBrowserDocument(ctx, projectID, documentID, "", documentID == "")
	return doc.ProjectID, doc.ID, err
}

// CreateBrowserFile creates a new kind: browser .edzet document in the vault.
func (w *Workspace) CreateBrowserFile(ctx context.Context, req CreateBrowserFileRequest) (BrowserFileDocument, error) {
	w.browserMu.Lock()
	defer w.browserMu.Unlock()
	doc, err := w.createBrowserFile(ctx, req)
	if err == nil {
		w.browserDocumentID = doc.ID
	}
	return doc, err
}

func (w *Workspace) createBrowserFile(ctx context.Context, req CreateBrowserFileRequest) (BrowserFileDocument, error) {
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		opened, err := w.GetOpenFolder(ctx)
		if err != nil {
			return BrowserFileDocument{}, err
		}
		projectID = opened.Workspace.ID
	}
	tdoc := trail.NewDocument()
	if req.Meta != nil {
		tdoc.Meta = *req.Meta
		tdoc.Meta.Normalize()
	}
	if initialURL := strings.TrimSpace(req.InitialURL); initialURL != "" {
		tdoc.AddRoot(initialURL, req.PageTitle)
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = strings.TrimSpace(req.PageTitle)
	}
	if title == "" {
		title = "Untitled browser"
	}
	return w.createBrowserDocument(ctx, projectID, req.FolderID, title, tdoc)
}

func (w *Workspace) createBrowserDocument(ctx context.Context, projectID string, folderID *string, title string, tdoc trail.Document) (BrowserFileDocument, error) {
	siblings, err := w.ListDocuments(ctx, projectID, folderID)
	if err != nil {
		return BrowserFileDocument{}, err
	}
	position := 0
	for _, sibling := range siblings {
		position = max(position, sibling.Position+1)
	}
	tdoc.Normalize()
	stored := trail.SerializeStored(tdoc)
	created, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		FolderID:  folderID,
		Kind:      model.DocumentBrowser,
		Title:     title,
		Body:      stored,
		Position:  position,
	})
	if err != nil {
		return BrowserFileDocument{}, err
	}
	return toBrowserFileDocument(created, tdoc), nil
}

// SaveBrowserFile replaces a kind: browser document's Trail, Annotations, and
// settings metadata at the expected version.
func (w *Workspace) SaveBrowserFile(ctx context.Context, id string, version int, tdoc trail.Document) (BrowserFileDocument, error) {
	doc, _, err := w.browserDocument(ctx, id)
	if err != nil {
		return BrowserFileDocument{}, err
	}
	if doc.Version != version {
		return BrowserFileDocument{}, &model.Error{
			Code:    model.ErrConflict,
			Message: fmt.Sprintf("browser workspace changed: expected version %d, found %d; read it again before saving", version, doc.Version),
		}
	}
	tdoc.Normalize()
	doc.Body = trail.SerializeStored(tdoc)
	updated, err := w.UpdateDocument(ctx, doc, version)
	if err != nil {
		return BrowserFileDocument{}, err
	}
	return toBrowserFileDocument(updated, tdoc), nil
}

// EditBrowserFile applies edit to the parsed trail.Document of a kind: browser
// file at the expected version and saves the result.
func (w *Workspace) EditBrowserFile(ctx context.Context, id string, version int, edit func(*trail.Document) error) (BrowserFileDocument, error) {
	doc, parsed, err := w.browserDocument(ctx, id)
	if err != nil {
		return BrowserFileDocument{}, err
	}
	if doc.Version != version {
		return BrowserFileDocument{}, &model.Error{
			Code:    model.ErrConflict,
			Message: fmt.Sprintf("browser workspace changed: expected version %d, found %d; read it again before editing", version, doc.Version),
		}
	}
	if err := edit(&parsed); err != nil {
		var domain *model.Error
		if errors.As(err, &domain) {
			return BrowserFileDocument{}, err
		}
		return BrowserFileDocument{}, invalid("%s", err.Error())
	}
	parsed.Normalize()
	doc.Body = trail.SerializeStored(parsed)
	updated, err := w.UpdateDocument(ctx, doc, version)
	if err != nil {
		return BrowserFileDocument{}, err
	}
	return toBrowserFileDocument(updated, parsed), nil
}

// ExtractBrowserNode extracts a single TrailNode and its annotations into a
// standalone kind: browser .edzet file in the same project and folder.
func (w *Workspace) ExtractBrowserNode(ctx context.Context, req ExtractBrowserNodeRequest) (BrowserFileDocument, error) {
	srcDoc, srcTrail, err := w.browserDocument(ctx, req.DocumentID)
	if err != nil {
		return BrowserFileDocument{}, err
	}
	extracted, err := srcTrail.ExtractSingleNode(req.NodeID)
	if err != nil {
		return BrowserFileDocument{}, invalid("%s", err.Error())
	}
	title := strings.TrimSpace(req.Title)
	if title == "" && len(extracted.Nodes) > 0 {
		title = strings.TrimSpace(extracted.Nodes[0].Title)
	}
	if title == "" {
		title = "Extracted page"
	}
	return w.createBrowserDocument(ctx, srcDoc.ProjectID, srcDoc.FolderID, title, extracted)
}
