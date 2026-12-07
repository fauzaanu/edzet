package ai

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"edzet/internal/version"
)

// Codex chat and inline runs use `codex app-server`, the interface Codex
// documents for product integrations. Unlike `codex exec --json`, it streams
// reply and reasoning deltas, labels pre-tool narration as commentary and
// interrupts a turn cleanly.

const codexSetupTimeout = time.Minute

var errCodexTransport = errors.New("Codex app-server transport closed")

var codexConfigKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// codexIsolation turns off every Codex capability beyond Edzet's MCP tools:
// shell and unified exec, hooks, ChatGPT apps and connectors, plugins and
// their MCP servers, subagents, browser and computer use, the JS REPL, image
// viewing, web search and memories. It also fixes a read-only sandbox with no
// approval prompts. Codex enables several of these by default.
func codexIsolation() []string {
	args := []string{}
	for _, feature := range []string{"shell_tool", "unified_exec", "hooks", "apps", "enable_mcp_apps", "plugins",
		"remote_plugin", "tool_suggest", "skill_mcp_dependency_install", "multi_agent", "collaboration_modes",
		"browser_use", "computer_use", "in_app_browser", "js_repl", "view_image", "memories"} {
		args = append(args, "--disable", feature)
	}
	return append(args, "-c", `sandbox_mode="read-only"`, "-c", `approval_policy="never"`, "-c", `web_search="disabled"`)
}

// codexServerArgs adds Edzet's MCP server, with its bearer token passed by
// environment variable name, to the shared isolation.
func codexServerArgs(access Access) []string {
	args := append([]string{"app-server", "--listen", "stdio://", "--disable", "image_generation"}, codexIsolation()...)
	return append(args, "-c", fmt.Sprintf(`mcp_servers.edzet={url=%q,bearer_token_env_var="EDZET_MCP_TOKEN",default_tools_approval_mode="approve"}`, access.URL))
}

// codexBlockedItems are tool items outside Edzet's boundary. The app-server
// has them turned off; a turn that starts one anyway is stopped.
var codexBlockedItems = map[string]string{
	"commandExecution": "a shell command", "fileChange": "a file edit", "dynamicToolCall": "a client tool",
	"collabAgentToolCall": "a subagent", "subAgentActivity": "a subagent", "webSearch": "web search",
	"imageView": "image viewing", "imageGeneration": "image generation",
	"enteredReviewMode": "code review", "exitedReviewMode": "code review",
}

type codexRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *codexRPCError) Error() string { return "Codex rejected a request" }

type codexMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *codexRPCError  `json:"error,omitempty"`
}

type codexServer struct {
	cmd      *exec.Cmd
	in       io.WriteCloser
	messages chan codexMessage
	readDone chan struct{}
	stderr   *tailBuffer
	sequence int
	stream   *stream
	alive    func()

	thread, turn string
	completed    bool
	interrupted  bool
	// phases records agentMessage phases by item ID.
	phases map[string]string
	// streamed records items whose text arrived as deltas.
	streamed    map[string]bool
	lastThought string
	// violation is a fatal boundary or setup failure seen mid-turn.
	violation string
}

func startCodexServer(path, dir string, access Access, stream *stream, alive func()) (*codexServer, error) {
	cmd := exec.Command(path, codexServerArgs(access)...)
	cmd.Dir = dir
	cmd.Env = append(childEnv(), "EDZET_MCP_TOKEN="+access.Token)
	setProcessGroup(cmd)
	stderr := &tailBuffer{limit: 4 << 10}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	server := &codexServer{cmd: cmd, in: stdin, messages: make(chan codexMessage, 64), readDone: make(chan struct{}),
		stderr: stderr, stream: stream, alive: alive, phases: map[string]string{}, streamed: map[string]bool{}}
	go server.read(stdout)
	return server, nil
}

func (c *codexServer) read(stdout io.ReadCloser) {
	defer close(c.readDone)
	defer close(c.messages)
	defer stdout.Close()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 16<<10), responseLimit)
	for scanner.Scan() {
		var message codexMessage
		if json.Unmarshal(scanner.Bytes(), &message) != nil {
			continue
		}
		c.messages <- message
	}
}

func (c *codexServer) send(message codexMessage) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if _, err := c.in.Write(append(data, '\n')); err != nil {
		return errCodexTransport
	}
	return nil
}

func (c *codexServer) notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.send(codexMessage{Method: method, Params: raw})
}

