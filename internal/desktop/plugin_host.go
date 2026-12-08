package desktop

import (
	"context"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/plugins"
)

// PluginHostService is the only Go surface a plugin's API reaches. Every
// method takes the session token of the calling plugin instance first. Go
// takes the plugin's identity and permissions from that session and never
// from an argument, so a plugin cannot act as another plugin, read another
// plugin's settings, or write another plugin's document metadata.
//
// The calls still arrive through the core-gated Wails transport: Edzet's
// frontend makes them on the plugin's behalf, and holds the tokens.
type PluginHostService struct {
	core
	plugins   *plugins.Manager
	workspace *app.Workspace
}

func NewPluginHostService(gate *CoreGate, manager *plugins.Manager, workspace *app.Workspace) *PluginHostService {
	return &PluginHostService{core: core{gate}, plugins: manager, workspace: workspace}
}

// session resolves the calling plugin and checks that its manifest declares
// at least one of the given permissions. No permissions means any live
// session will do.
func (s *PluginHostService) session(ctx context.Context, token string, anyOf ...string) (*plugins.PluginSession, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	session, err := s.plugins.Sessions().Resolve(token)
	if err != nil {
		return nil, err
	}
	return permitted(session, anyOf)
}

// stateSession is session for a plugin's own settings, which stay usable for
// a moment after a disable or reload so deactivate() can save state.
func (s *PluginHostService) stateSession(ctx context.Context, token string) (*plugins.PluginSession, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	session, err := s.plugins.Sessions().ResolveDraining(token)
	if err != nil {
		return nil, err
	}
	return permitted(session, []string{"storage"})
}

func permitted(session *plugins.PluginSession, anyOf []string) (*plugins.PluginSession, error) {
	if len(anyOf) == 0 {
		return session, nil
	}
	for _, permission := range anyOf {
		if session.HasPermission(permission) {
			return session, nil
		}
	}
	return nil, &model.Error{Code: model.ErrUnauthorized,
		Message: "plugin " + session.PluginID + " needs the \"" + anyOf[0] + "\" permission"}
}

const (
	editorRead     = "editor:read"
	editorWrite    = "editor:write"
	workspaceRead  = "workspace:read"
	workspaceWrite = "workspace:write"
	mediaRead      = "media:read"
	mediaWrite     = "media:write"

	storagePermission = "storage"
)

// ---- The plugin's own settings and storage ----

// GetSettings returns the calling plugin's settings in one scope: "global"
// (the default) or "vault".
func (s *PluginHostService) GetSettings(ctx context.Context, token, scope string) (map[string]any, error) {
	session, err := s.stateSession(ctx, token)
	if err != nil {
		return nil, err
	}
	if scope == "" || scope == plugins.ScopeGlobal {
		return s.plugins.GetSettings(session.PluginID)
	}
	return s.plugins.GetScopedSettings(session.PluginID, scope)
}

