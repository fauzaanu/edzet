package remote

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
)

type assistant interface {
	ListHarnesses() []ai.Harness
	ListModels(context.Context, string) []ai.Model
	StartChat(context.Context, app.ChatRequest) (string, error)
	GetRun(string) (ai.Run, error)
	CancelRun(string) error
}

type access struct {
	enabled     atomic.Bool
	catalog     chatCatalog
	preferences ModelPreferenceReader
	chats       *app.Chats
	ai          assistant

	mu     sync.Mutex
	life   context.Context
	cancel context.CancelFunc
	upload *chatUpload
	runs   map[string]string // only turns started by this grant
}

// Revocation can run under the manager lock. Never call the runner under
// that lock. StartChat may still be returning a new run ID (see send).
func (a *access) revoke() {
	a.mu.Lock()
	a.enabled.Store(false)
	if a.cancel != nil {
		a.cancel()
		a.life, a.cancel = nil, nil
	}
	runs := a.runs
	a.runs = nil
	if a.upload != nil {
		a.upload.timer.Stop()
		a.upload = nil
	}
	a.catalog = nil
	a.mu.Unlock()
	if len(runs) != 0 {
		go func() {
			for _, id := range runs {
				if id != "" {
					_ = a.ai.CancelRun(id)
				}
			}
		}()
	}
}

func (a *access) permission() context.Context {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.enabled.Load() {
		return nil
	}
	if a.life == nil {
		a.life, a.cancel = context.WithCancel(context.Background())
		if a.runs == nil {
			a.runs = make(map[string]string)
		}
	}
	return a.life
}

// ConfigureChat supplies the services available after the pairing handshake.
func (m *Manager) ConfigureChat(chats *app.Chats, assistant assistant) {
	m.chats = chats
	m.ai = assistant
}

type command struct {
	request
	Options  string  `json:"options,omitempty"`
	Upload   string  `json:"upload,omitempty"`
	Version  int     `json:"version"`
	Offset   int     `json:"offset"`
	Thread   string  `json:"thread"`
	Message  string  `json:"message"`
	Cursor   string  `json:"cursor"`
	Harness  string  `json:"harness"`
	Model    *string `json:"model,omitempty"`
	Effort   *string `json:"effort,omitempty"`
	Kind     string  `json:"kind"`
	FolderID string  `json:"folderId"`
	Value    string  `json:"value"`
}

func (s *Session) allowed() bool { return s.access != nil && s.access.enabled.Load() }

func (s *Session) chatDocument(ctx context.Context, id string) bool {
	if id == "" {
		return true
	}
	_, ok := s.visibleDocument(ctx, id)
	return ok
}

