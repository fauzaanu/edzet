package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultDiagnosticCap is the bounded capacity for console and network diagnostic ring buffers.
	DefaultDiagnosticCap = 200

	maxTrackedRequests = 500
)

// Readiness specifies which lifecycle event Navigate waits for.
type Readiness string

const (
	ReadinessLoad             Readiness = "load"
	ReadinessDOMContentLoaded Readiness = "domContentLoaded"
	ReadinessNone             Readiness = "none"
)

var (
	// ErrHumanOnlyDialog is returned when automation attempts to answer an HTTP authentication challenge.
	ErrHumanOnlyDialog = errors.New("cdp: HTTP authentication challenge is human-only and cannot be dismissed programmatically")
	// ErrInvalidReadiness is returned when Navigate receives an unknown readiness mode.
	ErrInvalidReadiness = errors.New("cdp: invalid navigation readiness mode")
)

// ConsoleEntry records a single console or browser log diagnostic message.
type ConsoleEntry struct {
	Source     string    `json:"source"`
	Level      string    `json:"level"`
	Text       string    `json:"text"`
	URL        string    `json:"url,omitempty"`
	LineNumber int       `json:"lineNumber,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	SessionID  string    `json:"sessionId,omitempty"`
}

// NetworkEntry records a failed network request or HTTP response with status >= 400.
type NetworkEntry struct {
	RequestID     string            `json:"requestId"`
	URL           string            `json:"url"`
	Method        string            `json:"method,omitempty"`
	ResourceType  string            `json:"resourceType,omitempty"`
	Status        int               `json:"status,omitempty"`
	StatusText    string            `json:"statusText,omitempty"`
	ErrorText     string            `json:"errorText,omitempty"`
	Canceled      bool              `json:"canceled,omitempty"`
	BlockedReason string            `json:"blockedReason,omitempty"`
	MimeType      string            `json:"mimeType,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	Timestamp     time.Time         `json:"timestamp"`
	SessionID     string            `json:"sessionId,omitempty"`
}

// DialogInfo describes an open JavaScript dialog or human-only HTTP auth challenge.
type DialogInfo struct {
	Type          string `json:"type"` // "alert", "confirm", "prompt", "beforeunload", or "httpAuth"
	Message       string `json:"message"`
	DefaultPrompt string `json:"defaultPrompt,omitempty"`
	URL           string `json:"url,omitempty"`
	HumanOnly     bool   `json:"humanOnly,omitempty"`
	Origin        string `json:"origin,omitempty"`
	Realm         string `json:"realm,omitempty"`
	Scheme        string `json:"scheme,omitempty"`
}

// MediaPlayerError captures a sanitized Chromium CDP Media.playerErrorsRaised entry.
type MediaPlayerError struct {
	PlayerID   string   `json:"playerId,omitempty"`
	ErrorType  string   `json:"errorType"`
	Code       int      `json:"code"`
	StackFiles []string `json:"stackFiles,omitempty"`
	Summary    string   `json:"summary,omitempty"`
}

// FrameSessionInfo tracks an attached child target/iframe CDP session.
type FrameSessionInfo struct {
	SessionID string `json:"sessionId"`
	TargetID  string `json:"targetId"`
	FrameID   string `json:"frameId"`
	Type      string `json:"type"`
	URL       string `json:"url,omitempty"`
	Title     string `json:"title,omitempty"`
}

// NavigateResult describes the outcome of PageSession.Navigate.
type NavigateResult struct {
	FrameID  string `json:"frameId,omitempty"`
	LoaderID string `json:"loaderId,omitempty"`
	URL      string `json:"url"`
}

// RingBuffer is a bounded FIFO ring buffer safe for single-lock ownership.
type RingBuffer[T any] struct {
	items []T
	cap   int
	start int
	count int
}

// NewRingBuffer constructs a RingBuffer with capacity cap (defaults to DefaultDiagnosticCap if <= 0).
func NewRingBuffer[T any](capacity int) *RingBuffer[T] {
	if capacity <= 0 {
		capacity = DefaultDiagnosticCap
	}
	return &RingBuffer[T]{
		items: make([]T, capacity),
		cap:   capacity,
	}
}

// Add appends item, overwriting the oldest entry when full.
func (r *RingBuffer[T]) Add(item T) {
	if r.count < r.cap {
		idx := (r.start + r.count) % r.cap
		r.items[idx] = item
		r.count++
		return
	}
	r.items[r.start] = item
	r.start = (r.start + 1) % r.cap
}

// Items returns a copy of buffered entries in chronological order (oldest first).
func (r *RingBuffer[T]) Items() []T {
	if r.count == 0 {
		return nil
	}
	out := make([]T, r.count)
	for i := 0; i < r.count; i++ {
		out[i] = r.items[(r.start+i)%r.cap]
	}
	return out
}

// Len returns the current number of buffered entries.
func (r *RingBuffer[T]) Len() int {
	return r.count
}

// Clear resets the buffer.
func (r *RingBuffer[T]) Clear() {
	var zero T
	for i := range r.items {
		r.items[i] = zero
	}
	r.start = 0
	r.count = 0
}

// SessionOption configures a PageSession.
type SessionOption func(*PageSession)

// WithRefNamespace sets the namespace prefix used in aria-ref=<ns>-<gen>-<seq> identifiers.
func WithRefNamespace(ns string) SessionOption {
	return func(s *PageSession) {
		s.refs = NewRefStore(ns)
	}
}

