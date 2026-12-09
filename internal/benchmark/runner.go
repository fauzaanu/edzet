package benchmark

import (
	"cmp"
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	maxTargets         = 16
	maxParallelHarness = 4
	quickPerTask       = 5
	standardPerTask    = 15
	quickWritingItems  = 4
	standardWritingNum = 6
	errorLimit         = 500
)

var sizes = []SizeInfo{
	{ID: SizeQuick, Label: "Quick", PerTask: quickPerTask, Writing: quickWritingItems, OCR: 3},
	{ID: SizeStandard, Label: "Standard", PerTask: standardPerTask, Writing: standardWritingNum, OCR: 6},
	{ID: SizeFull, Label: "Full", PerTask: 0, Writing: standardWritingNum, OCR: 6},
}

var taskInfo = map[TaskKind]TaskInfo{
	TaskMT:             {ID: TaskMT, Label: "Translation", Description: "English to Dhivehi, scored with chrF++", RequiresFenvaru: true},
	TaskClassification: {ID: TaskClassification, Label: "Classification", Description: "Sort Dhivehi text into 13 topics, scored with weighted F1", RequiresFenvaru: true},
	TaskNER:            {ID: TaskNER, Label: "Entities", Description: "Find names and places, scored with entity F1", RequiresFenvaru: true},
	TaskQA:             {ID: TaskQA, Label: "Questions", Description: "Answer from a Dhivehi passage, scored with token F1", RequiresFenvaru: true},
	TaskOCR:            {ID: TaskOCR, Label: "Dhivehi OCR", Description: "Transcribe Thaana text from images, scored by character accuracy (100 - CER)"},
	TaskWriting:        {ID: TaskWriting, Label: "Writing", Description: "Open writing, checked for Thaana hygiene and judged blind by you"},
}

// Manager runs benchmarks and keeps their results. One run is active at a time.
type Manager struct {
	store    storage
	data     *fenvaru
	executor PromptExecutor
	emit     func(ProgressEvent)

	root context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	downloadMu sync.Mutex
	// ocrMu guards the writer's OCR tests.
	ocrMu sync.Mutex
	// emitMu keeps progress events in the order of the state they report.
	emitMu sync.Mutex
	// mu guards active, starting, closed, the active run and run files.
	mu       sync.Mutex
	active   *activeRun
	starting bool
	closed   bool
}

type activeRun struct {
	run    *storedRun
	cancel context.CancelFunc
	// saveErr is the first failure to persist progress, which ends the run.
	saveErr error
}

// NewManager keeps its files under <appData>/benchmarks.
func NewManager(appData string, executor PromptExecutor, emit func(ProgressEvent)) *Manager {
	store := storage{dir: joinBenchmarks(appData)}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{store: store, data: newFenvaru(store), executor: executor, emit: emit, root: ctx, stop: cancel}
}

// Close cancels the active run and waits for it to be saved.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.stop()
	m.mu.Unlock()
	m.wg.Wait()
}

// Catalog lists tasks, sizes, providers and the dataset state.
func (m *Manager) Catalog() Catalog {
	status := m.data.status()
	catalog := Catalog{Sizes: slices.Clone(sizes), Fenvaru: status, Harnesses: []HarnessInfo{}}
	custom, err := m.ListCustomOCR()
	if err != nil {
		// A damaged list must not take the rest of the setup screen with it.
		custom = []CustomOCRItem{}
	}
	catalog.CustomOCR = custom
	for _, task := range allTasks {
		info := taskInfo[task]
		switch task {
		case TaskWriting:
			info.ItemCount = len(writingItems())
		case TaskOCR:
			info.ItemCount = len(ocrItems()) + len(custom)
		default:
			info.ItemCount = status.TaskCounts[string(task)]
		}
		catalog.Tasks = append(catalog.Tasks, info)
	}
	catalog.Harnesses = append(catalog.Harnesses, m.executor.ListHarnesses()...)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != nil {
		catalog.ActiveRunID = m.active.run.ID
	}
	return catalog
}

