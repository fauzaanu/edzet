package app

import (
	"context"
	"errors"
	"fmt"

	"fusedocs/internal/model"
	"fusedocs/internal/store"
)

const MaxBatchCommands = 64

func (w *Workspace) Batch(ctx context.Context, commands []model.Command) (WorkspaceChangedEvent, error) {
	if len(commands) == 0 || len(commands) > MaxBatchCommands {
		return WorkspaceChangedEvent{}, invalid("batch must contain 1 to %d commands", MaxBatchCommands)
	}
	event := change("batch")
	err := w.atomic(ctx, func(tx *store.Store, files *fileChanges) error {
		scoped := &Workspace{store: tx, pending: &event, files: files, activeProject: w.activeProject}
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
		return WorkspaceChangedEvent{}, err
	}
	w.emit(event)
	return event.WorkspaceChangedEvent, nil
}

func invalid(format string, args ...any) error {
	return &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf(format, args...)}
}

func (w *Workspace) execute(ctx context.Context, command model.Command) error {
	count := 0
	for _, provided := range []bool{command.ApplyTemplate != nil, command.Document != nil, command.DocumentMove != nil, command.Folder != nil, command.FolderMove != nil, command.Glossary != nil, command.Letter != nil, command.Order != nil, command.Outline != nil, command.Project != nil, command.Reference != nil, command.Restore != nil, command.Section != nil, command.SectionMove != nil, command.SectionOrder != nil, command.SectionTarget != nil, command.Settings != nil, command.Snapshot != nil, command.Style != nil, command.Target != nil, command.Template != nil} {
		if provided {
			count++
		}
	}
	if count != 1 {
		return invalid("command must carry exactly one mutation payload")
	}
	switch command.Operation {
	case "create_project":
		if command.Project != nil && command.Version == 0 {
			_, err := w.CreateProject(ctx, *command.Project)
			return err
		}
	case "update_project":
		if command.Project != nil {
			_, err := w.UpdateProject(ctx, *command.Project, command.Version)
			return err
		}
	case "delete_project":
		if command.Target != nil && command.Version == 0 {
			_, err := w.DeleteProject(ctx, command.Target.ID, command.Target.Version)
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
	case "update_letter":
		if command.Letter != nil {
			_, err := w.UpdateLetter(ctx, *command.Letter, command.Version)
			return err
		}
	case "update_outline":
		if command.Outline != nil {
			_, err := w.UpdateOutline(ctx, *command.Outline, command.Version)
			return err
		}
	case "create_section":
		if command.Section != nil {
			_, err := w.CreateSection(ctx, *command.Section, command.Version)
			return err
		}
	case "update_section":
		if command.Section != nil {
			_, err := w.UpdateSection(ctx, *command.Section, command.Version)
			return err
		}
	case "delete_section":
		if command.SectionTarget != nil && command.Version == 0 {
			_, err := w.DeleteSection(ctx, *command.SectionTarget)
			return err
		}
	case "move_section":
		if command.SectionMove != nil && command.Version == 0 {
			_, err := w.MoveSection(ctx, *command.SectionMove)
			return err
		}
	case "reorder_sections":
		if command.SectionOrder != nil && command.Version == 0 {
			_, err := w.ReorderSections(ctx, *command.SectionOrder)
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
	case "create_style":
		if command.Style != nil && command.Version == 0 {
			_, err := w.CreateStyle(ctx, *command.Style)
			return err
		}
	case "update_style":
		if command.Style != nil {
			_, err := w.UpdateStyle(ctx, *command.Style, command.Version)
			return err
		}
	case "delete_style":
		if command.Target != nil && command.Version == 0 {
			return w.DeleteStyle(ctx, command.Target.ID, command.Target.Version)

		}
	case "create_glossary_entry":
		if command.Glossary != nil && command.Version == 0 {
			_, err := w.CreateGlossaryEntry(ctx, *command.Glossary)
			return err
		}
	case "update_glossary_entry":
		if command.Glossary != nil {
			_, err := w.UpdateGlossaryEntry(ctx, *command.Glossary, command.Version)
			return err
		}
	case "delete_glossary_entry":
		if command.Target != nil && command.Version == 0 {
			return w.DeleteGlossaryEntry(ctx, command.Target.ID, command.Target.Version)

		}
	case "create_reference":
		if command.Reference != nil && command.Version == 0 {
			_, err := w.CreateReference(ctx, *command.Reference)
			return err
		}
	case "update_reference":
		if command.Reference != nil {
			_, err := w.UpdateReference(ctx, *command.Reference, command.Version)
			return err
		}
	case "delete_reference":
		if command.Target != nil && command.Version == 0 {
			return w.DeleteReference(ctx, command.Target.ID, command.Target.Version)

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
