package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/browser/cdp"
	"edzet/internal/model"
)

type extPopupMockBackend struct {
	*mockBackend

	extMu       sync.Mutex
	allowAIChat bool
	popupOpen   bool
	popupID     string
	popupExtID  string
	popupName   string
	popupTitle  string
	popupURL    string
	closedTabs  []string
}

func newExtPopupMockBackend(extID, name string) *extPopupMockBackend {
	return &extPopupMockBackend{
		mockBackend: newMockBackend(),
		popupExtID:  extID,
		popupID:     BuildExtensionPopupTabID(extID),
		popupName:   name,
		popupTitle:  name + " Vault",
		popupURL:    "chrome-extension://" + extID + "/popup/index.html",
	}
}

func (b *extPopupMockBackend) SetExtensionTabOpener(func(ctx context.Context, extURL string) (string, error)) {
}

func (b *extPopupMockBackend) ListExtensions(_ context.Context) ([]ExtensionSummary, error) {
	b.extMu.Lock()
	defer b.extMu.Unlock()
	return []ExtensionSummary{
		{
			ID:          b.popupExtID,
			Name:        b.popupName,
			Version:     "1.0.0",
			Enabled:     true,
			AllowAIChat: b.allowAIChat,
			HasPopup:    true,
		},
	}, nil
}

func (b *extPopupMockBackend) TriggerExtension(_ context.Context, extensionID string) (ExtensionTriggerResult, error) {
	b.extMu.Lock()
	defer b.extMu.Unlock()
	if extensionID != b.popupExtID {
		return ExtensionTriggerResult{}, NewError(model.ErrNotFound, "extension not found")
	}
	if !b.allowAIChat {
		return ExtensionTriggerResult{}, NewError(ErrAIDisabled, "not enabled for AI Chat")
	}
	b.popupOpen = true
	return ExtensionTriggerResult{
		OK:        true,
		ID:        b.popupExtID,
		Name:      b.popupName,
		Action:    "opened_popup",
		URL:       b.popupURL,
		Title:     b.popupTitle,
		TabID:     b.popupID,
		PopupOpen: true,
	}, nil
}

func (b *extPopupMockBackend) GetAIExtensionPopup(_ context.Context) (ExtensionPopupInfo, error) {
	b.extMu.Lock()
	defer b.extMu.Unlock()
	if !b.popupOpen || !b.allowAIChat {
		return ExtensionPopupInfo{Open: false}, nil
	}
	return ExtensionPopupInfo{
		Open:        true,
		TabID:       b.popupID,
		ExtensionID: b.popupExtID,
		Name:        b.popupName,
		Title:       b.popupTitle,
		URL:         b.popupURL,
		AllowAIChat: true,
	}, nil
}

func (b *extPopupMockBackend) DevToolsEndpoint(ctx context.Context, tabID string) (string, error) {
	if IsExtensionPopupTabID(tabID) {
		return "ws://127.0.0.1:9222/devtools/page/" + tabID, nil
	}
	return b.mockBackend.DevToolsEndpoint(ctx, tabID)
}

func (b *extPopupMockBackend) CloseTab(ctx context.Context, tabID string) error {
	if IsExtensionPopupTabID(tabID) {
		b.extMu.Lock()
		b.popupOpen = false
		b.closedTabs = append(b.closedTabs, tabID)
		b.extMu.Unlock()
		return nil
	}
	return b.mockBackend.CloseTab(ctx, tabID)
}

