package ai

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"edzet/internal/model"
	"edzet/internal/store"
	"github.com/google/uuid"
)

const (
	eventLimit       = 256
	responseLimit    = 2 << 20
	maxCompletedRuns = 64
	maxReviewRuns    = 16
	modelsTTL        = 60 * time.Second
)

type cachedModels struct {
	models []Model
	at     time.Time
}

type modelsFlight struct {
	done   chan struct{}
	models []Model
}

// lineLimit bounds one line of CLI output, which can carry tool output or one
// base64 image of vault.MaxMediaBytes.
const lineLimit = 24 << 20

type Access struct{ URL, Token string }
type Grant func(context.Context, bool, []AttachedFile, func(Event)) (Access, func())

type ChatMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type Request struct {
	Scope                             Scope
	Harness, Model, SessionID, Prompt string
	// Effort is the reasoning effort for this run, or empty for the
	// provider's default.
	Effort        string
	ReadOnly      bool
	BrowserAccess BrowserAccess
	// SkillMode and AllowedSkills limit the run's MCP grant. Chat runs set
	// them; an empty mode leaves the grant unrestricted.
	SkillMode     string
	AllowedSkills []string
	// ThreadID is the chat thread of the run. Delegation gives a chat run the
	// sub-agent tools, and Depth is 1 for a sub-agent run, which never has
	// them. Inline and image runs leave all three unset.
	ThreadID       string
	ParentThreadID string
	ParentRunID    string
	PromptSummary  string
	Delegation     bool
	Depth          int
	ReviewTarget   any
	SaveImage      generatedImageWriter
	ImageOptions   *ImageOptions
	ImageNotes     func(string)
	// ImageStore saves each image a Codex app-server turn generates.
	ImageStore generatedImageWriter
	// Dir is the open vault, used as the CLI's working directory. Without one
	// the run gets a temporary directory.
	Dir         string
	Attachments []ChatAttachment
	History     []ChatMessage
	// MaxToolRounds optionally bounds tool-calling rounds for API/plugin
	// providers. Zero leaves the provider's default (128).
	MaxToolRounds int
	// IdleTimeout optionally overrides the per-run inactivity watchdog duration.
	// Zero uses the package default idleTimeout (10 minutes).
	IdleTimeout time.Duration
	// Silent keeps the run out of the usage log and publishes none of its
	// events, so it never shows in Chat or the top bar. See RunSync.
	Silent             bool
	DiscardAttachments bool `json:"-"`
	// StartCtx optionally cancels slow startup work (such as plugin provider
	// preparation or usage recording) if the caller aborts before the run begins.
	StartCtx context.Context `json:"-"`
	// OnStart is invoked synchronously by Runner.Start after the run is
	// registered in the runner and before the run goroutine executes, so callers
	// can bind run IDs without holding their own mutexes across Start.
	OnStart         func(runID string) `json:"-"`
	attachmentFiles []AttachedFile
	// touch reports provider activity to the run's idle watchdog.
	touch func()
	// runID is the id Start gave the run.
	runID string
}

// Terminal is a run that has ended: its final snapshot with the whole reply,
// and the failure text of a failed run.
type Terminal struct {
	Run   Run
	Error string
}

func (r Request) alive() {
	if r.touch != nil {
		r.touch()
	}
}

// A stored project chat owns the CLI session. Its active file is turn
// context only, still passed unchanged to the prompt, grant and events.
// Runs outside project chats retain their exact document boundary.
type sessionOwner struct {
	threadID string
	scope    Scope
}

func (req Request) sessionOwner() sessionOwner {
	scope := req.Scope
	if req.ThreadID != "" && req.Depth == 0 {
		scope.DocumentID = ""
	}
	return sessionOwner{threadID: req.ThreadID, scope: scope}
}

type runState struct {
	Run
	// emitMu serializes event sequence assignment and publishing per run so
	// concurrent runs never block each other's streams.
	emitMu sync.Mutex
	cancel context.CancelFunc
	owner  sessionOwner
	// remove stops the run because its plugin provider went away.
	remove      func(name string)
	idle        *idleWatchdog
	sequence    int
	target      any
	done        chan struct{}
	silent      bool
	evictOnDone bool
}

