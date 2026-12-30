package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"edzet/internal/ai"
)

func TestModelPreferencesDiscovery(t *testing.T) {
	s, runner, host, _ := paritySession(t)
	host.configured = true
	host.models = []ai.Model{
		{ID: "vendor/a", Efforts: []string{"high", "low"}},
		{ID: "vendor/b-low"}, {ID: "vendor/b-high"},
		{ID: "vendor/c", Efforts: []string{"low"}},
		{ID: "vendor/image", ImageOnly: true},
	}
	runner.SyncPluginProviders([]ai.ProviderInfo{parityProvider})
	calls := 0
	s.access.preferences = func(_ context.Context, project, harness string, ids []string) pickerHints {
		calls++
		if project != s.testProjectID() {
			t.Fatal("wrong project")
		}
		if harness == "" {
			index := slices.Index(ids, "openrouter")
			return pickerHints{DefaultProvider: &index}
		}
		if harness != "openrouter" || !slices.Equal(ids, []string{"", "vendor/a", "vendor/b-low", "vendor/b-high", "vendor/c"}) {
			t.Fatal("expected only discovered chat models")
		}
		saved := 3
		return pickerHints{Saved: &saved, Pinned: []int{-1, 2, 3, 99}, Efforts: map[int]string{1: "high", 3: "high", 4: "high"}, Picks: map[string]int{"quota": 3, "private": 1, "best": 99}}
	}
	providers := phoneCall(t, s, command{request: request{Op: "threads"}}, true).Providers
	if !slices.ContainsFunc(providers, func(p chatProvider) bool { return p.ID == "openrouter" && p.DefaultProvider }) {
		t.Fatal("missing default provider")
	}
	q := command{request: request{Op: "chatSettings", ProjectID: s.testProjectID()}, Harness: "openrouter"}
	data := s.Handle(t.Context(), encode(q))
	var page struct{ Models []chatModel }
	if json.Unmarshal(data, &page) != nil || len(page.Models) != 5 || bytes.Contains(data, []byte("private")) {
		t.Fatal("invalid catalog")
	}
	for i, m := range page.Models {
		if m.Saved != (i == 3) || m.Pinned != (i == 2 || i == 3) || m.SavedEffort != map[int]string{1: "high"}[i] || !slices.Equal(m.Picks, map[int][]string{3: {"quota"}}[i]) {
			t.Fatalf("bad hints at %d", i)
		}
	}
	q.ProjectID = "foreign"
	s.Handle(t.Context(), encode(q))
	s.access.revoke()
	phoneCall(t, s, q, false)
	if calls != 2 {
		t.Fatal("read preferences outside authorized discovery")
	}
}

