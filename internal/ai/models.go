package ai

import (
	"bufio"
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
	"sync"
	"time"

	"edzet/internal/version"
)

type Harness struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
	Image     bool   `json:"image,omitempty"`
	// Source is "builtin" or "plugin".
	Source      string `json:"source,omitempty"`
	PluginID    string `json:"pluginId,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	IconSVG     string `json:"iconSvg,omitempty"`
	Monochrome  bool   `json:"monochrome,omitempty"`
	SettingsTab string `json:"settingsTab,omitempty"`
	// Status is what a plugin provider says about its setup.
	Status string `json:"status,omitempty"`
	// History reports that the provider keeps no session, so chat sends it the
	// earlier messages.
	History bool `json:"history,omitempty"`
}

type Model struct {
	ID                  string `json:"id"`
	Label               string `json:"label"`
	Image               bool   `json:"image,omitempty"`
	ImageOnly           bool   `json:"imageOnly,omitempty"`
	SupportsImageOutput bool   `json:"supportsImageOutput,omitempty"`
	ImageEdit           bool   `json:"imageEdit,omitempty"`
	SupportsImageConfig bool   `json:"supportsImageConfig,omitempty"`
	// Efforts lists the reasoning efforts the provider accepts for this
	// model, such as low, medium, high, xhigh and max. Empty means the
	// model has no selectable effort.
	Efforts []string `json:"efforts,omitempty"`
}

var executables = map[string]string{"codex": "codex", "claude": "claude", "antigravity": "agy", "grok": "grok"}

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
	dirs := []string{filepath.Join(home, ".local", "bin")}
	if id == "grok" {
		dirs = append(dirs, filepath.Join(home, ".grok", "bin"))
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	for _, name := range names {
		for _, dir := range dirs {
			if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
				return path, nil
			}
		}
	}
	return "", exec.ErrNotFound
}

type binStamp struct {
	path    string
	size    int64
	modTime time.Time
}

func statBinary(path string) (binStamp, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return binStamp{}, false
	}
	return binStamp{path: path, size: info.Size(), modTime: info.ModTime()}, true
}

const codexLoginTTL = 60 * time.Second

type codexLoginFlight struct {
	done chan struct{}
	ok   bool
}

var (
	codexLoginMu     sync.Mutex
	codexLoginStamp  binStamp
	codexLoginAt     time.Time
	codexLoginOK     bool
	codexLoginActive *codexLoginFlight

	claudeEffortsMu    sync.Mutex
	claudeEffortsStamp binStamp
	claudeEffortsCache []string
)

// InvalidateHarnessCache clears the cached CLI login status probes so the
// next ListHarnesses call checks fresh CLI state.
func InvalidateHarnessCache() {
	codexLoginMu.Lock()
	codexLoginAt = time.Time{}
	codexLoginActive = nil
	codexLoginMu.Unlock()
	invalidateGrokAuthCache()
}

func codexLoggedIn(path string) bool {
	stamp, hasStamp := statBinary(path)
	codexLoginMu.Lock()
	if hasStamp && stamp == codexLoginStamp && time.Since(codexLoginAt) < codexLoginTTL {
		ok := codexLoginOK
		codexLoginMu.Unlock()
		return ok
	}
	flight := codexLoginActive
	if flight != nil && hasStamp && stamp == codexLoginStamp {
		codexLoginMu.Unlock()
		<-flight.done
		return flight.ok
	}
	flight = &codexLoginFlight{done: make(chan struct{})}
	if hasStamp {
		codexLoginStamp = stamp
		codexLoginActive = flight
	}
	codexLoginMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	cmd := exec.CommandContext(ctx, path, "login", "status")
	cmd.Env = childEnv()
	cmd.Dir = os.TempDir()
	ok := cmd.Run() == nil
	cancel()

	flight.ok = ok
	codexLoginMu.Lock()
	if hasStamp && codexLoginActive == flight {
		codexLoginStamp = stamp
		codexLoginOK = ok
		codexLoginAt = time.Now()
		codexLoginActive = nil
	}
	codexLoginMu.Unlock()
	close(flight.done)
	return ok
}

func ListHarnesses() []Harness {
	return listHarnesses(context.Background(), "")
}

func listHarnesses(ctx context.Context, dir string) []Harness {
	list := []Harness{
		{ID: "codex", Label: "Codex"},
		{ID: "claude", Label: "Claude Code"},
		{ID: "antigravity", Label: "Antigravity"},
		{ID: "grok", Label: "Grok Build"},
	}
	var probes sync.WaitGroup
	for i := range list {
		path, err := executable(list[i].ID)
		if err != nil {
			continue
		}
		switch list[i].ID {
		case "codex":
			list[i].Available = true
			probes.Go(func() { list[i].Image = codexLoggedIn(path) })
		case "antigravity":
			list[i].Available = true
			list[i].Image = true
		case "grok":
			probes.Go(func() { list[i].Available = grokAvailable(ctx, path, dir) })
		default:
			list[i].Available = true
		}
	}
	probes.Wait()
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
		models, ok := codexListModels(ctx, path, dir)
		if !ok {
			models = codexCachedModels()
		}
		result = append(result, models...)
	case "claude":
		// Claude Code has no model listing command, so these are its
		// documented aliases for the latest model of each family. The effort
		// levels come from its --help. Haiku takes no effort level.
		efforts := claudeHelpEfforts(ctx, path)
		result = append(result, Model{ID: "fable", Label: "Fable", Efforts: efforts},
			Model{ID: "opus", Label: "Opus", Efforts: efforts},
			Model{ID: "sonnet", Label: "Sonnet", Efforts: efforts}, Model{ID: "haiku", Label: "Haiku"})
	case "antigravity":
		result = append(result, antigravityModels(ctx, path, dir)...)
	case "grok":
		result = append(result, grokModels(ctx, path, dir)...)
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

// claudeHelpEffort finds the documented --effort levels in `claude --help`,
// such as "--effort <level>  Effort level ... (low, medium, high, xhigh, max)".
var claudeHelpEffort = regexp.MustCompile(`--effort <level>[^(]*\(([a-z, ]+)\)`)

// claudeHelpEfforts reads the effort levels this Claude Code documents,
// falling back to the Claude Code 2.1 levels. Results are cached per binary
// (path, size, modTime) so repeated model listings skip spawning `claude --help`.
func claudeHelpEfforts(ctx context.Context, path string) []string {
	stamp, hasStamp := statBinary(path)
	if hasStamp {
		claudeEffortsMu.Lock()
		if claudeEffortsCache != nil && claudeEffortsStamp == stamp {
			efforts := slices.Clone(claudeEffortsCache)
			claudeEffortsMu.Unlock()
			return efforts
		}
		claudeEffortsMu.Unlock()
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--help")
	stopKill := configureProcess(cmd)
	defer stopKill()
	cmd.Dir, cmd.Env = os.TempDir(), childEnv()
	out, err := cmd.Output()
	if err != nil {
		return claudeEfforts
	}
	efforts := parseClaudeEfforts(out)
	if hasStamp {
		claudeEffortsMu.Lock()
		claudeEffortsStamp = stamp
		claudeEffortsCache = slices.Clone(efforts)
		claudeEffortsMu.Unlock()
	}
	return efforts
}

func parseClaudeEfforts(help []byte) []string {
	match := claudeHelpEffort.FindSubmatch(help)
	if match == nil {
		return claudeEfforts
	}
	var levels []string
	for _, level := range strings.Split(string(match[1]), ",") {
		levels = append(levels, strings.TrimSpace(level))
	}
	if efforts := knownEfforts(levels); len(efforts) > 0 {
		return efforts
	}
	return claudeEfforts
}

// codexListModels asks the Codex app-server for its picker models with the
// supported model/list request, page by page.
func codexListModels(ctx context.Context, path, dir string) ([]Model, bool) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "app-server")
	stopKill := configureProcess(cmd)
	defer stopKill()
	cmd.Dir, cmd.Env, cmd.Stderr = dir, childEnv(), io.Discard
	if cmd.Dir == "" {
		cmd.Dir = os.TempDir()
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, false
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false
	}
	if err := cmd.Start(); err != nil {
		return nil, false
	}
	stopReading := context.AfterFunc(ctx, func() { _ = stdout.Close() })
	defer stopReading()
	defer func() {
		_ = stdin.Close()
		_ = cmd.Cancel()
		_ = cmd.Wait()
		stopKill()
	}()
	return readCodexModels(stdin, stdout)
}

// codexModelPages bounds how many model/list pages discovery reads.
const codexModelPages = 5

func readCodexModels(input io.Writer, output io.Reader) ([]Model, bool) {
	scanner := bufio.NewScanner(io.LimitReader(output, 4<<20))
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	readResult := func(id int) (json.RawMessage, bool) {
		for scanner.Scan() {
			var response struct {
				ID     *int            `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  json.RawMessage `json:"error"`
			}
			if json.Unmarshal(scanner.Bytes(), &response) == nil && response.ID != nil && *response.ID == id {
				return response.Result, len(response.Error) == 0 && len(response.Result) > 0
			}
		}
		return nil, false
	}
	send := func(message map[string]any) bool {
		data, err := json.Marshal(message)
		if err != nil {
			return false
		}
		_, err = input.Write(append(data, '\n'))
		return err == nil
	}
	if !send(map[string]any{"method": "initialize", "id": 1, "params": map[string]any{
		"clientInfo": map[string]string{"name": "edzet", "title": "Edzet", "version": version.Version}}}) {
		return nil, false
	}
	if _, ok := readResult(1); !ok || !send(map[string]any{"method": "initialized"}) {
		return nil, false
	}
	var models []Model
	cursor := ""
	for page := 0; page < codexModelPages; page++ {
		params := map[string]any{"limit": 100}
		if cursor != "" {
			params["cursor"] = cursor
		}
		id := 2 + page
		if !send(map[string]any{"method": "model/list", "id": id, "params": params}) {
			return nil, false
		}
		raw, ok := readResult(id)
		var list struct {
			Data []struct {
				ID      string `json:"id"`
				Label   string `json:"displayName"`
				Hidden  bool   `json:"hidden"`
				Efforts []struct {
					Effort string `json:"reasoningEffort"`
				} `json:"supportedReasoningEfforts"`
			} `json:"data"`
			Next *string `json:"nextCursor"`
		}
		if !ok || json.Unmarshal(raw, &list) != nil {
			return nil, false
		}
		for _, m := range list.Data {
			if m.Hidden || !safeModel.MatchString(m.ID) {
				continue
			}
			levels := make([]string, 0, len(m.Efforts))
			for _, level := range m.Efforts {
				levels = append(levels, level.Effort)
			}
			models = append(models, Model{ID: m.ID, Label: bounded(m.Label, 100), Efforts: knownEfforts(levels)})
		}
		if list.Next == nil || *list.Next == "" {
			return models, true
		}
		cursor = *list.Next
	}
	return models, true
}

