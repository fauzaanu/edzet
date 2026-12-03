package store

import (
	"context"
	"database/sql"

	"fusedocs/internal/model"
)

func (s *Store) MoveFolder(ctx context.Context, move model.FolderMove) (model.Folder, error) {
	var result model.Folder
	err := s.write(ctx, func(tx *sql.Tx) error {
		folder, err := getFolder(ctx, tx, move.ID)
		if err != nil {
			return err
		}
		folder.ParentID, folder.Position = move.ParentID, move.Position
		result, err = (&Store{tx: tx}).UpdateFolder(ctx, folder, move.Version)
		return err
	})
	return result, err
}

func (s *Store) MoveDocument(ctx context.Context, move model.DocumentMove) (model.Document, error) {
	var result model.Document
	err := s.editDocument(ctx, move.ID, move.Version, func(tx *sql.Tx, current model.Document) error {
		if err := validateFolder(ctx, tx, move.ProjectID, move.FolderID); err != nil {
			return err
		}
		if err := validateStyle(ctx, tx, move.ProjectID, current.StyleID); err != nil {
			return err
		}
		if err := validateContentType(ctx, tx, move.ProjectID, current.Kind, current.CustomTypeID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE documents SET project_id = ?, folder_id = ?, position = ? WHERE id = ?", move.ProjectID, move.FolderID, move.Position, move.ID)
		return err
	}, &result)
	return result, err
}

func (s *Store) ReorderFolders(ctx context.Context, order model.SiblingOrder) ([]model.Folder, error) {
	var result []model.Folder
	err := s.write(ctx, func(tx *sql.Tx) error {
		scoped := &Store{tx: tx}
		if err := validateFolder(ctx, tx, order.ProjectID, order.ParentID); err != nil {
			return err
		}
		rows, err := scoped.ListFolders(ctx, order.ProjectID, order.ParentID)
		if err != nil {
			return err
		}
		versions := make(map[string]int, len(rows))
		for _, row := range rows {
			versions[row.ID] = row.Version
		}
		if err := reorder(ctx, tx, "folders", versions, order.Items); err != nil {
			return err
		}
		result, err = scoped.ListFolders(ctx, order.ProjectID, order.ParentID)
		return err
	})
	return result, err
}

func (s *Store) ReorderDocuments(ctx context.Context, order model.SiblingOrder) ([]model.Document, error) {
	var result []model.Document
	err := s.write(ctx, func(tx *sql.Tx) error {
		scoped := &Store{tx: tx}
		if err := validateFolder(ctx, tx, order.ProjectID, order.ParentID); err != nil {
			return err
		}
		rows, err := scoped.ListDocuments(ctx, order.ProjectID, order.ParentID)
		if err != nil {
			return err
		}
		versions := make(map[string]int, len(rows))
		for _, row := range rows {
			versions[row.ID] = row.Version
		}
		if err := reorder(ctx, tx, "documents", versions, order.Items); err != nil {
			return err
		}
		result, err = scoped.ListDocuments(ctx, order.ProjectID, order.ParentID)
		return err
	})
	return result, err
}

func reorder(ctx context.Context, tx *sql.Tx, table string, versions map[string]int, order []model.VersionedID) error {
	if len(versions) != len(order) {
		return failure(model.ErrValidation, "order must include every sibling exactly once")
	}
	for _, item := range order {
		version, ok := versions[item.ID]
		if !ok {
			return failure(model.ErrValidation, "order must include every sibling exactly once")
		}
		if err := checkVersion(version, item.Version); err != nil {
			return err
		}
		delete(versions, item.ID)
	}
	now := timestamp()
	for position, item := range order {
		if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET position = ?, version = version + 1, updated_at = ? WHERE id = ?", position, now, item.ID); err != nil {
			return err
		}
	}
	return nil
}
