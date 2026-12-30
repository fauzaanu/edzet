package electron

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"edzet/internal/browser/cdp"
	"edzet/internal/desktop/rpc"
)

const (
	// ElectronTabEndpointPrefix identifies an in-process Electron browser tab
	// controlled over ShellBridge (webContents.debugger) with no TCP CDP port.
	ElectronTabEndpointPrefix = "electron-tab://"

	shellCDPRespBuffer    = 256
	shellCDPEventBuffer   = 512
	shellCDPDetachTimeout = 1 * time.Second
)

// ElectronTabEndpoint returns the synthetic CDP endpoint identifier for an
// Electron browser tab routed over ShellBridge.
func ElectronTabEndpoint(tabID string) string {
	return ElectronTabEndpointPrefix + strings.TrimSpace(tabID)
}

// ParseElectronTabEndpoint validates and extracts the tabID from an
// electron-tab://<tabID> endpoint.
func ParseElectronTabEndpoint(endpoint string) (string, error) {
	trimmed := strings.TrimSpace(endpoint)
	if !strings.HasPrefix(trimmed, ElectronTabEndpointPrefix) {
		return "", fmt.Errorf("%w: expected %s<tabId>, got %q", cdp.ErrInvalidWSURL, ElectronTabEndpointPrefix, trimmed)
	}
	tabID := strings.TrimSpace(strings.TrimPrefix(trimmed, ElectronTabEndpointPrefix))
	if tabID == "" || strings.ContainsAny(tabID, "/?# \t\r\n") {
		return "", fmt.Errorf("%w: invalid electron tab id in %q", cdp.ErrInvalidWSURL, trimmed)
	}
	return tabID, nil
}

// cdpTransportHub multiplexes ShellBridge browser.cdpEvent and
// browser.cdpDetached notifications to active per-tab shellCDPTransport instances.
type cdpTransportHub struct {
	bridge *rpc.ShellBridge

	mu         sync.RWMutex
	transports map[string]*shellCDPTransport
}

func newCDPTransportHub(bridge *rpc.ShellBridge) *cdpTransportHub {
	return &cdpTransportHub{
		bridge:     bridge,
		transports: make(map[string]*shellCDPTransport),
	}
}

func (h *cdpTransportHub) RegisterHandlers() {
	if h == nil || h.bridge == nil {
		return
	}
	h.bridge.HandleNotification("browser.cdpEvent", h.handleCDPEvent)
	h.bridge.HandleNotification("browser.cdpDetached", h.handleCDPDetached)
}

// Dial attaches Electron's in-process webContents.debugger for the tab named in
// endpoint ("electron-tab://<tabID>") and returns a cdp.Transport backed by
// ShellBridge with zero localhost TCP CDP port.
func (h *cdpTransportHub) Dial(ctx context.Context, endpoint string) (cdp.Transport, error) {
	if h == nil || h.bridge == nil {
		return nil, errors.New("electron cdp transport: shell bridge is not configured")
	}
	tabID, err := ParseElectronTabEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	if err := h.bridge.Call(ctx, "browser.cdpAttach", map[string]any{"tabId": tabID}, nil); err != nil {
		return nil, fmt.Errorf("electron cdp attach %s: %w", tabID, err)
	}

	tr := newShellCDPTransport(h, tabID)
	h.mu.Lock()
	prev := h.transports[tabID]
	h.transports[tabID] = tr
	h.mu.Unlock()

	if prev != nil && prev != tr {
		prev.closeInternal(false)
	}
	return tr, nil
}

func (h *cdpTransportHub) unregister(tabID string, tr *shellCDPTransport) {
	h.mu.Lock()
	if h.transports[tabID] == tr {
		delete(h.transports, tabID)
	}
	h.mu.Unlock()
}

func (h *cdpTransportHub) CloseAll() {
	if h == nil {
		return
	}
	h.mu.Lock()
	all := make([]*shellCDPTransport, 0, len(h.transports))
	for id, tr := range h.transports {
		all = append(all, tr)
		delete(h.transports, id)
	}
	h.mu.Unlock()

	for _, tr := range all {
		tr.closeInternal(false)
	}
}