func (c *codexServer) call(ctx context.Context, method string, params, result any) error {
	c.sequence++
	id := strconv.Itoa(c.sequence)
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	if err := c.send(codexMessage{ID: json.RawMessage(id), Method: method, Params: raw}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case message, ok := <-c.messages:
			if !ok {
				return errCodexTransport
			}
			c.alive()
			if message.Method != "" {
				c.handle(message)
				continue
			}
			if string(message.ID) != id {
				continue
			}
			if message.Error != nil {
				return message.Error
			}
			if result != nil {
				return json.Unmarshal(message.Result, result)
			}
			return nil
		}
	}
}

// wait handles messages until the turn completes or a boundary is crossed.
func (c *codexServer) wait(ctx context.Context) error {
	for !c.completed && c.violation == "" {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case message, ok := <-c.messages:
			if !ok {
				return errCodexTransport
			}
			c.alive()
			if message.Method != "" {
				c.handle(message)
			}
		}
	}
	return nil
}

func (c *codexServer) handle(message codexMessage) {
	if len(message.ID) != 0 {
		c.answer(message)
		return
	}
	var params struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
		ItemID   string `json:"itemId"`
		Delta    string `json:"delta"`
		Item     struct {
			Type    string   `json:"type"`
			ID      string   `json:"id"`
			Phase   string   `json:"phase"`
			Text    string   `json:"text"`
			Server  string   `json:"server"`
			Summary []string `json:"summary"`
			Content []string `json:"content"`
		} `json:"item"`
		Turn struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		WillRetry bool   `json:"willRetry"`
		Name      string `json:"name"`
		Status    string `json:"status"`
	}
	if json.Unmarshal(message.Params, &params) != nil {
		return
	}
	if params.ThreadID != "" && c.thread != "" && params.ThreadID != c.thread {
		return
	}
	switch message.Method {
	case "item/started":
		item := params.Item
		if blocked, ok := codexBlockedItems[item.Type]; ok {
			c.violation = "Codex tried to use " + blocked + ", which Edzet does not allow"
			return
		}
		switch item.Type {
		case "reasoning":
			c.stream.thinkingStarted()
		case "agentMessage":
			c.phases[item.ID] = item.Phase
			if item.Phase != "commentary" {
				// Only the latest answer message is the reply.
				c.stream.commentary()
			}
		case "mcpToolCall":
			if item.Server != "edzet" {
				c.violation = "Codex tried to use an MCP server other than Edzet"
				return
			}
			c.stream.commentary()
		}
	case "item/agentMessage/delta":
		c.streamed[params.ItemID] = true
		if c.phases[params.ItemID] == "commentary" {
			c.thought(params.ItemID, params.Delta)
		} else {
			c.stream.updateReply("", params.Delta)
		}
	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		c.streamed[params.ItemID] = true
		c.thought(params.ItemID, params.Delta)
	case "item/reasoning/summaryPartAdded":
		if c.lastThought == params.ItemID && c.stream.thinking != "" {
			c.stream.updateThinking("", "\n\n")
		}
	case "item/completed":
		item := params.Item
		switch item.Type {
		case "agentMessage":
			if item.Phase == "commentary" || c.phases[item.ID] == "commentary" {
				switch {
				case !c.streamed[item.ID]:
					c.thought(item.ID, item.Text)
				case c.phases[item.ID] != "commentary":
					// The phase arrived only on completion, after the deltas
					// streamed into the reply.
					c.stream.commentary()
				}
			} else {
				c.stream.updateReply(item.Text, "")
			}
		case "reasoning":
			if !c.streamed[item.ID] {
				parts := item.Summary
				if len(parts) == 0 {
					parts = item.Content
				}
				c.thought(item.ID, strings.Join(parts, "\n\n"))
			}
		}
	case "mcpServer/startupStatus/updated":
		if params.Name == "edzet" && params.Status == "failed" {
			c.violation = "Codex could not connect to Edzet's local tools"
		}
	case "error":
		if !params.WillRetry {
			c.stream.problem = cmp.Or(params.Error.Message, c.stream.problem)
		}
	case "turn/completed":
		if c.turn != "" && params.Turn.ID != c.turn {
			return
		}
		c.completed = true
		switch params.Turn.Status {
		case "failed":
			c.stream.failed = true
			if params.Turn.Error != nil {
				c.stream.problem = cmp.Or(params.Turn.Error.Message, c.stream.problem)
			}
		case "interrupted":
			if !c.interrupted {
				c.stream.failed = true
				c.stream.problem = cmp.Or(c.stream.problem, "Codex interrupted the turn")
			}
		}
	}
}

