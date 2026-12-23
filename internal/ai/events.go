package ai

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const RunEvent = "ai:run"

type Scope struct {
	ProjectID  string `json:"projectId"`
	DocumentID string `json:"documentId"`
}

type Event struct {
	RunID     string `json:"runId"`
	Sequence  int    `json:"sequence"`
	Scope     Scope  `json:"scope"`
	Harness   string `json:"harness"`
	Kind      string `json:"kind"`
	Status    string `json:"status,omitempty"`
	Text      string `json:"text,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	CallID    string `json:"callId,omitempty"`
	ToolName  string `json:"toolName,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
}

type Run struct {
	RunID     string  `json:"runId"`
	Scope     Scope   `json:"scope"`
	Harness   string  `json:"harness"`
	Status    string  `json:"status"`
	Text      string  `json:"text"`
	SessionID string  `json:"sessionId"`
	Events    []Event `json:"events"`
}

type streamPart struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	Thinking  string `json:"thinking"`
	TextDelta string `json:"text_delta"`
}

// providerErrorLimit bounds provider error text shown in a failed run.
const (
	providerErrorLimit = 300
	streamWindowMin    = 512
	streamEmitInterval = 33 * time.Millisecond
)

// streamBuf accumulates streamed text incrementally with windowed redaction so
// per-delta cost stays O(1) instead of copying and regex-scanning the entire
// reply on every token.
type streamBuf struct {
	committed   []byte
	tail        []byte
	limit       int
	hasNonSpace bool
	lastEmit    time.Time
}

func (b *streamBuf) reset() {
	b.committed = b.committed[:0]
	b.tail = b.tail[:0]
	b.hasNonSpace = false
	b.lastEmit = time.Time{}
}

func (b *streamBuf) empty() bool { return !b.hasNonSpace }

func (b *streamBuf) totalLen() int { return len(b.committed) + len(b.tail) }

func (b *streamBuf) rawString() string {
	if len(b.committed) == 0 {
		return string(b.tail)
	}
	var out strings.Builder
	out.Grow(len(b.committed) + len(b.tail))
	out.Write(b.committed)
	out.Write(b.tail)
	return out.String()
}

