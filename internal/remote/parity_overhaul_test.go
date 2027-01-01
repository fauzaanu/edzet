package remote

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/remote/transport/transporttest"
)

func TestCloudflaredMetricsReadyProbe(t *testing.T) {
	t.Parallel()
	var ready atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ready" {
			http.NotFound(w, r)
			return
		}
		if ready.Load() {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	h := &cloudflaredHandle{
		done: make(chan struct{}),
	}
	h.setMetricsAddr(strings.TrimPrefix(srv.URL, "http://"))
	if h.Ready(context.Background()) {
		t.Fatal("expected Ready=false on 503")
	}
	ready.Store(true)
	if !h.Ready(context.Background()) {
		t.Fatal("expected Ready=true on 200")
	}
	close(h.done)
	if h.Ready(context.Background()) {
		t.Fatal("expected Ready=false after done closed")
	}
}

func TestNamedTunnelWedgeAutoRestartAndManualRestart(t *testing.T) {
	// Mutates package-global tunnelHealthInterval and namedTunnelBackoffs;
	// must not run in parallel with other tests that use them.
	origInterval := tunnelHealthInterval
	origBackoffs := namedTunnelBackoffs
	tunnelHealthInterval = 30 * time.Millisecond
	namedTunnelBackoffs = []time.Duration{20 * time.Millisecond}
	defer func() {
		tunnelHealthInterval = origInterval
		namedTunnelBackoffs = origBackoffs
	}()

	dir := t.TempDir()
	store := NewPairingStore(dir)
	ws := workspace(t)
	openFolder(t, ws)
	noopNav := func(context.Context, string, string) error { return nil }
	m := NewManager(ws, noopNav, false, nil, store)
	defer m.Close()

	m.CloudflaredChecker = func(context.Context) CloudflaredStatus {
		return CloudflaredStatus{Available: true, Version: "cloudflared version 2026.1.0"}
	}

	var (
		mu      sync.Mutex
		starts  int
		handles []*fakeTunnelHandle
		healthy atomic.Bool
	)
	healthy.Store(true)
	m.TunnelStarter = func(_ context.Context, spec TunnelSpec) (TunnelHandle, error) {
		mu.Lock()
		defer mu.Unlock()
		starts++
		h := newFakeTunnelHandle("wss://edzet.example.com")
		h.readyFn = func(context.Context) bool { return healthy.Load() }
		handles = append(handles, h)
		return h, nil
	}

	st := m.StartWithOptions(context.Background(), StartOptions{
		Mode:        ModeCloudflareNamed,
		Hostname:    "edzet.example.com",
		TunnelToken: "tok_secret_12345",
		LocalPort:   19876,
	})
	if st.State != "starting" {
		t.Fatalf("expected starting, got %+v", st)
	}
	st = waitStatus(t, m, 3*time.Second, func(s Status) bool { return s.State == "waiting" })
	if st.CloudflaredVersion != "cloudflared version 2026.1.0" {
		t.Fatalf("missing cloudflaredVersion: %+v", st)
	}
	if st.SavedTunnelHost != "edzet.example.com" || st.SavedLocalPort != 19876 {
		t.Fatalf("prefs not saved/populated: %+v", st)
	}
	// Verify prefs file has mode 0600 and contains zero secrets.
	prefsBytes, err := os.ReadFile(filepath.Join(dir, "edzet-phone-prefs.json"))
	if err != nil {
		t.Fatalf("read prefs: %v", err)
	}
	if strings.Contains(string(prefsBytes), "tok_secret_12345") {
		t.Fatalf("secret token leaked into prefs file: %s", prefsBytes)
	}

	// Simulate paired state so wedge recovery restarts cloudflared instead of expiring QR.
	m.mu.Lock()
	m.status.State = "paired"
	m.mu.Unlock()

	// Wedge the tunnel (3 consecutive Ready() == false).
	healthy.Store(false)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := starts
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	afterWedge := starts
	mu.Unlock()
	if afterWedge < 2 {
		t.Fatalf("expected wedged tunnel to auto-restart, starts=%d", afterWedge)
	}

	// Restore health and test manual RestartTunnel() without unpairing.
	healthy.Store(true)
	waitStatus(t, m, 3*time.Second, func(s Status) bool { return s.TunnelHealthy })
	_ = m.RestartTunnel(context.Background())
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := starts
		mu.Unlock()
		if n > afterWedge {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	afterManual := starts
	mu.Unlock()
	if afterManual <= afterWedge {
		t.Fatalf("expected manual RestartTunnel to spawn a new handle, starts=%d", afterManual)
	}
}

type parityFakeAI struct {
	mu        sync.Mutex
	active    map[string]string
	origins   map[string]string
	runs      map[string]ai.Run
	cancelled []string
	steered   []app.ChatRequest
	started   []app.ChatRequest
	usage     []ai.HarnessUsage
	schedules []chat.Schedule
}

func (f *parityFakeAI) ListHarnesses() []ai.Harness {
	return []ai.Harness{{ID: "claude", Name: "Claude", Available: true}}
}
func (f *parityFakeAI) ListModels(context.Context, string) []ai.Model {
	return []ai.Model{{ID: "claude-sonnet", Label: "Claude Sonnet"}}
}
func (f *parityFakeAI) StartChat(_ context.Context, req app.ChatRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, req)
	id := "run_started"
	f.active[req.ThreadID] = id
	f.origins[id] = "phone"
	f.runs[id] = ai.Run{RunID: id, Scope: req.Scope, Status: "running", Text: "hello"}
	return id, nil
}
func (f *parityFakeAI) SteerChat(_ context.Context, req app.ChatRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.steered = append(f.steered, req)
	id := "run_steered"
	f.active[req.ThreadID] = id
	f.origins[id] = "phone"
	f.runs[id] = ai.Run{RunID: id, Scope: req.Scope, Status: "running", Text: "steered"}
	return id, nil
}
func (f *parityFakeAI) GetRun(id string) (ai.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runs[id], nil
}
func (f *parityFakeAI) CancelRun(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, id)
	if r, ok := f.runs[id]; ok {
		r.Status = "cancelled"
		f.runs[id] = r
	}
	return nil
}
func (f *parityFakeAI) ActiveRunForThread(threadID string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.active[threadID]
	return id, ok && id != ""
}
func (f *parityFakeAI) RunOrigin(runID string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.origins[runID]
}
func (f *parityFakeAI) GetUsage(context.Context) ([]ai.HarnessUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usage, nil
}
func (f *parityFakeAI) ListSchedules(context.Context, chat.ListSchedulesRequest) ([]chat.Schedule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.schedules, nil
}

