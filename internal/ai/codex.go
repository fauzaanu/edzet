package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"fusedocs/internal/vault"

	"github.com/google/uuid"
)

func codexOptions(session string) []string {
	args := []string{"--no-daemon", "--ask-for-approval", "never", "exec"}
	if session != "" {
		args = append(args, "resume")
	}
	return append(args, "--json", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules",
		"--disable", "shell_tool", "--disable", "hooks", "--disable", "enable_mcp_apps",
		"--disable", "view_image", "-c", `sandbox_mode="read-only"`, "-c", `web_search="disabled"`)
}

func codexCommand(access Access, session string, models []string, files ...AttachedFile) []string {
	args := append(codexOptions(session), "--disable", "image_generation",
		"-c", fmt.Sprintf(`mcp_servers.fusedocs={url=%q,bearer_token_env_var="FUSEDOCS_MCP_TOKEN",default_tools_approval_mode="approve"}`, access.URL))
	for _, file := range files {
		if file.Kind == "image" {
			args = append(args, "--image", file.Path)
		}
	}
	args = append(args, models...)
	if session != "" {
		args = append(args, session)
	}
	return append(args, "--", "-")
}

func codexImageCommand(models []string) []string {
	args := append(codexOptions(""), "--ephemeral", "--enable", "image_generation")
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
