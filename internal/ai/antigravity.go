package ai

import (
	"bufio"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"edzet/internal/vault"
	"edzet/internal/version"
)

const (
	acpVersion      = 1
	acpAuthRequired = -32000
	acpSetupTimeout = 15 * time.Second
	acpAuthTimeout  = 5 * time.Minute
)

const acpPersonalLogin = "oauth-personal"

var errACPTransport = errors.New("Antigravity ACP transport closed")

type acpProfile struct {
	root, workspace, data string
}

func prepareACPProfile(base string) (acpProfile, error) {
	root, err := filepath.Abs(filepath.Join(base, "antigravity-acp"))
	if err != nil {
		return acpProfile{}, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return acpProfile{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return acpProfile{}, err
	}
	profile := acpProfile{root: root, workspace: filepath.Join(root, "workspace"), data: filepath.Join(root, "profile", "data")}
	for _, dir := range []string{profile.workspace, profile.data} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return acpProfile{}, err
		}
	}
	// ACP client capabilities gate delegated operations. These agent-side rules
	// also cover built-in tools that the agent can execute inside its process.
	settings, err := json.Marshal(map[string]any{
		"toolPermission": "request-review", "agentMode": "default", "allowNonWorkspaceAccess": false,
		"permissions": map[string][]string{
			"allow": {"mcp(edzet/*)", "read_file(" + filepath.Join(profile.data, "brain") + ")",
				"read_file(" + filepath.Join(profile.data, "mcp", "edzet") + ")"},
			"ask":  {"read_file(" + profile.workspace + ")"},
			"deny": {"write_file(*)", "command(*)", "unsandboxed(*)", "read_url(*)", "execute_url(*)", "download_url(*)"},
		},
	})
	if err != nil {
		return acpProfile{}, err
	}
	// Model discovery and chat can start concurrently. Publish complete settings
	// atomically so each process sees the full policy.
	file, err := os.CreateTemp(profile.data, ".settings-")
	if err != nil {
		return acpProfile{}, err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(settings)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return acpProfile{}, err
	}
	return profile, os.Rename(file.Name(), filepath.Join(profile.data, "settings.json"))
}

func (p acpProfile) command(path string, imagine bool) *exec.Cmd {
	args := []string{
		"--gemini-dir", filepath.Join(p.root, "profile"), "--app-data-dir", "data",
		"--process-per-session", "--sandbox", "--include-default-customizations=false",
		"--log-file", os.DevNull, "--cli_log_file", os.DevNull,
	}
	if imagine {
		args = append(args, "--agent", acpImageAgent)
	}
	if filepath.Base(path) == "agy" {
		args = append([]string{"acp"}, args...)
	}
	cmd := exec.Command(path, args...)
	cmd.Dir, cmd.Env, cmd.Stderr = p.workspace, childEnv(), io.Discard
	setProcessGroup(cmd)
	return cmd
}

type acpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (*acpRPCError) Error() string { return "Antigravity rejected an ACP request" }

type acpMessage struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *acpRPCError    `json:"error,omitempty"`
}

type acpIncoming struct {
	acpMessage
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
}

type acpClient struct {
	cmd       *exec.Cmd
	in        *os.File
	out       io.ReadCloser
	messages  chan acpIncoming
	stopRead  chan struct{}
	readDone  chan struct{}
	sequence  int
	profile   acpProfile
	session   string
	stream    *stream
	prompting bool
	tools     map[string]acpToolIdentity
	denied    string // the last tool refused during this prompt
	image     *acpImageOutput
	alive     func() // reports each ACP frame to the run's idle watchdog
}

func startACP(ctx context.Context, path, base string, stream *stream, imagine bool) (*acpClient, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	profile, err := prepareACPProfile(base)
	if err != nil {
		return nil, err
	}
	if imagine {
		profile.workspace, err = prepareACPImageWorkspace(profile.workspace)
		if err != nil {
			return nil, err
		}
	}
	cmd := profile.command(path, imagine)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		if imagine {
			_ = os.RemoveAll(profile.workspace)
		}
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
		if imagine {
			_ = os.RemoveAll(profile.workspace)
		}
		return nil, err
	}
	client := &acpClient{cmd: cmd, in: stdin.(*os.File), out: stdout, profile: profile, stream: stream,
		messages: make(chan acpIncoming), stopRead: make(chan struct{}), readDone: make(chan struct{}), tools: make(map[string]acpToolIdentity)}
	if imagine {
		client.image = &acpImageOutput{}
	}
	go client.read()
	return client, nil
}

