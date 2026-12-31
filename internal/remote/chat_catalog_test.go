package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
)

type catalogHost struct {
	listed int
	models json.RawMessage
	runs   chan [2]string
}

func (h *catalogHost) Call(_ context.Context, _, _ string, op string, payload any, sink ai.ProviderSink) (json.RawMessage, error) {
	switch op {
	case "status":
		return json.RawMessage(`{"configured":true,"message":"private-status"}`), nil
	case "quota":
		return json.RawMessage(`{"plan":"private-plan","windows":[{"label":"private-window","percentLeft":37}]}`), nil
	case "models":
		h.listed++
		return h.models, nil
	case "run":
		var selection struct{ Model, Effort string }
		if err := json.Unmarshal(encode(payload), &selection); err != nil {
			return nil, err
		}
		h.runs <- [2]string{selection.Model, selection.Effort}
		sink.Text("Complete")
		return nil, nil
	}
	return nil, fmt.Errorf("unexpected operation %s", op)
}

// Exercise the real runner discovery paths without looking up installed CLIs,
// saved account state, a network service or any personal workspace.
func TestChatCatalog(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("synthetic CLIs use shell scripts")
	}
	bin := t.TempDir()
	t.Setenv("HOME", bin)
	t.Setenv("PATH", bin)
	for name, body := range map[string]string{
		"codex": `[ "$1" = app-server ] || exit 0
read -r init
echo '{"id":1,"result":{}}'
read -r initialized
read -r list
echo '{"id":2,"result":{"data":[{"id":"custom[1m]","displayName":"Custom"}]}}'`,
		"claude": `echo '--effort <level> (medium, high)'`,
		"agy": `[ "$1" = acp ] || exit 0
read -r init
echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}'
read -r session
echo '{"jsonrpc":"2.0","id":2,"result":{"sessionId":"fake","models":{"availableModels":[{"modelId":"example-high","name":"Example High"}]}}}'
read -r end`,
		"grok": `[ "$1" = agent ] || exit 0
read -r init
echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"_meta":{"modelState":{"availableModels":[{"modelId":"grok-4.6","name":"Grok 4.6","_meta":{"reasoningEfforts":[{"value":"low"},{"value":"high"}]}}]}}}}'
read -r end`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	w := workspace(t)
	f := openFolder(t, w)
	runner := ai.NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(runner.Close)
	host := &catalogHost{runs: make(chan [2]string, 1)}
	runner.SetProviderHost(host, func(string) []string { return []string{"private-value"} })
	runner.SyncPluginProviders([]ai.ProviderInfo{
		{PluginID: "openrouter", ID: "openrouter", HarnessID: "openrouter", Name: "OpenRouter", DefaultModel: "router/auto", Image: true, Quota: true},
		{PluginID: "example", ID: "extra", HarnessID: "p.example.extra", Name: "Other", DefaultModel: "other"},
	})
	service := app.NewAI(w, runner)
	s, manager := phoneSession(t, w, f, service)
	service.SetChats(s.access.chats, nil)
	ended := make(chan ai.Terminal, 1)
	runner.OnTerminal(func(e ai.Terminal) { ended <- e })
	providers := phoneCall(t, s, command{request: request{Op: "threads"}}, true).Providers
	if len(providers) != 6 || host.listed != 0 {
		t.Fatal("provider discovery should not require prior model discovery")
	}
	i := slices.IndexFunc(providers, func(p chatProvider) bool { return p.ID == "openrouter" })
	if i < 0 || providers[i].QuotaLeft == nil || *providers[i].QuotaLeft != 37 || bytes.Contains(encode(providers), []byte("private-")) {
		t.Fatal("missing or unsafe quota")
	}
	q := command{request: request{Op: "chatSettings", ProjectID: s.testProjectID()}}
	read := func() ([]chatModel, string) {
		t.Helper()
		data := s.Handle(t.Context(), encode(q))
		var result struct {
			OK              bool
			Harness, Cursor string
			Models          []chatModel
		}
		if len(data) > 1<<20 || bytes.Contains(data, []byte("private-")) || json.Unmarshal(data, &result) != nil || !result.OK || result.Harness != q.Harness || len(result.Models) == 0 {
			t.Fatalf("invalid %s catalog", q.Harness)
		}
		return result.Models, result.Cursor
	}
	for id, model := range map[string]string{"codex": "custom[1m]", "claude": "opus", "antigravity": "example-high", "grok": "grok-4.6"} {
		q.Harness = id
		rows, cursor := read()
		i := slices.IndexFunc(rows, func(m chatModel) bool { return m.ID == model })
		if cursor != "" || i < 0 || id == "claude" && !slices.Equal(rows[i].Efforts, []string{"medium", "high"}) {
			t.Fatalf("bad %s discovery: %+v", id, rows)
		}
	}
	models := []ai.Model{{ID: "image", ImageOnly: true}, {ID: "private-value"}}
	for i := 0; i < 900; i++ {
		models = append(models, ai.Model{ID: fmt.Sprintf("vendor/preset+%d@v1:free", i), Label: "Custom private-value", Efforts: []string{"high", "low"}})
	}
	host.models = encode(models)
	q.Harness = "openrouter"
	all, first := read()
	if first == "" {
		t.Fatal("missing cursor")
	}
	q.Cursor = "invalid"
	phoneCall(t, s, q, false)
	q.Cursor, q.Harness = first, "p.example.extra"
	phoneCall(t, s, q, false)
	q.Harness = "openrouter"
	for q.Cursor != "" {
		rows, next := read()
		all = append(all, rows...)
		if len(all) > 901 {
			t.Fatal("repeated page")
		}
		q.Cursor = next
	}
	if host.listed != 1 || len(all) != 901 || all[0].ID != "" {
		t.Fatalf("%d calls, %d entries", host.listed, len(all))
	}
	for i, m := range all[1:] {
		if m.ID != models[i+2].ID || !slices.Equal(m.Efforts, []string{"low", "high"}) {
			t.Fatalf("wrong model at %d", i)
		}
	}
	last, high := all[len(all)-1].ID, "high"
	q.Op, q.Model, q.Effort = "newChat", &last, &high
	q.Thread = phoneCall(t, s, q, true).Thread
	q.Op, q.Message = "send", "Hello"
	phoneCall(t, s, q, true)
	if got := phoneReceive(t, host.runs); got != [2]string{last, high} {
		t.Fatal("selection changed before reaching plugin")
	}
	phoneReceive(t, ended)
	host.models = encode(models[:3])
	phoneCall(t, s, q, false)
	q = command{request: request{Op: "chatSettings", ProjectID: s.testProjectID()}, Harness: "openrouter"}
	rows, next := read()
	if len(rows) != 2 || next != "" {
		t.Fatal("refresh did not use the new catalog")
	}
	q.Cursor = first
	phoneCall(t, s, q, false)
	host.models = encode([]ai.Model{{ID: "google/gemini-hydrogen_XHIGH", Efforts: []string{"low", "high"}}, {ID: "anthropic/claude-haiku"}})
	q.Cursor = ""
	rows, _ = read()
	if len(rows) != 3 || rows[1].Variant != "extra" || rows[1].BaseID != "google/gemini-hydrogen" || !rows[1].Dhivehi || rows[1].Rank != "best" || len(rows[1].Efforts) != 0 || rows[2].Rank != "cheapest" {
		t.Fatal("invalid variant or pick metadata")
	}
	q.Op, q.Model, q.Effort = "newChat", &rows[1].ID, &high
	phoneCall(t, s, q, false)
	q.Effort = nil
	q.Thread = phoneCall(t, s, q, true).Thread
	q.Op, q.Message = "send", "Use the variant"
	phoneCall(t, s, q, true)
	if got := phoneReceive(t, host.runs); got != [2]string{rows[1].ID, ""} {
		t.Fatal("variant gained a second effort")
	}
	phoneReceive(t, ended)
	manager.Stop()
	q.Op = "chatSettings"
	q.Cursor = ""
	phoneCall(t, s, q, false)
}

func TestChatQuota(t *testing.T) {
	if chatQuota([]ai.QuotaWindow{{LeftPercent: 95, Paused: true}}) != nil {
		t.Fatal("paused window should be omitted")
	}
	windows := []ai.QuotaWindow{{Group: "a", LeftPercent: 98}, {Group: "a", LeftPercent: 2}, {Group: "b", LeftPercent: 41}, {Group: "b", LeftPercent: 1, Paused: true}}
	if got := chatQuota(windows); got == nil || *got != 41 {
		t.Fatal("wrong binding quota")
	}
	if got := chatQuota([]ai.QuotaWindow{{LeftPercent: 0}}); got == nil || *got != 0 {
		t.Fatal("zero remaining quota is known")
	}
}
