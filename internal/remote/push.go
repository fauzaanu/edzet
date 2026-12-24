package remote

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/remote/transport"
)

const (
	chatPushCoalesceInterval    = 50 * time.Millisecond
	sidebarPushCoalesceInterval = 150 * time.Millisecond
)

type pushEnvelope struct {
	RID    int64  `json:"rid"`
	Push   string `json:"push"`
	Seq    uint64 `json:"seq"`
	TS     int64  `json:"ts"`
	Resync bool   `json:"resync,omitempty"`
	Data   any    `json:"data"`
}

// pushHub manages server-initiated encrypted push frames for one active
// remote session. It never blocks desktop event emitters: coalescable topics
// ("chat" deltas and "sidebar" invalidations) are buffered and flushed on
// short timers, and if the transport push channel is full, intermediate frames
// are dropped and the next flushed frame sets resync: true.
type pushHub struct {
	mu      sync.Mutex
	peer    context.Context
	caps    peerCaps
	seq     atomic.Uint64
	dropped bool

	// Subscription filter (optional; set by client "subscribe" op).
	subProjectID string
	subThreadID  string
	follow       bool

	// Coalescing state.
	chatPending  map[string]map[string]any // threadId -> latest delta payload
	chatTimer    *time.Timer
	sidebarTimer *time.Timer
	sidebarData  map[string]any
}

func newPushHub() *pushHub {
	return &pushHub{
		follow:      true,
		chatPending: make(map[string]map[string]any),
	}
}

func (h *pushHub) AttachPeer(peer context.Context, caps peerCaps) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.peer = peer
	h.caps = caps
	h.dropped = false
	h.follow = true
	h.subProjectID = ""
	h.subThreadID = ""
	clear(h.chatPending)
	if h.chatTimer != nil {
		h.chatTimer.Stop()
		h.chatTimer = nil
	}
	if h.sidebarTimer != nil {
		h.sidebarTimer.Stop()
		h.sidebarTimer = nil
	}
	h.sidebarData = nil
}

func (h *pushHub) DetachPeer(peer context.Context) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.peer != peer {
		return
	}
	h.peer = nil
	h.caps = peerCaps{}
	clear(h.chatPending)
	if h.chatTimer != nil {
		h.chatTimer.Stop()
		h.chatTimer = nil
	}
	if h.sidebarTimer != nil {
		h.sidebarTimer.Stop()
		h.sidebarTimer = nil
	}
	h.sidebarData = nil
}

func (h *pushHub) SetSubscription(projectID, threadID string, follow *bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subProjectID = projectID
	h.subThreadID = threadID
	if follow != nil {
		h.follow = *follow
	}
}

func (h *pushHub) canPushLocked() bool {
	return h.peer != nil && h.peer.Err() == nil && h.caps.push
}

func (h *pushHub) sendLocked(topic string, data any, coalescable bool) {
	if !h.canPushLocked() {
		return
	}
	env := pushEnvelope{
		RID:    0,
		Push:   topic,
		Seq:    h.seq.Add(1),
		TS:     time.Now().UnixMilli(),
		Resync: h.dropped,
		Data:   data,
	}
	raw, err := json.Marshal(env)
	if err != nil || len(raw) > transport.MaxFramePayload {
		return
	}
	frame := raw
	if h.caps.gzip && len(raw) >= transport.GzipThreshold {
		if packed := transport.PackJSON(raw, true); len(packed) <= transport.MaxFramePayload {
			frame = packed
		}
	}
	if transport.Push(h.peer, frame) {
		h.dropped = false
	} else if coalescable {
		h.dropped = true
	} else {
		h.dropped = true
	}
}

func (h *pushHub) PushImmediate(topic string, data any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sendLocked(topic, data, false)
}

func (h *pushHub) PushFollow(data map[string]any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.follow {
		return
	}
	h.sendLocked("follow", data, false)
}

func (h *pushHub) PushSidebar(projectID, reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.canPushLocked() {
		return
	}
	h.sidebarData = map[string]any{
		"projectId": projectID,
		"reason":    reason,
	}
	if h.sidebarTimer == nil {
		h.sidebarTimer = time.AfterFunc(sidebarPushCoalesceInterval, h.flushSidebar)
	}
}

func (h *pushHub) flushSidebar() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sidebarTimer = nil
	if h.sidebarData == nil {
		return
	}
	data := h.sidebarData
	h.sidebarData = nil
	h.sendLocked("sidebar", data, true)
}

func (h *pushHub) PushChatDelta(threadID string, data map[string]any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.canPushLocked() {
		return
	}
	// If the client subscribed to a specific thread, only stream token deltas
	// for that active thread.
	if h.subThreadID != "" && threadID != "" && h.subThreadID != threadID {
		return
	}
	h.chatPending[threadID] = data
	if h.chatTimer == nil {
		h.chatTimer = time.AfterFunc(chatPushCoalesceInterval, h.flushChat)
	}
}

func (h *pushHub) flushChat() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.chatTimer = nil
	if len(h.chatPending) == 0 {
		return
	}
	for tid, data := range h.chatPending {
		delete(h.chatPending, tid)
		h.sendLocked("chat", data, true)
	}
}

func (h *pushHub) PushChatImmediate(threadID string, data map[string]any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.chatPending, threadID)
	h.sendLocked("chat", data, false)
}

