package mcp

import (
	"context"
	"errors"

	"dives/internal/app"
	"dives/internal/model"
	"dives/internal/store"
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
		return errors.New("could not acquire Dives workspace")
	}
	defer lease.Close()
	db, err := store.Open(ctx, dir)
	if err != nil {
		return errors.New("could not open Dives workspace")
	}
	defer db.Close()
	workspace := app.NewWorkspace(db, nil)
	return runProtocol(ctx, NewServer(workspace, app.NewExports(workspace, dir)), transport)
}

func runProtocol(ctx context.Context, server *sdk.Server, transport sdk.Transport) error {
	if err := server.Run(ctx, transport); err != nil && ctx.Err() == nil {
		return errors.New("Dives stdio MCP session ended with a transport error")
	}
	return nil
}
