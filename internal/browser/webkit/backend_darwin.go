//go:build darwin && cgo

package webkit

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa -framework Foundation -framework QuartzCore -framework WebKit -framework CoreGraphics
#include "bridge_darwin.h"
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"edzet/internal/browser"
	"edzet/internal/browser/annotations"
	"edzet/internal/model"
)

//go:embed automation.js
var automationJS string

// Ensure C chrome buffer matches browser.MaxChromeRects * 5.
var _ [C.EDZET_WK_CHROME_VALUES]float64 = [browser.MaxChromeRects * 5]float64{}

// Compile-time interface assertions.
var (
	_ browser.Backend               = (*Backend)(nil)
	_ browser.OverlayBackend        = (*Backend)(nil)
	_ browser.ScreenshotBackend     = (*Backend)(nil)
	_ browser.CookieBackend         = (*Backend)(nil)
	_ browser.ContentRulesBackend   = (*Backend)(nil)
	_ browser.DirtyFormProbeBackend = (*Backend)(nil)
	_ browser.DiagnosticsBackend    = (*Backend)(nil)
)

type asyncReply struct {
	ok   bool
	data []byte
	err  string
}

type wkTab struct {
	id            string
	instanceToken string
	checkFile     func() error
	refNS         string
	refGen        uint64
	url           string
	title         string
	visible       bool
	muted         bool
	hasDialog     bool
	bounds        browser.ViewportRect
	lastFindQuery string
	activeMatch   int
}

type wkDiagBucket struct {
	tokens     float64
	lastRefill time.Time
}

const (
	wkDiagMaxPayloadBytes = 8192
	wkDiagBurst           = 16.0
	wkDiagRefillPerSec    = 4.0
	wkMaxAsyncResultBytes = 64 << 20
)

// Backend implements Edzet's macOS Apple WKWebView browser engine.
type Backend struct {
	opts BackendOptions

	mu           sync.RWMutex
	initialized  bool
	cfg          browser.BackendConfig
	tabs         map[string]*wkTab
	onAnnotation func(tabID, instanceToken string, ev annotations.OverlayEvent)
	onDiagnostic func(tabID, instanceToken string, ev browser.DiagnosticEvent)
	lastAdHash   string

	adBlockMu sync.Mutex

	diagLimiterMu sync.Mutex
	diagBuckets   map[string]*wkDiagBucket

	reqSeq    atomic.Int64
	pendingMu sync.Mutex
	pending   map[int64]chan asyncReply
}

// NewBackend creates a macOS WKWebView browser Backend.
func NewBackend(opts ...BackendOptions) *Backend {
	var o BackendOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	return &Backend{
		opts:        o,
		tabs:        make(map[string]*wkTab),
		diagBuckets: make(map[string]*wkDiagBucket),
		pending:     make(map[int64]chan asyncReply),
	}
}

func (b *Backend) allowDiagnostic(tabID string, now time.Time) bool {
	b.diagLimiterMu.Lock()
	defer b.diagLimiterMu.Unlock()
	if b.diagBuckets == nil {
		b.diagBuckets = make(map[string]*wkDiagBucket)
	}
	bucket, ok := b.diagBuckets[tabID]
	if !ok {
		if len(b.diagBuckets) > 256 {
			for k, v := range b.diagBuckets {
				if now.Sub(v.lastRefill) > 2*time.Minute {
					delete(b.diagBuckets, k)
				}
			}
		}
		bucket = &wkDiagBucket{tokens: wkDiagBurst, lastRefill: now}
		b.diagBuckets[tabID] = bucket
	}
	elapsed := now.Sub(bucket.lastRefill).Seconds()
	if elapsed > 0 {
		bucket.tokens += elapsed * wkDiagRefillPerSec
		if bucket.tokens > wkDiagBurst {
			bucket.tokens = wkDiagBurst
		}
		bucket.lastRefill = now
	}
	if bucket.tokens < 1.0 {
		return false
	}
	bucket.tokens -= 1.0
	return true
}

// Global bridge routing for C -> Go callbacks.
var (
	wkBridgeMu      sync.RWMutex
	wkActiveBackend *Backend
	wkCriticalCh    chan func()
	wkEventCh       chan func()
	wkEventStopCh   chan struct{}
	wkEventWG       sync.WaitGroup
)

func attachActiveBackend(b *Backend) {
	wkBridgeMu.Lock()
	oldStop := wkEventStopCh
	wkActiveBackend = b
	critCh := make(chan func(), 512)
	lowCh := make(chan func(), 256)
	stopCh := make(chan struct{})
	wkCriticalCh = critCh
	wkEventCh = lowCh
	wkEventStopCh = stopCh
	wkEventWG.Add(1)
	wkBridgeMu.Unlock()

	if oldStop != nil {
		close(oldStop)
	}

	go func() {
		defer wkEventWG.Done()
		drain := func() {
			for {
				select {
				case fn := <-critCh:
					fn()
				default:
					return
				}
			}
		}
		for {
			// Always prioritize critical lifecycle/dialog/navigation events.
			select {
			case fn := <-critCh:
				fn()
				continue
			default:
			}
			select {
			case fn := <-critCh:
				fn()
			case fn := <-lowCh:
				fn()
			case <-stopCh:
				drain()
				return
			}
		}
	}()
}

func detachActiveBackend(b *Backend) {
	wkBridgeMu.Lock()
	var stopCh chan struct{}
	if wkActiveBackend == b {
		wkActiveBackend = nil
		stopCh = wkEventStopCh
		wkCriticalCh = nil
		wkEventCh = nil
		wkEventStopCh = nil
	}
	wkBridgeMu.Unlock()

	if stopCh != nil {
		close(stopCh)
		wkEventWG.Wait()
	}
}

func currentActiveBackend() *Backend {
	wkBridgeMu.RLock()
	b := wkActiveBackend
	wkBridgeMu.RUnlock()
	return b
}

func enqueueWKCriticalEvent(guaranteed bool, fn func(b *Backend)) {
	wkBridgeMu.RLock()
	ch := wkCriticalCh
	b := wkActiveBackend
	if ch == nil || b == nil {
		wkBridgeMu.RUnlock()
		return
	}
	select {
	case ch <- func() { fn(b) }:
	default:
		if guaranteed {
			go fn(b)
		}
	}
	wkBridgeMu.RUnlock()
}

func enqueueWKEvent(fn func(b *Backend)) {
	wkBridgeMu.RLock()
	ch := wkEventCh
	b := wkActiveBackend
	if ch == nil || b == nil {
		wkBridgeMu.RUnlock()
		return
	}
	select {
	case ch <- func() { fn(b) }:
	default:
	}
	wkBridgeMu.RUnlock()
}

// ---------------------------------------------------------------------------
// Async request helpers
// ---------------------------------------------------------------------------

func (b *Backend) newAsyncReq() (int64, chan asyncReply) {
	id := b.reqSeq.Add(1)
	ch := make(chan asyncReply, 1)
	b.pendingMu.Lock()
	b.pending[id] = ch
	b.pendingMu.Unlock()
	return id, ch
}

func (b *Backend) dropAsyncReq(id int64) {
	b.pendingMu.Lock()
	delete(b.pending, id)
	b.pendingMu.Unlock()
}

func (b *Backend) resolveAsyncReq(id int64, rep asyncReply) {
	b.pendingMu.Lock()
	ch := b.pending[id]
	delete(b.pending, id)
	b.pendingMu.Unlock()
	if ch != nil {
		ch <- rep
	}
}

func (b *Backend) failAllPending(reason string) {
	b.pendingMu.Lock()
	all := b.pending
	b.pending = make(map[int64]chan asyncReply)
	b.pendingMu.Unlock()
	for _, ch := range all {
		select {
		case ch <- asyncReply{ok: false, err: reason}:
		default:
		}
	}
}

func (b *Backend) waitAsync(ctx context.Context, id int64, ch chan asyncReply, defaultTimeout time.Duration) (asyncReply, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && defaultTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	select {
	case rep := <-ch:
		return rep, nil
	case <-ctx.Done():
		b.dropAsyncReq(id)
		return asyncReply{}, ctx.Err()
	}
}

func (b *Backend) callAsyncJS(ctx context.Context, tabID string, world C.int, script string, args map[string]any, timeout time.Duration) ([]byte, error) {
	if !b.isReady() {
		return nil, browser.NewError(model.ErrUnavailable, "WebKit backend is not initialized")
	}
	var argsStr string
	if len(args) > 0 {
		raw, err := json.Marshal(args)
		if err != nil {
			return nil, browser.NewError(model.ErrValidation, "failed to encode JS arguments")
		}
		argsStr = string(raw)
	}

	reqID, ch := b.newAsyncReq()
	cTab := C.CString(tabID)
	cScript := C.CString(script)
	var cArgs *C.char
	if argsStr != "" {
		cArgs = C.CString(argsStr)
	}
	C.edzet_wk_call_async_js(C.int64_t(reqID), cTab, world, cScript, cArgs)
	C.free(unsafe.Pointer(cTab))
	C.free(unsafe.Pointer(cScript))
	if cArgs != nil {
		C.free(unsafe.Pointer(cArgs))
	}

	rep, err := b.waitAsync(ctx, reqID, ch, timeout)
	if err != nil {
		return nil, err
	}
	if !rep.ok {
		return nil, browser.NewError(model.ErrUnavailable, browser.RedactSecrets(rep.err))
	}
	return rep.data, nil
}

