package desktop

import (
	"context"

	"edzet/internal/model"
	"edzet/internal/plugins"
)

// PluginService exposes the plugin registry to the desktop webview.
type PluginService struct {
	plugins    *plugins.Manager
	pickFolder func() (string, error)
}

func NewPluginService(manager *plugins.Manager, pickFolder func() (string, error)) *PluginService {
	return &PluginService{plugins: manager, pickFolder: pickFolder}
}

func (s *PluginService) ListPlugins() ([]plugins.Plugin, error) {
	return s.plugins.List()
}

func (s *PluginService) InstallPluginFromGitHub(ctx context.Context, repo, ref string) (plugins.Plugin, error) {
	return s.plugins.InstallFromGitHub(ctx, repo, ref)
}

// AddLocalPlugin links a folder without copying it. An empty path opens the
// native folder picker, and a cancelled picker returns nil.
func (s *PluginService) AddLocalPlugin(path string) (*plugins.Plugin, error) {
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

func (s *PluginService) SetPluginEnabled(id string, enabled bool) (plugins.Plugin, error) {
	return s.plugins.SetEnabled(id, enabled)
}

func (s *PluginService) SetVaultPluginEnabled(id string, enabled *bool) (plugins.Plugin, error) {
	return s.plugins.SetVaultEnabled(id, enabled)
}

func (s *PluginService) UpdatePlugin(ctx context.Context, id string) (plugins.Plugin, error) {
	return s.plugins.Update(ctx, id)
}

func (s *PluginService) PreviewPluginUpdate(ctx context.Context, id string) (plugins.UpdatePreview, error) {
	return s.plugins.PreviewUpdate(ctx, id)
}

func (s *PluginService) PinPluginRef(id, ref string) (plugins.Plugin, error) {
	return s.plugins.PinRef(id, ref)
}

func (s *PluginService) RemovePlugin(id string) error {
	return s.plugins.Remove(id)
}

func (s *PluginService) GetPluginSettings(id string) (map[string]any, error) {
	return s.plugins.GetSettings(id)
}

func (s *PluginService) SetPluginSettings(id string, settings map[string]any) (map[string]any, error) {
	return s.plugins.SetSettings(id, settings)
}

func (s *PluginService) GetScopedPluginSettings(id, scope string) (map[string]any, error) {
	return s.plugins.GetScopedSettings(id, scope)
}

func (s *PluginService) PatchPluginSettings(id string, patch map[string]any, scope string) (map[string]any, error) {
	return s.plugins.PatchSettings(id, patch, scope)
}

func (s *PluginService) ResetPluginSettings(id, scope string) error {
	return s.plugins.ResetSettings(id, scope)
}

func (s *PluginService) InspectPlugin(id string) (plugins.PluginDetail, error) {
	return s.plugins.Inspect(id)
}

func (s *PluginService) ReadPluginFile(id, relPath string) (string, error) {
	return s.plugins.ReadFile(id, relPath)
}

func (s *PluginService) WritePluginFile(id, relPath, content string) (plugins.Plugin, error) {
	return s.plugins.WriteFile(id, relPath, content)
}

func (s *PluginService) ReloadPlugin(id string) (plugins.Plugin, error) {
	if err := s.plugins.Reload(id); err != nil {
		return plugins.Plugin{}, err
	}
	if id == "" {
		return plugins.Plugin{}, nil
	}
	return s.plugins.Get(id)
}

func (s *PluginService) ListDocumentKinds() []plugins.DocumentKindSpec {
	return s.plugins.ListDocumentKinds()
}

// SyncPluginTools receives the tools that loaded plugins registered with
// api.ai.registerTool, so MCP clients can list and call them.
func (s *PluginService) SyncPluginTools(tools []plugins.Tool) error {
	return s.plugins.SyncTools(tools)
}

// ResolvePluginToolCall answers a plugins:tool_call event. resultJSON is the
// tool's JSON result and failure its error message, if it failed.
func (s *PluginService) ResolvePluginToolCall(callID, resultJSON, failure string) error {
	return s.plugins.ResolveToolCall(callID, resultJSON, failure)
}
