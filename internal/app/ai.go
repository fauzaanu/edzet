package app

import (
	"cmp"
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"edzet/internal/ai"
	"edzet/internal/browser/trail"
	"edzet/internal/canvas"
	"edzet/internal/chat"
	"edzet/internal/design"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
	"edzet/internal/vault"
)

type ChatRequest struct {
	// Remote is set only by the paired service, never by a Wails caller.
	Remote      bool                `json:"-"`
	Scope       ai.Scope            `json:"scope"`
	Harness     string              `json:"harness"`
	Model       string              `json:"model"`
	Effort      string              `json:"effort,omitempty"`
	SessionID   string              `json:"sessionId"`
	Message     string              `json:"message"`
	Attachments []ai.ChatAttachment `json:"attachments"`
	History     []ai.ChatMessage    `json:"history"`
	// SkillNames lists the skills loaded for this turn. Nil means every
	// available skill and an empty list means none. Unknown or unavailable
	// names are ignored.
	SkillNames *[]string `json:"skillNames,omitempty"`
	// SkillMode is "manual" (the default, also when empty) or "auto". Manual
	// loads only the skills named in SkillNames, none when it is nil, and puts
	// their instructions in the prompt. Auto lists the skills above and lets
	// the model read them.
	SkillMode string `json:"skillMode,omitempty"`
	// ThreadID is the stored chat thread of this turn. With it the turn's
	// messages and provider session are saved on the thread, an empty History
	// or SessionID is filled from it, and the run may start sub-agents.
	ThreadID string `json:"threadId,omitempty"`
	// SubagentsEnabled turns sub-agents on or off for the thread before the
	// turn. Nil keeps the thread's setting.
	SubagentsEnabled *bool `json:"subagentsEnabled,omitempty"`
}

type InlineTarget struct {
	DocumentID string           `json:"documentId"`
	Version    int              `json:"version"`
	Selection  *InlineSelection `json:"selection"`
}

type inlineReviewTarget struct {
	target  InlineTarget
	action  string
	harness string
	model   string
	summary string
}

type InlineSelection struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}

type InlineRequest struct {
	ImageOptions     *ai.ImageOptions `json:"imageOptions,omitempty"`
	Scope            ai.Scope         `json:"scope"`
	Harness          string           `json:"harness"`
	Model            string           `json:"model"`
	Effort           string           `json:"effort,omitempty"`
	Action           string           `json:"action"`
	Language         string           `json:"language"`
	Instruction      string           `json:"instruction"`
	CustomPrompt     string           `json:"customPrompt,omitempty"`
	CustomSystemHint string           `json:"customSystemHint,omitempty"`
	ActionLabel      string           `json:"actionLabel,omitempty"`
	Target           InlineTarget     `json:"target"`
}

type ApplyInlineRequest struct {
	RunID string `json:"runId"`
	Text  string `json:"text"`
	// ReplaceBody includes manual canvas edits outside the original selection.
	ReplaceBody bool `json:"replaceBody,omitempty"`
}

type AI struct {
	workspace     *Workspace
	runner        *ai.Runner
	browserAccess func() ai.BrowserAccess
	// skills lists currently enabled Level-1 skill summaries for prompt injection.
	skills func() []ai.SkillSummary
	// readSkill returns a skill's instructions for Manual mode chats.
	readSkill func(name string) (string, error)
	// chats and subagents are set by SetChats. Without them chat turns are
	// not stored and cannot delegate.
	chats     *Chats
	subagents *Subagents
	// turnMu serializes schedule transitions. Chat turns use per-thread locks
	// (threadLocks) so unrelated threads never block each other.
	turnMu          sync.Mutex
	scheduleChanged chan struct{}
	// mu guards the maps below; never hold it across runner.Start or SQLite I/O.
	mu          sync.Mutex
	threadLocks map[string]*threadLock
	threadRuns  map[string]threadRun
	// active is the live run of each thread, starting marks a turn mid-start,
	// and stopped the threads whose run the user stopped since their last message.
	active           map[string]string
	starting         map[string]bool
	stopped          map[string]bool
	steering         map[string]bool
	steeredRuns      map[string]bool
	threadChainDepth map[string]int
	onThreadRunEnded func(threadID, status string)
}

type threadLock struct {
	mu   sync.Mutex
	refs int
}

func (a *AI) lockThread(threadID string) func() {
	a.mu.Lock()
	if a.threadLocks == nil {
		a.threadLocks = map[string]*threadLock{}
	}
	tl := a.threadLocks[threadID]
	if tl == nil {
		tl = &threadLock{}
		a.threadLocks[threadID] = tl
	}
	tl.refs++
	a.mu.Unlock()
	tl.mu.Lock()
	return func() {
		tl.mu.Unlock()
		a.mu.Lock()
		tl.refs--
		if tl.refs == 0 && a.threadLocks[threadID] == tl {
			delete(a.threadLocks, threadID)
		}
		a.mu.Unlock()
	}
}

// threadRun is a live chat run of a stored thread.
type threadRun struct {
	threadID, model, effort, origin string
	chainDepth                      int
	scheduledOnce                   bool
	started                         <-chan struct{}
	done                            chan struct{}
}

// maxDeliveredResults is how many sub-agent results one turn carries.
const maxDeliveredResults = 5

// wakeMessage is the turn Edzet starts when sub-agents of a chat finish.
const wakeMessage = "Sub-agents you started have finished. Their results are above. Continue the work for the user with them and reply with what the user needs. Do not repeat the results in full."

// SetChats stores chat turns on their threads and lets chat runs delegate to
// sub-agents. A finished sub-agent wakes its chat with one continuation turn.
func (a *AI) SetChats(chats *Chats, subagents *Subagents) {
	a.chats, a.subagents = chats, subagents
	a.scheduleChanged = make(chan struct{}, 1)
	a.threadLocks, a.threadRuns, a.active, a.starting, a.stopped, a.steering, a.steeredRuns, a.threadChainDepth =
		map[string]*threadLock{}, map[string]threadRun{}, map[string]string{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]int{}
	if chats != nil {
		chats.onScheduleCancelled = func(threadID string) {
			a.mu.Lock()
			if runID := a.active[threadID]; runID != "" {
				if info, ok := a.threadRuns[runID]; ok {
					info.scheduledOnce = false
					a.threadRuns[runID] = info
				}
			}
			a.mu.Unlock()
		}
		chats.isThreadBusy = func(threadID string) bool {
			a.mu.Lock()
			defer a.mu.Unlock()
			return a.active[threadID] != "" || a.starting[threadID] || a.steering[threadID]
		}
	}
	a.runner.OnTerminal(a.threadRunEnded)
	if subagents != nil {
		subagents.prepare = a.childRun
		subagents.onSettled = a.wake
	}
}

