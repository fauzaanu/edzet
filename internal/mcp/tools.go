package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/updater"
	"edzet/internal/vault"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type idInput struct {
	ID string `json:"id"`
}
type pagination struct {
	Limit  int `json:"limit,omitempty" jsonschema:"Page size, defaults to 50 and cannot exceed 100"`
	Offset int `json:"offset,omitempty"`
}
type page[T any] struct {
	Items      []T  `json:"items"`
	NextOffset *int `json:"nextOffset,omitempty"`
}

func paginate[T any](items []T, p pagination, err error) (page[T], error) {
	if err != nil {
		return page[T]{}, err
	}
	if p.Limit < 0 || p.Limit > 100 || p.Offset < 0 {
		return page[T]{}, &model.Error{Code: model.ErrValidation, Message: "limit must be 1 to 100 and offset must be nonnegative"}
	}
	if p.Limit == 0 {
		p.Limit = 50
	}
	start := min(p.Offset, len(items))
	end := start + min(p.Limit, len(items)-start)
	result := page[T]{Items: append([]T{}, items[start:end]...)}
	if end < len(items) {
		result.NextOffset = &end
	}
	return result, nil
}

// targetProject picks the workspace new content goes into. When id is empty,
// it defaults to the active chat run's project (when present) before falling
// back to the open folder, and refuses folders the user cannot see in the Edzet
// sidebar.
func targetProject(ctx context.Context, w *app.Workspace, id string) (string, error) {
	if id == "" {
		if run, ok := ai.GrantOptionsFromContext(ctx); ok && run.ProjectID != "" {
			id = run.ProjectID
		}
	}
	if id == "" {
		open, err := w.GetOpenFolder(ctx)
		if err == nil && open.Path != "" {
			if info, err := os.Stat(open.Path); err == nil && info.IsDir() {
				return open.Workspace.ID, nil
			}
		}
		return "", &model.Error{Code: model.ErrValidation, Message: "no folder is open in Edzet; open a folder in Edzet or pass an eligible projectId from edzet_get_mcp_context / edzet_list_open_folders"}
	}
	if _, err := w.SidebarFolder(ctx, id); err == nil {
		return id, nil
	} else if !errors.Is(err, model.ErrNotFound) {
		return "", err
	}
	if w.OpenVaultPath() == "" {
		if exists, err := w.UnboundProject(ctx, id); err != nil {
			return "", err
		} else if exists {
			return id, nil
		}
	}
	return "", &model.Error{Code: model.ErrValidation, Message: "projectId " + strconv.Quote(id) + " is not a folder in the Edzet sidebar (an eligible open sidebar folder is required)"}
}