func (s *Session) action(ctx context.Context, q command) []byte {
	denied := failure("denied")
	if !s.allowed() || q.ProjectID != s.projectID {
		return denied
	}
	a := s.access
	life := a.permission()
	if life == nil {
		return denied
	}
	peer := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(life, cancel)
	defer stop()
	if _, ok := s.active(ctx); !ok || life.Err() != nil {
		return denied
	}
	bad := failure("unavailable")
	answer := map[string]any{"ok": true}
	switch q.Op {
	case "chatRename", "chatArchive", "chatRestore", "chatArchived":
		return s.chatHistoryAction(ctx, q)
	case "chatSettings":
		if !s.chatDocument(ctx, q.DocumentID) || !a.chatSettings(ctx, q, answer) {
			return denied
		}
	case "threads":
		if !s.chatDocument(ctx, q.DocumentID) {
			return denied
		}
		page, err := a.chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: s.projectID, AllDocuments: q.DocumentID == "", DocumentID: q.DocumentID, Limit: 40, Cursor: q.Cursor})
		if err != nil {
			return bad
		}
		items := []map[string]string{}
		for _, t := range page.Items {
			title := t.Title
			if title == "" {
				title = "New chat"
			}
			items = append(items, map[string]string{"id": t.ID, "title": title, "harness": t.Harness, "model": t.Model, "effort": t.Effort, "count": strconv.Itoa(t.MessageCount), "at": cmp.Or(t.LastMessageAt, t.UpdatedAt, t.CreatedAt)})
		}
		answer["items"] = items
		answer["cursor"] = page.NextCursor
		if _, ok := a.ai.(composerService); ok {
			answer["skills"] = a.skills()
			answer["attachmentLimit"] = maxUpload
		}
		answer["providers"] = a.chatProviders(ctx, s.projectID)
	case "newChat":
		var settings chat.Thread
		if !s.chatDocument(ctx, q.DocumentID) || !a.selectChatSettings(ctx, &settings, q) {
			return denied
		}
		if _, ok := s.active(ctx); !ok || life.Err() != nil {
			return denied
		}
		// Leave the title empty so Chats names it after the first message.
		t, err := a.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: s.projectID, DocumentID: q.DocumentID, Harness: settings.Harness, Model: settings.Model, Effort: settings.Effort})
		if err != nil {
			return bad
		}
		answer["thread"] = t.ID
	case "messages", "send", "stop", "chatUpload":
		t, err := a.chats.GetThread(ctx, q.Thread)
		if err != nil || t.ProjectID != s.projectID || t.Relation != chat.RelationChat || t.ArchivedAt != "" || !s.chatDocument(ctx, q.DocumentID) {
			return denied
		}
		a.mu.Lock()
		id, tracked := a.runs[t.ID]
		a.mu.Unlock()
		if life.Err() != nil {
			return denied
		}
		var run ai.Run
		if tracked {
			if id == "" {
				return failure("busy")
			}
			run, err = a.ai.GetRun(id)
			if err != nil {
				return bad
			}
			if run.Scope.ProjectID != s.projectID || run.RunID != id || life.Err() != nil {
				return denied
			}
			if run.Status != "queued" && run.Status != "running" {
				a.mu.Lock()
				if a.runs[t.ID] == id {
					delete(a.runs, t.ID)
				}
				a.mu.Unlock()
				tracked = false
			}
		}
		switch q.Op {
		case "chatUpload":
			if tracked {
				return failure("busy")
			}
			return a.uploadPart(peer, q)
		case "send":
			if tracked {
				return failure("busy")
			}
			return s.send(ctx, life, peer, t, q)
		case "stop":
			if !tracked || a.ai.CancelRun(id) != nil {
				return bad
			}
		case "messages":
			page, err := a.chats.ListMessages(ctx, t.ID, q.Cursor, 16)
			if err != nil {
				return bad
			}
			if q.Cursor == "" && !tracked {
				answer["options"] = a.threadOptions(t)
			}
			answer["harness"], answer["model"], answer["effort"] = t.Harness, t.Model, t.Effort
			messagePage(answer, page, run, tracked, q.Cursor == "")
			projectActivity(answer, s.projectID, t, page, run, q.Cursor == "")
		}
	default:
		return s.sidebarAction(ctx, q)
	}
	if _, ok := s.active(ctx); !ok || life.Err() != nil {
		return denied
	}
	return encode(answer)
}