// SetBrowserAccess supplies the current desktop browser permissions for each chat turn.
func (a *AI) SetBrowserAccess(access func() ai.BrowserAccess) { a.browserAccess = access }

// SetSkills supplies the currently enabled Level-1 skills injected into AI prompts.
func (a *AI) SetSkills(list func() []ai.SkillSummary) { a.skills = list }

// SetSkillReader supplies the SKILL.md body of a skill.
func (a *AI) SetSkillReader(read func(name string) (string, error)) { a.readSkill = read }

func NewAI(workspace *Workspace, runner *ai.Runner) *AI {
	if workspace != nil && runner != nil {
		runner.OnTerminal(workspace.FinishAIRun)
		workspace.designImages = runner
	}
	return &AI{workspace: workspace, runner: runner}
}

func (a *AI) agentSettings(ctx context.Context) AgentSettings {
	if a == nil || a.workspace == nil {
		return DefaultAgentSettings()
	}
	return a.workspace.AgentSettings(ctx)
}

func (a *AI) ListHarnesses() []ai.Harness { return a.runner.ListHarnesses() }

// RefreshHarnesses clears cached CLI login state before re-checking available harnesses.
func (a *AI) RefreshHarnesses() []ai.Harness {
	ai.InvalidateHarnessCache()
	return a.runner.ListHarnesses()
}

func (a *AI) ListModels(ctx context.Context, harness string) []ai.Model {
	return a.runner.ListModels(ctx, harness)
}

// RefreshModels bypasses the runner's model TTL cache so callers validating a
// selection or refreshing a catalog see up-to-date provider models.
func (a *AI) RefreshModels(ctx context.Context, harness string) []ai.Model {
	return a.runner.RefreshModels(ctx, harness)
}

