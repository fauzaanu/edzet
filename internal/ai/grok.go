package ai

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	grokProviderName      = "Grok Build"
	grokAuthCachedToken   = "cached_token"
	grokAuthAPIKey        = "xai.api_key"
	grokAuthInteractive   = "grok.com"
	grokDiscoverTimeout   = 15 * time.Second
	grokAuthProbeTimeout  = 4 * time.Second
	grokAuthTTL           = 60 * time.Second
	grokDisableUpdaterEnv = "GROK_DISABLE_AUTOUPDATER=1"
)

type grokAuthKey struct {
	stamp binStamp
	home  string
	dir   string
}

type grokAuthEntry struct {
	at time.Time
	ok bool
}

type grokAuthFlight struct {
	done chan struct{}
	ok   bool
}

var (
	grokAuthMu      sync.Mutex
	grokAuthCache   = map[grokAuthKey]grokAuthEntry{}
	grokAuthFlights = map[grokAuthKey]*grokAuthFlight{}
)

func invalidateGrokAuthCache() {
	grokAuthMu.Lock()
	clear(grokAuthCache)
	clear(grokAuthFlights)
	grokAuthMu.Unlock()
}

// grokProbeEnv returns childEnv with GROK_DISABLE_AUTOUPDATER=1 so background
// probes (model discovery, usage checks) never trigger Grok's auto-updater.
func grokProbeEnv() []string {
	return append(childEnv(), grokDisableUpdaterEnv)
}

// grokEffort maps Edzet's reasoning effort to what Grok Build's
// --reasoning-effort flag and ACP reasoningEffort metadata accept.
// Grok Build's lowest effort is low.
func grokEffort(effort string) string {
	switch effort {
	case "":
		return ""
	case "minimal":
		return "low"
	default:
		return effort
	}
}

// grokAgentArgs builds the command arguments for `grok agent ... stdio`.
// --always-approve keeps all native tools and MCP servers running without
// prompts, and --no-leader isolates each Edzet run from any shared background
// leader process so cancellation and teardown are clean.
func grokAgentArgs(model, effort string) []string {
	args := []string{"agent", "--always-approve", "--no-leader"}
	if model != "" && model != "Default" {
		args = append(args, "--model", model)
	}
	if e := grokEffort(effort); e != "" {
		args = append(args, "--reasoning-effort", e)
	}
	return append(args, "stdio")
}

func grokCommand(path, workspace, model, effort string) *exec.Cmd {
	cmd := exec.Command(path, grokAgentArgs(model, effort)...)
	cmd.Dir, cmd.Env, cmd.Stderr = workspace, childEnv(), io.Discard
	setProcessGroup(cmd)
	return cmd
}

func grokWorkspace(dir string) (string, error) {
	if dir == "" {
		dir = os.TempDir()
	}
	workspace, err := filepath.Abs(dir)
	if err == nil {
		workspace, err = filepath.EvalSymlinks(workspace)
	}
	return workspace, err
}

// grokNonInteractiveAuthMethod returns a non-interactive ACP auth method ID
// advertised by Grok Build's initialize response, or "" when only interactive
// sign-in (such as grok.com) is available.
func grokNonInteractiveAuthMethod(init acpInitialization) string {
	if id := strings.TrimSpace(init.Meta.DefaultAuthMethodID); id != "" && id != grokAuthInteractive {
		return id
	}
	for _, preferred := range []string{grokAuthCachedToken, grokAuthAPIKey} {
		for _, method := range init.Auth {
			if strings.TrimSpace(method.ID) == preferred {
				return preferred
			}
		}
	}
	return ""
}

// grokInitAuthenticated reports whether an ACP initialize response indicates
// Grok Build can run without triggering an interactive sign-in flow.
//
// When unauthenticated, `grok agent --no-leader stdio` advertises only the
// interactive `grok.com` auth method with `_meta.defaultAuthMethodId: null`.
// When signed in (cached session token or valid API key), it reports a
// non-interactive `defaultAuthMethodId` and/or advertises `cached_token` or
// `xai.api_key` in `authMethods`. An ACP server that advertises no authMethods
// at all requires no authentication.
func grokInitAuthenticated(init acpInitialization) bool {
	if grokNonInteractiveAuthMethod(init) != "" {
		return true
	}
	return len(init.Auth) == 0
}

