package desktop

import (
	"context"
	"encoding/json"
	"sync"

	"edzet/internal/model"
	"edzet/internal/plugins"
)

// PluginService exposes the plugin registry to the desktop webview.
type PluginService struct {
	core
	plugins    *plugins.Manager
	guard      *plugins.CrashGuard
	pickFolder func() (string, error)

	safeMu     sync.Mutex
	safeReason string
}

// NewPluginService takes the crash guard of this boot, which may be nil, and
// why the boot started in Safe Mode, if it did.
func NewPluginService(gate *CoreGate, manager *plugins.Manager, guard *plugins.CrashGuard, safeModeReason string, pickFolder func() (string, error)) *PluginService {
	return &PluginService{core: core{gate}, plugins: manager, guard: guard, safeReason: safeModeReason, pickFolder: pickFolder}
}

// Why Safe Mode is on.
const (
	SafeModeRequested  = "requested"
	SafeModeCrashGuard = "crash_guard"
	SafeModeUser       = "user"
)

// SafeModeStatus tells the webview whether third-party plugins are paused.
type SafeModeStatus struct {
	Active bool `json:"active"`
	// Reason is "requested" for --safe-mode or a one-shot request,
	// "crash_guard" after two boots that never became healthy, and "user"
	// when it was turned on in this session.
	Reason string `json:"reason"`
}

func (s *PluginService) safeModeStatus() SafeModeStatus {
	s.safeMu.Lock()
	defer s.safeMu.Unlock()
	if !s.plugins.SafeMode() {
		return SafeModeStatus{}
	}
	return SafeModeStatus{Active: true, Reason: s.safeReason}
}

// GetSafeMode reports whether Safe Mode is on and why.
func (s *PluginService) GetSafeMode(ctx context.Context) (SafeModeStatus, error) {
	if err := s.check(ctx); err != nil {
		return SafeModeStatus{}, err
	}
	return s.safeModeStatus(), nil
}

// SetSafeMode pauses or resumes third-party plugins at once, without a restart.
func (s *PluginService) SetSafeMode(ctx context.Context, on bool) (SafeModeStatus, error) {
	if err := s.check(ctx); err != nil {
		return SafeModeStatus{}, err
	}
	s.safeMu.Lock()
	if on && !s.plugins.SafeMode() {
		s.safeReason = SafeModeUser
	}
	s.safeMu.Unlock()
	s.plugins.SetSafeMode(on)
	return s.safeModeStatus(), nil
}

// MarkBootHealthy resets the startup crash guard. The webview calls it once
// its plugins have loaded and it has stayed up for a moment.
func (s *PluginService) MarkBootHealthy(ctx context.Context) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if s.guard == nil {
		return nil
	}
	if err := s.guard.MarkHealthy(); err != nil {
		return &model.Error{Code: model.ErrUnavailable, Message: "startup guard could not be saved"}
	}
	return nil
}

// IssuePluginSession returns the session token of a plugin instance that is
// about to activate. The token goes to PluginHostService with every call the
// instance makes, and Go takes the plugin's identity from it alone.
func (s *PluginService) IssuePluginSession(ctx context.Context, id string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	session, err := s.plugins.IssueSession(id)
	if err != nil {
		return "", err
	}
	return session.Token, nil
}

// RevokePluginSession ends the session of an instance that was unloaded.
func (s *PluginService) RevokePluginSession(ctx context.Context, token string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	s.plugins.Sessions().RevokeToken(token)
	return nil
}

func (s *PluginService) ListPlugins(ctx context.Context) ([]plugins.Plugin, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.plugins.List()
}

func (s *PluginService) InstallPluginFromGitHub(ctx context.Context, repo, ref string) (plugins.Plugin, error) {
	if err := s.check(ctx); err != nil {
		return plugins.Plugin{}, err
	}
	return s.plugins.InstallFromGitHub(ctx, repo, ref)
}

// AddLocalPlugin links a folder without copying it. An empty path opens the
// native folder picker, and a cancelled picker returns nil.
func (s *PluginService) AddLocalPlugin(ctx context.Context, path string) (*plugins.Plugin, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	if path == "" {
		if s.pickFolder == nil {
			return nil, &model.Error{Code: model.ErrUnavailable, Message: "folder picker is unavailable"}
		}
		var err error
		path, err = s.pickFolder()
		if err != nil || path == "" {
			return nil, err
		}
	}
	plugin, err := s.plugins.AddLocal(path)
	if err != nil {
		return nil, err
	}
	return &plugin, nil
}

func (s *PluginService) SetPluginEnabled(ctx context.Context, id string, enabled bool) (plugins.Plugin, error) {
	if err := s.check(ctx); err != nil {
		return plugins.Plugin{}, err
	}
	return s.plugins.SetEnabled(id, enabled)
}

func (s *PluginService) SetVaultPluginEnabled(ctx context.Context, id string, enabled *bool) (plugins.Plugin, error) {
	if err := s.check(ctx); err != nil {
		return plugins.Plugin{}, err
	}
	return s.plugins.SetVaultEnabled(id, enabled)
}

func (s *PluginService) UpdatePlugin(ctx context.Context, id string) (plugins.Plugin, error) {
	if err := s.check(ctx); err != nil {
		return plugins.Plugin{}, err
	}
	return s.plugins.Update(ctx, id)
}

