package remote

import (
	"cmp"
	"context"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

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

type threadMsgState struct {
	count    int
	lastID   string
	seq      int
	lastLive []phoneActivity
}

type access struct {
	enabled     atomic.Bool
	catalog     chatCatalog
	preferences ModelPreferenceReader
	chats       *app.Chats
	subagents   *app.Subagents
	ai          assistant

	mu             sync.Mutex
	life           context.Context
	cancel         context.CancelFunc
	upload         *chatUpload
	runs           map[string]string // only turns started by this grant
	queued         map[string][]queuedMessage
	providersCache *cachedProviders
	threadLastMsg  map[string]threadMsgState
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
	a.queued = nil
	if a.upload != nil {
		a.upload.timer.Stop()
		a.upload = nil
	}
	a.catalog = nil
	a.providersCache = nil
	a.threadLastMsg = nil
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

// onProjectChanged clears transient project-scoped caches and staged uploads
// while keeping the grant enabled and active chat runs alive across switches.
func (a *access) onProjectChanged() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.upload != nil {
		a.upload.timer.Stop()
		a.upload = nil
	}
	a.providersCache = nil
	a.threadLastMsg = nil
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
	RID      *int64   `json:"rid,omitempty"`
	Caps     []string `json:"caps,omitempty"`
	Rev      string   `json:"rev,omitempty"`
	Mode     string   `json:"mode,omitempty"`
	Index    int      `json:"index,omitempty"`
	Sheet    *int     `json:"sheet,omitempty"`
	RowStart int      `json:"rowStart,omitempty"`
	RowCount int      `json:"rowCount,omitempty"`
	Binary   bool     `json:"binary,omitempty"`
	// Chat delta streaming parameters
	StreamOffset     *int   `json:"streamOffset,omitempty"`
	ActivityCount    *int   `json:"activityCount,omitempty"`
	LastMessageID    string `json:"lastMessageId,omitempty"`
	LastMessageCount *int   `json:"lastMessageCount,omitempty"`
	// Browser v2 parameters
	Format    string   `json:"format,omitempty"`
	Quality   int      `json:"quality,omitempty"`
	MaxWidth  int      `json:"maxWidth,omitempty"`
	MaxHeight int      `json:"maxHeight,omitempty"`
	LastHash  string   `json:"lastHash,omitempty"`
	X         *float64 `json:"x,omitempty"`
	Y         *float64 `json:"y,omitempty"`
	DX        *float64 `json:"dx,omitempty"`
	DY        *float64 `json:"dy,omitempty"`
	Width     int      `json:"width,omitempty"`
	Height    int      `json:"height,omitempty"`
	DPR       float64  `json:"dpr,omitempty"`
	Mobile    bool     `json:"mobile,omitempty"`
	Reset     bool     `json:"reset,omitempty"`
	Text      string   `json:"text,omitempty"`
	Key       string   `json:"key,omitempty"`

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
	ObjectID   string `json:"objectId,omitempty"`
	Color      string `json:"color,omitempty"`
	Follow     *bool  `json:"follow,omitempty"`
	QueueID    string `json:"queueId,omitempty"`
	TaskID     string `json:"taskId,omitempty"`
	ScheduleID string `json:"scheduleId,omitempty"`
	Refresh    bool   `json:"refresh,omitempty"`
}

func (q command) onlySidebarFields() bool {
	if q.Op != "sidebar" {
		return false
	}
	cleared := q
	cleared.Op, cleared.ProjectID, cleared.RID, cleared.Rev = "", "", nil, ""
	return reflect.ValueOf(cleared).IsZero()
}

func (q command) onlyBrowserFields() bool {
	cleared := q
	cleared.request = request{}
	cleared.RID = nil
	cleared.Kind, cleared.Value = "", ""
	cleared.Format, cleared.Quality, cleared.MaxWidth, cleared.MaxHeight, cleared.LastHash = "", 0, 0, 0, ""
	cleared.X, cleared.Y, cleared.DX, cleared.DY = nil, nil, nil, nil
	cleared.Width, cleared.Height, cleared.DPR, cleared.Mobile, cleared.Reset = 0, 0, 0, false, false
	cleared.Text, cleared.Key = "", ""
	return reflect.ValueOf(cleared).IsZero()
}

func (s *Session) allowed() bool { return s.access != nil && s.access.enabled.Load() }

func (s *Session) chatDocument(ctx context.Context, projectID, id string) bool {
	if id == "" {
		return true
	}
	_, ok := s.visibleDocument(ctx, projectID, id)
	return ok
}

func (s *Session) action(ctx context.Context, q command, bin []byte) []byte {
	denied := failure("denied")
	if !s.allowed() {
		return denied
	}
	ap, fail := s.requireProject(ctx, q.ProjectID)
	if fail != nil {
		return fail
	}
	a := s.access
	life := a.permission()
	if life == nil {
		return denied
	}
	peer := peerOf(ctx)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(life, cancel)
	defer stop()
	if life.Err() != nil {
		return denied
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	bad := failure("unavailable")
	answer := map[string]any{"ok": true}
	switch q.Op {
	case "canvasAction":
		return s.handleCanvasAction(ctx, q)
	case "chatRename", "chatArchive", "chatRestore", "chatArchived":
		return s.chatHistoryAction(ctx, ap, q)
	case "chatSettings":
		a.invalidateProviders()
		if !s.chatDocument(ctx, ap.project.ID, q.DocumentID) || !a.chatSettings(ctx, q, answer) {
			return denied
		}
	case "threads":
		if !s.chatDocument(ctx, ap.project.ID, q.DocumentID) {
			return denied
		}
		page, err := a.chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: ap.project.ID, AllDocuments: q.DocumentID == "", DocumentID: q.DocumentID, Limit: 40, Cursor: q.Cursor})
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
		answer["providers"] = a.chatProviders(ctx, ap.project.ID)
	case "newChat":
		var settings chat.Thread
		if !s.chatDocument(ctx, ap.project.ID, q.DocumentID) || !a.selectChatSettings(ctx, &settings, q) {
			return denied
		}
		if life.Err() != nil {
			return denied
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		// Leave the title empty so Chats names it after the first message.
		t, err := a.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: ap.project.ID, DocumentID: q.DocumentID, Harness: settings.Harness, Model: settings.Model, Effort: settings.Effort})
		if err != nil {
			return bad
		}
		answer["thread"] = t.ID
	case "subagents":
		return s.handleSubagents(ctx, ap, q)
	case "subagentMessages":
		return s.handleSubagentMessages(ctx, ap, q)
	case "cancelSubagent":
		return s.handleCancelSubagent(ctx, ap, q)
	case "schedules":
		return s.handleSchedules(ctx, ap, q)
	case "cancelSchedule":
		return s.handleCancelSchedule(ctx, ap, q)
	case "messages", "send", "stop", "chatUpload", "steer", "queue", "cancelQueued":
		t, err := a.chats.GetThread(ctx, q.Thread)
		if err != nil || t.ProjectID != ap.project.ID || t.Relation != chat.RelationChat || t.ArchivedAt != "" || !s.chatDocument(ctx, ap.project.ID, q.DocumentID) {
			return denied
		}
		a.mu.Lock()
		id, tracked := a.runs[t.ID]
		a.mu.Unlock()
		fromPhone := tracked
		if !tracked {
			if finder, ok := a.ai.(activeRunFinder); ok {
				if activeID, ok := finder.ActiveRunForThread(t.ID); ok {
					id = activeID
					tracked = true
				}
			}
		}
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
			if run.Scope.ProjectID != ap.project.ID || run.RunID != id || life.Err() != nil {
				return denied
			}
			if run.Status != "queued" && run.Status != "running" {
				if fromPhone {
					a.mu.Lock()
					if a.runs[t.ID] == id {
						delete(a.runs, t.ID)
					}
					a.mu.Unlock()
				}
				tracked = false
			}
		}
		switch q.Op {
		case "chatUpload":
			if tracked {
				return failure("busy")
			}
			return a.uploadPart(peer, q, bin)
		case "send":
			if tracked {
				return failure("busy")
			}
			return s.send(ctx, life, peer, ap, t, q)
		case "steer":
			return s.handleSteer(ctx, life, peer, ap, t, q)
		case "queue":
			queued, ok := a.enqueueMessage(t.ID, q.Message)
			if !ok {
				return failure("invalid")
			}
			if s.push != nil {
				s.push.PushChatImmediate(t.ID, map[string]any{
					"projectId": ap.project.ID,
					"threadId":  t.ID,
					"event":     "queue",
					"queued":    queued,
				})
			}
			return encode(map[string]any{"ok": true, "queued": queued})
		case "cancelQueued":
			queued, _ := a.cancelQueuedMessage(t.ID, q.QueueID)
			if s.push != nil {
				s.push.PushChatImmediate(t.ID, map[string]any{
					"projectId": ap.project.ID,
					"threadId":  t.ID,
					"event":     "queue",
					"queued":    queued,
				})
			}
			return encode(map[string]any{"ok": true, "queued": queued})
		case "stop":
			if !tracked || a.ai.CancelRun(id) != nil {
				return bad
			}
		case "messages":
			// Fast chat_delta path: when a run is active and committed messages
			// haven't changed, skip ListMessages and historical activityByItem.
			if tracked && q.Cursor == "" && (q.StreamOffset != nil || q.ActivityCount != nil || q.LastMessageID != "" || q.LastMessageCount != nil) {
				if delta, ok := a.tryMessageDelta(ap.project.ID, t, run, q); ok {
					if life.Err() != nil {
						return denied
					}
					if !s.stillActive(ctx, ap) {
						return s.projectMismatchReply(ctx)
					}
					return encode(delta)
				}
			}
			page, err := a.chats.ListMessages(ctx, t.ID, q.Cursor, 16)
			if err != nil {
				return bad
			}
			if q.Cursor == "" {
				lastID, lastSeq := "", 0
				if len(page.Items) > 0 {
					lastID = page.Items[0].ID
					lastSeq = page.Items[0].Seq
				}
				a.mu.Lock()
				if a.threadLastMsg == nil {
					a.threadLastMsg = make(map[string]threadMsgState)
				}
				a.threadLastMsg[t.ID] = threadMsgState{count: t.MessageCount, lastID: lastID, seq: lastSeq}
				a.mu.Unlock()
				answer["messageCount"] = t.MessageCount
				if lastID != "" {
					answer["lastMessageId"] = lastID
				}
				if !tracked {
					answer["options"] = a.threadOptions(t)
				}
				if tracked && run.RunID != "" {
					answer["runId"] = run.RunID
					origin := "desktop"
					if fromPhone {
						origin = "phone"
					}
					if ro, ok := a.ai.(runOriginReader); ok {
						if o := ro.RunOrigin(run.RunID); o != "" {
							origin = o
						}
					}
					answer["origin"] = origin
				}
				if queued := a.listQueued(t.ID); len(queued) > 0 {
					answer["queued"] = queued
				}
			}
			answer["harness"], answer["model"], answer["effort"] = t.Harness, t.Model, t.Effort
			messagePage(answer, page, run, tracked, q.Cursor == "")
			projectActivity(answer, ap.project.ID, t, page, run, q.Cursor == "")
			if q.Cursor == "" {
				if stream, ok := answer["stream"].(string); ok {
					answer["streamOffset"] = len(stream)
				}
				if acts, ok := answer["activity"].([]phoneActivity); ok {
					answer["activityOffset"] = len(acts)
					if tracked {
						snap := append([]phoneActivity(nil), acts...)
						a.mu.Lock()
						if st, exists := a.threadLastMsg[t.ID]; exists {
							st.lastLive = snap
							a.threadLastMsg[t.ID] = st
						}
						a.mu.Unlock()
					}
				}
			}
		}
	default:
		return s.sidebarAction(ctx, ap, q)
	}
	if life.Err() != nil {
		return denied
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	return encode(answer)
}