// DownloadFenvaru fetches the dataset from upstream.
func (m *Manager) DownloadFenvaru(ctx context.Context) (DatasetStatus, error) {
	m.downloadMu.Lock()
	defer m.downloadMu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(m.root, cancel)()
	if err := m.data.download(ctx); err != nil {
		return m.data.status(), err
	}
	return m.data.status(), nil
}

// pickItems takes n items the same way every time: classification takes
// labels in turn, other tasks take items spread evenly over the id order.
func pickItems(task TaskKind, items []Item, n int) []Item {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b Item) int { return strings.Compare(a.ID, b.ID) })
	if n <= 0 || n >= len(sorted) {
		return sorted
	}
	picked := make([]Item, 0, n)
	if task != TaskClassification {
		for i := range n {
			picked = append(picked, sorted[i*len(sorted)/n])
		}
		return picked
	}
	byLabel := map[string][]Item{}
	var labels []string
	for _, item := range sorted {
		if byLabel[item.Label] == nil {
			labels = append(labels, item.Label)
		}
		byLabel[item.Label] = append(byLabel[item.Label], item)
	}
	slices.Sort(labels)
	for round := 0; len(picked) < n; round++ {
		for _, label := range labels {
			if round < len(byLabel[label]) && len(picked) < n {
				picked = append(picked, byLabel[label][round])
			}
		}
	}
	return picked
}

func validate(cfg *RunConfig) error {
	if len(cfg.Targets) == 0 {
		return invalid("choose at least one model")
	}
	seen := map[string]bool{}
	var targets []Target
	for _, t := range cfg.Targets {
		if t.Harness == "" || strings.Contains(t.Harness+t.Model+t.Effort, "|") {
			return invalid("invalid benchmark model")
		}
		if !seen[t.Key()] {
			seen[t.Key()] = true
			targets = append(targets, t)
		}
	}
	if len(targets) > maxTargets {
		return invalid("choose at most 16 models")
	}
	cfg.Targets = targets
	for _, task := range cfg.Tasks {
		if !slices.Contains(allTasks, task) {
			return invalid("unknown benchmark task")
		}
	}
	var tasks []TaskKind
	for _, task := range allTasks {
		if slices.Contains(cfg.Tasks, task) {
			tasks = append(tasks, task)
		}
	}
	if len(tasks) == 0 {
		return invalid("choose at least one task")
	}
	cfg.Tasks = tasks
	if !slices.ContainsFunc(sizes, func(s SizeInfo) bool { return s.ID == cfg.Size }) {
		return invalid(`size must be "quick", "standard" or "full"`)
	}
	return nil
}

func (m *Manager) selectItems(ctx context.Context, cfg RunConfig) ([]Item, error) {
	size := sizes[slices.IndexFunc(sizes, func(s SizeInfo) bool { return s.ID == cfg.Size })]
	var dataset map[TaskKind][]Item
	if slices.ContainsFunc(cfg.Tasks, func(t TaskKind) bool { return taskInfo[t].RequiresFenvaru }) {
		var err error
		dataset, _, err = m.data.load()
		if err != nil && cfg.AutoDownloadFenvaru {
			if _, err = m.DownloadFenvaru(ctx); err != nil {
				return nil, err
			}
			dataset, _, err = m.data.load()
		}
		if err != nil {
			return nil, unavailable("Download the FENVARU dataset first")
		}
	}
	var items []Item
	for _, task := range cfg.Tasks {
		switch task {
		case TaskWriting:
			items = append(items, writingItems()[:size.Writing]...)
		case TaskOCR:
			ocr, err := m.selectOCR(cfg.Size)
			if err != nil {
				return nil, err
			}
			items = append(items, ocr...)
		default:
			items = append(items, pickItems(task, dataset[task], size.PerTask)...)
		}
	}
	return items, nil
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// reserve claims the single run slot.
func (m *Manager) reserve() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return unavailable("benchmark is shutting down")
	}
	if m.starting || m.active != nil {
		return invalid("a benchmark is already running")
	}
	m.starting = true
	return nil
}

