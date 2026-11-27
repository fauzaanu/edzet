package desktop

import (
	"context"
	"dives/internal/app"
	"dives/internal/model"
)

type WorkspaceService struct{ workspace *app.Workspace }

func NewWorkspaceService(workspace *app.Workspace) *WorkspaceService {
	return &WorkspaceService{workspace: workspace}
}

func (s *WorkspaceService) GetWorkspace(ctx context.Context) (model.Workspace, error) {
	return s.workspace.GetWorkspace(ctx)
}

func (s *WorkspaceService) ListProjects(ctx context.Context) ([]model.Project, error) {
	return s.workspace.ListProjects(ctx)
}

func (s *WorkspaceService) GetProject(ctx context.Context, id string) (model.Project, error) {
	return s.workspace.GetProject(ctx, id)
}

func (s *WorkspaceService) CreateProject(ctx context.Context, item model.Project) (model.Project, error) {
	return s.workspace.CreateProject(ctx, item)
}

func (s *WorkspaceService) UpdateProject(ctx context.Context, item model.Project, version int) (model.Project, error) {
	return s.workspace.UpdateProject(ctx, item, version)
}

func (s *WorkspaceService) DeleteProject(ctx context.Context, id string, version int) (model.WorkspaceChangedEvent, error) {
	return s.workspace.DeleteProject(ctx, id, version)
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

func (s *WorkspaceService) Batch(ctx context.Context, commands []model.Command) (model.WorkspaceChangedEvent, error) {
	return s.workspace.Batch(ctx, commands)
}