func (c *acpClient) read() {
	defer close(c.readDone)
	defer close(c.messages)
	scanner := bufio.NewScanner(c.out)
	limit := responseLimit
	if c.image != nil {
		limit += base64.StdEncoding.EncodedLen(vault.MaxMediaBytes)
	}
	scanner.Buffer(make([]byte, 16<<10), limit)
	for scanner.Scan() {
		if c.alive != nil {
			c.alive()
		}
		var message acpIncoming
		if json.Unmarshal(scanner.Bytes(), &message) != nil || message.Version != "2.0" {
			// ACP stdout is reserved for JSON-RPC. Drop the line without logging it.
			continue
		}
		select {
		case c.messages <- message:
		case <-c.stopRead:
			return
		}
	}
}

func (c *acpClient) send(ctx context.Context, message acpMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline := time.Now().Add(2 * time.Second)
	if until, ok := ctx.Deadline(); ok && until.Before(deadline) {
		deadline = until
	}
	message.Version = "2.0"
	if err := c.in.SetWriteDeadline(deadline); err != nil {
		return errACPTransport
	}
	if err := json.NewEncoder(c.in).Encode(message); err != nil {
		return errACPTransport
	}
	return nil
}

func (c *acpClient) call(ctx context.Context, method string, params, result any) error {
	c.sequence++
	id := strconv.Itoa(c.sequence)
	if err := c.send(ctx, acpMessage{ID: json.RawMessage(id), Method: method, Params: params}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg, ok := <-c.messages:
			if !ok {
				return errACPTransport
			}
			if msg.Method != "" {
				if err := c.handle(ctx, msg); err != nil {
					return err
				}
				continue
			}
			if string(msg.ID) != id {
				continue
			}
			if msg.Error != nil {
				return msg.Error
			}
			if len(msg.Result) == 0 {
				return errACPTransport
			}
			if result != nil {
				return json.Unmarshal(msg.Result, result)
			}
			return nil
		}
	}
}

func (c *acpClient) close(cancelled bool) {
	if c.image != nil {
		defer os.RemoveAll(c.profile.workspace)
	}
	if cancelled && c.session != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_ = c.send(ctx, acpMessage{Method: "session/cancel", Params: map[string]string{"sessionId": c.session}})
		// Let the agent finish processing cancellation before closing stdin.
		id := strconv.Itoa(c.sequence)
		c.prompting = false
	drain:
		for {
			select {
			case <-ctx.Done():
				break drain
			case msg, ok := <-c.messages:
				if !ok || (msg.Method == "" && string(msg.ID) == id) {
					break drain
				}
				if msg.Method != "" && len(msg.ID) != 0 {
					_ = c.handle(ctx, msg)
				}
			}
		}
		cancel()
	}
	close(c.stopRead)
	_ = c.in.Close()
	_ = c.out.Close()
	<-c.readDone
	wait := make(chan struct{})
	go func() {
		_ = c.cmd.Wait()
		close(wait)
	}()
	pid := c.cmd.Process.Pid
	select {
	case <-wait:
		return
	case <-time.After(300 * time.Millisecond):
		_ = signalProcessGroup(pid, false)
	}
	select {
	case <-wait:
	case <-time.After(300 * time.Millisecond):
		_ = signalProcessGroup(pid, true)
		<-wait
	}
}

type acpInitialization struct {
	Version int `json:"protocolVersion"`
	Auth    []struct {
		ID string `json:"id"`
	} `json:"authMethods"`
	Capabilities struct {
		LoadSession bool `json:"loadSession"`
		Prompt      struct {
			Image bool `json:"image"`
		} `json:"promptCapabilities"`
		Sessions struct {
			// resume is an empty object when supported.
			Resume json.RawMessage `json:"resume"`
		} `json:"sessionCapabilities"`
		MCP struct {
			// HTTP is nil when the agent does not advertise it either way.
			HTTP *bool `json:"http"`
		} `json:"mcpCapabilities"`
	} `json:"agentCapabilities"`
	Agent struct {
		Name string `json:"name"`
	} `json:"agentInfo"`
}

// acpAntigravityAgent is the agentInfo name of the Antigravity ACP server.
const acpAntigravityAgent = "Antigravity ACP Server"

