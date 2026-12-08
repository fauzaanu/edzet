package ai

import (
	"context"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"edzet/internal/vault"
)

func TestLiveCodexImagine(t *testing.T) {
	if os.Getenv("EDZET_TEST_LIVE_CODEX_IMAGE") != "1" {
		t.Skip("requires the native Codex login")
	}
	dir := t.TempDir()
	disk, err := vault.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	events := make(chan Event, 128)
	runner := NewRunner(dir, nil, func(event Event) { events <- event }, nil)
	defer runner.Close()
	id, err := runner.Start(Request{Harness: "codex", Prompt: "A small green circle on a plain cream background.",
		ReadOnly: true, SaveImage: func(_ context.Context, filename, encoded string) (string, error) {
			return disk.ImportMediaBytes(filename, encoded)
		}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	for {
		select {
		case event := <-events:
			if event.Kind == "status" && event.Status != "queued" && event.Status != "running" {
				if event.Status != "done" {
					t.Fatal(event.Text)
				}
				run, err := runner.Get(id)
				if err != nil {
					t.Fatal(err)
				}
				_, path, ok := strings.Cut(run.Text, "](assets/")
				if !ok || !strings.HasSuffix(path, ".png)") {
					t.Fatalf("invalid Markdown image result: %q", run.Text)
				}
				file, _, err := disk.OpenMedia("assets/" + strings.TrimSuffix(path, ")"))
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				config, err := png.DecodeConfig(file)
				if err != nil || config.Width < 1 || config.Height < 1 {
					t.Fatalf("invalid generated PNG: %v", err)
				}
				t.Logf("Codex produced %dx%d PNG and returned %s", config.Width, config.Height, run.Text)
				return
			}
		case <-ctx.Done():
			t.Fatal("timed out waiting for the Codex image")
		}
	}
}