// WithDiagnosticCap overrides the console and network diagnostic ring buffer capacity.
func WithDiagnosticCap(cap int) SessionOption {
	return func(s *PageSession) {
		if cap > 0 {
			s.consoleBuf = NewRingBuffer[ConsoleEntry](cap)
			s.networkBuf = NewRingBuffer[NetworkEntry](cap)
		}
	}
}

// WithChromiumVersion sets the Chromium version string used when building
// emulated mobile User-Agent headers and client hints.
func WithChromiumVersion(version string) SessionOption {
	return func(s *PageSession) {
		if v := strings.TrimSpace(version); v != "" {
			s.chromiumVersion = v
		}
	}
}

type trackedRequest struct {
	url          string
	method       string
	resourceType string
}

// PageSession manages one browser tab's CDP lifecycle, child iframe sessions,
// bounded diagnostic ring buffers, dialog tracking, refs, snapshots, and actions.
type PageSession struct {
	client          *Client
	sessionID       string
	refs            *RefStore
	chromiumVersion string

	ctx    context.Context
	cancel context.CancelFunc
	bgWG   sync.WaitGroup

	mu               sync.RWMutex
	mainFrameID      string
	currentURL       string
	frameToSession   map[string]string
	childSessions    map[string]FrameSessionInfo
	consoleBuf       *RingBuffer[ConsoleEntry]
	networkBuf       *RingBuffer[NetworkEntry]
	requests         map[string]trackedRequest
	requestOrder     []string
	dialog           *DialogInfo
	nextBindingID       uint64
	bindingHandlers     map[string][]bindingHandlerEntry
	nextMediaErrID      uint64
	mediaErrHandlers    []mediaErrHandlerEntry
	domainMu            sync.Mutex
	pageEnabled         bool
	runtimeEnabled      bool
	frameTreeSeeded     bool
	agentDomainsEnabled bool
	diagnosticsEnabled  bool
	mediaEnabled        bool
	docNavGen           atomic.Uint64
	overlayMu           sync.Mutex
	overlayBindingOn    bool
	overlayDocScript    bool
	overlayScriptID     string
	overlayLiveInjected bool
	overlayLoadedGen    uint64
	diagBindingOn       bool
	diagBindingName     string
	diagDocScript       bool
	diagScriptID        string
	diagLiveInjected    bool
	diagLoadedGen       uint64
	unsubs              []func()
	closed              bool
}

type bindingHandlerEntry struct {
	id uint64
	fn func(payload string)
}

type mediaErrHandlerEntry struct {
	id uint64
	fn func(MediaPlayerError)
}

// NewPageSession creates a PageSession bound to client and optional target sessionID.
// Event listeners are registered immediately so Init and subsequent events are never missed.
func NewPageSession(client *Client, sessionID string, opts ...SessionOption) *PageSession {
	ctx, cancel := context.WithCancel(context.Background())
	s := &PageSession{
		client:          client,
		sessionID:       sessionID,
		refs:            NewRefStore("p"),
		chromiumVersion: defaultMobileChromiumVersion,
		ctx:             ctx,
		cancel:          cancel,
		frameToSession: make(map[string]string),
		childSessions:  make(map[string]FrameSessionInfo),
		consoleBuf:      NewRingBuffer[ConsoleEntry](DefaultDiagnosticCap),
		networkBuf:      NewRingBuffer[NetworkEntry](DefaultDiagnosticCap),
		requests:        make(map[string]trackedRequest),
		bindingHandlers: make(map[string][]bindingHandlerEntry),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	s.subscribeEvents()
	return s
}

// InitBase enables only lightweight domains (Page, Runtime) required for
// overlays, cosmetic CSS, dialogs, screenshots, and basic evaluation.
// Heavy renderer domains (DOM, Accessibility, Target.setAutoAttach, Network,
// Log) remain disabled until explicitly requested via EnsureAgentDomains or
// EnsureDiagnostics.
func (s *PageSession) InitBase(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.domainMu.Lock()
	defer s.domainMu.Unlock()

	if !s.pageEnabled {
		if err := s.client.Call(ctx, s.sessionID, "Page.enable", nil, nil); err != nil {
			return fmt.Errorf("cdp: enable Page.enable: %w", err)
		}
		s.pageEnabled = true
	}
	if !s.runtimeEnabled {
		if err := s.client.Call(ctx, s.sessionID, "Runtime.enable", nil, nil); err != nil {
			return fmt.Errorf("cdp: enable Runtime.enable: %w", err)
		}
		s.runtimeEnabled = true
	}
	if !s.frameTreeSeeded {
		s.frameTreeSeeded = true
		var frameTree struct {
			FrameTree struct {
				Frame struct {
					ID  string `json:"id"`
					URL string `json:"url"`
				} `json:"frame"`
			} `json:"frameTree"`
		}
		if err := s.client.Call(ctx, s.sessionID, "Page.getFrameTree", nil, &frameTree); err == nil {
			s.mu.Lock()
			if frameTree.FrameTree.Frame.ID != "" {
				s.mainFrameID = frameTree.FrameTree.Frame.ID
			}
			if frameTree.FrameTree.Frame.URL != "" {
				s.currentURL = frameTree.FrameTree.Frame.URL
			}
			s.mu.Unlock()
		}
	}
	return nil
}

// EnsureAgentDomains lazily enables DOM, Accessibility, and flattened
// Target.setAutoAttach for AI snapshot/inspect/action workflows. Idempotent.
func (s *PageSession) EnsureAgentDomains(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.domainMu.Lock()
	defer s.domainMu.Unlock()
	if s.agentDomainsEnabled {
		return nil
	}
	if err := s.client.Call(ctx, s.sessionID, "DOM.enable", nil, nil); err != nil {
		return fmt.Errorf("cdp: enable DOM.enable: %w", err)
	}
	if err := s.client.Call(ctx, s.sessionID, "Accessibility.enable", nil, nil); err != nil {
		return fmt.Errorf("cdp: enable Accessibility.enable: %w", err)
	}
	if err := s.client.Call(ctx, s.sessionID, "Target.setAutoAttach", map[string]any{
		"autoAttach":             true,
		"waitForDebuggerOnStart": false,
		"flatten":                true,
	}, nil); err != nil {
		return fmt.Errorf("cdp: Target.setAutoAttach: %w", err)
	}
	s.agentDomainsEnabled = true
	return nil
}

// EnsureDiagnostics lazily enables Network and Log domains for diagnostic
// capture. Idempotent.
func (s *PageSession) EnsureDiagnostics(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.domainMu.Lock()
	defer s.domainMu.Unlock()
	if s.diagnosticsEnabled {
		return nil
	}
	if err := s.client.Call(ctx, s.sessionID, "Network.enable", nil, nil); err != nil {
		return fmt.Errorf("cdp: enable Network.enable: %w", err)
	}
	// Best-effort Log.enable and Media.enable so log and media pipeline
	// diagnostics are captured when supported.
	_ = s.client.Call(ctx, s.sessionID, "Log.enable", nil, nil)
	if !s.mediaEnabled {
		_ = s.client.Call(ctx, s.sessionID, "Media.enable", nil, nil)
		s.mediaEnabled = true
	}
	s.diagnosticsEnabled = true
	return nil
}

// Init enables all CDP domains (Page, Runtime, DOM, Accessibility, Network,
// Log, Target.setAutoAttach) eagerly. Passive browsing callers should prefer
// InitBase and rely on lazy EnsureAgentDomains.
func (s *PageSession) Init(ctx context.Context) error {
	if err := s.InitBase(ctx); err != nil {
		return err
	}
	if err := s.EnsureAgentDomains(ctx); err != nil {
		return err
	}
	if err := s.EnsureDiagnostics(ctx); err != nil {
		return err
	}
	return nil
}

// Close detaches this PageSession's event listeners and stops background child-session tasks.
func (s *PageSession) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	unsubs := s.unsubs
	s.unsubs = nil
	s.mu.Unlock()

	for _, unsub := range unsubs {
		if unsub != nil {
			unsub()
		}
	}
	s.cancel()
	s.bgWG.Wait()
	return nil
}