// thought appends reasoning or commentary, separating distinct items.
func (c *codexServer) thought(item, text string) {
	if text == "" {
		return
	}
	if c.lastThought != item && c.stream.thinking != "" {
		text = "\n\n" + text
	}
	c.lastThought = item
	c.stream.updateThinking("", text)
}

// answer declines every request for approval or input. Edzet sidebar runs
// grant nothing beyond the pre-approved Edzet MCP tools.
func (c *codexServer) answer(message codexMessage) {
	var result any
	switch message.Method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		result = map[string]string{"decision": "decline"}
	case "execCommandApproval", "applyPatchApproval":
		result = map[string]string{"decision": "denied"}
	case "item/permissions/requestApproval":
		result = map[string]any{"permissions": map[string]any{}}
	case "mcpServer/elicitation/request":
		result = map[string]string{"action": "decline"}
	case "item/tool/requestUserInput":
		result = map[string]any{"answers": map[string]any{}}
	case "item/tool/call":
		result = map[string]any{"contentItems": []any{}, "success": false}
	}
	reply := codexMessage{ID: message.ID}
	if result == nil {
		reply.Error = &codexRPCError{Code: -32601, Message: "Method not supported"}
	} else {
		reply.Result, _ = json.Marshal(result)
	}
	_ = c.send(reply)
}

// isolation builds per-thread overrides that turn off every MCP server other
// than Edzet's and every feature the user's config.toml turned on. The
// app-server has no --ignore-user-config, so Edzet neutralizes that layer and
// verifyMCP then checks the result.
func (c *codexServer) isolation(ctx context.Context, access Access) (map[string]any, string) {
	var config struct {
		Config struct {
			MCP map[string]map[string]any `json:"mcp_servers"`
		} `json:"config"`
		Layers []struct {
			Name struct {
				Type string `json:"type"`
			} `json:"name"`
			Config struct {
				Features map[string]any `json:"features"`
			} `json:"config"`
		} `json:"layers"`
	}
	if err := c.call(ctx, "config/read", map[string]any{"includeLayers": true}, &config); err != nil {
		return nil, "Codex could not report its configuration. Check its installation."
	}
	overrides := map[string]any{}
	for name, server := range config.Config.MCP {
		if name == "edzet" {
			if server["url"] != access.URL || server["command"] != nil {
				return nil, "Codex config.toml defines its own edzet MCP server. Rename it to use Codex in Edzet."
			}
			continue
		}
		if !codexConfigKey.MatchString(name) {
			return nil, "Codex has an MCP server whose name Edzet cannot turn off for this run"
		}
		// Dotted keys merge into the server's entry. A nested table would
		// replace the whole mcp_servers table, Edzet's server included.
		overrides["mcp_servers."+name+".enabled"] = false
	}
	if _, ok := config.Config.MCP["edzet"]; !ok {
		return nil, "Codex did not load Edzet's local tools"
	}
	for _, layer := range config.Layers {
		if layer.Name.Type != "user" {
			continue
		}
		for name, enabled := range layer.Config.Features {
			if enabled == true && codexConfigKey.MatchString(name) {
				overrides["features."+name] = false
			}
		}
	}
	return overrides, ""
}

// verifyMCP confirms the thread connects to Edzet's server and no other.
func (c *codexServer) verifyMCP(ctx context.Context) string {
	var status struct {
		Data []struct {
			Name    string `json:"name"`
			Runtime string `json:"runtimeStatus"`
		} `json:"data"`
		Next string `json:"nextCursor"`
	}
	params := map[string]any{"threadId": c.thread}
	found := false
	for pages := 0; pages < 20; pages++ {
		if err := c.call(ctx, "mcpServerStatus/list", params, &status); err != nil {
			return "Codex could not report its MCP servers"
		}
		for _, server := range status.Data {
			if server.Name != "edzet" {
				if server.Runtime != "disabled" {
					return "Codex enabled an MCP server other than Edzet, so Edzet stopped the run"
				}
				continue
			}
			found = true
			switch server.Runtime {
			case "failed", "authenticationRequired", "cancelled", "disabled":
				return "Codex could not connect to Edzet's local tools"
			}
		}
		if status.Next == "" {
			break
		}
		params["cursor"], status.Next, status.Data = status.Next, "", nil
	}
	if !found {
		return "Codex did not load Edzet's local tools"
	}
	return c.violation
}

