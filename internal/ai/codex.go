package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"edzet/internal/vault"

	"github.com/google/uuid"
)

// codexOptions isolates `codex exec`, which Edzet uses only for one-shot
// image generation. Chat and inline runs use the app-server.
func codexOptions() []string {
	args := append([]string{"--no-daemon", "exec", "--json", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules"},
		codexIsolation()...)
	return args
}

func codexImageCommand(models []string) []string {
	args := append(codexOptions(), "--ephemeral", "--enable", "image_generation")
	return append(append(args, models...), "--", "-")
}

type codexImageOutput struct {
	thread   string
	complete bool
}

func (output *codexImageOutput) consume(line []byte) {
	var event struct {
		Type     string `json:"type"`
		ThreadID string `json:"thread_id"`
	}
	if json.Unmarshal(line, &event) != nil {
		return
	}
	switch event.Type {
	case "thread.started":
		if id, err := uuid.Parse(event.ThreadID); err == nil && id.String() == event.ThreadID {
			output.thread = event.ThreadID
		}
	case "turn.completed":
		output.complete = true
	}
}

var codexPNGName = regexp.MustCompile(`^exec-[0-9a-f-]+\.png$`)

func (output codexImageOutput) png(home string) string {
	if output.thread == "" || !output.complete {
		return ""
	}
	// Codex exec 0.171 writes image_generation outputs to this per-thread
	// directory and reports the thread ID, but omits the tool item from JSONL.
	dir := filepath.Join(home, ".codex", "generated_images", output.thread)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !codexPNGName.MatchString(entry.Name()) {
			continue
		}
		file, _, err := openRegular(filepath.Join(dir, entry.Name()), vault.MaxMediaBytes)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(file, vault.MaxMediaBytes+1))
		_ = file.Close()
		if err != nil || len(data) > vault.MaxMediaBytes {
			continue
		}
		encoded, _ := openRouterImageData("data:image/png;base64," + base64.StdEncoding.EncodeToString(data))
		if encoded != "" {
			return encoded
		}
	}
	return ""
}

func (output codexImageOutput) save(ctx context.Context, req Request, emit func(Event)) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "Could not locate the Codex image output."
	}
	encoded := output.png(home)
	if encoded == "" {
		return "Codex returned no supported PNG. Check Codex sign-in and image generation availability."
	}
	return saveGeneratedImage(ctx, req, encoded, ".png", "", emit)
}
