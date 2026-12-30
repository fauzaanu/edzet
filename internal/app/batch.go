package app

import (
	"context"
	"errors"
	"fmt"

	"edzet/internal/model"
	"edzet/internal/store"
)

const MaxBatchCommands = 64

func (w *Workspace) Batch(ctx context.Context, commands []model.Command) (WorkspaceChangedEvent, error) {
	if len(commands) == 0 || len(commands) > MaxBatchCommands {
		return WorkspaceChangedEvent{}, invalid("batch must contain 1 to %d commands", MaxBatchCommands)
	}
	if cs := w.getCanvasSync(); cs != nil {
		if cs.hasDirty() {
			if err := w.FlushAllCanvases(ctx); err != nil {
				return WorkspaceChangedEvent{}, err
			}
		}
		translated := make([]model.Command, len(commands))
		copy(translated, commands)
		for i := range translated {
			cmd := &translated[i]
			switch cmd.Operation {
			case "update_document":
				if cmd.Document != nil && cs.hasState(cmd.Document.ID) {
					cmd.Version = cs.translateExpectedDBVersion(cmd.Document.ID, cmd.Version)
				}
			case "delete_document":
				if cmd.Target != nil && cs.hasState(cmd.Target.ID) {
					t := *cmd.Target
					t.Version = cs.translateExpectedDBVersion(t.ID, t.Version)
					cmd.Target = &t
				}
			case "move_document":
				if cmd.DocumentMove != nil && cs.hasState(cmd.DocumentMove.ID) {
					m := *cmd.DocumentMove
					m.Version = cs.translateExpectedDBVersion(m.ID, m.Version)
					cmd.DocumentMove = &m
				}
			case "create_snapshot":
				if cmd.Snapshot != nil && cs.hasState(cmd.Snapshot.ID) {
					s := *cmd.Snapshot
					s.Version = cs.translateExpectedDBVersion(s.ID, s.Version)
					cmd.Snapshot = &s
				}
			case "restore_revision":
				if cmd.Restore != nil && cs.hasState(cmd.Restore.ID) {
					r := *cmd.Restore
					r.Version = cs.translateExpectedDBVersion(r.ID, r.Version)
					cmd.Restore = &r
				}
			}
		}
		commands = translated
	}
	event := change("batch")
	var rollbacks []func()
	err := w.atomic(ctx, func(tx *store.Store, files *fileChanges) error {
		scoped := &Workspace{store: tx, pending: &event, files: files, activeProject: w.activeProject, history: w.ensureHistory(), rollbacks: &rollbacks}
		for index, command := range commands {
			if err := scoped.execute(ctx, command); err != nil {
				var domain *model.Error
				if errors.As(err, &domain) {
					return &model.Error{Code: domain.Code, CommandIndex: &index, Message: fmt.Sprintf("command %d: %s", index, domain.Message)}
				}
				return fmt.Errorf("command %d: %w", index, err)
			}
		}
		return nil
	})
	if err != nil {
		for i := len(rollbacks) - 1; i >= 0; i-- {
			rollbacks[i]()
		}
		return WorkspaceChangedEvent{}, err
	}
	w.reconcileCanvasSyncAfterVaultResync(&event)
	for _, command := range commands {
		if command.Operation == "update_settings" {
			w.InvalidateAgentSettings()
			break
		}
	}
	w.emit(event)
	return event.WorkspaceChangedEvent, nil
}

func invalid(format string, args ...any) error {
	return &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf(format, args...)}
}

func (w *Workspace) execute(ctx context.Context, command model.Command) error {
	count := 0
	for _, provided := range []bool{command.ApplyTemplate != nil, command.Document != nil, command.DocumentMove != nil, command.Folder != nil, command.FolderMove != nil, command.Order != nil, command.Project != nil, command.Restore != nil, command.Settings != nil, command.Snapshot != nil, command.Target != nil, command.Template != nil} {
		if provided {
			count++
		}
	}
	if count != 1 {
		return invalid("command must carry exactly one mutation payload")
	}
	switch command.Operation {
	case "update_project":
		if command.Project != nil {
			_, err := w.UpdateProject(ctx, *command.Project, command.Version)
			return err
		}
	case "create_folder":
		if command.Folder != nil && command.Version == 0 {
			_, err := w.CreateFolder(ctx, *command.Folder)
			return err
		}
	case "update_folder":
		if command.Folder != nil {
			_, err := w.UpdateFolder(ctx, *command.Folder, command.Version)
			return err
		}
	case "delete_folder":
		if command.Target != nil && command.Version == 0 {
			_, err := w.DeleteFolder(ctx, command.Target.ID, command.Target.Version)
			return err
		}
	case "move_folder":
		if command.FolderMove != nil && command.Version == 0 {
			_, err := w.MoveFolder(ctx, *command.FolderMove)
			return err
		}
	case "reorder_folders":
		if command.Order != nil && command.Version == 0 {
			_, err := w.ReorderFolders(ctx, *command.Order)
			return err
		}
	case "create_document":
		if command.Document != nil && command.Version == 0 {
			_, err := w.CreateDocument(ctx, *command.Document)
			return err
		}
	case "update_document":
		if command.Document != nil {
			_, err := w.UpdateDocument(ctx, *command.Document, command.Version)
			return err
		}
	case "delete_document":
		if command.Target != nil && command.Version == 0 {
			_, err := w.DeleteDocument(ctx, command.Target.ID, command.Target.Version)
			return err
		}
	case "duplicate_document":
		if command.Target != nil && command.Version == 0 {
			_, err := w.DuplicateDocument(ctx, command.Target.ID)
			return err
		}
	case "move_document":
		if command.DocumentMove != nil && command.Version == 0 {
			_, err := w.MoveDocument(ctx, *command.DocumentMove)
			return err
		}
	case "reorder_documents":
		if command.Order != nil && command.Version == 0 {
			_, err := w.ReorderDocuments(ctx, *command.Order)
			return err
		}
	case "create_snapshot":
		if command.Snapshot != nil && command.Version == 0 {
			_, err := w.CreateSnapshot(ctx, *command.Snapshot)
			return err
		}
	case "restore_revision":
		if command.Restore != nil && command.Version == 0 {
			_, err := w.RestoreRevision(ctx, *command.Restore)
			return err
		}
	case "create_template":
		if command.Template != nil && command.Version == 0 {
			_, err := w.CreateTemplate(ctx, *command.Template)
			return err
		}
	case "update_template":
		if command.Template != nil {
			_, err := w.UpdateTemplate(ctx, *command.Template, command.Version)
			return err
		}
	case "delete_template":
		if command.Target != nil && command.Version == 0 {
			return w.DeleteTemplate(ctx, command.Target.ID, command.Target.Version)
		}
	case "apply_template":
		if command.ApplyTemplate != nil && command.Version == 0 {
			_, err := w.ApplyTemplate(ctx, *command.ApplyTemplate)
			return err
		}
	case "update_settings":
		if command.Settings != nil && command.Version == 0 {
			_, err := w.UpdateSettings(ctx, command.Settings)
			return err
		}
	}
	return invalid("unsupported operation or invalid command payload")
}
