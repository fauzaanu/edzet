package export

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"edzet/internal/presentations"
	"edzet/internal/vault"
)

func remoteSlideFixture(t *testing.T, name string) presentations.Deck {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../presentations/testdata", name+".md"))
	if err != nil {
		t.Fatal(err)
	}
	deck, err := presentations.Parse(string(data))
	if err != nil {
		t.Fatal(err)
	}
	return deck
}

func TestRemoteSlidesDesktopRenderer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		want []string
	}{
		{"deck", []string{"ދިވެހި", "<strong>review</strong>", "Agenda", "<table", "Visitors", "<svg"}},
		{"theme_v2", []string{"linear-gradient(", "Edzet Studio", "ez-icon", "<svg", "Agenda"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deck := remoteSlideFixture(t, tc.name)
			data, err := remoteSlideHTML(t.Context(), deck, nil)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Count(data, []byte(`class="ez-slide"`)) != len(deck.Slides) {
				t.Fatal("incomplete deck")
			}
			for _, want := range tc.want {
				if !bytes.Contains(data, []byte(want)) {
					t.Errorf("missing %q", want)
				}
			}
			for _, forbidden := range []string{"Welcome everyone", "<script", "href=", "src=\"http"} {
				if bytes.Contains(data, []byte(forbidden)) {
					t.Errorf("unexpected %q", forbidden)
				}
			}
		})
	}
}

func TestRemoteSlidesAssets(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets", "art.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="50"/></svg>`), 0600); err != nil {
		t.Fatal(err)
	}
	disk, err := vault.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	deck := remoteSlideFixture(t, "deck")
	deck.Settings.Size = presentations.Size4x3
	for _, src := range []string{"assets/art.svg", "assets/../assets/art.svg", "https://example.invalid/art.svg"} {
		deck.Slides[0].Elements = append(deck.Slides[0].Elements, presentations.Element{Type: "image", Src: src, Alt: "<script>bad</script>"})
	}
	data, err := remoteSlideHTML(t.Context(), deck, disk)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "data:image/svg+xml;base64,") != 1 || bytes.Contains(data, []byte("<script>")) || !bytes.Contains(data, []byte("960px 720px")) {
		t.Fatal("unsafe image or incorrect slide size")
	}
}

func TestRemoteSlidesLimits(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := remoteSlideHTML(ctx, remoteSlideFixture(t, "deck"), nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := remoteSlideHTML(t.Context(), presentations.Deck{Slides: make([]presentations.Slide, presentations.MaxSlides+1)}, nil); err == nil {
		t.Fatal("oversize deck accepted")
	}
}

func TestRemoteSlidesPooledConcurrentAndIsolation(t *testing.T) {
	deckA := remoteSlideFixture(t, "deck")
	deckB := remoteSlideFixture(t, "theme_v2")

	wantA, err := remoteSlideHTML(t.Context(), deckA, nil)
	if err != nil {
		t.Fatalf("reference render deckA: %v", err)
	}
	wantB, err := remoteSlideHTML(t.Context(), deckB, nil)
	if err != nil {
		t.Fatalf("reference render deckB: %v", err)
	}
	if bytes.Equal(wantA, wantB) {
		t.Fatal("expected distinct HTML outputs for deck and theme_v2 fixtures")
	}

	const workers = 12
	const iters = 8
	var wg sync.WaitGroup
	errCh := make(chan error, workers*iters)

	for w := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range iters {
				if (id+i)%7 == 0 {
					// Exercise cancelled context path concurrently; must not poison pool.
					cCtx, cancel := context.WithCancel(context.Background())
					cancel()
					if _, err := remoteSlideHTML(cCtx, deckA, nil); !errors.Is(err, context.Canceled) {
						errCh <- errors.New("expected context.Canceled on cancelled render")
						return
					}
					continue
				}
				if (id+i)%2 == 0 {
					got, err := remoteSlideHTML(context.Background(), deckA, nil)
					if err != nil {
						errCh <- err
						return
					}
					if !bytes.Equal(got, wantA) {
						errCh <- errors.New("pooled render output mismatch for deckA")
						return
					}
				} else {
					got, err := remoteSlideHTML(context.Background(), deckB, nil)
					if err != nil {
						errCh <- err
						return
					}
					if !bytes.Equal(got, wantB) {
						errCh <- errors.New("pooled render output mismatch for deckB")
						return
					}
				}
			}
		}(w)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}

func BenchmarkRemoteSlideHTML(b *testing.B) {
	data, err := os.ReadFile(filepath.Join("../presentations/testdata", "theme_v2.md"))
	if err != nil {
		b.Fatal(err)
	}
	deck, err := presentations.Parse(string(data))
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := remoteSlideHTML(ctx, deck, nil)
		if err != nil || len(out) == 0 {
			b.Fatalf("remoteSlideHTML failed: %v", err)
		}
	}
}

func BenchmarkRemoteSlideHTMLParallel(b *testing.B) {
	data, err := os.ReadFile(filepath.Join("../presentations/testdata", "theme_v2.md"))
	if err != nil {
		b.Fatal(err)
	}
	deck, err := presentations.Parse(string(data))
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			out, err := remoteSlideHTML(ctx, deck, nil)
			if err != nil || len(out) == 0 {
				b.Fatalf("remoteSlideHTML failed: %v", err)
			}
		}
	})
}