type Runner struct {
	dir              string
	registry         *HarnessRegistry
	grant            Grant
	publish          func(Event)
	usage            *store.Store
	mu               sync.Mutex
	runs             map[string]*runState
	completed        []string
	completedReviews []string
	sessions         map[string]sessionOwner
	attachments      map[string]AttachedFile
	attachmentDir    string
	active           map[string]*runState
	quotaMu          sync.Mutex
	usageMu          sync.Mutex
	usageCached      []HarnessUsage
	usageAt          time.Time
	usageFlight      *usageFlight
	modelsMu         sync.Mutex
	modelsCache      map[string]cachedModels
	modelsFlight     map[string]*modelsFlight
	root             context.Context
	stop             context.CancelFunc
	wg               sync.WaitGroup
	// providerHost reaches plugin AI providers and providerSecrets lists the
	// values to redact. See plugin_provider.go.
	providerHost       ProviderHost
	providerSecrets    func(pluginID string) []string
	providerSecretsVer func() uint64
	providerSync       sync.Mutex
	// observers hear about every run that ends. See OnTerminal.
	observers []func(Terminal)
}

// OnTerminal registers an observer of ended runs. It is called once per run,
// after the run's terminal status event, outside the runner's locks and before
// Close returns. Register observers before starting runs.
func (r *Runner) OnTerminal(observe func(Terminal)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.observers = append(r.observers, observe)
}

var safeSession = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

func NewRunner(dir string, grant Grant, publish func(Event), usage *store.Store) *Runner {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{dir: dir, registry: NewHarnessRegistry(), grant: grant, publish: publish, runs: make(map[string]*runState),
		sessions: make(map[string]sessionOwner), attachments: make(map[string]AttachedFile), active: make(map[string]*runState),
		modelsCache: make(map[string]cachedModels), modelsFlight: make(map[string]*modelsFlight),
		root: ctx, stop: cancel, usage: usage}
	registerBuiltinHarnesses(r.registry, r)
	return r
}

// Registry returns the runner's pluggable harness registry.
func (r *Runner) Registry() *HarnessRegistry { return r.registry }

// RegisterHarness registers a custom AI harness driver on the runner.
func (r *Runner) RegisterHarness(d HarnessDriver) {
	r.registry.Register(d)
	r.InvalidateModelCache(d.ID())
}

// InvalidateModelCache clears cached model discovery for one harness, or for
// all harnesses when harness is "".
func (r *Runner) InvalidateModelCache(harness string) {
	r.modelsMu.Lock()
	defer r.modelsMu.Unlock()
	if harness == "" {
		clear(r.modelsCache)
		clear(r.modelsFlight)
		return
	}
	delete(r.modelsCache, harness)
	delete(r.modelsFlight, harness)
}

func cloneModels(models []Model) []Model {
	out := slices.Clone(models)
	for i := range out {
		if len(out[i].Efforts) > 0 {
			out[i].Efforts = slices.Clone(out[i].Efforts)
		}
	}
	return out
}

func (r *Runner) ListHarnesses() []Harness {
	list := listHarnesses(r.root, r.dir)
	for i := range list {
		list[i].Source, list[i].Name = "builtin", list[i].Label
	}
	plugged := r.pluginHarnesses(r.root)
	for _, d := range r.registry.List() {
		if isBuiltinHarness(d.ID()) {
			continue
		}
		if p, ok := d.(*pluginDriver); ok {
			if harness, found := plugged[p.ID()]; found {
				list = append(list, harness)
			}
			continue
		}
		avail := d.Available(r.root)
		_, supportsImg := d.(ImageHarnessDriver)
		list = append(list, Harness{
			ID:        d.ID(),
			Label:     d.Label(),
			Available: avail,
			Image:     avail && supportsImg,
		})
	}
	return list
}

func (r *Runner) ListModels(ctx context.Context, harness string) []Model {
	return r.listModelsCached(ctx, harness, false)
}

// RefreshModels bypasses the model TTL cache for harness and stores the fresh result.
func (r *Runner) RefreshModels(ctx context.Context, harness string) []Model {
	return r.listModelsCached(ctx, harness, true)
}

