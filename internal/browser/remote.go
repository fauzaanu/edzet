package browser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// RemoteViewport contains only the page surface. The binding is local to
// the desktop and must never become a client-selectable browser target.
type RemoteViewport struct {
	JPEG          []byte
	Data          []byte `json:"-"`
	Format        string `json:"-"` // "jpeg" or "webp"
	Width, Height int
	CSSWidth      int    `json:"-"`
	CSSHeight     int    `json:"-"`
	TabID         string `json:"-"`
	Epoch         uint64 `json:"-"`
	CanBack       bool   `json:"-"`
	CanForward    bool   `json:"-"`
}

// CaptureOptions configures adaptive remote frame capture.
type CaptureOptions struct {
	Format    string // "webp" or "jpeg"
	Quality   int    // 40..90
	MaxWidth  int
	MaxHeight int
}

// RemoteViewportOverride configures or resets CDP viewport emulation for a
// paired remote display.
type RemoteViewportOverride struct {
	Width  int
	Height int
	DPR    float64
	Mobile bool
	Reset  bool
}

type remoteSurface interface {
	CapturePage(context.Context, string) ([]byte, error)
	PagePointer(context.Context, string, string, float64, float64, float64, float64, func() bool) error
}

type remoteSurfaceV2 interface {
	CapturePageOptions(context.Context, string, CaptureOptions) ([]byte, string, float64, float64, error)
	SetRemoteViewport(context.Context, string, RemoteViewportOverride) error
	PageKeyboard(context.Context, string, string, string, func() bool) error
}

var errRemotePage = errors.New("active browser page unavailable")

var allowedRemoteKeys = map[string]bool{
	"Enter":      true,
	"Backspace":  true,
	"Tab":        true,
	"Escape":     true,
	"ArrowUp":    true,
	"ArrowDown":  true,
	"ArrowLeft":  true,
	"ArrowRight": true,
}

func (m *Manager) remoteTab(ctx context.Context, documentID string) (TabState, error) {
	if m == nil || documentID == "" || ctx.Err() != nil {
		return TabState{}, errRemotePage
	}
	id := m.ActiveTabID()
	initial, err := m.GetTab(id)
	if err != nil || !initial.Visible || !initial.Active || initial.DocumentID != documentID || m.checkTabFile(ctx, id) != nil {
		return TabState{}, errRemotePage
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	tab := m.tabs[id]
	if ctx.Err() != nil || !m.pluginEnabled || m.closed || m.viewportHidden || m.activeTabID != id ||
		tab == nil || !m.backendReady[tab.Engine] || !tab.Visible || !tab.Active || tab.DocumentID != documentID || tab.Dialog != nil {
		return TabState{}, errRemotePage
	}
	return m.copyTabLocked(tab), nil
}

func (m *Manager) remoteCurrent(ctx context.Context, documentID string, expected TabState) bool {
	tab, err := m.remoteTab(ctx, documentID)
	return err == nil && tab.ID == expected.ID && tab.Epoch == expected.Epoch
}

func (m *Manager) RemoteFrame(ctx context.Context, documentID string) (RemoteViewport, error) {
	return m.RemoteFrameWithOptions(ctx, documentID, CaptureOptions{Format: "jpeg", Quality: 82})
}

func (m *Manager) RemoteFrameWithOptions(ctx context.Context, documentID string, opts CaptureOptions) (RemoteViewport, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tab, err := m.remoteTab(ctx, documentID)
	if err != nil {
		return RemoteViewport{}, err
	}
	route, err := m.resolveTabRoute(tab.ID)
	if err != nil || route.backend == nil {
		return RemoteViewport{}, errRemotePage
	}
	var (
		data       []byte
		format     string
		cssW, cssH float64
	)
	if v2, ok := route.backend.(remoteSurfaceV2); ok {
		data, format, cssW, cssH, err = v2.CapturePageOptions(ctx, tab.ID, opts)
	} else if surface, ok := route.backend.(remoteSurface); ok {
		format = "jpeg"
		data, err = surface.CapturePage(ctx, tab.ID)
	} else {
		return RemoteViewport{}, errRemotePage
	}
	if err != nil || ctx.Err() != nil {
		return RemoteViewport{}, errRemotePage
	}
	frame, err := boundedFrameFormat(data, format)
	if err != nil || !m.remoteCurrent(ctx, documentID, tab) {
		return RemoteViewport{}, errRemotePage
	}
	frame.TabID, frame.Epoch = tab.ID, tab.Epoch
	frame.CanBack, frame.CanForward = tab.CanGoBack, tab.CanGoForward
	if cssW >= 1 && cssH >= 1 {
		frame.CSSWidth, frame.CSSHeight = int(math.Round(cssW)), int(math.Round(cssH))
	} else {
		frame.CSSWidth, frame.CSSHeight = frame.Width, frame.Height
	}
	return frame, nil
}

func boundedFrame(data []byte) (RemoteViewport, error) {
	return boundedFrameFormat(data, "jpeg")
}

func boundedFrameFormat(data []byte, format string) (RemoteViewport, error) {
	const limit = 650 << 10
	if format == "" {
		format = "jpeg"
	}
	var cfg image.Config
	var err error
	switch format {
	case "webp":
		cfg, err = webp.DecodeConfig(bytes.NewReader(data))
	case "jpeg":
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(data))
	default:
		return RemoteViewport{}, errRemotePage
	}
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 32<<20 {
		return RemoteViewport{}, errRemotePage
	}
	if len(data) <= limit {
		f := RemoteViewport{Data: data, Format: format, Width: cfg.Width, Height: cfg.Height}
		if format == "jpeg" {
			f.JPEG = data
		}
		return f, nil
	}
	var src image.Image
	if format == "webp" {
		src, err = webp.Decode(bytes.NewReader(data))
	} else {
		src, err = jpeg.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return RemoteViewport{}, errRemotePage
	}
	for edge := min(1800, max(cfg.Width, cfg.Height)); edge >= 450; edge = edge * 3 / 4 {
		scale := float64(edge) / float64(max(cfg.Width, cfg.Height))
		w, h := max(1, int(float64(cfg.Width)*scale)), max(1, int(float64(cfg.Height)*scale))
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 75}) == nil && buf.Len() <= limit {
			out := buf.Bytes()
			return RemoteViewport{JPEG: out, Data: out, Format: "jpeg", Width: w, Height: h}, nil
		}
	}
	return RemoteViewport{}, errRemotePage
}