func (h *cdpTransportHub) handleCDPEvent(params json.RawMessage) {
	var ev struct {
		TabID     string          `json:"tabId"`
		Method    string          `json:"method"`
		Params    json.RawMessage `json:"params,omitempty"`
		SessionID string          `json:"sessionId,omitempty"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return
	}
	tabID := strings.TrimSpace(ev.TabID)
	if tabID == "" || strings.TrimSpace(ev.Method) == "" {
		return
	}

	h.mu.RLock()
	tr := h.transports[tabID]
	h.mu.RUnlock()
	if tr == nil {
		return
	}

	frame, err := json.Marshal(struct {
		Method    string          `json:"method"`
		Params    json.RawMessage `json:"params,omitempty"`
		SessionID string          `json:"sessionId,omitempty"`
	}{
		Method:    ev.Method,
		Params:    ev.Params,
		SessionID: ev.SessionID,
	})
	if err != nil {
		return
	}
	tr.deliverEvent(frame)
}

func (h *cdpTransportHub) handleCDPDetached(params json.RawMessage) {
	var ev struct {
		TabID  string `json:"tabId"`
		Reason string `json:"reason,omitempty"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return
	}
	tabID := strings.TrimSpace(ev.TabID)
	if tabID == "" {
		return
	}

	h.mu.Lock()
	tr := h.transports[tabID]
	if tr != nil {
		delete(h.transports, tabID)
	}
	h.mu.Unlock()

	if tr != nil {
		tr.closeInternal(false)
	}
}

// shellCDPTransport implements cdp.Transport over Electron's ShellBridge using
// browser.cdpAttach / browser.cdpSendCommand / browser.cdpDetach / browser.cdpEvent.
type shellCDPTransport struct {
	hub   *cdpTransportHub
	tabID string

	ctx    context.Context
	cancel context.CancelFunc

	respCh  chan []byte
	eventCh chan []byte

	closeOnce sync.Once
	closed    chan struct{}
}

func newShellCDPTransport(hub *cdpTransportHub, tabID string) *shellCDPTransport {
	ctx, cancel := context.WithCancel(context.Background())
	return &shellCDPTransport{
		hub:     hub,
		tabID:   tabID,
		ctx:     ctx,
		cancel:  cancel,
		respCh:  make(chan []byte, shellCDPRespBuffer),
		eventCh: make(chan []byte, shellCDPEventBuffer),
		closed:  make(chan struct{}),
	}
}