func (b *Backend) isReady() bool {
	b.mu.RLock()
	r := b.initialized
	b.mu.RUnlock()
	return r
}

func (b *Backend) resolveParentWindowHandle() uintptr {
	b.mu.RLock()
	h := b.cfg.ParentWindowHandle
	provider := b.cfg.ParentWindowHandleProvider
	b.mu.RUnlock()
	if h != 0 {
		return h
	}
	if provider != nil {
		return provider()
	}
	return 0
}

// ---------------------------------------------------------------------------
// browser.Backend lifecycle
// ---------------------------------------------------------------------------

func (b *Backend) Init(ctx context.Context, cfg browser.BackendConfig) error {
	if ctx == nil {
		ctx = context.Background()
	}

	b.mu.Lock()
	if b.initialized {
		b.mu.Unlock()
		return nil
	}
	b.cfg = cfg
	if cfg.OnDiagnostic != nil && b.onDiagnostic == nil {
		b.onDiagnostic = cfg.OnDiagnostic
	}
	b.mu.Unlock()

	attachActiveBackend(b)

	storeUUID := normalizeWebKitStoreUUID(cfg.WebKitStoreID)
	cUUID := C.CString(storeUUID)
	cAuto := C.CString(automationJS)
	cOverlay := C.CString(annotations.OverlayScript())
	cDiag := C.CString(browser.DiagnosticsScript())
	defer C.free(unsafe.Pointer(cUUID))
	defer C.free(unsafe.Pointer(cAuto))
	defer C.free(unsafe.Pointer(cOverlay))
	defer C.free(unsafe.Pointer(cDiag))

	var errBuf [512]C.char
	if C.edzet_wk_bridge_init(cUUID, cAuto, cOverlay, cDiag, &errBuf[0], C.size_t(len(errBuf))) != 0 {
		detachActiveBackend(b)
		msg := C.GoString(&errBuf[0])
		if msg == "" {
			msg = "WebKit initialization failed"
		}
		return browser.NewError(model.ErrUnavailable, msg)
	}

	b.mu.Lock()
	b.initialized = true
	b.mu.Unlock()

	// Install always-on loopback MCP confinement + blocked scheme WKContentRuleList.
	if err := b.syncSecurityRules(ctx, cfg.URLPolicy); err != nil {
		_ = b.Shutdown(context.Background())
		return browser.NewError(model.ErrUnavailable, "failed to install WebKit loopback security rules: "+browser.RedactError(err))
	}

	return nil
}

func (b *Backend) syncSecurityRules(ctx context.Context, policy *browser.URLPolicy) error {
	ports, blockAll := extractBlockedLoopbackPorts(policy, b.opts.ExtraBlockedLoopbackPorts)
	rulesJSON, err := CompileLoopbackSecurityRulesWithBlockAll(ports, blockAll)
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(rulesJSON))
	ident := "edzet-security-loopback-" + hex.EncodeToString(sum[:6])
	return b.setContentRules(ctx, C.EDZET_WK_RULES_SECURITY, ident, rulesJSON)
}

func (b *Backend) setContentRules(ctx context.Context, kind C.int, ident, rulesJSON string) error {
	reqID, ch := b.newAsyncReq()
	cIdent := C.CString(ident)
	cJSON := C.CString(rulesJSON)
	C.edzet_wk_set_content_rules(C.int64_t(reqID), kind, cIdent, cJSON)
	C.free(unsafe.Pointer(cIdent))
	C.free(unsafe.Pointer(cJSON))

	rep, err := b.waitAsync(ctx, reqID, ch, 15*time.Second)
	if err != nil {
		return err
	}
	if !rep.ok {
		return browser.NewError(model.ErrUnavailable, browser.RedactSecrets(rep.err))
	}
	return nil
}

func (b *Backend) Shutdown(_ context.Context) error {
	b.mu.Lock()
	wasInit := b.initialized
	b.initialized = false
	b.tabs = make(map[string]*wkTab)
	b.lastAdHash = ""
	b.mu.Unlock()

	if !wasInit {
		return nil
	}

	b.failAllPending("WebKit backend is shutting down")
	C.edzet_wk_bridge_shutdown()
	detachActiveBackend(b)
	return nil
}

// ---------------------------------------------------------------------------
// Tab lifecycle & navigation
// ---------------------------------------------------------------------------

func (b *Backend) OpenTab(_ context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	if !b.isReady() {
		return browser.TabState{}, browser.NewError(model.ErrUnavailable, "WebKit backend is not initialized")
	}
	tabID := strings.TrimSpace(req.TabID)
	if tabID == "" {
		return browser.TabState{}, browser.NewError(model.ErrValidation, "tabID is required")
	}

	targetURL := strings.TrimSpace(req.URL)
	if targetURL == "" {
		targetURL = "about:blank"
	}
	b.mu.RLock()
	policy := b.cfg.URLPolicy
	b.mu.RUnlock()
	if policy != nil {
		validated, err := policy.ValidateNavigationURL(targetURL)
		if err != nil {
			return browser.TabState{}, err
		}
		targetURL = validated
	}

	parentHandle := b.resolveParentWindowHandle()
	if parentHandle == 0 {
		return browser.TabState{}, browser.NewError(model.ErrUnavailable, "desktop window handle is unavailable for WebKit")
	}

	bounds := browser.ViewportRect{Width: 800, Height: 600}
	if req.Bounds != nil {
		bounds = *req.Bounds
	}
	zoom := req.Zoom
	if zoom <= 0 {
		zoom = 1.0
	}
	appearance := req.Appearance
	if appearance == "" {
		appearance = browser.AppearanceSystem
	}
	customUA := userAgentForViewport(req.Viewport)

	tab := &wkTab{
		id:            tabID,
		instanceToken: req.InstanceToken,
		checkFile:     req.CheckFile,
		refNS:         refNamespaceForTab(tabID),
		refGen:        1,
		url:           targetURL,
		visible:       req.Visible,
		bounds:        bounds,
	}

	b.mu.Lock()
	b.tabs[tabID] = tab
	b.mu.Unlock()

	cTabID := C.CString(tabID)
	cToken := C.CString(req.InstanceToken)
	cURL := C.CString(targetURL)
	cApp := C.CString(string(appearance))
	var cUA *C.char
	if customUA != "" {
		cUA = C.CString(customUA)
	}
	defer C.free(unsafe.Pointer(cTabID))
	defer C.free(unsafe.Pointer(cToken))
	defer C.free(unsafe.Pointer(cURL))
	defer C.free(unsafe.Pointer(cApp))
	if cUA != nil {
		defer C.free(unsafe.Pointer(cUA))
	}

	vis := C.int(0)
	if req.Visible {
		vis = 1
	}

	params := C.edzet_wk_tab_params_t{
		tab_id:               cTabID,
		instance_token:       cToken,
		url:                  cURL,
		appearance:           cApp,
		custom_user_agent:    cUA,
		zoom:                 C.double(zoom),
		parent_window_handle: C.uintptr_t(parentHandle),
		x:                    C.double(bounds.X),
		y:                    C.double(bounds.Y),
		width:                C.double(bounds.Width),
		height:               C.double(bounds.Height),
		visible:              vis,
	}
	for i, rect := range bounds.Chrome {
		for j, val := range rect {
			params.chrome[i*5+j] = C.double(val)
		}
	}

	var errBuf [512]C.char
	if C.edzet_wk_open_tab(&params, &errBuf[0], C.size_t(len(errBuf))) != 0 {
		b.mu.Lock()
		if b.tabs[tabID] == tab {
			delete(b.tabs, tabID)
		}
		b.mu.Unlock()
		msg := C.GoString(&errBuf[0])
		if msg == "" {
			msg = "failed to create WKWebView tab"
		}
		return browser.TabState{}, browser.NewError(model.ErrUnavailable, msg)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	return browser.TabState{
		ID:         tabID,
		URL:        targetURL,
		Status:     browser.NavStatusLoading,
		Zoom:       zoom,
		Appearance: appearance,
		Viewport:   req.Viewport,
		Visible:    req.Visible,
		Engine:     browser.EngineWebKit,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, nil
}

func (b *Backend) CloseTab(_ context.Context, tabID string) error {
	b.mu.Lock()
	delete(b.tabs, tabID)
	b.mu.Unlock()

	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	C.edzet_wk_close_tab(cTabID)
	return nil
}

func (b *Backend) Navigate(_ context.Context, tabID, rawURL string) error {
	b.mu.RLock()
	policy := b.cfg.URLPolicy
	_, exists := b.tabs[tabID]
	b.mu.RUnlock()
	if !exists {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}
	target := strings.TrimSpace(rawURL)
	if policy != nil {
		validated, err := policy.ValidateNavigationURL(target)
		if err != nil {
			return err
		}
		target = validated
	}

	cTabID := C.CString(tabID)
	cURL := C.CString(target)
	defer C.free(unsafe.Pointer(cTabID))
	defer C.free(unsafe.Pointer(cURL))
	if C.edzet_wk_navigate(cTabID, cURL) != 0 {
		return browser.NewError(model.ErrUnavailable, "failed to navigate WebKit tab")
	}
	return nil
}

func (b *Backend) Reload(_ context.Context, tabID string, ignoreCache bool) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	ic := C.int(0)
	if ignoreCache {
		ic = 1
	}
	if C.edzet_wk_reload(cTabID, ic) != 0 {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}
	return nil
}

func (b *Backend) Stop(_ context.Context, tabID string) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	C.edzet_wk_stop(cTabID)
	return nil
}

