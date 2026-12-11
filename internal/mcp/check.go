package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	"edzet/internal/version"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// IsPackagedExecutable reports whether executablePath looks like a packaged
// Edzet binary rather than a temporary `go run` / `go test` build.
func IsPackagedExecutable(executablePath string) bool {
	if executablePath == "" {
		return false
	}
	slashed := filepath.ToSlash(executablePath)
	if strings.Contains(slashed, "/go-build") || strings.HasSuffix(slashed, ".test") {
		return false
	}
	switch runtime.GOOS {
	case "darwin":
		return strings.Contains(slashed, ".app/Contents/MacOS/")
	case "windows":
		return strings.HasSuffix(strings.ToLower(slashed), ".exe")
	default:
		return true
	}
}

// ValidateExecutable verifies that executablePath points to an existing,
// runnable regular file.
func ValidateExecutable(executablePath string) error {
	if strings.TrimSpace(executablePath) == "" {
		return errors.New("Edzet executable path is empty")
	}
	info, err := os.Stat(executablePath)
	if err != nil {
		return errors.New("Edzet executable was not found at the configured path")
	}
	if !info.Mode().IsRegular() {
		return errors.New("Edzet executable path is not a regular file")
	}
	if runtime.GOOS != "windows" && info.Mode()&0111 == 0 {
		return errors.New("Edzet executable does not have execute permission")
	}
	return nil
}

// CheckConnection verifies MCP connectivity against dir without competing with
// a running desktop owner. If desktop is running, it proxies to the desktop
// owner; otherwise it opens a temporary headless lease and closes it cleanly.
func CheckConnection(ctx context.Context, dir string, executablePath string, mode CatalogMode) model.MCPCheckResult {
	if mode == "" {
		mode = ModeSearch
	}
	res := model.MCPCheckResult{
		CatalogMode:    string(mode),
		ExecutablePath: executablePath,
		Packaged:       IsPackagedExecutable(executablePath),
		OpenFolders:    []model.MCPFolderSummary{},
	}
	if err := ValidateExecutable(executablePath); err != nil {
		res.Status = "executable_unavailable"
		res.Message = err.Error()
		res.Guidance = "Install or launch the packaged Edzet app and point your MCP client to its executable path."
		return res
	}
	lease, err := app.AcquireOwner(dir)
	if errors.Is(err, model.ErrBusy) {
		owner, readErr := app.ReadOwner(dir)
		if readErr != nil || owner.URL == "" {
			res.Status = "owner_unavailable"
			res.Message = "Edzet workspace is busy and the desktop MCP owner is unavailable."
			res.Guidance = "Wait a moment and retry, or restart Edzet desktop."
			return res
		}
		proxy, closeProxy, err := ownerProxy(ctx, dir, owner, mode)
		if err != nil {
			res.Status = "owner_unavailable"
			res.Message = "Could not connect to the running Edzet desktop MCP owner."
			res.Guidance = "Restart Edzet desktop and retry the connection check."
			return res
		}
		defer closeProxy()
		return probeServer(ctx, proxy, res)
	}
	if err != nil {
		res.Status = "error"
		res.Message = "Could not acquire Edzet workspace."
		res.Guidance = "Ensure Edzet's data directory is accessible and retry."
		return res
	}
	defer lease.Close()

	db, err := store.Open(ctx, dir)
	if err != nil {
		res.Status = "error"
		res.Message = "Could not open Edzet workspace database."
		res.Guidance = "Ensure Edzet's data directory is readable and writable, then retry."
		return res
	}
	defer db.Close()

	workspace := app.NewWorkspace(db, nil)
	_ = workspace.InitVault(ctx)
	skillsManager := skills.NewManager(dir, workspace.OpenVaultPath, nil)
	pluginManager := plugins.NewManager(dir, nil)
	WirePlugins(workspace, pluginManager, skillsManager)

	server := NewServerWithMode(workspace, app.NewExports(workspace, dir), pluginManager, skillsManager, mode)
	return probeServer(ctx, server, res)
}

