package browser

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"testing"
)

type testRemoteSurface struct {
	*mockBackend
	capture func()
	inputs  int
}

func (s *testRemoteSurface) CapturePage(context.Context, string) ([]byte, error) {
	if s.capture != nil {
		s.capture()
	}
	var b bytes.Buffer
	err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 137, 89)), nil)
	return b.Bytes(), err
}

func (s *testRemoteSurface) PagePointer(_ context.Context, _, _ string, _, _, _, _ float64, current func() bool) error {
	if !current() {
		return errRemotePage
	}
	s.inputs++
	return nil
}

func TestRemotePageBinding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	surface := &testRemoteSurface{mockBackend: newMockBackend()}
	m, err := NewManager(ManagerOptions{AppDataDir: t.TempDir(), Backend: surface, ResolveFile: testBrowserFile})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	tab, err := m.OpenTab(ctx, OpenTabOptions{URL: "https://example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	doc := tab.DocumentID
	f, err := m.RemoteFrame(ctx, doc)
	if err != nil || f.Width != 137 || f.Height != 89 || f.TabID != tab.ID || f.Epoch != tab.Epoch {
		t.Fatal("invalid active frame", err)
	}
	if _, err = m.RemoteFrame(ctx, "other"); err == nil {
		t.Fatal("accepted unrelated file")
	}
	input := func(action string, x float64) error { return m.RemoteInput(ctx, doc, tab, action, x, .5, 0, 0) }
	if input("click", .5) != nil || input("click", math.NaN()) == nil || input("navigate", .5) == nil || surface.inputs != 1 {
		t.Fatal("unexpected input acceptance")
	}
	if input("reload", 0) != nil || input("scroll", .5) == nil {
		t.Fatal("accepted stale epoch")
	}
	surface.capture = func() {
		if err := m.SetViewportVisible(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = m.RemoteFrame(ctx, doc); err == nil {
		t.Fatal("returned frame after viewport hidden")
	}
	if _, err = m.RemoteFrame(ctx, doc); err == nil {
		t.Fatal("accepted hidden viewport")
	}
}

func TestRemoteFrameBound(t *testing.T) {
	t.Parallel()
	src := image.NewGray(image.Rect(0, 0, 1800, 1200))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range src.Pix {
		src.Pix[i] = byte(rng.Uint32())
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, src, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	f, err := boundedFrame(b.Bytes())
	if err != nil || len(f.JPEG) > 650<<10 || len(f.JPEG) >= b.Len() {
		t.Fatal("frame was not bounded", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(f.JPEG))
	if err != nil || cfg.Width != f.Width || cfg.Height != f.Height {
		t.Fatal("incorrect reported dimensions")
	}
}