func (a *AI) PickChatAttachments(paths []string) ([]ai.ChatAttachment, error) {
	if len(paths) > ai.MaxChatAttachments {
		return nil, invalid("attach up to eight files per message")
	}
	files := make([]ai.ChatAttachment, 0, len(paths))
	for _, path := range paths {
		file, err := a.runner.StageAttachmentFile(path)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	return files, nil
}

func (a *AI) StageChatAttachmentBytes(filename, dataBase64 string) (ai.ChatAttachment, error) {
	return a.runner.StageAttachmentBytes(filename, dataBase64)
}

func (a *AI) StartChat(ctx context.Context, request ChatRequest) (string, error) {
	if strings.TrimSpace(request.Message) == "" && len(request.Attachments) != 0 {
		request.Message = "Review the attached files."
	}
	if strings.TrimSpace(request.Message) == "" || len(request.Message) > 1<<20 {
		return "", invalid("enter a chat message up to 1 MiB")
	}
	if request.ThreadID != "" {
		unlock := a.lockThread(request.ThreadID)
		defer unlock()
		return a.startThreadTurn(ctx, request, "", false, 0)
	}
	run, err := a.chatRun(ctx, request)
	if err != nil {
		return "", err
	}
	return a.runner.Start(run)
}

// SteerChat interrupts any active run on request.ThreadID without marking the
// thread as user-stopped or cancelling its pending schedule, waits for the
// interrupted run to finish cleanly, and then starts the new turn.
func (a *AI) SteerChat(ctx context.Context, request ChatRequest) (string, error) {
	if strings.TrimSpace(request.Message) == "" && len(request.Attachments) != 0 {
		request.Message = "Review the attached files."
	}
	if strings.TrimSpace(request.Message) == "" || len(request.Message) > 1<<20 {
		return "", invalid("enter a chat message up to 1 MiB")
	}
	if request.ThreadID == "" {
		return a.StartChat(ctx, request)
	}
	unlock := a.lockThread(request.ThreadID)
	a.mu.Lock()
	if a.steering[request.ThreadID] {
		a.mu.Unlock()
		unlock()
		return "", invalid("this chat is already steering")
	}
	if a.steering != nil {
		a.steering[request.ThreadID] = true
	}
	activeRunID := a.active[request.ThreadID]
	var done <-chan struct{}
	if activeRunID != "" {
		if info, ok := a.threadRuns[activeRunID]; ok {
			done = info.done
		}
		if a.steeredRuns != nil {
			a.steeredRuns[activeRunID] = true
		}
	}
	a.mu.Unlock()
	reserved := true
	defer func() {
		if reserved {
			a.mu.Lock()
			delete(a.steering, request.ThreadID)
			a.mu.Unlock()
		}
	}()
	if activeRunID != "" {
		unlock()
		_ = a.runner.Cancel(activeRunID)
		if done != nil {
			timer := time.NewTimer(10 * time.Second)
			defer timer.Stop()
			select {
			case <-done:
			case <-ctx.Done():
				return "", ctx.Err()
			case <-timer.C:
				return "", &model.Error{Code: model.ErrUnavailable, Message: "timed out waiting for the active run to stop"}
			}
		}
		unlock = a.lockThread(request.ThreadID)
	}
	defer unlock()
	id, err := a.startThreadTurn(ctx, request, "", true, 0)
	if err == nil {
		reserved = false
	}
	return id, err
}

// startThreadTurn runs one turn of a stored thread: a user message, or with
// origin wake the continuation after sub-agents finished. The caller holds
// turnMu.
func (a *AI) startThreadTurn(ctx context.Context, request ChatRequest, origin string, forSteer bool, chainDepth int) (string, error) {
	if a.chats == nil {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "chat threads are unavailable"}
	}
	thread, err := a.chats.GetThread(ctx, request.ThreadID)
	if err != nil {
		return "", err
	}
	if (origin != "" || request.Remote) && thread.ArchivedAt != "" {
		return "", invalid("chat is archived")
	}
	if thread.Relation != chat.RelationChat {
		return "", invalid("a sub-agent thread cannot be continued")
	}
	// A second send racing a wake or a file switch must not retarget a
	// running turn, its children or its pending schedule.
	a.mu.Lock()
	busy := a.active[thread.ID] != "" || a.starting[thread.ID] || (a.steering[thread.ID] && !forSteer)
	if !busy {
		if a.starting == nil {
			a.starting = map[string]bool{}
		}
		a.starting[thread.ID] = true
	}
	a.mu.Unlock()
	if busy {
		return "", invalid("this chat is already running")
	}
	startingReserved := true
	defer func() {
		if startingReserved {
			a.mu.Lock()
			delete(a.starting, thread.ID)
			a.mu.Unlock()
		}
	}()
	unlinked := thread.ProjectID == ""
	if unlinked {
		// Unlinked threads are never tied to a single project or document.
		request.Scope = ai.Scope{}
	} else {
		// The conversation belongs to the project. An explicit project with no
		// document means the folder itself. Older callers and sub-agent wake-ups
		// omit the scope and continue with the thread's most recent file.
		if request.Scope.ProjectID != "" && request.Scope.ProjectID != thread.ProjectID {
			return "", invalid("the chat thread belongs to a different project")
		}
		if request.Scope.ProjectID == "" && request.Scope.DocumentID == "" {
			request.Scope.DocumentID = thread.DocumentID
		}
		request.Scope.ProjectID = thread.ProjectID
	}
	if origin == "" && request.SubagentsEnabled != nil {
		thread.SubagentsOn = *request.SubagentsEnabled
	}
	if len(request.History) == 0 {
		if request.History, err = a.chats.History(ctx, thread.ID); err != nil {
			return "", err
		}
	}
	if request.SessionID == "" {
		request.SessionID = thread.Sessions[request.Harness]
	}
	turn := threadTurn{threadID: thread.ID, delegation: a.subagents != nil && thread.SubagentsOn, origin: origin, unlinked: unlinked}
	var pending []chat.Subagent
	if a.subagents != nil {
		if pending, err = a.subagents.pending(ctx, thread.ID); err != nil {
			return "", err
		}
		pending = pending[:min(len(pending), maxDeliveredResults)]
		turn.results = ai.SubagentResultsBlock(subagentResults(pending))
	}
	run, err := a.chatRunFor(ctx, request, turn)
	if err != nil {
		return "", err
	}
	// chatRunFor verifies the document belongs to this project before any
	// settings or file pointer are changed. Children inherit this context.
	if origin == "" || thread.DocumentID != request.Scope.DocumentID {
		mode := cmp.Or(strings.TrimSpace(request.SkillMode), ai.SkillModeManual)
		if thread, err = a.chats.update(ctx, thread.ID, func(t *chat.Thread) error {
			t.DocumentID = request.Scope.DocumentID
			if origin != "" {
				return nil
			}
			return applySettings(t, chat.ThreadSettings{SkillMode: &mode, SetSkillNames: true, SkillNames: request.SkillNames,
				SubagentsOn: request.SubagentsEnabled, Harness: &request.Harness, Model: &request.Model, Effort: &request.Effort})
		}); err != nil {
			return "", err
		}
	}
	started := make(chan struct{})
	defer close(started)
	var registered atomic.Bool
	registerRun := func(id string) {
		if !registered.CompareAndSwap(false, true) {
			return
		}
		a.mu.Lock()
		delete(a.starting, thread.ID)
		if forSteer {
			delete(a.steering, thread.ID)
		}
		if origin == "" {
			delete(a.stopped, thread.ID)
			delete(a.threadChainDepth, thread.ID)
		} else if chainDepth > a.threadChainDepth[thread.ID] {
			a.threadChainDepth[thread.ID] = chainDepth
		}
		a.threadRuns[id] = threadRun{threadID: thread.ID, model: request.Model, effort: request.Effort, origin: origin, chainDepth: chainDepth, started: started, done: make(chan struct{})}
		a.active[thread.ID] = id
		a.mu.Unlock()
	}
	run.DiscardAttachments = request.Remote && len(request.Attachments) > 0
	run.StartCtx = ctx
	run.OnStart = registerRun
	id, err := a.runner.Start(run)
	if err != nil {
		// The results stay pending for the next turn.
		return "", err
	}
	registerRun(id)
	startingReserved = false
	if len(pending) != 0 {
		a.subagents.delivered(ctx, pending)
	}
	if origin != "" {
		a.chats.changed(thread, chat.OriginWake, id)
		return id, nil
	}
	if err := a.chats.appendMessages(ctx, thread.ID, id, chat.Message{Role: "user", Text: request.Message, RunID: id,
		Attachments: attachmentRefs(request.Attachments)}); err != nil {
		log.Printf("Edzet could not store a chat message: %v", err)
	}
	// Publish before releasing the terminal handler, even for instant runs.
	if request.Remote {
		a.chats.changed(thread, "remote", id)
	}
	return id, nil
}

// subagentResults shapes settled tasks for the parent's prompt.
func subagentResults(tasks []chat.Subagent) []ai.SubagentResult {
	results := make([]ai.SubagentResult, 0, len(tasks))
	for _, task := range tasks {
		text, clipped := chat.Clip(task.Result, inlineResultBytes)
		switch task.Status {
		case chat.StatusFailed:
			text = strings.TrimSpace("The sub-agent failed: " + task.Error + "\n" + text)
		case chat.StatusCancelled:
			text = strings.TrimSpace("The sub-agent was cancelled before it finished.\n" + text)
		}
		results = append(results, ai.SubagentResult{TaskID: task.TaskID, Title: task.Title, Harness: task.Harness, Status: task.Status,
			Text: text, Truncated: clipped || task.ResultTruncated})
	}
	return results
}