func (m *Manager) release() {
	m.mu.Lock()
	m.starting = false
	m.mu.Unlock()
}

// runKind names what a run covers: any mix of FENVARU, OCR and Writing.
func runKind(tasks []TaskKind) string {
	var parts []string
	if slices.ContainsFunc(tasks, func(t TaskKind) bool { return taskInfo[t].RequiresFenvaru }) {
		parts = append(parts, "FENVARU")
	}
	if slices.Contains(tasks, TaskOCR) {
		parts = append(parts, "OCR")
	}
	if slices.Contains(tasks, TaskWriting) {
		parts = append(parts, "Writing")
	}
	switch strings.Join(parts, " + ") {
	case "OCR":
		return "Dhivehi OCR"
	case "Writing":
		return "Writing Arena"
	}
	return strings.Join(parts, " + ")
}

// StartRun saves a new run and starts it in the background.
func (m *Manager) StartRun(ctx context.Context, cfg RunConfig) (string, error) {
	if err := validate(&cfg); err != nil {
		return "", err
	}
	if err := m.reserve(); err != nil {
		return "", err
	}
	defer m.release()
	items, err := m.selectItems(ctx, cfg)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(cfg.Name) == "" {
		label := sizes[slices.IndexFunc(sizes, func(s SizeInfo) bool { return s.ID == cfg.Size })].Label
		cfg.Name = runKind(cfg.Tasks) + " · " + label + " · " + time.Now().Format("Jan 2")
	}
	created := now()
	run := &storedRun{ID: uuid.NewString(), CreatedAt: created, UpdatedAt: created, Config: cfg,
		Items: items, Results: []ItemResult{}, Pairs: []storedPair{}}
	return run.ID, m.launch(run)
}

// ResumeRun finishes the items a run has not answered, including failed ones.
func (m *Manager) ResumeRun(id string) error {
	if err := m.reserve(); err != nil {
		return err
	}
	defer m.release()
	run, err := m.store.loadRun(id)
	if err != nil {
		return err
	}
	if len(pending(run)) == 0 {
		return invalid("this run has nothing left to do")
	}
	return m.launch(run)
}

type job struct {
	target Target
	item   Item
}

// pending lists the jobs without a successful result.
func pending(run *storedRun) []job {
	done := map[[2]string]bool{}
	for _, r := range run.Results {
		if r.Error == "" {
			done[[2]string{r.TargetKey, r.ItemID}] = true
		}
	}
	var jobs []job
	for _, target := range run.Config.Targets {
		for _, item := range run.Items {
			if !done[[2]string{target.Key(), item.ID}] {
				jobs = append(jobs, job{target, item})
			}
		}
	}
	return jobs
}

func (m *Manager) launch(run *storedRun) error {
	dir, cleanup, err := m.store.workspace(run.ID)
	if err != nil {
		return err
	}
	jobs := pending(run)
	// Failed results are dropped now and replaced as their items are retried.
	run.Results = slices.DeleteFunc(run.Results, func(r ItemResult) bool { return r.Error != "" })
	run.Status, run.Error, run.FinishedAt, run.UpdatedAt = StatusRunning, "", "", now()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		cleanup()
		return unavailable("benchmark is shutting down")
	}
	if err := m.store.saveRun(run); err != nil {
		cleanup()
		return err
	}
	ctx, cancel := context.WithCancel(m.root)
	active := &activeRun{run: run, cancel: cancel}
	m.active = active
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		m.execute(ctx, active, dir, jobs, cleanup)
	}()
	return nil
}

// execute runs each provider's jobs one at a time and providers side by side.
func (m *Manager) execute(ctx context.Context, active *activeRun, dir string, jobs []job, cleanup func()) {
	m.report(active, PhaseStarted, nil)
	var order []string
	byHarness := map[string][]job{}
	for _, j := range jobs {
		if byHarness[j.target.Harness] == nil {
			order = append(order, j.target.Harness)
		}
		byHarness[j.target.Harness] = append(byHarness[j.target.Harness], j)
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, maxParallelHarness)
	for _, harness := range order {
		wg.Add(1)
		go func(queue []job) {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			for _, j := range queue {
				if ctx.Err() != nil {
					return
				}
				m.runJob(ctx, active, dir, j)
			}
		}(byHarness[harness])
	}
	wg.Wait()
	cleanup()
	m.finish(ctx, active)
}