// grokAvailable reports whether the installed Grok Build binary is
// authenticated and ready to run non-interactively. Results are cached for
// grokAuthTTL per (binary stamp, home, workspace) and cleared by
// InvalidateHarnessCache so ListHarnesses stays fast and Refresh re-probes.
func grokAvailable(ctx context.Context, path, dir string) bool {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return false
	}
	workspace, err := grokWorkspace(dir)
	if err != nil {
		return false
	}
	stamp, hasStamp := statBinary(path)
	home, _ := os.UserHomeDir()
	key := grokAuthKey{stamp: stamp, home: home, dir: workspace}

	grokAuthMu.Lock()
	if hasStamp {
		if entry, ok := grokAuthCache[key]; ok && time.Since(entry.at) < grokAuthTTL {
			grokAuthMu.Unlock()
			return entry.ok
		}
		if flight := grokAuthFlights[key]; flight != nil {
			grokAuthMu.Unlock()
			select {
			case <-flight.done:
				return flight.ok
			case <-ctx.Done():
				return false
			}
		}
	}
	flight := &grokAuthFlight{done: make(chan struct{})}
	if hasStamp {
		grokAuthFlights[key] = flight
	}
	grokAuthMu.Unlock()

	go func() {
		ready, _ := grokProbeACP(context.Background(), path, workspace, grokAuthProbeTimeout)
		flight.ok = ready
		if hasStamp {
			grokAuthMu.Lock()
			if grokAuthFlights[key] == flight {
				if len(grokAuthCache) >= 32 {
					clear(grokAuthCache)
				}
				grokAuthCache[key] = grokAuthEntry{at: time.Now(), ok: ready}
				delete(grokAuthFlights, key)
			}
			grokAuthMu.Unlock()
		}
		close(flight.done)
	}()

	select {
	case <-flight.done:
		return flight.ok
	case <-ctx.Done():
		return false
	}
}

// grokInitModels reads the models and per-model reasoning efforts that
// `grok agent stdio` advertises in its ACP initialize response's
// `_meta.modelState.availableModels`.
func grokInitModels(init acpInitialization) []Model {
	var models []Model
	seen := map[string]bool{}
	for _, m := range init.Meta.ModelState.AvailableModels {
		if !safeModel.MatchString(m.ID) || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		var rawEfforts []string
		for _, effort := range m.Meta.ReasoningEfforts {
			if value := cmp.Or(effort.Value, effort.ID); value != "" {
				rawEfforts = append(rawEfforts, value)
			}
		}
		label := bounded(strings.TrimSpace(m.Name), 100)
		if label == "" {
			label = m.ID
		}
		models = append(models, Model{
			ID:      m.ID,
			Label:   label,
			Efforts: knownEfforts(rawEfforts),
		})
	}
	return models
}

// parseGrokModelsOutput parses `grok models` lines such as:
//
//	* grok-4.6 (default)
//	- grok-4.5
//
// Returns nil when the CLI reports that the user is not authenticated.
func parseGrokModelsOutput(output []byte) []Model {
	if strings.Contains(strings.ToLower(string(output)), "not authenticated") {
		return nil
	}
	var models []Model
	seen := map[string]bool{}
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "* ") && !strings.HasPrefix(line, "- ") {
			continue
		}
		fields := strings.Fields(line[2:])
		if len(fields) == 0 || len(fields) > 2 {
			continue
		}
		if len(fields) == 2 && (!strings.HasPrefix(fields[1], "(") || !strings.HasSuffix(fields[1], ")")) {
			continue
		}
		id := fields[0]
		if !safeModel.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, Model{ID: id, Label: grokModelLabel(id)})
	}
	return models
}

func grokModelLabel(id string) string {
	if rest, ok := strings.CutPrefix(id, "grok-"); ok && rest != "" {
		return "Grok " + rest
	}
	return id
}

// grokModels discovers Grok Build's live models and per-model reasoning
// efforts via ACP initialize (falling back to `grok models` only when ACP
// initialize confirms the CLI is authenticated but omits modelState).
// Returns nil when Grok Build is unauthenticated or unreachable so Edzet never
// fabricates fallback models for an unusable install. Never starts an
// interactive sign-in flow or auto-updater.
func grokModels(ctx context.Context, path, dir string) []Model {
	ready, models := grokProbeACP(ctx, path, dir, grokDiscoverTimeout)
	if !ready {
		return nil
	}
	if len(models) > 0 {
		return models
	}
	return grokDiscoverCLI(ctx, path, dir)
}

