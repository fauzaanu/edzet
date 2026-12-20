package mcp

import (
	"context"
	"errors"
	"fmt"

	"edzet/internal/app"
	"edzet/internal/dhivehi"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func RunStdio(ctx context.Context, dir string, transport sdk.Transport) error {
	return RunStdioWithMode(ctx, dir, ModeSearch, transport)
}

func RunStdioWithMode(ctx context.Context, dir string, mode CatalogMode, transport sdk.Transport) error {
	if mode == "" {
		mode = ModeSearch
	}
	lease, err := app.AcquireOwner(dir)
	if errors.Is(err, model.ErrBusy) {
		owner, readErr := app.ReadOwner(dir)
		if readErr != nil || owner.URL == "" {
			return fmt.Errorf("Edzet workspace is busy and the desktop MCP owner is unavailable; wait a moment and retry or restart Edzet: %w", err)
		}
		proxy, closeProxy, err := ownerProxy(ctx, dir, owner, mode)
		if err != nil {
			return err
		}
		defer closeProxy()
		return runProtocol(ctx, proxy, transport)
	}
	if err != nil {
		return errors.New("could not acquire Edzet workspace")
	}
	defer lease.Close()
	db, err := store.Open(ctx, dir)
	if err != nil {
		return errors.New("could not open Edzet workspace")
	}
	defer db.Close()
	workspace := app.NewWorkspace(db, nil)
	if err := workspace.InitVault(ctx); err != nil {
		return errors.New("could not open Edzet folder")
	}
	watchCtx, stopWatching := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		workspace.WatchVault(watchCtx)
	}()
	defer func() {
		stopWatching()
		<-done
	}()
	skillsManager := skills.NewManager(dir, workspace.OpenVaultPath, nil)
	pluginManager := plugins.NewManager(dir, nil)
	WirePlugins(workspace, pluginManager, skillsManager)
	dhivehiMgr, dhivehiErr := dhivehi.NewManager(dir, nil)
	if dhivehiErr == nil {
		defer dhivehiMgr.Close()
	}
	return runProtocol(ctx, newServerWithDhivehi(workspace, app.NewExports(workspace, dir), pluginManager, skillsManager, dhivehiMgr, mode), transport)
}

// WirePlugins connects a workspace, its plugin registry and its skills, the
// same way for the desktop app and for standalone stdio MCP: HTML Design and
// plugin skills follow their plugin's enabled state, the registry follows the
// open vault (vault plugins, overrides and vault settings), and plugin
// template packs and document kinds reach the workspace.
func WirePlugins(workspace *app.Workspace, pluginManager *plugins.Manager, skillsManager *skills.Manager) {
	workspace.SetHTMLDesign(pluginManager.HTMLDesignEnabled)
	workspace.SetOnVaultChange(pluginManager.SetActiveVault)
	workspace.SetPluginPacks(pluginManager.PluginTemplates)
	workspace.SetPluginDocumentKinds(pluginManager.ListDocumentKinds)
	workspace.SetPluginFileFormats(pluginManager.VaultFormats)
	if openVault := workspace.OpenVaultPath(); openVault != "" {
		pluginManager.SetActiveVault(openVault)
	}
	skillsManager.SetOwnerEnabled(pluginManager.IsEnabled)
	skillsManager.SetPluginSkills(pluginManager.PluginSkills)
}

func runProtocol(ctx context.Context, server *sdk.Server, transport sdk.Transport) error {
	if err := server.Run(ctx, transport); err != nil && ctx.Err() == nil {
		return errors.New("Edzet stdio MCP session ended with a transport error")
	}
	return nil
}
