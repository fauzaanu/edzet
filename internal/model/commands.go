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

type SectionOrder struct {
	DocumentID string   `json:"documentId"`
	Version    int      `json:"version"`
	IDs        []string `json:"ids"`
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

type SectionMove struct {
	ID         string `json:"id"`
	DocumentID string `json:"documentId"`
	Version    int    `json:"version"`
	Position   int    `json:"position"`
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

type SectionCreated struct {
	Section  Section  `json:"section"`
	Document Document `json:"document"`
}

type WorkspaceChangedEvent struct {
	Operation   string         `json:"operation"`
	ProjectIDs  []string       `json:"projectIds"`
	DocumentIDs []string       `json:"documentIds"`
	EntityIDs   []string       `json:"entityIds"`
	Versions    map[string]int `json:"versions"`
}

// Command carries one typed mutation payload. Version is the expected version
// for update operations whose payload has no version of its own.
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
	Letter        *LetterMetadata      `json:"letter,omitempty"`
	Outline       *StoryOutline        `json:"outline,omitempty"`
	Section       *Section             `json:"section,omitempty"`
	SectionMove   *SectionMove         `json:"sectionMove,omitempty"`
	SectionOrder  *SectionOrder        `json:"sectionOrder,omitempty"`
	SectionTarget *SectionTarget       `json:"sectionTarget,omitempty"`
	Snapshot      *SnapshotRequest     `json:"snapshot,omitempty"`
	Restore       *RestoreRequest      `json:"restore,omitempty"`
	Template      *Template            `json:"template,omitempty"`
	ApplyTemplate *TemplateApplication `json:"applyTemplate,omitempty"`
	Style         *StyleProfile        `json:"style,omitempty"`
	Glossary      *GlossaryEntry       `json:"glossary,omitempty"`
	Reference     *ReferenceNote       `json:"reference,omitempty"`
	Settings      []SettingUpdate      `json:"settings,omitempty"`
}

type SectionTarget struct {
	VersionedID
	DocumentID string `json:"documentId"`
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
