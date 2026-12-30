package export

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
