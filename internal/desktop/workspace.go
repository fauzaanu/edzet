package desktop

import (
	"context"

	"dives/internal/model"
	"dives/internal/store"
)

type WorkspaceService struct {
	store *store.Store
}

func NewWorkspaceService(store *store.Store) *WorkspaceService {
	return &WorkspaceService{store: store}
}

func (s *WorkspaceService) GetWorkspace(ctx context.Context) (model.Workspace, error) {
	return s.store.GetWorkspace(ctx)
}