// SetSettings replaces the calling plugin's global settings.
func (s *PluginHostService) SetSettings(ctx context.Context, token string, settings map[string]any) (map[string]any, error) {
	session, err := s.stateSession(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.plugins.SetSettings(session.PluginID, settings)
}

// PatchSettings merges keys into one scope of the calling plugin's settings.
func (s *PluginHostService) PatchSettings(ctx context.Context, token string, patch map[string]any, scope string) (map[string]any, error) {
	session, err := s.stateSession(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.plugins.PatchSettings(session.PluginID, patch, scope)
}

func (s *PluginHostService) ResetSettings(ctx context.Context, token, scope string) error {
	session, err := s.stateSession(ctx, token)
	if err != nil {
		return err
	}
	return s.plugins.ResetSettings(session.PluginID, scope)
}

// ---- Document metadata, always under meta.<calling plugin> ----

func (s *PluginHostService) GetDocumentMeta(ctx context.Context, token, docID string) (map[string]any, error) {
	session, err := s.session(ctx, token, editorRead, workspaceRead)
	if err != nil {
		return nil, err
	}
	return s.workspace.GetDocumentMeta(ctx, docID, session.PluginID)
}

func (s *PluginHostService) SetDocumentMeta(ctx context.Context, token, docID string, data map[string]any) (map[string]any, error) {
	session, err := s.session(ctx, token, editorWrite, workspaceWrite)
	if err != nil {
		return nil, err
	}
	return s.workspace.SetDocumentMeta(ctx, docID, session.PluginID, data)
}

// ImportDocument saves what a plugin importer produced. Its metadata lands
// under the calling plugin's own namespace only.
func (s *PluginHostService) ImportDocument(ctx context.Context, token, folderID, title, content, kind string, meta map[string]any) (model.Document, error) {
	session, err := s.session(ctx, token, "ui:chrome", workspaceWrite)
	if err != nil {
		return model.Document{}, err
	}
	var stamped map[string]any
	if len(meta) > 0 {
		stamped = map[string]any{session.PluginID: meta}
	}
	return s.workspace.ImportPluginDocument(ctx, folderID, title, content, kind, stamped)
}

// ---- Documents and folders of the open vault ----

func (s *PluginHostService) GetDocument(ctx context.Context, token, id string) (model.Document, error) {
	if _, err := s.session(ctx, token, workspaceRead, workspaceWrite); err != nil {
		return model.Document{}, err
	}
	return s.workspace.GetDocument(ctx, id)
}

func (s *PluginHostService) CreateDocument(ctx context.Context, token string, item model.Document) (model.Document, error) {
	if _, err := s.session(ctx, token, workspaceWrite); err != nil {
		return model.Document{}, err
	}
	return s.workspace.CreateDocument(ctx, item)
}

func (s *PluginHostService) UpdateDocument(ctx context.Context, token string, item model.Document, version int) (model.Document, error) {
	if _, err := s.session(ctx, token, workspaceWrite); err != nil {
		return model.Document{}, err
	}
	return s.workspace.UpdateDocument(ctx, item, version)
}

func (s *PluginHostService) DeleteDocument(ctx context.Context, token, id string, version int) (model.WorkspaceChangedEvent, error) {
	if _, err := s.session(ctx, token, workspaceWrite); err != nil {
		return model.WorkspaceChangedEvent{}, err
	}
	return s.workspace.DeleteDocument(ctx, id, version)
}

func (s *PluginHostService) DuplicateDocument(ctx context.Context, token, id string) (model.Document, error) {
	if _, err := s.session(ctx, token, workspaceWrite); err != nil {
		return model.Document{}, err
	}
	return s.workspace.DuplicateDocument(ctx, id)
}

func (s *PluginHostService) MoveDocument(ctx context.Context, token string, move model.DocumentMove) (model.Document, error) {
	if _, err := s.session(ctx, token, workspaceWrite); err != nil {
		return model.Document{}, err
	}
	return s.workspace.MoveDocument(ctx, move)
}

// SearchDocuments runs a full-text search of the open vault, narrowed by the
// filter's folder, document kinds and metadata predicates.
func (s *PluginHostService) SearchDocuments(ctx context.Context, token, query string, filter model.SearchFilter) ([]model.DocumentMatch, error) {
	if _, err := s.session(ctx, token, workspaceRead); err != nil {
		return nil, err
	}
	return s.workspace.SearchDocumentsFiltered(ctx, query, filter)
}

// ---- The read-only vault index ----
//
// The index covers the open vault only and is answered from memory: a plugin
// never reaches SQLite or a file through it.

// QueryIndex lists the indexed documents of the open vault that pass a filter.
func (s *PluginHostService) QueryIndex(ctx context.Context, token string, query model.IndexQuery) ([]model.IndexedDocument, error) {
	if _, err := s.session(ctx, token, workspaceRead); err != nil {
		return nil, err
	}
	return s.workspace.QueryIndex(query)
}

// GetLinks answers one links question. what is "outgoing" or "backlinks" for
// one document, or "unresolved" or "graph" for the whole vault.
func (s *PluginHostService) GetLinks(ctx context.Context, token, what, documentID string) (model.DocumentLinks, error) {
	if _, err := s.session(ctx, token, workspaceRead); err != nil {
		return model.DocumentLinks{}, err
	}
	links := model.DocumentLinks{Outgoing: []model.WikiLink{}, Backlinks: []model.Backlink{}, Unresolved: []model.UnresolvedLink{}}
	var err error
	switch what {
	case "outgoing":
		links.Outgoing, err = s.workspace.OutgoingLinks(documentID)
	case "backlinks":
		links.Backlinks, err = s.workspace.Backlinks(documentID)
	case "unresolved":
		links.Unresolved = s.workspace.UnresolvedLinks()
	case "graph":
		graph := s.workspace.LinkGraph()
		links.Graph = &graph
	default:
		err = &model.Error{Code: model.ErrValidation, Message: "links request must be outgoing, backlinks, unresolved or graph"}
	}
	if err != nil {
		return model.DocumentLinks{}, err
	}
	return links, nil
}

// GetTags lists every tag of the open vault with its document count.
func (s *PluginHostService) GetTags(ctx context.Context, token string) ([]model.TagCount, error) {
	if _, err := s.session(ctx, token, workspaceRead); err != nil {
		return nil, err
	}
	return s.workspace.TagCounts(), nil
}

// GetTasks lists the Markdown tasks of the open vault.
func (s *PluginHostService) GetTasks(ctx context.Context, token string, query model.TaskQuery) ([]model.VaultTask, error) {
	if _, err := s.session(ctx, token, workspaceRead); err != nil {
		return nil, err
	}
	return s.workspace.Tasks(query), nil
}

func (s *PluginHostService) ListRevisions(ctx context.Context, token, documentID string) ([]model.Revision, error) {
	if _, err := s.session(ctx, token, workspaceRead); err != nil {
		return nil, err
	}
	return s.workspace.ListRevisions(ctx, documentID)
}

func (s *PluginHostService) CreateSnapshot(ctx context.Context, token string, request model.SnapshotRequest) (model.Revision, error) {
	if _, err := s.session(ctx, token, workspaceWrite); err != nil {
		return model.Revision{}, err
	}
	return s.workspace.CreateSnapshot(ctx, request)
}

func (s *PluginHostService) ListFolders(ctx context.Context, token, projectID string) ([]model.Folder, error) {
	if _, err := s.session(ctx, token, workspaceRead); err != nil {
		return nil, err
	}
	return s.workspace.ListFolders(ctx, projectID, nil)
}

func (s *PluginHostService) GetFolder(ctx context.Context, token, id string) (model.Folder, error) {
	if _, err := s.session(ctx, token, workspaceRead, workspaceWrite); err != nil {
		return model.Folder{}, err
	}
	return s.workspace.GetFolder(ctx, id)
}

func (s *PluginHostService) CreateFolder(ctx context.Context, token string, item model.Folder) (model.Folder, error) {
	if _, err := s.session(ctx, token, workspaceWrite); err != nil {
		return model.Folder{}, err
	}
	return s.workspace.CreateFolder(ctx, item)
}

func (s *PluginHostService) UpdateFolder(ctx context.Context, token string, item model.Folder, version int) (model.Folder, error) {
	if _, err := s.session(ctx, token, workspaceWrite); err != nil {
		return model.Folder{}, err
	}
	return s.workspace.UpdateFolder(ctx, item, version)
}

func (s *PluginHostService) ListTemplates(ctx context.Context, token string, projectID *string) ([]model.Template, error) {
	if _, err := s.session(ctx, token, workspaceRead); err != nil {
		return nil, err
	}
	return s.workspace.ListTemplates(ctx, projectID)
}

func (s *PluginHostService) ApplyTemplate(ctx context.Context, token string, request model.TemplateApplication) (model.Document, error) {
	if _, err := s.session(ctx, token, workspaceWrite); err != nil {
		return model.Document{}, err
	}
	return s.workspace.ApplyTemplate(ctx, request)
}

func (s *PluginHostService) ListDocumentKinds(ctx context.Context, token string) ([]plugins.DocumentKindSpec, error) {
	if _, err := s.session(ctx, token, workspaceRead); err != nil {
		return nil, err
	}
	return s.plugins.ListDocumentKinds(), nil
}

// ---- Media in the open vault's assets folder ----

func (s *PluginHostService) ListMedia(ctx context.Context, token string) ([]model.MediaItem, error) {
	if _, err := s.session(ctx, token, mediaRead); err != nil {
		return nil, err
	}
	return s.workspace.ListMedia(ctx)
}

func (s *PluginHostService) ImportMediaBytes(ctx context.Context, token, filename, dataBase64 string) (string, error) {
	if _, err := s.session(ctx, token, mediaWrite); err != nil {
		return "", err
	}
	return s.workspace.ImportMediaBytes(filename, dataBase64)
}

// DeleteMedia removes a file that no document uses. A plugin can never force
// the deletion of referenced media: that takes the user's confirmation, which
// Edzet's own frontend asks for and then carries out itself.
func (s *PluginHostService) DeleteMedia(ctx context.Context, token, path string) error {
	if _, err := s.session(ctx, token, mediaWrite); err != nil {
		return err
	}
	return s.workspace.DeleteMedia(ctx, path, false)
}

// ---- The plugin's own secrets, in the operating system's secure storage ----

// GetSecret returns one secret of the calling plugin, or nil if it stored
// none by that key. The plugin id comes from the session, so a plugin can
// never name another plugin's secret.
func (s *PluginHostService) GetSecret(ctx context.Context, token, key string) (*string, error) {
	session, err := s.session(ctx, token, storagePermission)
	if err != nil {
		return nil, err
	}
	value, found, err := s.plugins.Secrets().Get(session.PluginID, key)
	if err != nil || !found {
		return nil, err
	}
	return &value, nil
}

// SetSecret stores one secret of the calling plugin. An empty value deletes it.
func (s *PluginHostService) SetSecret(ctx context.Context, token, key, value string) error {
	session, err := s.session(ctx, token, storagePermission)
	if err != nil {
		return err
	}
	return s.plugins.Secrets().Set(session.PluginID, key, value)
}

func (s *PluginHostService) DeleteSecret(ctx context.Context, token, key string) error {
	session, err := s.session(ctx, token, storagePermission)
	if err != nil {
		return err
	}
	return s.plugins.Secrets().Delete(session.PluginID, key)
}

func (s *PluginHostService) HasSecret(ctx context.Context, token, key string) (bool, error) {
	session, err := s.session(ctx, token, storagePermission)
	if err != nil {
		return false, err
	}
	return s.plugins.Secrets().Has(session.PluginID, key), nil
}

// ListSecretKeys returns the key names of the calling plugin's secrets, never the values.
func (s *PluginHostService) ListSecretKeys(ctx context.Context, token string) ([]string, error) {
	session, err := s.session(ctx, token, storagePermission)
	if err != nil {
		return nil, err
	}
	return s.plugins.Secrets().Keys(session.PluginID), nil
}

// ---- The plugin's own files, confined to its data folders ----
//
// File contents travel over /edzet-plugin-io/data/, which streams. These
// calls cover the rest. The plugin id comes from the session, so a plugin
// can never name another plugin's folder.

func (s *PluginHostService) dataSession(ctx context.Context, token string) (*plugins.PluginSession, error) {
	return s.session(ctx, token, storagePermission)
}

// DataStat describes one file or folder, or returns nil when there is none.
func (s *PluginHostService) DataStat(ctx context.Context, token, scope, path string) (*plugins.DataEntry, error) {
	session, err := s.dataSession(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.plugins.Data().Stat(session, scope, path)
}

func (s *PluginHostService) DataList(ctx context.Context, token, scope, dir string, recursive bool) ([]plugins.DataEntry, error) {
	session, err := s.dataSession(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.plugins.Data().List(session, scope, dir, recursive)
}

func (s *PluginHostService) DataMkdir(ctx context.Context, token, scope, dir string) error {
	session, err := s.dataSession(ctx, token)
	if err != nil {
		return err
	}
	return s.plugins.Data().Mkdir(session, scope, dir)
}

// DataRemove deletes a file or an empty folder, or with recursive a whole folder.
func (s *PluginHostService) DataRemove(ctx context.Context, token, scope, path string, recursive bool) error {
	session, err := s.dataSession(ctx, token)
	if err != nil {
		return err
	}
	return s.plugins.Data().Remove(session, scope, path, recursive)
}

func (s *PluginHostService) DataRename(ctx context.Context, token, scope, from, to string) error {
	session, err := s.dataSession(ctx, token)
	if err != nil {
		return err
	}
	return s.plugins.Data().Rename(session, scope, from, to)
}

// DataUsage reports the disk the calling plugin uses in one scope, and its quota.
func (s *PluginHostService) DataUsage(ctx context.Context, token, scope string) (plugins.DataUsage, error) {
	session, err := s.dataSession(ctx, token)
	if err != nil {
		return plugins.DataUsage{}, err
	}
	return s.plugins.Data().Usage(session, scope)
}

// ---- The system browser ----

// OpenExternal shows an http or https link in the system browser. No other
// scheme is accepted, and a plugin can open only a few links in a row.
func (s *PluginHostService) OpenExternal(ctx context.Context, token, url string) error {
	session, err := s.session(ctx, token)
	if err != nil {
		return err
	}
	return s.plugins.OAuth().OpenExternal(session.PluginID, url)
}

// OAuthAuthorize runs one OAuth 2.0 PKCE sign-in for the calling plugin and
// waits for the provider's answer. It ends when the plugin is unloaded.
func (s *PluginHostService) OAuthAuthorize(ctx context.Context, token string, request plugins.OAuthRequest) (plugins.OAuthResult, error) {
	session, err := s.session(ctx, token, plugins.NetworkPermission)
	if err != nil {
		return plugins.OAuthResult{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(session.Ctx, cancel)()
	return s.plugins.OAuth().Authorize(ctx, session.PluginID, request)
}
