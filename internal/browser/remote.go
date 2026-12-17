package browser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"math"
	"time"

	"golang.org/x/image/draw"
)

// RemoteViewport contains only the page surface. The binding is local to
// the desktop and must never become a client-selectable browser target.
type RemoteViewport struct {
	JPEG          []byte
	Width, Height int
	TabID         string `json:"-"`
	Epoch         uint64 `json:"-"`
}

type remoteSurface interface {
	CapturePage(context.Context, string) ([]byte, error)
	PagePointer(context.Context, string, string, float64, float64, float64, float64, func() bool) error
}

var errRemotePage = errors.New("active browser page unavailable")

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
	if ctx.Err() != nil || !m.pluginEnabled || m.closed || !m.backendReady || m.viewportHidden || m.activeTabID != id ||
		tab == nil || !tab.Visible || !tab.Active || tab.DocumentID != documentID || tab.Dialog != nil {
		return TabState{}, errRemotePage
	}
	return m.copyTabLocked(tab), nil
}

func (m *Manager) remoteCurrent(ctx context.Context, documentID string, expected TabState) bool {
	tab, err := m.remoteTab(ctx, documentID)
	return err == nil && tab.ID == expected.ID && tab.Epoch == expected.Epoch
}

func (m *Manager) RemoteFrame(ctx context.Context, documentID string) (RemoteViewport, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tab, err := m.remoteTab(ctx, documentID)
	if err != nil {
		return RemoteViewport{}, err
	}
	surface, ok := m.backend.(remoteSurface)
	if !ok {
		return RemoteViewport{}, errRemotePage
	}
	data, err := surface.CapturePage(ctx, tab.ID)
	if err != nil || ctx.Err() != nil {
		return RemoteViewport{}, errRemotePage
	}
	frame, err := boundedFrame(data)
	if err != nil || !m.remoteCurrent(ctx, documentID, tab) {
		return RemoteViewport{}, errRemotePage
	}
	frame.TabID, frame.Epoch = tab.ID, tab.Epoch
	return frame, nil
}

func boundedFrame(data []byte) (RemoteViewport, error) {
	const limit = 650 << 10
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 32<<20 {
		return RemoteViewport{}, errRemotePage
	}
	if len(data) <= limit {
		return RemoteViewport{JPEG: data, Width: cfg.Width, Height: cfg.Height}, nil
	}
	src, err := jpeg.Decode(bytes.NewReader(data))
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
			return RemoteViewport{JPEG: buf.Bytes(), Width: w, Height: h}, nil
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
		surface, ok := m.backend.(remoteSurface)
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