func (m *Manager) runJob(ctx context.Context, active *activeRun, dir string, j job) {
	m.report(active, PhaseItemStarted, &j)
	system, prompt := buildPrompt(j.item)
	started := time.Now()
	request := PromptRequest{Harness: j.target.Harness, Model: j.target.Model,
		Effort: j.target.Effort, System: system, Prompt: prompt, Dir: dir}
	var response PromptResponse
	var err error
	if j.item.Task == TaskOCR {
		var data []byte
		request.ImageName, data, err = m.store.imageData(j.item.ImageRef)
		request.ImageBase64 = base64.StdEncoding.EncodeToString(data)
	}
	if err == nil {
		started = time.Now()
		response, err = m.executor.RunPrompt(ctx, request)
	}
	latency := time.Since(started).Milliseconds()
	// A cancelled item stays unanswered so that resume runs it again.
	if ctx.Err() != nil {
		return
	}
	result := ItemResult{TargetKey: j.target.Key(), ItemID: j.item.ID, Task: j.item.Task, LatencyMs: latency, CompletedAt: now()}
	if err != nil {
		result.Error = truncate(cmp.Or(err.Error(), "The AI run failed"), errorLimit)
	} else {
		result.Output = response.Text
		result.Chars = utf8.RuneCountInString(response.Text)
		scoreItem(j.item, &result)
	}
	m.mu.Lock()
	active.run.Results = append(active.run.Results, result)
	active.run.UpdatedAt = now()
	if err := m.store.saveRun(active.run); err != nil && active.saveErr == nil {
		active.saveErr = err
		active.cancel()
	}
	m.mu.Unlock()
	m.report(active, PhaseItemCompleted, &j)
}