func (r *Runner) listModelsCached(ctx context.Context, harness string, force bool) []Model {
	r.modelsMu.Lock()
	if !force {
		if cached, ok := r.modelsCache[harness]; ok && time.Since(cached.at) < modelsTTL {
			out := cloneModels(cached.models)
			r.modelsMu.Unlock()
			return out
		}
	}
	if r.modelsFlight == nil {
		r.modelsFlight = make(map[string]*modelsFlight)
	}
	if r.modelsCache == nil {
		r.modelsCache = make(map[string]cachedModels)
	}
	var flight *modelsFlight
	if !force {
		flight = r.modelsFlight[harness]
	}
	if flight == nil {
		flight = &modelsFlight{done: make(chan struct{})}
		r.modelsFlight[harness] = flight
		probeCtx := r.root
		if probeCtx == nil {
			probeCtx = context.Background()
		}
		go func() {
			models, cacheable := r.fetchModels(probeCtx, harness)
			flight.models = models
			r.modelsMu.Lock()
			if r.modelsFlight[harness] == flight {
				if cacheable && probeCtx.Err() == nil {
					r.modelsCache[harness] = cachedModels{models: cloneModels(models), at: time.Now()}
				} else if force {
					delete(r.modelsCache, harness)
				}
				delete(r.modelsFlight, harness)
			}
			r.modelsMu.Unlock()
			close(flight.done)
		}()
	}
	r.modelsMu.Unlock()

	select {
	case <-flight.done:
		return cloneModels(flight.models)
	case <-ctx.Done():
		return []Model{{Label: "Default"}}
	}
}

func (r *Runner) fetchModels(ctx context.Context, harness string) ([]Model, bool) {
	if !isBuiltinHarness(harness) {
		if d, ok := r.registry.Get(harness); ok {
			models, err := d.ListModels(ctx)
			if err == nil {
				return models, true
			}
			return []Model{{Label: "Default"}}, false
		}
	}
	return listModels(ctx, harness, r.dir), true
}