func registerTools(cat *toolCatalog, w *app.Workspace, e *app.Exports, p *plugins.Manager, sk *skills.Manager) {
	// Stored chat threads are readable by every catalog. The sub-agent tools
	// of the same category are added per process in buildCatalogFor.
	defer registerChatThreadTools(cat, w)
	// workspace
	registerMCPContext(cat, w, p)
	tool(cat, "workspace", "get_workspace", "Get workspace readiness and schema version.", func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (model.Workspace, error) {
		return w.GetWorkspace(ctx)
	})
	tool(cat, "workspace", "get_project", "Get a workspace by ID. Each open vault folder is one workspace.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Project, error) {
		return w.GetProject(ctx, in.ID)
	})
	tool(cat, "workspace", "list_projects", "List registered workspaces with the open folder first.", func(ctx context.Context, _ *sdk.CallToolRequest, in pagination) (page[model.Project], error) {
		items, err := w.ListProjects(ctx)
		return paginate(items, in, err)
	})
	tool(cat, "workspace", "list_open_folders", "List the folders opened in the desktop sidebar, in order, with document counts. The active one is the open vault; add or switch folders from the desktop.", func(ctx context.Context, _ *sdk.CallToolRequest, in pagination) (page[model.FolderCard], error) {
		items, err := w.ListFolderCards(ctx)
		return paginate(items, in, err)
	})
	tool(cat, "workspace", "update_project", "Update the workspace name at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Name string `json:"name,omitempty"`
	}) (model.Project, error) {
		return patch(ctx, req, in.VersionedID, w.GetProject, w.UpdateProject)
	})

	// updates: installing stays with the person at the desktop.
	tool(cat, "updates", "get_update_status", "Get the running Edzet version, update state, auto-check preference and the last release check. Never downloads or installs.", func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (updater.Status, error) {
		return w.GetUpdateStatus(ctx)
	})
	tool(cat, "updates", "check_updates", "Check Edzet's official GitHub releases for a newer version. Never downloads or installs; the person installs from Settings > Updates.", func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (updater.CheckResult, error) {
		return w.CheckForUpdates(ctx), nil
	})

	// folders
	tool(cat, "folders", "get_folder", "Get a folder by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Folder, error) {
		return w.GetFolder(ctx, in.ID)
	})
	tool(cat, "folders", "list_folders", "List the vault's folders with pagination. Folders are one level deep: each sits directly in the vault root.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID string `json:"projectId,omitempty"`
	}) (page[model.Folder], error) {
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return page[model.Folder]{}, err
		}
		items, err := w.ListFolders(ctx, projectID, nil)
		return paginate(items, in.pagination, err)
	})
	tool(cat, "folders", "create_folder", "Create a folder in the vault root. Folders cannot be nested.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string  `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the open folder"`
		Name      string  `json:"name"`
		ParentID  *string `json:"parentId,omitempty" jsonschema:"Leave empty. Nested folders are rejected."`
		Position  int     `json:"position,omitempty"`
	}) (model.Folder, error) {
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return model.Folder{}, err
		}
		return w.CreateFolder(ctx, model.Folder{ProjectID: projectID, Name: in.Name, ParentID: in.ParentID, Position: in.Position})
	})
	tool(cat, "folders", "update_folder", "Rename or reposition a folder at the expected version. Folders cannot be nested.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Name     string  `json:"name,omitempty"`
		ParentID *string `json:"parentId,omitempty" jsonschema:"Leave empty. Nested folders are rejected."`
		Position int     `json:"position,omitempty"`
	}) (model.Folder, error) {
		return patch(ctx, req, in.VersionedID, w.GetFolder, w.UpdateFolder)
	})
	tool(cat, "folders", "move_folder", "Change a folder's position in the vault root. A non-empty parentId is rejected because folders cannot be nested.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.FolderMove) (model.Folder, error) {
		return w.MoveFolder(ctx, in)
	})
	tool(cat, "folders", "reorder_folders", "Reorder the folders in the vault root. Pass every folder once with its version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.SiblingOrder) (page[model.Folder], error) {
		items, err := w.ReorderFolders(ctx, in)
		return page[model.Folder]{Items: items}, err
	})
	tool(cat, "folders", "delete_folder", "Delete a folder at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (app.WorkspaceChangedEvent, error) {
		return w.DeleteFolder(ctx, in.ID, in.Version)
	})

	// documents
	tool(cat, "documents", "get_document", "Get a document by ID, with its Markdown body and layout (page setup and styles).", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Document, error) {
		return w.GetDocument(ctx, in.ID)
	})
	tool(cat, "documents", "list_documents", "List the documents in the vault root, or in one folder, with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID string  `json:"projectId,omitempty"`
		FolderID  *string `json:"folderId,omitempty"`
	}) (page[model.Document], error) {
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return page[model.Document]{}, err
		}
		items, err := w.ListDocuments(ctx, projectID, in.FolderID)
		return paginate(items, in.pagination, err)
	})
	tool(cat, "documents", "search_documents", "Search document titles and Markdown bodies in the current project (or another visible Edzet sidebar folder via projectId), ignoring case. Returns compact matches with snippets, title matches first.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string  `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the current project or open folder"`
		Query     string  `json:"query" jsonschema:"Text to find, 1 to 200 characters"`
		FolderID  *string `json:"folderId,omitempty" jsonschema:"Limit the search to one folder"`
		Limit     int     `json:"limit,omitempty" jsonschema:"Maximum results, defaults to 20 and cannot exceed 100"`
	}) (page[model.DocumentMatch], error) {
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return page[model.DocumentMatch]{}, err
		}
		items, err := w.SearchProjectDocuments(ctx, projectID, in.Query, in.FolderID, in.Limit)
		return page[model.DocumentMatch]{Items: items}, err
	})
	tool(cat, "documents", "create_document", "Create a Markdown document as an .edzet file in the vault root or a folder. Use kind note unless the user asks for another kind. For page layout pass preset or layout; syntax: edzet_get_document_syntax.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string                  `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the open folder"`
		FolderID  *string                 `json:"folderId,omitempty"`
		Kind      model.DocumentKind      `json:"kind,omitempty"`
		Title     string                  `json:"title,omitempty"`
		Body      string                  `json:"body,omitempty"`
		Direction model.DocumentDirection `json:"direction,omitempty" jsonschema:"Document writing direction: auto, rtl, or ltr"`
		Position  int                     `json:"position,omitempty"`
		Layout    map[string]any          `json:"layout,omitempty" jsonschema:"edzet_layout: page, defaults, styles, headers, footers, watermark, numbering. Merged over the preset."`
		Preset    string                  `json:"preset,omitempty" jsonschema:"Starting layout: report, letter, letter-dv (Dhivehi), memo or form"`
	}) (documentWithWarnings, error) {
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return documentWithWarnings{}, err
		}
		if in.Kind == model.DocumentBrowser {
			if err := app.ValidateResearchTitle(in.Title); err != nil {
				return documentWithWarnings{}, err
			}
		}
		if (in.Kind == model.DocumentBrowser || in.Kind == model.DocumentCanvas || in.Kind == model.DocumentDesign) && (len(in.Layout) > 0 || strings.TrimSpace(in.Preset) != "") {
			return documentWithWarnings{}, &model.Error{Code: model.ErrValidation, Message: "browser workspaces, canvases and designs have no document layout or preset"}
		}
		created, err := w.CreateDocument(ctx, model.Document{ProjectID: projectID, FolderID: in.FolderID, Kind: in.Kind, Title: in.Title, Body: in.Body, Direction: in.Direction, Position: in.Position, Layout: in.Layout, Preset: in.Preset})
		if err != nil {
			return documentWithWarnings{}, err
		}
		return withWarnings(created), nil
	})
	tool(cat, "documents", "duplicate_document", "Copy a document into its folder as \"<Title> (Copy)\" with its body and frontmatter such as tags.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Document, error) {
		return w.DuplicateDocument(ctx, in.ID)
	})
	tool(cat, "documents", "import_document", "Convert a file of up to 2 MiB to an Edzet note in the open vault. Pass standard base64 for .edzet, .fuse, PDF, DOCX, DOC, RTF, ODT, webarchive, HTML, Markdown, or plain text.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID  string `json:"projectId,omitempty"`
		FolderID   string `json:"folderId,omitempty" jsonschema:"Direct subfolder ID. Omit for the active vault root."`
		Filename   string `json:"filename" jsonschema:"Filename with its extension"`
		DataBase64 string `json:"dataBase64" jsonschema:"Base64-encoded bytes, up to 2 MiB decoded"`
	}) (model.Document, error) {
		const limit = 2 << 20
		if len(in.DataBase64) > base64.StdEncoding.EncodedLen(limit) ||
			base64.StdEncoding.DecodedLen(len(in.DataBase64))-(len(in.DataBase64)-len(strings.TrimRight(in.DataBase64, "="))) > limit {
			return model.Document{}, &model.Error{Code: model.ErrValidation, Message: "MCP document import exceeds 2 MiB"}
		}
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return model.Document{}, err
		}
		return w.ImportDocumentBytesInProject(ctx, projectID, in.FolderID, in.Filename, in.DataBase64)
	})
	tool(cat, "documents", "update_document", "Update supplied document fields at the expected version. An omitted body is kept. For page layout use edzet_update_document_layout.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Kind      model.DocumentKind      `json:"kind,omitempty"`
		Title     string                  `json:"title,omitempty"`
		Body      string                  `json:"body,omitempty"`
		Direction model.DocumentDirection `json:"direction,omitempty" jsonschema:"Document writing direction: auto, rtl, or ltr"`
		FolderID  *string                 `json:"folderId,omitempty"`
		Position  int                     `json:"position,omitempty"`
	}) (documentWithWarnings, error) {
		updated, err := patch(ctx, req, in.VersionedID, w.GetDocument, w.UpdateDocument)
		if err != nil {
			return documentWithWarnings{}, err
		}
		return withWarnings(updated), nil
	})
	tool(cat, "documents", "move_document", "Move a document to the vault root or a folder at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.DocumentMove) (model.Document, error) {
		return w.MoveDocument(ctx, in)
	})
	tool(cat, "documents", "reorder_documents", "Reorder the documents in the vault root or one folder.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.SiblingOrder) (page[model.Document], error) {
		items, err := w.ReorderDocuments(ctx, in)
		return page[model.Document]{Items: items}, err
	})
	tool(cat, "documents", "delete_document", "Delete a document at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (app.WorkspaceChangedEvent, error) {
		return w.DeleteDocument(ctx, in.ID, in.Version)
	})
	tool(cat, "documents", "get_document_meta", "Read namespaced YAML frontmatter metadata stored under meta.<namespace> for a document.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		DocumentID string `json:"documentId"`
		Namespace  string `json:"namespace"`
	}) (map[string]any, error) {
		return w.GetDocumentMeta(ctx, in.DocumentID, in.Namespace)
	})
	tool(cat, "documents", "set_document_meta", "Update namespaced YAML frontmatter metadata stored under meta.<namespace> for a document.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		DocumentID string         `json:"documentId"`
		Namespace  string         `json:"namespace"`
		Data       map[string]any `json:"data"`
	}) (map[string]any, error) {
		return w.SetDocumentMeta(ctx, in.DocumentID, in.Namespace, in.Data)
	})
	tool(cat, "documents", "list_document_kinds", "List built-in document kinds and any custom document kinds contributed by enabled plugins.", func(_ context.Context, _ *sdk.CallToolRequest, _ struct{}) (page[plugins.DocumentKindSpec], error) {
		return page[plugins.DocumentKindSpec]{Items: w.ListDocumentKinds()}, nil
	})

	registerLayoutTools(cat, w)
	registerDesignTools(cat, w)
	registerPresentationTools(cat, w, e)
	registerSpreadsheetTools(cat, w, e)
	registerCanvasTools(cat, w)
	registerDesignStudioTools(cat, w, e)
	registerMailMergeTools(cat, w, e)

	// templates
	tool(cat, "templates", "get_template", "Get a template by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Template, error) {
		return w.GetTemplate(ctx, in.ID)
	})
	tool(cat, "templates", "list_templates", "List templates with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID *string `json:"projectId,omitempty"`
	}) (page[model.Template], error) {
		items, err := w.ListTemplates(ctx, in.ProjectID)
		return paginate(items, in.pagination, err)
	})
	tool(cat, "templates", "create_template", "Create a template.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID *string            `json:"projectId,omitempty"`
		Name      string             `json:"name"`
		Kind      model.DocumentKind `json:"kind"`
		Content   json.RawMessage    `json:"content,omitempty"`
	}) (model.Template, error) {
		return w.CreateTemplate(ctx, model.Template{ProjectID: in.ProjectID, Name: in.Name, Kind: in.Kind, Content: in.Content})
	})
	tool(cat, "templates", "update_template", "Update supplied template fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Name    string             `json:"name,omitempty"`
		Kind    model.DocumentKind `json:"kind,omitempty"`
		Content json.RawMessage    `json:"content,omitempty"`
	}) (model.Template, error) {
		return patch(ctx, req, in.VersionedID, w.GetTemplate, w.UpdateTemplate)
	})
	tool(cat, "templates", "delete_template", "Delete a template at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (operationResult, error) {
		return operationResult{OK: true}, w.DeleteTemplate(ctx, in.ID, in.Version)
	})
	tool(cat, "templates", "apply_template", "Create a document from a template.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.TemplateApplication) (model.Document, error) {
		var err error
		if in.ProjectID, err = targetProject(ctx, w, in.ProjectID); err != nil {
			return model.Document{}, err
		}
		return w.ApplyTemplate(ctx, in)
	})

	// revisions
	tool(cat, "revisions", "get_revision", "Get a revision by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Revision, error) {
		return w.GetRevision(ctx, in.ID)
	})
	tool(cat, "revisions", "list_revisions", "List revisions with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		DocumentID string `json:"documentId"`
	}) (page[model.Revision], error) {
		items, err := w.ListRevisions(ctx, in.DocumentID)
		return paginate(items, in.pagination, err)
	})
	tool(cat, "revisions", "create_snapshot", "Save a named snapshot of a document at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.SnapshotRequest) (model.Revision, error) {
		return w.CreateSnapshot(ctx, in)
	})
	tool(cat, "revisions", "restore_revision", "Restore a document to a saved revision. Edzet snapshots the current text first.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.RestoreRequest) (model.Document, error) {
		return w.RestoreRevision(ctx, in)
	})

	// media
	tool(cat, "media", "read_asset", "Read text from a vault asset in .edzet-assets/ or assets/ (supports page-ranged PDF extraction, DOCX, CSV, JSON, BibTeX/RIS, and text files). Use with edzet_browser_download to read downloaded PDFs with exact page numbers.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the current project or open folder"`
		Path      string `json:"path" jsonschema:"Vault-relative asset path under .edzet-assets/ or assets/, such as .edzet-assets/paper.pdf"`
		StartPage int    `json:"startPage,omitempty" jsonschema:"1-indexed starting PDF page number (default 1)"`
		EndPage   int    `json:"endPage,omitempty" jsonschema:"1-indexed ending PDF page number inclusive (default min(startPage+4, totalPages))"`
		Offset    int    `json:"offset,omitempty" jsonschema:"Character offset for reading non-PDF text or DOCX assets (default 0)"`
		MaxChars  int    `json:"maxChars,omitempty" jsonschema:"Maximum characters to return for non-PDF text or DOCX assets (default 24000)"`
	}) (app.ReadAssetResult, error) {
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return app.ReadAssetResult{}, err
		}
		return w.ReadVaultAsset(ctx, app.ReadAssetRequest{
			ProjectID: projectID,
			Path:      in.Path,
			StartPage: in.StartPage,
			EndPage:   in.EndPage,
			Offset:    in.Offset,
			MaxChars:  in.MaxChars,
		})
	})
	tool(cat, "media", "import_media", "Save an image, video or audio file of up to 8 MiB into the project vault's assets folder. Returns its vault path and Markdown to embed it in a document.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID  string `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the current project or open folder"`
		Filename   string `json:"filename" jsonschema:"File name with a supported media extension, such as cover.png"`
		DataBase64 string `json:"dataBase64" jsonschema:"Standard base64 file bytes, up to 8 MiB decoded"`
	}) (mediaImport, error) {
		if len(in.DataBase64) > base64.StdEncoding.EncodedLen(maxMCPMedia) {
			return mediaImport{}, &model.Error{Code: model.ErrValidation, Message: "MCP media import exceeds 8 MiB"}
		}
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return mediaImport{}, err
		}
		path, err := w.ImportMediaBytesForProject(ctx, projectID, in.Filename, in.DataBase64)
		if err != nil {
			return mediaImport{}, err
		}
		return mediaImport{Path: path, Markdown: mediaMarkdown(path)}, nil
	})
	tool(cat, "media", "delete_media", "Delete one file from the project vault's assets folder, such as assets/cover.png. A file that documents still reference is kept unless force is true.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the current project or open folder"`
		Path      string `json:"path" jsonschema:"Vault path from edzet_list_media, such as assets/cover.png"`
		Force     bool   `json:"force,omitempty" jsonschema:"Delete even when documents reference the file"`
	}) (operationResult, error) {
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return operationResult{}, err
		}
		err = w.DeleteMediaForProject(ctx, projectID, in.Path, in.Force)
		return operationResult{OK: err == nil}, err
	})

	// exports
	tool(cat, "exports", "export_document", "Export a document as Markdown, HTML, DOCX or PDF to a safe output location or as returned content.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.ExportRequest) (model.ExportResult, error) {
		// A deck would flatten into one long page here. Spreadsheets are
		// refused by the export service itself.
		d, err := w.GetDocument(ctx, in.DocumentID)
		if err != nil {
			return model.ExportResult{}, err
		}
		if d.Kind == model.DocumentPresentation {
			return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "Presentations export as PowerPoint, Markdown or HTML. Use edzet_export_presentation."}
		}
		return e.ExportDocument(ctx, in)
	})

	// settings
	tool(cat, "settings", "get_settings", "List non-secret workspace settings.", func(ctx context.Context, _ *sdk.CallToolRequest, in pagination) (page[model.Setting], error) {
		items, err := w.GetSettings(ctx)
		return paginate(items, in, err)
	})
	tool(cat, "settings", "update_settings", "Update non-secret settings at their expected versions. accentColor accepts #RRGGBB (default #087450). activeProjectColor and inactiveProjectColor accept #RRGGBB or an empty string for theme defaults.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Updates []struct {
			Key     model.SettingKey `json:"key"`
			Value   any              `json:"value"`
			Version int              `json:"version"`
		} `json:"updates"`
	}) (page[model.Setting], error) {
		updates := make([]model.SettingUpdate, 0, len(in.Updates))
		_, isAIRun := ai.GrantOptionsFromContext(ctx)
		for _, u := range in.Updates {
			if isAIRun && app.IsAgentSettingKey(u.Key) {
				return page[model.Setting]{}, &model.Error{Code: model.ErrUnauthorized, Message: "Agent & Chat settings can only be changed by the user in Settings → Agents & Chat."}
			}
			raw, err := json.Marshal(u.Value)
			if err != nil {
				return page[model.Setting]{}, &model.Error{Code: model.ErrValidation, Message: "invalid setting value"}
			}
			updates = append(updates, model.SettingUpdate{Key: u.Key, Value: raw, Version: u.Version})
		}
		items, err := w.UpdateSettings(ctx, updates)
		return page[model.Setting]{Items: items}, err
	})

	// batch
	tool(cat, "batch", "batch", "Execute ordered workspace changes in one transaction. Operations: update_project, create_folder, update_folder, delete_folder, move_folder, reorder_folders, create_document, update_document, delete_document, duplicate_document, move_document, reorder_documents, create_snapshot, restore_revision, create_template, update_template, delete_template, apply_template, update_settings and update_document_layout (payload layoutPatch: {id, version, patch}).", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Commands []batchCommand `json:"commands"`
	}) (app.WorkspaceChangedEvent, error) {
		if len(in.Commands) > app.MaxBatchCommands {
			return app.WorkspaceChangedEvent{}, &model.Error{Code: model.ErrValidation, Message: "batch must contain 1 to 64 commands"}
		}
		if _, isAIRun := ai.GrantOptionsFromContext(ctx); isAIRun {
			for _, cmd := range in.Commands {
				for _, u := range cmd.Settings {
					if app.IsAgentSettingKey(u.Key) {
						return app.WorkspaceChangedEvent{}, &model.Error{Code: model.ErrUnauthorized, Message: "Agent & Chat settings can only be changed by the user in Settings → Agents & Chat."}
					}
				}
			}
		}
		// Publication CSS is part of HTML Design. While that plugin is off a
		// batch cannot change it, and the saved design is kept.
		if !w.HTMLDesignEnabled() {
			for _, command := range in.Commands {
				if command.Document != nil {
					command.Document.HTMLCSS = nil
				}
			}
		}
		commands, indexes, err := batchCommands(ctx, w, in.Commands)
		if err != nil {
			return app.WorkspaceChangedEvent{}, err
		}
		event, err := w.Batch(ctx, commands)
		return event, originalIndex(err, indexes)
	})

	// plugins
	tool(cat, "plugins", "list_plugins", "List installed plugins with their source and enabled state.", func(_ context.Context, _ *sdk.CallToolRequest, in pagination) (page[plugins.Plugin], error) {
		items, err := p.List()
		return paginate(items, in, err)
	})
	tool(cat, "plugins", "enable_plugin", "Enable an installed plugin by ID. A plugin that is pending review (new, AI-written or changed over MCP) is refused until the user reviews and enables it in Plugins Studio.", func(_ context.Context, _ *sdk.CallToolRequest, in idInput) (plugins.Plugin, error) {
		return p.EnableFromMCP(in.ID)
	})
	tool(cat, "plugins", "disable_plugin", "Disable an installed plugin by ID.", func(_ context.Context, _ *sdk.CallToolRequest, in idInput) (plugins.Plugin, error) {
		return p.SetEnabled(in.ID, false)
	})
	tool(cat, "plugins", "get_plugin", "Get a plugin with the files in its folder. editable tells whether edzet_update_plugin_file may change it.", func(_ context.Context, _ *sdk.CallToolRequest, in idInput) (plugins.PluginDetail, error) {
		return p.Inspect(in.ID)
	})
	tool(cat, "plugins", "read_plugin_file", "Read a .js, .mjs, .css, .json, .md, .go, .py or .R file of a built-in or Edzet-managed plugin. The built-in plugins are working examples, for instance id reading-stats with path index.js.", func(ctx context.Context, _ *sdk.CallToolRequest, in pluginFileInput) (pluginFileContent, error) {
		if err := runMayReadPluginFile(ctx, sk, in.Path); err != nil {
			return pluginFileContent{}, err
		}
		content, err := p.ReadFile(in.ID, in.Path)
		return pluginFileContent{ID: in.ID, Path: in.Path, Content: content}, err
	})
	tool(cat, "plugins", "create_plugin", "Create a custom Edzet plugin in the managed plugins folder. It starts disabled and pending review: the user reviews and enables it in Plugins Studio. Read the plugin-builder skill for the full Plugins 2.0 API.", func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ID          string   `json:"id" jsonschema:"Lowercase letters, digits, hyphens or underscores, such as word-goal"`
		Name        string   `json:"name"`
		Description string   `json:"description,omitempty"`
		Version     string   `json:"version,omitempty" jsonschema:"Defaults to 1.0.0"`
		EntryCode   string   `json:"entryCode" jsonschema:"The JavaScript ES module saved as index.js. It must export activate(api)"`
		StylesCSS   string   `json:"stylesCss,omitempty" jsonschema:"Optional CSS saved as styles.css and loaded with the plugin"`
		Permissions []string `json:"permissions,omitempty" jsonschema:"Optional list of canonical permission strings for the manifest"`
		Enable      *bool    `json:"enable,omitempty" jsonschema:"Ignored. A new plugin always waits for the user to review and enable it"`
	}) (plugins.Plugin, error) {
		return p.Create(plugins.CreateInput{ID: in.ID, Name: in.Name, Description: in.Description, Version: in.Version,
			Author: "AI chat", EntryCode: in.EntryCode, StylesCSS: in.StylesCSS, Permissions: in.Permissions})
	})
	tool(cat, "plugins", "update_plugin_file", "Create or replace one file of a custom or GitHub plugin. The plugin is then paused and pending review until the user reviews and enables it in Plugins Studio. Built-in plugins and linked local folders are refused.", func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		pluginFileInput
		Content string `json:"content" jsonschema:"The whole file as UTF-8 text, up to 256 KiB"`
	}) (plugins.Plugin, error) {
		return p.WriteFileForReview(in.ID, in.Path, in.Content)
	})
	tool(cat, "plugins", "reload_plugins", "Reload plugin files in the open desktop app. Pass id for one plugin or omit it for every enabled plugin.", func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ID string `json:"id,omitempty"`
	}) (operationResult, error) {
		err := p.Reload(in.ID)
		return operationResult{OK: err == nil}, err
	})
	tool(cat, "plugins", "list_plugin_tools", "List the tools that enabled plugins expose, with their input schemas. Run one with edzet_call_plugin_tool.", func(_ context.Context, _ *sdk.CallToolRequest, _ struct{}) (page[plugins.Tool], error) {
		return page[plugins.Tool]{Items: p.AllTools()}, nil
	})
	tool(cat, "plugins", "call_plugin_tool", "Run a tool of an enabled plugin (headless or in the open desktop app) and return its JSON result.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		PluginID  string         `json:"pluginId"`
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments,omitempty" jsonschema:"Arguments that match the tool's input schema"`
	}) (pluginToolResult, error) {
		args := in.Arguments
		if args == nil {
			args = map[string]any{}
		}
		for _, pt := range p.AllTools() {
			if pt.PluginID == in.PluginID && pt.Name == in.Name {
				if err := plugins.ValidateToolInput(pt.InputSchema, args); err != nil {
					return pluginToolResult{}, &model.Error{Code: model.ErrValidation, Message: err.Error()}
				}
				break
			}
		}
		ctx = forwardToolProgress(ctx, req)
		if rawJSON, handled, err := p.ExecuteHeadlessTool(ctx, in.PluginID, in.Name, args, headlessEnv(p, w)); handled {
			if err != nil {
				return pluginToolResult{}, err
			}
			var decoded any
			if err := json.Unmarshal([]byte(rawJSON), &decoded); err != nil {
				decoded = rawJSON
			}
			return pluginToolResult{PluginID: in.PluginID, Name: in.Name, Result: decoded}, nil
		}
		result, err := p.CallTool(ctx, in.PluginID, in.Name, args)
		return pluginToolResult{PluginID: in.PluginID, Name: in.Name, Result: result}, err
	})

	// skills
	if sk != nil {
		tool(cat, "skills", "list_skills", "List available Agent Skills (bundled, user, and vault) with name, description, source, enabled state, and hasReferences.", func(ctx context.Context, _ *sdk.CallToolRequest, in pagination) (page[skills.Skill], error) {
			items, err := sk.List()
			items = runSkills(ctx, items)
			return paginate(items, in, err)
		})
		tool(cat, "skills", "read_skill", "Load a skill's full SKILL.md / skills.md instructions and list of companion files (Level-2 disclosure).", func(ctx context.Context, _ *sdk.CallToolRequest, in skillNameInput) (skills.SkillDetail, error) {
			return readableSkill(ctx, sk, in.Name)
		})
		tool(cat, "skills", "read_skill_file", "Read a companion file inside a skill's references/ or assets/ folder (Level-3 disclosure).", func(ctx context.Context, _ *sdk.CallToolRequest, in skillFileInput) (skillFileContent, error) {
			if _, err := readableSkill(ctx, sk, in.Name); err != nil {
				return skillFileContent{}, err
			}
			content, err := sk.ReadFile(in.Name, in.Path)
			return skillFileContent{Name: in.Name, Path: in.Path, Content: content}, err
		})
		tool(cat, "skills", "create_skill", "Create a new user Agent Skill in SKILL.md format. Provide either raw SKILL.md text or name, description, and body.", func(_ context.Context, _ *sdk.CallToolRequest, in skills.CreateInput) (skills.SkillDetail, error) {
			return sk.Create(in)
		})
		tool(cat, "skills", "update_skill", "Update an existing user Agent Skill's SKILL.md / skills.md content.", func(ctx context.Context, _ *sdk.CallToolRequest, in skills.UpdateInput) (skills.SkillDetail, error) {
			detail, err := sk.Update(in)
			// A partial update echoes the saved instructions, which an AI run
			// may only see for a skill it can read.
			if _, restricted := ai.GrantOptionsFromContext(ctx); restricted && err == nil && !runMayRead(ctx, detail.Skill) {
				detail = skills.SkillDetail{Skill: detail.Skill, Files: []skills.SkillFile{}}
			}
			return detail, err
		})
		tool(cat, "skills", "delete_skill", "Delete a user Agent Skill. Bundled and vault skills cannot be deleted.", func(_ context.Context, _ *sdk.CallToolRequest, in skillNameInput) (operationResult, error) {
			err := sk.Delete(in.Name)
			return operationResult{OK: err == nil}, err
		})
		tool(cat, "skills", "toggle_skill", "Enable or disable any skill (bundled, user, or vault) by name.", func(_ context.Context, _ *sdk.CallToolRequest, in struct {
			Name    string `json:"name" jsonschema:"Skill slug name"`
			Enabled bool   `json:"enabled" jsonschema:"Whether the skill should be enabled"`
		}) (skills.Skill, error) {
			return sk.Toggle(in.Name, in.Enabled)
		})
		registerSkillDiscoveryTools(cat, sk)
	}
}

