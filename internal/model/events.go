package model

// VaultDeltaKind names one typed change to the open vault.
type VaultDeltaKind string

const (
	DeltaDocCreate    VaultDeltaKind = "doc_create"
	DeltaDocUpdate    VaultDeltaKind = "doc_update"
	DeltaDocDelete    VaultDeltaKind = "doc_delete"
	DeltaDocRename    VaultDeltaKind = "doc_rename"
	DeltaDocMove      VaultDeltaKind = "doc_move"
	DeltaDocMeta      VaultDeltaKind = "doc_meta"
	DeltaFolderChange VaultDeltaKind = "folder_change"
	DeltaMediaChange  VaultDeltaKind = "media_change"
	DeltaVaultOpen    VaultDeltaKind = "vault_open"
	DeltaVaultClose   VaultDeltaKind = "vault_close"
)

// VaultDelta is one typed change carried by a WorkspaceChangedEvent. ID is
// the document or folder id, the media path (empty when the file is not
// known), or the project id for vault_open and vault_close. Folder ids are
// empty for the vault root. Titles carry folder names for folder_change.
type VaultDelta struct {
	Kind        VaultDeltaKind `json:"kind"`
	ID          string         `json:"id"`
	OldFolderID string         `json:"oldFolderId,omitempty"`
	NewFolderID string         `json:"newFolderId,omitempty"`
	OldTitle    string         `json:"oldTitle,omitempty"`
	NewTitle    string         `json:"newTitle,omitempty"`
	// Namespaces lists the meta.<namespace> maps a doc_meta change touched.
	Namespaces []string `json:"namespaces,omitempty"`
}

// WikiLink is one [[target#heading|alias]] link in a document body. Offset is
// the position of the opening brackets in UTF-16 code units, as JavaScript
// strings index. ResolvedID is the linked document, empty when unresolved.
type WikiLink struct {
	Target     string `json:"target"`
	Heading    string `json:"heading,omitempty"`
	Alias      string `json:"alias,omitempty"`
	Embed      bool   `json:"embed,omitempty"`
	Line       int    `json:"line"`
	Offset     int    `json:"offset"`
	ResolvedID string `json:"resolvedId,omitempty"`
}

// VaultTask is one Markdown task list item. Offset is the position of its
// checkbox bracket in UTF-16 code units. Line is 1-based.
type VaultTask struct {
	DocumentID    string `json:"documentId"`
	DocumentTitle string `json:"documentTitle"`
	FolderID      string `json:"folderId,omitempty"`
	Line          int    `json:"line"`
	Offset        int    `json:"offset"`
	Checked       bool   `json:"checked"`
	Text          string `json:"text"`
}

// DocumentHeading is one ATX heading of a document body.
type DocumentHeading struct {
	Level  int    `json:"level"`
	Text   string `json:"text"`
	Slug   string `json:"slug"`
	Line   int    `json:"line"`
	Offset int    `json:"offset"`
}

// IndexedDocument is what the read-only vault index knows about a document.
// It never carries the body.
type IndexedDocument struct {
	ID        string                    `json:"id"`
	FolderID  *string                   `json:"folderId"`
	Kind      string                    `json:"kind"`
	Title     string                    `json:"title"`
	Direction string                    `json:"direction,omitempty"`
	Version   int                       `json:"version"`
	CreatedAt string                    `json:"createdAt"`
	UpdatedAt string                    `json:"updatedAt"`
	Meta      map[string]map[string]any `json:"meta"`
	Tags      []string                  `json:"tags"`
	Links     []WikiLink                `json:"links"`
	Headings  []DocumentHeading         `json:"headings"`
	OpenTasks int                       `json:"openTasks"`
	DoneTasks int                       `json:"doneTasks"`
}

// IndexQuery filters the vault index. Zero fields do not filter. FolderID
// limits to one folder and Root to documents in no folder. Meta maps
// "namespace.key" (or a deeper dotted path) to the value it must equal; a
// list value in the document matches when it contains the wanted value.
// HasTask is "open", "done" or "any". SortBy is "updatedAt" (the default,
// newest first), "createdAt" (newest first) or "title".
type IndexQuery struct {
	IDs      []string       `json:"ids,omitempty"`
	Kinds    []string       `json:"kinds,omitempty"`
	FolderID *string        `json:"folderId,omitempty"`
	Root     bool           `json:"root,omitempty"`
	Tag      string         `json:"tag,omitempty"`
	Meta     map[string]any `json:"meta,omitempty"`
	HasTask  string         `json:"hasTask,omitempty"`
	SortBy   string         `json:"sortBy,omitempty"`
	Limit    int            `json:"limit,omitempty"`
}

// Backlink is a link from another document to the one asked about.
type Backlink struct {
	SourceID    string   `json:"sourceId"`
	SourceTitle string   `json:"sourceTitle"`
	Link        WikiLink `json:"link"`
}

// UnresolvedLink is a link target that names no document in the vault.
type UnresolvedLink struct {
	Target    string   `json:"target"`
	SourceIDs []string `json:"sourceIds"`
	Count     int      `json:"count"`
}

type GraphNode struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Kind     string  `json:"kind"`
	FolderID *string `json:"folderId"`
}

// GraphEdge joins two documents. Count is how many links run from Source to
// Target.
type GraphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Count  int    `json:"count"`
}

type LinkGraph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// DocumentLinks answers one links question; only the asked part is filled.
type DocumentLinks struct {
	Outgoing   []WikiLink       `json:"outgoing"`
	Backlinks  []Backlink       `json:"backlinks"`
	Unresolved []UnresolvedLink `json:"unresolved"`
	Graph      *LinkGraph       `json:"graph,omitempty"`
}

type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// TaskQuery filters the vault's tasks. Zero fields do not filter.
type TaskQuery struct {
	DocumentID string  `json:"documentId,omitempty"`
	FolderID   *string `json:"folderId,omitempty"`
	Root       bool    `json:"root,omitempty"`
	Completed  *bool   `json:"completed,omitempty"`
}

// SearchFilter narrows a full-text document search with the vault index.
type SearchFilter struct {
	FolderID *string        `json:"folderId,omitempty"`
	Kinds    []string       `json:"kinds,omitempty"`
	Meta     map[string]any `json:"meta,omitempty"`
	Limit    int            `json:"limit,omitempty"`
}
