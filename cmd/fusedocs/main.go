package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"fusedocs/internal/mcp"
	"fusedocs/internal/store"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if len(os.Args) == 1 {
			reportStartupError(err)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return runDesktop()
	}
	if args[0] == "mcp" {
		mode := mcp.ModeSearch
		for _, arg := range args[1:] {
			switch arg {
			case "--full":
				mode = mcp.ModeFull
			default:
				return fmt.Errorf("unknown mcp flag %q", arg)
			}
		}
		dir, err := store.DefaultDirectory()
		if err != nil {
			return fmt.Errorf("could not resolve FuseDocs data directory")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return mcp.RunStdioWithMode(ctx, dir, mode, &sdk.StdioTransport{})
	}
	return fmt.Errorf("unknown command %q", args[0])
}
