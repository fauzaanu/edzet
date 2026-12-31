package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"edzet/internal/ai"
	"edzet/internal/chat"
	"edzet/internal/model"
	"edzet/internal/store"
)

const (
	// inlineResultBytes is how much of a result a status reply or the parent's
	// prompt carries before pointing at the full result.
	inlineResultBytes = 16 << 10
	// capabilitiesBudget keeps the capabilities reply under about 10 KB.
	capabilitiesBudget = 10 << 10
	cancelSettleWait   = 5 * time.Second
	recoveredFailure   = "Edzet closed before this sub-agent finished."
	// MaxBatchImages caps how many images a single batch image sub-agent task can generate.
	MaxBatchImages = 6
)

var (
	subagentRoles       = []string{"general", "research", "review", "image", "illustration"}
	defaultAspectRatios = []string{"1:1", "16:9", "4:5", "4:3"}
	markdownImageRe     = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)
)

// ChildRunner is what the sub-agent runtime needs of the AI runner.
type ChildRunner interface {
	ListHarnesses() []ai.Harness
	ListModels(ctx context.Context, harness string) []ai.Model
	Start(ai.Request) (string, error)
	Cancel(id string) error
	OnTerminal(func(ai.Terminal))
}

// TaskCaller is the run asking for a sub-agent, as its MCP grant describes it.
type TaskCaller struct {
	DelegationID    string // Server-generated task UUID from the observed MCP call.
	ThreadID, RunID string
	Depth           int
	Delegation      bool
	ReadOnly        bool
	LoadedSkills    []string
}

// ImageBatchItem describes one image in a batch image sub-agent task.
type ImageBatchItem struct {
	Name        string `json:"name" jsonschema:"Short identifier or filename slug for this image"`
	Prompt      string `json:"prompt" jsonschema:"Visual description for this image"`
	Aspect      string `json:"aspect,omitempty" jsonschema:"Aspect ratio such as 1:1, 16:9, 4:5, or 4:3"`
	Transparent bool   `json:"transparent,omitempty" jsonschema:"Request a transparent background when supported"`
}

// ImageBatchResult is the per-image outcome of a batch image sub-agent task.
type ImageBatchResult struct {
	Name     string `json:"name"`
	Path     string `json:"path,omitempty"`
	Markdown string `json:"markdown,omitempty"`
	Alt      string `json:"alt,omitempty"`
	Error    string `json:"error,omitempty"`
}

type DelegateRequest struct {
	Task            string
	Title           string
	Role            string
	Harness         string
	Model           string
	Effort          string
	Mode            string
	TimeoutMs       int
	ClientRequestID string
	Images          []ImageBatchItem
	Style           string
	Skills          []string
}

// TaskStatus is what a model reads about a task it started.
type TaskStatus struct {
	TaskID        string `json:"taskId"`
	ChildThreadID string `json:"childThreadId"`
	Title         string `json:"title"`
	Role          string `json:"role"`
	Harness       string `json:"harness"`
	Model         string `json:"model"`
	Status        string `json:"status"`
	WorkState     string `json:"workState"`
	Summary       string `json:"summary"`
	// Result is set when the result is handed over: on the first read after
	// the task settles, and whenever the full result is asked for.
	Result          string `json:"result,omitempty"`
	ResultTruncated bool   `json:"resultTruncated"`
	Error           string `json:"error"`
	Delivered       bool   `json:"delivered"`
	Duplicate       bool   `json:"duplicate,omitempty"`
	CreatedAt       string `json:"createdAt"`
	FinishedAt      string `json:"finishedAt,omitempty"`
}

type TaskCancel struct {
	TaskID    string `json:"taskId"`
	Status    string `json:"status"`
	Cancelled bool   `json:"cancelled"`
}

