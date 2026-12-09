package benchmark

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeExecutor struct {
	mu       sync.Mutex
	calls    []PromptRequest
	running  map[string]int
	overlaps int
	run      func(ctx context.Context, req PromptRequest) (PromptResponse, error)
}

func (f *fakeExecutor) RunPrompt(ctx context.Context, req PromptRequest) (PromptResponse, error) {
	f.mu.Lock()
	if f.running == nil {
		f.running = map[string]int{}
	}
	f.calls = append(f.calls, req)
	f.running[req.Harness]++
	if f.running[req.Harness] > 1 {
		f.overlaps++
	}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.running[req.Harness]--
		f.mu.Unlock()
	}()
	if f.run != nil {
		return f.run(ctx, req)
	}
	return PromptResponse{Text: "މިއީ ރީތި ޖަވާބެކެވެ. މިއީ ރީތި ޖަވާބެކެވެ."}, nil
}

func (*fakeExecutor) ListHarnesses() []HarnessInfo {
	return []HarnessInfo{{ID: "one", Label: "One", Available: true}}
}
func (*fakeExecutor) ListModels(context.Context, string) []ModelInfo { return nil }

type recorder struct {
	mu       sync.Mutex
	events   []ProgressEvent
	finished chan ProgressEvent
}

func testManager(t *testing.T, executor *fakeExecutor) (*Manager, *recorder) {
	rec := &recorder{finished: make(chan ProgressEvent, 8)}
	m := NewManager(t.TempDir(), executor, func(e ProgressEvent) {
		rec.mu.Lock()
		rec.events = append(rec.events, e)
		rec.mu.Unlock()
		if e.Phase == PhaseFinished {
			rec.finished <- e
		}
	})
	t.Cleanup(m.Close)
	server := datasetServer(t, fakeDatasets())
	m.data.baseURL, m.data.client = server.URL+"/", server.Client()
	return m, rec
}

func (r *recorder) wait(t *testing.T) ProgressEvent {
	t.Helper()
	select {
	case e := <-r.finished:
		return e
	case <-time.After(10 * time.Second):
		t.Fatal("run did not finish")
		return ProgressEvent{}
	}
}

var twoTargets = []Target{{Harness: "one", Model: "a"}, {Harness: "two", Model: "b"}}

func TestRunCompletes(t *testing.T) {
	executor := &fakeExecutor{}
	m, rec := testManager(t, executor)
	id, err := m.StartRun(context.Background(), RunConfig{Targets: twoTargets, Size: SizeQuick,
		Tasks: []TaskKind{TaskWriting, TaskMT, TaskClassification, TaskNER, TaskQA}, AutoDownloadFenvaru: true})
	if err != nil {
		t.Fatal(err)
	}
	last := rec.wait(t)
	const total = (4*quickPerTask + quickWritingItems) * 2
	if last.Status != StatusCompleted || last.Completed != total || last.Total != total || last.Failed != 0 {
		t.Fatalf("last = %+v", last)
	}
	if executor.overlaps != 0 {
		t.Error("one provider ran two prompts at once")
	}
	dir := executor.calls[0].Dir
	if !strings.Contains(dir, "benchmarks") || !strings.HasSuffix(dir, id) {
		t.Errorf("work dir = %q", dir)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("work dir not removed")
	}
	detail, err := m.GetRun(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Results) != total || len(detail.Arena) != quickWritingItems || detail.Summary.Resumable ||
		!strings.HasPrefix(detail.Summary.Name, "FENVARU + Writing · Quick · ") {
		t.Fatalf("summary = %+v, arena %d", detail.Summary, len(detail.Arena))
	}
	rec.mu.Lock()
	phases := map[ProgressPhase]int{}
	previous := 0
	for _, e := range rec.events {
		phases[e.Phase]++
		if e.Completed < previous {
			t.Error("progress went backwards")
		}
		previous = e.Completed
	}
	rec.mu.Unlock()
	if phases[PhaseStarted] != 1 || phases[PhaseItemStarted] != total || phases[PhaseItemCompleted] != total || phases[PhaseFinished] != 1 {
		t.Errorf("phases = %v", phases)
	}
	voted, err := m.SubmitArenaVote(id, detail.Arena[0].PairID, VoteA)
	if err != nil || !voted.Arena[0].Revealed || voted.Summary.ArenaVotes != 1 {
		t.Fatalf("vote: %v %+v", err, voted.Summary)
	}
	reloaded, _ := m.GetRun(id)
	if reloaded.Arena[0].Vote != VoteA {
		t.Error("vote not saved")
	}
	runs, err := m.ListRuns()
	if err != nil || len(runs) != 1 {
		t.Fatalf("list: %v %v", runs, err)
	}
	if err := m.ResumeRun(id); err == nil {
		t.Error("resumed a finished run")
	}
	if err := m.DeleteRun(id); err != nil {
		t.Fatal(err)
	}
}