func (r *Runner) Start(req Request) (string, error) {
	_, cli := executables[req.Harness]
	var customDriver HarnessDriver
	if !cli {
		if d, ok := r.registry.Get(req.Harness); ok {
			customDriver = d
		}
	}
	_, customImage := customDriver.(ImageHarnessDriver)
	plugged, isPlugin := customDriver.(*pluginDriver)
	if isPlugin {
		customImage = plugged.info.Image
	}
	if req.SessionID != "" && !safeSession.MatchString(req.SessionID) {
		return "", &model.Error{Code: model.ErrValidation, Message: "invalid AI session id"}
	}
	if (!cli && customDriver == nil) ||
		(req.SaveImage != nil && req.Harness != "codex" && req.Harness != "antigravity" && !customImage) ||
		(req.ImageStore != nil && (req.Harness != "codex" || req.SaveImage != nil)) ||
		(req.Model != "" && req.Model != "Default" && !ValidModelID(req.Model, isPlugin)) ||
		!ValidEffort(req.Effort) {
		return "", &model.Error{Code: model.ErrValidation, Message: "invalid AI harness, model or effort"}
	}
	if req.ImageOptions != nil && (req.SaveImage == nil || !req.ImageOptions.Valid()) {
		return "", attachmentError("invalid image options")
	}
	if len(req.History) > 500 {
		return "", attachmentError("chat history exceeds 500 messages")
	}
	total := 0
	for _, message := range req.History {
		total += len(message.Text)
		if (message.Role != "user" && message.Role != "assistant") || total > 1<<20 {
			return "", attachmentError("invalid chat history")
		}
	}
	startCtx := r.root
	if req.StartCtx != nil {
		var cancelStart context.CancelFunc
		startCtx, cancelStart = context.WithCancel(r.root)
		defer cancelStart()
		stopLink := context.AfterFunc(req.StartCtx, cancelStart)
		defer stopLink()
	}
	if err := startCtx.Err(); err != nil {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "AI service unavailable"}
	}
	var path string
	if isPlugin {
		if err := plugged.prepare(startCtx, &req); err != nil {
			return "", err
		}
	} else if customDriver != nil {
		if !customDriver.Available(startCtx) {
			return "", &model.Error{Code: model.ErrUnavailable, Message: "AI harness is not available"}
		}
	} else {
		var err error
		path, err = executable(req.Harness)
		if err != nil {
			return "", &model.Error{Code: model.ErrUnavailable, Message: "AI CLI is not installed"}
		}
	}

	r.mu.Lock()
	if r.root.Err() != nil || (cli && req.SaveImage == nil && r.grant == nil) {
		r.mu.Unlock()
		return "", &model.Error{Code: model.ErrUnavailable, Message: "AI service unavailable"}
	}
	files, err := r.resolveAttachments(req.Attachments)
	r.mu.Unlock()
	if err != nil {
		return "", err
	}
	req.attachmentFiles = files
	id := uuid.NewString()
	req.runID = id

	// Record AI usage outside r.mu so SQLite contention never blocks Cancel,
	// Get, or streaming emit calls on active runs.
	if r.usage != nil && !req.Silent {
		usageCtx, cancelUsage := context.WithTimeout(startCtx, 4*time.Second)
		err := r.usage.StartAIUsage(usageCtx, id, usageHarness(req.Harness), req.Model, utf8.RuneCountInString(req.Prompt), time.Now())
		cancelUsage()
		if err != nil {
			return "", &model.Error{Code: model.ErrUnavailable, Message: "Could not record AI usage"}
		}
	}

	r.mu.Lock()
	if r.root.Err() != nil {
		r.mu.Unlock()
		return "", &model.Error{Code: model.ErrUnavailable, Message: "AI service unavailable"}
	}
	ctx, cancelCause := context.WithCancelCause(r.root)
	cancel := func() { cancelCause(errRunCancelled) }
	runIdleTimeout := req.IdleTimeout
	if runIdleTimeout <= 0 {
		runIdleTimeout = idleTimeout
	}
	idle := newIdleWatchdog(runIdleTimeout, func() { cancelCause(errRunIdle) })
	req.touch = idle.touch
	remove := func(name string) { cancelCause(&providerRemoved{name: name}) }
	state := &runState{
		Run:   Run{RunID: id, Harness: req.Harness, Scope: req.Scope, Status: "queued", Events: []Event{}},
		owner: req.sessionOwner(), cancel: cancel, remove: remove, idle: idle,
		target: req.ReviewTarget, done: make(chan struct{}), silent: req.Silent,
	}
	r.runs[id] = state
	r.wg.Add(1)
	r.mu.Unlock()

	if req.OnStart != nil {
		req.OnStart(id)
	}
	go func() {
		defer r.wg.Done()
		if req.DiscardAttachments {
			defer r.DiscardStaged(req.Attachments)
		}
		defer cancel()
		defer idle.stop()
		var failure string
		if customDriver != nil {
			emit := func(event Event) {
				req.alive()
				r.emit(id, event)
			}
			var err error
			if req.SaveImage != nil {
				err = customDriver.(ImageHarnessDriver).RunImage(ctx, req, emit)
			} else {
				err = customDriver.Run(ctx, req, emit)
			}
			if err != nil {
				failure = err.Error()
			}
		} else {
			failure = r.execute(ctx, path, id, req)
		}
		idle.stop()
		terminal := Event{Kind: "status", Status: "done"}
		var removed *providerRemoved
		if errors.As(context.Cause(ctx), &removed) {
			terminal.Status, terminal.Text = "failed", removed.Error()
		} else if errors.Is(context.Cause(ctx), errRunIdle) {
			// A stalled provider is a failure, not a user cancellation.
			terminal.Status, terminal.Text = "failed", idleFailureFor(runIdleTimeout)
		} else if ctx.Err() != nil {
			terminal.Status = "cancelled"
		} else if failure != "" {
			terminal.Status, terminal.Text = "failed", failure
		}
		if r.usage != nil && !req.Silent {
			usageCtx, cancelUsage := context.WithTimeout(context.Background(), 4*time.Second)
			err := r.usage.FinishAIUsage(usageCtx, id, terminal.Status, utf8.RuneCountInString(state.Text))
			cancelUsage()
			if err != nil {
				log.Print("Edzet could not update AI usage for a completed run")
			}
		}
		r.emit(id, terminal)
		r.mu.Lock()
		for session, active := range r.active {
			if active == state {
				delete(r.active, session)
			}
		}
		close(state.done)
		if state.evictOnDone {
			delete(r.runs, id)
		} else if !state.silent {
			r.recordCompletedLocked(id, state.target != nil)
		}
		ended := Terminal{Run: state.Run, Error: terminal.Text}
		ended.Run.Events = slices.Clone(state.Events)
		observers := slices.Clone(r.observers)
		r.mu.Unlock()
		for _, observe := range observers {
			observe(ended)
		}
	}()
	return id, nil
}

