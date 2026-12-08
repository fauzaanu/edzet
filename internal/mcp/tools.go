package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"

	"edzet/internal/app"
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

func registerTools(cat *toolCatalog, w *app.Workspace, e *app.Exports, p *plugins.Manager, sk *skills.Manager) {
	// workspace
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
	tool(cat, "workspace", "update_project", "Update the workspace name or default style at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Name           string  `json:"name,omitempty"`
		DefaultStyleID *string `json:"defaultStyleId,omitempty"`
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
		ProjectID string `json:"projectId"`
	}) (page[model.Folder], error) {
		items, err := w.ListFolders(ctx, in.ProjectID, nil)
		return paginate(items, in.pagination, err)
	})
	tool(cat, "folders", "create_folder", "Create a folder in the vault root. Folders cannot be nested.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string  `json:"projectId"`
		Name      string  `json:"name"`
		ParentID  *string `json:"parentId,omitempty" jsonschema:"Leave empty. Nested folders are rejected."`
		Position  int     `json:"position,omitempty"`
	}) (model.Folder, error) {
		return w.CreateFolder(ctx, model.Folder{ProjectID: in.ProjectID, Name: in.Name, ParentID: in.ParentID, Position: in.Position})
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
	tool(cat, "documents", "get_document", "Get a document by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Document, error) {
		return w.GetDocument(ctx, in.ID)
	})
	tool(cat, "documents", "list_documents", "List the documents in the vault root, or in one folder, with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID string  `json:"projectId"`
		FolderID  *string `json:"folderId,omitempty"`
	}) (page[model.Document], error) {
		items, err := w.ListDocuments(ctx, in.ProjectID, in.FolderID)
		return paginate(items, in.pagination, err)
	})
	tool(cat, "documents", "search_documents", "Search document titles and Markdown bodies in the open vault, ignoring case. Returns compact matches with snippets, title matches first.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Query    string  `json:"query" jsonschema:"Text to find, 1 to 200 characters"`
		FolderID *string `json:"folderId,omitempty" jsonschema:"Limit the search to one folder"`
		Limit    int     `json:"limit,omitempty" jsonschema:"Maximum results, defaults to 20 and cannot exceed 100"`
	}) (page[model.DocumentMatch], error) {
		items, err := w.SearchDocuments(ctx, in.Query, in.FolderID, in.Limit)
		return page[model.DocumentMatch]{Items: items}, err
	})
	tool(cat, "documents", "create_document", "Create a Markdown document as an .edzet file in the vault root or a folder. Use kind note unless the user asks for another kind.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string                  `json:"projectId"`
		FolderID  *string                 `json:"folderId,omitempty"`
		Kind      model.DocumentKind      `json:"kind"`
		Title     string                  `json:"title,omitempty"`
		Body      string                  `json:"body,omitempty"`
		Direction model.DocumentDirection `json:"direction,omitempty" jsonschema:"Document writing direction: auto, rtl, or ltr"`
		StyleID   *string                 `json:"styleId,omitempty"`
		Position  int                     `json:"position,omitempty"`
	}) (model.Document, error) {
		return w.CreateDocument(ctx, model.Document{ProjectID: in.ProjectID, FolderID: in.FolderID, Kind: in.Kind, Title: in.Title, Body: in.Body, Direction: in.Direction, StyleID: in.StyleID, Position: in.Position})
	})
	tool(cat, "documents", "duplicate_document", "Copy a document into its folder as \"<Title> (Copy)\" with its body, style and frontmatter such as tags.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.Document, error) {
		return w.DuplicateDocument(ctx, in.ID)
	})
	tool(cat, "documents", "import_document", "Convert a file of up to 2 MiB to an Edzet note in the open vault. Pass standard base64 for .edzet, .fuse, PDF, DOCX, DOC, RTF, ODT, webarchive, HTML, Markdown, or plain text.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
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
	tool(cat, "documents", "update_document", "Update supplied document fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Kind      model.DocumentKind      `json:"kind,omitempty"`
		Title     string                  `json:"title,omitempty"`
		Body      string                  `json:"body,omitempty"`
		Direction model.DocumentDirection `json:"direction,omitempty" jsonschema:"Document writing direction: auto, rtl, or ltr"`
		FolderID  *string                 `json:"folderId,omitempty"`
		StyleID   *string                 `json:"styleId,omitempty"`
		Position  int                     `json:"position,omitempty"`
	}) (model.Document, error) {
		return patch(ctx, req, in.VersionedID, w.GetDocument, w.UpdateDocument)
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

	registerDesignTools(cat, w)
	registerPresentationTools(cat, w, e)
	registerSpreadsheetTools(cat, w, e)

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
		return w.ApplyTemplate(ctx, in)
	})

	// styles
	tool(cat, "styles", "get_style", "Get a style by ID.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (model.StyleProfile, error) {
		return w.GetStyle(ctx, in.ID)
	})
	tool(cat, "styles", "list_styles", "List styles with pagination.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID *string `json:"projectId,omitempty"`
	}) (page[model.StyleProfile], error) {
		items, err := w.ListStyles(ctx, in.ProjectID)
		return paginate(items, in.pagination, err)
	})
	tool(cat, "styles", "create_style", "Create a style.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID    *string        `json:"projectId,omitempty"`
		Name         string         `json:"name"`
		Register     model.Register `json:"register"`
		Instructions string         `json:"instructions,omitempty"`
	}) (model.StyleProfile, error) {
		return w.CreateStyle(ctx, model.StyleProfile{ProjectID: in.ProjectID, Name: in.Name, Register: in.Register, Instructions: in.Instructions})
	})
	tool(cat, "styles", "update_style", "Update supplied style fields at the expected version.", func(ctx context.Context, req *sdk.CallToolRequest, in struct {
		model.VersionedID
		Name         string         `json:"name,omitempty"`
		Register     model.Register `json:"register,omitempty"`
		Instructions string         `json:"instructions,omitempty"`
	}) (model.StyleProfile, error) {
		return patch(ctx, req, in.VersionedID, w.GetStyle, w.UpdateStyle)
	})
	tool(cat, "styles", "delete_style", "Delete a style at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.VersionedID) (operationResult, error) {
		return operationResult{OK: true}, w.DeleteStyle(ctx, in.ID, in.Version)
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
	tool(cat, "media", "list_media", "List the media files in the open vault's assets folder with their size, type and the IDs of documents that reference them. orphan is true when no document uses a file.", func(ctx context.Context, _ *sdk.CallToolRequest, in pagination) (page[model.MediaItem], error) {
		items, err := w.ListMedia(ctx)
		return paginate(items, in, err)
	})
	tool(cat, "media", "import_media", "Save an image, video or audio file of up to 8 MiB into the open vault's assets folder. Returns its vault path and Markdown to embed it in a document.", func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Filename   string `json:"filename" jsonschema:"File name with a supported media extension, such as cover.png"`
		DataBase64 string `json:"dataBase64" jsonschema:"Standard base64 file bytes, up to 8 MiB decoded"`
	}) (mediaImport, error) {
		if len(in.DataBase64) > base64.StdEncoding.EncodedLen(maxMCPMedia) {
			return mediaImport{}, &model.Error{Code: model.ErrValidation, Message: "MCP media import exceeds 8 MiB"}
		}
		path, err := w.ImportMediaBytes(in.Filename, in.DataBase64)
		if err != nil {
			return mediaImport{}, err
		}
		return mediaImport{Path: path, Markdown: mediaMarkdown(path)}, nil
	})
	tool(cat, "media", "delete_media", "Delete one file from the open vault's assets folder, such as assets/cover.png. A file that documents still reference is kept unless force is true.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Path  string `json:"path" jsonschema:"Vault path from edzet_list_media, such as assets/cover.png"`
		Force bool   `json:"force,omitempty" jsonschema:"Delete even when documents reference the file"`
	}) (operationResult, error) {
		err := w.DeleteMedia(ctx, in.Path, in.Force)
		return operationResult{OK: err == nil}, err
	})

	// exports
	tool(cat, "exports", "export_document", "Export a document as Markdown, HTML, DOCX or PDF to a safe output location or as returned content.", func(ctx context.Context, _ *sdk.CallToolRequest, in model.ExportRequest) (model.ExportResult, error) {
		return e.ExportDocument(ctx, in)
	})

	// settings
	tool(cat, "settings", "get_settings", "List non-secret workspace settings.", func(ctx context.Context, _ *sdk.CallToolRequest, in pagination) (page[model.Setting], error) {
		items, err := w.GetSettings(ctx)
		return paginate(items, in, err)
	})
	tool(cat, "settings", "update_settings", "Update non-secret settings at their expected versions.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Updates []model.SettingUpdate `json:"updates"`
	}) (page[model.Setting], error) {
		items, err := w.UpdateSettings(ctx, in.Updates)
		return page[model.Setting]{Items: items}, err
	})

	// batch
	tool(cat, "batch", "batch", "Execute ordered workspace changes in one transaction. Operations: update_project, create_folder, update_folder, delete_folder, move_folder, reorder_folders, create_document, update_document, delete_document, duplicate_document, move_document, reorder_documents, create_snapshot, restore_revision, create_template, update_template, delete_template, apply_template, create_style, update_style, delete_style and update_settings.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Commands []model.Command `json:"commands"`
	}) (app.WorkspaceChangedEvent, error) {
		// Publication CSS is part of HTML Design. While that plugin is off a
		// batch cannot change it, and the saved design is kept.
		if !w.HTMLDesignEnabled() {
			for _, command := range in.Commands {
				if command.Document != nil {
					command.Document.HTMLCSS = nil
				}
			}
		}
		return w.Batch(ctx, in.Commands)
	})

	// plugins
	tool(cat, "plugins", "list_plugins", "List installed plugins with their source and enabled state.", func(_ context.Context, _ *sdk.CallToolRequest, in pagination) (page[plugins.Plugin], error) {
		items, err := p.List()
		return paginate(items, in, err)
	})
	tool(cat, "plugins", "enable_plugin", "Enable an installed plugin by ID.", func(_ context.Context, _ *sdk.CallToolRequest, in idInput) (plugins.Plugin, error) {
		return p.SetEnabled(in.ID, true)
	})
	tool(cat, "plugins", "disable_plugin", "Disable an installed plugin by ID.", func(_ context.Context, _ *sdk.CallToolRequest, in idInput) (plugins.Plugin, error) {
		return p.SetEnabled(in.ID, false)
	})
	tool(cat, "plugins", "get_plugin", "Get a plugin with the files in its folder. editable tells whether edzet_update_plugin_file may change it.", func(_ context.Context, _ *sdk.CallToolRequest, in idInput) (plugins.PluginDetail, error) {
		return p.Inspect(in.ID)
	})
	tool(cat, "plugins", "read_plugin_file", "Read a .js, .mjs, .css, .json or .md file of a built-in or Edzet-managed plugin. The built-in plugins are working examples, for instance id reading-stats with path index.js.", func(_ context.Context, _ *sdk.CallToolRequest, in pluginFileInput) (pluginFileContent, error) {
		content, err := p.ReadFile(in.ID, in.Path)
		return pluginFileContent{ID: in.ID, Path: in.Path, Content: content}, err
	})
	tool(cat, "plugins", "create_plugin", "Create a custom Edzet plugin in the managed plugins folder. It loads in the open desktop app at once unless enable is false. Read the plugin-builder skill for the full Plugins 2.0 API.", func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ID          string   `json:"id" jsonschema:"Lowercase letters, digits, hyphens or underscores, such as word-goal"`
		Name        string   `json:"name"`
		Description string   `json:"description,omitempty"`
		Version     string   `json:"version,omitempty" jsonschema:"Defaults to 1.0.0"`
		EntryCode   string   `json:"entryCode" jsonschema:"The JavaScript ES module saved as index.js. It must export activate(api)"`
		StylesCSS   string   `json:"stylesCss,omitempty" jsonschema:"Optional CSS saved as styles.css and loaded with the plugin"`
		Permissions []string `json:"permissions,omitempty" jsonschema:"Optional list of canonical permission strings for the manifest"`
		Enable      *bool    `json:"enable,omitempty" jsonschema:"Whether the plugin starts enabled. Defaults to true"`
	}) (plugins.Plugin, error) {
		return p.Create(plugins.CreateInput{ID: in.ID, Name: in.Name, Description: in.Description, Version: in.Version,
			Author: "AI chat", EntryCode: in.EntryCode, StylesCSS: in.StylesCSS, Permissions: in.Permissions, Enabled: in.Enable == nil || *in.Enable})
	})
	tool(cat, "plugins", "update_plugin_file", "Create or replace one file of a custom or GitHub plugin, then reload it in the desktop app. Built-in plugins and linked local folders are refused.", func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		pluginFileInput
		Content string `json:"content" jsonschema:"The whole file as UTF-8 text, up to 256 KiB"`
	}) (plugins.Plugin, error) {
		return p.WriteFile(in.ID, in.Path, in.Content)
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
	tool(cat, "plugins", "call_plugin_tool", "Run a tool of an enabled plugin (headless or in the open desktop app) and return its JSON result.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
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
		if rawJSON, handled, err := p.ExecuteHeadlessTool(ctx, in.PluginID, in.Name, args, w); handled {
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
		tool(cat, "skills", "list_skills", "List available Agent Skills (bundled, user, and vault) with name, description, source, enabled state, and hasReferences.", func(_ context.Context, _ *sdk.CallToolRequest, in pagination) (page[skills.Skill], error) {
			items, err := sk.List()
			return paginate(items, in, err)
		})
		tool(cat, "skills", "read_skill", "Load a skill's full SKILL.md / skills.md instructions and list of companion files (Level-2 disclosure).", func(_ context.Context, _ *sdk.CallToolRequest, in skillNameInput) (skills.SkillDetail, error) {
			return sk.Get(in.Name)
		})
		tool(cat, "skills", "read_skill_file", "Read a companion file inside a skill's references/ or assets/ folder (Level-3 disclosure).", func(_ context.Context, _ *sdk.CallToolRequest, in skillFileInput) (skillFileContent, error) {
			content, err := sk.ReadFile(in.Name, in.Path)
			return skillFileContent{Name: in.Name, Path: in.Path, Content: content}, err
		})
		tool(cat, "skills", "create_skill", "Create a new user Agent Skill in SKILL.md format. Provide either raw SKILL.md text or name, description, and body.", func(_ context.Context, _ *sdk.CallToolRequest, in skills.CreateInput) (skills.SkillDetail, error) {
			return sk.Create(in)
		})
		tool(cat, "skills", "update_skill", "Update an existing user Agent Skill's SKILL.md / skills.md content.", func(_ context.Context, _ *sdk.CallToolRequest, in skills.UpdateInput) (skills.SkillDetail, error) {
			return sk.Update(in)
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
	encoded, err := json.Marshal(fields)
	if err != nil {
		return zero, err
	}
	if err := json.Unmarshal(encoded, &current); err != nil {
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
	tool(cat, "design", "get_document_design", "Get a document's HTML Design: the publication CSS used by the HTML preview, HTML exports and designed PDF exports (export_document format html_pdf). An empty css means no saved design.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (documentDesign, error) {
		d, err := w.GetDocument(ctx, in.ID)
		return designOf(d), err
	})
	tool(cat, "design", "update_document_design", "Save a document's publication CSS at the expected version. The CSS must be self-contained: no HTML, imports, CSS escapes or resource URLs, under 64 KiB. Use an empty css to clear the design.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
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
