package ai

import (
	"context"
	"strings"
	"sync"
)

// HarnessDriver is the pluggable interface for an AI provider harness.
// Built-in harnesses (codex, claude, antigravity, openrouter), plugin
// providers and custom harnesses register against a HarnessRegistry.
type HarnessDriver interface {
	ID() string
	Label() string
	Available(ctx context.Context) bool
	ListModels(ctx context.Context) ([]Model, error)
	Run(ctx context.Context, req Request, emit func(Event)) error
}

// ImageHarnessDriver is an optional interface implemented by harnesses that
// support one-shot inline image generation.
type ImageHarnessDriver interface {
	RunImage(ctx context.Context, req Request, emit func(Event)) error
}

// UsageHarnessDriver is an optional interface implemented by harnesses that
// report quota/rate-limit snapshots.
type UsageHarnessDriver interface {
	Usage(ctx context.Context) (HarnessUsage, error)
}

// HarnessRegistry is a thread-safe registry of AI harness drivers.
type HarnessRegistry struct {
	mu      sync.RWMutex
	order   []string
	drivers map[string]HarnessDriver
}

// NewHarnessRegistry returns an empty harness registry.
func NewHarnessRegistry() *HarnessRegistry {
	return &HarnessRegistry{
		drivers: make(map[string]HarnessDriver),
	}
}

// Register adds or replaces a harness driver by its ID.
func (r *HarnessRegistry) Register(d HarnessDriver) {
	if d == nil || strings.TrimSpace(d.ID()) == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id := d.ID()
	if _, exists := r.drivers[id]; !exists {
		r.order = append(r.order, id)
	}
	r.drivers[id] = d
}

// Unregister removes a harness driver by ID.
func (r *HarnessRegistry) Unregister(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.drivers[id]; !exists {
		return
	}
	delete(r.drivers, id)
	filtered := r.order[:0]
	for _, item := range r.order {
		if item != id {
			filtered = append(filtered, item)
		}
	}
	r.order = filtered
}

// Get looks up a harness driver by ID.
func (r *HarnessRegistry) Get(id string) (HarnessDriver, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.drivers[id]
	return d, ok
}

// List returns all registered harness drivers in registration order.
func (r *HarnessRegistry) List() []HarnessDriver {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]HarnessDriver, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.drivers[id])
	}
	return out
}

// IDs returns all registered harness IDs in registration order.
func (r *HarnessRegistry) IDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.order...)
}

type builtinDriver struct {
	id    string
	label string
	r     *Runner
}

func (b builtinDriver) ID() string    { return b.id }
func (b builtinDriver) Label() string { return b.label }

func (b builtinDriver) Available(_ context.Context) bool {
	if b.id == openRouterID {
		return b.r.HasOpenRouterKey()
	}
	_, err := executable(b.id)
	return err == nil
}

func (b builtinDriver) ListModels(ctx context.Context) ([]Model, error) {
	if b.id == openRouterID {
		return b.r.openRouter.listModels(ctx), nil
	}
	return listModels(ctx, b.id, b.r.dir), nil
}

func (b builtinDriver) Run(ctx context.Context, req Request, emit func(Event)) error {
	if b.id == openRouterID {
		if failure := b.r.openRouter.execute(ctx, req, b.r.openRouter.key(), Access{}, emit); failure != "" {
			return &driverError{msg: failure}
		}
		return nil
	}
	path, err := executable(b.id)
	if err != nil {
		return err
	}
	if failure := b.r.execute(ctx, path, "", req); failure != "" {
		return &driverError{msg: failure}
	}
	return nil
}

type driverError struct{ msg string }

func (e *driverError) Error() string { return e.msg }

func isBuiltinHarness(id string) bool {
	if id == openRouterID {
		return true
	}
	_, ok := executables[id]
	return ok
}

func registerBuiltinHarnesses(reg *HarnessRegistry, r *Runner) {
	reg.Register(builtinDriver{id: "codex", label: "Codex", r: r})
	reg.Register(builtinDriver{id: "claude", label: "Claude Code", r: r})
	reg.Register(builtinDriver{id: "antigravity", label: "Antigravity", r: r})
	reg.Register(builtinDriver{id: openRouterID, label: "OpenRouter", r: r})
}