// Manager event notification hooks (called from cmd/edzet/desktop.go).

func (m *Manager) currentPushHub() (*pushHub, *access) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == nil || m.current.session == nil {
		return nil, nil
	}
	return m.current.session.push, m.current.access
}

// NotifyRunEvent forwards live AI run events to the connected phone when it
// negotiated the "push" capability.
func (m *Manager) NotifyRunEvent(event ai.Event) {
	hub, acc := m.currentPushHub()
	if hub == nil {
		return
	}
	projectID := event.Scope.ProjectID
	if projectID == "" {
		return
	}
	// Resolve threadID via run lookup when available.
	threadID := ""
	origin := ""
	running := event.Kind != "completed" && event.Kind != "error" && event.Kind != "cancelled"
	if acc != nil {
		if tid := acc.threadForRun(event.RunID); tid != "" {
			threadID = tid
		}
		if ro, ok := acc.ai.(runOriginReader); ok {
			origin = ro.RunOrigin(event.RunID)
		}
	}
	if origin == "" {
		origin = "desktop"
	}

	switch event.Kind {
	case "delta", "tool", "mcp", "thinking":
		payload := map[string]any{
			"projectId": projectID,
			"threadId":  threadID,
			"event":     "delta",
			"runId":     event.RunID,
			"running":   true,
			"origin":    origin,
			"status":    "running",
		}
		if event.Kind == "delta" && event.Text != "" {
			payload["streamDelta"] = phoneText(event.Text, 16<<10)
		}
		hub.PushChatDelta(threadID, payload)
	case "started", "completed", "error", "cancelled":
		status := event.Kind
		if status == "started" {
			status = "running"
		}
		payload := map[string]any{
			"projectId": projectID,
			"threadId":  threadID,
			"event":     "status",
			"runId":     event.RunID,
			"running":   running,
			"origin":    origin,
			"status":    status,
		}
		hub.PushChatImmediate(threadID, payload)
	}
}

// NotifyChatChanged forwards committed chat message/thread/schedule changes.
func (m *Manager) NotifyChatChanged(event chat.Changed) {
	hub, _ := m.currentPushHub()
	if hub == nil {
		return
	}
	if event.Operation == "schedule_created" || event.Operation == "schedule_updated" ||
		event.Operation == "schedule_cancelled" || event.Operation == "schedule_fired" {
		ev := "updated"
		switch event.Operation {
		case "schedule_created":
			ev = "created"
		case "schedule_cancelled":
			ev = "cancelled"
		case "schedule_fired":
			ev = "fired"
		}
		hub.PushImmediate("schedule", map[string]any{
			"projectId": event.ProjectID,
			"threadId":  event.ThreadID,
			"event":     ev,
		})
		return
	}
	hub.PushChatImmediate(event.ThreadID, map[string]any{
		"projectId": event.ProjectID,
		"threadId":  event.ThreadID,
		"event":     "committed",
	})
}

// NotifySubagentChanged forwards sub-agent lifecycle events.
func (m *Manager) NotifySubagentChanged(event chat.SubagentChanged) {
	hub, _ := m.currentPushHub()
	if hub == nil {
		return
	}
	projectID := ""
	if m.workspace != nil {
		if _, proj, ok := m.workspace.ActiveProjectSnapshot(); ok {
			projectID = proj.ID
		}
	}
	hub.PushImmediate("subagent", map[string]any{
		"projectId":      projectID,
		"parentThreadId": event.ParentThreadID,
		"task":           projectSubagent(event.Subagent),
	})
}

// NotifyWorkspaceChanged forwards lightweight sidebar invalidations.
func (m *Manager) NotifyWorkspaceChanged(event app.WorkspaceChangedEvent) {
	hub, _ := m.currentPushHub()
	if hub == nil {
		return
	}
	reason := "workspace"
	if event.Operation == "update_document" || event.Operation == "save_document" {
		reason = "save"
	}
	projectID := ""
	if len(event.ProjectIDs) > 0 {
		projectID = event.ProjectIDs[0]
	}
	hub.PushSidebar(projectID, reason)
}

// NotifyFollow forwards sanitized live agent following events (never paths or tool args).
func (m *Manager) NotifyFollow(event ai.Event) {
	hub, _ := m.currentPushHub()
	if hub == nil || event.Scope.ProjectID == "" || event.Scope.DocumentID == "" {
		return
	}
	kind := "document"
	if event.Kind != "" {
		switch event.Kind {
		case "document", "presentation", "spreadsheet", "design", "canvas", "browser":
			kind = event.Kind
		}
	}
	label := phoneText(event.Text, 160)
	hub.PushFollow(map[string]any{
		"projectId":  event.Scope.ProjectID,
		"documentId": event.Scope.DocumentID,
		"kind":       kind,
		"label":      label,
		"created":    event.Status == "created",
	})
}

// NotifyProjectChanged pushes an immediate project-switch frame.
func (m *Manager) NotifyProjectChanged(projectID, projectName string, noProject bool) {
	hub, _ := m.currentPushHub()
	if hub == nil {
		return
	}
	hub.PushImmediate("project", map[string]any{
		"projectId":   projectID,
		"projectName": projectName,
		"noProject":   noProject,
	})
}
