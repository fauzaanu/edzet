package main

import (
	"fmt"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return runDesktop()
	}
	if args[0] == "mcp" {
		return fmt.Errorf("dives mcp: transport is unavailable in this build")
	}
	return fmt.Errorf("unknown command %q", args[0])
}
