package model

import "encoding/json"

// VersionedID identifies an editable row and the version used to order it.
type VersionedID struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

type SiblingOrder struct {
	ProjectID string        `json:"projectId"`
	ParentID  *string       `json:"parentId"`
	Items     []VersionedID `json:"items"`
}

type FolderMove struct {
	VersionedID
	ParentID *string `json:"parentId"`
	Position int     `json:"position"`
}

type DocumentMove struct {
	VersionedID
	ProjectID string  `json:"projectId"`
	FolderID  *string `json:"folderId"`
	Position  int     `json:"position"`
}

type SettingUpdate struct {
	Key     SettingKey      `json:"key"`
	Value   json.RawMessage `json:"value"`
	Version int             `json:"version"`
}

type TemplateApplication struct {
	TemplateID string  `json:"templateId"`
	ProjectID  string  `json:"projectId"`
	FolderID   *string `json:"folderId"`
	Title      *string `json:"title"`
	Position   int     `json:"position"`
}

type WorkspaceChangedEvent struct {
	Operation   string         `json:"operation"`
	ProjectIDs  []string       `json:"projectIds"`
	DocumentIDs []string       `json:"documentIds"`
	EntityIDs   []string       `json:"entityIds"`
	Versions    map[string]int `json:"versions"`
	// Changes are the typed open-vault changes behind this event. See events.go.
	Changes []VaultDelta `json:"changes,omitempty"`
	// Error carries an asynchronous persistence error message (for example when
	// Operation is "canvas_flush_error").
	Error string `json:"error,omitempty"`
}

// Command carries one typed mutation payload. Version is the expected version
// for update operations whose payload has no version of its own. Delete and
// duplicate operations name their row in Target.
type Command struct {
	Operation     string               `json:"operation"`
	Version       int                  `json:"version,omitempty"`
	Target        *VersionedID         `json:"target,omitempty"`
	Project       *Project             `json:"project,omitempty"`
	Folder        *Folder              `json:"folder,omitempty"`
	FolderMove    *FolderMove          `json:"folderMove,omitempty"`
	Order         *SiblingOrder        `json:"order,omitempty"`
	Document      *Document            `json:"document,omitempty"`
	DocumentMove  *DocumentMove        `json:"documentMove,omitempty"`
	Snapshot      *SnapshotRequest     `json:"snapshot,omitempty"`
	Restore       *RestoreRequest      `json:"restore,omitempty"`
	Template      *Template            `json:"template,omitempty"`
	ApplyTemplate *TemplateApplication `json:"applyTemplate,omitempty"`
	Settings      []SettingUpdate      `json:"settings,omitempty"`
}

type SnapshotRequest struct {
	VersionedID
	Label  string         `json:"label"`
	Source RevisionSource `json:"source"`
}

type RestoreRequest struct {
	VersionedID
	RevisionID string `json:"revisionId"`
}