// close interrupts an active turn, then ends the app-server process.
func (c *codexServer) close() {
	if c.turn != "" && !c.completed {
		c.interrupted = true
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if c.call(ctx, "turn/interrupt", map[string]string{"threadId": c.thread, "turnId": c.turn}, nil) == nil {
			_ = c.wait(ctx)
		}
		cancel()
	}
	_ = c.in.Close()
	wait := make(chan struct{})
	go func() {
		<-c.readDone
		_ = c.cmd.Wait()
		close(wait)
	}()
	// Drain output so the reader can finish.
	go func() {
		for range c.messages {
		}
	}()
	pid := c.cmd.Process.Pid
	select {
	case <-wait:
		return
	case <-time.After(time.Second):
		_ = signalProcessGroup(pid, false)
	}
	select {
	case <-wait:
	case <-time.After(2 * time.Second):
		_ = signalProcessGroup(pid, true)
		<-wait
	}
}

func (c *codexServer) setupFailure(err error, resume bool) string {
	var rpcErr *codexRPCError
	switch {
	case errors.As(err, &rpcErr):
		failure := "Codex could not start the turn"
		if resume {
			failure = "Could not resume the Codex session. Start a new chat to continue"
		}
		if message := c.stream.cleanText(rpcErr.Message); message != "" {
			failure += ": " + message
		}
		return failure
	case errors.Is(err, context.DeadlineExceeded):
		return "Codex did not finish starting. Check its installation and sign-in."
	default:
		return cliFailure("Codex", c.stderr, c.stream.redact)
	}
}

// codexInputs sends attached images natively. Documents stay behind
// edzet_read_attachment.
func codexInputs(input string, files []AttachedFile) []map[string]string {
	inputs := []map[string]string{{"type": "text", "text": input}}
	for _, file := range files {
		if file.Kind == "image" {
			inputs = append(inputs, map[string]string{"type": "localImage", "path": file.Path})
		}
	}
	return inputs
}

func executeCodex(ctx context.Context, path, dir string, access Access, req Request, input string, emit func(Event)) string {
	stream := newStream("codex", access.Token, emit)
	server, err := startCodexServer(path, dir, access, stream, req.alive)
	if err != nil {
		return "Could not start Codex"
	}
	defer server.close()
	emit(Event{Kind: "status", Status: "running"})

	setupCtx, cancel := context.WithTimeout(ctx, codexSetupTimeout)
	defer cancel()
	err = server.call(setupCtx, "initialize", map[string]any{
		"clientInfo": map[string]string{"name": "edzet", "title": "Edzet", "version": version.Version},
	}, nil)
	if err == nil {
		err = server.notify("initialized", struct{}{})
	}
	if err != nil {
		if ctx.Err() != nil {
			return ""
		}
		return server.setupFailure(err, false)
	}
	overrides, problem := server.isolation(setupCtx, access)
	if problem != "" {
		return problem
	}
	params := map[string]any{"cwd": dir, "approvalPolicy": "never", "sandbox": "read-only", "config": overrides}
	method := "thread/start"
	if req.SessionID != "" {
		method = "thread/resume"
		params["threadId"] = req.SessionID
		params["excludeTurns"] = true
	}
	var thread struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := server.call(setupCtx, method, params, &thread); err != nil {
		if ctx.Err() != nil {
			return ""
		}
		return server.setupFailure(err, req.SessionID != "")
	}
	if !safeSession.MatchString(thread.Thread.ID) || stream.redact(thread.Thread.ID) != thread.Thread.ID {
		return "Codex returned an invalid session"
	}
	server.thread = thread.Thread.ID
	stream.setSession(thread.Thread.ID)
	if problem := server.verifyMCP(setupCtx); problem != "" {
		if ctx.Err() != nil {
			return ""
		}
		return problem
	}

	// Reasoning summaries feed the live Thinking activity.
	turn := map[string]any{"threadId": server.thread, "input": codexInputs(input, req.attachmentFiles), "summary": "auto"}
	if req.Model != "" && req.Model != "Default" {
		turn["model"] = req.Model
	}
	if req.Effort != "" {
		turn["effort"] = req.Effort
	}
	var started struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if err := server.call(setupCtx, "turn/start", turn, &started); err != nil {
		if ctx.Err() != nil {
			return ""
		}
		return server.setupFailure(err, false)
	}
	server.turn = started.Turn.ID
	cancel()

	err = server.wait(ctx)
	if ctx.Err() != nil {
		return ""
	}
	if server.violation != "" {
		return server.violation
	}
	if err != nil || stream.failed || strings.TrimSpace(stream.reply) == "" {
		if failure := stream.failure("Codex"); failure != "" {
			return failure
		}
		return cliFailure("Codex", server.stderr, stream.redact)
	}
	stream.flush()
	return ""
}
