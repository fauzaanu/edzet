package plugins

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	startupGuardName = "startup-guard.json"
	// unhealthyBootLimit is how many boots in a row may end without
	// MarkHealthy before the next one starts in Safe Mode.
	unhealthyBootLimit = 2
)

// startupGuard is the content of <appData>/startup-guard.json.
type startupGuard struct {
	ConsecutiveUnhealthyBoots int    `json:"consecutiveUnhealthyBoots"`
	BootStartedAt             string `json:"bootStartedAt"`
	SafeModeNextBoot          bool   `json:"safeModeNextBoot"`
	LastCrashPluginID         string `json:"lastCrashPluginId"`
}

// CrashGuard counts desktop boots that never reported healthy, so a plugin
// that breaks startup cannot lock the user out of Edzet.
type CrashGuard struct {
	mu   sync.Mutex
	path string
	now  func() time.Time
}

func NewCrashGuard(dir string) *CrashGuard {
	return &CrashGuard{path: filepath.Join(dir, startupGuardName), now: time.Now}
}

// read returns the saved state. A missing or damaged file is a clean state.
func (g *CrashGuard) read() startupGuard {
	var state startupGuard
	data, err := os.ReadFile(g.path)
	if err != nil || json.Unmarshal(data, &state) != nil || state.ConsecutiveUnhealthyBoots < 0 {
		return startupGuard{}
	}
	return state
}

func (g *CrashGuard) write(state startupGuard) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(g.path), 0700); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(g.path), ".startup-guard-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.Write(append(data, '\n'))
	if err == nil {
		err = temporary.Sync()
	}
	if err = errors.Join(err, temporary.Close()); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), g.path)
}

// Begin records the start of a desktop boot and reports whether it must run
// in Safe Mode: on request, after a one-shot request from the last session, or
// after two boots in a row that never reported healthy.
func (g *CrashGuard) Begin(requested bool) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	state := g.read()
	safe := requested || state.SafeModeNextBoot || state.ConsecutiveUnhealthyBoots >= unhealthyBootLimit
	state.SafeModeNextBoot = false
	state.BootStartedAt = g.now().UTC().Format(timestampFormat)
	if !safe {
		state.ConsecutiveUnhealthyBoots++
	}
	return safe, g.write(state)
}

// MarkHealthy records that this boot loaded its plugins and stayed up.
func (g *CrashGuard) MarkHealthy() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	state := g.read()
	state.ConsecutiveUnhealthyBoots = 0
	state.LastCrashPluginID = ""
	return g.write(state)
}

// RequestSafeModeNextBoot makes the next boot start in Safe Mode once.
func (g *CrashGuard) RequestSafeModeNextBoot() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	state := g.read()
	state.SafeModeNextBoot = true
	return g.write(state)
}