func hasNonWhitespace(s string) bool {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func (b *streamBuf) setFull(text string) {
	text = bounded(text, b.limit)
	b.committed = b.committed[:0]
	b.tail = append(b.tail[:0], text...)
	b.hasNonSpace = hasNonWhitespace(text)
}

func (b *streamBuf) appendDelta(delta string, window int, redact func(string) string) {
	if delta == "" {
		return
	}
	remaining := b.limit - (len(b.committed) + len(b.tail))
	if remaining <= 0 {
		return
	}
	if len(delta) > remaining {
		delta = bounded(delta, remaining)
		if delta == "" {
			return
		}
	}
	if !b.hasNonSpace && hasNonWhitespace(delta) {
		b.hasNonSpace = true
	}
	b.tail = append(b.tail, delta...)
	if len(b.tail) > window*2 {
		b.compact(window, redact)
	}
}

// compact commits the safe prefix of tail into committed (redacting only the
// committed prefix) and keeps the raw unredacted trailing window bytes in tail
// so secrets split across chunk boundaries are still caught completely on
// subsequent deltas.
func (b *streamBuf) compact(window int, redact func(string) string) {
	if len(b.tail) <= window {
		return
	}
	cut := len(b.tail) - window
	// Prefer splitting right after a newline so single-line bearer / inline
	// secret patterns cannot straddle the commit boundary.
	if nl := bytes.LastIndexByte(b.tail[:cut], '\n'); nl >= cut/4 {
		cut = nl + 1
	} else if ws := bytes.LastIndexAny(b.tail[:cut], " \t\r"); ws >= cut/4 {
		cut = ws + 1
	} else {
		for cut > 0 && !utf8.RuneStart(b.tail[cut]) {
			cut--
		}
	}
	if cut <= 0 {
		return
	}
	cleanPrefix := redact(string(b.tail[:cut]))
	b.committed = append(b.committed, cleanPrefix...)
	n := copy(b.tail, b.tail[cut:])
	b.tail = b.tail[:n]
}

func (b *streamBuf) snapshot(cleanTail string) string {
	if len(b.committed) == 0 {
		return cleanTail
	}
	var out strings.Builder
	out.Grow(len(b.committed) + len(cleanTail))
	out.Write(b.committed)
	out.WriteString(cleanTail)
	return out.String()
}

type stream struct {
	harness     string
	token       string
	holdSecrets []string
	redact      func(string) string
	emit        func(Event)
	session     string
	replyBuf    streamBuf
	thinkingBuf streamBuf
	// estimate is the latest thinking token estimate shown while the
	// provider streams no thinking text.
	estimate int
	failed   bool
	// problem is a provider-reported failure or abnormal stop, shown instead
	// of the generic failure message.
	problem string
	// stop ends the provider process early after a fatal protocol event.
	stop func()
	// quota holds the latest windows from Claude Code's rate_limit_event.
	quota []QuotaWindow
	// tools records native tool calls by provider call ID.
	tools map[string]*nativeTool
}

func newStream(harness, token string, emit func(Event)) *stream {
	return &stream{
		harness:     harness,
		token:       token,
		redact:      TextRedactor(token),
		emit:        emit,
		replyBuf:    streamBuf{limit: responseLimit},
		thinkingBuf: streamBuf{limit: 16 << 10},
	}
}

func (s *stream) overlapWindow() int {
	w := streamWindowMin
	if len(s.token)+64 > w {
		w = len(s.token) + 64
	}
	for _, secret := range s.holdSecrets {
		if len(secret)+64 > w {
			w = len(secret) + 64
		}
	}
	return w
}

func (s *stream) replyEmpty() bool    { return s.replyBuf.empty() }
func (s *stream) replyText() string   { return s.replyBuf.rawString() }
func (s *stream) thinkingEmpty() bool { return s.thinkingBuf.totalLen() == 0 }
func (s *stream) thinkingText() string { return s.thinkingBuf.rawString() }

type claudeMCPServer struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (s *stream) consume(line []byte) {
	var e struct {
		Type      string          `json:"type"`
		Subtype   string          `json:"subtype"`
		ThreadID  string          `json:"thread_id"`
		SessionID string          `json:"session_id"`
		Parent    string          `json:"parent_tool_use_id"`
		Item      streamPart      `json:"item"`
		Error     json.RawMessage `json:"error"`
		Message   json.RawMessage `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	s.setSession(cmp.Or(e.ThreadID, e.SessionID))
	switch s.harness {
	case "codex":
		// codex exec JSONL. Edzet uses it only for image generation.
		switch e.Type {
		case "error":
			// A retried stream error is not fatal by itself. Keep its text in
			// case the turn then fails.
			s.problem = cmp.Or(jsonText(e.Message), s.problem)
		case "turn.failed":
			s.failed = true
			s.problem = cmp.Or(jsonText(e.Error), s.problem)
		case "item.started", "item.updated", "item.completed":
			switch e.Item.Type {
			case "reasoning":
				s.updateThinking(e.Item.Text, e.Item.TextDelta)
			case "agent_message", "message":
				s.updateReply(e.Item.Text, e.Item.TextDelta)
			}
		}
	case "claude":
		s.consumeClaude(e.Type, e.Subtype, e.Parent, line)
	}
}

func (s *stream) consumeClaude(kind, subtype, parent string, line []byte) {
	// Subagent frames are not part of the reply.
	if parent != "" {
		return
	}
	var e struct {
		Event      json.RawMessage   `json:"event"`
		RateLimit  json.RawMessage   `json:"rate_limit_info"`
		Result     json.RawMessage   `json:"result"`
		IsError    bool              `json:"is_error"`
		Errors     []json.RawMessage `json:"errors"`
		StopReason string            `json:"stop_reason"`
		Terminal   string            `json:"terminal_reason"`
		Error      json.RawMessage   `json:"error"`
		APIError   bool              `json:"is_api_error_message"`
		Estimated  int               `json:"estimated_tokens"`
		MCP        []claudeMCPServer `json:"mcp_servers"`
		MCPErrors  json.RawMessage   `json:"mcp_server_errors"`
		Message    struct {
			Model   string       `json:"model"`
			Content []streamPart `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	switch kind {
	case "system":
		switch subtype {
		case "init":
			// With stderr discarded, Claude Code reports MCP startup failures
			// only here, and then runs on without the server.
			for _, server := range e.MCP {
				if server.Name == "edzet" && (server.Status == "failed" || server.Status == "needs-auth") {
					s.abort("Claude Code could not connect to Edzet's local tools")
					return
				}
			}
			// Only Edzet's own server is Edzet's to report.
			if hasJSONValue(e.MCPErrors) && strings.Contains(string(e.MCPErrors), "edzet") {
				s.abort("Claude Code could not connect to Edzet's local tools")
			}
		case "thinking_tokens":
			s.thinkingEstimate(e.Estimated)
		}
	case "rate_limit_event":
		if windows := parseClaudeRateLimit(e.RateLimit); len(windows) > 0 {
			s.quota = windows
		}
	case "stream_event":
		var event struct {
			Type  string `json:"type"`
			Delta struct {
				streamPart
				Estimated int `json:"estimated_tokens"`
			} `json:"delta"`
		}
		if json.Unmarshal(e.Event, &event) != nil {
			return
		}
		switch event.Type {
		case "message_start":
			// Text before a tool call is narration. The reply is the text of
			// the latest assistant message, as in Claude Code's result.
			s.commentary()
		case "content_block_delta":
			if event.Delta.Thinking == "" && event.Delta.Estimated > 0 {
				s.thinkingEstimate(event.Delta.Estimated)
			}
			s.updateThinking("", event.Delta.Thinking)
			s.updateReply("", event.Delta.Text)
		}
	case "assistant":
		if hasJSONValue(e.Error) || e.APIError || e.Message.Model == "<synthetic>" {
			// Claude Code reports API failures as synthetic assistant text.
			// It is an error, never a reply.
			var text strings.Builder
			for _, part := range e.Message.Content {
				text.WriteString(part.Text)
			}
			s.failed = true
			s.problem = cmp.Or(text.String(), jsonText(e.Error), s.problem)
			return
		}
		s.claudeTools(line)
		if s.replyBuf.totalLen() == 0 && s.thinkingEmpty() {
			// Partial messages normally stream these blocks already.
			var text strings.Builder
			for _, part := range e.Message.Content {
				if part.Type == "text" {
					text.WriteString(part.Text)
				}
				if part.Thinking != "" {
					s.updateThinking(part.Thinking, "")
				}
			}
			s.updateReply(text.String(), "")
		}
	case "user":
		s.claudeTools(line)
	case "result":
		var text string
		_ = json.Unmarshal(e.Result, &text)
		if e.IsError || (subtype != "" && subtype != "success") {
			s.failed = true
			for _, raw := range e.Errors {
				if message := jsonText(raw); message != "" {
					s.problem = message
					break
				}
			}
			s.problem = cmp.Or(s.problem, text)
			return
		}
		s.updateReply(text, "")
		switch e.StopReason {
		case "refusal":
			s.failed, s.problem = true, "Claude declined this request"
		case "max_tokens":
			s.failed, s.problem = true, "Claude reached its output limit, so the reply is incomplete"
		}
	}
}

// jsonText reads a JSON string, or the message field of a JSON object.
func jsonText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var object struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(raw, &object) == nil {
		return cmp.Or(object.Message, object.Error)
	}
	return ""
}

func hasJSONValue(raw json.RawMessage) bool {
	value := strings.TrimSpace(string(raw))
	return value != "" && value != "null" && value != "[]" && value != "{}" && value != `""` && value != "false"
}

// abort records a fatal protocol failure and stops the provider.
func (s *stream) abort(problem string) {
	s.failed = true
	s.problem = problem
	if s.stop != nil {
		s.stop()
	}
}

// failure explains a failed run in the provider's own words when it gave any.
func (s *stream) failure(provider string) string {
	problem := s.cleanProblem()
	if problem == "" {
		return ""
	}
	return provider + ": " + problem
}

func (s *stream) cleanProblem() string { return s.cleanText(s.problem) }

var ansiEscapePattern = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])`)

func stripANSI(text string) string {
	if !strings.ContainsRune(text, '\x1b') {
		return text
	}
	return ansiEscapePattern.ReplaceAllString(text, "")
}

// cleanText makes provider text safe and short enough for a failure message.
func (s *stream) cleanText(text string) string {
	// Strip ANSI before redacting so styled secrets still match, and redact
	// before truncating so a cut cannot leave part of a secret behind.
	return bounded(strings.Join(strings.Fields(s.redact(stripANSI(text))), " "), providerErrorLimit)
}

func (s *stream) setSession(id string) {
	if safeSession.MatchString(id) && id != s.session && s.redact(id) == id {
		s.session = id
		s.emit(Event{Kind: "session", SessionID: id})
	}
}

// commentary moves narration that preceded a tool call out of the reply, so
// a partial or cancelled run can never offer it as the answer.
func (s *stream) commentary() {
	if s.replyBuf.empty() {
		s.replyBuf.reset()
		return
	}
	text := s.replyBuf.rawString()
	if !s.thinkingEmpty() {
		text = "\n\n" + text
	}
	s.replyBuf.reset()
	s.emit(Event{Kind: "response", Text: ""})
	s.updateThinking("", text)
}

func (s *stream) updateReply(text, delta string) {
	if text == "" && delta == "" {
		return
	}
	if text != "" {
		s.replyBuf.setFull(text)
		s.replyBuf.lastEmit = time.Now()
		s.emit(Event{Kind: "response", Text: s.cleanPartial(string(s.replyBuf.tail))})
		return
	}
	s.replyBuf.appendDelta(delta, s.overlapWindow(), s.redact)
	now := time.Now()
	// Short replies (< ~1 KiB, nothing committed yet) emit every delta
	// immediately for low latency and synchronous test behavior; long streams
	// coalesce snapshot emissions to ~30 Hz while keeping incremental redaction.
	if len(s.replyBuf.committed) > 0 && !s.replyBuf.lastEmit.IsZero() && now.Sub(s.replyBuf.lastEmit) < streamEmitInterval {
		return
	}
	s.replyBuf.lastEmit = now
	s.emit(Event{Kind: "response", Text: s.replyBuf.snapshot(s.cleanPartial(string(s.replyBuf.tail)))})
}

func (s *stream) updateThinking(text, delta string) {
	if text == "" && delta == "" {
		return
	}
	if text != "" {
		s.thinkingBuf.setFull(text)
		s.thinkingBuf.lastEmit = time.Now()
		s.emit(Event{Kind: "thinking", Text: s.cleanPartial(string(s.thinkingBuf.tail))})
		return
	}
	s.thinkingBuf.appendDelta(delta, s.overlapWindow(), s.redact)
	now := time.Now()
	if len(s.thinkingBuf.committed) > 0 && !s.thinkingBuf.lastEmit.IsZero() && now.Sub(s.thinkingBuf.lastEmit) < streamEmitInterval {
		return
	}
	s.thinkingBuf.lastEmit = now
	s.emit(Event{Kind: "thinking", Text: s.thinkingBuf.snapshot(s.cleanPartial(string(s.thinkingBuf.tail)))})
}

// thinkingEstimate shows progress while the model thinks without streaming
// thinking text, as Claude 5.5 does with redacted thinking.
func (s *stream) thinkingEstimate(tokens int) {
	if tokens <= 0 || tokens == s.estimate || !s.thinkingEmpty() {
		// Real thinking text, once streamed, replaces the estimate.
		return
	}
	s.estimate = tokens
	s.emit(Event{Kind: "thinking", Text: fmt.Sprintf("Thinking (about %d tokens)", tokens)})
}

// thinkingStarted shows that the model is reasoning when its provider sends
// no reasoning text, as Codex does for models without reasoning summaries.
func (s *stream) thinkingStarted() {
	if s.thinkingEmpty() && s.estimate == 0 {
		s.estimate = -1
		s.emit(Event{Kind: "thinking", Text: "Thinking"})
	}
}

func (s *stream) cleanPartial(text string) string {
	text = s.redact(text)
	// Hold back a trailing fragment of the bearer until later deltas identify it.
	cut := 0
	for n := min(len(s.token)-1, len(text)); n > cut; n-- {
		if strings.HasSuffix(text, s.token[:n]) {
			cut = n
			break
		}
	}
	if len(s.holdSecrets) > 0 {
		const shortest = 4
		for _, secret := range s.holdSecrets {
			for n := min(len(secret)-1, len(text)); n >= shortest && n > cut; n-- {
				if strings.HasSuffix(text, secret[:n]) {
					cut = n
					break
				}
			}
		}
	}
	return text[:len(text)-cut]
}

func (s *stream) flush() {
	if s.thinkingBuf.totalLen() > 0 {
		cleanThinkTail := s.redact(string(s.thinkingBuf.tail))
		s.emit(Event{Kind: "thinking", Text: s.thinkingBuf.snapshot(cleanThinkTail)})
	}
	cleanTail := s.redact(string(s.replyBuf.tail))
	if len(s.replyBuf.committed) == 0 {
		s.emit(Event{Kind: "response", Text: cleanTail})
		return
	}
	var full bytes.Buffer
	full.Grow(len(s.replyBuf.committed) + len(cleanTail))
	full.Write(s.replyBuf.committed)
	full.WriteString(cleanTail)
	s.emit(Event{Kind: "response", Text: full.String()})
}