// takesHTTPMCP reports whether Edzet's HTTP MCP server can be passed in
// session/new. An explicit answer wins. Antigravity 1.5.22 and later stopped
// advertising mcpCapabilities while still accepting HTTP mcpServers, so only
// that agent is trusted without the flag; session/new still fails closed if
// it rejects the server. Any other agent that does not advertise HTTP MCP is
// refused.
func (i acpInitialization) takesHTTPMCP() bool {
	if i.Capabilities.MCP.HTTP != nil {
		return *i.Capabilities.MCP.HTTP
	}
	return i.Agent.Name == acpAntigravityAgent
}

// resumes reports ACP session/resume support, which reopens a session
// without replaying its history the way session/load does.
func (i acpInitialization) resumes() bool {
	value := strings.TrimSpace(string(i.Capabilities.Sessions.Resume))
	return value != "" && value != "null" && value != "false"
}

func (c *acpClient) initialize(ctx context.Context) (acpInitialization, error) {
	var init acpInitialization
	err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion": acpVersion, "clientCapabilities": struct{}{},
		"clientInfo": map[string]string{"name": "edzet", "title": "Edzet", "version": version.Version},
	}, &init)
	if err == nil && init.Version != acpVersion {
		err = errors.New("unsupported Antigravity ACP protocol")
	}
	return init, err
}

type acpHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type acpMCPServer struct {
	Type    string      `json:"type"`
	Name    string      `json:"name"`
	URL     string      `json:"url"`
	Headers []acpHeader `json:"headers"`
}

type acpSession struct {
	ID     string `json:"sessionId"`
	Models struct {
		Available []struct {
			ID   string `json:"modelId"`
			Name string `json:"name"`
		} `json:"availableModels"`
	} `json:"models"`
	Options []struct {
		ID       string `json:"id"`
		Category string `json:"category"`
		Type     string `json:"type"`
		Values   []struct {
			Value   string `json:"value"`
			Name    string `json:"name"`
			Options []struct {
				Value string `json:"value"`
				Name  string `json:"name"`
			} `json:"options"`
		} `json:"options"`
	} `json:"configOptions"`
}

func (c *acpClient) setup(ctx context.Context, resume string, servers []acpMCPServer, native bool) (acpSession, error) {
	method := "session/new"
	params := map[string]any{"cwd": c.profile.workspace, "mcpServers": servers}
	if resume != "" {
		method = "session/load"
		if native {
			method = "session/resume"
		}
		params["sessionId"] = resume
	}
	var session acpSession
	if err := c.call(ctx, method, params, &session); err != nil {
		return acpSession{}, err
	}
	if resume != "" {
		session.ID = resume
	}
	if !safeSession.MatchString(session.ID) || (c.stream != nil && c.stream.redact(session.ID) != session.ID) {
		return acpSession{}, errors.New("invalid Antigravity session ID")
	}
	c.session = session.ID
	return session, nil
}

