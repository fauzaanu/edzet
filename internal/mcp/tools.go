package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"

	"fusedocs/internal/app"
	"fusedocs/internal/model"
	"fusedocs/internal/plugins"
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

func registerTools(s *sdk.Server, w *app.Workspace, e *app.Exports, p *plugins.Manager, readOnly bool) {
	tool(s, readOnly, "get_project", "Get a project by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Project, error) {
		return w.GetProject(ctx, in.ID)
	})
	tool(s, readOnly, "list_projects", "List registered workspaces with the open folder first.", func(ctx context.Context, _ *sdk.CallToolRequest, in pagination) (page[model.Project], error) {
		items, err := w.ListProjects(ctx)
		return paginate(items, in, err)
	})
	tool(s, readOnly, "create_project", "Create a project.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Name           string  `json:"name"`
		DefaultStyleID *string `json:"defaultStyleId,omitempty"`
	}) (model.Project, error) {
		return w.CreateProject(ctx, model.Project{Name: in.Name, DefaultStyleID: in.DefaultStyleID})
	})
	tool(s, readOnly, "update_project", "Update supplied project fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Name           string  `json:"name,omitempty"`
		DefaultStyleID *string `json:"defaultStyleId,omitempty"`
	}) (model.Project, error) {
		return patch(ctx, req, in.VersionedID, w.GetProject, w.UpdateProject)
	})
	tool(s, readOnly, "delete_project", "Delete a project at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (app.WorkspaceChangedEvent, error) {
		return w.DeleteProject(ctx, in.ID, in.Version)
	})
	tool(s, readOnly, "get_folder", "Get a folder by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Folder, error) {
		return w.GetFolder(ctx, in.ID)
	})
	tool(s, readOnly, "list_folders", "List folders with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID string  `json:"projectId"`
		ParentID  *string `json:"parentId,omitempty"`
	}) (page[model.Folder], error) {
		items, err := w.ListFolders(ctx, in.ProjectID, in.ParentID)
		return paginate(items, in.pagination, err)
	})
	tool(s, readOnly, "create_folder", "Create a folder.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string  `json:"projectId"`
		Name      string  `json:"name"`
		ParentID  *string `json:"parentId,omitempty"`
		Position  int     `json:"position,omitempty"`
	}) (model.Folder, error) {
		return w.CreateFolder(ctx, model.Folder{ProjectID: in.ProjectID, Name: in.Name, ParentID: in.ParentID, Position: in.Position})
	})
	tool(s, readOnly, "update_folder", "Update supplied folder fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Name     string  `json:"name,omitempty"`
		ParentID *string `json:"parentId,omitempty"`
		Position int     `json:"position,omitempty"`
	}) (model.Folder, error) {
		return patch(ctx, req, in.VersionedID, w.GetFolder, w.UpdateFolder)
	})
	tool(s, readOnly, "delete_folder", "Delete a folder at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (app.WorkspaceChangedEvent, error) {
		return w.DeleteFolder(ctx, in.ID, in.Version)
	})
	tool(s, readOnly, "get_document", "Get a document by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Document, error) {
		return w.GetDocument(ctx, in.ID)
	})
	tool(s, readOnly, "list_documents", "List documents with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID    string  `json:"projectId"`
		FolderID     *string `json:"folderId,omitempty"`
		CustomTypeID *string `json:"customTypeId,omitempty"`
	}) (page[model.Document], error) {
		items, err := w.ListDocumentsByType(ctx, in.ProjectID, in.FolderID, in.CustomTypeID)
		return paginate(items, in.pagination, err)
	})
	tool(s, readOnly, "create_document", "Create a document.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID    string             `json:"projectId"`
		FolderID     *string            `json:"folderId,omitempty"`
		CustomTypeID *string            `json:"customTypeId,omitempty"`
		Kind         model.DocumentKind `json:"kind"`
		Title        string             `json:"title,omitempty"`
		Body         string             `json:"body,omitempty"`
		HTMLCSS      *string            `json:"htmlCss,omitempty"`
		StyleID      *string            `json:"styleId,omitempty"`
		Position     int                `json:"position,omitempty"`
	}) (model.Document, error) {
		return w.CreateDocument(ctx, model.Document{ProjectID: in.ProjectID, FolderID: in.FolderID, Kind: in.Kind, CustomTypeID: in.CustomTypeID, Title: in.Title, Body: in.Body, HTMLCSS: in.HTMLCSS, StyleID: in.StyleID, Position: in.Position})
	})
	tool(s, readOnly, "import_document", "Convert a file of up to 2 MiB to a FuseDocs note in the open vault. Pass standard base64 for .fuse, PDF, DOCX, DOC, RTF, ODT, webarchive, HTML, Markdown, or plain text.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		FolderID   string `json:"folderId,omitempty" jsonschema:"Direct subfolder ID. Omit for the active vault root."`
		Filename   string `json:"filename" jsonschema:"Filename with its extension"`
		DataBase64 string `json:"dataBase64" jsonschema:"Base64-encoded bytes, up to 2 MiB decoded"`
	}) (model.Document, error) {
		const limit = 2 << 20
		if len(in.DataBase64) > base64.StdEncoding.EncodedLen(limit) ||
			base64.StdEncoding.DecodedLen(len(in.DataBase64))-(len(in.DataBase64)-len(strings.TrimRight(in.DataBase64, "="))) > limit {
			return model.Document{}, &model.Error{Code: model.ErrValidation, Message: "MCP document import exceeds 2 MiB"}
		}
		return w.ImportDocumentBytes(ctx, in.FolderID, in.Filename, in.DataBase64)
	})
	tool(s, readOnly, "update_document", "Update document fields at the expected version. Set customTypeId with a custom kind or clear it with null when switching to a built-in kind.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Kind         model.DocumentKind `json:"kind,omitempty"`
		Title        string             `json:"title,omitempty"`
		Body         string             `json:"body,omitempty"`
		HTMLCSS      *string            `json:"htmlCss,omitempty" jsonschema:"Publication CSS. Use an empty string to clear."`
		FolderID     *string            `json:"folderId,omitempty"`
		CustomTypeID *string            `json:"customTypeId,omitempty"`
		StyleID      *string            `json:"styleId,omitempty"`
		Position     int                `json:"position,omitempty"`
	}) (model.Document, error) {
		return patch(ctx, req, in.VersionedID, w.GetDocument, w.UpdateDocument)
	})
	tool(s, readOnly, "delete_document", "Delete a document at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (app.WorkspaceChangedEvent, error) {
		return w.DeleteDocument(ctx, in.ID, in.Version)
	})
	tool(s, readOnly, "get_section", "Get a section by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Section, error) {
		return w.GetSection(ctx, in.ID)
	})
	tool(s, readOnly, "list_sections", "List sections with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		DocumentID string `json:"documentId"`
	}) (page[model.Section], error) {
		items, err := w.ListSections(ctx, in.DocumentID)
		return paginate(items, in.pagination, err)
	})
	tool(s, readOnly, "create_section", "Create a section.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		DocumentID string            `json:"documentId"`
		Kind       model.SectionKind `json:"kind"`
		Title      string            `json:"title,omitempty"`
		Body       string            `json:"body,omitempty"`
		Position   int               `json:"position,omitempty"`
		Version    int               `json:"version"`
	}) (model.SectionCreated, error) {
		return w.CreateSection(ctx, model.Section{DocumentID: in.DocumentID, Kind: in.Kind, Title: in.Title, Body: in.Body, Position: in.Position}, in.Version)
	})
	tool(s, readOnly, "update_section", "Update supplied section fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Kind     model.SectionKind `json:"kind,omitempty"`
		Title    string            `json:"title,omitempty"`
		Body     string            `json:"body,omitempty"`
		Position int               `json:"position,omitempty"`
	}) (model.Document, error) {
		return patch(ctx, req, in.VersionedID, w.GetSection, w.UpdateSection)
	})
	tool(s, readOnly, "delete_section", "Delete a section at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.SectionTarget) (model.Document, error) {
		return w.DeleteSection(ctx, in)
	})
	tool(s, readOnly, "get_template", "Get a template by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Template, error) {
		return w.GetTemplate(ctx, in.ID)
	})
	tool(s, readOnly, "list_templates", "List templates with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID *string `json:"projectId,omitempty"`
	}) (page[model.Template], error) {
		items, err := w.ListTemplates(ctx, in.ProjectID)
		return paginate(items, in.pagination, err)
	})
	tool(s, readOnly, "create_template", "Create a template.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID *string            `json:"projectId,omitempty"`
		Name      string             `json:"name"`
		Kind      model.DocumentKind `json:"kind"`
		Content   json.RawMessage    `json:"content,omitempty"`
	}) (model.Template, error) {
		return w.CreateTemplate(ctx, model.Template{ProjectID: in.ProjectID, Name: in.Name, Kind: in.Kind, Content: in.Content})
	})
	tool(s, readOnly, "update_template", "Update supplied template fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Name    string             `json:"name,omitempty"`
		Kind    model.DocumentKind `json:"kind,omitempty"`
		Content json.RawMessage    `json:"content,omitempty"`
	}) (model.Template, error) {
		return patch(ctx, req, in.VersionedID, w.GetTemplate, w.UpdateTemplate)
	})
	tool(s, readOnly, "delete_template", "Delete a template at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (operationResult, error) {
		return operationResult{OK: true}, w.DeleteTemplate(ctx, in.ID, in.Version)
	})
	tool(s, readOnly, "get_style", "Get a style by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.StyleProfile, error) {
		return w.GetStyle(ctx, in.ID)
	})
	tool(s, readOnly, "list_styles", "List styles with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID *string `json:"projectId,omitempty"`
	}) (page[model.StyleProfile], error) {
		items, err := w.ListStyles(ctx, in.ProjectID)
		return paginate(items, in.pagination, err)
	})
	tool(s, readOnly, "create_style", "Create a style.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID    *string        `json:"projectId,omitempty"`
		Name         string         `json:"name"`
		Register     model.Register `json:"register"`
		Instructions string         `json:"instructions,omitempty"`
	}) (model.StyleProfile, error) {
		return w.CreateStyle(ctx, model.StyleProfile{ProjectID: in.ProjectID, Name: in.Name, Register: in.Register, Instructions: in.Instructions})
	})
	tool(s, readOnly, "update_style", "Update supplied style fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Name         string         `json:"name,omitempty"`
		Register     model.Register `json:"register,omitempty"`
		Instructions string         `json:"instructions,omitempty"`
	}) (model.StyleProfile, error) {
		return patch(ctx, req, in.VersionedID, w.GetStyle, w.UpdateStyle)
	})
	tool(s, readOnly, "delete_style", "Delete a style at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (operationResult, error) {
		return operationResult{OK: true}, w.DeleteStyle(ctx, in.ID, in.Version)
	})
	tool(s, readOnly, "get_glossary_entry", "Get a glossary entry by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.GlossaryEntry, error) {
		return w.GetGlossaryEntry(ctx, in.ID)
	})
	tool(s, readOnly, "list_glossary", "List glossary with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID *string `json:"projectId,omitempty"`
	}) (page[model.GlossaryEntry], error) {
		items, err := w.ListGlossary(ctx, in.ProjectID)
		return paginate(items, in.pagination, err)
	})
	tool(s, readOnly, "create_glossary_entry", "Create a glossary entry.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID         *string `json:"projectId,omitempty"`
		Term              string  `json:"term"`
		PreferredSpelling string  `json:"preferredSpelling,omitempty"`
		Definition        string  `json:"definition,omitempty"`
		Example           string  `json:"example,omitempty"`
	}) (model.GlossaryEntry, error) {
		return w.CreateGlossaryEntry(ctx, model.GlossaryEntry{ProjectID: in.ProjectID, Term: in.Term, PreferredSpelling: in.PreferredSpelling, Definition: in.Definition, Example: in.Example})
	})
	tool(s, readOnly, "update_glossary_entry", "Update supplied glossary entry fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Term              string `json:"term,omitempty"`
		PreferredSpelling string `json:"preferredSpelling,omitempty"`
		Definition        string `json:"definition,omitempty"`
		Example           string `json:"example,omitempty"`
	}) (model.GlossaryEntry, error) {
		return patch(ctx, req, in.VersionedID, w.GetGlossaryEntry, w.UpdateGlossaryEntry)
	})
	tool(s, readOnly, "delete_glossary_entry", "Delete a glossary entry at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (operationResult, error) {
		return operationResult{OK: true}, w.DeleteGlossaryEntry(ctx, in.ID, in.Version)
	})
	tool(s, readOnly, "get_reference", "Get a reference by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.ReferenceNote, error) {
		return w.GetReference(ctx, in.ID)
	})
	tool(s, readOnly, "list_references", "List references with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID *string `json:"projectId,omitempty"`
	}) (page[model.ReferenceNote], error) {
		items, err := w.ListReferences(ctx, in.ProjectID)
		return paginate(items, in.pagination, err)
	})
	tool(s, readOnly, "create_reference", "Create a reference.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID   *string `json:"projectId,omitempty"`
		Title       string  `json:"title,omitempty"`
		SourceLabel string  `json:"sourceLabel,omitempty"`
		Excerpt     string  `json:"excerpt,omitempty"`
	}) (model.ReferenceNote, error) {
		return w.CreateReference(ctx, model.ReferenceNote{ProjectID: in.ProjectID, Title: in.Title, SourceLabel: in.SourceLabel, Excerpt: in.Excerpt})
	})
	tool(s, readOnly, "update_reference", "Update supplied reference fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Title       string `json:"title,omitempty"`
		SourceLabel string `json:"sourceLabel,omitempty"`
		Excerpt     string `json:"excerpt,omitempty"`
	}) (model.ReferenceNote, error) {
		return patch(ctx, req, in.VersionedID, w.GetReference, w.UpdateReference)
	})
	tool(s, readOnly, "delete_reference", "Delete a reference at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (operationResult, error) {
		return operationResult{OK: true}, w.DeleteReference(ctx, in.ID, in.Version)
	})
	tool(s, readOnly, "get_content_type", "Get a content type by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.ContentType, error) {
		return w.GetContentType(ctx, in.ID)
	})
	tool(s, readOnly, "list_content_types", "List content types with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID *string `json:"projectId,omitempty"`
	}) (page[model.ContentType], error) {
		items, err := w.ListContentTypes(ctx, in.ProjectID)
		return paginate(items, in.pagination, err)
	})
	tool(s, readOnly, "create_content_type", "Create a content type.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID   *string `json:"projectId,omitempty"`
		Name        string  `json:"name"`
		Description string  `json:"description,omitempty"`
	}) (model.ContentType, error) {
		return w.CreateContentType(ctx, model.ContentType{ProjectID: in.ProjectID, Name: in.Name, Description: in.Description})
	})
	tool(s, readOnly, "update_content_type", "Update supplied content type fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		ProjectID   *string `json:"projectId,omitempty"`
		Name        string  `json:"name,omitempty"`
		Description string  `json:"description,omitempty"`
	}) (model.ContentType, error) {
		return patch(ctx, req, in.VersionedID, w.GetContentType, w.UpdateContentType)
	})
	tool(s, readOnly, "delete_content_type", "Delete a content type at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (operationResult, error) {
		return operationResult{OK: true}, w.DeleteContentType(ctx, in.ID, in.Version)
	})
	tool(s, readOnly, "get_letter", "Get a letter by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.LetterMetadata, error) {
		return w.GetLetter(ctx, in.ID)
	})
	tool(s, readOnly, "update_letter", "Update supplied letter fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Variant    model.LetterVariant `json:"variant,omitempty"`
		Sender     string              `json:"sender,omitempty"`
		Recipient  string              `json:"recipient,omitempty"`
		LetterDate string              `json:"letterDate,omitempty"`
		Subject    string              `json:"subject,omitempty"`
		Closing    string              `json:"closing,omitempty"`
	}) (model.Document, error) {
		return patch(ctx, req, in.VersionedID, w.GetLetter, w.UpdateLetter)
	})
	tool(s, readOnly, "get_outline", "Get a outline by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.StoryOutline, error) {
		return w.GetOutline(ctx, in.ID)
	})
	tool(s, readOnly, "update_outline", "Update supplied outline fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Plot    string `json:"plot,omitempty"`
		Outline string `json:"outline,omitempty"`
	}) (model.Document, error) {
		return patch(ctx, req, in.VersionedID, w.GetOutline, w.UpdateOutline)
	})
	tool(s, readOnly, "get_revision", "Get a revision by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Revision, error) {
		return w.GetRevision(ctx, in.ID)
	})
	tool(s, readOnly, "list_revisions", "List revisions with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		DocumentID string `json:"documentId"`
	}) (page[model.Revision], error) {
		items, err := w.ListRevisions(ctx, in.DocumentID)
		return paginate(items, in.pagination, err)
	})
	tool(s, readOnly, "move_folder", "Move Folder.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.FolderMove) (model.Folder, error) {
		return w.MoveFolder(ctx, in)
	})
	tool(s, readOnly, "reorder_folders", "Reorder Folders.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.SiblingOrder) (page[model.Folder], error) {
		items, err := w.ReorderFolders(ctx, in)
		return page[model.Folder]{Items: items}, err
	})
	tool(s, readOnly, "move_document", "Move Document.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.DocumentMove) (model.Document, error) {
		return w.MoveDocument(ctx, in)
	})
	tool(s, readOnly, "reorder_documents", "Reorder Documents.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.SiblingOrder) (page[model.Document], error) {
		items, err := w.ReorderDocuments(ctx, in)
		return page[model.Document]{Items: items}, err
	})
	tool(s, readOnly, "move_section", "Move Section.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.SectionMove) (model.Document, error) {
		return w.MoveSection(ctx, in)
	})
	tool(s, readOnly, "reorder_sections", "Reorder Sections.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.SectionOrder) (model.Document, error) {
		return w.ReorderSections(ctx, in)
	})
	tool(s, readOnly, "apply_template", "Apply Template.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.TemplateApplication) (model.Document, error) {
		return w.ApplyTemplate(ctx, in)
	})
	tool(s, readOnly, "create_snapshot", "Create Snapshot.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.SnapshotRequest) (model.Revision, error) {
		return w.CreateSnapshot(ctx, in)
	})
	tool(s, readOnly, "restore_revision", "Restore Revision.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.RestoreRequest) (model.Document, error) {
		return w.RestoreRevision(ctx, in)
	})
	tool(s, readOnly, "export_document", "Export Document.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.ExportRequest) (model.ExportResult, error) {
		return e.ExportDocument(ctx, in)
	})
	tool(s, readOnly, "get_workspace", "Get workspace readiness and schema version.", func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (model.Workspace, error) {
		return w.GetWorkspace(ctx)
	})
	tool(s, readOnly, "get_settings", "List non-secret workspace settings.", func(ctx context.Context, _ *sdk.CallToolRequest, in pagination) (page[model.Setting], error) {
		items, err := w.GetSettings(ctx)
		return paginate(items, in, err)
	})
	tool(s, readOnly, "update_settings", "Update non-secret settings at their expected versions.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Updates []model.SettingUpdate `json:"updates"`
	}) (page[model.Setting], error) {
		items, err := w.UpdateSettings(ctx, in.Updates)
		return page[model.Setting]{Items: items}, err
	})
	tool(s, readOnly, "batch", "Execute ordered workspace changes in one transaction.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Commands []model.Command `json:"commands"`
	}) (app.WorkspaceChangedEvent, error) {
		return w.Batch(ctx, in.Commands)
	})
	tool(s, readOnly, "list_plugins", "List installed plugins with their source and enabled state.", func(_ context.Context, _ *sdk.CallToolRequest, in pagination) (page[plugins.Plugin], error) {
		items, err := p.List()
		return paginate(items, in, err)
	})
	tool(s, readOnly, "enable_plugin", "Enable an installed plugin by ID.", func(_ context.Context, _ *sdk.CallToolRequest, in idInput) (plugins.Plugin, error) {
		return p.SetEnabled(in.ID, true)
	})
	tool(s, readOnly, "disable_plugin", "Disable an installed plugin by ID.", func(_ context.Context, _ *sdk.CallToolRequest, in idInput) (plugins.Plugin, error) {
		return p.SetEnabled(in.ID, false)
	})
	tool(s, readOnly, "get_plugin", "Get a plugin with the files in its folder. editable tells whether fusedocs_update_plugin_file may change it.", func(_ context.Context, _ *sdk.CallToolRequest, in idInput) (plugins.PluginDetail, error) {
		return p.Inspect(in.ID)
	})
	tool(s, readOnly, "read_plugin_file", "Read a .js, .mjs, .css, .json or .md file of a built-in or FuseDocs-managed plugin. The built-in plugins are working examples, for instance id reading-stats with path index.js.", func(_ context.Context, _ *sdk.CallToolRequest, in pluginFileInput) (pluginFileContent, error) {
		content, err := p.ReadFile(in.ID, in.Path)
		return pluginFileContent{ID: in.ID, Path: in.Path, Content: content}, err
	})
	tool(s, readOnly, "create_plugin", "Create a custom FuseDocs plugin in the managed plugins folder. It loads in the open desktop app at once unless enable is false. Use this to add a feature FuseDocs lacks.\n\n"+plugins.APIReference, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ID          string `json:"id" jsonschema:"Lowercase letters, digits, hyphens or underscores, such as word-goal"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		Version     string `json:"version,omitempty" jsonschema:"Defaults to 1.0.0"`
		EntryCode   string `json:"entryCode" jsonschema:"The JavaScript ES module saved as index.js. It must export activate(api)"`
		StylesCSS   string `json:"stylesCss,omitempty" jsonschema:"Optional CSS saved as styles.css and loaded with the plugin"`
		Enable      *bool  `json:"enable,omitempty" jsonschema:"Whether the plugin starts enabled. Defaults to true"`
	}) (plugins.Plugin, error) {
		return p.Create(plugins.CreateInput{ID: in.ID, Name: in.Name, Description: in.Description, Version: in.Version,
			Author: "AI chat", EntryCode: in.EntryCode, StylesCSS: in.StylesCSS, Enabled: in.Enable == nil || *in.Enable})
	})
	tool(s, readOnly, "update_plugin_file", "Create or replace one file of a custom or GitHub plugin, then reload it in the desktop app. Built-in plugins and linked local folders are refused.", func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		pluginFileInput
		Content string `json:"content" jsonschema:"The whole file as UTF-8 text, up to 256 KiB"`
	}) (plugins.Plugin, error) {
		return p.WriteFile(in.ID, in.Path, in.Content)
	})
	tool(s, readOnly, "reload_plugins", "Reload plugin files in the open desktop app. Pass id for one plugin or omit it for every enabled plugin.", func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ID string `json:"id,omitempty"`
	}) (operationResult, error) {
		err := p.Reload(in.ID)
		return operationResult{OK: err == nil}, err
	})
	tool(s, readOnly, "list_plugin_tools", "List the tools that enabled plugins expose, with their input schemas. Run one with fusedocs_call_plugin_tool.", func(_ context.Context, _ *sdk.CallToolRequest, _ struct{}) (page[plugins.Tool], error) {
		return page[plugins.Tool]{Items: p.Tools()}, nil
	})
	tool(s, readOnly, "call_plugin_tool", "Run a tool of an enabled plugin in the open desktop app and return its JSON result.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		PluginID  string         `json:"pluginId"`
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments,omitempty" jsonschema:"Arguments that match the tool's input schema"`
	}) (pluginToolResult, error) {
		result, err := p.CallTool(ctx, in.PluginID, in.Name, in.Arguments)
		return pluginToolResult{PluginID: in.PluginID, Name: in.Name, Result: result}, err
	})
}

type operationResult struct {
	OK bool `json:"ok"`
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
	encoded, err := json.Marshal(fields)
	if err != nil {
		return zero, err
	}
	if err := json.Unmarshal(encoded, &current); err != nil {
		return zero, err
	}
	return update(ctx, current, target.Version)
}
