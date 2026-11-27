//go:build !darwin || !cgo

package main

import "errors"

func runDesktop() error { return errors.New("FuseDocs desktop requires macOS with CGO enabled") }