// RemoteInput accepts only viewport-relative gestures and local history
// commands. expected is the desktop's binding for the frame being viewed.
func (m *Manager) RemoteInput(ctx context.Context, documentID string, expected TabState, action string, x, y, dx, dy float64) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	current := func() bool { return m.remoteCurrent(ctx, documentID, expected) }
	if !current() {
		return errRemotePage
	}
	var err error
	switch action {
	case "back":
		err = m.GoBack(ctx, expected.ID)
	case "forward":
		err = m.GoForward(ctx, expected.ID)
	case "reload":
		err = m.Reload(ctx, expected.ID, false)
	case "click", "scroll":
		route, rErr := m.resolveTabRoute(expected.ID)
		if rErr != nil || route.backend == nil {
			return errRemotePage
		}
		surface, ok := route.backend.(remoteSurface)
		if !ok || !(x >= 0 && x <= 1 && y >= 0 && y <= 1 && math.Abs(dx) <= 4096 && math.Abs(dy) <= 4096) {
			return errRemotePage
		}
		err = surface.PagePointer(ctx, expected.ID, action, x, y, dx, dy, current)
	default:
		return errRemotePage
	}
	if err != nil {
		return errRemotePage
	}
	return nil
}

// RemoteViewportSet applies or clears CDP viewport emulation on the active tab.
func (m *Manager) RemoteViewportSet(ctx context.Context, documentID string, expected TabState, ov RemoteViewportOverride) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if !m.remoteCurrent(ctx, documentID, expected) {
		return errRemotePage
	}
	route, err := m.resolveTabRoute(expected.ID)
	if err != nil || route.backend == nil {
		return errRemotePage
	}
	v2, ok := route.backend.(remoteSurfaceV2)
	if !ok {
		return errRemotePage
	}
	return v2.SetRemoteViewport(ctx, expected.ID, ov)
}

// RemoteViewportClear restores the desktop's fill viewport for tabID on peer
// disconnect or tab switch.
func (m *Manager) RemoteViewportClear(ctx context.Context, tabID string) error {
	if m == nil || tabID == "" {
		return nil
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil || route.backend == nil {
		return nil
	}
	v2, ok := route.backend.(remoteSurfaceV2)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return v2.SetRemoteViewport(ctx, tabID, RemoteViewportOverride{Reset: true})
}

// RemoteKeyInput dispatches bounded printable text or an allowlisted key to
// the active tab bound to expected.
func (m *Manager) RemoteKeyInput(ctx context.Context, documentID string, expected TabState, text, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	current := func() bool { return m.remoteCurrent(ctx, documentID, expected) }
	if !current() {
		return errRemotePage
	}
	if text == "" && key == "" {
		return errRemotePage
	}
	if text != "" {
		if len(text) > 512 || !utf8.ValidString(text) || strings.ContainsFunc(text, unicode.IsControl) {
			return errRemotePage
		}
	}
	if key != "" && !allowedRemoteKeys[key] {
		return errRemotePage
	}
	route, err := m.resolveTabRoute(expected.ID)
	if err != nil || route.backend == nil {
		return errRemotePage
	}
	v2, ok := route.backend.(remoteSurfaceV2)
	if !ok {
		return errRemotePage
	}
	return v2.PageKeyboard(ctx, expected.ID, text, key, current)
}