func (s *PluginService) PreviewPluginUpdate(ctx context.Context, id string) (plugins.UpdatePreview, error) {
	if err := s.check(ctx); err != nil {
		return plugins.UpdatePreview{}, err
	}
	return s.plugins.PreviewUpdate(ctx, id)
}

func (s *PluginService) PinPluginRef(ctx context.Context, id, ref string) (plugins.Plugin, error) {
	if err := s.check(ctx); err != nil {
		return plugins.Plugin{}, err
	}
	return s.plugins.PinRef(id, ref)
}

func (s *PluginService) RemovePlugin(ctx context.Context, id string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.plugins.Remove(id)
}

func (s *PluginService) GetPluginSettings(ctx context.Context, id string) (map[string]any, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.plugins.GetSettings(id)
}

func (s *PluginService) SetPluginSettings(ctx context.Context, id string, settings map[string]any) (map[string]any, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.plugins.SetSettings(id, settings)
}

func (s *PluginService) GetScopedPluginSettings(ctx context.Context, id, scope string) (map[string]any, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.plugins.GetScopedSettings(id, scope)
}

func (s *PluginService) PatchPluginSettings(ctx context.Context, id string, patch map[string]any, scope string) (map[string]any, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.plugins.PatchSettings(id, patch, scope)
}

func (s *PluginService) ResetPluginSettings(ctx context.Context, id, scope string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.plugins.ResetSettings(id, scope)
}

// RevealPluginSecret returns a secret setting for the reveal button in
// Plugins Studio. Only a key that the plugin's settingsSchema declares as a
// secret can be revealed.
func (s *PluginService) RevealPluginSecret(ctx context.Context, id, key string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	plugin, err := s.plugins.Get(id)
	if err != nil {
		return "", err
	}
	for _, field := range plugin.SettingsSchema {
		if field.Key == key && field.Type == "secret" {
			value, _, err := s.plugins.Secrets().Get(id, key)
			return value, err
		}
	}
	return "", &model.Error{Code: model.ErrNotFound, Message: "this plugin has no secret setting by that name"}
}

func (s *PluginService) InspectPlugin(ctx context.Context, id string) (plugins.PluginDetail, error) {
	if err := s.check(ctx); err != nil {
		return plugins.PluginDetail{}, err
	}
	return s.plugins.Inspect(id)
}

func (s *PluginService) ReadPluginFile(ctx context.Context, id, relPath string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.plugins.ReadFile(id, relPath)
}

func (s *PluginService) WritePluginFile(ctx context.Context, id, relPath, content string) (plugins.Plugin, error) {
	if err := s.check(ctx); err != nil {
		return plugins.Plugin{}, err
	}
	return s.plugins.WriteFile(id, relPath, content)
}

func (s *PluginService) ReloadPlugin(ctx context.Context, id string) (plugins.Plugin, error) {
	if err := s.check(ctx); err != nil {
		return plugins.Plugin{}, err
	}
	if err := s.plugins.Reload(id); err != nil {
		return plugins.Plugin{}, err
	}
	if id == "" {
		return plugins.Plugin{}, nil
	}
	return s.plugins.Get(id)
}

func (s *PluginService) ListDocumentKinds(ctx context.Context) []plugins.DocumentKindSpec {
	if err := s.check(ctx); err != nil {
		return nil
	}
	return s.plugins.ListDocumentKinds()
}

// SyncPluginTools receives the tools that loaded plugins registered with
// api.ai.registerTool, so MCP clients can list and call them.
func (s *PluginService) SyncPluginTools(ctx context.Context, tools []plugins.Tool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.plugins.SyncTools(tools)
}

// ResolvePluginToolCall answers a plugins:tool_call event. resultJSON is the
// tool's JSON result and failure its error message, if it failed.
func (s *PluginService) ResolvePluginToolCall(ctx context.Context, callID, resultJSON, failure string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.plugins.ResolveToolCall(callID, resultJSON, failure)
}

// ReportPluginToolProgress is the heartbeat of a running plugins:tool_call. It
// keeps a long call alive past the inactivity timeout and reaches the MCP
// client as progress. fraction is 0 to 1, or -1 when the tool did not say.
func (s *PluginService) ReportPluginToolProgress(ctx context.Context, callID, message string, fraction float64) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.plugins.ReportToolProgress(callID, message, fraction)
}

// SyncProviders receives the AI providers that loaded plugins registered with
// api.ai.registerProvider.
func (s *PluginService) SyncProviders(ctx context.Context, providers []plugins.Provider) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.plugins.SyncProviders(providers)
}

// ResolveProviderCall answers a plugins:provider_call event. resultJSON is the
// operation's JSON result and failure its error message, if it failed.
func (s *PluginService) ResolveProviderCall(ctx context.Context, callID, resultJSON, failure string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.plugins.ResolveProviderCall(callID, resultJSON, failure)
}

// ProviderStream passes on a text or thinking delta, or a heartbeat, of a
// running provider call.
func (s *PluginService) ProviderStream(ctx context.Context, callID, kind, text string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.plugins.ProviderStream(callID, kind, text)
}

// ProviderCallTool runs an Edzet tool through the run's own grant.
func (s *PluginService) ProviderCallTool(ctx context.Context, callID, name, argsJSON string) (plugins.ProviderToolResult, error) {
	if err := s.check(ctx); err != nil {
		return plugins.ProviderToolResult{}, err
	}
	ok, text, err := s.plugins.ProviderCallTool(ctx, callID, name, json.RawMessage(argsJSON))
	return plugins.ProviderToolResult{OK: ok, Text: text}, err
}