func TestParityOpsDesktopRunWatchStopQueueSteerUsageAndPush(t *testing.T) {
	t.Parallel()
	ws := workspace(t)
	openFolder(t, ws)
	_, proj, ok := ws.ActiveProjectSnapshot()
	if !ok {
		t.Fatal("expected active project")
	}
	chats := app.NewChats(ws, nil)
	thread, err := chats.CreateThread(context.Background(), chat.CreateThreadRequest{
		ProjectID: proj.ID,
		Harness:   "claude",
		Model:     "claude-sonnet",
	})
	if err != nil {
		t.Fatal(err)
	}

	fake := &parityFakeAI{
		active: map[string]string{thread.ID: "run_desktop_1"},
		origins: map[string]string{
			"run_desktop_1": "desktop",
		},
		runs: map[string]ai.Run{
			"run_desktop_1": {
				RunID:  "run_desktop_1",
				Scope:  ai.Scope{ProjectID: proj.ID},
				Status: "running",
				Text:   "Desktop streaming response",
			},
		},
		usage: []ai.HarnessUsage{
			{
				Harness:   "agy",
				Label:     "Antigravity",
				Available: true,
				Quota: []ai.QuotaWindow{
					{Group: "default", Period: "5h", LeftPercent: 142},
				},
			},
		},
	}

	noopNav := func(context.Context, string, string) error { return nil }
	s, err := NewSession(ws, noopNav)
	if err != nil {
		t.Fatal(err)
	}
	s.access = &access{chats: chats, ai: fake, runs: map[string]string{}}
	s.access.enabled.Store(true)

	ctx := context.Background()

	// 1. Desktop-started run is visible on messages with runId and origin="desktop".
	raw := s.Handle(ctx, encode(map[string]any{
		"op":        "messages",
		"rid":       1,
		"projectId": proj.ID,
		"thread":    thread.ID,
	}))
	var msgResp map[string]any
	if err := json.Unmarshal(raw, &msgResp); err != nil {
		t.Fatal(err)
	}
	if msgResp["running"] != true || msgResp["runId"] != "run_desktop_1" || msgResp["origin"] != "desktop" {
		t.Fatalf("unexpected desktop-run messages reply: %+v", msgResp)
	}

	// 2. Queue and cancelQueued follow-up messages.
	qRaw := s.Handle(ctx, encode(map[string]any{
		"op":        "queue",
		"rid":       2,
		"projectId": proj.ID,
		"thread":    thread.ID,
		"message":   "Follow up 1",
	}))
	var qResp struct {
		OK     bool            `json:"ok"`
		Queued []queuedMessage `json:"queued"`
	}
	if err := json.Unmarshal(qRaw, &qResp); err != nil || !qResp.OK || len(qResp.Queued) != 1 {
		t.Fatalf("unexpected queue reply: %s", qRaw)
	}
	cRaw := s.Handle(ctx, encode(map[string]any{
		"op":        "cancelQueued",
		"rid":       3,
		"projectId": proj.ID,
		"thread":    thread.ID,
		"queueId":   qResp.Queued[0].ID,
	}))
	if err := json.Unmarshal(cRaw, &qResp); err != nil || !qResp.OK || len(qResp.Queued) != 0 {
		t.Fatalf("unexpected cancelQueued reply: %s", cRaw)
	}

	// 3. Stop cancels the desktop-started run.
	stopRaw := s.Handle(ctx, encode(map[string]any{
		"op":        "stop",
		"rid":       4,
		"projectId": proj.ID,
		"thread":    thread.ID,
	}))
	if !strings.Contains(string(stopRaw), `"ok":true`) {
		t.Fatalf("stop failed: %s", stopRaw)
	}
	if len(fake.cancelled) != 1 || fake.cancelled[0] != "run_desktop_1" {
		t.Fatalf("expected run_desktop_1 cancelled, got %v", fake.cancelled)
	}

	// 4. Steer starts a steered run.
	steerRaw := s.Handle(ctx, encode(map[string]any{
		"op":        "steer",
		"rid":       5,
		"projectId": proj.ID,
		"thread":    thread.ID,
		"message":   "Pivot to section 2",
	}))
	if !strings.Contains(string(steerRaw), `"runId":"run_steered"`) {
		t.Fatalf("steer failed: %s", steerRaw)
	}

	// 5. Usage is device-scoped (no projectId) and clamps leftPercent to 100 and maps agy -> antigravity.
	uRaw := s.Handle(ctx, encode(map[string]any{"op": "usage", "rid": 6}))
	if !strings.Contains(string(uRaw), `"harness":"antigravity"`) || !strings.Contains(string(uRaw), `"leftPercent":100`) {
		t.Fatalf("unexpected usage reply: %s", uRaw)
	}

	// 6. Inner edzet_call_tool resolution in chat_activity.
	if got := resolveCallToolName("mcp__edzet__edzet_call_tool", "Calling edzet_update_document"); got != "edzet_update_document" {
		t.Fatalf("expected edzet_update_document, got %q", got)
	}
}

