package remote

import (
	"cmp"
	"context"
	"strconv"
	"time"

	"edzet/internal/ai"
	"edzet/internal/chat"
)

// A grant keeps at most one immutable result per paged harness under access.mu.
// Provider discovery can run a CLI or refresh a plugin's network catalog. Do
// that once per listing, outside the lock, so changing order cannot skip rows.
type chatCatalog map[string]chatSnapshot

type chatSnapshot struct {
	id     string
	models []chatModel
}

// Even at six JSON bytes per label byte these pages fit the 1 MiB reply.
const chatModelPageSize = 128

type chatProvider struct {
	DefaultProvider bool   `json:"defaultProvider,omitempty"`
	ID              string `json:"id"`
	Label           string `json:"label"`
	Source          string `json:"source"`
	Available       bool   `json:"available"`
	Reason          string `json:"reason,omitempty"`
	QuotaLeft       *int   `json:"quotaLeft,omitempty"`
}

// Match bindingQuota in the desktop picker. A group's tightest active
// window limits it, and a writer can still choose the least limited group.
func chatQuota(windows []ai.QuotaWindow) *int {
	groups := map[string]int{}
	for _, w := range windows {
		if w.Paused {
			continue
		}
		if prev, ok := groups[w.Group]; !ok || w.LeftPercent < prev {
			groups[w.Group] = w.LeftPercent
		}
	}
	var best *int
	for _, left := range groups {
		if best == nil || left > *best {
			percent := max(0, min(100, left))
			best = &percent
		}
	}
	return best
}

const chatProvidersTTL = 15 * time.Second

type cachedProviders struct {
	project string
	at      time.Time
	items   []chatProvider
}

func (a *access) invalidateProviders() {
	a.mu.Lock()
	a.providersCache = nil
	a.mu.Unlock()
}

func (a *access) chatProviders(ctx context.Context, project string) []chatProvider {
	a.mu.Lock()
	if c := a.providersCache; c != nil && c.project == project && time.Since(c.at) < chatProvidersTTL {
		out := append([]chatProvider(nil), c.items...)
		a.mu.Unlock()
		return out
	}
	a.mu.Unlock()

	providers := []chatProvider{}
	redact := ai.TextRedactor()
	quota := map[string]*int{}
	if reporter, ok := a.ai.(interface {
		GetUsage(context.Context) ([]ai.HarnessUsage, error)
	}); ok {
		// The runner shares and caches the probes. Slow quota hints can arrive
		// with the next thread refresh without blocking chat history indefinitely.
		probe, cancel := context.WithTimeout(ctx, time.Second)
		usage, err := reporter.GetUsage(probe)
		cancel()
		if err == nil {
			for _, report := range usage {
				if report.Available {
					id := report.Harness
					if id == "agy" {
						id = "antigravity"
					}
					quota[id] = chatQuota(report.Quota)
				}
			}
		}
	}
	for _, h := range a.ai.ListHarnesses() {
		if !chat.ValidHarness(h.ID) {
			continue
		}
		p := chatProvider{ID: h.ID, Label: phoneText(redact(cmp.Or(h.Name, h.Label, h.ID)), 400), Source: cmp.Or(h.Source, "builtin"), Available: h.Available}
		if h.Available {
			p.QuotaLeft = quota[h.ID]
		} else if h.Source == "plugin" {
			// Never send provider diagnostics, account details or setup URLs.
			p.Reason = "Set up on desktop"
		} else {
			p.Reason = "Not installed"
		}
		providers = append(providers, p)
	}
	a.preferences.providers(ctx, project, providers)

	a.mu.Lock()
	if a.enabled.Load() {
		a.providersCache = &cachedProviders{
			project: project,
			at:      time.Now(),
			items:   append([]chatProvider(nil), providers...),
		}
	}
	a.mu.Unlock()
	return providers
}

func (a *access) chatSettings(ctx context.Context, q command, answer map[string]any) bool {
	if !chat.ValidHarness(q.Harness) {
		return false
	}
	h, ok := a.chatHarness(q.Harness)
	if !ok || ctx.Err() != nil {
		return false
	}
	var models []chatModel
	var id string
	start := 0
	if q.Cursor == "" {
		models = a.chatModels(ctx, h, "")
		a.preferences.models(ctx, q.ProjectID, h.ID, models)
		a.mu.Lock()
		if ctx.Err() != nil || !a.enabled.Load() {
			a.mu.Unlock()
			return false
		}
		if len(models) > chatModelPageSize {
			if a.catalog == nil {
				a.catalog = make(chatCatalog)
			}
			id = ai.NewToken()
			a.catalog[h.ID] = chatSnapshot{id, models}
		} else {
			delete(a.catalog, h.ID)
		}
		a.mu.Unlock()
	} else {
		parts, err := chat.DecodeCursor(q.Cursor, 2)
		if err != nil {
			return false
		}
		a.mu.Lock()
		snapshot, found := a.catalog[h.ID]
		a.mu.Unlock()
		if !found || parts[0] != snapshot.id {
			return false
		}
		id, models = snapshot.id, snapshot.models
		start, err = strconv.Atoi(parts[1])
		if err != nil || start <= 0 || start >= len(models) || start%chatModelPageSize != 0 {
			return false
		}
	}
	end := min(start+chatModelPageSize, len(models))
	cursor := ""
	if end < len(models) {
		cursor = chat.EncodeCursor(id, strconv.Itoa(end))
	}
	answer["harness"], answer["models"], answer["cursor"] = h.ID, models[start:end], cursor
	return true
}