func TestSelectionIsDeterministic(t *testing.T) {
	items, err := parseFenvaru(TaskClassification, fakeDatasets()["text_classification_dataset.json"])
	if err != nil {
		t.Fatal(err)
	}
	picked := pickItems(TaskClassification, items, 7)
	labels := map[string]bool{}
	for _, item := range picked {
		labels[item.Label] = true
	}
	if len(labels) != 7 {
		t.Errorf("not stratified: %v", labels)
	}
	reversed := make([]Item, len(items))
	for i := range items {
		reversed[len(items)-1-i] = items[i]
	}
	if !reflect.DeepEqual(picked, pickItems(TaskClassification, reversed, 7)) {
		t.Error("selection depends on file order")
	}
	if len(pickItems(TaskMT, items, 5)) != 5 || len(pickItems(TaskMT, items, 0)) != 20 {
		t.Error("wrong counts")
	}
}

func TestItemErrorsContinueAndResumeRetries(t *testing.T) {
	var mu sync.Mutex
	failing := true
	executor := &fakeExecutor{}
	executor.run = func(_ context.Context, req PromptRequest) (PromptResponse, error) {
		mu.Lock()
		defer mu.Unlock()
		if failing && req.Harness == "two" {
			return PromptResponse{}, errors.New("quota reached")
		}
		return PromptResponse{Text: "ޖަވާބު"}, nil
	}
	m, rec := testManager(t, executor)
	id, err := m.StartRun(context.Background(), RunConfig{Targets: twoTargets, Size: SizeQuick, Tasks: []TaskKind{TaskWriting}})
	if err != nil {
		t.Fatal(err)
	}
	last := rec.wait(t)
	if last.Status != StatusCompleted || last.Failed != 4 || last.Completed != 8 {
		t.Fatalf("last = %+v", last)
	}
	mu.Lock()
	failing = false
	mu.Unlock()
	executor.mu.Lock()
	executor.calls = nil
	executor.mu.Unlock()
	if err := m.ResumeRun(id); err != nil {
		t.Fatal(err)
	}
	last = rec.wait(t)
	if last.Failed != 0 || last.Completed != 8 || len(executor.calls) != 4 {
		t.Fatalf("resume: %+v, %d calls", last, len(executor.calls))
	}
	detail, _ := m.GetRun(id)
	if len(detail.Arena) != 4 {
		t.Errorf("arena = %d", len(detail.Arena))
	}
}