func (s *Session) send(ctx, life, peer context.Context, ap activeProject, t chat.Thread, q command) []byte {
	a := s.access
	if q.DocumentID != "" {
		t.DocumentID = q.DocumentID
	}
	agents, validOptions := a.options(q.Options, &t)
	if !validOptions || (strings.TrimSpace(q.Message) == "" && q.Upload == "") || (q.DocumentID == "" && !s.chatDocument(ctx, ap.project.ID, t.DocumentID)) || !a.selectChatSettings(ctx, &t, q) {
		return failure("denied")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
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
	still := s.stillActive(ctx, ap)
	if !ok || !still || ctx.Err() != nil || life.Err() != nil {
		a.mu.Lock()
		if a.life == life {
			delete(a.runs, t.ID)
		}
		a.mu.Unlock()
		if !still && ctx.Err() == nil && life.Err() == nil {
			return s.projectMismatchReply(ctx)
		}
		return failure("invalid")
	}
	id, err := a.ai.StartChat(ctx, app.ChatRequest{
		Attachments: files, SubagentsEnabled: agents,
		Remote: true, ThreadID: t.ID, Scope: ai.Scope{ProjectID: ap.project.ID, DocumentID: t.DocumentID},
		Message: q.Message, Harness: t.Harness, Model: t.Model, Effort: t.Effort,
		SkillMode: t.SkillMode, SkillNames: t.SkillNames,
	})
	if id != "" && err == nil {
		files = nil // runner releases the staged files after terminal delivery
	}
	a.mu.Lock()
	valid := life.Err() == nil && ctx.Err() == nil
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

func (a *access) tryMessageDelta(projectID string, t chat.Thread, run ai.Run, q command) (map[string]any, bool) {
	a.mu.Lock()
	cached, hasCached := a.threadLastMsg[t.ID]
	a.mu.Unlock()
	if !hasCached {
		return nil, false
	}
	if q.LastMessageCount == nil || *q.LastMessageCount != t.MessageCount || cached.count != t.MessageCount {
		return nil, false
	}
	if q.LastMessageID != "" && q.LastMessageID != cached.lastID {
		return nil, false
	}
	streamText := phoneText(run.Text, 64<<10)
	streamOff := 0
	if q.StreamOffset != nil {
		streamOff = *q.StreamOffset
	}
	if streamOff < 0 || streamOff > len(streamText) {
		return nil, false
	}
	// If the stream hit the 64 KiB clip boundary and the client hasn't received
	// the clipped text yet, or if streamOff lands inside a multibyte UTF-8 rune,
	// fall back to a full snapshot so we never split a UTF-8 sequence.
	if len(run.Text) > 64<<10 && streamOff != len(streamText) {
		return nil, false
	}
	if streamOff < len(streamText) && !utf8.RuneStart(streamText[streamOff]) {
		return nil, false
	}
	live := livePhoneActivity(projectID, cached.seq+1, run)
	actOff := 0
	if q.ActivityCount != nil {
		actOff = *q.ActivityCount
	}
	if actOff < 0 || actOff > len(live) {
		return nil, false
	}
	liveDelta := make([]phoneActivity, 0, len(live)-actOff)
	for i, row := range live {
		if i >= actOff || i >= len(cached.lastLive) || cached.lastLive[i] != row {
			liveDelta = append(liveDelta, row)
		}
	}
	snap := append([]phoneActivity(nil), live...)
	a.mu.Lock()
	if st, exists := a.threadLastMsg[t.ID]; exists && st.count == cached.count && st.lastID == cached.lastID {
		st.lastLive = snap
		a.threadLastMsg[t.ID] = st
	}
	a.mu.Unlock()
	return map[string]any{
		"ok":                true,
		"delta":             true,
		"running":           true,
		"streamOffset":      len(streamText),
		"streamDelta":       streamText[streamOff:],
		"activityOffset":    len(live),
		"liveActivityDelta": liveDelta,
	}, true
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
