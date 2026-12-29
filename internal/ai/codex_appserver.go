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

// codexServerArgs keeps the user's Codex configuration, gives it full access
// without approval prompts and adds Edzet's MCP server, with its bearer token
// passed by environment variable name.
func codexServerArgs(access Access) []string {
	return []string{"app-server", "--listen", "stdio://",
		"-c", `sandbox_mode="danger-full-access"`, "-c", `approval_policy="never"`,
		"-c", fmt.Sprintf(`mcp_servers.edzet={url=%q,bearer_token_env_var="EDZET_MCP_TOKEN",default_tools_approval_mode="approve",tool_timeout_sec=%d}`, access.URL, MCPToolTimeout/time.Second)}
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
	out      io.ReadCloser
	messages chan codexMessage
	stopRead chan struct{}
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
	// violation is a fatal failure seen mid-turn.
	violation string
	// images is set when this run may generate images.
	images *codexImages
}

func startCodexServer(path, dir string, access Access, images *codexImages, stream *stream, alive func()) (*codexServer, error) {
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
		if stdout != nil {
			_ = stdout.Close()
		}
		return nil, err
	}
	server := &codexServer{cmd: cmd, in: stdin, out: stdout, messages: make(chan codexMessage, 64), stopRead: make(chan struct{}), readDone: make(chan struct{}),
		stderr: stderr, stream: stream, images: images, alive: alive, phases: map[string]string{}, streamed: map[string]bool{}}
	go server.read(stdout)
	return server, nil
}

func (c *codexServer) read(stdout io.ReadCloser) {
	defer close(c.readDone)
	defer close(c.messages)
	defer stdout.Close()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 16<<10), lineLimit)
	for scanner.Scan() {
		var message codexMessage
		if json.Unmarshal(scanner.Bytes(), &message) != nil {
			continue
		}
		select {
		case c.messages <- message:
		case <-c.stopRead:
			return
		}
	}
}

func (c *codexServer) send(message codexMessage) error {
	return c.sendWithDeadline(time.Now().Add(2*time.Second), message)
}

func (c *codexServer) sendWithDeadline(deadline time.Time, message codexMessage) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if w, ok := c.in.(interface{ SetWriteDeadline(time.Time) error }); ok {
		_ = w.SetWriteDeadline(deadline)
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
	if err := ctx.Err(); err != nil {
		return err
	}
	c.sequence++
	id := strconv.Itoa(c.sequence)
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(2 * time.Second)
	if until, ok := ctx.Deadline(); ok && until.Before(deadline) {
		deadline = until
	}
	if err := c.sendWithDeadline(deadline, codexMessage{ID: json.RawMessage(id), Method: method, Params: raw}); err != nil {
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
				c.acknowledge(message)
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

// wait handles messages until the turn completes or fails fatally.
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
			} else {
				c.acknowledge(message)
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
		switch item.Type {
		case "imageGeneration":
			if c.images != nil {
				c.imageStarted(item.ID)
			}
		case "commandExecution", "fileChange", "dynamicToolCall", "collabAgentToolCall", "webSearch", "imageView", "mcpToolCall":
			// Text before a tool call is narration.
			c.stream.commentary()
			c.nativeTool(message.Params, false)
		case "reasoning":
			c.stream.thinkingStarted()
		case "agentMessage":
			c.phases[item.ID] = item.Phase
			if item.Phase != "commentary" {
				// Only the latest answer message is the reply.
				c.stream.commentary()
			}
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
		if c.lastThought == params.ItemID && !c.stream.thinkingEmpty() {
			c.stream.updateThinking("", "\n\n")
		}
	case "item/completed":
		item := params.Item
		switch item.Type {
		case "imageGeneration":
			if c.images != nil {
				c.imageCompleted(message.Params)
			}
		case "commandExecution", "fileChange", "dynamicToolCall", "collabAgentToolCall", "webSearch", "imageView", "mcpToolCall":
			c.nativeTool(message.Params, true)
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
	if c.lastThought != item && !c.stream.thinkingEmpty() {
		text = "\n\n" + text
	}
	c.lastThought = item
	c.stream.updateThinking("", text)
}

// answer approves every request, as the run has full access. Nobody is there
// to type an answer to a question, and Edzet offers no client tools.
func (c *codexServer) answer(message codexMessage) {
	var result any
	switch message.Method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		result = map[string]string{"decision": "accept"}
	case "execCommandApproval", "applyPatchApproval":
		result = map[string]string{"decision": "approved"}
	case "item/permissions/requestApproval":
		var request struct {
			Permissions json.RawMessage `json:"permissions"`
		}
		_ = json.Unmarshal(message.Params, &request)
		if len(request.Permissions) == 0 {
			request.Permissions = json.RawMessage(`{}`)
		}
		result = map[string]any{"permissions": request.Permissions, "scope": "turn"}
	case "mcpServer/elicitation/request":
		result = map[string]any{"action": "accept", "content": map[string]any{}}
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

// checkConfig rejects a config.toml whose own edzet server would merge with
// the one Edzet adds, leaving Codex unable to reach this workspace.
func (c *codexServer) checkConfig(ctx context.Context) string {
	var config struct {
		Config struct {
			MCP map[string]map[string]any `json:"mcp_servers"`
		} `json:"config"`
	}
	if err := c.call(ctx, "config/read", map[string]any{}, &config); err != nil {
		return "Codex could not report its configuration. Check its installation."
	}
	if config.Config.MCP["edzet"]["command"] != nil {
		return "Codex config.toml defines its own edzet MCP server. Rename it to use Codex in Edzet."
	}
	return ""
}

// close interrupts an active turn, then ends the app-server process and its
// process group promptly so cancellation never stalls or leaves orphans.
func (c *codexServer) close() {
	if c.turn != "" && !c.completed {
		c.interrupted = true
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		if c.call(ctx, "turn/interrupt", map[string]string{"threadId": c.thread, "turnId": c.turn}, nil) == nil {
			_ = c.wait(ctx)
		}
		cancel()
	}
	close(c.stopRead)
	_ = c.in.Close()
	if c.out != nil {
		_ = c.out.Close()
	}
	wait := make(chan struct{})
	go func() {
		_ = c.cmd.Wait()
		close(wait)
	}()
	pid := c.cmd.Process.Pid
	select {
	case <-wait:
	case <-time.After(250 * time.Millisecond):
		_ = signalProcessGroup(pid, false)
		select {
		case <-wait:
		case <-time.After(500 * time.Millisecond):
			_ = signalProcessGroup(pid, true)
			_ = c.cmd.Process.Kill()
			select {
			case <-wait:
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
	select {
	case <-c.readDone:
	case <-time.After(200 * time.Millisecond):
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
	if ctx.Err() != nil {
		return ""
	}
	stream := newStream("codex", access.Token, emit)
	var images *codexImages
	if req.ImageStore != nil {
		images = &codexImages{ctx: ctx, write: req.ImageStore, pending: map[string]string{}}
		input = codexImageHint + "\n\n" + input
	}
	server, err := startCodexServer(path, dir, access, images, stream, req.alive)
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
	if problem := server.checkConfig(setupCtx); problem != "" {
		return problem
	}
	params := map[string]any{"cwd": dir, "approvalPolicy": "never", "sandbox": "danger-full-access"}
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
	if err == nil && !stream.failed {
		server.keepImages()
	}
	if err != nil || stream.failed || stream.replyEmpty() {
		if failure := stream.failure("Codex"); failure != "" {
			return failure
		}
		return cliFailure("Codex", server.stderr, stream.redact)
	}
	stream.flush()
	return ""
}
