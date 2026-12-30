package desktop

import (
	"context"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
)

type countingHarness struct {
	id         string
	modelCalls int
}

func (c *countingHarness) ID() string                     { return c.id }
func (c *countingHarness) Label() string                  { return "Counter" }
func (c *countingHarness) Available(context.Context) bool { return true }
func (c *countingHarness) ListModels(context.Context) ([]ai.Model, error) {
	c.modelCalls++
	return []ai.Model{{ID: "m-" + string(rune('0'+c.modelCalls)), Label: "Model"}}, nil
}
func (c *countingHarness) Run(context.Context, ai.Request, func(ai.Event)) error {
	return nil
}

func TestAIServiceRefreshModelsAndGate(t *testing.T) {
	t.Parallel()
	runner := ai.NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(runner.Close)
	driver := &countingHarness{id: "counter"}
	runner.RegisterHarness(driver)
	appAI := app.NewAI(nil, runner)

	// Without core capability, Refresh* calls are refused.
	strictGate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	strictSvc := NewAIService(strictGate, appAI, nil)
	if got := strictSvc.RefreshModels(t.Context(), "counter"); got != nil {
		t.Fatalf("RefreshModels bypassed gate: %+v", got)
	}
	if got := strictSvc.RefreshHarnesses(t.Context()); got != nil {
		t.Fatalf("RefreshHarnesses bypassed gate: %+v", got)
	}
	if _, err := strictSvc.RefreshUsage(t.Context()); err == nil {
		t.Fatal("RefreshUsage bypassed gate")
	}

	svc := NewAIService(NewTestCoreGate(), appAI, nil)
	first := svc.ListModels(t.Context(), "counter")
	if len(first) != 1 || first[0].ID != "m-1" {
		t.Fatalf("first ListModels = %+v", first)
	}
	// Cached ListModels within TTL returns m-1 without re-probing.
	cached := svc.ListModels(t.Context(), "counter")
	if len(cached) != 1 || cached[0].ID != "m-1" || driver.modelCalls != 1 {
		t.Fatalf("cached ListModels = %+v (calls=%d)", cached, driver.modelCalls)
	}
	// RefreshModels bypasses the runner TTL cache and updates it.
	fresh := svc.RefreshModels(t.Context(), "counter")
	if len(fresh) != 1 || fresh[0].ID != "m-2" || driver.modelCalls != 2 {
		t.Fatalf("RefreshModels = %+v (calls=%d)", fresh, driver.modelCalls)
	}
	// Subsequent ListModels serves the freshly cached m-2.
	after := svc.ListModels(t.Context(), "counter")
	if len(after) != 1 || after[0].ID != "m-2" || driver.modelCalls != 2 {
		t.Fatalf("ListModels after RefreshModels = %+v (calls=%d)", after, driver.modelCalls)
	}
	// RefreshHarnesses returns the harness list including our registered driver.
	harnesses := svc.RefreshHarnesses(t.Context())
	found := false
	for _, h := range harnesses {
		if h.ID == "counter" && h.Available {
			found = true
		}
	}
	if !found {
		t.Fatalf("RefreshHarnesses missing counter: %+v", harnesses)
	}
}