func executeAntigravity(ctx context.Context, path, dir string, access Access, req Request, input string, emit func(Event)) string {
	imagine := req.SaveImage != nil
	servers := []acpMCPServer{}
	if imagine {
		input = "Use the built-in generate_image tool directly to generate one image. Return the image or its saved path.\n\n" + req.Prompt
	} else {
		endpoint, err := url.Parse(access.URL)
		if err != nil || endpoint.Scheme != "http" || endpoint.Hostname() != "127.0.0.1" || endpoint.Port() == "" ||
			endpoint.User != nil || endpoint.Path != "/mcp" || endpoint.ForceQuery || endpoint.RawQuery != "" || endpoint.Fragment != "" || access.Token == "" {
			return "Could not configure Antigravity's local Edzet tools"
		}
		servers = append(servers, acpMCPServer{Type: "http", Name: "edzet", URL: access.URL,
			Headers: []acpHeader{{Name: "Authorization", Value: "Bearer " + access.Token}}})
	}
	stream := newStream("antigravity", access.Token, emit)
	client, err := startACP(ctx, path, dir, stream, imagine)
	if err != nil {
		return "Could not start Antigravity ACP"
	}
	client.alive = req.alive
	defer func() { client.close(ctx.Err() != nil) }()
	emit(Event{Kind: "status", Status: "running"})
	initCtx, cancel := context.WithTimeout(ctx, acpSetupTimeout)
	init, err := client.initialize(initCtx)
	cancel()
	if err != nil || (!imagine && !init.takesHTTPMCP()) {
		return "Antigravity ACP could not initialize with HTTP MCP support. Check its installation."
	}
	if req.SessionID != "" && !init.Capabilities.LoadSession && !init.resumes() {
		return "This Antigravity installation cannot resume ACP sessions"
	}
	setup := func() (acpSession, error) {
		setupCtx, cancel := context.WithTimeout(ctx, acpSetupTimeout)
		defer cancel()
		return client.setup(setupCtx, req.SessionID, servers, init.resumes())
	}
	session, err := setup()
	var rpcErr *acpRPCError
	if errors.As(err, &rpcErr) && rpcErr.Code == acpAuthRequired {
		signedIn := false
		for _, method := range init.Auth {
			if method.ID == acpPersonalLogin {
				authCtx, cancel := context.WithTimeout(ctx, acpAuthTimeout)
				signedIn = client.call(authCtx, "authenticate", map[string]string{"methodId": acpPersonalLogin}, nil) == nil
				cancel()
				break
			}
		}
		if !signedIn {
			return "Complete Antigravity's Google sign-in to use it in Edzet"
		}
		session, err = setup()
	}
	if err != nil {
		failure := "Could not create an Antigravity ACP session. Check its installation and sign-in."
		if req.SessionID != "" {
			failure = "Could not load the Antigravity session. Start a new chat to continue."
		}
		return client.withReason(failure, err)
	}
	stream.setSession(session.ID)
	if req.Model != "" && req.Model != "Default" {
		modelCtx, cancel := context.WithTimeout(ctx, acpSetupTimeout)
		method, params := session.modelSelection(req.Model)
		err := client.call(modelCtx, method, params, nil)
		cancel()
		if err != nil {
			return client.withReason("Antigravity could not select this model", err)
		}
	}
	if params := session.effortSelection(req.Effort); params != nil {
		effortCtx, cancel := context.WithTimeout(ctx, acpSetupTimeout)
		err := client.call(effortCtx, "session/set_config_option", params, nil)
		cancel()
		if err != nil {
			return client.withReason("Antigravity could not set the thinking level", err)
		}
	}
	prompt, err := acpPrompt(input, req.attachmentFiles, init.Capabilities.Prompt.Image && !imagine)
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
	if imagine {
		return client.image.save(ctx, client.profile, session.ID, req, emit)
	}
	if strings.TrimSpace(stream.reply) == "" {
		return client.emptyTurn(turn.StopReason)
	}
	if failure := client.stoppedEarly(turn.StopReason); failure != "" {
		return failure
	}
	if !hasJSONValue(turn.Usage) && acpQuotaNotice.MatchString(stream.reply) {
		// agy reports an exhausted model quota as reply text in a turn that
		// used no tokens. It must never reach the chat or the document.
		return "Antigravity: " + client.clean(stream.reply, 300)
	}
	stream.flush()
	return ""
}

// acpQuotaNotice matches agy's in-band notice, such as "⚠ Third-party quota
// reached. Please switch to Gemini models ... Resets in 74h57m51s."
var acpQuotaNotice = regexp.MustCompile(`(?is)^\s*⚠.*\bquota\b.*\b(reached|exceeded|exhausted)\b`)

// modelSelection picks session/set_model for an ACP model ID, which may carry
// an effort level such as gemini-4-neon-high, and the model config option
// for anything else.
func (s acpSession) modelSelection(model string) (string, map[string]string) {
	for _, available := range s.Models.Available {
		if available.ID == model {
			return "session/set_model", map[string]string{"sessionId": s.ID, "modelId": model}
		}
	}
	for _, option := range s.Options {
		if option.Category == "model" && option.Type == "select" {
			return "session/set_config_option", map[string]string{"sessionId": s.ID, "configId": option.ID, "value": model}
		}
	}
	return "session/set_model", map[string]string{"sessionId": s.ID, "modelId": model}
}

// effortSelection sets agy's thought_level config option when the session
// offers the requested effort. Model IDs with an effort suffix already
// carry their level, so nothing is sent for those.
func (s acpSession) effortSelection(effort string) map[string]string {
	if effort == "" {
		return nil
	}
	for _, option := range s.Options {
		if option.Category != "thought_level" || option.Type != "select" {
			continue
		}
		for _, value := range option.Values {
			if value.Value == effort {
				return map[string]string{"sessionId": s.ID, "configId": option.ID, "value": effort}
			}
		}
	}
	return nil
}

