package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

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

// headlessRequested is set by --headless or EDZET_NO_SHELL=1 when running
// edzet-core without attaching an Electron shell window.
var headlessRequested bool

// desktopLaunch reports whether the arguments start the desktop app: none, or
// only desktop flags (--safe-mode, --headless).
func desktopLaunch(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "--safe-mode", "--headless":
		default:
			return false
		}
	}
	return true
}

func run(args []string) error {
	if desktopLaunch(args) {
		safeModeRequested = false
		headlessRequested = os.Getenv("EDZET_NO_SHELL") == "1"
		for _, arg := range args {
			switch arg {
			case "--safe-mode":
				safeModeRequested = true
			case "--headless":
				headlessRequested = true
			}
		}
		return runDesktop()
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Println("Edzet " + version.Version)
		return nil
	}
	if args[0] == "mcp" {
		if len(args) > 1 && args[1] == "check" {
			dir, err := store.DefaultDirectory()
			if err != nil {
				return fmt.Errorf("could not resolve Edzet data directory")
			}
			exe, _ := os.Executable()
			if resolved, err := filepath.EvalSymlinks(exe); err == nil {
				exe = resolved
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			return runMCPCheck(ctx, dir, exe, args[2:], os.Stdout)
		}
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

func runMCPCheck(ctx context.Context, dir, executablePath string, args []string, out io.Writer) error {
	mode := mcp.ModeSearch
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "--full":
			mode = mcp.ModeFull
		case "--json":
			asJSON = true
		default:
			return fmt.Errorf("unknown mcp check flag %q", arg)
		}
	}
	result := mcp.CheckConnection(ctx, dir, executablePath, mode)
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(out, "Status: %s\n", result.Status)
		if result.Mode != "" {
			fmt.Fprintf(out, "Mode: %s (%s catalog)\n", result.Mode, result.CatalogMode)
		}
		if result.Connected {
			fmt.Fprintf(out, "Tools: %d listed (%d total)\n", result.ToolCount, result.TotalTools)
		}
		if result.ActiveFolder != nil {
			fmt.Fprintf(out, "Active folder: %s (%s)\n", result.ActiveFolder.Name, result.ActiveFolder.Path)
		} else {
			fmt.Fprintln(out, "Active folder: none")
		}
		if result.ExecutablePath != "" {
			fmt.Fprintf(out, "Executable: %s\n", result.ExecutablePath)
		}
		fmt.Fprintf(out, "Message: %s\n", result.Message)
		if result.Guidance != "" {
			fmt.Fprintf(out, "Guidance: %s\n", result.Guidance)
		}
	}
	if !result.OK {
		return errors.New(result.Message)
	}
	return nil
}
