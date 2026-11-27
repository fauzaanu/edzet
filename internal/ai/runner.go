package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"fusedocs/internal/model"
	"fusedocs/internal/store"
	"github.com/google/uuid"
)

const eventLimit = 256
const responseLimit = 2 << 20

type Access struct{ URL, Token string }
type Grant func(context.Context, bool, []AttachedFile, func(Event)) (Access, func())

type ChatMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type Request struct {
	Scope                             Scope
	Harness, Model, SessionID, Prompt string
	ReadOnly                          bool
	ReviewTarget                      any
	SaveImage                         generatedImageWriter
	Attachments                       []ChatAttachment
	History                           []ChatMessage
	attachmentFiles                   []AttachedFile
}

type runState struct {
	Run
	cancel   context.CancelFunc
	sequence int
	target   any
	done     chan struct{}
}

type Runner struct {
	dir           string
	openRouter    *openRouter
	grant         Grant
	publish       func(Event)
	usage         *store.Store
	mu            sync.Mutex
	emitMu        sync.Mutex
	runs          map[string]*runState
	sessions      map[string]Scope
	attachments   map[string]AttachedFile
	attachmentDir string
	active        map[string]*runState
	root          context.Context
	stop          context.CancelFunc
	wg            sync.WaitGroup
}

var safeSession = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

func NewRunner(dir string, grant Grant, publish func(Event), usage *store.Store) *Runner {
	ctx, cancel := context.WithCancel(context.Background())
	return &Runner{dir: dir, openRouter: newOpenRouter(dir), grant: grant, publish: publish, runs: make(map[string]*runState),
		sessions: make(map[string]Scope), attachments: make(map[string]AttachedFile), active: make(map[string]*runState), root: ctx, stop: cancel, usage: usage}
}

func (r *Runner) SetOpenRouterKey(key string) error { return r.openRouter.setKey(key) }
func (r *Runner) HasOpenRouterKey() bool            { return r.openRouter.key() != "" }

func (r *Runner) ListHarnesses() []Harness {
	configured := r.HasOpenRouterKey()
	return append(ListHarnesses(), Harness{ID: openRouterID, Label: "OpenRouter", Available: configured, Image: configured})
}

func (r *Runner) ListModels(ctx context.Context, harness string) []Model {
	if harness == openRouterID {
		return r.openRouter.listModels(ctx)
	}
	return ListModels(ctx, harness)
}