type operationResult struct {
	OK bool `json:"ok"`
}

const maxMCPMedia = 8 << 20

type mediaImport struct {
	Path     string `json:"path"`
	Markdown string `json:"markdown"`
}

// mediaMarkdown embeds a vault media path the way the editor does.
func mediaMarkdown(path string) string {
	name := strings.TrimPrefix(path, vault.MediaDir+"/")
	caption := strings.TrimSuffix(name, filepath.Ext(name))
	caption = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`).Replace(caption)
	return "![" + caption + "](" + vault.MediaURL(path) + ")"
}

type pluginFileInput struct {
	ID   string `json:"id" jsonschema:"The plugin ID"`
	Path string `json:"path" jsonschema:"A relative path inside the plugin, such as index.js"`
}

type pluginFileContent struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Content string `json:"content"`
}

type pluginToolResult struct {
	PluginID string `json:"pluginId"`
	Name     string `json:"name"`
	Result   any    `json:"result"`
}

type skillNameInput struct {
	Name string `json:"name" jsonschema:"Skill slug name, such as writing-assistant"`
}

type skillFileInput struct {
	Name string `json:"name" jsonschema:"Skill slug name"`
	Path string `json:"path" jsonschema:"Relative path inside references/ or assets/, such as references/guide.md"`
}

type skillFileContent struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Content string `json:"content"`
}

func patch[T, Out any](ctx context.Context, req *sdk.CallToolRequest, target model.VersionedID,
	get func(context.Context, string) (T, error), update func(context.Context, T, int) (Out, error)) (Out, error) {
	var zero Out
	current, err := get(ctx, target.ID)
	if err != nil {
		return zero, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(req.Params.Arguments, &fields); err != nil {
		return zero, err
	}
	// Only schema-declared mutable fields may be applied. SDK schema validation
	// and strict decoding reject unknown properties before this handler runs.
	for _, key := range []string{"id", "version"} {
		delete(fields, key)
	}
	if len(fields) == 0 {
		return zero, &model.Error{Code: model.ErrValidation, Message: "provide at least one field to update"}
	}
	// Assemble the filtered JSON object directly from the already-validated
	// json.RawMessage slices so large bodies are not re-compacted/re-escaped.
	var buf bytes.Buffer
	buf.Grow(len(req.Params.Arguments))
	buf.WriteByte('{')
	first := true
	for k, v := range fields {
		if !first {
			buf.WriteByte(',')
		}
		first = false
		keyBytes, err := json.Marshal(k)
		if err != nil {
			return zero, err
		}
		buf.Write(keyBytes)
		buf.WriteByte(':')
		buf.Write(v)
	}
	buf.WriteByte('}')
	if err := json.Unmarshal(buf.Bytes(), &current); err != nil {
		return zero, err
	}
	return update(ctx, current, target.Version)
}

// documentDesign is a document's HTML Design: its saved publication CSS.
type documentDesign struct {
	DocumentID string `json:"documentId"`
	Version    int    `json:"version"`
	CSS        string `json:"css"`
}

func designOf(d model.Document) documentDesign {
	design := documentDesign{DocumentID: d.ID, Version: d.Version}
	if d.HTMLCSS != nil {
		design.CSS = *d.HTMLCSS
	}
	return design
}

// registerDesignTools adds the tools of the HTML Design plugin. They are
// discoverable and callable only while that plugin is enabled.
func registerDesignTools(cat *toolCatalog, w *app.Workspace) {
	tool(cat, "design", "get_document_design", "Get document CSS for HTML preview and HTML or html_pdf exports. Empty means no saved design.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (documentDesign, error) {
		d, err := w.GetDocument(ctx, in.ID)
		return designOf(d), err
	})
	tool(cat, "design", "update_document_design", "Save document CSS at the expected version. "+export.DesignCSSRules+" Empty CSS clears it.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		CSS string `json:"css" jsonschema:"Publication CSS. Use an empty string to clear."`
	}) (documentDesign, error) {
		d, err := w.GetDocument(ctx, in.ID)
		if err != nil {
			return documentDesign{}, err
		}
		d.HTMLCSS = &in.CSS
		d, err = w.UpdateDocument(ctx, d, in.Version)
		return designOf(d), err
	})
	cat.gate(plugins.HTMLDesign, "edzet_get_document_design", "edzet_update_document_design")
}