// acpPrompt sends attached images as native ACP image blocks when the agent
// accepts them. Documents stay behind edzet_read_attachment.
func acpPrompt(input string, files []AttachedFile, images bool) ([]map[string]string, error) {
	prompt := []map[string]string{{"type": "text", "text": input}}
	if !images {
		return prompt, nil
	}
	total := 0
	for _, file := range files {
		if file.Kind != "image" {
			continue
		}
		data, mime, err := file.Image()
		if err != nil {
			return nil, errors.New("Could not read the attached image " + file.Name)
		}
		total += len(data)
		if total > vault.MaxMediaBytes {
			return nil, errors.New("Attached images exceed 16 MiB")
		}
		prompt = append(prompt, map[string]string{"type": "image", "mimeType": mime, "data": base64.StdEncoding.EncodeToString(data)})
	}
	return prompt, nil
}

// withReason appends the agent's bounded, redacted error message.
func (c *acpClient) withReason(failure string, err error) string {
	var rpcErr *acpRPCError
	if errors.As(err, &rpcErr) {
		if message := c.clean(rpcErr.Message, 300); message != "" {
			return strings.TrimSuffix(failure, ".") + ": " + message
		}
	}
	return failure
}

// stoppedEarly explains a turn that streamed text but did not end normally.
// Its text is partial or refused and must not be offered as the reply.
func (c *acpClient) stoppedEarly(stopReason string) string {
	switch stopReason {
	case "refusal":
		return "Antigravity refused this request"
	case "max_tokens":
		return "Antigravity reached its token limit, so the reply is incomplete"
	case "max_turn_requests":
		return "Antigravity reached its turn limit, so the reply is incomplete"
	case "cancelled":
		return "Antigravity cancelled the turn before finishing its reply"
	}
	return ""
}

// clean makes agent-supplied text safe to show as part of a failure message.
func (c *acpClient) clean(text string, limit int) string {
	// Redact before truncating so a cut cannot leave part of a secret behind.
	text = strings.Join(strings.Fields(c.stream.redact(text)), " ")
	return bounded(text, limit)
}

func (c *acpClient) promptFailure(err error) string {
	var rpcErr *acpRPCError
	switch {
	case errors.As(err, &rpcErr):
		failure := fmt.Sprintf("Antigravity reported error %d", rpcErr.Code)
		if message := c.clean(rpcErr.Message, 300); message != "" {
			failure += ": " + message
		}
		return failure
	case errors.Is(err, errACPTransport):
		return "Antigravity disconnected before finishing its reply"
	default:
		return "Antigravity sent a response Edzet could not read"
	}
}

// emptyTurn explains a prompt that finished without any reply text.
func (c *acpClient) emptyTurn(stopReason string) string {
	switch {
	case stopReason == "refusal":
		return "Antigravity refused this request"
	case stopReason == "max_tokens":
		return "Antigravity reached its token limit before replying"
	case stopReason == "max_turn_requests":
		return "Antigravity reached its turn limit before replying"
	case c.denied != "":
		return "Antigravity stopped without replying after Edzet denied the tool " + c.denied
	case stopReason == "cancelled":
		return "Antigravity cancelled the turn before replying"
	default:
		return "Antigravity finished with an empty reply"
	}
}

func (c *acpClient) handle(ctx context.Context, msg acpIncoming) error {
	if len(msg.ID) != 0 {
		reply := acpMessage{ID: msg.ID}
		if msg.Method == "session/request_permission" {
			reply.Result = map[string]any{"outcome": c.permission(msg.Params)}
		} else {
			reply.Error = &acpRPCError{Code: -32601, Message: "Method not supported"}
		}
		return c.send(ctx, reply)
	}
	if msg.Method != "session/update" || !c.prompting {
		return nil
	}
	var update struct {
		Session string `json:"sessionId"`
		Update  struct {
			acpToolCall
			Kind    string          `json:"sessionUpdate"`
			Content json.RawMessage `json:"content"`
		} `json:"update"`
	}
	if json.Unmarshal(msg.Params, &update) != nil || update.Session != c.session {
		return nil
	}
	switch update.Update.Kind {
	case "agent_thought_chunk":
		var content acpContent
		if json.Unmarshal(update.Update.Content, &content) == nil && content.Type == "text" {
			c.stream.updateThinking("", content.Text)
		}
	case "agent_message_chunk":
		var content acpContent
		if json.Unmarshal(update.Update.Content, &content) == nil {
			if c.image != nil {
				c.image.addMessage(content)
			} else if content.Type == "text" {
				c.stream.updateReply("", content.Text)
			}
		}
	case "tool_call", "tool_call_update":
		// The run-scoped MCP server publishes the activity rows. ACP tool
		// updates only provide identity for permission decisions.
		if update.Update.Kind == "tool_call" && c.image == nil {
			// Text before a tool call is narration, not the reply.
			c.stream.commentary()
		}
		c.observeTool(update.Update.acpToolCall, update.Update.Kind == "tool_call")
		if c.image != nil && update.Update.Kind == "tool_call_update" {
			c.image.addToolResult(update.Update.acpToolCall, update.Update.Content)
		}
	}
	return nil
}