// Client returns the underlying CDP Client.
func (s *PageSession) Client() *Client {
	return s.client
}

// SessionID returns this tab's root CDP session ID.
func (s *PageSession) SessionID() string {
	return s.sessionID
}

// RefStore returns the generation-scoped aria-ref registry for this page session.
func (s *PageSession) RefStore() *RefStore {
	return s.refs
}

// InvalidateRefs bumps the RefStore generation and clears all existing aria-refs.
// Call this on external human takeover or any out-of-band DOM invalidation.
func (s *PageSession) InvalidateRefs() uint64 {
	return s.refs.Invalidate()
}

// FrameSessions returns a snapshot copy of the frameId -> sessionId map for attached child frames.
func (s *PageSession) FrameSessions() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.frameToSession))
	for k, v := range s.frameToSession {
		out[k] = v
	}
	return out
}

// ChildSessions returns a sorted copy of all attached child target/iframe sessions.
func (s *PageSession) ChildSessions() []FrameSessionInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.childSessions) == 0 {
		return nil
	}
	out := make([]FrameSessionInfo, 0, len(s.childSessions))
	for _, info := range s.childSessions {
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SessionID < out[j].SessionID
	})
	return out
}

// ChildSessionIDs returns sorted CDP session IDs for attached child frames.
func (s *PageSession) ChildSessionIDs() []string {
	children := s.ChildSessions()
	if len(children) == 0 {
		return nil
	}
	ids := make([]string, len(children))
	for i, c := range children {
		ids[i] = c.SessionID
	}
	return ids
}

// ConsoleEntries returns a copy of buffered console/log entries (oldest first, capped at 200).
func (s *PageSession) ConsoleEntries() []ConsoleEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.consoleBuf.Items()
}

// NetworkEntries returns a copy of buffered failed or >= 400 network entries (oldest first, capped at 200).
func (s *PageSession) NetworkEntries() []NetworkEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.networkBuf.Items()
}

// ClearDiagnostics empties the console and network diagnostic ring buffers.
func (s *PageSession) ClearDiagnostics() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.consoleBuf.Clear()
	s.networkBuf.Clear()
}

// OpenDialog returns a copy of the currently active JS dialog or HTTP auth challenge, or nil if none.
func (s *PageSession) OpenDialog() *DialogInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.dialog == nil {
		return nil
	}
	cp := *s.dialog
	return &cp
}

// MarkHTTPAuthChallenge records a human-only HTTP authentication challenge on this session.
func (s *PageSession) MarkHTTPAuthChallenge(origin, realm, scheme, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if message == "" {
		message = fmt.Sprintf("HTTP authentication required (%s %s)", scheme, origin)
	}
	s.dialog = &DialogInfo{
		Type:      "httpAuth",
		Message:   RedactSensitive(message),
		Origin:    RedactURL(origin),
		Realm:     realm,
		Scheme:    scheme,
		HumanOnly: true,
	}
}

