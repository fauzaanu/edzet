package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCrashGuardEntersSafeModeAfterTwoUnhealthyBoots(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	saved := func() startupGuard {
		t.Helper()
		var state startupGuard
		data, err := os.ReadFile(filepath.Join(dir, startupGuardName))
		if err != nil || json.Unmarshal(data, &state) != nil {
			t.Fatalf("startup-guard.json: %v", err)
		}
		return state
	}
	// Each boot is a new process, so each gets a new guard.
	boot := func(requested bool) bool {
		t.Helper()
		safe, err := NewCrashGuard(dir).Begin(requested)
		if err != nil {
			t.Fatal(err)
		}
		return safe
	}

	if boot(false) || saved().ConsecutiveUnhealthyBoots != 1 || saved().BootStartedAt == "" {
		t.Fatalf("first boot: %+v", saved())
	}
	// A healthy boot resets the count, so one crash now and then never adds up.
	if err := NewCrashGuard(dir).MarkHealthy(); err != nil || saved().ConsecutiveUnhealthyBoots != 0 {
		t.Fatalf("healthy boot: %+v, %v", saved(), err)
	}
	if boot(false) || boot(false) {
		t.Fatal("Safe Mode started before two unhealthy boots")
	}
	if !boot(false) || saved().ConsecutiveUnhealthyBoots != 2 {
		t.Fatalf("the third boot after two unhealthy ones must be safe: %+v", saved())
	}
	// It stays in Safe Mode until a boot reports healthy.
	if !boot(false) {
		t.Fatal("Safe Mode ended without a healthy boot")
	}
	if err := NewCrashGuard(dir).MarkHealthy(); err != nil {
		t.Fatal(err)
	}
	if boot(false) || saved().ConsecutiveUnhealthyBoots != 1 {
		t.Fatalf("boot after a healthy Safe Mode session: %+v", saved())
	}
}

func TestCrashGuardSafeModeOnRequest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	guard := NewCrashGuard(dir)
	if safe, err := guard.Begin(true); err != nil || !safe {
		t.Fatalf("--safe-mode: %v, %v", safe, err)
	}
	if err := guard.MarkHealthy(); err != nil {
		t.Fatal(err)
	}
	// The one-shot request covers exactly the next boot.
	if err := guard.RequestSafeModeNextBoot(); err != nil {
		t.Fatal(err)
	}
	if safe, err := NewCrashGuard(dir).Begin(false); err != nil || !safe {
		t.Fatalf("requested Safe Mode boot: %v, %v", safe, err)
	}
	if safe, err := NewCrashGuard(dir).Begin(false); err != nil || safe {
		t.Fatalf("the request repeated: %v, %v", safe, err)
	}

	// A damaged file counts as a clean state and never blocks startup.
	if err := os.WriteFile(filepath.Join(dir, startupGuardName), []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if safe, err := NewCrashGuard(dir).Begin(false); err != nil || safe {
		t.Fatalf("damaged guard file: %v, %v", safe, err)
	}
}