func (b *Backend) GoBack(_ context.Context, tabID string) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	if C.edzet_wk_go_back(cTabID) != 0 {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}
	return nil
}

func (b *Backend) GoForward(_ context.Context, tabID string) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	if C.edzet_wk_go_forward(cTabID) != 0 {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}
	return nil
}

func (b *Backend) SetZoom(_ context.Context, tabID string, zoom float64) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	if C.edzet_wk_set_zoom(cTabID, C.double(zoom)) != 0 {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}
	return nil
}

func (b *Backend) SetMuted(ctx context.Context, tabID string, muted bool) error {
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if ok {
		tab.muted = muted
	}
	b.mu.Unlock()
	if !ok {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}
	_, _ = b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
		`if (window.__edzetWKAutomation) { window.__edzetWKAutomation.setMuted(Boolean(muted)); }`,
		map[string]any{"muted": muted}, 2*time.Second)
	return nil
}

func (b *Backend) SetAppearance(_ context.Context, tabID string, appearance browser.Appearance) error {
	cTabID := C.CString(tabID)
	cApp := C.CString(string(appearance))
	defer C.free(unsafe.Pointer(cTabID))
	defer C.free(unsafe.Pointer(cApp))
	if C.edzet_wk_set_appearance(cTabID, cApp) != 0 {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}
	return nil
}

func (b *Backend) SetViewport(_ context.Context, tabID string, viewport browser.ViewportSetting) error {
	ua := userAgentForViewport(viewport)
	cTabID := C.CString(tabID)
	var cUA *C.char
	if ua != "" {
		cUA = C.CString(ua)
	}
	defer C.free(unsafe.Pointer(cTabID))
	if cUA != nil {
		defer C.free(unsafe.Pointer(cUA))
	}
	if C.edzet_wk_set_custom_user_agent(cTabID, cUA) != 0 {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}
	return nil
}

func (b *Backend) SetBounds(_ context.Context, tabID string, bounds browser.ViewportRect) error {
	b.mu.Lock()
	if tab, ok := b.tabs[tabID]; ok {
		tab.bounds = bounds
	}
	b.mu.Unlock()

	var chrome [C.EDZET_WK_CHROME_VALUES]C.double
	for i, rect := range bounds.Chrome {
		for j, val := range rect {
			chrome[i*5+j] = C.double(val)
		}
	}
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	C.edzet_wk_set_bounds(cTabID,
		C.double(bounds.X),
		C.double(bounds.Y),
		C.double(bounds.Width),
		C.double(bounds.Height),
		&chrome[0])
	return nil
}

func (b *Backend) SetVisible(_ context.Context, tabID string, visible bool) error {
	b.mu.Lock()
	if tab, ok := b.tabs[tabID]; ok {
		tab.visible = visible
	}
	b.mu.Unlock()

	vis := C.int(0)
	if visible {
		vis = 1
	}
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	C.edzet_wk_set_visible(cTabID, vis)
	return nil
}

func (b *Backend) FindInPage(ctx context.Context, tabID, query string, forward, matchCase bool) (browser.FindResult, error) {
	b.mu.RLock()
	tab, ok := b.tabs[tabID]
	token := ""
	if ok {
		token = tab.instanceToken
	}
	b.mu.RUnlock()
	if !ok {
		return browser.FindResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}

	if query == "" {
		b.mu.Lock()
		if t := b.tabs[tabID]; t != nil {
			t.lastFindQuery = ""
			t.activeMatch = 0
		}
		b.mu.Unlock()
		res := browser.FindResult{Count: 0, ActiveMatch: 0, Final: true}
		b.emitTabEvent(browser.TabEvent{
			Kind:          browser.TabEventFind,
			TabID:         tabID,
			Engine:        browser.EngineWebKit,
			InstanceToken: token,
			Find:          &res,
		})
		return res, nil
	}

	// Native WebKit highlight + scroll.
	reqID, ch := b.newAsyncReq()
	cTab := C.CString(tabID)
	cQuery := C.CString(query)
	fwd := C.int(0)
	if forward {
		fwd = 1
	}
	mc := C.int(0)
	if matchCase {
		mc = 1
	}
	C.edzet_wk_find_in_page(C.int64_t(reqID), cTab, cQuery, fwd, mc)
	C.free(unsafe.Pointer(cTab))
	C.free(unsafe.Pointer(cQuery))

	rep, err := b.waitAsync(ctx, reqID, ch, 5*time.Second)
	if err != nil {
		return browser.FindResult{}, err
	}
	var findResp struct {
		Found bool `json:"found"`
	}
	if rep.ok && len(rep.data) > 0 {
		_ = json.Unmarshal(rep.data, &findResp)
	}

	// Estimate total match count in defaultClientWorld.
	count := 0
	if raw, jsErr := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
		`return JSON.stringify(window.__edzetWKAutomation ? window.__edzetWKAutomation.findCount(q, mc) : {count: 0});`,
		map[string]any{"q": query, "mc": matchCase}, 3*time.Second); jsErr == nil {
		var cResp struct {
			Count int `json:"count"`
		}
		if json.Unmarshal(raw, &cResp) == nil {
			count = cResp.Count
		}
	}
	if findResp.Found && count == 0 {
		count = 1
	}

	activeMatch := 0
	b.mu.Lock()
	if t := b.tabs[tabID]; t != nil {
		if count == 0 {
			t.activeMatch = 0
		} else if t.lastFindQuery != query {
			if forward {
				t.activeMatch = 1
			} else {
				t.activeMatch = count
			}
		} else {
			if forward {
				t.activeMatch++
				if t.activeMatch > count {
					t.activeMatch = 1
				}
			} else {
				t.activeMatch--
				if t.activeMatch < 1 {
					t.activeMatch = count
				}
			}
		}
		t.lastFindQuery = query
		activeMatch = t.activeMatch
	}
	b.mu.Unlock()

	res := browser.FindResult{
		Count:       count,
		ActiveMatch: activeMatch,
		Final:       true,
	}
	b.emitTabEvent(browser.TabEvent{
		Kind:          browser.TabEventFind,
		TabID:         tabID,
		Engine:        browser.EngineWebKit,
		InstanceToken: token,
		Find:          &res,
	})
	return res, nil
}

func (b *Backend) DevToolsEndpoint(_ context.Context, _ string) (string, error) {
	return "", browser.NewError(model.ErrUnavailable, "Chrome DevTools Protocol is unavailable on WebKit")
}

func (b *Backend) HandleDialog(_ context.Context, tabID string, accept bool, promptText string) error {
	b.mu.Lock()
	if t, ok := b.tabs[tabID]; ok {
		t.hasDialog = false
	}
	b.mu.Unlock()

	acc := C.int(0)
	if accept {
		acc = 1
	}
	cTabID := C.CString(tabID)
	cPrompt := C.CString(promptText)
	defer C.free(unsafe.Pointer(cTabID))
	defer C.free(unsafe.Pointer(cPrompt))
	C.edzet_wk_resolve_jsdialog(cTabID, acc, cPrompt)
	return nil
}

func (b *Backend) ClearBrowsingData(ctx context.Context) error {
	if !b.isReady() {
		return nil
	}
	reqID, ch := b.newAsyncReq()
	C.edzet_wk_clear_browsing_data(C.int64_t(reqID))
	rep, err := b.waitAsync(ctx, reqID, ch, 15*time.Second)
	if err != nil {
		return err
	}
	if !rep.ok {
		return browser.NewError(model.ErrUnavailable, browser.RedactSecrets(rep.err))
	}
	return nil
}

// ---------------------------------------------------------------------------
// DOM/JS Agent Automation (Snapshot, Act, WaitFor, Evaluate)
// ---------------------------------------------------------------------------

func (b *Backend) ensureAutomationInstalled(ctx context.Context, tabID string) error {
	raw, err := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
		`return Boolean(window.__edzetWKAutomation && window.__edzetWKAutomation.__installed) ? "1" : "0";`,
		nil, 3*time.Second)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(raw)) == "1" {
		return nil
	}
	_, err = b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT, automationJS, nil, 5*time.Second)
	return err
}

