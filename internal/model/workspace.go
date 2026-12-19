package model

// Record holds the lifecycle fields shared by editable workspace rows.
type Record struct {
	ID        string  `json:"id"`
	Version   int     `json:"version"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
	DeletedAt *string `json:"deletedAt"`
}

type Project struct {
	Record
	Name           string  `json:"name"`
	DefaultStyleID *string `json:"defaultStyleId"`
}

type Folder struct {
	Record
	ProjectID string  `json:"projectId"`
	ParentID  *string `json:"parentId"`
	Name      string  `json:"name"`
	Position  int     `json:"position"`
}

type Workspace struct {
	Ready         bool `json:"ready"`
	SchemaVersion int  `json:"schemaVersion"`
}

// ProjectCounts summarizes sidebar files and top-level chats without loading their contents.
type ProjectCounts struct {
	Documents     int `json:"documents"`
	Presentations int `json:"presentations"`
	Spreadsheets  int `json:"spreadsheets"`
	Browsers      int `json:"browsers"`
	Designs       int `json:"designs"`
	Canvases      int `json:"canvases"`
	Chats         int `json:"chats"`
}

// FolderCard is one opened vault folder in the sidebar's ordered card list.
// Only the active card is the open vault; the others are remembered paths.
type FolderCard struct {
	ProjectID string `json:"projectId,omitempty"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	Documents int    `json:"documents"`
	Active    bool   `json:"active"`
	Missing   bool   `json:"missing"`
}

type OpenFolder struct {
	Path      string  `json:"path"`
	Name      string  `json:"name"`
	Workspace Project `json:"workspace"`
}