func TestAIAuthorizedExtensionPopupCDPAndRevocation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	extID := "nngceckbapebfimnlniiiahkandclblb"
	popupTabID := BuildExtensionPopupTabID(extID)
	pngB64 := base64.StdEncoding.EncodeToString(makeTinyPNG(t))

	peer := newFakeCDPPeer()
	var insertedText atomic.Value
	peer.handle("Accessibility.getFullAXTree", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{
			"nodes": []map[string]any{
				{
					"nodeId":   "1",
					"role":     map[string]any{"value": "RootWebArea"},
					"name":     map[string]any{"value": "Bitwarden Vault"},
					"childIds": []string{"2"},
				},
				{
					"nodeId":           "2",
					"backendDOMNodeId": 420,
					"role":             map[string]any{"value": "textbox"},
					"name":             map[string]any{"value": "Note Title"},
				},
			},
		}, nil
	})
	peer.handle("Runtime.evaluate", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{
			"result": map[string]any{
				"type": "object",
				"value": map[string]any{
					"url":         "chrome-extension://" + extID + "/popup/index.html",
					"title":       "Bitwarden Vault",
					"contentType": "text/html",
					"text":        "Bitwarden Vault Note Title Save",
				},
			},
		}, nil
	})
	peer.handle("DOM.getDocument", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"root": map[string]any{"nodeId": 1}}, nil
	})
	peer.handle("DOM.querySelector", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"nodeId": 42}, nil
	})
	peer.handle("DOM.describeNode", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"node": map[string]any{"backendNodeId": 420}}, nil
	})
	peer.handle("DOM.scrollIntoViewIfNeeded", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{}, nil
	})
	peer.handle("DOM.resolveNode", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"object": map[string]any{"objectId": "obj-42"}}, nil
	})
	peer.handle("DOM.getBoxModel", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"model": map[string]any{"content": []float64{10, 10, 210, 10, 210, 40, 10, 40}}}, nil
	})
	peer.handle("DOM.focus", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{}, nil
	})
	peer.handle("Runtime.callFunctionOn", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"result": map[string]any{"type": "undefined"}}, nil
	})
	peer.handle("Input.insertText", func(raw json.RawMessage) (any, *cdp.ProtocolError) {
		var p struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(raw, &p)
		insertedText.Store(p.Text)
		return map[string]any{}, nil
	})
	peer.handle("Page.captureScreenshot", func(_ json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"data": pngB64}, nil
	})

	var dialedEndpoints []string
	var dialMu sync.Mutex
	cdpBridge := NewCDPBridgeWithTransport(func(tabID string) (string, error) {
		return "ws://127.0.0.1:9222/devtools/page/" + tabID, nil
	}, func(_ context.Context, endpoint string) (cdp.Transport, error) {
		dialMu.Lock()
		dialedEndpoints = append(dialedEndpoints, endpoint)
		dialMu.Unlock()
		return peer.serve(t), nil
	})
	defer cdpBridge.Close()

	be := newExtPopupMockBackend(extID, "Bitwarden")
	mgr, err := NewManager(ManagerOptions{
		ResolveFile:      testBrowserFile,
		AppDataDir:       t.TempDir(),
		Backend:          be,
		CDP:              cdpBridge,
		AICDPIdleTimeout: 60 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	settings := mgr.GetSettings()
	settings.AllowAIAccess = true
	if _, err := mgr.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}

	// Open a regular webpage tab first so we can verify popup operations never disturb it.
	webTab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com/"})
	if err != nil {
		t.Fatalf("OpenTab webpage: %v", err)
	}

	// OpenTab MUST continue to block arbitrary chrome-extension:// URLs.
	if _, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "chrome-extension://" + extID + "/popup/index.html", FromAgent: true}); err == nil {
		t.Fatalf("expected OpenTab to block chrome-extension:// URL")
	} else {
		var mErr *model.Error
		if !errors.As(err, &mErr) || mErr.Code != ErrURLBlocked {
			t.Fatalf("expected ErrURLBlocked for chrome-extension:// OpenTab, got %v", err)
		}
	}

	// While allowAiChat=false (even if popup is open by human), GetAIExtensionPopup reports open=false
	// and targeting ext-popup-* is rejected with ErrExtensionAIDisabled.
	be.extMu.Lock()
	be.popupOpen = true
	be.allowAIChat = false
	be.extMu.Unlock()

	info, err := mgr.GetAIExtensionPopup(ctx)
	if err != nil {
		t.Fatalf("GetAIExtensionPopup: %v", err)
	}
	if info.Open {
		t.Fatalf("expected popup hidden while allowAiChat=false, got %+v", info)
	}
	if _, err := mgr.AgentSnapshot(ctx, popupTabID, SnapshotOptions{}); err == nil {
		t.Fatalf("expected AgentSnapshot rejected when allowAiChat=false")
	} else {
		var mErr *model.Error
		if !errors.As(err, &mErr) || mErr.Code != ErrExtensionAIDisabled {
			t.Fatalf("expected ErrExtensionAIDisabled, got %v", err)
		}
	}

	// Enable allowAiChat=true -> TriggerExtension returns ext-popup-* tabID + PopupOpen + Message.
	be.extMu.Lock()
	be.allowAIChat = true
	be.extMu.Unlock()

	trig, err := mgr.TriggerExtension(ctx, extID)
	if err != nil {
		t.Fatalf("TriggerExtension: %v", err)
	}
	if !trig.OK || !trig.PopupOpen || trig.TabID != popupTabID || trig.Message == "" {
		t.Fatalf("unexpected trigger result: %+v", trig)
	}

	// GetAIExtensionPopup now surfaces the open popup.
	info, err = mgr.GetAIExtensionPopup(ctx)
	if err != nil || !info.Open || info.TabID != popupTabID || !info.AllowAIChat {
		t.Fatalf("GetAIExtensionPopup = (%+v, %v), want open popup", info, err)
	}

	// Snapshot, Act (fill), Screenshot all route to popupTabID over CDP without disturbing webTab.
	snap, err := mgr.AgentSnapshot(ctx, popupTabID, SnapshotOptions{IncludeText: true})
	if err != nil {
		t.Fatalf("AgentSnapshot popup: %v", err)
	}
	if snap.TabID != popupTabID || snap.Epoch == 0 {
		t.Fatalf("unexpected popup snapshot: %+v", snap)
	}
	if !cdpBridge.IsTabAttached(popupTabID) {
		t.Fatalf("expected CDP attached to popupTabID after AgentSnapshot")
	}

	actRes, err := mgr.AgentAct(ctx, popupTabID, ActionRequest{
		Action:   "fill",
		Selector: "#note-title",
		Text:     "Vault Secret",
	})
	if err != nil || !actRes.OK {
		t.Fatalf("AgentAct fill popup = (%+v, %v)", actRes, err)
	}
	if got, _ := insertedText.Load().(string); got != "Vault Secret" {
		t.Fatalf("expected Input.insertText 'Vault Secret', got %q", got)
	}

	shot, err := mgr.AgentCaptureScreenshot(ctx, popupTabID, ScreenshotOptions{})
	if err != nil {
		t.Fatalf("AgentCaptureScreenshot popup: %v", err)
	}
	if shot.TabID != popupTabID || shot.Width != 4 || shot.Height != 4 {
		t.Fatalf("unexpected popup screenshot: %+v", shot)
	}

	// ReleaseAllAICDP immediately detaches CDP from the extension popup.
	mgr.ReleaseAllAICDP()
	if cdpBridge.IsTabAttached(popupTabID) {
		t.Fatalf("expected ReleaseAllAICDP to detach CDP from popupTabID")
	}

	// Active webpage tab remained completely untouched and debugger-free!
	if mgr.ActiveTabID() != webTab.ID {
		t.Fatalf("active webpage tab changed from %q to %q", webTab.ID, mgr.ActiveTabID())
	}
	if cdpBridge.IsTabAttached(webTab.ID) {
		t.Fatalf("expected webpage tab to remain debugger-free")
	}

	// Revoking allowAiChat while open blocks subsequent calls with ErrExtensionAIDisabled.
	be.extMu.Lock()
	be.allowAIChat = false
	be.extMu.Unlock()
	if _, err := mgr.AgentSnapshot(ctx, popupTabID, SnapshotOptions{}); err == nil {
		t.Fatalf("expected AgentSnapshot rejected after allowAiChat revoked")
	} else {
		var mErr *model.Error
		if !errors.As(err, &mErr) || mErr.Code != ErrExtensionAIDisabled {
			t.Fatalf("expected ErrExtensionAIDisabled after revocation, got %v", err)
		}
	}

	// Re-enable and close only the extension popup via CloseTab(popupTabID).
	be.extMu.Lock()
	be.allowAIChat = true
	be.extMu.Unlock()
	if err := mgr.CloseTab(ctx, popupTabID); err != nil {
		t.Fatalf("CloseTab popup: %v", err)
	}
	if _, err := mgr.GetTab(webTab.ID); err != nil {
		t.Fatalf("closing extension popup must not close webpage tab: %v", err)
	}
}