// ClearHTTPAuthChallenge clears a previously recorded HTTP authentication challenge.
func (s *PageSession) ClearHTTPAuthChallenge() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dialog != nil && s.dialog.HumanOnly {
		s.dialog = nil
	}
}

// Navigate loads rawURL in the main frame and waits according to readiness:
//   - ReadinessLoad ("load"): waits for Page.loadEventFired
//   - ReadinessDOMContentLoaded ("domContentLoaded"): waits for Page.domContentLoadedEventFired
//   - ReadinessNone ("none"): returns immediately after Page.navigate succeeds
func (s *PageSession) Navigate(ctx context.Context, rawURL string, readiness Readiness, timeout time.Duration) (NavigateResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(rawURL) == "" {
		return NavigateResult{}, errors.New("cdp: navigate requires a non-empty url")
	}
	if readiness == "" {
		readiness = ReadinessLoad
	}
	switch readiness {
	case ReadinessLoad, ReadinessDOMContentLoaded, ReadinessNone:
	default:
		return NavigateResult{}, fmt.Errorf("%w: %q", ErrInvalidReadiness, readiness)
	}

	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	var waitCh chan struct{}
	var unsub func()
	switch readiness {
	case ReadinessLoad:
		waitCh = make(chan struct{}, 1)
		unsub = s.client.OnEvent("Page.loadEventFired", func(sid string, _ json.RawMessage) {
			if sid == s.sessionID {
				select {
				case waitCh <- struct{}{}:
				default:
				}
			}
		})
	case ReadinessDOMContentLoaded:
		waitCh = make(chan struct{}, 1)
		unsub = s.client.OnEvent("Page.domContentLoadedEventFired", func(sid string, _ json.RawMessage) {
			if sid == s.sessionID {
				select {
				case waitCh <- struct{}{}:
				default:
				}
			}
		})
	}
	if unsub != nil {
		defer unsub()
	}

	var navResp struct {
		FrameID   string `json:"frameId"`
		LoaderID  string `json:"loaderId"`
		ErrorText string `json:"errorText"`
	}
	if err := s.client.Call(ctx, s.sessionID, "Page.navigate", map[string]any{
		"url": rawURL,
	}, &navResp); err != nil {
		return NavigateResult{}, fmt.Errorf("cdp: Page.navigate: %w", err)
	}
	if navResp.ErrorText != "" {
		return NavigateResult{}, fmt.Errorf("cdp: navigation failed: %s", navResp.ErrorText)
	}

	s.mu.Lock()
	if navResp.FrameID != "" {
		s.mainFrameID = navResp.FrameID
	}
	s.currentURL = rawURL
	s.mu.Unlock()
	s.docNavGen.Add(1)
	s.refs.Invalidate()

	if waitCh != nil {
		select {
		case <-waitCh:
		case <-ctx.Done():
			return NavigateResult{}, fmt.Errorf("cdp: waiting for %s: %w", readiness, ctx.Err())
		case <-s.client.Done():
			return NavigateResult{}, s.client.Err()
		}
	}

	return NavigateResult{
		FrameID:  navResp.FrameID,
		LoaderID: navResp.LoaderID,
		URL:      rawURL,
	}, nil
}

func (s *PageSession) ownsSession(sessionID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if sessionID == s.sessionID {
		return true
	}
	_, ok := s.childSessions[sessionID]
	return ok
}

// Native event receivers must subscribe explicitly, unlike WebSockets.
// Keep their subscriptions and the session's handlers in one place.
var pageEvents = []struct {
	name   string
	handle func(*PageSession, string, json.RawMessage)
}{
	{"Target.attachedToTarget", (*PageSession).handleTargetAttached},
	{"Target.detachedFromTarget", (*PageSession).handleTargetDetached},
	{"Page.frameNavigated", (*PageSession).handleFrameNavigated},
	{"Page.navigatedWithinDocument", (*PageSession).handleNavigatedWithinDocument},
	{"Page.frameDetached", (*PageSession).handleFrameDetached},
	{"Runtime.consoleAPICalled", (*PageSession).handleConsoleAPICalled},
	{"Log.entryAdded", (*PageSession).handleLogEntryAdded},
	{"Network.requestWillBeSent", (*PageSession).handleRequestWillBeSent},
	{"Network.loadingFailed", (*PageSession).handleLoadingFailed},
	{"Network.responseReceived", (*PageSession).handleResponseReceived},
	{"Page.javascriptDialogOpening", (*PageSession).handleDialogOpening},
	{"Page.javascriptDialogClosed", (*PageSession).handleDialogClosed},
	{"Fetch.authRequired", (*PageSession).handleAuthRequired},
	{"Network.authRequired", (*PageSession).handleAuthRequired},
	{"Runtime.bindingCalled", (*PageSession).handleBindingCalled},
	{"Media.playerErrorsRaised", (*PageSession).handleMediaPlayerErrorsRaised},
}

// PageEventNames includes the two temporary waiters used by Navigate.
func PageEventNames() []string {
	names := []string{"Page.loadEventFired", "Page.domContentLoadedEventFired"}
	for _, ev := range pageEvents {
		names = append(names, ev.name)
	}
	return names
}

func (s *PageSession) subscribeEvents() {
	subs := make([]func(), 0, len(pageEvents))
	for _, ev := range pageEvents {
		subs = append(subs, s.client.OnEvent(ev.name, func(id string, params json.RawMessage) {
			ev.handle(s, id, params)
		}))
	}
	s.mu.Lock()
	s.unsubs = append(s.unsubs, subs...)
	s.mu.Unlock()
}

