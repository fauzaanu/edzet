package mcp

import (
	"context"
	"os"
	"slices"

	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/model"
	"edzet/internal/plugins"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	RuntimeDesktop  = "desktop"
	RuntimeHeadless = "headless"
)

type catalogModeKey struct{}

func withCatalogMode(ctx context.Context, mode CatalogMode) context.Context {
	return context.WithValue(ctx, catalogModeKey{}, mode)
}

func catalogModeFromContext(ctx context.Context) CatalogMode {
	if mode, ok := ctx.Value(catalogModeKey{}).(CatalogMode); ok && mode != "" {
		return mode
	}
	return ModeSearch
}

var runScopedToolNames = []string{
	"edzet_read_attachment",
	capabilitiesToolName,
	delegateToolName,
	taskStatusToolName,
	taskCancelToolName,
}

const (
	mcpTargetingRules = "Omitting projectId targets activeFolder (which follows desktop folder switches). " +
		"Passing projectId from openFolders pins the call to that eligible folder across desktop switches. " +
		"Missing, removed, or invalid projectId values are rejected and never silently redirected."
	mcpDesktopOnlyNote = "Webview-only plugin tools require the Edzet desktop app to be running. " +
		"Core document, folder, presentation, spreadsheet, export, template, and skill tools, plus headless WASM plugin tools, work both with desktop open and headlessly."
)

type mcpContextBoundaries struct {
	DesktopOnlyNote string   `json:"desktopOnlyNote"`
	RunScopedTools  []string `json:"runScopedTools"`
	DisabledPlugins []string `json:"disabledPlugins,omitempty"`
}

type mcpContextResult struct {
	Mode           string                   `json:"mode"`
	CatalogMode    string                   `json:"catalogMode"`
	Ready          bool                     `json:"ready"`
	ActiveFolder   *model.MCPFolderSummary  `json:"activeFolder,omitempty"`
	OpenFolders    []model.MCPFolderSummary `json:"openFolders"`
	TargetingRules string                   `json:"targetingRules"`
	Boundaries     mcpContextBoundaries     `json:"boundaries"`
}

// FolderSummaries returns the active folder (if open and present on disk) and
// the ordered list of sidebar folders with their project IDs.
func FolderSummaries(ctx context.Context, w *app.Workspace) (*model.MCPFolderSummary, []model.MCPFolderSummary, error) {
	if w == nil {
		return nil, []model.MCPFolderSummary{}, nil
	}
	cards, err := w.ListFolderCards(ctx)
	if err != nil {
		return nil, nil, err
	}
	folders := make([]model.MCPFolderSummary, 0, len(cards))
	var active *model.MCPFolderSummary
	for _, card := range cards {
		summary := model.MCPFolderSummary{
			ProjectID: card.ProjectID,
			Name:      card.Name,
			Path:      card.Path,
			Active:    card.Active,
			Documents: card.Documents,
			Missing:   card.Missing,
		}
		folders = append(folders, summary)
		if card.Active && !card.Missing {
			copy := summary
			active = &copy
		}
	}
	if active == nil {
		if open, err := w.GetOpenFolder(ctx); err == nil && open.Path != "" {
			if info, statErr := os.Stat(open.Path); statErr == nil && info.IsDir() {
				active = &model.MCPFolderSummary{
					ProjectID: open.Workspace.ID,
					Name:      open.Workspace.Name,
					Path:      open.Path,
					Active:    true,
				}
			}
		}
	}
	return active, folders, nil
}

func disabledPluginIDs(p *plugins.Manager) []string {
	if p == nil {
		return nil
	}
	list, err := p.List()
	if err != nil {
		return nil
	}
	var disabled []string
	for _, item := range list {
		if !item.Enabled {
			disabled = append(disabled, item.ID)
		}
	}
	slices.Sort(disabled)
	return disabled
}

func registerMCPContext(cat *toolCatalog, w *app.Workspace, p *plugins.Manager) {
	tool(cat, "workspace", "get_mcp_context", "Get the current Edzet MCP runtime mode, catalog mode, active folder, eligible open sidebar folders, targeting rules, and tool availability boundaries.", func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (mcpContextResult, error) {
		active, folders, err := FolderSummaries(ctx, w)
		if err != nil {
			return mcpContextResult{}, err
		}
		runtimeMode := cat.runtimeMode
		if runtimeMode == "" {
			runtimeMode = RuntimeHeadless
		}
		return mcpContextResult{
			Mode:           runtimeMode,
			CatalogMode:    string(catalogModeFromContext(ctx)),
			Ready:          active != nil,
			ActiveFolder:   active,
			OpenFolders:    folders,
			TargetingRules: mcpTargetingRules,
			Boundaries: mcpContextBoundaries{
				DesktopOnlyNote: mcpDesktopOnlyNote,
				RunScopedTools:  slices.Clone(runScopedToolNames),
				DisabledPlugins: disabledPluginIDs(p),
			},
		}, nil
	})
}

func runScopedExternalError(name string) *sdk.CallToolResult {
	if name == "edzet_read_attachment" {
		return toolErrorResult(domainError(&model.Error{
			Code:    model.ErrValidation,
			Message: "tool edzet_read_attachment is unavailable in external MCP sessions: attachments belong to an in-app Edzet chat turn",
		}).Error())
	}
	if name == capabilitiesToolName || name == delegateToolName || name == taskStatusToolName || name == taskCancelToolName {
		return reasonResult(model.ErrValidation, chat.ReasonNotEnabled,
			"tool "+name+" is unavailable in external MCP sessions: sub-agent delegation belongs to an in-app Edzet chat turn")
	}
	return nil
}