func (t *shellCDPTransport) Send(ctx context.Context, raw []byte) error {
	if int64(len(raw)) > cdp.MaxFrameBytes {
		return cdp.ErrFrameTooLarge
	}
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-t.closed:
		return cdp.ErrTransportClosed
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	var req struct {
		ID        *int64          `json:"id,omitempty"`
		Method    string          `json:"method"`
		Params    json.RawMessage `json:"params,omitempty"`
		SessionID string          `json:"sessionId,omitempty"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return fmt.Errorf("electron cdp transport: decode request: %w", err)
	}
	if strings.TrimSpace(req.Method) == "" {
		return errors.New("electron cdp transport: request missing method")
	}

	shellParams := map[string]any{
		"tabId":  t.tabID,
		"method": req.Method,
	}
	if len(req.Params) > 0 && string(req.Params) != "null" {
		shellParams["params"] = req.Params
	}
	if req.SessionID != "" {
		shellParams["sessionId"] = req.SessionID
	}

	go t.dispatchCommand(ctx, req.ID, req.SessionID, shellParams)
	return nil
}

func (t *shellCDPTransport) dispatchCommand(
	callerCtx context.Context,
	reqID *int64,
	sessionID string,
	shellParams map[string]any,
) {
	callCtx, cancel := context.WithCancel(t.ctx)
	stopLink := context.AfterFunc(callerCtx, cancel)
	defer func() {
		stopLink()
		cancel()
	}()

	var rawResult json.RawMessage
	err := t.hub.bridge.Call(callCtx, "browser.cdpSendCommand", shellParams, &rawResult)
	if err != nil {
		select {
		case <-t.closed:
			return
		default:
		}
		if callerCtx.Err() != nil {
			return
		}
		var rpcErr *rpc.ShellRPCError
		if errors.As(err, &rpcErr) {
			if reqID != nil {
				t.deliverResponse(*reqID, sessionID, nil, parseShellCDPError(rpcErr))
			}
			return
		}
		// Underlying ShellBridge connection dropped or closed: tear down this
		// transport so cdp.Client closes and CDPBridge can re-attach cleanly.
		t.closeInternal(false)
		return
	}

	if reqID == nil {
		return
	}

	var wrappedErr struct {
		CDPError *cdp.ProtocolError `json:"cdpError"`
	}
	if len(rawResult) > 0 && json.Unmarshal(rawResult, &wrappedErr) == nil && wrappedErr.CDPError != nil {
		t.deliverResponse(*reqID, sessionID, nil, wrappedErr.CDPError)
		return
	}

	if len(rawResult) == 0 || string(rawResult) == "null" {
		rawResult = json.RawMessage("{}")
	}
	t.deliverResponse(*reqID, sessionID, rawResult, nil)
}

func parseShellCDPError(rpcErr *rpc.ShellRPCError) *cdp.ProtocolError {
	if rpcErr == nil {
		return &cdp.ProtocolError{Code: -32000, Message: "cdp command failed"}
	}
	trimmed := strings.TrimSpace(rpcErr.Message)
	if strings.HasPrefix(trimmed, "{") {
		var parsed cdp.ProtocolError
		if json.Unmarshal([]byte(trimmed), &parsed) == nil && (parsed.Code != 0 || parsed.Message != "") {
			if parsed.Code == 0 {
				parsed.Code = -32000
			}
			return &parsed
		}
	}
	code := int64(-32000)
	if n, err := strconv.ParseInt(strings.TrimSpace(rpcErr.Code), 10, 64); err == nil && n != 0 {
		code = n
	}
	msg := trimmed
	if msg == "" {
		msg = "cdp command failed"
	}
	return &cdp.ProtocolError{Code: code, Message: msg}
}

func (t *shellCDPTransport) deliverResponse(id int64, sessionID string, result json.RawMessage, protoErr *cdp.ProtocolError) {
	frame, err := json.Marshal(struct {
		ID        int64              `json:"id"`
		SessionID string             `json:"sessionId,omitempty"`
		Result    json.RawMessage    `json:"result,omitempty"`
		Error     *cdp.ProtocolError `json:"error,omitempty"`
	}{
		ID:        id,
		SessionID: sessionID,
		Result:    result,
		Error:     protoErr,
	})
	if err != nil {
		return
	}
	select {
	case <-t.closed:
	case t.respCh <- frame:
	}
}

func (t *shellCDPTransport) deliverEvent(frame []byte) {
	select {
	case <-t.closed:
		return
	default:
	}
	select {
	case t.eventCh <- frame:
	default:
		// Evict oldest queued event if consumer falls behind; never stall ShellBridge.
		select {
		case <-t.eventCh:
		default:
		}
		select {
		case t.eventCh <- frame:
		default:
		}
	}
}

func (t *shellCDPTransport) Receive(ctx context.Context) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	// Always prioritize command responses ahead of asynchronous CDP events.
	select {
	case <-t.closed:
		return nil, cdp.ErrTransportClosed
	case msg := <-t.respCh:
		return msg, nil
	default:
	}
	select {
	case <-t.closed:
		return nil, cdp.ErrTransportClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	case msg := <-t.respCh:
		return msg, nil
	case msg := <-t.eventCh:
		return msg, nil
	}
}

func (t *shellCDPTransport) Close() error {
	t.closeInternal(true)
	return nil
}

func (t *shellCDPTransport) closeInternal(notifyElectron bool) {
	t.closeOnce.Do(func() {
		if t.hub != nil {
			t.hub.unregister(t.tabID, t)
		}
		t.cancel()
		close(t.closed)

		if notifyElectron && t.hub != nil && t.hub.bridge != nil && t.hub.bridge.Connected() {
			bridge := t.hub.bridge
			tabID := t.tabID
			go func() {
				detachCtx, cancel := context.WithTimeout(context.Background(), shellCDPDetachTimeout)
				defer cancel()
				_ = bridge.Call(detachCtx, "browser.cdpDetach", map[string]any{"tabId": tabID}, nil)
			}()
		}
	})
}
