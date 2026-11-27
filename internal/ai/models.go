package ai

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Harness struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
	Image     bool   `json:"image,omitempty"`
}

type Model struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Image     bool   `json:"image,omitempty"`
	ImageOnly bool   `json:"imageOnly,omitempty"`
}

var executables = map[string]string{"codex": "codex", "claude": "claude", "antigravity": "agy"}
var safeModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}(\[1m\])?$`)

func executable(id string) (string, error) {
	name := executables[id]
	path, err := exec.LookPath(name)
	if err == nil {
		return path, nil
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{filepath.Join(home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin"} {
		path, err = exec.LookPath(filepath.Join(dir, name))
		if err == nil {
			return path, nil
		}
	}
	return "", err
}

func ListHarnesses() []Harness {
	list := []Harness{{ID: "codex", Label: "Codex"}, {ID: "claude", Label: "Claude Code"}, {ID: "antigravity", Label: "Antigravity"}}
	for i := range list {
		path, err := executable(list[i].ID)
		list[i].Available = err == nil
		if err == nil && list[i].ID == "codex" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			cmd := exec.CommandContext(ctx, path, "login", "status")
			cmd.Env = childEnv()
			cmd.Dir = os.TempDir()
			list[i].Image = cmd.Run() == nil
			cancel()
		}
	}
	return list
}

func ListModels(ctx context.Context, id string) []Model {
	result := []Model{{Label: "Default"}}
	path, err := executable(id)
	if err != nil {
		return result
	}
	switch id {
	case "codex":
		home, _ := os.UserHomeDir()
		file, err := os.Open(filepath.Join(home, ".codex", "models_cache.json"))
		if err != nil {
			return result
		}
		defer file.Close()
		var catalog struct {
			Models []struct {
				Slug       string `json:"slug"`
				Label      string `json:"display_name"`
				Visibility string `json:"visibility"`
			}
		}
		if json.NewDecoder(io.LimitReader(file, 4<<20)).Decode(&catalog) != nil {
			return result
		}
		for _, m := range catalog.Models {
			if m.Visibility == "list" && safeModel.MatchString(m.Slug) {
				result = append(result, Model{ID: m.Slug, Label: bounded(m.Label, 100)})
			}
		}
	case "claude":
		result = append(result, Model{ID: "sonnet", Label: "Sonnet"}, Model{ID: "opus", Label: "Opus"}, Model{ID: "haiku", Label: "Haiku"})
	case "antigravity":
		ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, path, "models")
		cmd.Env = childEnv()
		cmd.Dir = os.TempDir()
		output, err := cmd.Output()
		if err == nil && len(output) < 1<<20 {
			for _, line := range strings.Split(string(output), "\n") {
				fields := strings.Fields(line)
				if len(fields) > 0 && strings.Contains(fields[0], "-") && safeModel.MatchString(fields[0]) {
					result = append(result, Model{ID: fields[0], Label: fields[0]})
				}
			}
		}
	}
	seen := map[string]bool{}
	clean := result[:0]
	for _, m := range result {
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		if m.Label == "" {
			m.Label = m.ID
		}
		clean = append(clean, m)
	}
	return clean
}