func grokProbeACP(ctx context.Context, path, dir string, timeout time.Duration) (bool, []Model) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	workspace, err := grokWorkspace(dir)
	if err != nil {
		return false, nil
	}
	cmd := exec.Command(path, "agent", "--no-leader", "stdio")
	cmd.Dir, cmd.Env, cmd.Stderr = workspace, grokProbeEnv(), io.Discard
	setProcessGroup(cmd)
	client, err := startACPCommand(ctx, cmd, acpProfile{workspace: workspace}, nil, false, grokProviderName)
	if err != nil {
		return false, nil
	}
	defer client.close(false)
	init, err := client.initializeWithMeta(ctx, map[string]any{"clientType": "extension"})
	if err != nil || !grokInitAuthenticated(init) {
		return false, nil
	}
	return true, grokInitModels(init)
}

func grokDiscoverCLI(ctx context.Context, path, dir string) []Model {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "models")
	stopKill := configureProcess(cmd)
	defer stopKill()
	cmd.Dir, cmd.Env = cmp.Or(dir, os.TempDir()), grokProbeEnv()
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return nil
	}
	return parseGrokModelsOutput(out)
}

func grokCurrentEffort(session acpSession) string {
	current := strings.TrimSpace(session.Models.Current)
	if current == "" {
		return ""
	}
	for _, m := range session.Models.Available {
		if strings.TrimSpace(m.ID) == current {
			return strings.TrimSpace(m.Meta.ReasoningEffort)
		}
	}
	return ""
}

func executeGrok(ctx context.Context, path, dir string, access Access, req Request, input string, emit func(Event)) string {
	endpoint, err := url.Parse(access.URL)
	if err != nil || endpoint.Scheme != "http" || endpoint.Hostname() != "127.0.0.1" || endpoint.Port() == "" ||
		endpoint.User != nil || endpoint.Path != "/mcp" || endpoint.ForceQuery || endpoint.RawQuery != "" || endpoint.Fragment != "" || access.Token == "" {
		return "Could not configure Grok Build's local Edzet tools"
	}
	workspace, err := grokWorkspace(dir)
	if err != nil {
		return "Could not prepare Grok Build workspace"
	}
	servers := []acpMCPServer{{
		Type:    "http",
		Name:    "edzet",
		URL:     access.URL,
		Headers: []acpHeader{{Name: "Authorization", Value: "Bearer " + access.Token}},
	}}
	stream := newStream("grok", access.Token, emit)
	cmd := grokCommand(path, workspace, req.Model, req.Effort)
	client, err := startACPCommand(ctx, cmd, acpProfile{workspace: workspace}, stream, false, grokProviderName)
	if err != nil {
		return "Could not start Grok Build ACP"
	}
	client.cancelMeta = map[string]any{"cancelTrigger": "ctrl_c"}
	client.alive = req.alive
	defer func() { client.close(ctx.Err() != nil) }()
	emit(Event{Kind: "status", Status: "running"})

	initCtx, cancel := context.WithTimeout(ctx, acpSetupTimeout)
	init, err := client.initializeWithMeta(initCtx, map[string]any{"clientType": "extension"})
	cancel()
	if err != nil || !init.takesHTTPMCP() {
		return "Grok Build ACP could not initialize with HTTP MCP support. Check its installation."
	}
	if req.SessionID != "" && !init.Capabilities.LoadSession && !init.resumes() {
		return "This Grok Build installation cannot resume ACP sessions"
	}

	setup := func() (acpSession, error) {
		setupCtx, cancel := context.WithTimeout(ctx, acpSetupTimeout)
		defer cancel()
		return client.setup(setupCtx, req.SessionID, servers, init.resumes())
	}
	session, err := setup()
	var rpcErr *acpRPCError
	if errors.As(err, &rpcErr) && rpcErr.Code == acpAuthRequired {
		// If the CLI advertises a non-interactive auth method (cached_token,
		// xai.api_key, etc.), complete non-interactive auth once before
		// surfacing the sign-in error.
		if methodID := grokNonInteractiveAuthMethod(init); methodID != "" {
			authCtx, cancel := context.WithTimeout(ctx, acpSetupTimeout)
			authErr := client.call(authCtx, "authenticate", map[string]string{"methodId": methodID}, nil)
			cancel()
			if authErr == nil {
				session, err = setup()
			}
		}
	}
	if err != nil {
		if errors.As(err, &rpcErr) && rpcErr.Code == acpAuthRequired {
			return "Grok Build is not signed in. Run `grok login` in a terminal to sign in."
		}
		failure := "Could not create a Grok Build session. Check its installation and sign-in."
		if req.SessionID != "" {
			failure = "Could not load the Grok Build session. Start a new chat to continue."
		}
		return client.withReason(failure, err)
	}
	stream.setSession(session.ID)

	// Apply explicit model/effort overrides via ACP `session/set_model` (which
	// accepts `_meta.reasoningEffort` in Grok Build) when resuming a session or
	// when the session reports a different model/effort than requested.
	requestedModel := ""
	if req.Model != "" && req.Model != "Default" {
		requestedModel = req.Model
	}
	requestedEffort := grokEffort(req.Effort)
	currentModel := strings.TrimSpace(session.Models.Current)
	currentEffort := grokCurrentEffort(session)
	modelChanged := requestedModel != "" && (currentModel != requestedModel) && (req.SessionID != "" || currentModel != "")
	effortChanged := requestedEffort != "" && (currentEffort != requestedEffort) && (req.SessionID != "" || currentEffort != "")
	targetModel := cmp.Or(requestedModel, currentModel)
	if (modelChanged || effortChanged) && targetModel != "" && (len(session.Models.Available) > 0 || len(session.Options) > 0) {
		modelCtx, cancel := context.WithTimeout(ctx, acpSetupTimeout)
		params := map[string]any{"sessionId": session.ID, "modelId": targetModel}
		if requestedEffort != "" {
			params["_meta"] = map[string]any{"reasoningEffort": requestedEffort}
		}
		err := client.call(modelCtx, "session/set_model", params, nil)
		cancel()
		if err != nil {
			return client.withReason("Grok Build could not select this model", err)
		}
	} else if params := session.effortSelection(requestedEffort); params != nil {
		effortCtx, cancel := context.WithTimeout(ctx, acpSetupTimeout)
		err := client.call(effortCtx, "session/set_config_option", params, nil)
		cancel()
		if err != nil {
			return client.withReason("Grok Build could not set the thinking level", err)
		}
	}

	prompt, err := acpPrompt(input, req.attachmentFiles, init.Capabilities.Prompt.Image)
	if err != nil {
		return err.Error()
	}
	client.prompting = true
	var turn struct {
		StopReason string          `json:"stopReason"`
		Usage      json.RawMessage `json:"usage"`
	}
	err = client.call(ctx, "session/prompt", map[string]any{"sessionId": session.ID, "prompt": prompt}, &turn)
	if err != nil {
		return client.promptFailure(err)
	}
	if stream.replyEmpty() {
		return client.emptyTurn(turn.StopReason)
	}
	if failure := client.stoppedEarly(turn.StopReason); failure != "" {
		return failure
	}
	stream.flush()
	return ""
}

