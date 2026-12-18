package browser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
)

func makeTestPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 140, B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type screenshotMockBackend struct {
	*mockBackend
	engine     EngineID
	shotData   []byte
	lastOpts   ScreenshotOptions
	rejectFull bool
}

func (b *screenshotMockBackend) CaptureScreenshot(_ context.Context, tabID string, opts ScreenshotOptions) (ScreenshotResult, error) {
	b.lastOpts = opts
	if b.rejectFull && opts.FullPage {
		return ScreenshotResult{}, NewError(ErrEngineUnsupported, "WebKit supports viewport, element, and region screenshots; use Chromium for full-page")
	}
	return ScreenshotResult{
		TabID:        tabID,
		Engine:       b.engine,
		Format:       "png",
		MIMEType:     "image/png",
		Data:         b.shotData,
		ElementLabel: "Featured Card",
	}, nil
}

func TestManagerCaptureScreenshotAndVaultSave(t *testing.T) {
	ctx := context.Background()
	appData := t.TempDir()
	assetsDir := filepath.Join(t.TempDir(), "assets")
	pngBytes := makeTestPNGBytes(t, 420, 240)

	wkBackend := &screenshotMockBackend{
		mockBackend: newMockBackend(),
		engine:      EngineWebKit,
		shotData:    pngBytes,
		rejectFull:  true,
	}

	var followed []ChangedEvent
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  appData,
		Backends: []EngineRegistration{
			{ID: EngineChromium, Backend: &screenshotMockBackend{mockBackend: newMockBackend(), engine: EngineChromium, shotData: pngBytes}},
			{ID: EngineWebKit, Backend: wkBackend},
		},
		InstallerOptions: &InstallerOptions{GOOS: "darwin", GOARCH: "arm64"},
		OnChanged: func(ev ChangedEvent) {
			if ev.Operation == "tab_activated" || ev.Operation == "agent_page" {
				followed = append(followed, ev)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	// Open a Chromium tab and a WebKit tab (with sensitive query token in URL).
	tab1, err := mgr.OpenTab(ctx, OpenTabOptions{
		ProjectID: "proj-1",
		URL:       "https://example.com/design?token=super-secret-123",
		Engine:    EngineChromium,
	})
	if err != nil {
		t.Fatal(err)
	}
	tab2, err := mgr.OpenTab(ctx, OpenTabOptions{
		ProjectID: "proj-1",
		URL:       "https://example.org/pricing?api_key=leak-me",
		Engine:    EngineWebKit,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. AgentCaptureScreenshot follows tab1 live, decodes dimensions, and redacts URL.
	followed = nil
	shot, err := mgr.AgentCaptureScreenshot(WithAgentProject(ctx, "proj-1"), tab1.ID, ScreenshotOptions{
		Selector: ".hero",
		Padding:  16,
	})
	if err != nil {
		t.Fatalf("AgentCaptureScreenshot: %v", err)
	}
	if shot.Width != 420 || shot.Height != 240 || shot.MIMEType != "image/png" || shot.TargetKind != "element" {
		t.Fatalf("unexpected shot metadata: %+v", shot)
	}
	if strings.Contains(shot.URL, "super-secret-123") {
		t.Fatalf("URL was not redacted: %q", shot.URL)
	}
	if mgr.ActiveTabID() != tab1.ID || len(followed) == 0 {
		t.Fatalf("expected AgentCaptureScreenshot to follow tab1 live, active=%q events=%d", mgr.ActiveTabID(), len(followed))
	}

	// 2. Stale epoch returns ErrConflict.
	if _, err := mgr.AgentCaptureScreenshot(ctx, tab1.ID, ScreenshotOptions{Ref: "aria-ref=t1-1-1", Epoch: 9999}); err == nil {
		t.Fatal("expected stale epoch conflict")
	} else {
		var me *model.Error
		if !errors.As(err, &me) || me.Code != model.ErrConflict {
			t.Fatalf("expected ErrConflict, got %v", err)
		}
	}

	// 3. WebKit fullPage returns ErrEngineUnsupported.
	if _, err := mgr.AgentCaptureScreenshot(ctx, tab2.ID, ScreenshotOptions{FullPage: true}); err == nil {
		t.Fatal("expected WebKit fullPage ErrEngineUnsupported")
	} else {
		var me *model.Error
		if !errors.As(err, &me) || me.Code != ErrEngineUnsupported {
			t.Fatalf("expected ErrEngineUnsupported, got %v", err)
		}
	}

	// 4. Disabling AI access rejects AgentCaptureScreenshot with ErrAIDisabled.
	st := mgr.GetSettings()
	st.AllowAIAccess = false
	if _, err := mgr.UpdateSettings(st); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AgentCaptureScreenshot(ctx, tab1.ID, ScreenshotOptions{}); err == nil {
		t.Fatal("expected ErrAIDisabled")
	} else {
		var me *model.Error
		if !errors.As(err, &me) || me.Code != ErrAIDisabled {
			t.Fatalf("expected ErrAIDisabled, got %v", err)
		}
	}

	// 5. SaveScreenshotToVault sanitizes traversal names and handles collisions atomically.
	vp1, name1, err := mgr.SaveScreenshotToVault(ctx, assetsDir, "../../Hero Banner!.jpg", shot)
	if err != nil {
		t.Fatalf("SaveScreenshotToVault 1: %v", err)
	}
	if !strings.HasPrefix(vp1, "assets/") || !strings.HasSuffix(vp1, ".png") || strings.Contains(vp1, "..") {
		t.Fatalf("unexpected sanitized vault path: %q (%q)", vp1, name1)
	}
	vp2, _, err := mgr.SaveScreenshotToVault(ctx, assetsDir, "../../Hero Banner!.jpg", shot)
	if err != nil {
		t.Fatalf("SaveScreenshotToVault 2: %v", err)
	}
	if vp2 == vp1 || !strings.HasSuffix(vp2, "-2.png") {
		t.Fatalf("expected collision-safe unique name -2.png, got %q vs %q", vp2, vp1)
	}
	diskBytes, err := os.ReadFile(filepath.Join(assetsDir, filepath.Base(vp1)))
	if err != nil || !bytes.Equal(diskBytes, pngBytes) {
		t.Fatalf("saved file mismatch: err=%v len=%d", err, len(diskBytes))
	}

	// 6. Disabling Browser plugin rejects CaptureScreenshot with ErrPluginDisabled.
	if err := mgr.SetPluginEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CaptureScreenshot(ctx, tab1.ID, ScreenshotOptions{}); err == nil {
		t.Fatal("expected ErrPluginDisabled")
	} else {
		var me *model.Error
		if !errors.As(err, &me) || me.Code != ErrPluginDisabled {
			t.Fatalf("expected ErrPluginDisabled, got %v", err)
		}
	}
}
