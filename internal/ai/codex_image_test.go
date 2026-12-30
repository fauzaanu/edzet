package ai

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"edzet/internal/vault"
)

func TestCodexImageOutput(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	const thread = "01a21e23-a301-7a73-92e2-4e4ce6769d72"
	dir := filepath.Join(home, ".codex", "generated_images", thread)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "exec-9378771e-06c9-4b9f-acf4-bd29abab9274.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	var output codexImageOutput
	output.consume([]byte(`{"type":"thread.started","thread_id":"../../unattached"}`))
	output.consume([]byte(`{"type":"turn.completed"}`))
	if output.png(home) != "" {
		t.Fatal("accepted a non-UUID thread path")
	}
	output = codexImageOutput{}
	output.consume([]byte(`{"type":"thread.started","thread_id":"` + thread + `"}`))
	output.consume([]byte(`{"type":"item.completed","item":{"id":"item_1","type":"agent_message","text":"Generated one image."}}`))
	if output.png(home) != "" {
		t.Fatal("accepted an unfinished turn")
	}
	output.consume([]byte(`{"type":"turn.completed","usage":{"input_tokens":123,"cached_input_tokens":0,"output_tokens":15}}`))
	if output.png(home) == "" {
		t.Fatal("did not find the PNG produced for the reported thread")
	}
	other := filepath.Join(t.TempDir(), "other.png")
	if err := os.Rename(path, other); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if output.png(home) != "" {
		t.Fatal("read a symlink outside the generated-image directory")
	}
}

func TestLiveCodexImagine(t *testing.T) {
	t.Parallel()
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
