package desktop

import (
	"context"

	"edzet/internal/app"
	"edzet/internal/convert"
	"edzet/internal/model"
	"edzet/internal/vault"
)

type WorkspaceService struct {
	workspace  *app.Workspace
	pickFolder func() (string, error)
	pickFile   func(kind, pattern string) (string, error)
}

func NewWorkspaceService(workspace *app.Workspace, pickFolder func() (string, error), pickFile func(kind, pattern string) (string, error)) *WorkspaceService {
	return &WorkspaceService{workspace: workspace, pickFolder: pickFolder, pickFile: pickFile}
}

func (s *WorkspaceService) GetOpenFolder(ctx context.Context) (model.OpenFolder, error) {
	return s.workspace.GetOpenFolder(ctx)
}

func (s *WorkspaceService) OpenFolder(ctx context.Context, path string) (*model.OpenFolder, error) {
	if path == "" {
		if s.pickFolder == nil {
			return nil, &model.Error{Code: model.ErrUnavailable, Message: "folder picker is unavailable"}
		}
		var err error
		path, err = s.pickFolder()
		if err != nil || path == "" {
			return nil, err
		}
	}
	folder, err := s.workspace.OpenFolder(ctx, path)
	return &folder, err
}

func (s *WorkspaceService) PickMedia(ctx context.Context, kind string) (string, error) {
	pattern := vault.MediaFilter(kind)
	if pattern == "" {
		return "", &model.Error{Code: model.ErrValidation, Message: "unsupported media kind"}
	}
	if s.pickFile == nil {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "media picker is unavailable"}
	}
	folder, err := s.workspace.GetOpenFolder(ctx)
	if err != nil {
		return "", err
	}
	filename, err := s.pickFile(kind, pattern)
	if err != nil || filename == "" {
		return "", err
	}
	return s.workspace.ImportMediaFile(folder.Path, filename, kind)
}

func (s *WorkspaceService) ImportDocument(ctx context.Context, folderID, sourcePath string) (*model.Document, error) {
	var expectedVault string
	if sourcePath == "" {
		if s.pickFile == nil {
			return nil, &model.Error{Code: model.ErrUnavailable, Message: "document picker is unavailable"}
		}
		folder, err := s.workspace.GetOpenFolder(ctx)
		if err != nil {
			return nil, err
		}
		expectedVault = folder.Path
		sourcePath, err = s.pickFile("Documents", convert.FileFilter())
		if err != nil || sourcePath == "" {
			return nil, err
		}
	}
	document, err := s.workspace.ImportDocument(ctx, folderID, sourcePath, expectedVault)
	if err != nil {
		return nil, err
	}
	return &document, nil
}

func (s *WorkspaceService) ImportDocumentBytes(ctx context.Context, folderID, filename, dataBase64 string) (model.Document, error) {
	return s.workspace.ImportDocumentBytes(ctx, folderID, filename, dataBase64)
}

func (s *WorkspaceService) ImportMediaBytes(filename, dataBase64 string) (string, error) {
	return s.workspace.ImportMediaBytes(filename, dataBase64)
}

// ListMedia lists the files in the open vault's assets folder and the documents that use them.
func (s *WorkspaceService) ListMedia(ctx context.Context) ([]model.MediaItem, error) {
	return s.workspace.ListMedia(ctx)
}

// DeleteMedia removes a file from assets/. Referenced files need force.
func (s *WorkspaceService) DeleteMedia(ctx context.Context, path string, force bool) error {
	return s.workspace.DeleteMedia(ctx, path, force)
}

func (s *WorkspaceService) ListRecentFolders(ctx context.Context) ([]string, error) {
	return s.workspace.ListRecentFolders(ctx)
}

// ListFolderCards lists the sidebar's opened folders in order, marking the active one.
func (s *WorkspaceService) ListFolderCards(ctx context.Context) ([]model.FolderCard, error) {
	return s.workspace.ListFolderCards(ctx)
}

// RemoveFolderCard takes a folder off the sidebar list without touching its files.
func (s *WorkspaceService) RemoveFolderCard(ctx context.Context, path string) error {
	return s.workspace.RemoveFolderCard(ctx, path)
}

func (s *WorkspaceService) RefreshVault(ctx context.Context) (model.WorkspaceChangedEvent, error) {
	return s.workspace.RefreshVault(ctx)
}

func (s *WorkspaceService) GetWorkspace(ctx context.Context) (model.Workspace, error) {
	return s.workspace.GetWorkspace(ctx)
}

func (s *WorkspaceService) UpdateProject(ctx context.Context, item model.Project, version int) (model.Project, error) {
	return s.workspace.UpdateProject(ctx, item, version)
}

func (s *WorkspaceService) ListFolders(ctx context.Context, projectID string, parentID *string) ([]model.Folder, error) {
	return s.workspace.ListFolders(ctx, projectID, parentID)
}

func (s *WorkspaceService) GetFolder(ctx context.Context, id string) (model.Folder, error) {
	return s.workspace.GetFolder(ctx, id)
}

func (s *WorkspaceService) CreateFolder(ctx context.Context, item model.Folder) (model.Folder, error) {
	return s.workspace.CreateFolder(ctx, item)
}

func (s *WorkspaceService) UpdateFolder(ctx context.Context, item model.Folder, version int) (model.Folder, error) {
	return s.workspace.UpdateFolder(ctx, item, version)
}

func (s *WorkspaceService) DeleteFolder(ctx context.Context, id string, version int) (model.WorkspaceChangedEvent, error) {
	return s.workspace.DeleteFolder(ctx, id, version)
}

func (s *WorkspaceService) MoveFolder(ctx context.Context, move model.FolderMove) (model.Folder, error) {
	return s.workspace.MoveFolder(ctx, move)
}

func (s *WorkspaceService) ReorderFolders(ctx context.Context, order model.SiblingOrder) ([]model.Folder, error) {
	return s.workspace.ReorderFolders(ctx, order)
}

func (s *WorkspaceService) GetSettings(ctx context.Context) ([]model.Setting, error) {
	return s.workspace.GetSettings(ctx)
}

func (s *WorkspaceService) UpdateSettings(ctx context.Context, updates []model.SettingUpdate) ([]model.Setting, error) {
	return s.workspace.UpdateSettings(ctx, updates)
}

func (s *WorkspaceService) ListSystemFonts(ctx context.Context, refresh bool) ([]model.SystemFont, error) {
	return s.workspace.ListSystemFonts(ctx, refresh)
}

func (s *WorkspaceService) Batch(ctx context.Context, commands []model.Command) (model.WorkspaceChangedEvent, error) {
	return s.workspace.Batch(ctx, commands)
}