func (s *Session) send(ctx, life, peer context.Context, t chat.Thread, q command) []byte {
	a := s.access
	if q.DocumentID != "" {
		t.DocumentID = q.DocumentID
	}
	agents, validOptions := a.options(q.Options, &t)
	if !validOptions || (strings.TrimSpace(q.Message) == "" && q.Upload == "") || (q.DocumentID == "" && !s.chatDocument(ctx, t.DocumentID)) || !a.selectChatSettings(ctx, &t, q) {
		return failure("denied")
	}
	if _, ok := s.active(ctx); !ok {
		return failure("denied")
	}

	// Reserve this thread before calling the desktop. Unrelated threads can
	// still stream or stop while a provider is starting.
	a.mu.Lock()
	if life.Err() != nil || ctx.Err() != nil {
		a.mu.Unlock()
		return failure("denied")
	}
	if _, busy := a.runs[t.ID]; busy {
		a.mu.Unlock()
		return failure("busy")
	}
	a.runs[t.ID] = ""
	a.mu.Unlock()

	files, ok := a.takeFiles(ctx, peer, q)
	if len(files) > 0 {
		defer func() {
			if files != nil {
				a.ai.(composerService).DiscardRemoteFiles(files)
			}
		}()
	}
	if _, active := s.active(ctx); !ok || !active || ctx.Err() != nil || life.Err() != nil {
		a.mu.Lock()
		if a.life == life {
			delete(a.runs, t.ID)
		}
		a.mu.Unlock()
		return failure("invalid")
	}
	id, err := a.ai.StartChat(ctx, app.ChatRequest{
		Attachments: files, SubagentsEnabled: agents,
		Remote: true, ThreadID: t.ID, Scope: ai.Scope{ProjectID: s.projectID, DocumentID: t.DocumentID},
		Message: q.Message, Harness: t.Harness, Model: t.Model, Effort: t.Effort,
		SkillMode: t.SkillMode, SkillNames: t.SkillNames,
	})
	if id != "" && err == nil {
		files = nil // runner releases the staged files after terminal delivery
	}
	_, active := s.active(ctx)
	a.mu.Lock()
	valid := active && life.Err() == nil && ctx.Err() == nil
	if a.life == life {
		if valid && err == nil && id != "" {
			a.runs[t.ID] = id
		} else {
			delete(a.runs, t.ID)
		}
	}
	a.mu.Unlock()
	if !valid {
		if id != "" {
			_ = a.ai.CancelRun(id)
		}
		return failure("denied")
	}
	if err != nil || id == "" {
		return failure("unavailable")
	}
	return encode(map[string]bool{"ok": true})
}

// Bound the projection, including JSON escaping, without exposing provider
// sessions, tool arguments, attachments, or private reasoning.
func phoneText(text string, limit int) string {
	short, clipped := chat.Clip(text, limit)
	if clipped {
		return short + "…"
	}
	return short
}

func messagePage(answer map[string]any, page chat.MessagePage, run ai.Run, running, latest bool) {
	items := []map[string]string{}
	// Runner status changes just before Chats commits its terminal reply.
	// Fill that gap on the newest page and avoid duplicating a committed reply.
	if latest && run.RunID != "" && len(page.Items) > 0 {
		last := page.Items[0]
		if last.RunID == run.RunID {
			if last.Role == "assistant" {
				running = false
			} else if !running {
				items = append(items, map[string]string{"role": "assistant", "text": phoneText(run.Text, 64<<10), "status": run.Status})
			}
		}
	}
	if running {
		answer["running"] = true
		answer["stream"] = phoneText(run.Text, 64<<10)
	}
	// JSON escapes each input byte to at most six bytes. Together with
	// the 64 KiB stream this fits in the 1 MiB transport envelope.
	const historyBytes = 100 << 10
	remaining := historyBytes
	files := map[int][]string{}
	for _, m := range page.Items {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		var names []string
		cost := 0
		if m.Role == "user" {
			for _, file := range m.Attachments {
				if len(names) < ai.MaxChatAttachments && safeFileName(file.Name) {
					names = append(names, file.Name)
					cost += len(file.Name) + 4
				}
			}
		}
		if remaining < len(m.Text)+cost && remaining < historyBytes {
			page.NextCursor = chat.EncodeCursor(strconv.Itoa(m.Seq + 1))
			break
		}
		if len(names) > 0 {
			files[len(items)] = names
			remaining -= cost
		}
		text := phoneText(m.Text, remaining)
		remaining = max(0, remaining-len(text))
		items = append(items, map[string]string{"role": m.Role, "text": text, "status": m.Status})
	}
	if len(files) > 0 {
		answer["filesByItem"] = files
	}
	answer["items"] = items
	answer["cursor"] = page.NextCursor
}
