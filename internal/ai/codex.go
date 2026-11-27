package ai

import "fmt"

func codexCommand(access Access, session string, models []string) []string {
	args := []string{"--no-daemon", "--ask-for-approval", "never", "exec"}
	if session != "" {
		args = append(args, "resume")
	}
	args = append(args, "--json", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules",
		"--disable", "shell_tool", "--disable", "hooks", "--disable", "enable_mcp_apps",
		"-c", `sandbox_mode="read-only"`, "-c", `web_search="disabled"`,
		"-c", fmt.Sprintf(`mcp_servers.dives={url=%q,bearer_token_env_var="DIVES_MCP_TOKEN",default_tools_approval_mode="approve"}`, access.URL))
	args = append(args, models...)
	if session != "" {
		args = append(args, session)
	}
	return append(args, "-")
}
