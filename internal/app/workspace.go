package app

import (
	"context"
	"fusedocs/internal/model"
	"fusedocs/internal/store"
)

func (w *Workspace) GetWorkspace(ctx context.Context) (model.Workspace, error) {
	return w.store.GetWorkspace(ctx)
}

func (w *Workspace) ListProjects(ctx context.Context) ([]model.Project, error) {
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	projects, err := w.store.ListProjects(ctx)
	for i, project := range projects {
		if project.ID == w.activeProject && i > 0 {
			copy(projects[1:i+1], projects[:i])
			projects[0] = project
			break
		}
	}
	return projects, err
}

func (w *Workspace) GetProject(ctx context.Context, id string) (model.Project, error) {
	return w.store.GetProject(ctx, id)
}

func (w *Workspace) CreateProject(ctx context.Context, item model.Project) (model.Project, error) {
	var result model.Project
	err := w.mutate(ctx, "create_project", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.CreateProject(ctx, item)
		if err != nil {
			return err
		}
		event.project(result.ID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) UpdateProject(ctx context.Context, item model.Project, version int) (model.Project, error) {
	var result model.Project
	err := w.mutate(ctx, "update_project", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.UpdateProject(ctx, item, version)
		if err != nil {
			return err
		}
		event.project(result.ID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) DeleteProject(ctx context.Context, id string, version int) (WorkspaceChangedEvent, error) {
	return w.mutateWithChange(ctx, "delete_project", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.GetProject(ctx, id)
		if err != nil {
			return err
		}
		if err := event.descendants(ctx, tx, current.ID, nil); err != nil {
			return err
		}
		err = tx.DeleteProject(ctx, id, version)
		if err != nil {
			return err
		}
		event.project(current.ID)
		event.entity(current.ID, current.Version+1)
		return nil
	})
}

func (w *Workspace) ListFolders(ctx context.Context, projectID string, parentID *string) ([]model.Folder, error) {
	return w.store.ListFolders(ctx, projectID, parentID)
}

func (w *Workspace) GetFolder(ctx context.Context, id string) (model.Folder, error) {
	return w.store.GetFolder(ctx, id)
}

func (w *Workspace) CreateFolder(ctx context.Context, item model.Folder) (model.Folder, error) {
	var result model.Folder
	err := w.mutate(ctx, "create_folder", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.CreateFolder(ctx, item)
		if err != nil {
			return err
		}
		event.folder(result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return w.GetFolder(ctx, result.ID)
}

func (w *Workspace) UpdateFolder(ctx context.Context, item model.Folder, version int) (model.Folder, error) {
	var result model.Folder
	err := w.mutate(ctx, "update_folder", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.UpdateFolder(ctx, item, version)
		if err != nil {
			return err
		}
		event.folder(result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return w.GetFolder(ctx, result.ID)
}

func (w *Workspace) DeleteFolder(ctx context.Context, id string, version int) (WorkspaceChangedEvent, error) {
	return w.mutateWithChange(ctx, "delete_folder", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.GetFolder(ctx, id)
		if err != nil {
			return err
		}
		if err := event.descendants(ctx, tx, current.ProjectID, &current.ID); err != nil {
			return err
		}
		err = tx.DeleteFolder(ctx, id, version)
		if err != nil {
			return err
		}
		current.Version++
		event.folder(current)
		return nil
	})
}

func (w *Workspace) MoveFolder(ctx context.Context, move model.FolderMove) (model.Folder, error) {
	var result model.Folder
	err := w.mutate(ctx, "move_folder", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.MoveFolder(ctx, move)
		if err != nil {
			return err
		}
		event.folder(result)
		if err := event.descendants(ctx, tx, result.ProjectID, &result.ID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	return w.GetFolder(ctx, result.ID)
}

func (w *Workspace) ReorderFolders(ctx context.Context, order model.SiblingOrder) ([]model.Folder, error) {
	var result []model.Folder
	err := w.mutate(ctx, "reorder_folders", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.ReorderFolders(ctx, order)
		if err != nil {
			return err
		}
		event.project(order.ProjectID)
		for _, folder := range result {
			event.folder(folder)
		}
		return nil
	})
	return result, err
}