// threadRunEnded stores the reply of a thread's run and, when sub-agents
// settled meanwhile, continues the thread. It is a runner terminal observer.
func (a *AI) threadRunEnded(ended ai.Terminal) {
	a.mu.Lock()
	info, ok := a.threadRuns[ended.Run.RunID]
	a.mu.Unlock()
	if !ok {
		return
	}
	// A fast provider can finish before startThreadTurn stores the user
	// message or publishes the wake. Wait without holding the run map lock.
	<-info.started
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.chats.setSession(ctx, info.threadID, ended.Run.Harness, ended.Run.SessionID); err != nil {
		log.Printf("Edzet could not store a chat session: %v", err)
	}
	if err := a.chats.appendMessages(ctx, info.threadID, ended.Run.RunID, replyMessage(ended, info.model, info.effort, info.origin)); err != nil {
		log.Printf("Edzet could not store a chat reply: %v", err)
	}
	a.mu.Lock()
	delete(a.threadRuns, ended.Run.RunID)
	if a.active[info.threadID] == ended.Run.RunID {
		delete(a.active, info.threadID)
	}
	steered := a.steeredRuns[ended.Run.RunID]
	delete(a.steeredRuns, ended.Run.RunID)
	onEnded := a.onThreadRunEnded
	a.mu.Unlock()
	if info.done != nil {
		close(info.done)
	}
	if !steered {
		a.wake(info.threadID)
		if onEnded != nil {
			go onEnded(info.threadID, ended.Run.Status)
		}
	}
}

