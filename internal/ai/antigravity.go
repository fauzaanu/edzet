package ai

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func antigravitySettings(dataDir, agents string) string {
	settings, _ := json.Marshal(map[string]any{
		"toolPermission": "request-review", "allowNonWorkspaceAccess": false,
		"permissions": map[string][]string{
			"allow": {"mcp(fusedocs/*)", "read_file(" + filepath.Join(dataDir, "brain") + ")", "read_file(" + filepath.Join(dataDir, "mcp", "fusedocs") + ")"},
			"deny":  {"read_file(" + agents + ")", "write_file(*)", "command(*)", "read_url(*)", "execute_url(*)"},
		},
	})
	return string(settings)
}

func antigravityCommand(dir, dataDir string, access Access, session string, models []string) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(filepath.Join(home, ".gemini"), dataDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, err
	}
	agents := filepath.Join(dir, ".agents")
	if err := os.Mkdir(agents, 0700); err != nil {
		return nil, err
	}
	if err := writeMCPConfig(filepath.Join(agents, "mcp_config.json"), "serverUrl", access, false); err != nil {
		return nil, err
	}
	// Plan mode blocks MCP writes even when a specific tool is allowed.
	// The permission rules still block filesystem writes and shell commands in auto mode.
	args := []string{"--print=", "--input-format", "stream-json", "--output-format", "stream-json",
		"--mode", "auto", "--sandbox", "--disable-slash-commands", "--settings", antigravitySettings(dataDir, agents),
		"--app_data_dir=" + relative, "--log-file", os.DevNull}
	args = append(args, models...)
	if session != "" {
		args = append(args, "--resume", session)
	}
	return args, nil
}
