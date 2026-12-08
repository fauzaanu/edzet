package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"edzet/internal/mcp"
	"edzet/internal/store"
	"edzet/internal/version"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if desktopLaunch(os.Args[1:]) {
			reportStartupError(err)
		}
		os.Exit(1)
	}
}

// safeModeRequested is set by --safe-mode: the desktop app then starts with
// every plugin that is not built in paused.
var safeModeRequested bool

// desktopLaunch reports whether the arguments start the desktop app: none, or
// only --safe-mode.
func desktopLaunch(args []string) bool {
	return len(args) == 0 || (len(args) == 1 && args[0] == "--safe-mode")
}

func run(args []string) error {
	if desktopLaunch(args) {
		safeModeRequested = len(args) == 1
		return runDesktop()
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Println("Edzet " + version.Version)
		return nil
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
			return fmt.Errorf("could not resolve Edzet data directory")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return mcp.RunStdioWithMode(ctx, dir, mode, &sdk.StdioTransport{})
	}
	return fmt.Errorf("unknown command %q", args[0])
}