func TestModelPreferenceEvents(t *testing.T) {
	t.Parallel()
	var receive func(any)
	off := false
	read := ModelPreferenceEvents(func(fn func(any)) func() { receive = fn; return func() { off = true } }, func(name string, args ...any) bool {
		if name != "remote:modelPreferences" {
			t.Fatal("wrong event")
		}
		req := args[0].(map[string]any)
		ack := map[string]any{"projectId": "other", "harness": "codex", "requestId": req["requestId"], "hints": `{"saved":0}`}
		receive(ack)
		ack["projectId"] = "project"
		ack["harness"] = "other"
		receive(ack)
		ack["harness"] = "codex"
		ack["hints"] = `{"saved":1}`
		receive(ack)
		return false
	})
	hints := read(t.Context(), "project", "codex", []string{"", "model"})
	if !off || hints.Saved == nil || *hints.Saved != 1 {
		t.Fatal("uncorrelated response or leaked handler")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if read(ctx, "project", "codex", []string{"model"}).Saved != nil {
		t.Fatal("cancelled request")
	}
}

func TestModelPreferenceBatches(t *testing.T) {
	t.Parallel()
	const count = 8193
	models := make([]chatModel, count)
	for i := 1; i < count; i++ {
		models[i] = chatModel{ID: "model-" + strconv.Itoa(i), Efforts: []string{"medium"}}
	}
	var receive func(any)
	var previous any
	offset := 0
	read := ModelPreferenceEvents(func(fn func(any)) func() {
		if receive != nil {
			t.Fatal("overlapping listeners")
		}
		receive = fn
		return func() { receive = nil }
	}, func(_ string, args ...any) bool {
		req := args[0].(map[string]any)
		ids := req["ids"].([]string)
		if len(ids) != min(4096, count-offset) {
			t.Fatal("wrong batch size")
		}
		for i, id := range ids {
			if id != models[offset+i].ID {
				t.Fatalf("wrong ID at %d", offset+i)
			}
		}
		ack := map[string]any{"requestId": previous, "projectId": "project", "harness": "codex", "hints": `{"saved":0}`}
		if previous != nil {
			receive(ack)
		}
		previous = req["requestId"]
		ack["requestId"] = previous
		ack["projectId"] = "other"
		receive(ack)
		ack["projectId"] = "project"
		switch offset {
		case 0:
			ack["hints"] = `{"saved":-1,"pinned":[4095,4097],"picks":{"best":0,"quota":4096},"efforts":{"4097":"medium"}}`
		case 4096:
			ack["hints"] = `{"saved":-1,"pinned":[0,4096],"picks":{"best":2,"cheapest":1,"quota":-1},"efforts":{"0":"medium","-1":"medium"}}`
		case 8192:
			ack["hints"] = `{"saved":0,"pinned":[-1,0],"picks":{"quota":0},"efforts":{"0":"medium"}}`
		}
		receive(ack)
		offset += len(ids)
		return false
	})
	read.models(t.Context(), "project", "codex", models)
	if offset != count || receive != nil {
		t.Fatal("incomplete read or listener leak")
	}
	picks := map[int][]string{0: {"best"}, 4097: {"cheapest"}, 8192: {"quota"}}
	for i, m := range models {
		pin := i == 4095 || i == 4096 || i == 8192
		if m.Saved != (i == 8192) || m.Pinned != pin || !slices.Equal(m.Picks, picks[i]) || m.SavedEffort != map[int]string{4096: "medium", 8192: "medium"}[i] {
			t.Fatalf("wrong preferences at %d", i)
		}
	}
}

func TestModelPreferenceProviderBatches(t *testing.T) {
	t.Parallel()
	providers := make([]chatProvider, 4097)
	providers[4096] = chatProvider{Available: true, ID: "codex"}
	var receive func(any)
	read := ModelPreferenceEvents(func(fn func(any)) func() { receive = fn; return func() {} }, func(_ string, args ...any) bool {
		req := args[0].(map[string]any)
		index := slices.Index(req["ids"].([]string), "codex")
		req["hints"] = `{"defaultProvider":` + strconv.Itoa(index) + `}`
		receive(req)
		return false
	})
	read.providers(t.Context(), "project", providers)
	for i, p := range providers {
		if p.DefaultProvider != (i == 4096) {
			t.Fatalf("wrong default at %d", i)
		}
	}
}

func TestModelPreferenceBatchFailureDiscardsAll(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{"cancel", "malformed", "null", "emit"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var receive func(any)
			calls := 0
			read := ModelPreferenceEvents(func(fn func(any)) func() { receive = fn; return func() { receive = nil } }, func(_ string, args ...any) bool {
				calls++
				req := args[0].(map[string]any)
				req["hints"] = `{"saved":0,"pinned":[1],"efforts":{"1":"medium"},"picks":{"quota":1}}`
				if calls == 2 {
					switch failure {
					case "cancel":
						cancel()
					case "emit":
						return true
					default:
						req["hints"] = failure
					}
				}
				receive(req)
				return false
			})
			h := read(ctx, "project", "codex", make([]string, 4097))
			if calls != 2 || receive != nil || h.Saved != nil || len(h.Pinned)+len(h.Efforts)+len(h.Picks) != 0 {
				t.Fatal("partial result or leaked handler")
			}
		})
	}
}
