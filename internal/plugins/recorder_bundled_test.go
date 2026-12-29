package plugins

import (
	"path/filepath"
	"testing"

	"edzet/internal/model"
)

func TestRecorderPluginIsInternalDisabledByDefaultAndToggles(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if (*Manager)(nil).RecorderEnabled() {
		t.Fatal("a nil manager must keep Recorder off by default")
	}

	manager := NewManager(dir, nil)
	plugin, err := manager.Get(Recorder)
	if err != nil {
		t.Fatalf("get recorder: %v", err)
	}
	if plugin.Source != SourceBundled {
		t.Fatalf("expected bundled source, got %q", plugin.Source)
	}
	if !plugin.Internal {
		t.Fatal("expected bundled recorder plugin to have Internal=true")
	}
	if plugin.Enabled {
		t.Fatal("expected recorder plugin to start disabled by default")
	}
	if manager.RecorderEnabled() {
		t.Fatal("expected RecorderEnabled() == false by default")
	}

	// Enable and verify persistence across restart.
	if _, err := manager.SetEnabled(Recorder, true); err != nil {
		t.Fatalf("enable recorder: %v", err)
	}
	if !manager.RecorderEnabled() {
		t.Fatal("expected RecorderEnabled() == true after enabling")
	}
	if !NewManager(dir, nil).RecorderEnabled() {
		t.Fatal("expected enabled recorder to persist after restart")
	}

	// Disable and verify persistence across restart.
	if _, err := manager.SetEnabled(Recorder, false); err != nil {
		t.Fatalf("disable recorder: %v", err)
	}
	if manager.RecorderEnabled() {
		t.Fatal("expected RecorderEnabled() == false after disabling")
	}
	if NewManager(dir, nil).RecorderEnabled() {
		t.Fatal("expected disabled recorder to stay off after restart")
	}

	// Bundled plugins cannot be removed.
	wantCode(t, manager.Remove(Recorder), model.ErrValidation)

	// Non-bundled plugins cannot spoof internal: true.
	spoofDir := writePlugin(t, `{"id":"spoof-internal","name":"Spoof Internal","version":"1.0.0","internal":true}`, nil)
	if _, err := manager.AddLocal(spoofDir); err != nil {
		t.Fatalf("add local spoof plugin: %v", err)
	}
	listed, err := manager.List()
	if err != nil {
		t.Fatalf("list plugins: %v", err)
	}
	foundSpoof := false
	for _, p := range listed {
		if p.ID == "spoof-internal" {
			foundSpoof = true
			if p.Internal {
				t.Fatal("non-bundled plugin must not be marked Internal=true")
			}
		}
	}
	if !foundSpoof {
		t.Fatal("spoof-internal plugin missing from List()")
	}
}