func (b *Backend) Snapshot(ctx context.Context, tabID string, opts browser.SnapshotOptions) (browser.SnapshotResult, error) {
	b.mu.RLock()
	tab, ok := b.tabs[tabID]
	var ns string
	var gen uint64
	if ok {
		ns = tab.refNS
		gen = tab.refGen
	}
	b.mu.RUnlock()
	if !ok {
		return browser.SnapshotResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}

	if err := b.ensureAutomationInstalled(ctx, tabID); err != nil {
		return browser.SnapshotResult{}, err
	}

	raw, err := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
		`return JSON.stringify(window.__edzetWKAutomation.snapshot(opts));`,
		map[string]any{
			"opts": map[string]any{
				"namespace":       ns,
				"generation":      gen,
				"interactiveOnly": opts.InteractiveOnly,
				"maxDepth":        opts.MaxDepth,
				"maxNodes":        opts.MaxNodes,
				"selector":        opts.Selector,
				"includeText":     opts.IncludeText,
				"includeBounds":   opts.IncludeBounds,
			},
		}, 10*time.Second)
	if err != nil {
		return browser.SnapshotResult{}, err
	}

	var parsed struct {
		ErrorCode  string                 `json:"errorCode"`
		Error      string                 `json:"error"`
		URL        string                 `json:"url"`
		Title      string                 `json:"title"`
		Nodes      []browser.SnapshotNode `json:"nodes"`
		Text       string                 `json:"text"`
		Truncated  bool                   `json:"truncated"`
		Generation uint64                 `json:"generation"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return browser.SnapshotResult{}, browser.NewError(model.ErrUnavailable, "failed to decode WebKit snapshot")
	}
	if parsed.Error != "" {
		if parsed.ErrorCode == "not_found" {
			return browser.SnapshotResult{}, browser.NewError(model.ErrNotFound, browser.RedactSecrets(parsed.Error))
		}
		return browser.SnapshotResult{}, browser.NewError(model.ErrValidation, browser.RedactSecrets(parsed.Error))
	}

	res := browser.SnapshotResult{
		TabID:      tabID,
		URL:        parsed.URL,
		Title:      parsed.Title,
		Epoch:      parsed.Generation,
		Nodes:      parsed.Nodes,
		Truncated:  parsed.Truncated,
		CapturedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if opts.IncludeText {
		res.Text = parsed.Text
	}
	return res, nil
}

var wkRefPattern = regexp.MustCompile(`^(?:aria-ref=)?wk([A-Za-z0-9_]+)-([0-9]+)-([0-9]+)$`)

func (b *Backend) checkRefFreshness(tabID, rawRef string) error {
	trimmed := strings.TrimSpace(rawRef)
	if trimmed == "" {
		return nil
	}
	b.mu.RLock()
	tab, ok := b.tabs[tabID]
	var ns string
	var gen uint64
	if ok {
		ns = tab.refNS
		gen = tab.refGen
	}
	b.mu.RUnlock()
	if !ok {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}
	m := wkRefPattern.FindStringSubmatch(trimmed)
	if m == nil {
		// Foreign (e.g. CDP) ref or malformed ref after engine switch.
		if strings.HasPrefix(trimmed, "aria-ref=") {
			return browser.NewError(model.ErrConflict, "element ref belongs to a previous engine or snapshot; capture a new snapshot")
		}
		return browser.NewError(model.ErrValidation, fmt.Sprintf("invalid element ref %q", trimmed))
	}
	refGen, err := strconv.ParseUint(m[2], 10, 64)
	if err != nil {
		return browser.NewError(model.ErrValidation, fmt.Sprintf("invalid element ref %q", trimmed))
	}
	if m[1] != ns || refGen != gen {
		return browser.NewError(model.ErrConflict, fmt.Sprintf("stale element ref %q; capture a new snapshot", trimmed))
	}
	return nil
}

func (b *Backend) Act(ctx context.Context, tabID string, req browser.ActionRequest) (browser.ActionResult, error) {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "upload" {
		return browser.ActionResult{}, browser.NewError(model.ErrUnauthorized, "file uploads must be performed directly by the user in the browser")
	}
	if err := b.checkRefFreshness(tabID, req.Ref); err != nil {
		return browser.ActionResult{}, err
	}
	if err := b.checkRefFreshness(tabID, req.ToRef); err != nil {
		return browser.ActionResult{}, err
	}
	if err := b.ensureAutomationInstalled(ctx, tabID); err != nil {
		return browser.ActionResult{}, err
	}

	timeout := 10 * time.Second
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}

	raw, err := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
		`return JSON.stringify(window.__edzetWKAutomation.act(req));`,
		map[string]any{"req": req}, timeout)
	if err != nil {
		return browser.ActionResult{}, err
	}

	var resp struct {
		OK        bool   `json:"ok"`
		URL       string `json:"url"`
		Title     string `json:"title"`
		Message   string `json:"message"`
		ErrorCode string `json:"errorCode"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return browser.ActionResult{}, browser.NewError(model.ErrUnavailable, "failed to decode WebKit action result")
	}
	if !resp.OK {
		msg := browser.RedactSecrets(resp.Error)
		if msg == "" {
			msg = "WebKit action failed"
		}
		switch resp.ErrorCode {
		case "unauthorized":
			return browser.ActionResult{}, browser.NewError(model.ErrUnauthorized, msg)
		case "stale_ref":
			return browser.ActionResult{}, browser.NewError(model.ErrConflict, msg)
		case "not_found":
			return browser.ActionResult{}, browser.NewError(model.ErrNotFound, msg)
		default:
			return browser.ActionResult{}, browser.NewError(model.ErrValidation, msg)
		}
	}

	b.mu.RLock()
	var gen uint64
	if t := b.tabs[tabID]; t != nil {
		gen = t.refGen
	}
	b.mu.RUnlock()

	return browser.ActionResult{
		OK:      true,
		URL:     resp.URL,
		Title:   resp.Title,
		Epoch:   gen,
		Message: resp.Message,
	}, nil
}

func (b *Backend) WaitFor(ctx context.Context, tabID string, req browser.WaitRequest) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := b.checkRefFreshness(tabID, req.Ref); err != nil {
		return err
	}
	timeout := 10 * time.Second
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		if err := b.ensureAutomationInstalled(waitCtx, tabID); err == nil {
			raw, callErr := b.callAsyncJS(waitCtx, tabID, C.EDZET_WK_WORLD_CLIENT,
				`return JSON.stringify(window.__edzetWKAutomation.waitCheck(req));`,
				map[string]any{"req": req}, 2*time.Second)
			if callErr == nil {
				var resp struct {
					Matched   bool   `json:"matched"`
					ErrorCode string `json:"errorCode"`
					Error     string `json:"error"`
				}
				if json.Unmarshal(raw, &resp) == nil {
					if resp.Error != "" {
						switch resp.ErrorCode {
						case "stale_ref":
							return browser.NewError(model.ErrConflict, browser.RedactSecrets(resp.Error))
						case "validation", "invalid_ref":
							return browser.NewError(model.ErrValidation, browser.RedactSecrets(resp.Error))
						}
					}
					if resp.Matched {
						return nil
					}
				}
			}
		}

		select {
		case <-waitCtx.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return browser.NewError(model.ErrUnavailable, "wait condition timed out")
		case <-ticker.C:
		}
	}
}

const evalPageWorldScript = `
let __val;
try {
  __val = (0, eval)(expr);
} catch (__e) {
  return JSON.stringify({ exception: String(__e && (__e.stack || __e.message) || __e) });
}
try {
  if (awaitPromise && __val != null && (typeof __val === 'object' || typeof __val === 'function') && typeof __val.then === 'function') {
    __val = await __val;
  }
} catch (__re) {
  return JSON.stringify({ exception: String(__re && (__re.stack || __re.message) || __re) });
}
const __t = typeof __val;
if (__val === undefined) {
  return JSON.stringify({ type: 'undefined' });
}
const __utf8Len = (s) => {
  if (typeof TextEncoder !== 'undefined') return new TextEncoder().encode(s).length;
  return unescape(encodeURIComponent(s)).length;
};
try {
  const __json = JSON.stringify(__val);
  if (__json === undefined) {
    const __fb = String(__val);
    if (maxBytes > 0) {
      const __fbBytes = __utf8Len(__fb);
      if (__fbBytes > maxBytes) {
        return JSON.stringify({ type: __t, truncated: true, byteLen: __fbBytes });
      }
    }
    return JSON.stringify({ type: __t, fallback: __fb });
  }
  if (maxBytes > 0) {
    const __bytes = __utf8Len(__json);
    if (__bytes > maxBytes) {
      return JSON.stringify({ type: __t, truncated: true, byteLen: __bytes });
    }
  }
  return JSON.stringify({ type: __t, raw: __json });
} catch (__se) {
  return JSON.stringify({ exception: 'result is not JSON-serializable: ' + String(__se && __se.message || __se) });
}
`