// codexCachedModels reads Codex's models_cache.json when the app-server
// cannot list models.
func codexCachedModels() []Model {
	home, _ := os.UserHomeDir()
	file, err := os.Open(filepath.Join(home, ".codex", "models_cache.json"))
	if err != nil {
		return nil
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
		return nil
	}
	var models []Model
	for _, m := range catalog.Models {
		if m.Visibility == "list" && safeModel.MatchString(m.Slug) {
			levels := make([]string, 0, len(m.Levels))
			for _, level := range m.Levels {
				levels = append(levels, level.Effort)
			}
			models = append(models, Model{ID: m.Slug, Label: bounded(m.Label, 100), Efforts: knownEfforts(levels)})
		}
	}
	return models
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

// acpEffortSuffix reports whether an agy model ID ends in an effort level.
func acpEffortSuffix(id string) bool {
	i := strings.LastIndex(id, "-")
	return i > 0 && acpEffort.MatchString(id[i+1:])
}

// acpModels lists agy's models. availableModels carries one ID per model and
// effort level, such as gemini-4-neon-high, while the model config option
// lists base IDs that equal one of those at the default effort. A base ID is
// listed only when no effort variant of it is. A model without effort
// variants takes the session's thought_level config option, so it lists those
// levels as its efforts.
func acpModels(session acpSession) []Model {
	var models []Model
	seen := map[string]bool{}
	var thoughtLevels []string
	for _, option := range session.Options {
		if option.Category == "thought_level" && option.Type == "select" {
			for _, value := range option.Values {
				thoughtLevels = append(thoughtLevels, value.Value)
			}
		}
	}
	thoughtLevels = knownEfforts(thoughtLevels)
	add := func(id, name string) {
		if safeModel.MatchString(id) && !seen[id] {
			seen[id] = true
			model := Model{ID: id, Label: bounded(name, 100)}
			if !acpEffortSuffix(id) {
				model.Efforts = thoughtLevels
			}
			models = append(models, model)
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