func (s *PageSession) handleTargetAttached(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		SessionID  string `json:"sessionId"`
		FrameID    string `json:"frameId"`
		TargetInfo struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			Title    string `json:"title"`
			URL      string `json:"url"`
		} `json:"targetInfo"`
		WaitingForDebugger bool `json:"waitingForDebugger"`
	}
	if err := json.Unmarshal(params, &evt); err != nil || evt.SessionID == "" {
		return
	}
	frameID := evt.FrameID
	if frameID == "" {
		frameID = evt.TargetInfo.TargetID
	}
	info := FrameSessionInfo{
		SessionID: evt.SessionID,
		TargetID:  evt.TargetInfo.TargetID,
		FrameID:   frameID,
		Type:      evt.TargetInfo.Type,
		URL:       evt.TargetInfo.URL,
		Title:     evt.TargetInfo.Title,
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.childSessions[evt.SessionID] = info
	if frameID != "" {
		s.frameToSession[frameID] = evt.SessionID
	}
	s.bgWG.Add(1)
	s.mu.Unlock()

	// Initialize domains on the newly attached child frame asynchronously so the
	// event dispatcher is never blocked.
	go func() {
		defer s.bgWG.Done()
		initCtx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		defer cancel()
		_ = s.client.Call(initCtx, evt.SessionID, "DOM.enable", nil, nil)
		_ = s.client.Call(initCtx, evt.SessionID, "Accessibility.enable", nil, nil)
		_ = s.client.Call(initCtx, evt.SessionID, "Runtime.enable", nil, nil)
		_ = s.client.Call(initCtx, evt.SessionID, "Target.setAutoAttach", map[string]any{
			"autoAttach":             true,
			"waitForDebuggerOnStart": false,
			"flatten":                true,
		}, nil)
		if evt.WaitingForDebugger {
			_ = s.client.Call(initCtx, evt.SessionID, "Runtime.runIfWaitingForDebugger", nil, nil)
		}
	}()
}

func (s *PageSession) handleTargetDetached(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		SessionID string `json:"sessionId"`
		TargetID  string `json:"targetId"`
	}
	if err := json.Unmarshal(params, &evt); err != nil {
		return
	}

	removed := false
	s.mu.Lock()
	if evt.SessionID != "" {
		if info, ok := s.childSessions[evt.SessionID]; ok {
			delete(s.childSessions, evt.SessionID)
			if info.FrameID != "" && s.frameToSession[info.FrameID] == evt.SessionID {
				delete(s.frameToSession, info.FrameID)
			}
			removed = true
		}
	}
	if !removed && evt.TargetID != "" {
		for sid, info := range s.childSessions {
			if info.TargetID == evt.TargetID || info.FrameID == evt.TargetID {
				delete(s.childSessions, sid)
				if info.FrameID != "" {
					delete(s.frameToSession, info.FrameID)
				}
				removed = true
				break
			}
		}
	}
	s.mu.Unlock()

	if removed {
		s.refs.Invalidate()
	}
}

func (s *PageSession) handleFrameNavigated(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		Frame struct {
			ID       string `json:"id"`
			ParentID string `json:"parentId"`
			URL      string `json:"url"`
		} `json:"frame"`
	}
	if err := json.Unmarshal(params, &evt); err != nil {
		return
	}

	if sessionID == s.sessionID && evt.Frame.ParentID == "" {
		s.mu.Lock()
		if evt.Frame.ID != "" {
			s.mainFrameID = evt.Frame.ID
		}
		if evt.Frame.URL != "" {
			s.currentURL = evt.Frame.URL
		}
		s.mu.Unlock()
		s.docNavGen.Add(1)
		s.refs.Invalidate()
		return
	}

	// Update tracked child frame URL if known.
	if evt.Frame.ID != "" {
		s.mu.Lock()
		if childSID, ok := s.frameToSession[evt.Frame.ID]; ok {
			if info, exists := s.childSessions[childSID]; exists {
				info.URL = evt.Frame.URL
				s.childSessions[childSID] = info
			}
		}
		s.mu.Unlock()
	}
}

func (s *PageSession) handleNavigatedWithinDocument(sessionID string, params json.RawMessage) {
	if sessionID != s.sessionID {
		return
	}
	var evt struct {
		FrameID string `json:"frameId"`
		URL     string `json:"url"`
	}
	if err := json.Unmarshal(params, &evt); err != nil {
		return
	}
	s.mu.Lock()
	if evt.URL != "" && (s.mainFrameID == "" || evt.FrameID == "" || evt.FrameID == s.mainFrameID) {
		s.currentURL = evt.URL
	}
	s.mu.Unlock()
}

func (s *PageSession) handleFrameDetached(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		FrameID string `json:"frameId"`
	}
	if err := json.Unmarshal(params, &evt); err != nil || evt.FrameID == "" {
		return
	}
	s.mu.Lock()
	if childSID, ok := s.frameToSession[evt.FrameID]; ok {
		delete(s.frameToSession, evt.FrameID)
		delete(s.childSessions, childSID)
	}
	s.mu.Unlock()
	s.refs.Invalidate()
}