// recordCompletedLocked bounds r.runs so finished runs cannot grow heap memory
// without limit. Active runs are never evicted, and completed inline review
// targets get their own dedicated cap. Caller must hold r.mu.
func (r *Runner) recordCompletedLocked(id string, hasReview bool) {
	if hasReview {
		r.completedReviews = append(r.completedReviews, id)
		for len(r.completedReviews) > maxReviewRuns {
			oldID := r.completedReviews[0]
			r.completedReviews = r.completedReviews[1:]
			r.evictIfInactiveLocked(oldID)
		}
		return
	}
	r.completed = append(r.completed, id)
	for len(r.completed) > maxCompletedRuns {
		oldID := r.completed[0]
		r.completed = r.completed[1:]
		r.evictIfInactiveLocked(oldID)
	}
}

func (r *Runner) evictIfInactiveLocked(id string) {
	old := r.runs[id]
	if old == nil {
		return
	}
	select {
	case <-old.done:
	default:
		return
	}
	for _, active := range r.active {
		if active == old {
			return
		}
	}
	delete(r.runs, id)
}

// cancelGrace is how long RunSync waits for a cancelled run to end.
const cancelGrace = 5 * time.Second

// RunSync runs one silent, read-only turn and returns its final snapshot. A
// failed run is returned without an error, with its failure text on the last
// status event. When ctx ends first the run is cancelled and ctx's error is
// returned with the snapshot.
func (r *Runner) RunSync(ctx context.Context, req Request) (Run, error) {
	if err := ctx.Err(); err != nil {
		return Run{}, err
	}
	req.Silent, req.ReadOnly = true, true
	id, err := r.Start(req)
	if err != nil {
		return Run{}, err
	}
	r.mu.Lock()
	done := r.runs[id].done
	r.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
		_ = r.Cancel(id)
		select {
		case <-done:
		case <-time.After(cancelGrace):
		}
	}
	run, err := r.Get(id)
	// Silent RunSync runs are never fetched again after RunSync returns, so
	// drop them once finished (or mark evictOnDone if still unwinding) to avoid
	// retaining up to 2 MiB per timed-out call.
	r.mu.Lock()
	if st := r.runs[id]; st != nil {
		select {
		case <-st.done:
			r.evictIfInactiveLocked(id)
		default:
			st.evictOnDone = true
		}
	}
	r.mu.Unlock()
	if err != nil {
		return Run{}, err
	}
	return run, ctx.Err()
}

func (r *Runner) Get(id string) (Run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.runs[id]
	if state == nil {
		return Run{}, &model.Error{Code: model.ErrNotFound, Message: "AI run not found"}
	}
	copy := state.Run
	copy.Events = slices.Clone(state.Events)
	return copy, nil
}

func (r *Runner) Cancel(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if state := r.runs[id]; state != nil {
		state.cancel()
		return nil
	}
	return &model.Error{Code: model.ErrNotFound, Message: "AI run not found"}
}

func (r *Runner) Close() {
	r.mu.Lock()
	r.stop()
	r.mu.Unlock()
	r.wg.Wait()
	if r.attachmentDir != "" {
		_ = os.RemoveAll(r.attachmentDir)
	}
}

func (r *Runner) emit(id string, event Event) {
	r.mu.Lock()
	state := r.runs[id]
	r.mu.Unlock()
	if state == nil {
		return
	}
	state.emitMu.Lock()
	defer state.emitMu.Unlock()
	r.mu.Lock()
	state.sequence++
	event.RunID, event.Scope, event.Harness, event.Sequence = id, state.Scope, state.Harness, state.sequence
	switch event.Kind {
	case "status":
		state.Status = event.Status
	case "response":
		state.Text = event.Text
	case "session":
		state.SessionID = event.SessionID
		key := state.Harness + "\x00" + event.SessionID
		r.sessions[key] = state.owner
		if r.active[key] == nil {
			r.active[key] = state
		}
	}
	if event.Kind == "response" && len(event.Text) > 16<<10 {
		event.Truncated = true
		event.Text = bounded(event.Text, 16<<10)
	}
	state.Events = retainEvent(state.Events, event)
	r.mu.Unlock()
	state.idle.touch()
	if r.publish != nil && !state.silent {
		r.publish(event)
	}
}