func TestCancelKeepsProgressAndResumes(t *testing.T) {
	blocked := make(chan struct{}, 1)
	var mu sync.Mutex
	count, block := 0, true
	executor := &fakeExecutor{}
	executor.run = func(ctx context.Context, _ PromptRequest) (PromptResponse, error) {
		mu.Lock()
		count++
		wait := block && count > 2
		mu.Unlock()
		if wait {
			blocked <- struct{}{}
			<-ctx.Done()
			return PromptResponse{}, ctx.Err()
		}
		return PromptResponse{Text: "ޖަވާބު"}, nil
	}
	m, rec := testManager(t, executor)
	config := RunConfig{Targets: twoTargets[:1], Size: SizeQuick, Tasks: []TaskKind{TaskWriting}}
	id, err := m.StartRun(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	<-blocked
	if _, err := m.StartRun(context.Background(), config); err == nil {
		t.Error("two runs at once")
	}
	if err := m.DeleteRun(id); err == nil {
		t.Error("deleted the active run")
	}
	if m.Catalog().ActiveRunID != id {
		t.Error("catalog misses the active run")
	}
	if live, err := m.GetRun(id); err != nil || live.Summary.Status != StatusRunning || live.Summary.Completed != 2 {
		t.Fatalf("live: %+v %v", live.Summary, err)
	}
	if err := m.CancelRun(id); err != nil {
		t.Fatal(err)
	}
	if last := rec.wait(t); last.Status != StatusCancelled || last.Completed != 2 {
		t.Fatalf("cancelled: %+v", last)
	}
	detail, _ := m.GetRun(id)
	if !detail.Summary.Resumable {
		t.Fatal("not resumable")
	}
	mu.Lock()
	block = false
	mu.Unlock()
	if err := m.ResumeRun(id); err != nil {
		t.Fatal(err)
	}
	if last := rec.wait(t); last.Status != StatusCompleted || last.Completed != 4 {
		t.Fatalf("resumed: %+v", last)
	}
	mu.Lock()
	defer mu.Unlock()
	if count != 5 { // 2 answered, 1 cancelled, 2 on resume
		t.Errorf("calls = %d", count)
	}
}

func TestCloseCancelsAndAllFailuresFail(t *testing.T) {
	executor := &fakeExecutor{run: func(context.Context, PromptRequest) (PromptResponse, error) {
		return PromptResponse{}, errors.New("not signed in")
	}}
	m, rec := testManager(t, executor)
	config := RunConfig{Targets: twoTargets[:1], Size: SizeQuick, Tasks: []TaskKind{TaskWriting}}
	if _, err := m.StartRun(context.Background(), config); err != nil {
		t.Fatal(err)
	}
	if last := rec.wait(t); last.Status != StatusFailed || !strings.Contains(last.Error, "not signed in") {
		t.Fatalf("last = %+v", last)
	}

	blocking := &fakeExecutor{run: func(ctx context.Context, _ PromptRequest) (PromptResponse, error) {
		<-ctx.Done()
		return PromptResponse{}, ctx.Err()
	}}
	m, _ = testManager(t, blocking)
	id, err := m.StartRun(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	m.Close()
	detail, err := m.GetRun(id)
	if err != nil || detail.Summary.Status != StatusCancelled {
		t.Fatalf("after close: %+v %v", detail.Summary, err)
	}
	if _, err := m.StartRun(context.Background(), config); err == nil {
		t.Error("started after close")
	}
}

func TestStartValidation(t *testing.T) {
	m, _ := testManager(t, &fakeExecutor{})
	for name, cfg := range map[string]RunConfig{
		"no targets":     {Size: SizeQuick, Tasks: []TaskKind{TaskWriting}},
		"no tasks":       {Size: SizeQuick, Targets: twoTargets},
		"bad task":       {Size: SizeQuick, Targets: twoTargets, Tasks: []TaskKind{"x"}},
		"bad size":       {Size: "huge", Targets: twoTargets, Tasks: []TaskKind{TaskWriting}},
		"not downloaded": {Size: SizeQuick, Targets: twoTargets, Tasks: []TaskKind{TaskQA}},
		"empty harness":  {Size: SizeQuick, Targets: []Target{{}}, Tasks: []TaskKind{TaskWriting}},
	} {
		if _, err := m.StartRun(context.Background(), cfg); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if catalog := m.Catalog(); len(catalog.Tasks) != 6 || len(catalog.Sizes) != 3 || len(catalog.Harnesses) != 1 {
		t.Errorf("catalog = %+v", catalog)
	}
}

func TestOCRRun(t *testing.T) {
	// The fake model reads every built-in image perfectly.
	references := map[string]string{}
	for _, item := range ocrItems() {
		references[item.ID+".png"] = item.Reference
	}
	executor := &fakeExecutor{run: func(_ context.Context, req PromptRequest) (PromptResponse, error) {
		return PromptResponse{Text: references[req.ImageName]}, nil
	}}
	m, rec := testManager(t, executor)
	custom, err := m.AddCustomOCR(AddCustomOCRInput{Title: "Mine", ImageName: "a.png",
		ImageBase64: base64.StdEncoding.EncodeToString(testImage(t)), Reference: "ބަސް"})
	if err != nil {
		t.Fatal(err)
	}
	references[custom.ImageName] = "" // and misses the writer's own
	id, err := m.StartRun(context.Background(), RunConfig{Targets: twoTargets[:1], Size: SizeQuick, Tasks: []TaskKind{TaskOCR}})
	if err != nil {
		t.Fatal(err)
	}
	last := rec.wait(t)
	if last.Status != StatusCompleted || last.Completed != 4 || last.Failed != 0 {
		t.Fatalf("last = %+v", last)
	}
	for _, call := range executor.calls {
		data, err := base64.StdEncoding.DecodeString(call.ImageBase64)
		if err != nil || len(data) == 0 || call.ImageName == "" || call.Prompt != "Transcribe the text in the attached image." ||
			!strings.HasPrefix(call.System, "You are a Dhivehi OCR transcription engine.") {
			t.Fatalf("request for %q is wrong: %v", call.ImageName, err)
		}
	}
	card := last.Scorecards[0]
	for name, score := range map[string]*float64{"ocr": card.OCRScore, "norm": card.OCRNormScore, "word": card.OCRWordScore, "overall": card.OverallScore} {
		if score == nil {
			t.Fatalf("%s not measured", name)
		}
		near(t, name, *score, 75)
	}
	if card.ThaanaHygiene == nil {
		t.Error("no Thaana hygiene")
	}
	detail, err := m.GetRun(id)
	if err != nil || !strings.HasPrefix(detail.Summary.Name, "Dhivehi OCR · Quick · ") {
		t.Fatalf("detail: %q %v", detail.Summary.Name, err)
	}
	for _, item := range detail.Items {
		if !strings.HasPrefix(item.ImageDataURL, "data:image/png;base64,") {
			t.Errorf("%s has no image", item.ID)
		}
	}
	saved, err := os.ReadFile(filepath.Join(m.store.dir, runFile(id)))
	if err != nil || strings.Contains(string(saved), "base64") {
		t.Errorf("run file holds image data: %v", err)
	}
}