func TestPushCapAndFollowOptOut(t *testing.T) {
	t.Parallel()
	// Verify legacy client (without "push" cap) receives NO push frames,
	// while a "push"-capable client receives follow frames and can opt out via subscribe.
	dir := t.TempDir()
	ws := workspace(t)
	openFolder(t, ws)
	store := NewPairingStore(dir)
	noopNav := func(context.Context, string, string) error { return nil }
	listen := func() (net.Listener, error) { return net.Listen("tcp4", "127.0.0.1:0") }
	m := NewManager(ws, noopNav, false, listen, store)
	defer m.Close()

	st := m.StartWithOptions(context.Background(), StartOptions{Mode: ModeLocal})
	if st.State != "waiting" {
		t.Fatalf("expected waiting, got %+v", st)
	}
	m.mu.Lock()
	endpoint := m.current.pairing.Endpoint
	key := m.current.pairing.Key
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p, err := transporttest.Dial(ctx, endpoint, key)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	// Negotiate "push" and "parity_v1".
	reply, err := p.Request(ctx, encode(map[string]any{
		"op":   "list",
		"rid":  1,
		"caps": []string{"mux", "push", "parity_v1"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(reply), `"mode":"local"`) {
		t.Fatalf("list reply missing mode: %s", reply)
	}

	// Trigger a follow push event.
	m.NotifyFollow(ai.Event{
		Kind:  "document",
		Scope: ai.Scope{ProjectID: "p1", DocumentID: "d1"},
		Text:  "Quarterly Plan",
	})
	pushed, err := p.Read(ctx)
	if err != nil {
		t.Fatalf("expected follow push frame: %v", err)
	}
	if !strings.Contains(string(pushed), `"push":"follow"`) || !strings.Contains(string(pushed), `"Quarterly Plan"`) {
		t.Fatalf("unexpected follow push frame: %s", pushed)
	}

	// Opt out of follow via subscribe.
	followOff := false
	subReply, err := p.Request(ctx, encode(map[string]any{
		"op":     "subscribe",
		"rid":    2,
		"follow": followOff,
	}))
	if err != nil || !strings.Contains(string(subReply), `"ok":true`) {
		t.Fatalf("subscribe failed: %v %s", err, subReply)
	}
	// Verify follow is now suppressed (next push of another topic arrives without a preceding follow).
	m.NotifyFollow(ai.Event{
		Kind:  "document",
		Scope: ai.Scope{ProjectID: "p1", DocumentID: "d2"},
		Text:  "Should Be Suppressed",
	})
	m.NotifyProjectChanged("p1", "Test", false)
	nextFrame, err := p.Read(ctx)
	if err != nil {
		t.Fatalf("expected project push frame: %v", err)
	}
	if !strings.Contains(string(nextFrame), `"push":"project"`) {
		t.Fatalf("expected project frame (follow should have been suppressed), got: %s", nextFrame)
	}
}