type CapabilityModel struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Image   bool     `json:"image,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
}

type CapabilityHarness struct {
	ID             string            `json:"id"`
	Label          string            `json:"label"`
	Available      bool              `json:"available"`
	Image          bool              `json:"image"`
	Vector         bool              `json:"vector"`
	BatchImages    bool              `json:"batchImages,omitempty"`
	MaxBatchImages int               `json:"maxBatchImages,omitempty"`
	AspectRatios   []string          `json:"aspectRatios,omitempty"`
	Transparent    bool              `json:"transparent,omitempty"`
	QuotaLeft      string            `json:"quotaLeft,omitempty"`
	Source         string            `json:"source"`
	Models         []CapabilityModel `json:"models"`
}

type CapabilityLimits struct {
	MaxDepth              int `json:"maxDepth"`
	MaxConcurrentChildren int `json:"maxConcurrentChildren"`
	MaxChildrenPerRoot    int `json:"maxChildrenPerRoot"`
	MaxTaskBytes          int `json:"maxTaskBytes"`
	MaxWaitMs             int `json:"maxWaitMs"`
}

type Capabilities struct {
	Harnesses []CapabilityHarness `json:"harnesses"`
	Limits    CapabilityLimits    `json:"limits"`
	Roles     []string            `json:"roles"`
	// Omitted counts the models left out to keep the reply small.
	Omitted int `json:"omitted,omitempty"`
}

// liveSubagent tracks one active sub-agent task from creation until it settles.
type liveSubagent struct {
	taskID      string
	runID       string
	started     chan struct{}
	startedOnce sync.Once
	done        chan struct{}
	doneOnce    sync.Once
	cancelStart context.CancelFunc
	batchCancel context.CancelFunc
	cancelled   bool
	cancelledBy string
	handoff     bool
}

func (l *liveSubagent) markStarted() {
	l.startedOnce.Do(func() { close(l.started) })
}

func (l *liveSubagent) markDone() {
	l.doneOnce.Do(func() { close(l.done) })
}

// Subagents starts and tracks the child runs a chat delegates to. A child is
// an ordinary run on any available harness, recorded as a sub-agent thread of
// the chat that started it.
type Subagents struct {
	chats  *Chats
	runner ChildRunner
	emit   func(chat.SubagentChanged)
	// prepare builds a child's run: its prompt, folder and image writers.
	prepare func(ctx context.Context, parent chat.Thread, role, task string, harness ai.Harness) (ai.Request, error)
	// onSettled tells the chat service that a task of a thread has a result
	// its parent has not seen.
	onSettled func(parentThreadID string)
	// enabledSkills optionally returns currently enabled skill names so
	// disabled skills are never passed to children.
	enabledSkills func() []string
	// quotaLeft optionally returns human-readable quota words for a harness.
	quotaLeft func(ctx context.Context, harnessID string) string

	// mu guards only the in-memory maps and liveSubagent state; never hold it
	// across SQLite calls, runner.Start, or event emissions.
	mu sync.Mutex
	// Discovered models are scoped to the calling run and shared by parallel delegates.
	discovered map[string]map[string][]ai.Model
	byRun      map[string]*liveSubagent
	batchRuns  map[string]chan ai.Terminal
	roleOf     map[string]string
	live       map[string]*liveSubagent
	waiting    map[string]int
}

// NewSubagents wires the runtime to the runner. emit may be nil.
func NewSubagents(chats *Chats, runner ChildRunner, emit func(chat.SubagentChanged)) *Subagents {
	s := &Subagents{
		discovered: make(map[string]map[string][]ai.Model),
		chats:      chats,
		runner:     runner,
		emit:       emit,
		byRun:      map[string]*liveSubagent{},
		batchRuns:  map[string]chan ai.Terminal{},
		roleOf:     map[string]string{},
		live:       map[string]*liveSubagent{},
		waiting:    map[string]int{},
	}
	runner.OnTerminal(s.settle)
	chats.beforeDelete = s.stopThread
	return s
}

// SetEnabledSkills supplies a lookup of currently enabled skill names.
func (s *Subagents) SetEnabledSkills(fn func() []string) { s.enabledSkills = fn }

// SetQuotaLookup supplies a human-readable quota string per harness.
func (s *Subagents) SetQuotaLookup(fn func(ctx context.Context, harnessID string) string) {
	s.quotaLeft = fn
}

func (s *Subagents) store() *store.Store { return s.chats.store() }

func (s *Subagents) limits(ctx context.Context) AgentSettings {
	if s != nil && s.chats != nil && s.chats.workspace != nil {
		return s.chats.workspace.AgentSettings(ctx)
	}
	return DefaultAgentSettings()
}

func storedRole(role string) string {
	if role == "illustration" {
		return "image"
	}
	return role
}

func (s *Subagents) withDisplayRoleLocked(task chat.Subagent) chat.Subagent {
	if r := s.roleOf[task.TaskID]; r != "" {
		task.Role = r
	}
	return task
}

func (s *Subagents) withDisplayRole(task chat.Subagent) chat.Subagent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.withDisplayRoleLocked(task)
}

func (s *Subagents) notify(task chat.Subagent) {
	if s.emit != nil {
		s.emit(chat.SubagentChanged{Subagent: s.withDisplayRole(task), UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)})
	}
}

// Recover settles the tasks a previous session left live. No run survives a
// restart, so it runs once at startup, before any run starts.
func (s *Subagents) Recover(ctx context.Context) (int, error) {
	return s.store().FailLiveChatSubagents(ctx, recoveredFailure)
}

// parent checks that the caller is a chat run allowed to manage sub-agents.
func (s *Subagents) parent(ctx context.Context, caller TaskCaller) (chat.Thread, error) {
	depthLimit := chat.Refuse(model.ErrValidation, chat.ReasonDepthLimit, "a sub-agent cannot start or manage other sub-agents")
	if caller.Depth >= chat.MaxDepth {
		return chat.Thread{}, depthLimit
	}
	notEnabled := chat.Refuse(model.ErrValidation, chat.ReasonNotEnabled, "sub-agents are not on for this run")
	if !caller.Delegation || caller.ThreadID == "" {
		return chat.Thread{}, notEnabled
	}
	thread, err := s.chats.GetThread(ctx, caller.ThreadID)
	if err != nil {
		return chat.Thread{}, err
	}
	if thread.Relation != chat.RelationChat || thread.Depth >= chat.MaxDepth {
		return chat.Thread{}, depthLimit
	}
	if !thread.SubagentsOn {
		return chat.Thread{}, notEnabled
	}
	return thread, nil
}

// owned loads a task the caller's thread started.
func (s *Subagents) owned(ctx context.Context, caller TaskCaller, taskID string) (chat.Subagent, error) {
	if _, err := s.parent(ctx, caller); err != nil {
		return chat.Subagent{}, err
	}
	task, err := s.store().GetChatSubagent(ctx, taskID)
	if errors.Is(err, model.ErrNotFound) || (err == nil && task.ParentThreadID != caller.ThreadID) {
		return chat.Subagent{}, chat.Refuse(model.ErrNotFound, chat.ReasonTaskNotFound, "this chat has no sub-agent task "+taskID)
	}
	return task, err
}

// reply describes a task to the model. A settled result is included when it
// is being handed over or asked for in full.
func reply(task chat.Subagent, hand, full bool) TaskStatus {
	status := TaskStatus{TaskID: task.TaskID, ChildThreadID: task.ChildThreadID, Title: task.Title, Role: task.Role, Harness: task.Harness,
		Model: task.Model, Status: task.Status, WorkState: task.WorkState, Summary: task.Summary, ResultTruncated: task.ResultTruncated,
		Error: task.Error, Delivered: task.Delivered, CreatedAt: task.CreatedAt, FinishedAt: task.FinishedAt}
	if task.Live() || !(hand || full) {
		return status
	}
	status.Result = task.Result
	if !full {
		var clipped bool
		status.Result, clipped = chat.Clip(task.Result, inlineResultBytes)
		status.ResultTruncated = status.ResultTruncated || clipped
	}
	status.Delivered = true
	return status
}

// cleanDelegateTask validates a DelegateRequest, supporting the illustration
// role and batch image tasks while honoring configured sub-agent wait timeouts.
func cleanDelegateTask(req DelegateRequest, cfg AgentSettings) (chat.Task, error) {
	role := strings.TrimSpace(req.Role)
	if role == "" {
		if len(req.Images) > 0 {
			role = "image"
		} else {
			role = "general"
		}
	}
	if !slices.Contains(subagentRoles, role) {
		return chat.Task{}, &model.Error{Code: model.ErrValidation, Message: "role must be general, research, review, image or illustration"}
	}
	taskText := req.Task
	if len(req.Images) > 0 {
		if role != "image" {
			return chat.Task{}, &model.Error{Code: model.ErrValidation, Message: "images is only supported for role \"image\""}
		}
		if len(req.Images) > MaxBatchImages {
			return chat.Task{}, &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf("at most %d images per batch task", MaxBatchImages)}
		}
		names := make([]string, 0, len(req.Images))
		for i, item := range req.Images {
			if strings.TrimSpace(item.Prompt) == "" || !utf8.ValidString(item.Prompt) {
				return chat.Task{}, &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf("images[%d].prompt is required", i)}
			}
			label := strings.TrimSpace(item.Name)
			if label == "" {
				label = fmt.Sprintf("image-%d", i+1)
			}
			names = append(names, label)
		}
		if strings.TrimSpace(taskText) == "" {
			taskText = fmt.Sprintf("Generate %d images: %s", len(req.Images), strings.Join(names, ", "))
		}
	}
	defaultWait := cfg.SubagentDefaultWaitMs
	if defaultWait <= 0 {
		defaultWait = chat.DefaultWaitMs
	}
	maxWait := max(cfg.SubagentMaxWaitMs, defaultWait)
	if maxWait <= 0 {
		maxWait = chat.MaxWaitMs
	}
	timeoutMs := req.TimeoutMs
	if timeoutMs == 0 {
		timeoutMs = defaultWait
	}
	if timeoutMs < 1000 || timeoutMs > maxWait {
		return chat.Task{}, &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf("timeoutMs must be 1000 to %d", maxWait)}
	}
	// Validate via chat.CleanTask using "general" as a stand-in for "illustration"
	// and chat.DefaultWaitMs for timeout so every other limit stays identical.
	checkRole := role
	if role == "illustration" {
		checkRole = "general"
	}
	cleaned, err := chat.CleanTask(chat.Task{
		Text:            taskText,
		Title:           req.Title,
		Role:            checkRole,
		Mode:            req.Mode,
		ClientRequestID: req.ClientRequestID,
		TimeoutMs:       chat.DefaultWaitMs,
	})
	if err != nil {
		return chat.Task{}, err
	}
	cleaned.Role = role
	cleaned.TimeoutMs = timeoutMs
	return cleaned, nil
}

// filterChildSkills intersects requested skills with the parent run's loaded
// skills (and optionally currently enabled skills). Image children always get
// zero skills.
func filterChildSkills(role string, requested, parentLoaded, enabled []string) []string {
	if role == "image" || len(requested) == 0 || len(parentLoaded) == 0 {
		return nil
	}
	allowed := make(map[string]bool, len(parentLoaded))
	for _, name := range parentLoaded {
		if name != "" {
			allowed[name] = true
		}
	}
	var enabledSet map[string]bool
	if enabled != nil {
		enabledSet = make(map[string]bool, len(enabled))
		for _, name := range enabled {
			enabledSet[name] = true
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, name := range requested {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] || !allowed[name] {
			continue
		}
		if enabledSet != nil && !enabledSet[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func harnessSupportsImage(h ai.Harness) bool {
	return h.Image || h.ID == "codex"
}

func buildImagePrompt(item ImageBatchItem, style string) string {
	var parts []string
	if s := strings.TrimSpace(style); s != "" {
		parts = append(parts, "Visual style: "+s+". Do not include any text, letters, words, watermarks, or logos inside the image.")
	} else {
		parts = append(parts, "Do not include any text, letters, words, watermarks, or logos inside the image.")
	}
	parts = append(parts, strings.TrimSpace(item.Prompt))
	if aspect := strings.TrimSpace(item.Aspect); aspect != "" {
		parts = append(parts, "Aspect ratio: "+aspect+".")
	}
	if item.Transparent {
		parts = append(parts, "Use a clean transparent background.")
	}
	return strings.Join(parts, "\n")
}

const illustrationGuidance = "Design a crisp, clean vector SVG illustration or diagram matching the requested theme colors. " +
	"Rules: use valid standalone <svg> with an explicit viewBox, use NO external URLs or remote fonts/images, " +
	"save the SVG file into the vault assets/ folder using Edzet's media/attachment tool, " +
	"and return a JSON object {\"name\", \"path\", \"markdown\", \"alt\"} in your final reply.\n\n"

// Delegate starts one child run for a chat. In wait mode it blocks until the
// child settles or the timeout passes. A timeout never cancels the child.
func (s *Subagents) Delegate(ctx context.Context, caller TaskCaller, req DelegateRequest) (TaskStatus, error) {
	parent, err := s.parent(ctx, caller)
	if err != nil {
		return TaskStatus{}, err
	}
	if caller.ReadOnly {
		return TaskStatus{}, chat.Refuse(model.ErrValidation, chat.ReasonReadOnly, "a read-only run cannot start sub-agents")
	}
	cfg := s.limits(ctx)
	cleaned, err := cleanDelegateTask(req, cfg)
	if err != nil {
		return TaskStatus{}, err
	}
	// A repeated request is answered before anything is checked or built.
	if cleaned.ClientRequestID != "" {
		if existing, found, err := s.store().ChatSubagentByRequest(ctx, parent.ID, cleaned.ClientRequestID); err != nil {
			return TaskStatus{}, err
		} else if found {
			status := reply(existing, false, false)
			status.Duplicate = true
			return status, nil
		}
	}
	var enabled []string
	if s.enabledSkills != nil {
		enabled = s.enabledSkills()
	}
	childSkills := filterChildSkills(cleaned.Role, req.Skills, caller.LoadedSkills, enabled)

	harness, modelID, err := s.resolveHarness(ctx, caller.RunID, parent, cleaned.Role, req)
	if err != nil {
		return TaskStatus{}, err
	}
	if cleaned.Role == "image" && len(req.Images) > 0 {
		task, duplicate, err := s.startImageBatch(ctx, caller, parent, cleaned, harness, modelID, req)
		if err != nil {
			return TaskStatus{}, err
		}
		if duplicate {
			status := reply(task, false, false)
			status.Duplicate = true
			return status, nil
		}
		s.notify(task)
		if cleaned.Mode != chat.ModeWait {
			return reply(task, false, false), nil
		}
		return s.await(ctx, task.TaskID, time.Duration(cleaned.TimeoutMs)*time.Millisecond)
	}
	run, err := s.buildRun(ctx, parent, cleaned, harness, modelID, req.Effort, childSkills)
	if err != nil {
		return TaskStatus{}, err
	}
	task, duplicate, err := s.start(ctx, caller, parent, cleaned, run, childSkills)
	if err != nil {
		return TaskStatus{}, err
	}
	if duplicate {
		status := reply(task, false, false)
		status.Duplicate = true
		return status, nil
	}
	s.notify(task)
	if cleaned.Mode != chat.ModeWait {
		return reply(task, false, false), nil
	}
	return s.await(ctx, task.TaskID, time.Duration(cleaned.TimeoutMs)*time.Millisecond)
}

func (s *Subagents) resolveHarness(ctx context.Context, runID string, parent chat.Thread, role string, req DelegateRequest) (ai.Harness, string, error) {
	harnessID := strings.TrimSpace(req.Harness)
	modelID := strings.TrimSpace(req.Model)
	if (req.Model != "" && modelID == "") || (req.Harness != "" && harnessID == "") {
		return ai.Harness{}, "", chat.Refuse(model.ErrValidation, chat.ReasonModelInvalid, "target ids cannot be whitespace")
	}
	if harnessID == "" {
		harnessID = parent.Harness
		if modelID == "" {
			modelID = parent.Model
		}
	}
	if !chat.ValidHarness(harnessID) || !ai.ValidEffort(req.Effort) || len(modelID) > 200 {
		return ai.Harness{}, "", chat.Refuse(model.ErrValidation, chat.ReasonModelInvalid, "invalid target harness, model or effort")
	}
	var harness ai.Harness
	var imageCapable []string
	for _, item := range s.runner.ListHarnesses() {
		if item.Available && harnessSupportsImage(item) {
			imageCapable = append(imageCapable, item.ID)
		}
		if item.ID == harnessID {
			harness = item
		}
	}
	if !harness.Available {
		return ai.Harness{}, "", chat.Refuse(model.ErrUnavailable, chat.ReasonProviderUnavailable,
			"AI provider "+harnessID+" is not available; list the providers with edzet_orchestrator_capabilities")
	}
	if role == "image" && !harnessSupportsImage(harness) {
		hint := "use role \"illustration\" for a vector SVG fallback"
		if len(imageCapable) > 0 {
			hint = "use an image-capable provider (" + strings.Join(imageCapable, ", ") + ") or role \"illustration\" for a vector SVG fallback"
		}
		return ai.Harness{}, "", chat.Refuse(model.ErrValidation, chat.ReasonProviderUnavailable,
			harness.ID+" cannot generate images; "+hint)
	}
	if modelID != "" && modelID != "Default" {
		invalid := func(message string) (ai.Harness, string, error) {
			return ai.Harness{}, "", chat.Refuse(model.ErrValidation, chat.ReasonModelInvalid, message+". Use edzet_orchestrator_capabilities with query and copy the exact harness and model ids")
		}
		if !ai.ValidModelID(modelID, harness.Source == "plugin") {
			return invalid("Invalid model id")
		}
		// An omitted target can reuse the running parent's model even if
		// the provider cannot enumerate it. Never replace it with a default.
		if req.Model != "" || req.Effort != "" {
			s.mu.Lock()
			models, found := s.discovered[runID][harness.ID]
			s.mu.Unlock()
			if !found {
				models = s.runner.ListModels(ctx, harness.ID)
				if runID != "" && ctx.Err() == nil {
					s.mu.Lock()
					if s.discovered[runID] == nil {
						s.discovered[runID] = make(map[string][]ai.Model)
					}
					s.discovered[runID][harness.ID] = models
					s.mu.Unlock()
				}
			}
			i := slices.IndexFunc(models, func(m ai.Model) bool { return m.ID == modelID })
			if i < 0 {
				return invalid("Model id is not listed for this provider")
			}
			if models[i].ImageOnly && role != "image" {
				return invalid("This model only generates images")
			}
			if req.Effort != "" && !slices.Contains(models[i].Efforts, req.Effort) {
				return invalid("Unsupported effort for this model")
			}
		}
	}
	if s.prepare == nil {
		return ai.Harness{}, "", chat.Refuse(model.ErrUnavailable, chat.ReasonProviderUnavailable, "sub-agents are not available")
	}
	return harness, modelID, nil
}

func (s *Subagents) buildRun(ctx context.Context, parent chat.Thread, cleaned chat.Task, harness ai.Harness, modelID, effort string, childSkills []string) (ai.Request, error) {
	taskText := cleaned.Text
	if cleaned.Role == "illustration" {
		taskText = illustrationGuidance + taskText
	}
	run, err := s.prepare(ctx, parent, cleaned.Role, taskText, harness)
	if err != nil {
		return ai.Request{}, err
	}
	run.Harness, run.Model, run.Effort = harness.ID, modelID, effort
	run.Depth, run.Delegation, run.SessionID, run.History = 1, false, "", nil
	if cleaned.Role == "image" {
		run.SkillMode = ai.SkillModeManual
		run.AllowedSkills = nil
	} else if len(childSkills) > 0 {
		run.AllowedSkills = slices.Clone(childSkills)
	}
	return run, nil
}

// start records the task and its child thread, and starts the child run
// without holding s.mu across SQLite, runner startup, or event emissions.
func (s *Subagents) start(ctx context.Context, caller TaskCaller, parent chat.Thread, cleaned chat.Task, run ai.Request, childSkills []string) (chat.Subagent, bool, error) {
	harnessID, modelID, effort := run.Harness, run.Model, run.Effort
	skillsSlice := []string{}
	if len(childSkills) > 0 {
		skillsSlice = slices.Clone(childSkills)
	}
	var (
		task      chat.Subagent
		child     chat.Thread
		duplicate bool
	)
	err := s.store().Atomic(ctx, func(tx *store.Store) error {
		if cleaned.ClientRequestID != "" {
			existing, found, err := tx.ChatSubagentByRequest(ctx, parent.ID, cleaned.ClientRequestID)
			if err != nil {
				return err
			}
			if found {
				task, duplicate = existing, true
				return nil
			}
		}
		live, total, err := tx.CountChatSubagents(ctx, parent.ID)
		if err != nil {
			return err
		}
		cfg := s.limits(ctx)
		if live >= cfg.MaxConcurrentSubagents {
			return chat.Refuse(model.ErrValidation, chat.ReasonLimitReached, fmt.Sprintf("%d sub-agents of this chat are still running; wait for one to finish", cfg.MaxConcurrentSubagents))
		}
		if total >= cfg.MaxSubagentsPerChat {
			return chat.Refuse(model.ErrValidation, chat.ReasonLimitReached, fmt.Sprintf("this chat has started its %d sub-agents", cfg.MaxSubagentsPerChat))
		}
		child, err = tx.CreateChatThread(ctx, chat.Thread{ProjectID: parent.ProjectID, DocumentID: parent.DocumentID, ParentThreadID: parent.ID,
			Title: cleaned.Title, SkillMode: ai.SkillModeManual, SkillNames: &skillsSlice, Harness: harnessID, Model: modelID, Effort: effort})
		if err != nil {
			return err
		}
		task, err = tx.CreateChatSubagent(ctx, chat.Subagent{TaskID: caller.DelegationID, ParentThreadID: parent.ID, ChildThreadID: child.ID, ParentRunID: caller.RunID,
			ClientRequestID: cleaned.ClientRequestID, Role: storedRole(cleaned.Role), Mode: cleaned.Mode, Title: cleaned.Title, Task: cleaned.Text,
			Harness: harnessID, Model: modelID, Effort: effort})
		return err
	})
	if err != nil {
		return chat.Subagent{}, false, err
	}
	if duplicate {
		return s.withDisplayRole(task), true, nil
	}

	startCtx, cancelStart := context.WithCancel(ctx)
	entry := &liveSubagent{
		taskID:      task.TaskID,
		started:     make(chan struct{}),
		done:        make(chan struct{}),
		cancelStart: cancelStart,
	}
	s.mu.Lock()
	if cleaned.Role != storedRole(cleaned.Role) {
		if len(s.roleOf) >= 256 {
			clear(s.roleOf)
		}
		s.roleOf[task.TaskID] = cleaned.Role
	}
	s.live[task.TaskID] = entry
	if cleaned.Mode == chat.ModeWait {
		s.waiting[task.TaskID]++
	}
	s.mu.Unlock()

	cleanupWait := func() {
		if cleaned.Mode == chat.ModeWait {
			s.mu.Lock()
			if s.waiting[task.TaskID]--; s.waiting[task.TaskID] <= 0 {
				delete(s.waiting, task.TaskID)
			}
			s.mu.Unlock()
		}
	}

	s.chats.changed(child, "created", "")
	run.ThreadID = child.ID
	run.ParentThreadID = parent.ID
	run.ParentRunID = caller.RunID
	if cleaned.Title != "" {
		run.PromptSummary = summarizePrompt(cleaned.Title)
	} else if run.PromptSummary == "" {
		run.PromptSummary = summarizePrompt(cleaned.Text)
	}
	run.StartCtx = startCtx

	var registered atomic.Bool
	registerRun := func(runID string) {
		if !registered.CompareAndSwap(false, true) {
			return
		}
		s.mu.Lock()
		entry.runID = runID
		s.byRun[runID] = entry
		alreadyCancelled := entry.cancelled
		s.mu.Unlock()
		if alreadyCancelled {
			_ = s.runner.Cancel(runID)
		}
	}
	run.OnStart = registerRun

	s.mu.Lock()
	preCancelled := entry.cancelled
	preCancelledBy := entry.cancelledBy
	s.mu.Unlock()
	if preCancelled {
		cancelStart()
		return s.finishCancelledStart(context.WithoutCancel(ctx), task.TaskID, preCancelledBy, entry)
	}

	runID, err := s.runner.Start(run)
	cancelStart()
	s.mu.Lock()
	entry.cancelStart = nil
	wasCancelled := entry.cancelled
	cancelledBy := entry.cancelledBy
	s.mu.Unlock()
	if err != nil {
		if wasCancelled {
			return s.finishCancelledStart(context.WithoutCancel(ctx), task.TaskID, cancelledBy, entry)
		}
		cleanupWait()
		s.mu.Lock()
		if s.live[task.TaskID] == entry {
			delete(s.live, task.TaskID)
		}
		s.mu.Unlock()
		entry.markStarted()
		message, _ := chat.Clip(err.Error(), chat.MaxSummaryBytes)
		if _, finishErr := s.store().FinishChatSubagent(ctx, task.TaskID, chat.StatusFailed, "", false, message, true); finishErr == nil {
			if failed, getErr := s.store().GetChatSubagent(ctx, task.TaskID); getErr == nil {
				s.notify(failed)
			}
		}
		entry.markDone()
		reason, code := chat.ReasonProviderUnavailable, model.ErrUnavailable
		if errors.Is(err, model.ErrValidation) {
			reason, code = chat.ReasonModelInvalid, model.ErrValidation
		}
		return chat.Subagent{}, false, chat.Refuse(code, reason, "the sub-agent did not start: "+message)
	}
	registerRun(runID)

	if err := s.store().StartChatSubagent(ctx, task.TaskID, runID); err != nil {
		_ = s.runner.Cancel(runID)
		cleanupWait()
		s.mu.Lock()
		delete(s.byRun, runID)
		if s.live[task.TaskID] == entry {
			delete(s.live, task.TaskID)
		}
		s.mu.Unlock()
		entry.markStarted()
		entry.markDone()
		return chat.Subagent{}, false, err
	}
	_ = s.chats.appendMessages(ctx, child.ID, runID, chat.Message{Role: "user", Text: cleaned.Text, RunID: runID})
	entry.markStarted()

	task, err = s.store().GetChatSubagent(ctx, task.TaskID)
	return s.withDisplayRole(task), false, err
}

func (s *Subagents) finishCancelledStart(ctx context.Context, taskID, by string, entry *liveSubagent) (chat.Subagent, bool, error) {
	finishCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	s.mu.Lock()
	waiting := s.waiting[taskID] > 0
	if waiting {
		entry.handoff = true
	}
	s.mu.Unlock()
	delivered := waiting || by == chat.CancelledByAgent
	settled, err := s.store().FinishChatSubagent(finishCtx, taskID, chat.StatusCancelled, "", false, "", delivered)
	s.mu.Lock()
	if s.live[taskID] == entry {
		delete(s.live, taskID)
	}
	s.mu.Unlock()
	entry.markStarted()
	entry.markDone()
	if err != nil {
		return chat.Subagent{}, false, err
	}
	updated, err := s.store().GetChatSubagent(finishCtx, taskID)
	if err != nil {
		return chat.Subagent{}, false, err
	}
	if settled {
		s.notify(updated)
	}
	return s.withDisplayRole(updated), false, nil
}

func (s *Subagents) startImageBatch(ctx context.Context, caller TaskCaller, parent chat.Thread, cleaned chat.Task, harness ai.Harness, modelID string, req DelegateRequest) (chat.Subagent, bool, error) {
	var (
		task      chat.Subagent
		child     chat.Thread
		duplicate bool
	)
	err := s.store().Atomic(ctx, func(tx *store.Store) error {
		if cleaned.ClientRequestID != "" {
			existing, found, err := tx.ChatSubagentByRequest(ctx, parent.ID, cleaned.ClientRequestID)
			if err != nil {
				return err
			}
			if found {
				task, duplicate = existing, true
				return nil
			}
		}
		live, total, err := tx.CountChatSubagents(ctx, parent.ID)
		if err != nil {
			return err
		}
		cfg := s.limits(ctx)
		if live >= cfg.MaxConcurrentSubagents {
			return chat.Refuse(model.ErrValidation, chat.ReasonLimitReached, fmt.Sprintf("%d sub-agents of this chat are still running; wait for one to finish", cfg.MaxConcurrentSubagents))
		}
		if total >= cfg.MaxSubagentsPerChat {
			return chat.Refuse(model.ErrValidation, chat.ReasonLimitReached, fmt.Sprintf("this chat has started its %d sub-agents", cfg.MaxSubagentsPerChat))
		}
		child, err = tx.CreateChatThread(ctx, chat.Thread{ProjectID: parent.ProjectID, DocumentID: parent.DocumentID, ParentThreadID: parent.ID,
			Title: cleaned.Title, SkillMode: ai.SkillModeManual, SkillNames: &[]string{}, Harness: harness.ID, Model: modelID, Effort: req.Effort})
		if err != nil {
			return err
		}
		task, err = tx.CreateChatSubagent(ctx, chat.Subagent{TaskID: caller.DelegationID, ParentThreadID: parent.ID, ChildThreadID: child.ID, ParentRunID: caller.RunID,
			ClientRequestID: cleaned.ClientRequestID, Role: cleaned.Role, Mode: cleaned.Mode, Title: cleaned.Title, Task: cleaned.Text,
			Harness: harness.ID, Model: modelID, Effort: req.Effort})
		return err
	})
	if err != nil {
		return chat.Subagent{}, false, err
	}
	if duplicate {
		return task, true, nil
	}

	batchCtx, cancel := context.WithCancel(context.Background())
	batchRunID := "batch-" + task.TaskID
	entry := &liveSubagent{
		taskID:      task.TaskID,
		runID:       batchRunID,
		started:     make(chan struct{}),
		done:        make(chan struct{}),
		batchCancel: cancel,
	}
	entry.markStarted()
	s.mu.Lock()
	s.live[task.TaskID] = entry
	if cleaned.Mode == chat.ModeWait {
		s.waiting[task.TaskID]++
	}
	s.mu.Unlock()

	s.chats.changed(child, "created", "")
	if err := s.store().StartChatSubagent(ctx, task.TaskID, batchRunID); err != nil {
		cancel()
		s.mu.Lock()
		if s.live[task.TaskID] == entry {
			delete(s.live, task.TaskID)
		}
		if cleaned.Mode == chat.ModeWait {
			if s.waiting[task.TaskID]--; s.waiting[task.TaskID] <= 0 {
				delete(s.waiting, task.TaskID)
			}
		}
		s.mu.Unlock()
		entry.markDone()
		return chat.Subagent{}, false, err
	}
	_ = s.chats.appendMessages(ctx, child.ID, batchRunID, chat.Message{Role: "user", Text: cleaned.Text, RunID: batchRunID})
	task, err = s.store().GetChatSubagent(ctx, task.TaskID)
	if err != nil {
		cancel()
		s.mu.Lock()
		if s.live[task.TaskID] == entry {
			delete(s.live, task.TaskID)
		}
		if cleaned.Mode == chat.ModeWait {
			if s.waiting[task.TaskID]--; s.waiting[task.TaskID] <= 0 {
				delete(s.waiting, task.TaskID)
			}
		}
		s.mu.Unlock()
		entry.markDone()
		return chat.Subagent{}, false, err
	}
	go s.runImageBatch(batchCtx, parent, child, task, entry, harness, modelID, req)
	return task, false, nil
}

func parseImageMarkdown(text string) (path, markdown, alt string) {
	trimmed := strings.TrimSpace(text)
	if m := markdownImageRe.FindStringSubmatch(trimmed); len(m) == 3 {
		return m[2], m[0], m[1]
	}
	return "", trimmed, ""
}

const maxImageBatchConcurrency = 3

func (s *Subagents) runImageBatch(ctx context.Context, parent, child chat.Thread, task chat.Subagent, entry *liveSubagent, harness ai.Harness, modelID string, req DelegateRequest) {
	results := make([]ImageBatchResult, len(req.Images))
	var succeeded atomic.Int64
	workers := min(maxImageBatchConcurrency, len(req.Images))
	if workers > 0 {
		jobs := make(chan int, len(req.Images))
		for i := range req.Images {
			jobs <- i
		}
		close(jobs)

		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					item := req.Images[i]
					name := strings.TrimSpace(item.Name)
					if name == "" {
						name = fmt.Sprintf("image-%d", i+1)
					}
					if ctx.Err() != nil {
						results[i] = ImageBatchResult{Name: name, Error: "cancelled"}
						continue
					}
					prompt := buildImagePrompt(item, req.Style)
					run, err := s.prepare(ctx, parent, "image", prompt, harness)
					if err != nil {
						results[i] = ImageBatchResult{Name: name, Error: err.Error()}
						continue
					}
					run.Harness, run.Model, run.Effort = harness.ID, modelID, req.Effort
					run.Depth, run.Delegation, run.SessionID, run.History = 1, false, "", nil
					run.SkillMode, run.AllowedSkills, run.ThreadID = ai.SkillModeManual, nil, child.ID
					run.StartCtx = ctx

					doneCh := make(chan ai.Terminal, 1)
					var registered atomic.Bool
					registerBatch := func(runID string) {
						if !registered.CompareAndSwap(false, true) {
							return
						}
						s.mu.Lock()
						s.batchRuns[runID] = doneCh
						s.mu.Unlock()
					}
					run.OnStart = registerBatch
					runID, startErr := s.runner.Start(run)
					if startErr != nil {
						results[i] = ImageBatchResult{Name: name, Error: startErr.Error()}
						continue
					}
					registerBatch(runID)

					var ended ai.Terminal
					select {
					case ended = <-doneCh:
					case <-ctx.Done():
						_ = s.runner.Cancel(runID)
						ended = <-doneCh
					}
					if ended.Run.Status != chat.StatusDone {
						errMsg := strings.TrimSpace(ended.Error)
						if errMsg == "" {
							errMsg = "image generation " + ended.Run.Status
						}
						results[i] = ImageBatchResult{Name: name, Error: errMsg}
						continue
					}
					imgPath, md, alt := parseImageMarkdown(ended.Run.Text)
					if alt == "" {
						alt = name
					}
					results[i] = ImageBatchResult{Name: name, Path: imgPath, Markdown: md, Alt: alt}
					succeeded.Add(1)
				}
			}()
		}
		wg.Wait()
	}

	okCount := int(succeeded.Load())
	payload, _ := json.Marshal(results)
	summary := fmt.Sprintf("Generated %d of %d images.\n\n```json\n%s\n```", okCount, len(results), string(payload))
	status := chat.StatusDone
	failure := ""
	if ctx.Err() != nil {
		status = chat.StatusCancelled
	} else if okCount == 0 && len(results) > 0 {
		status = chat.StatusFailed
		failure = "all images in the batch failed"
	}

	finishCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	current, err := s.store().GetChatSubagent(finishCtx, task.TaskID)
	settled := false
	if err == nil {
		clipped, truncated := chat.Clip(summary, chat.MaxResultBytes)
		s.mu.Lock()
		waiting := s.waiting[task.TaskID] > 0
		if waiting {
			entry.handoff = true
		}
		cancelledBy := cmp.Or(current.CancelledBy, entry.cancelledBy)
		s.mu.Unlock()
		delivered := waiting || cancelledBy == chat.CancelledByAgent
		settled, err = s.store().FinishChatSubagent(finishCtx, task.TaskID, status, clipped, truncated, failure, delivered)
	}
	s.mu.Lock()
	if s.live[task.TaskID] == entry {
		delete(s.live, task.TaskID)
	}
	s.mu.Unlock()
	if err != nil || !settled {
		entry.markDone()
		return
	}
	_ = s.chats.appendMessages(finishCtx, child.ID, task.ChildRunID, chat.Message{
		Role: "assistant", Text: summary, Harness: harness.ID, Model: modelID, Effort: req.Effort,
		RunID: task.ChildRunID, Status: status, Error: failure,
	})
	updated, getErr := s.store().GetChatSubagent(finishCtx, task.TaskID)
	entry.markDone()
	if getErr == nil {
		s.notify(updated)
		if !updated.Delivered && s.onSettled != nil {
			s.onSettled(updated.ParentThreadID)
		}
	}
}

// await blocks a wait-mode call. The caller was counted as waiting when the
// task started, so a result that arrives meanwhile is handed to it and not to
// a wake-up of the parent.
func (s *Subagents) await(ctx context.Context, taskID string, timeout time.Duration) (TaskStatus, error) {
	s.mu.Lock()
	entry := s.live[taskID]
	var done chan struct{}
	if entry != nil {
		done = entry.done
	}
	s.mu.Unlock()
	// Reply before the transport gives up on the call.
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline)-2*time.Second)
	}
	if done != nil && timeout > 0 {
		timer := time.NewTimer(timeout)
		select {
		case <-done:
		case <-timer.C:
		case <-ctx.Done():
		}
		timer.Stop()
	}
	// The request may have ended; the task still has to be accounted for.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	s.mu.Lock()
	handoff := entry != nil && entry.handoff
	if !handoff {
		if s.waiting[taskID]--; s.waiting[taskID] <= 0 {
			delete(s.waiting, taskID)
		}
	}
	s.mu.Unlock()
	if handoff && done != nil {
		// settle already committed to handing off the result; wait for the DB write.
		select {
		case <-done:
		case <-ctx.Done():
		}
		s.mu.Lock()
		if s.waiting[taskID]--; s.waiting[taskID] <= 0 {
			delete(s.waiting, taskID)
		}
		s.mu.Unlock()
	}
	task, err := s.store().GetChatSubagent(ctx, taskID)
	if err != nil {
		return TaskStatus{}, err
	}
	if !task.Live() && !task.Delivered {
		if _, err := s.store().MarkChatSubagentsDelivered(ctx, taskID); err != nil {
			return TaskStatus{}, err
		}
		task.Delivered = true
		s.notify(task)
	}
	return reply(s.withDisplayRole(task), true, false), nil
}

// settle records the end of a child run. It is the runner's terminal observer.
func (s *Subagents) settle(ended ai.Terminal) {
	s.mu.Lock()
	delete(s.discovered, ended.Run.RunID)
	if ch, ok := s.batchRuns[ended.Run.RunID]; ok {
		delete(s.batchRuns, ended.Run.RunID)
		s.mu.Unlock()
		ch <- ended
		return
	}
	entry, ok := s.byRun[ended.Run.RunID]
	if !ok {
		s.mu.Unlock()
		return
	}
	delete(s.byRun, ended.Run.RunID)
	s.mu.Unlock()

	// Wait for StartChatSubagent and the initial user message to commit before
	// finishing the task and appending the assistant reply.
	<-entry.started

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	taskID := entry.taskID
	task, err := s.store().GetChatSubagent(ctx, taskID)
	settled := false
	if err == nil {
		result, truncated := chat.Clip(ended.Run.Text, chat.MaxResultBytes)
		failure := ""
		if ended.Run.Status == chat.StatusFailed {
			failure, _ = chat.Clip(activityRedactor(ended.Error), chat.MaxSummaryBytes)
		}
		// A caller blocked in wait mode takes the result itself, and an agent
		// that cancelled its own task already knows.
		s.mu.Lock()
		waiting := s.waiting[taskID] > 0
		if waiting {
			entry.handoff = true
		}
		cancelledBy := cmp.Or(task.CancelledBy, entry.cancelledBy)
		s.mu.Unlock()
		delivered := waiting || cancelledBy == chat.CancelledByAgent
		settled, err = s.store().FinishChatSubagent(ctx, taskID, ended.Run.Status, result, truncated, failure, delivered)
	}
	s.mu.Lock()
	if s.live[taskID] == entry {
		delete(s.live, taskID)
	}
	s.mu.Unlock()
	if err != nil || !settled {
		entry.markDone()
		// The chat was deleted or the task was already settled while running.
		return
	}
	_ = s.chats.appendMessages(ctx, task.ChildThreadID, ended.Run.RunID, replyMessage(ended, task.Model, task.Effort, ""))
	task, err = s.store().GetChatSubagent(ctx, taskID)
	entry.markDone()
	if err != nil {
		return
	}
	s.notify(task)
	if !task.Delivered && s.onSettled != nil {
		s.onSettled(task.ParentThreadID)
	}
}

// Status reports a task to the chat that started it. Reading a settled result
// marks it delivered, so the parent is not woken for it again.
func (s *Subagents) Status(ctx context.Context, caller TaskCaller, taskID string, full bool) (TaskStatus, error) {
	task, err := s.owned(ctx, caller, taskID)
	if err != nil {
		return TaskStatus{}, err
	}
	hand := !task.Live() && !task.Delivered
	if hand {
		if _, err := s.store().MarkChatSubagentsDelivered(ctx, taskID); err != nil {
			return TaskStatus{}, err
		}
		delivered := task
		delivered.Delivered = true
		s.notify(delivered)
	}
	return reply(s.withDisplayRole(task), hand, full), nil
}

// Cancel stops a task for the chat that started it.
func (s *Subagents) Cancel(ctx context.Context, caller TaskCaller, taskID string) (TaskCancel, error) {
	task, err := s.owned(ctx, caller, taskID)
	if err != nil {
		return TaskCancel{}, err
	}
	if caller.ReadOnly {
		return TaskCancel{}, chat.Refuse(model.ErrValidation, chat.ReasonReadOnly, "a read-only run cannot cancel sub-agents")
	}
	task, err = s.cancel(ctx, task, chat.CancelledByAgent)
	return TaskCancel{TaskID: task.TaskID, Status: task.Status, Cancelled: task.Status == chat.StatusCancelled && task.CancelledBy != ""}, err
}

// CancelByUser stops a task from the desktop. The parent chat is not woken
// for a task its user cancelled.
func (s *Subagents) CancelByUser(ctx context.Context, taskID string) (chat.Subagent, error) {
	task, err := s.store().GetChatSubagent(ctx, taskID)
	if err != nil {
		return task, err
	}
	return s.cancel(ctx, task, chat.CancelledByUser)
}

func (s *Subagents) cancel(ctx context.Context, task chat.Subagent, by string) (chat.Subagent, error) {
	if !task.Live() {
		return s.withDisplayRole(task), nil
	}
	if err := s.store().SetChatSubagentCancelledBy(ctx, task.TaskID, by); err != nil {
		return s.withDisplayRole(task), err
	}
	s.mu.Lock()
	entry := s.live[task.TaskID]
	var (
		done        chan struct{}
		runID       string
		cancelStart context.CancelFunc
		batchCancel context.CancelFunc
	)
	if entry != nil {
		entry.cancelled = true
		if entry.cancelledBy == "" {
			entry.cancelledBy = by
		}
		done = entry.done
		runID = entry.runID
		cancelStart = entry.cancelStart
		batchCancel = entry.batchCancel
	}
	s.mu.Unlock()

	if runID == "" {
		runID = task.ChildRunID
	}
	if cancelStart != nil {
		cancelStart()
	}
	var cancelErr error
	if batchCancel != nil {
		batchCancel()
	} else if runID != "" {
		cancelErr = s.runner.Cancel(runID)
	}

	// If no live handle exists (orphaned DB row) or the runner no longer tracks
	// the run and nothing is starting it, settle it directly so cancel never fails
	// on a stuck live task.
	if entry == nil || (batchCancel == nil && cancelStart == nil && runID != "" && cancelErr != nil) {
		if entry != nil {
			select {
			case <-done:
			case <-time.After(50 * time.Millisecond):
			}
		}
		return s.forceCancel(context.WithoutCancel(ctx), task.TaskID, by, entry)
	}

	timer := time.NewTimer(cancelSettleWait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		return s.forceCancel(context.WithoutCancel(ctx), task.TaskID, by, entry)
	case <-ctx.Done():
	}
	updated, err := s.store().GetChatSubagent(context.WithoutCancel(ctx), task.TaskID)
	if err != nil {
		return task, err
	}
	return s.withDisplayRole(updated), nil
}

func (s *Subagents) forceCancel(ctx context.Context, taskID, by string, entry *liveSubagent) (chat.Subagent, error) {
	finishCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	s.mu.Lock()
	waiting := s.waiting[taskID] > 0
	if entry != nil && waiting {
		entry.handoff = true
	}
	s.mu.Unlock()
	delivered := waiting || by == chat.CancelledByAgent
	settled, err := s.store().FinishChatSubagent(finishCtx, taskID, chat.StatusCancelled, "", false, "", delivered)
	if err != nil {
		return chat.Subagent{}, err
	}
	s.mu.Lock()
	if entry != nil {
		if entry.runID != "" && s.byRun[entry.runID] == entry {
			delete(s.byRun, entry.runID)
		}
		if s.live[taskID] == entry {
			delete(s.live, taskID)
		}
	}
	s.mu.Unlock()
	if entry != nil {
		entry.markStarted()
		entry.markDone()
	}
	updated, err := s.store().GetChatSubagent(finishCtx, taskID)
	if err != nil {
		return chat.Subagent{}, err
	}
	if settled {
		s.notify(updated)
	}
	return s.withDisplayRole(updated), nil
}

// stopThread cancels the live sub-agents of a chat that is being deleted.
func (s *Subagents) stopThread(ctx context.Context, threadID string) {
	tasks, err := s.store().ListChatSubagents(ctx, threadID)
	if err != nil {
		return
	}
	for _, task := range tasks {
		if !task.Live() {
			continue
		}
		_ = s.store().SetChatSubagentCancelledBy(ctx, task.TaskID, chat.CancelledByUser)
		s.mu.Lock()
		entry := s.live[task.TaskID]
		var (
			runID       string
			cancelStart context.CancelFunc
			batchCancel context.CancelFunc
		)
		if entry != nil {
			entry.cancelled = true
			if entry.cancelledBy == "" {
				entry.cancelledBy = chat.CancelledByUser
			}
			runID = entry.runID
			cancelStart = entry.cancelStart
			batchCancel = entry.batchCancel
		}
		s.mu.Unlock()
		if runID == "" {
			runID = task.ChildRunID
		}
		if cancelStart != nil {
			cancelStart()
		}
		if batchCancel != nil {
			batchCancel()
		} else if runID != "" {
			_ = s.runner.Cancel(runID)
		}
	}
}

// List returns the tasks a thread started, oldest first.
func (s *Subagents) List(ctx context.Context, parentThreadID string) ([]chat.Subagent, error) {
	if _, err := s.chats.GetThread(ctx, parentThreadID); err != nil {
		return nil, err
	}
	return s.store().ListChatSubagents(ctx, parentThreadID)
}

func (s *Subagents) Get(ctx context.Context, taskID string) (chat.Subagent, error) {
	return s.store().GetChatSubagent(ctx, taskID)
}

// pending lists the settled tasks whose results a thread has not been given.
func (s *Subagents) pending(ctx context.Context, threadID string) ([]chat.Subagent, error) {
	return s.store().PendingChatSubagents(ctx, threadID)
}

// delivered records that a turn of the parent carried the results.
func (s *Subagents) delivered(ctx context.Context, tasks []chat.Subagent) {
	ids := make([]string, len(tasks))
	for i, task := range tasks {
		ids[i] = task.TaskID
	}
	if _, err := s.store().MarkChatSubagentsDelivered(ctx, ids...); err != nil {
		return
	}
	for _, task := range tasks {
		task.Delivered = true
		s.notify(task)
	}
}

// Match human spacing against provider punctuation without changing returned IDs.
var modelSeparators = regexp.MustCompile(`[[:space:]_.:/‐‑–—-]+`)

func modelSearchKey(name string) string {
	return strings.ToLower(modelSeparators.ReplaceAllString(name, " "))
}

// Capabilities lists the harnesses and models a chat can delegate to, with the
// limits. search filters by harness or model name or id.
func (s *Subagents) Capabilities(ctx context.Context, caller TaskCaller, search string) (Capabilities, error) {
	if _, err := s.parent(ctx, caller); err != nil {
		return Capabilities{}, err
	}
	search, err := chat.CleanQuery(search)
	if err != nil {
		return Capabilities{}, err
	}
	needle := modelSearchKey(search)
	catalog := make(map[string][]ai.Model)
	matches := func(values ...string) bool {
		for _, value := range values {
			if strings.Contains(modelSearchKey(value), needle) {
				return true
			}
		}
		return false
	}
	cfg := s.limits(ctx)
	result := Capabilities{Harnesses: []CapabilityHarness{}, Roles: slices.Clone(subagentRoles), Limits: CapabilityLimits{MaxDepth: chat.MaxDepth,
		MaxConcurrentChildren: cfg.MaxConcurrentSubagents, MaxChildrenPerRoot: cfg.MaxSubagentsPerChat,
		MaxTaskBytes: chat.MaxTaskBytes, MaxWaitMs: cfg.SubagentMaxWaitMs}}
	harnesses := s.runner.ListHarnesses()
	var existing map[string][]ai.Model
	if caller.RunID != "" {
		s.mu.Lock()
		existing = maps.Clone(s.discovered[caller.RunID])
		s.mu.Unlock()
	}

	type probeResult struct {
		models []ai.Model
		quota  string
	}
	probed := make([]probeResult, len(harnesses))
	var wg sync.WaitGroup
	for i, harness := range harnesses {
		if !harness.Available {
			continue
		}
		wg.Add(1)
		go func(idx int, h ai.Harness) {
			defer wg.Done()
			var res probeResult
			if s.quotaLeft != nil {
				res.quota = strings.TrimSpace(s.quotaLeft(ctx, h.ID))
			}
			if cached, ok := existing[h.ID]; ok {
				res.models = cached
			} else {
				res.models = s.runner.ListModels(ctx, h.ID)
			}
			probed[idx] = res
		}(i, harness)
	}
	wg.Wait()

	for i, harness := range harnesses {
		supportsImage := harnessSupportsImage(harness)
		item := CapabilityHarness{
			ID:        harness.ID,
			Label:     harness.Label,
			Available: harness.Available,
			Image:     harness.Image,
			Vector:    harness.Available,
			Source:    harness.Source,
			Models:    []CapabilityModel{},
		}
		if supportsImage {
			item.BatchImages = true
			item.MaxBatchImages = MaxBatchImages
			item.AspectRatios = slices.Clone(defaultAspectRatios)
			item.Transparent = harness.ID == "codex" || harness.ID == "openrouter"
		}
		if harness.Available {
			item.QuotaLeft = probed[i].quota
		}
		if item.Source == "" {
			item.Source = "builtin"
		}
		whole := matches(harness.ID, harness.Label, harness.Name)
		if harness.Available {
			catalog[harness.ID] = probed[i].models
			for _, m := range catalog[harness.ID] {
				if m.ID != "" && !ai.ValidModelID(m.ID, harness.Source == "plugin") {
					continue
				}
				if whole || matches(m.ID, m.Label) {
					item.Models = append(item.Models, CapabilityModel{ID: m.ID, Label: m.Label, Image: m.Image || m.ImageOnly, Efforts: m.Efforts})
				}
			}
		}
		if whole || len(item.Models) > 0 {
			result.Harnesses = append(result.Harnesses, item)
		}
	}
	if caller.RunID != "" && ctx.Err() == nil {
		s.mu.Lock()
		s.discovered[caller.RunID] = catalog
		s.mu.Unlock()
	}
	// Trim the longest model lists until the reply fits.
	for {
		data, err := json.Marshal(result)
		if err != nil || len(data) <= capabilitiesBudget {
			return result, err
		}
		longest := 0
		for i := range result.Harnesses {
			if len(result.Harnesses[i].Models) > len(result.Harnesses[longest].Models) {
				longest = i
			}
		}
		models := result.Harnesses[longest].Models
		if len(models) == 0 {
			return result, nil
		}
		drop := max(1, len(models)/4)
		result.Harnesses[longest].Models = models[:len(models)-drop]
		result.Omitted += drop
	}
}
