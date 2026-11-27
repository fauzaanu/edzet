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

type OpenFolder struct {
	Path      string  `json:"path"`
	Name      string  `json:"name"`
	Workspace Project `json:"workspace"`
}