func (s *PageSession) handleConsoleAPICalled(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		Type string `json:"type"`
		Args []struct {
			Type        string          `json:"type"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"args"`
		Timestamp  float64 `json:"timestamp"`
		StackTrace *struct {
			CallFrames []struct {
				URL        string `json:"url"`
				LineNumber int    `json:"lineNumber"`
			} `json:"callFrames"`
		} `json:"stackTrace"`
	}
	if err := json.Unmarshal(params, &evt); err != nil {
		return
	}

	parts := make([]string, 0, len(evt.Args))
	for _, arg := range evt.Args {
		switch {
		case len(arg.Value) > 0 && string(arg.Value) != "null":
			var str string
			if err := json.Unmarshal(arg.Value, &str); err == nil {
				parts = append(parts, str)
			} else {
				parts = append(parts, string(arg.Value))
			}
		case arg.Description != "":
			parts = append(parts, arg.Description)
		case arg.Type != "":
			parts = append(parts, arg.Type)
		}
	}

	entry := ConsoleEntry{
		Source:    "console",
		Level:     evt.Type,
		Text:      RedactSensitive(strings.Join(parts, " ")),
		Timestamp: cdpTimestamp(evt.Timestamp),
		SessionID: sessionID,
	}
	if evt.StackTrace != nil && len(evt.StackTrace.CallFrames) > 0 {
		entry.URL = RedactURL(evt.StackTrace.CallFrames[0].URL)
		entry.LineNumber = evt.StackTrace.CallFrames[0].LineNumber
	}

	s.mu.Lock()
	s.consoleBuf.Add(entry)
	s.mu.Unlock()
}