func truncate(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

func (m *Manager) finish(ctx context.Context, active *activeRun) {
	m.emitMu.Lock()
	defer m.emitMu.Unlock()
	m.mu.Lock()
	run := active.run
	completed, failed := counts(run)
	switch {
	case active.saveErr != nil:
		run.Status, run.Error = StatusFailed, active.saveErr.Error()
	case ctx.Err() != nil:
		run.Status = StatusCancelled
	case completed == 0 && failed > 0:
		run.Status, run.Error = StatusFailed, "Every item failed. "+run.Results[len(run.Results)-1].Error
	default:
		run.Status = StatusCompleted
	}
	run.FinishedAt = now()
	run.UpdatedAt = run.FinishedAt
	buildPairs(run)
	if err := m.store.saveRun(run); err != nil {
		run.Status, run.Error = StatusFailed, err.Error()
	}
	event := progress(run, PhaseFinished, nil)
	m.active = nil
	m.mu.Unlock()
	m.send(event)
}

func counts(run *storedRun) (completed, failed int) {
	for _, r := range run.Results {
		if r.Error == "" {
			completed++
		} else {
			failed++
		}
	}
	return completed, failed
}

func progress(run *storedRun, phase ProgressPhase, j *job) ProgressEvent {
	completed, failed := counts(run)
	event := ProgressEvent{RunID: run.ID, Status: run.Status, Phase: phase, Completed: completed + failed, Failed: failed,
		Total: len(run.Items) * len(run.Config.Targets), Scorecards: scorecards(run), Error: run.Error}
	if j != nil {
		target := j.target
		event.ActiveTarget, event.ActiveTargetKey = &target, target.Key()
		event.ActiveTask, event.ActiveItemID = j.item.Task, j.item.ID
	}
	return event
}

func (m *Manager) report(active *activeRun, phase ProgressPhase, j *job) {
	m.emitMu.Lock()
	defer m.emitMu.Unlock()
	m.mu.Lock()
	event := progress(active.run, phase, j)
	m.mu.Unlock()
	m.send(event)
}

func (m *Manager) send(event ProgressEvent) {
	if m.emit != nil {
		m.emit(event)
	}
}

// CancelRun stops the active run, keeping what it finished. Cancelling a run
// that already ended does nothing.
func (m *Manager) CancelRun(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != nil && m.active.run.ID == id {
		m.active.cancel()
		return nil
	}
	_, err := m.store.loadRun(id)
	return err
}

// lookup returns the live run or reads it from disk. m.mu must be held.
func (m *Manager) lookup(id string) (*storedRun, error) {
	if m.active != nil && m.active.run.ID == id {
		return m.active.run, nil
	}
	run, err := m.store.loadRun(id)
	if err != nil {
		return nil, err
	}
	// A run still marked running was interrupted by Edzet closing.
	if run.Status == StatusRunning {
		run.Status = StatusCancelled
		buildPairs(run)
	}
	return run, nil
}

func (m *Manager) summary(run *storedRun) RunSummary {
	completed, failed := counts(run)
	total := len(run.Items) * len(run.Config.Targets)
	votes := 0
	for _, p := range run.Pairs {
		if p.Vote != "" {
			votes++
		}
	}
	return RunSummary{ID: run.ID, Name: run.Config.Name, Status: run.Status, Size: run.Config.Size,
		Tasks: slices.Clone(run.Config.Tasks), Targets: slices.Clone(run.Config.Targets),
		CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt, FinishedAt: run.FinishedAt,
		Completed: completed, Failed: failed, Total: total,
		Resumable:  run.Status != StatusRunning && completed < total,
		ArenaPairs: len(run.Pairs), ArenaVotes: votes, Scorecards: scorecards(run), Error: run.Error}
}

func (m *Manager) detail(run *storedRun) RunDetail {
	items := slices.Clone(run.Items)
	for i := range items {
		if items[i].ImageRef != "" {
			items[i].ImageDataURL = m.store.imageURL(items[i].ImageRef)
		}
	}
	return RunDetail{Summary: m.summary(run), Items: items,
		Results: append([]ItemResult{}, run.Results...), Arena: arenaPairs(run)}
}

// ListRuns returns every readable run, newest first.
func (m *Manager) ListRuns() ([]RunSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids, err := m.store.runIDs()
	if err != nil {
		return nil, err
	}
	runs := []RunSummary{}
	for _, id := range ids {
		run, err := m.lookup(id)
		if err != nil {
			// A damaged file must not hide the other runs.
			continue
		}
		runs = append(runs, m.summary(run))
	}
	slices.SortFunc(runs, func(a, b RunSummary) int {
		x, _ := time.Parse(time.RFC3339Nano, a.CreatedAt)
		y, _ := time.Parse(time.RFC3339Nano, b.CreatedAt)
		return y.Compare(x)
	})
	return runs, nil
}

// GetRun returns one run in full.
func (m *Manager) GetRun(id string) (RunDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, err := m.lookup(id)
	if err != nil {
		return RunDetail{}, err
	}
	return m.detail(run), nil
}

// DeleteRun removes a run that is not active.
func (m *Manager) DeleteRun(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != nil && m.active.run.ID == id {
		return invalid("stop the benchmark before deleting it")
	}
	if m.starting {
		return invalid("wait for the benchmark to start")
	}
	return m.store.deleteRun(id)
}

// SubmitArenaVote records a blind vote and returns the run with the pair
// revealed and the ratings updated.
func (m *Manager) SubmitArenaVote(id, pair string, winner ArenaVote) (RunDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, err := m.lookup(id)
	if err != nil {
		return RunDetail{}, err
	}
	before := slices.Clone(run.Pairs)
	if err := recordVote(run, pair, winner); err != nil {
		return RunDetail{}, err
	}
	if err := m.store.saveRun(run); err != nil {
		run.Pairs = before
		return RunDetail{}, err
	}
	return m.detail(run), nil
}