var acpEdzetTool = regexp.MustCompile(`^edzet_[a-z][a-z0-9_]*$`)

type acpToolIdentity struct {
	Server string `json:"mcpServerName"`
	Name   string `json:"mcpToolName"`
}

// identity prefers ACP metadata. agy 1.5 sends none and only names an MCP call
// mcp_<server>_<tool>.
func (t acpToolCall) identity() acpToolIdentity {
	if t.Meta != (acpToolIdentity{}) {
		return t.Meta
	}
	if name, ok := strings.CutPrefix(t.Name, "mcp_edzet_"); ok && acpEdzetTool.MatchString(name) {
		return acpToolIdentity{Server: "edzet", Name: name}
	}
	return acpToolIdentity{}
}

// conflicts reports whether a later message about a call identifies another tool.
func (t acpToolCall) conflicts(original acpToolIdentity) bool {
	return (t.Meta != (acpToolIdentity{}) || t.Name != "") && t.identity() != original
}

func (i acpToolIdentity) edzet() bool {
	return i.Server == "edzet" && acpEdzetTool.MatchString(i.Name)
}

type acpToolCall struct {
	ID        string          `json:"toolCallId"`
	Kind      string          `json:"kind"`
	Status    string          `json:"status"`
	Title     string          `json:"title"`
	Name      string          `json:"name"`
	RawInput  json.RawMessage `json:"rawInput"`
	Meta      acpToolIdentity `json:"_meta"`
	Locations []struct {
		Path string `json:"path"`
	} `json:"locations"`
}

func (t acpToolCall) mcpKind() bool {
	return (t.Kind == "" || t.Kind == "other") && len(t.Locations) == 0
}

func (c *acpClient) observeTool(tool acpToolCall, first bool) {
	if tool.ID == "" {
		return
	}
	if first {
		if identity := tool.identity(); tool.mcpKind() && identity.edzet() && len(c.tools) < eventLimit {
			c.tools[tool.ID] = identity
		}
		return
	}
	if original, ok := c.tools[tool.ID]; ok &&
		(!tool.mcpKind() || tool.Status == "completed" || tool.Status == "failed" ||
			tool.conflicts(original)) {
		delete(c.tools, tool.ID)
	}
}

func (c *acpClient) permission(raw json.RawMessage) map[string]string {
	cancel := map[string]string{"outcome": "cancelled"}
	var request struct {
		Session string `json:"sessionId"`
		Options []struct {
			ID   string `json:"optionId"`
			Kind string `json:"kind"`
		} `json:"options"`
		Tool acpToolCall `json:"toolCall"`
	}
	if json.Unmarshal(raw, &request) != nil || c.session == "" || request.Session != c.session || !c.prompting {
		return cancel
	}
	tool := request.Tool
	identity := c.tools[tool.ID]
	delete(c.tools, tool.ID)
	allow := tool.mcpKind() && identity.edzet() && !tool.conflicts(identity)
	if c.image != nil {
		allow = identity == (acpToolIdentity{}) && tool.canGenerateImage()
	} else if tool.Kind == "read" && len(tool.Locations) == 1 {
		allow = c.profile.canRead(tool.Locations[0].Path)
	}
	kind := "reject_once"
	if allow {
		kind = "allow_once"
	} else if c.stream != nil {
		c.denied = c.clean(cmp.Or(tool.Name, tool.Meta.Name, tool.Kind, "(unnamed)"), 80)
	}
	for _, option := range request.Options {
		if option.Kind == kind && option.ID != "" {
			return map[string]string{"outcome": "selected", "optionId": option.ID}
		}
	}
	return cancel
}

func (p acpProfile) canRead(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	data, err := filepath.EvalSymlinks(p.data)
	if err != nil {
		return false
	}
	return strings.HasPrefix(real, filepath.Join(data, "brain")+string(os.PathSeparator)) ||
		strings.HasPrefix(real, filepath.Join(data, "mcp", "edzet")+string(os.PathSeparator))
}