func (r *Runner) Start(req Request) (string, error) {
	_, cli := executables[req.Harness]
	isOpenRouter := req.Harness == openRouterID
	if (!cli && !isOpenRouter) || (req.SaveImage != nil && !isOpenRouter && req.Harness != "codex") ||
		(req.Model != "" && req.Model != "Default" && !safeModel.MatchString(req.Model)) ||
		(req.SessionID != "" && !safeSession.MatchString(req.SessionID)) {
		return "", &model.Error{Code: model.ErrValidation, Message: "invalid AI harness, model or session"}
	}
	if len(req.History) > 50 {
		return "", attachmentError("chat history exceeds 50 messages")
	}
	total := 0
	for _, message := range req.History {
		total += len(message.Text)
		if (message.Role != "user" && message.Role != "assistant") || total > 1<<20 {
			return "", attachmentError("invalid chat history")
		}
	}
	var path, key string
	if isOpenRouter {
		key = r.openRouter.key()
		if key == "" {
			return "", &model.Error{Code: model.ErrUnavailable, Message: "configure an OpenRouter API key in AI Setup"}
		}
		if req.Model == "" || req.Model == "Default" {
			req.Model = openRouterModel
			if req.SaveImage != nil {
				req.Model = openRouterImageModel
			}
		}
		if strings.Contains(req.Model, key) {
			return "", &model.Error{Code: model.ErrValidation, Message: "invalid OpenRouter model"}
		}
	} else {
		var err error
		path, err = executable(req.Harness)
		if err != nil {
			return "", &model.Error{Code: model.ErrUnavailable, Message: "AI CLI is not installed"}
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.root.Err() != nil || (cli && req.SaveImage == nil && r.grant == nil) {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "AI service unavailable"}
	}
	files, err := r.resolveAttachments(req.Attachments)
	if err != nil {
		return "", err
	}
	req.attachmentFiles = files
	id := uuid.NewString()
	if r.usage != nil {
		ctx, cancel := context.WithTimeout(r.root, 4*time.Second)
		defer cancel()
		if err := r.usage.StartAIUsage(ctx, id, usageHarness(req.Harness), req.Model, utf8.RuneCountInString(req.Prompt), time.Now()); err != nil {
			return "", &model.Error{Code: model.ErrUnavailable, Message: "Could not record AI usage"}
		}
	}
	ctx, cancel := context.WithCancel(r.root)
	state := &runState{Run: Run{RunID: id, Harness: req.Harness, Scope: req.Scope, Status: "queued", Events: []Event{}}, cancel: cancel, target: req.ReviewTarget, done: make(chan struct{})}
	r.runs[id] = state
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer cancel()
		var failure string
		if isOpenRouter {
			failure = r.openRouter.execute(ctx, req, key, func(event Event) { r.emit(id, event) })
		} else {
			failure = r.execute(ctx, path, id, req)
		}
		terminal := Event{Kind: "status", Status: "done"}
		if ctx.Err() != nil {
			terminal.Status = "cancelled"
		} else if failure != "" {
			terminal.Status, terminal.Text = "failed", failure
		}
		if r.usage != nil {
			usageCtx, cancelUsage := context.WithTimeout(context.Background(), 4*time.Second)
			err := r.usage.FinishAIUsage(usageCtx, id, terminal.Status, utf8.RuneCountInString(state.Text))
			cancelUsage()
			if err != nil {
				log.Print("FuseDocs could not update AI usage for a completed run")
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
		r.mu.Unlock()
	}()
	return id, nil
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
	r.openRouter.client.CloseIdleConnections()
}

func (r *Runner) emit(id string, event Event) {
	r.emitMu.Lock()
	defer r.emitMu.Unlock()
	r.mu.Lock()
	state := r.runs[id]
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
		r.sessions[key] = state.Scope
		if r.active[key] == nil {
			r.active[key] = state
		}
	}
	if event.Kind == "response" && len(event.Text) > 16<<10 {
		event.Truncated = true
		event.Text = bounded(event.Text, 16<<10)
	}
	if len(state.Events) == eventLimit {
		copy(state.Events, state.Events[1:])
		state.Events = state.Events[:eventLimit-1]
	}
	state.Events = append(state.Events, event)
	r.mu.Unlock()
	if r.publish != nil {
		r.publish(event)
	}
}

// A pending turn waits for the prior use of the same provider session.
func (r *Runner) reserve(ctx context.Context, id string, req Request) error {
	if req.SessionID == "" {
		return ctx.Err()
	}
	key := req.Harness + "\x00" + req.SessionID
	for ctx.Err() == nil {
		r.mu.Lock()
		if scope, ok := r.sessions[key]; ok && scope != req.Scope {
			r.mu.Unlock()
			return &model.Error{Code: model.ErrValidation, Message: "AI session belongs to a different writing scope"}
		}
		other := r.active[key]
		if other == nil {
			r.active[key] = r.runs[id]
			r.sessions[key] = req.Scope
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
	if err := r.reserve(ctx, id, req); err != nil {
		return "AI session belongs to a different writing scope"
	}
	dir, err := os.MkdirTemp(r.dir, ".ai-run-")
	if err != nil {
		return "Could not prepare AI run"
	}
	defer os.RemoveAll(dir)
	var access Access
	if req.SaveImage == nil {
		var revoke func()
		access, revoke = r.grant(ctx, req.ReadOnly, req.attachmentFiles, emit)
		defer revoke()
	}
	var models []string
	if req.Model != "" && req.Model != "Default" {
		models = []string{"--model", req.Model}
	}
	var args []string
	input := attachmentPrompt(req.Prompt, req.attachmentFiles)
	switch req.Harness {
	case "codex":
		if req.SaveImage != nil {
			args = codexImageCommand(models)
			input = "Call the built-in image_generation tool to generate exactly one image from the following image prompt. Use no other tools. Reply briefly when it completes.\n\n" + req.Prompt
		} else {
			args = codexCommand(access, req.SessionID, models, req.attachmentFiles...)
		}
	case "claude":
		args, err = claudeCommand(dir, access, req.SessionID, models)
	case "antigravity":
		args, err = antigravityCommand(dir, filepath.Join(r.dir, "antigravity-data"), access, req.SessionID, models)
		data, _ := json.Marshal(map[string]any{"event": "user", "message": map[string]string{"content": input}})
		input = string(data) + "\n"
	}
	if err != nil {
		return "Could not prepare isolated AI configuration"
	}
	cmd := exec.CommandContext(ctx, path, args...)
	configureProcess(cmd)
	cmd.Dir = dir
	cmd.Env = childEnv()
	if access.Token != "" && req.Harness == "codex" {
		cmd.Env = append(cmd.Env, "FUSEDOCS_MCP_TOKEN="+access.Token)
	}
	cmd.Stdin = strings.NewReader(input)
	cmd.Stderr = io.Discard
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return "Could not start AI CLI"
	}
	stopReading := context.AfterFunc(ctx, func() { _ = stdout.Close() })
	defer stopReading()
	emit(Event{Kind: "status", Status: "running"})
	stream := newStream(req.Harness, access.Token, emit)
	var generated codexImageOutput
	if req.SaveImage != nil {
		stream.emit = func(event Event) {
			if event.Kind == "thinking" {
				emit(event)
			}
		}
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 16<<10), responseLimit)
	for scanner.Scan() {
		stream.consume(scanner.Bytes())
		if req.SaveImage != nil {
			generated.consume(scanner.Bytes())
		}
	}
	if scanner.Err() != nil && ctx.Err() == nil {
		_ = cmd.Cancel()
		_ = stdout.Close()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return ""
	}
	if waitErr != nil || scanner.Err() != nil || stream.failed {
		return "AI CLI returned no usable response. Check its installation and sign-in."
	}
	if req.SaveImage != nil {
		return generated.save(ctx, req, emit)
	}
	if strings.TrimSpace(stream.reply) == "" {
		return "AI CLI returned no usable response. Check its installation and sign-in."
	}
	stream.flush()
	return ""
}

func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = 2 * time.Second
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