func (b *Backend) Evaluate(ctx context.Context, tabID string, req browser.EvalRequest) (browser.EvalResult, error) {
	if strings.TrimSpace(req.Expression) == "" {
		return browser.EvalResult{}, browser.NewError(model.ErrValidation, "evaluate requires a non-empty expression")
	}
	b.mu.RLock()
	_, ok := b.tabs[tabID]
	b.mu.RUnlock()
	if !ok {
		return browser.EvalResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}

	timeout := 10 * time.Second
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}

	raw, err := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_PAGE, evalPageWorldScript, map[string]any{
		"expr":         req.Expression,
		"awaitPromise": req.AwaitPromise,
		"maxBytes":     MaxEvaluateReturnBytes,
	}, timeout)
	if err != nil {
		msg := browser.RedactError(err)
		return browser.EvalResult{Exception: msg}, browser.NewError(model.ErrUnavailable, msg)
	}

	var resp struct {
		Type      string `json:"type"`
		Raw       string `json:"raw"`
		Fallback  string `json:"fallback"`
		Exception string `json:"exception"`
		Truncated bool   `json:"truncated"`
		ByteLen   int    `json:"byteLen"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return browser.EvalResult{}, browser.NewError(model.ErrUnavailable, "failed to decode WebKit evaluation result")
	}
	if resp.Exception != "" {
		msg := browser.RedactSecrets(resp.Exception)
		return browser.EvalResult{Exception: msg}, browser.NewError(model.ErrUnavailable, "evaluate exception: "+msg)
	}
	if resp.Truncated || len(resp.Raw) > MaxEvaluateReturnBytes {
		gotBytes := resp.ByteLen
		if gotBytes <= 0 {
			gotBytes = len(resp.Raw)
		}
		msg := fmt.Sprintf("evaluate return value exceeds 64 KB limit: got %d bytes", gotBytes)
		return browser.EvalResult{
			Truncated: true,
			Exception: msg,
		}, browser.NewError(model.ErrValidation, msg)
	}

	var decoded any
	if resp.Raw != "" && resp.Raw != "null" {
		if err := json.Unmarshal([]byte(resp.Raw), &decoded); err != nil {
			decoded = resp.Raw
		}
	} else if resp.Fallback != "" {
		if len(resp.Fallback) > MaxEvaluateReturnBytes {
			msg := fmt.Sprintf("evaluate return value exceeds 64 KB limit: got %d bytes", len(resp.Fallback))
			return browser.EvalResult{
				Truncated: true,
				Exception: msg,
			}, browser.NewError(model.ErrValidation, msg)
		}
		decoded = resp.Fallback
	}

	return browser.EvalResult{
		Value: decoded,
		Type:  resp.Type,
	}, nil
}

// ---------------------------------------------------------------------------
// browser.OverlayBackend (Shadow DOM annotations + cosmetic CSS + previews)
// ---------------------------------------------------------------------------

func (b *Backend) SetAnnotationHandler(fn func(tabID, instanceToken string, ev annotations.OverlayEvent)) {
	b.mu.Lock()
	b.onAnnotation = fn
	b.mu.Unlock()
}

func (b *Backend) EnsureOverlay(ctx context.Context, tabID string) error {
	raw, err := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
		`return Boolean(window.__edzetOverlay && window.__edzetOverlay.__initialized) ? "1" : "0";`,
		nil, 3*time.Second)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(raw)) == "1" {
		return nil
	}
	prelude := `window.__edzetAnnotationEvent = function(payload) { try { window.webkit.messageHandlers.edzetAnnotation.postMessage(payload); } catch (_) {} };`
	_, err = b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT, prelude+"\n"+annotations.OverlayScript(), nil, 5*time.Second)
	return err
}

func (b *Backend) evalOverlayExpr(ctx context.Context, tabID, expr string) error {
	if err := b.EnsureOverlay(ctx, tabID); err != nil {
		return err
	}
	_, err := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT, expr, nil, 5*time.Second)
	return err
}

func (b *Backend) SyncAnnotations(ctx context.Context, tabID string, anns []annotations.OverlayAnnotation, visible bool, activeNodeID string) error {
	expr, err := annotations.BuildSetAnnotationsJS(anns, visible, activeNodeID)
	if err != nil {
		return err
	}
	return b.evalOverlayExpr(ctx, tabID, expr)
}

func (b *Backend) StartPinMode(ctx context.Context, tabID, repinAnnotationID string) error {
	expr, err := annotations.BuildStartPinModeJS(repinAnnotationID)
	if err != nil {
		return err
	}
	return b.evalOverlayExpr(ctx, tabID, expr)
}

func (b *Backend) CancelPinMode(ctx context.Context, tabID string) error {
	return b.evalOverlayExpr(ctx, tabID, annotations.BuildCancelPinModeJS())
}

func (b *Backend) AddNoteAtPoint(ctx context.Context, tabID string, x, y float64) error {
	return b.evalOverlayExpr(ctx, tabID, annotations.BuildAddNoteAtPointJS(x, y))
}

func (b *Backend) FocusAnnotation(ctx context.Context, tabID, annotationID string) error {
	expr, err := annotations.BuildFocusAnnotationJS(annotationID)
	if err != nil {
		return err
	}
	return b.evalOverlayExpr(ctx, tabID, expr)
}

func (b *Backend) SetPinsVisible(ctx context.Context, tabID string, visible bool) error {
	return b.evalOverlayExpr(ctx, tabID, annotations.BuildSetPinsVisibleJS(visible))
}

func (b *Backend) SyncCosmeticCSS(ctx context.Context, tabID, css string) error {
	expr, err := annotations.BuildSetCosmeticCSSJS(css)
	if err != nil {
		return err
	}
	return b.evalOverlayExpr(ctx, tabID, expr)
}

func (b *Backend) CaptureViewportPreview(ctx context.Context, tabID string) (string, error) {
	jpegBytes, err := b.captureJPEG(ctx, tabID, 80, 0, 0)
	if err != nil {
		return "", err
	}
	if len(jpegBytes) == 0 {
		return "", nil
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpegBytes), nil
}

// CaptureScreenshot implements browser.ScreenshotBackend for macOS WebKit
// (supporting viewport, DOM element via selector/ref, and CSS-pixel clip regions).
func (b *Backend) CaptureScreenshot(ctx context.Context, tabID string, opts browser.ScreenshotOptions) (browser.ScreenshotResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !b.isReady() {
		return browser.ScreenshotResult{}, browser.NewError(model.ErrUnavailable, "WebKit backend is not initialized")
	}
	norm, targetKind, err := browser.NormalizeScreenshotOptions(opts)
	if err != nil {
		return browser.ScreenshotResult{}, err
	}
	if norm.FullPage {
		return browser.ScreenshotResult{}, browser.NewError(
			browser.ErrEngineUnsupported,
			"WebKit supports viewport, element, and region screenshots; switch the tab to Chromium for full-page screenshots",
		)
	}

	b.mu.RLock()
	tab, ok := b.tabs[tabID]
	var tabURL, tabTitle string
	if ok && tab != nil {
		tabURL = tab.url
		tabTitle = tab.title
	}
	b.mu.RUnlock()
	if !ok {
		return browser.ScreenshotResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("WebKit tab %q not found", tabID))
	}

	// Temporarily hide the Shadow DOM annotation overlay host when IncludeAnnotations is false.
	if !norm.IncludeAnnotations {
		rawHide, hideErr := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
			`const host = document.getElementById('edzet-annotation-overlay-root');
if (!host) return JSON.stringify({ hidden: false, prev: '' });
const prev = host.style.display || '';
host.style.display = 'none';
return JSON.stringify({ hidden: true, prev: prev });`,
			nil, 2*time.Second)
		if hideErr == nil {
			var hiddenState struct {
				Hidden bool   `json:"hidden"`
				Prev   string `json:"prev"`
			}
			if json.Unmarshal(rawHide, &hiddenState) == nil && hiddenState.Hidden {
				defer func() {
					restoreCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					defer cancel()
					_, _ = b.callAsyncJS(restoreCtx, tabID, C.EDZET_WK_WORLD_CLIENT,
						`const host = document.getElementById('edzet-annotation-overlay-root');
if (host) host.style.display = prev;`,
						map[string]any{"prev": hiddenState.Prev}, 2*time.Second)
				}()
			}
		}
	}

	var (
		appliedClip  *browser.ScreenshotClip
		elementLabel string
		hasRect      C.int
		rx, ry       C.double
		rw, rh       C.double
	)

	if norm.Selector != "" || norm.Ref != "" {
		scroll := true
		if norm.ScrollIntoView != nil {
			scroll = *norm.ScrollIntoView
		}
		rawLoc, locErr := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
			`if (!window.__edzetWKAutomation || !window.__edzetWKAutomation.locateForScreenshot) {
  return JSON.stringify({ ok: false, errorCode: 'unavailable', error: 'WebKit automation helper not ready' });
}
const res = await window.__edzetWKAutomation.locateForScreenshot(opts);
return JSON.stringify(res);`,
			map[string]any{
				"opts": map[string]any{
					"selector":       norm.Selector,
					"ref":            norm.Ref,
					"padding":        norm.Padding,
					"scrollIntoView": scroll,
				},
			}, 5*time.Second)
		if locErr != nil {
			return browser.ScreenshotResult{}, browser.NewError(model.ErrUnavailable, browser.RedactError(locErr))
		}
		var loc struct {
			OK        bool    `json:"ok"`
			X         float64 `json:"x"`
			Y         float64 `json:"y"`
			Width     float64 `json:"width"`
			Height    float64 `json:"height"`
			Label     string  `json:"label"`
			ErrorCode string  `json:"errorCode"`
			Error     string  `json:"error"`
		}
		if err := json.Unmarshal(rawLoc, &loc); err != nil {
			return browser.ScreenshotResult{}, browser.NewError(model.ErrUnavailable, "failed to decode WebKit element bounds")
		}
		if !loc.OK {
			switch loc.ErrorCode {
			case "stale_ref":
				return browser.ScreenshotResult{}, browser.NewError(model.ErrConflict, loc.Error)
			case "not_found":
				return browser.ScreenshotResult{}, browser.NewError(model.ErrNotFound, loc.Error)
			case "invalid_ref", "validation":
				return browser.ScreenshotResult{}, browser.NewError(model.ErrValidation, loc.Error)
			default:
				return browser.ScreenshotResult{}, browser.NewError(model.ErrUnavailable, loc.Error)
			}
		}
		appliedClip = &browser.ScreenshotClip{X: loc.X, Y: loc.Y, Width: loc.Width, Height: loc.Height}
		elementLabel = loc.Label
		hasRect = 1
		rx, ry, rw, rh = C.double(loc.X), C.double(loc.Y), C.double(loc.Width), C.double(loc.Height)
	} else if norm.Clip != nil {
		cp := *norm.Clip
		appliedClip = &cp
		hasRect = 1
		rx, ry, rw, rh = C.double(cp.X), C.double(cp.Y), C.double(cp.Width), C.double(cp.Height)
	}

	fmtCode := C.int(0)
	if norm.Format == "jpeg" {
		fmtCode = 1
	}

	reqID, ch := b.newAsyncReq()
	cTab := C.CString(tabID)
	C.edzet_wk_capture_screenshot(C.int64_t(reqID), cTab, fmtCode, C.int(norm.Quality), hasRect, rx, ry, rw, rh)
	C.free(unsafe.Pointer(cTab))

	rep, err := b.waitAsync(ctx, reqID, ch, 8*time.Second)
	if err != nil {
		return browser.ScreenshotResult{}, err
	}
	if !rep.ok {
		msg := browser.RedactSecrets(rep.err)
		if strings.Contains(msg, "outside the visible viewport") || strings.Contains(msg, "exceeds 16 MiB") {
			return browser.ScreenshotResult{}, browser.NewError(model.ErrValidation, msg)
		}
		return browser.ScreenshotResult{}, browser.NewError(model.ErrUnavailable, msg)
	}

	w, h, fmtName, mimeType, decErr := browser.DecodeScreenshotDimensions(rep.data, norm.Format)
	if decErr != nil {
		return browser.ScreenshotResult{}, decErr
	}

	return browser.ScreenshotResult{
		TabID:        tabID,
		URL:          browser.RedactURL(tabURL),
		Title:        tabTitle,
		Engine:       browser.EngineWebKit,
		Format:       fmtName,
		MIMEType:     mimeType,
		Data:         rep.data,
		Width:        w,
		Height:       h,
		Bytes:        len(rep.data),
		CapturedAt:   time.Now().UTC().Format(time.RFC3339),
		TargetKind:   targetKind,
		Selector:     norm.Selector,
		Ref:          norm.Ref,
		ElementLabel: elementLabel,
		Clip:         appliedClip,
	}, nil
}

func (b *Backend) InvalidateRefs(tabID string, epoch uint64) {
	b.mu.Lock()
	tab := b.tabs[tabID]
	var nextGen uint64
	if tab != nil {
		if epoch > tab.refGen {
			tab.refGen = epoch
		} else {
			tab.refGen++
		}
		nextGen = tab.refGen
	}
	b.mu.Unlock()

	if nextGen == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
			`if (window.__edzetWKAutomation) { window.__edzetWKAutomation.invalidateRefs(gen); }`,
			map[string]any{"gen": nextGen}, 2*time.Second)
	}()
}

// ---------------------------------------------------------------------------
// browser.CookieBackend, ContentRulesBackend, DirtyFormProbeBackend, DiagnosticsBackend
// ---------------------------------------------------------------------------

func (b *Backend) GetCookies(ctx context.Context, _ string, targetURL string) ([]browser.Cookie, error) {
	if !b.isReady() {
		return nil, nil
	}
	reqID, ch := b.newAsyncReq()
	C.edzet_wk_get_cookies(C.int64_t(reqID))
	rep, err := b.waitAsync(ctx, reqID, ch, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if !rep.ok {
		return nil, browser.NewError(model.ErrUnavailable, browser.RedactSecrets(rep.err))
	}
	var all []rawCookie
	if len(rep.data) > 0 {
		if err := json.Unmarshal(rep.data, &all); err != nil {
			return nil, nil
		}
	}
	if strings.TrimSpace(targetURL) == "" {
		out := make([]browser.Cookie, 0, len(all))
		nowSec := float64(time.Now().Unix())
		for _, c := range all {
			if c.ExpiresAt > 0 && c.ExpiresAt <= nowSec {
				continue
			}
			out = append(out, browser.Cookie{
				Name:     c.Name,
				Value:    c.Value,
				Domain:   c.Domain,
				Path:     c.Path,
				Secure:   c.Secure,
				HTTPOnly: c.HTTPOnly,
			})
		}
		return out, nil
	}
	return filterCookiesForURL(all, targetURL, time.Now()), nil
}

func (b *Backend) SyncAdBlockRules(ctx context.Context, enabled bool, rulesJSON string) error {
	b.adBlockMu.Lock()
	defer b.adBlockMu.Unlock()

	if !b.isReady() {
		return nil
	}
	trimmed := strings.TrimSpace(rulesJSON)
	if !enabled || trimmed == "" || trimmed == "[]" {
		b.mu.RLock()
		alreadyCleared := b.lastAdHash == ""
		b.mu.RUnlock()
		if err := b.setContentRules(ctx, C.EDZET_WK_RULES_ADBLOCK, "edzet-adblock", "[]"); err != nil {
			return err
		}
		if !alreadyCleared {
			b.mu.Lock()
			b.lastAdHash = ""
			b.mu.Unlock()
		}
		return nil
	}

	sum := sha256.Sum256([]byte(rulesJSON))
	hashHex := hex.EncodeToString(sum[:6])
	b.mu.RLock()
	same := b.lastAdHash == hashHex
	b.mu.RUnlock()
	if same {
		return nil
	}

	if err := b.setContentRules(ctx, C.EDZET_WK_RULES_ADBLOCK, "edzet-adblock-"+hashHex, rulesJSON); err != nil {
		return err
	}
	b.mu.Lock()
	b.lastAdHash = hashHex
	b.mu.Unlock()
	return nil
}

func (b *Backend) CheckDirtyForm(ctx context.Context, tabID string) (browser.DirtyFormState, error) {
	// Run in pageWorld so window.__edzetHasBeforeUnload and window.onbeforeunload
	// are visible alongside DOM form dirty state.
	raw, err := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_PAGE,
		`return JSON.stringify(`+browser.DirtyFormCheckScript()+`);`,
		nil, 2*time.Second)
	if err != nil {
		return browser.DirtyFormState{}, err
	}
	var st browser.DirtyFormState
	if err := json.Unmarshal(raw, &st); err != nil {
		return browser.DirtyFormState{}, err
	}
	return st, nil
}

func (b *Backend) SetDiagnosticHandler(fn func(tabID, instanceToken string, ev browser.DiagnosticEvent)) {
	b.mu.Lock()
	b.onDiagnostic = fn
	b.mu.Unlock()
}

// ---------------------------------------------------------------------------
// Remote surface interfaces (remoteSurface + remoteSurfaceV2 in internal/browser/remote.go)
// ---------------------------------------------------------------------------

func (b *Backend) captureJPEG(ctx context.Context, tabID string, quality, maxWidth, maxHeight int) ([]byte, error) {
	if !b.isReady() {
		return nil, browser.NewError(model.ErrUnavailable, "WebKit backend is not initialized")
	}
	reqID, ch := b.newAsyncReq()
	cTab := C.CString(tabID)
	C.edzet_wk_capture_snapshot(C.int64_t(reqID), cTab, C.int(quality), C.int(maxWidth), C.int(maxHeight))
	C.free(unsafe.Pointer(cTab))

	rep, err := b.waitAsync(ctx, reqID, ch, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if !rep.ok {
		return nil, browser.NewError(model.ErrUnavailable, browser.RedactSecrets(rep.err))
	}
	return rep.data, nil
}

func (b *Backend) CapturePage(ctx context.Context, tabID string) ([]byte, error) {
	return b.captureJPEG(ctx, tabID, 82, 0, 0)
}

func (b *Backend) CapturePageOptions(ctx context.Context, tabID string, opts browser.CaptureOptions) ([]byte, string, float64, float64, error) {
	quality := opts.Quality
	if quality == 0 {
		quality = 82
	}
	if quality < 40 {
		quality = 40
	} else if quality > 90 {
		quality = 90
	}
	data, err := b.captureJPEG(ctx, tabID, quality, opts.MaxWidth, opts.MaxHeight)
	if err != nil {
		return nil, "", 0, 0, err
	}

	var cssW, cssH float64
	if raw, jsErr := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
		`return JSON.stringify(window.__edzetWKAutomation ? window.__edzetWKAutomation.viewportSize() : {width: window.innerWidth||0, height: window.innerHeight||0});`,
		nil, 1*time.Second); jsErr == nil {
		var sz struct {
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		}
		if json.Unmarshal(raw, &sz) == nil {
			cssW, cssH = sz.Width, sz.Height
		}
	}
	return data, "jpeg", cssW, cssH, nil
}

func (b *Backend) PagePointer(ctx context.Context, tabID, action string, x, y, dx, dy float64, current func() bool) error {
	if current != nil && !current() {
		return browser.NewError(model.ErrUnavailable, "browser surface unavailable")
	}
	if err := b.ensureAutomationInstalled(ctx, tabID); err != nil {
		return err
	}
	_, err := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
		`return JSON.stringify(window.__edzetWKAutomation.remotePointer(action, x, y, dx, dy));`,
		map[string]any{"action": action, "x": x, "y": y, "dx": dx, "dy": dy}, 3*time.Second)
	return err
}

func (b *Backend) SetRemoteViewport(_ context.Context, tabID string, ov browser.RemoteViewportOverride) error {
	if ov.Reset {
		return b.SetViewport(context.Background(), tabID, browser.ViewportSetting{Preset: "responsive"})
	}
	vp := browser.ViewportSetting{
		Width:  ov.Width,
		Height: ov.Height,
		Mobile: ov.Mobile,
	}
	if ov.Mobile {
		vp.Preset = "mobile"
	} else {
		vp.Preset = "responsive"
	}
	return b.SetViewport(context.Background(), tabID, vp)
}

func (b *Backend) PageKeyboard(ctx context.Context, tabID, text, key string, current func() bool) error {
	if current != nil && !current() {
		return browser.NewError(model.ErrUnavailable, "browser surface unavailable")
	}
	if err := b.ensureAutomationInstalled(ctx, tabID); err != nil {
		return err
	}
	_, err := b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
		`return JSON.stringify(window.__edzetWKAutomation.remoteKeyboard(text, key));`,
		map[string]any{"text": text, "key": key}, 3*time.Second)
	return err
}

// ---------------------------------------------------------------------------
// Internal event emitters & Go callbacks invoked by bridge_darwin.m
// ---------------------------------------------------------------------------

func (b *Backend) emitTabEvent(ev browser.TabEvent) {
	b.mu.RLock()
	cb := b.cfg.OnTabEvent
	b.mu.RUnlock()
	if cb != nil {
		if ev.Engine == "" {
			ev.Engine = browser.EngineWebKit
		}
		cb(ev)
	}
}

//export edzetWKGoOnBeforeNavigate
func edzetWKGoOnBeforeNavigate(cTabID *C.char, cToken *C.char, cURL *C.char, isMainFrame C.int, isUserGesture C.int, targetFrameNil C.int) C.int {
	b := currentActiveBackend()
	if b == nil {
		return 1
	}
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	rawURL := C.GoString(cURL)

	b.mu.RLock()
	policy := b.cfg.URLPolicy
	tab := b.tabs[tabID]
	var checkFile func() error
	if tab != nil && (token == "" || tab.instanceToken == token) {
		checkFile = tab.checkFile
	}
	b.mu.RUnlock()

	if isMainFrame != 0 {
		validatedURL := rawURL
		if policy != nil {
			v, err := policy.ValidateNavigationURL(rawURL)
			if err != nil {
				return 1
			}
			validatedURL = v
		}
		if checkFile != nil {
			if err := checkFile(); err != nil {
				return 1
			}
		}
		if targetFrameNil != 0 {
			// target="_blank": cancel in-place navigation and request a managed tab
			// only when initiated by a user gesture.
			if isUserGesture != 0 && validatedURL != "" {
				enqueueWKCriticalEvent(false, func(be *Backend) {
					be.mu.RLock()
					onPopup := be.cfg.OnPopupRequested
					be.mu.RUnlock()
					if onPopup != nil {
						onPopup(browser.PopupRequest{
							ParentTabID:   tabID,
							Engine:        browser.EngineWebKit,
							InstanceToken: token,
							URL:           validatedURL,
						})
					}
				})
			}
			return 1
		}
		return 0
	}

	// Subframe navigation: validate with ValidateResourceURL.
	if policy != nil {
		if err := policy.ValidateResourceURL(rawURL); err != nil {
			return 1
		}
	}
	return 0
}

//export edzetWKGoOnPopup
func edzetWKGoOnPopup(cTabID *C.char, cToken *C.char, cURL *C.char, isUserGesture C.int) {
	if isUserGesture == 0 {
		return
	}
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	rawURL := C.GoString(cURL)

	enqueueWKCriticalEvent(false, func(b *Backend) {
		b.mu.RLock()
		policy := b.cfg.URLPolicy
		onPopup := b.cfg.OnPopupRequested
		b.mu.RUnlock()
		if policy != nil {
			validated, err := policy.ValidateNavigationURL(rawURL)
			if err != nil {
				return
			}
			rawURL = validated
		}
		if onPopup != nil {
			onPopup(browser.PopupRequest{
				ParentTabID:   tabID,
				Engine:        browser.EngineWebKit,
				InstanceToken: token,
				URL:           rawURL,
			})
		}
	})
}

//export edzetWKGoOnURLChange
func edzetWKGoOnURLChange(cTabID *C.char, cToken *C.char, cURL *C.char) {
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	urlStr := C.GoString(cURL)

	enqueueWKCriticalEvent(false, func(b *Backend) {
		b.mu.Lock()
		if t := b.tabs[tabID]; t != nil && (token == "" || t.instanceToken == token) {
			if t.url != urlStr {
				t.url = urlStr
				t.refGen++
			}
		}
		b.mu.Unlock()

		b.emitTabEvent(browser.TabEvent{
			Kind:          browser.TabEventNavigated,
			TabID:         tabID,
			Engine:        browser.EngineWebKit,
			InstanceToken: token,
			URL:           urlStr,
		})
	})
}

//export edzetWKGoOnTitleChange
func edzetWKGoOnTitleChange(cTabID *C.char, cToken *C.char, cTitle *C.char) {
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	title := C.GoString(cTitle)

	enqueueWKCriticalEvent(false, func(b *Backend) {
		b.mu.Lock()
		if t := b.tabs[tabID]; t != nil && (token == "" || t.instanceToken == token) {
			t.title = title
		}
		b.mu.Unlock()

		b.emitTabEvent(browser.TabEvent{
			Kind:          browser.TabEventTitle,
			TabID:         tabID,
			Engine:        browser.EngineWebKit,
			InstanceToken: token,
			Title:         title,
		})
	})
}

//export edzetWKGoOnLoadingChange
func edzetWKGoOnLoadingChange(cTabID *C.char, cToken *C.char, isLoading C.int, canGoBack C.int, canGoForward C.int) {
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	loading := isLoading != 0
	back := canGoBack != 0
	fwd := canGoForward != 0

	enqueueWKCriticalEvent(false, func(b *Backend) {
		status := browser.NavStatusLoaded
		if loading {
			status = browser.NavStatusLoading
		}
		b.emitTabEvent(browser.TabEvent{
			Kind:          browser.TabEventStatus,
			TabID:         tabID,
			Engine:        browser.EngineWebKit,
			InstanceToken: token,
			Status:        status,
			CanGoBack:     &back,
			CanGoForward:  &fwd,
		})

		// Re-enforce muted flag on newly loaded documents when tab is muted.
		if !loading {
			b.mu.RLock()
			muted := false
			if t := b.tabs[tabID]; t != nil && (token == "" || t.instanceToken == token) {
				muted = t.muted
			}
			b.mu.RUnlock()
			if muted {
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					defer cancel()
					_, _ = b.callAsyncJS(ctx, tabID, C.EDZET_WK_WORLD_CLIENT,
						`if (window.__edzetWKAutomation) { window.__edzetWKAutomation.setMuted(true); }`,
						nil, 2*time.Second)
				}()
			}
		}
	})
}

//export edzetWKGoOnLoadError
func edzetWKGoOnLoadError(cTabID *C.char, cToken *C.char, errorCode C.int, cErrorText *C.char, cFailedURL *C.char) {
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	errText := C.GoString(cErrorText)
	failedURL := C.GoString(cFailedURL)
	code := int(errorCode)

	enqueueWKCriticalEvent(false, func(b *Backend) {
		msg := browser.RedactSecrets(errText)
		if msg == "" {
			msg = fmt.Sprintf("Navigation failed (code %d)", code)
		}
		diag := browser.SanitizeDiagnosticEvent(browser.DiagnosticEvent{
			Kind:     browser.DiagNavigationFailed,
			Severity: "error",
			Summary:  msg,
		})
		b.emitTabEvent(browser.TabEvent{
			Kind:          browser.TabEventError,
			TabID:         tabID,
			Engine:        browser.EngineWebKit,
			InstanceToken: token,
			URL:           failedURL,
			Status:        browser.NavStatusError,
			Error:         msg,
			Diagnostic:    &diag,
		})
	})
}

//export edzetWKGoOnProcessTerminated
func edzetWKGoOnProcessTerminated(cTabID *C.char, cToken *C.char) {
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)

	enqueueWKCriticalEvent(true, func(b *Backend) {
		diag := browser.SanitizeDiagnosticEvent(browser.DiagnosticEvent{
			Kind:     browser.DiagRendererTerminated,
			Severity: "error",
			Summary:  "WebKit web content process terminated unexpectedly.",
		})
		b.emitTabEvent(browser.TabEvent{
			Kind:          browser.TabEventError,
			TabID:         tabID,
			Engine:        browser.EngineWebKit,
			InstanceToken: token,
			Status:        browser.NavStatusError,
			Error:         "WebKit web content process terminated",
			Diagnostic:    &diag,
		})
	})
}

//export edzetWKGoOnJSDialog
func edzetWKGoOnJSDialog(cTabID *C.char, cToken *C.char, cOrigin *C.char, cType *C.char, cMessage *C.char, cDefaultPrompt *C.char) {
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	origin := C.GoString(cOrigin)
	dType := C.GoString(cType)
	msg := C.GoString(cMessage)
	defPrompt := C.GoString(cDefaultPrompt)

	enqueueWKCriticalEvent(true, func(b *Backend) {
		b.mu.Lock()
		if t := b.tabs[tabID]; t != nil && (token == "" || t.instanceToken == token) {
			t.hasDialog = true
		}
		b.mu.Unlock()

		b.emitTabEvent(browser.TabEvent{
			Kind:          browser.TabEventDialog,
			TabID:         tabID,
			Engine:        browser.EngineWebKit,
			InstanceToken: token,
			Dialog: &browser.DialogState{
				Open:          true,
				Type:          dType,
				Message:       browser.RedactSecrets(msg),
				DefaultPrompt: defPrompt,
				URL:           browser.RedactURL(origin),
			},
		})
	})
}

//export edzetWKGoOnContextMenuAddNote
func edzetWKGoOnContextMenuAddNote(cTabID *C.char, cToken *C.char, x C.int, y C.int) {
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	px, py := int(x), int(y)

	enqueueWKCriticalEvent(false, func(b *Backend) {
		b.mu.RLock()
		tab := b.tabs[tabID]
		cb := b.cfg.OnContextMenuAddNote
		b.mu.RUnlock()
		if tab != nil && token != "" && tab.instanceToken != token {
			return
		}
		if cb != nil {
			cb(tabID, px, py)
		}
	})
}

//export edzetWKGoOnScriptMessage
func edzetWKGoOnScriptMessage(cTabID *C.char, cToken *C.char, cChannel *C.char, cPayload *C.char) {
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	channel := C.GoString(cChannel)
	payload := C.GoString(cPayload)

	switch channel {
	case "edzetAnnotation":
		enqueueWKCriticalEvent(false, func(b *Backend) {
			ev, err := annotations.ParseOverlayEvent(payload)
			if err != nil {
				return
			}
			b.mu.RLock()
			cb := b.onAnnotation
			b.mu.RUnlock()
			if cb != nil {
				cb(tabID, token, ev)
			}
		})

	case "edzetDiag":
		// Page-world IPC is untrusted: bound payload size and rate-limit per tab
		// BEFORE enqueueing so a hostile page cannot starve critical tab events.
		if len(payload) > wkDiagMaxPayloadBytes {
			return
		}
		active := currentActiveBackend()
		if active == nil || !active.allowDiagnostic(tabID, time.Now()) {
			return
		}
		enqueueWKEvent(func(b *Backend) {
			ev, ok := browser.ParseDiagnosticPayload(payload)
			if !ok {
				return
			}
			b.mu.RLock()
			cb := b.onDiagnostic
			if cb == nil {
				cb = b.cfg.OnDiagnostic
			}
			b.mu.RUnlock()
			if cb != nil {
				cb(tabID, token, ev)
			}
		})

	case "edzetMeta":
		enqueueWKEvent(func(b *Backend) {
			var meta struct {
				Type string `json:"type"`
				URL  string `json:"url"`
			}
			if json.Unmarshal([]byte(payload), &meta) != nil {
				return
			}
			if meta.Type == "favicon" && meta.URL != "" {
				b.mu.RLock()
				policy := b.cfg.URLPolicy
				b.mu.RUnlock()
				validated, err := policy.ValidateFaviconURL(meta.URL)
				if err != nil || validated == "" {
					return
				}
				b.emitTabEvent(browser.TabEvent{
					Kind:          browser.TabEventFavicon,
					TabID:         tabID,
					Engine:        browser.EngineWebKit,
					InstanceToken: token,
					FaviconURL:    validated,
				})
			}
		})
	}
}

//export edzetWKGoOnBeforeDownload
func edzetWKGoOnBeforeDownload(cTabID *C.char, cToken *C.char, cDownloadURL *C.char, cSuggestedName *C.char, destPathBuf *C.char, destPathBufLen C.size_t) C.int {
	b := currentActiveBackend()
	if b == nil {
		return 0
	}
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	downloadURL := C.GoString(cDownloadURL)
	suggested := C.GoString(cSuggestedName)

	b.mu.RLock()
	policy := b.cfg.URLPolicy
	onBefore := b.cfg.OnBeforeDownload
	tab := b.tabs[tabID]
	b.mu.RUnlock()

	if tab != nil && token != "" && tab.instanceToken != token {
		return 0
	}
	if policy != nil {
		if _, err := policy.ValidateDownloadURL(downloadURL); err != nil {
			return 0
		}
	}
	if onBefore == nil {
		return 0
	}
	destPath, allow := onBefore(tabID, downloadURL, suggested)
	if !allow || strings.TrimSpace(destPath) == "" {
		return 0
	}
	if destPathBuf == nil || destPathBufLen == 0 {
		return 0
	}
	maxCopy := int(destPathBufLen) - 1
	if len(destPath) > maxCopy {
		return 0
	}
	dst := unsafe.Slice((*byte)(unsafe.Pointer(destPathBuf)), int(destPathBufLen))
	copy(dst, destPath)
	dst[len(destPath)] = 0
	return 1
}

//export edzetWKGoOnDownloadUpdated
func edzetWKGoOnDownloadUpdated(cTabID *C.char, cToken *C.char, cFullPath *C.char, cState *C.char, receivedBytes C.int64_t) {
	tabID := C.GoString(cTabID)
	token := C.GoString(cToken)
	fullPath := C.GoString(cFullPath)
	state := C.GoString(cState)
	bytes := int64(receivedBytes)

	enqueueWKCriticalEvent(false, func(b *Backend) {
		b.mu.RLock()
		onUpd := b.cfg.OnDownloadUpdated
		tab := b.tabs[tabID]
		b.mu.RUnlock()
		if tab != nil && token != "" && tab.instanceToken != token {
			return
		}
		if onUpd != nil {
			onUpd(tabID, fullPath, state, bytes)
		}
	})
}

//export edzetWKGoOnAsyncResult
func edzetWKGoOnAsyncResult(reqID C.int64_t, ok C.int, data unsafe.Pointer, dataLen C.size_t, errMsg *C.char) {
	b := currentActiveBackend()
	if b == nil {
		return
	}
	rep := asyncReply{ok: ok != 0}
	if data != nil && dataLen > 0 {
		if uint64(dataLen) > math.MaxInt32 || uint64(dataLen) > wkMaxAsyncResultBytes {
			rep.ok = false
			rep.err = fmt.Sprintf("WebKit async result too large (%d bytes)", uint64(dataLen))
		} else {
			rep.data = C.GoBytes(data, C.int(dataLen))
		}
	}
	if errMsg != nil && rep.err == "" {
		rep.err = C.GoString(errMsg)
	}
	b.resolveAsyncReq(int64(reqID), rep)
}
