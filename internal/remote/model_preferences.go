package remote

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"slices"
	"time"
)

// Only indices into this request's filtered discovery result come back from
// the picker. Never accept a model ID, label or provider name from preferences.
type ModelPreferenceReader func(ctx context.Context, project, harness string, ids []string) pickerHints

type pickerHints struct {
	DefaultProvider *int           `json:"defaultProvider"`
	Saved           *int           `json:"saved"`
	Pinned          []int          `json:"pinned"`
	Picks           map[string]int `json:"picks"`
	Efforts         map[int]string `json:"efforts"`
}

func ModelPreferenceEvents(on func(func(any)) func(), emit func(string, ...any) bool) ModelPreferenceReader {
	readBatch := func(ctx context.Context, project, harness string, ids []string) *pickerHints {
		id := rand.Text()
		result := make(chan string, 1)
		off := on(func(data any) {
			ack, ok := data.(map[string]any)
			if !ok || ack["requestId"] != id || ack["projectId"] != project || ack["harness"] != harness {
				return
			}
			raw, ok := ack["hints"].(string)
			if !ok || len(raw) > 96<<10 {
				return
			}
			select {
			case result <- raw:
			default:
			}
		})
		defer off()
		if emit("remote:modelPreferences", map[string]any{"requestId": id, "projectId": project, "harness": harness, "ids": ids}) {
			return nil
		}
		select {
		case <-ctx.Done():
		case raw := <-result:
			var hints *pickerHints
			if json.Unmarshal([]byte(raw), &hints) == nil {
				return hints
			}
		}
		return nil
	}

	// Keep the desktop event and reply bounds per batch, but share one
	// deadline and publish only after every batch has answered.
	return func(ctx context.Context, project, harness string, ids []string) pickerHints {
		if project == "" || len(ids) == 0 {
			return pickerHints{}
		}
		ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		all := pickerHints{Picks: make(map[string]int), Efforts: make(map[int]string)}
		offset := 0
		for batch := range slices.Chunk(ids, 4096) {
			if ctx.Err() != nil {
				return pickerHints{}
			}
			hints := readBatch(ctx, project, harness, batch)
			if hints == nil || ctx.Err() != nil {
				return pickerHints{}
			}
			all.merge(hints, offset, len(batch))
			offset += len(batch)
		}
		return all
	}
}

// Validate before rebasing so a local -1 (indexOf miss) or oversized
// index cannot select a neighbour. Keep the first match like indexOf.
func (all *pickerHints) merge(batch *pickerHints, offset, size int) {
	valid := func(i int) bool { return i >= 0 && i < size }
	if i := batch.DefaultProvider; all.DefaultProvider == nil && i != nil && valid(*i) {
		all.DefaultProvider = new(offset + *i)
	}
	if i := batch.Saved; all.Saved == nil && i != nil && valid(*i) {
		all.Saved = new(offset + *i)
	}
	for _, i := range batch.Pinned {
		if valid(i) {
			all.Pinned = append(all.Pinned, offset+i)
		}
	}
	for name, i := range batch.Picks {
		if _, found := all.Picks[name]; !found && valid(i) {
			all.Picks[name] = offset + i
		}
	}
	for i, effort := range batch.Efforts {
		if valid(i) {
			all.Efforts[offset+i] = effort
		}
	}
}

func (read ModelPreferenceReader) providers(ctx context.Context, project string, providers []chatProvider) {
	if read == nil {
		return
	}
	ids := make([]string, len(providers))
	for i, p := range providers {
		if p.Available {
			ids[i] = p.ID
		}
	}
	index := read(ctx, project, "", ids).DefaultProvider
	if index != nil && *index >= 0 && *index < len(ids) && ids[*index] != "" {
		providers[*index].DefaultProvider = true
	}
}

func (read ModelPreferenceReader) models(ctx context.Context, project, harness string, models []chatModel) {
	if read == nil {
		return
	}
	ids := make([]string, len(models))
	for i, m := range models {
		ids[i] = m.ID
	}
	hints := read(ctx, project, harness, ids)
	for _, i := range hints.Pinned {
		if i >= 0 && i < len(models) {
			models[i].Pinned = true
		}
	}
	for _, pick := range []string{"best", "cheapest", "quota"} {
		if i, ok := hints.Picks[pick]; ok && i >= 0 && i < len(models) {
			models[i].Picks = append(models[i].Picks, pick)
		}
	}
	for i := range models {
		m := &models[i]
		m.Saved = hints.Saved != nil && *hints.Saved == i
		if effort := hints.Efforts[i]; m.Variant == "" && slices.Contains(m.Efforts, effort) {
			m.SavedEffort = effort
		}
	}
}
