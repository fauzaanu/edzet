//go:build darwin && cgo

package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestConfigureWindowEnablesFullscreen(t *testing.T) {
	var options application.WebviewWindowOptions
	configureWindow(&options)
	if !options.Mac.WebviewPreferences.FullscreenEnabled.IsSet() || !options.Mac.WebviewPreferences.FullscreenEnabled.Get() {
		t.Fatalf("expected FullscreenEnabled to be set true, got isSet=%v value=%v",
			options.Mac.WebviewPreferences.FullscreenEnabled.IsSet(),
			options.Mac.WebviewPreferences.FullscreenEnabled.Get())
	}
}