// retainEvent appends a run event to the bounded snapshot. Response and
// thinking events carry the full text so far, so the latest one of a streak
// replaces the one before it. Status, session and MCP activity events are
// kept ahead of superseded text when the snapshot is full.
func retainEvent(events []Event, event Event) []Event {
	streamed := event.Kind == "response" || event.Kind == "thinking"
	if n := len(events); streamed && n > 0 && events[n-1].Kind == event.Kind {
		events[n-1] = event
		return events
	}
	if len(events) == eventLimit {
		drop := 0
		latest := map[string]int{}
		for i, existing := range events {
			if existing.Kind == "response" || existing.Kind == "thinking" {
				latest[existing.Kind] = i
			}
		}
		for i, existing := range events {
			if (existing.Kind == "response" || existing.Kind == "thinking") && latest[existing.Kind] != i {
				drop = i
				break
			}
		}
		events = append(events[:drop], events[drop+1:]...)
	}
	return append(events, event)
}

// A pending turn waits for the prior use of the same provider session.
func (r *Runner) reserve(ctx context.Context, id string, req Request) error {
	if req.SessionID == "" {
		return ctx.Err()
	}
	key := req.Harness + "\x00" + req.SessionID
	for ctx.Err() == nil {
		r.mu.Lock()
		state := r.runs[id]
		if owner, ok := r.sessions[key]; ok && owner != state.owner {
			r.mu.Unlock()
			return &model.Error{Code: model.ErrValidation, Message: "This AI session belongs to another chat or project. Start a new chat to continue."}
		}
		other := r.active[key]
		if other == nil {
			r.active[key] = state
			r.sessions[key] = state.owner
			r.mu.Unlock()
			return nil
		}
		r.mu.Unlock()
		select {
		case <-other.done:
		case <-ctx.Done():
		}
	}
	return ctx.Err()
}

func (r *Runner) execute(ctx context.Context, path, id string, req Request) string {
	emit := func(e Event) { r.emit(id, e) }
	r.mu.Lock()
	idle := r.runs[id].idle
	r.mu.Unlock()
	idle.pause()
	err := r.reserve(ctx, id, req)
	idle.resume()
	if err != nil {
		var scopeErr *model.Error
		if errors.As(err, &scopeErr) {
			return scopeErr.Message
		}
		return ""
	}
	if ctx.Err() != nil {
		return ""
	}
	var access Access
	if req.SaveImage == nil {
		var revoke func()
		access, revoke = r.grant(req.grantContext(ctx), req.ReadOnly, req.attachmentFiles, emit)
		defer revoke()
	}
	input := attachmentPrompt(req.Prompt, req.attachmentFiles)
	if req.SessionID == "" && len(req.History) > 0 && req.SaveImage == nil {
		input = HistoryPrompt(req.History, input)
	}
	// temp holds the token-bearing configuration, never the vault.
	temp, err := os.MkdirTemp(r.dir, ".ai-run-")
	if err != nil {
		return "Could not prepare AI run"
	}
	defer os.RemoveAll(temp)
	dir := cmp.Or(req.Dir, temp)
	if req.Harness == "antigravity" {
		return executeAntigravity(ctx, path, dir, access, req, input, emit)
	}
	if req.Harness == "grok" {
		return executeGrok(ctx, path, dir, access, req, input, emit)
	}
	if req.Harness == "codex" && req.SaveImage == nil {
		return executeCodex(ctx, path, dir, access, req, input, emit)
	}
	var models []string
	if req.Model != "" && req.Model != "Default" {
		models = []string{"--model", req.Model}
	}
	var args []string
	provider := "Claude Code"
	switch req.Harness {
	case "codex":
		provider = "Codex"
		for _, file := range req.attachmentFiles {
			if file.Kind == "image" {
				models = append(models, "--image", file.Path)
			}
		}
		args = codexImageCommand(models)
		input = "Call the built-in image_generation tool to generate exactly one image from the following image prompt. Reply briefly when it completes.\n\n" + req.Prompt
	case "claude":
		args, err = claudeCommand(temp, access, req.SessionID, append(models, claudeEffort(req.Effort)...))
	}
	if err != nil {
		return "Could not prepare the AI configuration"
	}
	// The stream can end the process early, for example when Claude Code
	// reports that Edzet's MCP server failed to start.
	procCtx, stopProcess := context.WithCancel(ctx)
	defer stopProcess()
	cmd := exec.CommandContext(procCtx, path, args...)
	stopKill := configureProcess(cmd)
	defer stopKill()
	cmd.Dir = dir
	cmd.Env = childEnv()
	cmd.Stdin = strings.NewReader(input)
	stderr := &tailBuffer{limit: 4 << 10}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return "Could not start AI CLI"
	}
	stopReading := context.AfterFunc(procCtx, func() { _ = stdout.Close() })
	defer stopReading()
	emit(Event{Kind: "status", Status: "running"})
	stream := newStream(req.Harness, access.Token, emit)
	stream.stop = stopProcess
	var generated codexImageOutput
	if req.SaveImage != nil {
		stream.emit = func(event Event) {
			if event.Kind == "thinking" {
				emit(event)
			}
		}
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 16<<10), lineLimit)
	for scanner.Scan() {
		req.alive()
		stream.consume(scanner.Bytes())
		if req.SaveImage != nil {
			generated.consume(scanner.Bytes())
		}
	}
	if scanner.Err() != nil && procCtx.Err() == nil {
		_ = cmd.Cancel()
		_ = stdout.Close()
	}
	waitErr := cmd.Wait()
	stopKill()
	if stream.quota != nil {
		r.saveClaudeQuota(stream.quota, time.Now())
	}
	if ctx.Err() != nil {
		return ""
	}
	if waitErr != nil || scanner.Err() != nil || stream.failed ||
		(req.SaveImage == nil && stream.replyEmpty()) {
		// Prefer the provider's own error, refusal or truncation notice.
		if failure := stream.failure(provider); failure != "" {
			return failure
		}
		return cliFailure(provider, stderr, stream.redact)
	}
	if req.SaveImage != nil {
		return generated.save(ctx, req, emit)
	}
	stream.flush()
	return ""
}