// wake continues a chat whose sub-agents settled with results it has not
// seen: at once when the chat is idle, and otherwise when its live run ends,
// which calls wake again. Each result is delivered once, so a chat is never
// woken twice for the same task. A chat is not woken while it is archived or
// deleted, after its user stopped it, or for tasks its user cancelled; those
// results reach it with the user's next message.
func (a *AI) wake(threadID string) {
	if a.chats == nil || a.subagents == nil {
		return
	}
	unlock := a.lockThread(threadID)
	defer unlock()
	a.mu.Lock()
	idle := a.active[threadID] == "" && !a.starting[threadID] && !a.stopped[threadID] && !a.steering[threadID]
	a.mu.Unlock()
	if !idle {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	thread, err := a.chats.GetThread(ctx, threadID)
	if err != nil || thread.Relation != chat.RelationChat || thread.ArchivedAt != "" || thread.Harness == "" {
		return
	}
	pending, err := a.subagents.pending(ctx, threadID)
	if err != nil || !slices.ContainsFunc(pending, func(task chat.Subagent) bool { return task.CancelledBy != chat.CancelledByUser }) {
		return
	}
	if _, err := a.startThreadTurn(ctx, ChatRequest{ThreadID: thread.ID, Harness: thread.Harness, Model: thread.Model, Effort: thread.Effort,
		SkillNames: thread.SkillNames, SkillMode: thread.SkillMode, Message: wakeMessage}, chat.OriginWake, false, 0); err != nil {
		log.Printf("Edzet could not continue a chat after its sub-agents finished: %v", err)
	}
}

// childRun builds the run of a sub-agent: the parent's scope and folder, no
// chat history, no skills, and the image writers of an image task.
func (a *AI) childRun(ctx context.Context, parent chat.Thread, role, task string, harness ai.Harness) (ai.Request, error) {
	scope := ai.Scope{ProjectID: parent.ProjectID, DocumentID: parent.DocumentID}
	writing, err := a.writingContext(ctx, scope, &[]string{})
	if err != nil && scope.DocumentID != "" {
		// The chat's document is gone. The sub-agent works in the folder.
		scope.DocumentID = ""
		writing, err = a.writingContext(ctx, scope, &[]string{})
	}
	if err != nil {
		return ai.Request{}, err
	}
	writing.SkillMode = ai.SkillModeManual
	unlinked := scope.ProjectID == ""
	var (
		folder    model.OpenFolder
		folderErr error
	)
	if unlinked {
		writing.Unlinked = true
		writing.AvailableFolders = a.availableFolders(ctx)
		writing.HTMLDesign = a.workspace.RequireHTMLDesign() == nil
		folderErr = model.ErrNotFound
	} else {
		folder, folderErr = a.workspace.SidebarFolder(ctx, scope.ProjectID)
		if folderErr == nil {
			writing.Folder = &ai.ActiveFolder{Name: folder.Name, Path: folder.Path}
			writing.HTMLDesign = a.workspace.RequireHTMLDesign() == nil
		}
	}
	cfg := a.agentSettings(ctx)
	readOnly := role == "research" || role == "review"
	run := ai.Request{Scope: scope, Harness: harness.ID, SkillMode: ai.SkillModeManual,
		PromptSummary: summarizePrompt(task),
		BrowserAccess: writing.BrowserAccess, ReadOnly: readOnly, Prompt: ai.SubagentPrompt(writing, scope, role, task),
		MaxToolRounds: cfg.MaxToolRounds,
		IdleTimeout:   time.Duration(cfg.RunIdleTimeoutMinutes) * time.Minute}
	if role == "image" {
		if folderErr != nil {
			return ai.Request{}, chat.Refuse(model.ErrValidation, chat.ReasonProviderUnavailable, "an image sub-agent needs the chat's folder open in Edzet")
		}
		switch {
		case harness.ID == "codex":
			// A Codex turn saves its images through ImageStore, set by useVault.
		case harness.Image:
			run.Prompt, run.Dir, run.SaveImage = strings.TrimSpace(task), folder.Path, a.vaultImageWriter(folder.Path)
			return run, nil
		default:
			return ai.Request{}, chat.Refuse(model.ErrValidation, chat.ReasonProviderUnavailable,
				harness.ID+" cannot generate images; pick a provider whose capabilities list image")
		}
	}
	if unlinked {
		if dir := a.unlinkedRunDir(ctx); dir != "" {
			run.Dir = dir
		}
	} else {
		a.useVault(ctx, &run)
	}
	return run, nil
}

// threadTurn is what a stored thread adds to a chat turn.
type threadTurn struct {
	threadID   string
	delegation bool
	origin     string
	unlinked   bool
	// results is the block of sub-agent results the turn delivers.
	results string
}

// availableFolders collects visible configured sidebar folders for an unlinked chat.
func (a *AI) availableFolders(ctx context.Context) []ai.AvailableFolder {
	if a.workspace == nil {
		return nil
	}
	cards, err := a.workspace.ListFolderCards(ctx)
	if err != nil || len(cards) == 0 {
		return nil
	}
	out := make([]ai.AvailableFolder, 0, len(cards))
	for _, card := range cards {
		if card.Missing || card.ProjectID == "" || card.Path == "" {
			continue
		}
		out = append(out, ai.AvailableFolder{
			ProjectID: card.ProjectID,
			Name:      card.Name,
			Path:      card.Path,
		})
	}
	return out
}

// unlinkedRunDir resolves a safe working directory for an unlinked CLI harness
// turn: the active opened folder if one exists on disk, otherwise empty so the
// runner falls back to its isolated temporary run directory.
func (a *AI) unlinkedRunDir(ctx context.Context) string {
	if a.workspace == nil {
		return ""
	}
	if open, err := a.workspace.GetOpenFolder(ctx); err == nil && open.Path != "" {
		if info, err := os.Stat(open.Path); err == nil && info.IsDir() {
			return open.Path
		}
	}
	return ""
}

// chatRun builds a chat turn. A chat sent without a project works in the open
// folder, so it is never scopeless while a folder is on screen.
func (a *AI) chatRun(ctx context.Context, request ChatRequest) (ai.Request, error) {
	return a.chatRunFor(ctx, request, threadTurn{})
}

func (a *AI) chatRunFor(ctx context.Context, request ChatRequest, turn threadTurn) (ai.Request, error) {
	mode := cmp.Or(strings.TrimSpace(request.SkillMode), ai.SkillModeManual)
	if mode != ai.SkillModeManual && mode != ai.SkillModeAuto {
		return ai.Request{}, invalid("skill mode must be manual or auto")
	}
	selected := request.SkillNames
	if mode == ai.SkillModeManual && selected == nil {
		selected = &[]string{}
	}
	scope := request.Scope
	if scope.ProjectID == "" && !turn.unlinked {
		if scope.DocumentID != "" {
			doc, err := a.workspace.GetDocument(ctx, scope.DocumentID)
			if err != nil {
				return ai.Request{}, err
			}
			scope.ProjectID = doc.ProjectID
		} else if open, err := a.workspace.GetOpenFolder(ctx); err == nil {
			scope.ProjectID = open.Workspace.ID
		}
	}
	scheduled := turn.origin == chat.OriginScheduled
	scheduledContinuation := scheduled && strings.TrimSpace(request.SessionID) != ""
	writing, err := a.writingContext(ctx, scope, selected)
	if err != nil {
		return ai.Request{}, err
	}
	cfg := a.agentSettings(ctx)
	writing.SkillMode = mode
	writing.SkillDiscovery = cfg.AllowSkillDiscovery && mode == ai.SkillModeAuto
	writing.Scheduled = scheduled
	writing.ScheduledContinuation = scheduledContinuation
	var allowed []string
	if mode == ai.SkillModeAuto {
		for _, skill := range writing.Skills {
			allowed = append(allowed, skill.Name)
		}
	} else if !scheduledContinuation {
		if err := a.loadSkillBodies(writing.Skills); err != nil {
			return ai.Request{}, err
		}
	}
	var (
		folder    model.OpenFolder
		folderErr error
	)
	if turn.unlinked {
		writing.Unlinked = true
		writing.AvailableFolders = a.availableFolders(ctx)
		writing.HTMLDesign = a.workspace.RequireHTMLDesign() == nil
		folderErr = model.ErrNotFound
	} else {
		folder, folderErr = a.workspace.SidebarFolder(ctx, scope.ProjectID)
		if folderErr == nil {
			writing.Folder = &ai.ActiveFolder{Name: folder.Name, Path: folder.Path}
			writing.HTMLDesign = a.workspace.RequireHTMLDesign() == nil
		}
	}
	writing.Scheduling = turn.threadID != "" && !turn.unlinked
	writing.Delegation, writing.SubagentResults = turn.delegation, turn.results
	run := ai.Request{Scope: scope, Harness: request.Harness, Model: request.Model, Effort: request.Effort, SessionID: request.SessionID,
		BrowserAccess: writing.BrowserAccess, SkillMode: mode, AllowedSkills: allowed, ThreadID: turn.threadID, Delegation: turn.delegation,
		PromptSummary: summarizePrompt(request.Message),
		Prompt:        ai.ChatPrompt(writing, scope, request.Message), Attachments: request.Attachments, History: request.History,
		MaxToolRounds: cfg.MaxToolRounds,
		IdleTimeout:   time.Duration(cfg.RunIdleTimeoutMinutes) * time.Minute}
	if folderErr == nil {
		a.applyVault(&run, folder)
	} else if turn.unlinked {
		if dir := a.unlinkedRunDir(ctx); dir != "" {
			run.Dir = dir
		}
	}
	return run, nil
}

// loadSkillBodies reads the instructions of the user's selected skills. A
// selected skill that cannot be read fails the turn instead of being dropped.
func (a *AI) loadSkillBodies(list []ai.SkillSummary) error {
	if a.readSkill == nil {
		return nil
	}
	for i := range list {
		body, err := a.readSkill(list[i].Name)
		if err != nil {
			return err
		}
		list[i].Body = body
	}
	return nil
}

// useVault runs the CLI in the folder of the run's project and lets Codex save
// generated images there. A project the user cannot see has neither.
func (a *AI) useVault(ctx context.Context, run *ai.Request) {
	folder, err := a.workspace.SidebarFolder(ctx, run.Scope.ProjectID)
	if err != nil {
		return
	}
	a.applyVault(run, folder)
}

func (a *AI) applyVault(run *ai.Request, folder model.OpenFolder) {
	run.Dir = folder.Path
	if run.Harness == "codex" && run.SaveImage == nil {
		run.ImageStore = a.vaultImageWriter(folder.Path)
	}
}

// SidebarFolder returns the folder of a project the user can see in Edzet: the
// open vault or one of the sidebar's folder cards.
func (w *Workspace) SidebarFolder(ctx context.Context, projectID string) (model.OpenFolder, error) {
	hidden := &model.Error{Code: model.ErrNotFound, Message: "project is not a folder in the Edzet sidebar"}
	if projectID == "" {
		return model.OpenFolder{}, hidden
	}
	if open, err := w.GetOpenFolder(ctx); err == nil && open.Path != "" && open.Workspace.ID == projectID {
		if info, err := os.Stat(open.Path); err != nil || !info.IsDir() {
			return model.OpenFolder{}, hidden
		}
		return open, nil
	}
	roots, err := w.store.VaultRoots(ctx)
	if err != nil {
		return model.OpenFolder{}, err
	}
	cards, err := readVaultSetting[[]string](ctx, w.store, openVaultsKey)
	if err != nil {
		return model.OpenFolder{}, err
	}
	path := roots[projectID]
	if path == "" || !slices.Contains(cards, path) {
		return model.OpenFolder{}, hidden
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return model.OpenFolder{}, hidden
	}
	project, err := w.store.GetProject(ctx, projectID)
	if err != nil {
		return model.OpenFolder{}, err
	}
	return model.OpenFolder{Path: path, Name: filepath.Base(path), Workspace: project}, nil
}

// vaultImageWriter saves generated images into the assets of the vault that was
// open when the run started.
func (a *AI) vaultImageWriter(path string) func(context.Context, string, string) (string, error) {
	return func(ctx context.Context, filename, encoded string) (string, error) {
		return a.workspace.importMedia(path, func(disk *vault.Disk) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return disk.ImportMediaBytes(filename, encoded)
		})
	}
}