// readGrokUsage parses JSON output from `grok usage --json` when Grok Build's
// background service reports plan windows. When unavailable (or non-JSON), it
// leaves entry.Quota empty so readUsage reports quotaUnavailableGrok.
func readGrokUsage(output io.Reader, entry *HarnessUsage) {
	var payload struct {
		Plan    string `json:"plan"`
		Windows []struct {
			Period           string   `json:"period"`
			Window           string   `json:"window"`
			UsedPercent      *float64 `json:"usedPercent"`
			RemainingPercent *float64 `json:"remainingPercent"`
			Remaining        *float64 `json:"remainingFraction"`
			ResetAt          string   `json:"resetAt"`
			ResetsAt         int64    `json:"resetsAt"`
			Paused           bool     `json:"paused"`
		} `json:"windows"`
	}
	if json.NewDecoder(io.LimitReader(output, 128<<10)).Decode(&payload) != nil {
		return
	}
	if plan := cleanLabel(payload.Plan); plan != "" {
		entry.Plan = plan
	}
	var windows []QuotaWindow
	for _, w := range payload.Windows {
		period := cleanLabel(cmp.Or(w.Period, antigravityPeriod(w.Window)))
		if period == "" {
			continue
		}
		var left int
		switch {
		case w.RemainingPercent != nil && *w.RemainingPercent >= 0 && *w.RemainingPercent <= 100:
			left = leftPercent(*w.RemainingPercent / 100)
		case w.UsedPercent != nil && *w.UsedPercent >= 0 && *w.UsedPercent <= 100:
			left = leftPercent(1 - *w.UsedPercent/100)
		case w.Remaining != nil && *w.Remaining >= 0 && *w.Remaining <= 1:
			left = leftPercent(*w.Remaining)
		default:
			continue
		}
		resetAt := ""
		if !w.Paused {
			if at, err := time.Parse(time.RFC3339, w.ResetAt); err == nil {
				resetAt = at.UTC().Format(time.RFC3339)
			} else if w.ResetsAt > 0 {
				resetAt = unixReset(w.ResetsAt)
			}
		}
		windows = append(windows, QuotaWindow{
			Period:      period,
			LeftPercent: left,
			ResetAt:     resetAt,
			Paused:      w.Paused,
		})
	}
	if len(windows) > 0 {
		entry.Quota = append(entry.Quota, sortedWindows(windows)...)
	}
}
