package ai

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func writeMCPConfig(path, urlKey string, access Access, claude bool) error {
	server := map[string]any{urlKey: access.URL, "headers": map[string]string{"Authorization": "Bearer " + access.Token}}
	if claude {
		server["type"] = "http"
	}
	data, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"edzet": server}})
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func claudeCommand(dir string, access Access, session string, models []string) ([]string, error) {
	path := filepath.Join(dir, "mcp.json")
	if err := writeMCPConfig(path, "url", access, true); err != nil {
		return nil, err
	}
	// Claude Code keeps the user's settings, tools, MCP servers, plugins and
	// skills, runs them without asking and gets Edzet's server alongside.
	args := []string{"--print", "--verbose", "--output-format", "stream-json", "--include-partial-messages",
		"--mcp-config", path, "--dangerously-skip-permissions"}
	args = append(args, models...)
	if session != "" {
		args = append(args, "--resume", session)
	}
	return args, nil
}

// claudeEffort passes a reasoning effort as Claude Code's --effort flag,
// which has no minimal level.
func claudeEffort(effort string) []string {
	switch effort {
	case "":
		return nil
	case "minimal":
		effort = "low"
	}
	return []string{"--effort", effort}
}
