package mcp

import (
	"context"
	"errors"

	"fusedocs/internal/app"
	"fusedocs/internal/model"
	"fusedocs/internal/plugins"
	"fusedocs/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func RunStdio(ctx context.Context, dir string, transport sdk.Transport) error {
	lease, err := app.AcquireOwner(dir)
	if errors.Is(err, model.ErrBusy) {
		owner, readErr := app.ReadOwner(dir)
		if readErr != nil || owner.URL == "" {
			return err
		}
		proxy, closeProxy, err := ownerProxy(ctx, owner)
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
	return runProtocol(ctx, NewServer(workspace, app.NewExports(workspace, dir), plugins.NewManager(dir, nil)), transport)
}

func runProtocol(ctx context.Context, server *sdk.Server, transport sdk.Transport) error {
	if err := server.Run(ctx, transport); err != nil && ctx.Err() == nil {
		return errors.New("FuseDocs stdio MCP session ended with a transport error")
	}
	return nil
}
