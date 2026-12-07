package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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
	// Efforts lists the reasoning efforts the provider accepts for this
	// model, such as low, medium, high, xhigh and max. Empty means the
	// model has no selectable effort.
	Efforts []string `json:"efforts,omitempty"`
	// imagesAPI marks an OpenRouter model served only by POST /images.
	imagesAPI bool
}

var executables = map[string]string{"codex": "codex", "claude": "claude", "antigravity": "agy"}

// acpEffort matches the effort suffix of an agy model ID.
var acpEffort = regexp.MustCompile(`^(minimal|low|medium|high|xhigh|max)$`)

// effortLevels are the reasoning efforts Edzet can pass to a provider.
var effortLevels = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

// ValidEffort reports whether effort is empty or a known effort level.
func ValidEffort(effort string) bool { return effort == "" || slices.Contains(effortLevels, effort) }

// knownEfforts keeps the provider's efforts that Edzet can pass, in order.
func knownEfforts(values []string) []string {
	var efforts []string
	for _, level := range effortLevels {
		if slices.Contains(values, level) {
			efforts = append(efforts, level)
		}
	}
	return efforts
}

// claudeEfforts are the --effort levels of Claude Code 2.1.
var claudeEfforts = []string{"low", "medium", "high", "xhigh", "max"}

var safeModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}(\[1m\])?$`)

func executable(id string) (string, error) {
	name, ok := executables[id]
	if !ok {
		return "", errors.New("unknown AI CLI")
	}
	names := []string{name}
	if id == "antigravity" {
		names = append(names, "antigravity-acp")
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	home, _ := os.UserHomeDir()
	for _, name := range names {
		for _, dir := range []string{filepath.Join(home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin"} {
			if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
				return path, nil
			}
		}
	}
	return "", exec.ErrNotFound
}

func ListHarnesses() []Harness {
	list := []Harness{{ID: "codex", Label: "Codex"}, {ID: "claude", Label: "Claude Code"}, {ID: "antigravity", Label: "Antigravity"}}
	for i := range list {
		path, err := executable(list[i].ID)
		list[i].Available = err == nil
		list[i].Image = err == nil && list[i].ID == "antigravity"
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

func listModels(ctx context.Context, id, dir string) []Model {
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
				Levels     []struct {
					Effort string `json:"effort"`
				} `json:"supported_reasoning_levels"`
			}
		}
		if json.NewDecoder(io.LimitReader(file, 4<<20)).Decode(&catalog) != nil {
			return result
		}
		for _, m := range catalog.Models {
			if m.Visibility == "list" && safeModel.MatchString(m.Slug) {
				levels := make([]string, 0, len(m.Levels))
				for _, level := range m.Levels {
					levels = append(levels, level.Effort)
				}
				result = append(result, Model{ID: m.Slug, Label: bounded(m.Label, 100), Efforts: knownEfforts(levels)})
			}
		}
	case "claude":
		// Claude Code 2.1 aliases for the latest model of each family.
		// Haiku takes no effort level.
		result = append(result, Model{ID: "fable", Label: "Fable", Efforts: claudeEfforts},
			Model{ID: "opus", Label: "Opus", Efforts: claudeEfforts},
			Model{ID: "sonnet", Label: "Sonnet", Efforts: claudeEfforts}, Model{ID: "haiku", Label: "Haiku"})
	case "antigravity":
		result = append(result, antigravityModels(ctx, path, dir)...)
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

// Discovery uses the existing Edzet sign-in. Only an explicitly started
// writing turn can ask the ACP agent to start the native sign-in flow.
func antigravityModels(ctx context.Context, path, dir string) []Model {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	client, err := startACP(ctx, path, dir, nil, false)
	if err != nil {
		return nil
	}
	defer client.close(false)
	if _, err := client.initialize(ctx); err != nil {
		return nil
	}
	session, err := client.setup(ctx, "", []acpMCPServer{}, false)
	if err != nil {
		return nil
	}
	return acpModels(session)
}

// acpModels lists agy's models. availableModels carries one ID per model and
// effort level, such as gemini-4-neon-high, while the model config option
// lists base IDs that equal one of those at the default effort. A base ID is
// listed only when no effort variant of it is.
func acpModels(session acpSession) []Model {
	var models []Model
	seen := map[string]bool{}
	add := func(id, name string) {
		if safeModel.MatchString(id) && !seen[id] {
			seen[id] = true
			models = append(models, Model{ID: id, Label: bounded(name, 100)})
		}
	}
	variant := func(base string) bool {
		for _, model := range session.Models.Available {
			if rest, ok := strings.CutPrefix(model.ID, base+"-"); ok && acpEffort.MatchString(rest) {
				return true
			}
		}
		return false
	}
	for _, option := range session.Options {
		if option.Category != "model" || option.Type != "select" {
			continue
		}
		for _, value := range option.Values {
			if !variant(value.Value) {
				add(value.Value, value.Name)
			}
			for _, nested := range value.Options {
				if !variant(nested.Value) {
					add(nested.Value, nested.Name)
				}
			}
		}
	}
	for _, model := range session.Models.Available {
		add(model.ID, model.Name)
	}
	return models
}