// cliFailure explains a CLI that exited without a usable reply, adding the
// last line it wrote to stderr when there is one.
func cliFailure(provider string, stderr *tailBuffer, redact func(string) string) string {
	failure := provider + " returned no usable response. Check its installation and sign-in."
	if line := bounded(strings.Join(strings.Fields(redact(stripANSI(stderr.lastLine()))), " "), providerErrorLimit); line != "" {
		failure += " It reported: " + line
	}
	return failure
}

// configureProcess ends a cancelled CLI gracefully: SIGTERM lets Claude Code
// and Codex stop the turn and save the session, and the process group is
// force-killed before WaitDelay if it is still running so child processes are
// never orphaned. Call the returned cleanup function after cmd.Wait() so no
// stray SIGKILL timer fires.
func configureProcess(cmd *exec.Cmd) func() {
	setProcessGroup(cmd)
	var mu sync.Mutex
	var killTimer *time.Timer
	var done bool
	cmd.Cancel = func() error {
		mu.Lock()
		if done || cmd.Process == nil {
			mu.Unlock()
			return nil
		}
		pid := cmd.Process.Pid
		err := signalProcessGroup(pid, false)
		if killTimer == nil {
			killTimer = time.AfterFunc(1500*time.Millisecond, func() {
				mu.Lock()
				stillRunning := !done
				mu.Unlock()
				if stillRunning {
					_ = signalProcessGroup(pid, true)
					if cmd.Process != nil {
						_ = cmd.Process.Kill()
					}
				}
			})
		}
		mu.Unlock()
		return err
	}
	cmd.WaitDelay = 2 * time.Second
	return func() {
		mu.Lock()
		done = true
		if killTimer != nil {
			killTimer.Stop()
		}
		mu.Unlock()
	}
}

func childEnv() []string {
	allow := []string{"HOME", "PATH", "USER", "LOGNAME", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "SHELL", "TERM"}
	env := make([]string, 0, len(allow))
	for _, key := range allow {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return env
}

func (r *Runner) ReviewTarget(id string) (any, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.runs[id]
	if state == nil {
		return nil, &model.Error{Code: model.ErrNotFound, Message: "AI run not found"}
	}
	reviewable := state.Status == "done" || (state.Status == "cancelled" && strings.TrimSpace(state.Text) != "")
	if !reviewable || state.target == nil {
		return nil, &model.Error{Code: model.ErrValidation, Message: "a completed inline run is required"}
	}
	return state.target, nil
}