func (s *PageSession) handleLogEntryAdded(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		Entry struct {
			Source     string  `json:"source"`
			Level      string  `json:"level"`
			Text       string  `json:"text"`
			URL        string  `json:"url"`
			LineNumber int     `json:"lineNumber"`
			Timestamp  float64 `json:"timestamp"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(params, &evt); err != nil {
		return
	}

	source := evt.Entry.Source
	if source == "" {
		source = "log"
	}
	entry := ConsoleEntry{
		Source:     source,
		Level:      evt.Entry.Level,
		Text:       RedactSensitive(evt.Entry.Text),
		URL:        RedactURL(evt.Entry.URL),
		LineNumber: evt.Entry.LineNumber,
		Timestamp:  cdpTimestamp(evt.Entry.Timestamp),
		SessionID:  sessionID,
	}

	s.mu.Lock()
	s.consoleBuf.Add(entry)
	s.mu.Unlock()
}

func (s *PageSession) handleRequestWillBeSent(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		RequestID string `json:"requestId"`
		Type      string `json:"type"`
		Request   struct {
			URL    string `json:"url"`
			Method string `json:"method"`
		} `json:"request"`
	}
	if err := json.Unmarshal(params, &evt); err != nil || evt.RequestID == "" {
		return
	}

	s.mu.Lock()
	if _, exists := s.requests[evt.RequestID]; !exists {
		s.requestOrder = append(s.requestOrder, evt.RequestID)
		if len(s.requestOrder) > maxTrackedRequests {
			evict := s.requestOrder[0]
			s.requestOrder = s.requestOrder[1:]
			delete(s.requests, evict)
		}
	}
	s.requests[evt.RequestID] = trackedRequest{
		url:          evt.Request.URL,
		method:       evt.Request.Method,
		resourceType: evt.Type,
	}
	s.mu.Unlock()
}

func (s *PageSession) handleLoadingFailed(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		RequestID     string  `json:"requestId"`
		Timestamp     float64 `json:"timestamp"`
		Type          string  `json:"type"`
		ErrorText     string  `json:"errorText"`
		Canceled      bool    `json:"canceled"`
		BlockedReason string  `json:"blockedReason"`
	}
	if err := json.Unmarshal(params, &evt); err != nil {
		return
	}

	s.mu.Lock()
	req := s.requests[evt.RequestID]
	delete(s.requests, evt.RequestID)

	resType := evt.Type
	if resType == "" {
		resType = req.resourceType
	}
	s.networkBuf.Add(NetworkEntry{
		RequestID:     evt.RequestID,
		URL:           RedactURL(req.url),
		Method:        req.method,
		ResourceType:  resType,
		ErrorText:     RedactSensitive(evt.ErrorText),
		Canceled:      evt.Canceled,
		BlockedReason: evt.BlockedReason,
		Timestamp:     cdpTimestamp(evt.Timestamp),
		SessionID:     sessionID,
	})
	s.mu.Unlock()
}

func (s *PageSession) handleResponseReceived(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		RequestID string  `json:"requestId"`
		Timestamp float64 `json:"timestamp"`
		Type      string  `json:"type"`
		Response  struct {
			URL            string            `json:"url"`
			Status         int               `json:"status"`
			StatusText     string            `json:"statusText"`
			MimeType       string            `json:"mimeType"`
			Headers        map[string]string `json:"headers"`
			RequestHeaders map[string]string `json:"requestHeaders"`
		} `json:"response"`
	}
	if err := json.Unmarshal(params, &evt); err != nil {
		return
	}

	s.mu.Lock()
	req := s.requests[evt.RequestID]
	delete(s.requests, evt.RequestID)

	if evt.Response.Status < 400 {
		s.mu.Unlock()
		return
	}

	rawURL := evt.Response.URL
	if rawURL == "" {
		rawURL = req.url
	}
	resType := evt.Type
	if resType == "" {
		resType = req.resourceType
	}

	mergedHeaders := make(map[string]string, len(evt.Response.Headers)+len(evt.Response.RequestHeaders))
	for k, v := range evt.Response.RequestHeaders {
		mergedHeaders[k] = v
	}
	for k, v := range evt.Response.Headers {
		mergedHeaders[k] = v
	}

	s.networkBuf.Add(NetworkEntry{
		RequestID:    evt.RequestID,
		URL:          RedactURL(rawURL),
		Method:       req.method,
		ResourceType: resType,
		Status:       evt.Response.Status,
		StatusText:   RedactSensitive(evt.Response.StatusText),
		MimeType:     evt.Response.MimeType,
		Headers:      RedactHeaders(mergedHeaders),
		Timestamp:    cdpTimestamp(evt.Timestamp),
		SessionID:    sessionID,
	})
	s.mu.Unlock()
}

func (s *PageSession) handleDialogOpening(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		URL           string `json:"url"`
		Message       string `json:"message"`
		Type          string `json:"type"`
		DefaultPrompt string `json:"defaultPrompt"`
	}
	if err := json.Unmarshal(params, &evt); err != nil {
		return
	}
	s.mu.Lock()
	s.dialog = &DialogInfo{
		Type:          evt.Type,
		Message:       RedactSensitive(evt.Message),
		DefaultPrompt: evt.DefaultPrompt,
		URL:           RedactURL(evt.URL),
		HumanOnly:     false,
	}
	s.mu.Unlock()
}

func (s *PageSession) handleDialogClosed(sessionID string, _ json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	s.mu.Lock()
	if s.dialog != nil && !s.dialog.HumanOnly {
		s.dialog = nil
	}
	s.mu.Unlock()
}

func (s *PageSession) handleAuthRequired(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	var evt struct {
		Request struct {
			URL string `json:"url"`
		} `json:"request"`
		AuthChallenge struct {
			Source string `json:"source"`
			Origin string `json:"origin"`
			Scheme string `json:"scheme"`
			Realm  string `json:"realm"`
		} `json:"authChallenge"`
	}
	if err := json.Unmarshal(params, &evt); err != nil {
		return
	}
	origin := evt.AuthChallenge.Origin
	if origin == "" {
		origin = evt.Request.URL
	}
	msg := fmt.Sprintf("HTTP %s authentication required for %s", evt.AuthChallenge.Scheme, RedactURL(origin))
	if evt.AuthChallenge.Realm != "" {
		msg += fmt.Sprintf(" (realm %q)", evt.AuthChallenge.Realm)
	}
	s.mu.Lock()
	s.dialog = &DialogInfo{
		Type:      "httpAuth",
		Message:   msg,
		URL:       RedactURL(evt.Request.URL),
		Origin:    RedactURL(origin),
		Realm:     evt.AuthChallenge.Realm,
		Scheme:    evt.AuthChallenge.Scheme,
		HumanOnly: true,
	}
	s.mu.Unlock()
}

// OnBindingCalled registers fn to receive Runtime.bindingCalled payloads for
// the named binding on this session's main frame. The returned function
// removes the subscription and is safe to call multiple times.
func (s *PageSession) OnBindingCalled(name string, fn func(payload string)) func() {
	if fn == nil || strings.TrimSpace(name) == "" {
		return func() {}
	}
	s.mu.Lock()
	s.nextBindingID++
	id := s.nextBindingID
	if s.bindingHandlers == nil {
		s.bindingHandlers = make(map[string][]bindingHandlerEntry)
	}
	s.bindingHandlers[name] = append(s.bindingHandlers[name], bindingHandlerEntry{id: id, fn: fn})
	s.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			list := s.bindingHandlers[name]
			for i, entry := range list {
				if entry.id == id {
					list = append(list[:i], list[i+1:]...)
					break
				}
			}
			if len(list) == 0 {
				delete(s.bindingHandlers, name)
			} else {
				s.bindingHandlers[name] = list
			}
		})
	}
}

func (s *PageSession) handleBindingCalled(sessionID string, params json.RawMessage) {
	if sessionID != s.sessionID {
		return
	}
	var evt struct {
		Name               string `json:"name"`
		Payload            string `json:"payload"`
		ExecutionContextID int    `json:"executionContextId"`
	}
	if err := json.Unmarshal(params, &evt); err != nil || evt.Name == "" {
		return
	}
	s.mu.RLock()
	if s.closed {
		s.mu.RUnlock()
		return
	}
	entries := s.bindingHandlers[evt.Name]
	if len(entries) == 0 {
		s.mu.RUnlock()
		return
	}
	callbacks := make([]func(string), len(entries))
	for i, e := range entries {
		callbacks[i] = e.fn
	}
	s.mu.RUnlock()

	for _, fn := range callbacks {
		fn(evt.Payload)
	}
}

// OnMediaPlayerError registers fn to receive sanitized Media.playerErrorsRaised
// events from Chromium's media pipeline. The returned function removes the
// subscription and is safe to call multiple times.
func (s *PageSession) OnMediaPlayerError(fn func(MediaPlayerError)) func() {
	if fn == nil {
		return func() {}
	}
	s.mu.Lock()
	s.nextMediaErrID++
	id := s.nextMediaErrID
	s.mediaErrHandlers = append(s.mediaErrHandlers, mediaErrHandlerEntry{id: id, fn: fn})
	s.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			for i, entry := range s.mediaErrHandlers {
				if entry.id == id {
					s.mediaErrHandlers = append(s.mediaErrHandlers[:i], s.mediaErrHandlers[i+1:]...)
					break
				}
			}
		})
	}
}

func (s *PageSession) handleMediaPlayerErrorsRaised(sessionID string, params json.RawMessage) {
	if !s.ownsSession(sessionID) {
		return
	}
	type cdpMediaCause struct {
		ErrorType string          `json:"errorType"`
		Code      int             `json:"code"`
		Data      json.RawMessage `json:"data"`
	}
	var evt struct {
		PlayerID string `json:"playerId"`
		Errors   []struct {
			ErrorType string `json:"errorType"`
			Code      int    `json:"code"`
			Stack     []struct {
				File string `json:"file"`
				Line int    `json:"line"`
			} `json:"stack"`
			Cause []cdpMediaCause `json:"cause"`
			Data  map[string]any  `json:"data"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(params, &evt); err != nil || len(evt.Errors) == 0 {
		return
	}

	s.mu.RLock()
	if s.closed || len(s.mediaErrHandlers) == 0 {
		s.mu.RUnlock()
		return
	}
	handlers := make([]func(MediaPlayerError), len(s.mediaErrHandlers))
	for i, h := range s.mediaErrHandlers {
		handlers[i] = h.fn
	}
	s.mu.RUnlock()

	for _, e := range evt.Errors {
		var files []string
		for _, frame := range e.Stack {
			if f := strings.TrimSpace(frame.File); f != "" {
				files = append(files, f)
			}
		}
		var parts []string
		if e.ErrorType != "" {
			parts = append(parts, e.ErrorType)
		}
		if e.Data != nil {
			if msg, ok := e.Data["message"].(string); ok && strings.TrimSpace(msg) != "" {
				parts = append(parts, RedactSensitive(strings.TrimSpace(msg)))
			}
		}
		for _, c := range e.Cause {
			if c.ErrorType != "" {
				parts = append(parts, c.ErrorType)
			}
		}
		mErr := MediaPlayerError{
			PlayerID:   evt.PlayerID,
			ErrorType:  e.ErrorType,
			Code:       e.Code,
			StackFiles: files,
			Summary:    RedactSensitive(strings.Join(parts, ": ")),
		}
		for _, fn := range handlers {
			fn(mErr)
		}
	}
}

func cdpTimestamp(ts float64) time.Time {
	if ts <= 0 {
		return time.Now().UTC()
	}
	// CDP Runtime/Log timestamps may be milliseconds since epoch, while Network timestamps
	// are monotonic seconds since an arbitrary baseline.
	if ts > 1e12 {
		sec := int64(ts / 1000)
		nsec := int64((ts - float64(sec*1000)) * 1e6)
		return time.Unix(sec, nsec).UTC()
	}
	if ts > 1e9 {
		sec := int64(ts)
		nsec := int64((ts - float64(sec)) * 1e9)
		return time.Unix(sec, nsec).UTC()
	}
	return time.Now().UTC()
}

var (
	reBearerToken = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9\-._~+/]+=*`)
	reAuthHeader  = regexp.MustCompile(`(?i)\b(Authorization|Proxy-Authorization)\s*[:=]\s*[^\r\n;,]+`)
	reCookieKV    = regexp.MustCompile(`(?i)\b(Cookie|Set-Cookie)\s*[:=]\s*[^\r\n]+`)
	reQuerySecret = regexp.MustCompile(`(?i)([?&](?:access_token|id_token|refresh_token|token|api_key|apikey|secret|auth|authorization|cookie|session|session_id|password|passwd|jwt|bearer)=)[^&\s#]+`)
)

var sensitiveHeaderNames = map[string]struct{}{
	"authorization":       {},
	"proxy-authorization": {},
	"cookie":              {},
	"set-cookie":          {},
	"x-api-key":           {},
	"x-auth-token":        {},
	"x-access-token":      {},
	"x-csrf-token":        {},
	"x-xsrf-token":        {},
	"api-key":             {},
}

var sensitiveQueryParams = map[string]struct{}{
	"access_token":  {},
	"id_token":      {},
	"refresh_token": {},
	"token":         {},
	"api_key":       {},
	"apikey":        {},
	"secret":        {},
	"auth":          {},
	"authorization": {},
	"cookie":        {},
	"session":       {},
	"session_id":    {},
	"password":      {},
	"passwd":        {},
	"jwt":           {},
	"bearer":        {},
}

// RedactSensitive scrubs cookies, Authorization headers, bearer/basic tokens, and secret
// query parameters from arbitrary diagnostic strings.
func RedactSensitive(s string) string {
	if s == "" {
		return ""
	}
	s = reAuthHeader.ReplaceAllString(s, "$1: [REDACTED]")
	s = reCookieKV.ReplaceAllString(s, "$1: [REDACTED]")
	s = reBearerToken.ReplaceAllString(s, "$1 [REDACTED]")
	s = reQuerySecret.ReplaceAllString(s, "${1}[REDACTED]")
	return s
}

// RedactHeaders returns a copy of headers with sensitive credentials and cookies redacted.
func RedactHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string]string, len(headers))
	for k, v := range headers {
		lower := strings.ToLower(strings.TrimSpace(k))
		if _, sensitive := sensitiveHeaderNames[lower]; sensitive ||
			strings.Contains(lower, "cookie") ||
			strings.Contains(lower, "token") ||
			strings.Contains(lower, "secret") ||
			strings.Contains(lower, "auth") {
			out[k] = "[REDACTED]"
			continue
		}
		out[k] = RedactSensitive(v)
	}
	return out
}

// RedactURL scrubs userinfo credentials and sensitive query parameters from a URL string.
func RedactURL(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return RedactSensitive(rawURL)
	}
	if u.User != nil {
		u.User = url.User("[REDACTED]")
	}
	if u.RawQuery != "" {
		q := u.Query()
		changed := false
		for key := range q {
			lower := strings.ToLower(key)
			if _, sensitive := sensitiveQueryParams[lower]; sensitive {
				q.Set(key, "[REDACTED]")
				changed = true
			}
		}
		if changed {
			u.RawQuery = q.Encode()
		}
	}
	return RedactSensitive(u.String())
}
