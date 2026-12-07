package mcp

import (
	"context"
	"errors"

	"fusedocs/internal/app"
	"fusedocs/internal/model"
	"fusedocs/internal/plugins"
	"fusedocs/internal/skills"
	"fusedocs/internal/store"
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
			return err
		}
		proxy, closeProxy, err := ownerProxy(ctx, owner, mode)
		if err != nil {
			return err
		}
		defer closeProxy()
		return runProtocol(ctx, proxy, transport)
	}
	if err != nil {
		return errors.New("could not acquire FuseDocs workspace")
	}
	defer lease.Close()
	db, err := store.Open(ctx, dir)
	if err != nil {
		return errors.New("could not open FuseDocs workspace")
	}
	defer db.Close()
	workspace := app.NewWorkspace(db, nil)
	if err := workspace.InitVault(ctx); err != nil {
		return errors.New("could not open FuseDocs folder")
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
	workspace.SetHTMLDesign(pluginManager.HTMLDesignEnabled)
	skillsManager.SetHidden(func(name string) bool {
		return name == plugins.HTMLDesignSkill && !pluginManager.HTMLDesignEnabled()
	})
	return runProtocol(ctx, NewServerWithMode(workspace, app.NewExports(workspace, dir), pluginManager, skillsManager, mode), transport)
}

func runProtocol(ctx context.Context, server *sdk.Server, transport sdk.Transport) error {
	if err := server.Run(ctx, transport); err != nil && ctx.Err() == nil {
		return errors.New("FuseDocs stdio MCP session ended with a transport error")
	}
	return nil
}