func (a *AI) StartInlineAction(ctx context.Context, request InlineRequest) (string, error) {
	switch request.Action {
	case "draft", "rewrite", "polish", "grammar", "continue":
	case "design_html":
		if err := a.workspace.RequireHTMLDesign(); err != nil {
			return "", err
		}
		request.Instruction = strings.TrimSpace(request.Instruction)
		if request.Instruction == "" || len(request.Instruction) > 16<<10 || !utf8.ValidString(request.Instruction) {
			return "", invalid("enter a design prompt up to 16 KiB")
		}
		if request.Target.Selection != nil {
			return "", invalid("HTML designs apply to the whole document")
		}
	case "translate":
		request.Language = strings.TrimSpace(request.Language)
		if request.Language == "" || !utf8.ValidString(request.Language) || utf8.RuneCountInString(request.Language) > 80 ||
			strings.ContainsFunc(request.Language, unicode.IsControl) {
			return "", invalid("enter a target language up to 80 characters")
		}
		selection := request.Target.Selection
		if selection == nil || selection.Start >= selection.End || strings.TrimSpace(selection.Text) == "" {
			return "", invalid("select text to translate")
		}
	case "insert", "imagine":
		selection := request.Target.Selection
		if selection == nil || selection.Start != selection.End || selection.Text != "" {
			return "", invalid("inline insertion requires a caret position")
		}
		if strings.TrimSpace(request.Instruction) == "" || len(request.Instruction) > 1<<20 {
			return "", invalid("enter an inline prompt up to 1 MiB")
		}
	default:
		if request.Action == "custom" || strings.HasPrefix(request.Action, "plugin:") {
			if strings.TrimSpace(request.CustomPrompt) == "" || len(request.CustomPrompt) > 1<<20 || !utf8.ValidString(request.CustomPrompt) {
				return "", invalid("custom inline action requires a prompt up to 1 MiB")
			}
		} else {
			return "", invalid("invalid inline action")
		}
	}
	if request.Scope.DocumentID != "" && request.Scope.DocumentID != request.Target.DocumentID {
		return "", invalid("inline target belongs to a different document")
	}
	d, source, err := inlineSource(ctx, a.workspace.store, request.Target)
	if err != nil {
		return "", err
	}
	scope := ai.Scope{ProjectID: d.ProjectID, DocumentID: d.ID}
	if request.Scope.ProjectID != "" && request.Scope.ProjectID != scope.ProjectID {
		return "", invalid("inline target belongs to a different project")
	}
	// Copy the selection before retaining it as the review target.
	target := request.Target
	if target.Selection != nil {
		selection := *target.Selection
		target.Selection = &selection
	}
	cfg := a.agentSettings(ctx)
	inlineSummary := summarizePrompt(cmp.Or(request.ActionLabel, request.Instruction, request.Action))
	run := ai.Request{Scope: scope, Harness: request.Harness, Model: request.Model, Effort: request.Effort, ReadOnly: true,
		PromptSummary: inlineSummary,
		ReviewTarget:  inlineReviewTarget{target: target, action: request.Action, harness: request.Harness, model: request.Model, summary: inlineSummary},
		MaxToolRounds: cfg.MaxToolRounds,
		IdleTimeout:   time.Duration(cfg.RunIdleTimeoutMinutes) * time.Minute}
	if request.Action == "design_html" {
		writingContext, err := a.writingContext(ctx, scope, nil)
		if err != nil {
			return "", err
		}
		run.Prompt = ai.HTMLDesignPrompt(writingContext, d.Kind, d.Title, request.Instruction)
	} else if request.Action == "imagine" {
		folder, err := a.workspace.GetOpenFolder(ctx)
		if err != nil || folder.Path == "" || folder.Workspace.ID != scope.ProjectID {
			return "", invalid("open the document's vault to generate an image")
		}
		run.ImageOptions = request.ImageOptions
		run.Prompt = strings.TrimSpace(request.Instruction)
		run.Dir = folder.Path
		run.SaveImage = a.vaultImageWriter(folder.Path)
	} else {
		writingContext, err := a.writingContext(ctx, scope, nil)
		if err != nil {
			return "", err
		}
		if request.Action == "insert" {
			body := d.Body
			offset, _, _ := selectionBounds(body, request.Target.Selection.Start, request.Target.Selection.End)
			source = body[:offset] + "\n[Insert here]\n" + body[offset:]
		}
		run.Prompt = ai.InlinePromptWithOptions(writingContext, request.Action, request.Language, request.Instruction, source, ai.InlinePromptOptions{
			CustomPrompt:     request.CustomPrompt,
			CustomSystemHint: request.CustomSystemHint,
		})
	}
	if run.SaveImage == nil {
		a.useVault(ctx, &run)
	}
	return a.runner.Start(run)
}