// CheckExecutableConnection spawns executablePath `mcp [--full]` over stdio
// and verifies real end-to-end MCP discovery and context reporting.
func CheckExecutableConnection(ctx context.Context, executablePath string, mode CatalogMode) model.MCPCheckResult {
	if mode == "" {
		mode = ModeSearch
	}
	res := model.MCPCheckResult{
		CatalogMode:    string(mode),
		ExecutablePath: executablePath,
		Packaged:       IsPackagedExecutable(executablePath),
		OpenFolders:    []model.MCPFolderSummary{},
	}
	if err := ValidateExecutable(executablePath); err != nil {
		res.Status = "executable_unavailable"
		res.Message = err.Error()
		res.Guidance = "Install or launch the packaged Edzet app and point your MCP client to its executable path."
		return res
	}
	args := []string{"mcp"}
	if mode == ModeFull {
		args = append(args, "--full")
	}
	cmd := exec.CommandContext(ctx, executablePath, args...)
	client := sdk.NewClient(&sdk.Implementation{Name: "edzet-mcp-check", Title: "Edzet MCP Check", Version: version.Version}, nil)
	session, err := client.Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		res.Status = "error"
		res.Message = "Could not connect to the Edzet MCP server via the executable."
		res.Guidance = "Ensure Edzet is installed properly and no stale process is blocking the workspace, then retry."
		return res
	}
	defer session.Close()
	return probeSession(ctx, session, res)
}

func probeServer(ctx context.Context, server *sdk.Server, res model.MCPCheckResult) model.MCPCheckResult {
	clientTransport, serverTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		res.Status = "error"
		res.Message = "Could not start in-memory MCP server session."
		res.Guidance = "Retry the connection check."
		return res
	}
	defer serverSession.Close()

	client := sdk.NewClient(&sdk.Implementation{Name: "edzet-mcp-check", Title: "Edzet MCP Check", Version: version.Version}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		res.Status = "error"
		res.Message = "Could not connect to Edzet MCP server."
		res.Guidance = "Retry the connection check."
		return res
	}
	defer session.Close()
	return probeSession(ctx, session, res)
}

func probeSession(ctx context.Context, session *sdk.ClientSession, res model.MCPCheckResult) model.MCPCheckResult {
	toolCount := 0
	cursor := ""
	for {
		list, err := session.ListTools(ctx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			res.Status = "error"
			res.Message = "Connected to Edzet MCP, but failed to list tools."
			res.Guidance = "Restart Edzet and retry the connection check."
			return res
		}
		toolCount += len(list.Tools)
		cursor = list.NextCursor
		if cursor == "" {
			break
		}
	}
	res.ToolCount = toolCount

	ctxRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_get_mcp_context",
		Arguments: map[string]any{},
	})
	if err != nil || ctxRes == nil || ctxRes.IsError {
		res.Status = "error"
		res.Message = "Connected to Edzet MCP, but edzet_get_mcp_context failed."
		res.Guidance = "Restart Edzet and retry the connection check."
		return res
	}
	var mcpCtx mcpContextResult
	if err := decodeCallToolJSON(ctxRes, &mcpCtx); err != nil {
		res.Status = "error"
		res.Message = "Connected to Edzet MCP, but could not parse workspace context."
		res.Guidance = "Ensure your Edzet binary is up to date and retry."
		return res
	}
	res.Mode = mcpCtx.Mode
	if mcpCtx.CatalogMode != "" {
		res.CatalogMode = mcpCtx.CatalogMode
	}
	res.ActiveFolder = mcpCtx.ActiveFolder
	if mcpCtx.OpenFolders != nil {
		res.OpenFolders = mcpCtx.OpenFolders
	}
	res.TotalTools = res.ToolCount
	if res.CatalogMode == string(ModeSearch) {
		searchRes, err := session.CallTool(ctx, &sdk.CallToolParams{
			Name:      searchToolName,
			Arguments: map[string]any{},
		})
		if err == nil && searchRes != nil && !searchRes.IsError {
			var dir searchToolsResult
			if decodeCallToolJSON(searchRes, &dir) == nil && dir.TotalTools > 0 {
				res.TotalTools = dir.TotalTools
			}
		}
	}

	res.Connected = true
	if res.ActiveFolder != nil {
		res.OK = true
		res.Status = "ready"
		res.Message = fmt.Sprintf("Connected in %s mode (%d listed, %d total tools). Active folder: %s.", res.Mode, res.ToolCount, res.TotalTools, res.ActiveFolder.Name)
		return res
	}
	res.OK = false
	res.Status = "no_folder"
	res.Message = fmt.Sprintf("Connected in %s mode (%d listed, %d total tools), but no folder is open.", res.Mode, res.ToolCount, res.TotalTools)
	res.Guidance = "Open a folder in Edzet so external AI clients have a workspace to read and write."
	return res
}

func decodeCallToolJSON(res *sdk.CallToolResult, out any) error {
	if res == nil {
		return errors.New("empty tool result")
	}
	if res.StructuredContent != nil {
		data, err := json.Marshal(res.StructuredContent)
		if err == nil {
			if err := json.Unmarshal(data, out); err == nil {
				return nil
			}
		}
	}
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok && tc.Text != "" {
			return json.Unmarshal([]byte(tc.Text), out)
		}
	}
	return errors.New("no JSON content in tool result")
}
