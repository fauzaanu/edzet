package model

type MCPFolderSummary struct {
	ProjectID string `json:"projectId"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Active    bool   `json:"active,omitempty"`
	Documents int    `json:"documents,omitempty"`
	Missing   bool   `json:"missing,omitempty"`
}

type MCPSetupInfo struct {
	ExecutablePath string             `json:"executablePath"`
	Packaged       bool               `json:"packaged"`
	Platform       string             `json:"platform"`
	DesktopRunning bool               `json:"desktopRunning"`
	ActiveFolder   *MCPFolderSummary  `json:"activeFolder,omitempty"`
	OpenFolders    []MCPFolderSummary `json:"openFolders"`
	Issue          string             `json:"issue,omitempty"`
}

// MCPCheckStatus values:
// "ready" | "no_folder" | "executable_unavailable" | "owner_unavailable" | "error"
type MCPCheckResult struct {
	OK             bool               `json:"ok"`
	Connected      bool               `json:"connected"`
	Status         string             `json:"status"`
	Mode           string             `json:"mode,omitempty"`        // "desktop" | "headless"
	CatalogMode    string             `json:"catalogMode,omitempty"` // "search" | "full"
	ExecutablePath string             `json:"executablePath,omitempty"`
	Packaged       bool               `json:"packaged"`
	ToolCount      int                `json:"toolCount"`
	TotalTools     int                `json:"totalTools"`
	ActiveFolder   *MCPFolderSummary  `json:"activeFolder,omitempty"`
	OpenFolders    []MCPFolderSummary `json:"openFolders"`
	Message        string             `json:"message"`
	Guidance       string             `json:"guidance,omitempty"`
}