func (a *AI) GetUsage(ctx context.Context) ([]ai.HarnessUsage, error) {
	return a.runner.Usage(ctx)
}

// RefreshUsage bypasses the runner's usage TTL cache so explicit user refreshes
// read live provider quota and balances.
func (a *AI) RefreshUsage(ctx context.Context) ([]ai.HarnessUsage, error) {
	return a.runner.RefreshUsage(ctx)
}

// CancelRun stops a run for the user immediately without blocking on any
// thread turn startup lock. A chat the user stopped is not woken by its
// sub-agents until the user writes to it again.
func (a *AI) CancelRun(id string) error {
	a.mu.Lock()
	info, ok := a.threadRuns[id]
	if ok {
		a.stopped[info.threadID] = true
	}
	a.mu.Unlock()
	err := a.runner.Cancel(id)
	if !ok {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	removed, cancelErr := a.chats.store().RemoveSchedulesForSource(ctx, info.threadID)
	if removed && cancelErr == nil {
		a.wakeScheduler()
		a.notifyThreadSchedule(ctx, info.threadID)
	}
	return errors.Join(err, cancelErr)
}

func (a *AI) SetOnThreadRunEnded(fn func(threadID, status string)) {
	a.mu.Lock()
	a.onThreadRunEnded = fn
	a.mu.Unlock()
}

// ActiveRunForThread returns the active run ID for a stored chat thread, if any.
func (a *AI) ActiveRunForThread(threadID string) (string, bool) {
	if a == nil || threadID == "" {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.active[threadID]
	return id, ok && id != ""
}

// RunOrigin returns the recorded origin ("desktop", "phone", "scheduled") for an active thread run.
func (a *AI) RunOrigin(runID string) string {
	if a == nil || runID == "" {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.threadRuns[runID].origin
}

func (a *AI) GetRun(id string) (ai.Run, error) { return a.runner.Get(id) }

func (a *AI) ApplyInlineAction(ctx context.Context, request ApplyInlineRequest) (model.Document, error) {
	target, err := a.runner.ReviewTarget(request.RunID)
	if err != nil {
		return model.Document{}, err
	}
	reviewed, ok := target.(inlineReviewTarget)
	if !ok {
		return model.Document{}, invalid("AI run has no inline review")
	}
	if request.ReplaceBody {
		switch reviewed.action {
		case "translate":
			return model.Document{}, invalid("translation can replace only the selected text")
		case "imagine":
			return model.Document{}, invalid("image generation can only insert at the reviewed position")
		}
	}
	design := reviewed.action == "design_html"
	if design {
		if err := a.workspace.RequireHTMLDesign(); err != nil {
			return model.Document{}, err
		}
		css, err := export.SanitizeCSS(request.Text)
		if err != nil {
			return model.Document{}, err
		}
		request.Text = css
	}
	return a.workspace.applyInline(ctx, reviewed, request.RunID, request.Text, request.ReplaceBody, design)
}

func (w *Workspace) applyInline(ctx context.Context, reviewed inlineReviewTarget, runID, accepted string, replaceBody, design bool) (model.Document, error) {
	target := reviewed.target
	var result model.Document
	if !utf8.ValidString(accepted) || len(accepted) > 2<<20 {
		return result, invalid("invalid replacement text")
	}
	err := w.mutate(ctx, "apply_inline_action", func(tx *store.Store, event *changeSet) error {
		doc, _, err := inlineSource(ctx, tx, target)
		if err != nil {
			return err
		}
		var tools []string
		if reviewed.action != "" {
			tools = []string{"inline:" + reviewed.action}
		}
		beforeSnap, err := tx.CreateSnapshotWithMeta(ctx, doc.ID, target.Version, model.RevisionMeta{
			Label:     "Before inline AI edit",
			Source:    model.RevisionAI,
			Kind:      model.RevisionKindAIBefore,
			RunID:     runID,
			Harness:   reviewed.harness,
			Model:     reviewed.model,
			Summary:   reviewed.summary,
			Tools:     tools,
			CreatedAt: w.nowTimestamp(),
		})
		if err != nil {
			return err
		}
		selection := target.Selection
		if replaceBody {
			selection = nil
		}
		if design {
			doc.HTMLCSS = &accepted
			result, err = tx.UpdateDocument(ctx, doc, target.Version)
		} else {
			doc.Body = replaceSelection(doc.Body, accepted, selection)
			result, err = tx.UpdateDocument(ctx, doc, target.Version)
		}
		if err != nil {
			return err
		}
		afterSnap, err := tx.CreateSnapshotWithMeta(ctx, result.ID, result.Version, model.RevisionMeta{
			Label:     "Inline AI edit",
			Source:    model.RevisionAI,
			Kind:      model.RevisionKindAIAfter,
			RunID:     runID,
			Harness:   reviewed.harness,
			Model:     reviewed.model,
			Summary:   reviewed.summary,
			Tools:     tools,
			CreatedAt: w.nowTimestamp(),
		})
		if err != nil {
			return err
		}
		event.document(result)
		event.entity(beforeSnap.ID, 0)
		event.entity(afterSnap.ID, 0)
		return nil
	})
	return result, err
}

func (a *AI) writingContext(ctx context.Context, scope ai.Scope, skillNames *[]string) (ai.WritingContext, error) {
	var c ai.WritingContext
	if a.browserAccess != nil {
		c.BrowserAccess = a.browserAccess()
	}
	if scope.DocumentID != "" {
		doc, err := a.workspace.GetDocument(ctx, scope.DocumentID)
		if err != nil {
			return c, err
		}
		if doc.ProjectID != scope.ProjectID {
			return c, invalid("document belongs to a different project")
		}
		c.Kind = doc.Kind
		c.Open = openItem(doc)
	}
	if scope.ProjectID != "" {
		if _, err := a.workspace.GetProject(ctx, scope.ProjectID); err != nil {
			return c, err
		}
	}
	if a.skills != nil {
		c.Skills = slices.Clone(a.skills())
		if skillNames != nil {
			c.Skills = slices.DeleteFunc(c.Skills, func(skill ai.SkillSummary) bool {
				return !slices.Contains(*skillNames, skill.Name)
			})
		}
	}
	return c, nil
}

// openItem summarizes the scoped document for the chat prompt.
func openItem(doc model.Document) *ai.OpenItem {
	switch doc.Kind {
	case model.DocumentPresentation:
		item := &ai.OpenItem{ID: doc.ID, Title: doc.Title}
		if deck, err := presentations.Parse(doc.Body); err == nil {
			item.Slides = len(deck.Slides)
			item.Blank = blankDeck(deck)
		}
		return item
	case model.DocumentSpreadsheet:
		item := &ai.OpenItem{ID: doc.ID, Title: doc.Title, Sheets: []string{}}
		for _, sheet := range spreadsheets.FromStored(doc.Body).SheetInfos() {
			item.Sheets = append(item.Sheets, sheet.Name)
		}
		return item
	case model.DocumentBrowser:
		item := &ai.OpenItem{ID: doc.ID, Title: doc.Title}
		if parsed, err := trail.Parse(doc.Body); err == nil {
			ob := &ai.OpenBrowser{
				ActiveNode:  parsed.Meta.ActiveNode,
				Pages:       make([]ai.OpenBrowserPage, 0, len(parsed.Nodes)),
				Annotations: make([]ai.OpenBrowserAnnotation, 0, len(parsed.Annotations)),
			}
			for _, n := range parsed.Nodes {
				ob.Pages = append(ob.Pages, ai.OpenBrowserPage{
					ID:     n.ID,
					Title:  n.Title,
					URL:    n.URL,
					Active: n.Active,
				})
			}
			for _, a := range parsed.Annotations {
				quote := a.Quote
				if quote == "" && !a.PageLevel && a.ElementLabel == "" && a.Exact != "" {
					quote = a.Exact
				}
				ob.Annotations = append(ob.Annotations, ai.OpenBrowserAnnotation{
					ID:           a.ID,
					NodeID:       a.NodeID,
					Quote:        quote,
					ElementLabel: a.ElementLabel,
					Body:         a.Body,
					PageLevel:    a.PageLevel,
					Unanchored:   a.Unanchored,
				})
			}
			item.Browser = ob
		}
		return item
	case model.DocumentDesign:
		p := design.BuildPreview(doc.Body)
		return &ai.OpenItem{ID: doc.ID, Title: doc.Title, Blank: p.LayerCount == 0, DesignLayers: p.LayerCount}
	case model.DocumentCanvas:
		item := &ai.OpenItem{ID: doc.ID, Title: doc.Title}
		parsed := canvas.ParseBody(doc.Body)
		if !parsed.Corrupt {
			summary := canvas.Summary(parsed.Scene)
			item.Canvas = &ai.OpenCanvas{
				ObjectCount:    summary.ObjectCount,
				ReadOnly:       parsed.ReadOnly,
				ReadOnlyReason: parsed.ReadOnlyReason,
			}
			item.Blank = summary.ObjectCount == 0
		}
		return item
	}
	return &ai.OpenItem{ID: doc.ID, Title: doc.Title}
}

// blankDeck reports a fresh deck: at most one slide, with no text, media or notes.
func blankDeck(deck presentations.Deck) bool {
	if len(deck.Slides) > 1 {
		return false
	}
	for _, slide := range deck.Slides {
		if strings.TrimSpace(slide.Notes) != "" {
			return false
		}
		for _, el := range slide.Elements {
			if el.Type != presentations.ElementText || strings.TrimSpace(el.Text) != "" {
				return false
			}
		}
	}
	return true
}

func inlineSource(ctx context.Context, db *store.Store, target InlineTarget) (model.Document, string, error) {
	doc, err := db.GetDocument(ctx, target.DocumentID)
	if err != nil {
		return doc, "", err
	}
	if doc.Version != target.Version {
		return doc, "", &model.Error{Code: model.ErrConflict, Message: "document changed since the inline target was captured"}
	}
	body := doc.Body
	if selection := target.Selection; selection != nil {
		start, end, ok := selectionBounds(body, selection.Start, selection.End)
		if !ok || textareaText(body[start:end]) != selection.Text {
			return doc, "", invalid("selection does not match the saved text")
		}
		body = body[start:end]
	}
	return doc, body, nil
}

func replaceSelection(body, text string, selection *InlineSelection) string {
	if selection == nil {
		return text
	}
	start, end, _ := selectionBounds(body, selection.Start, selection.End)
	return body[:start] + text + body[end:]
}

// Textarea selection offsets are UTF-16 code units. Reject offsets that split a surrogate pair.
func selectionBounds(text string, start, end int) (int, int, bool) {
	if start < 0 || end < start {
		return 0, 0, false
	}
	first, units := -1, 0
	for index := 0; index <= len(text); {
		if units == start {
			first = index
		}
		if units == end {
			return first, index, first >= 0
		}
		if index == len(text) {
			break
		}
		r, size := utf8.DecodeRuneInString(text[index:])
		if r == '\r' && index+size < len(text) && text[index+size] == '\n' {
			size++
		}
		index += size
		units++
		if r > 0xffff {
			units++
		}
	}
	return 0, 0, false
}

var textareaNewlines = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func textareaText(text string) string { return textareaNewlines.Replace(text) }

// UnboundProject reports whether a project exists in a database that has never registered a vault.
func (w *Workspace) UnboundProject(ctx context.Context, id string) (bool, error) {
	roots, err := w.store.VaultRoots(ctx)
	if err != nil || len(roots) != 0 {
		return false, err
	}
	cards, err := readVaultSetting[[]string](ctx, w.store, openVaultsKey)
	if err != nil || len(cards) != 0 {
		return false, err
	}
	_, err = w.GetProject(ctx, id)
	if errors.Is(err, model.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (a *AI) DiscardRemoteFiles(files []ai.ChatAttachment) {
	a.runner.DiscardStaged(files)
}

// RemoteSkillNames excludes descriptions, paths and instruction bodies.
func (a *AI) RemoteSkillNames() []string {
	var names []string
	if a != nil && a.skills != nil {
		for _, s := range a.skills() {
			names = append(names, s.Name)
		}
	}
	return names
}
