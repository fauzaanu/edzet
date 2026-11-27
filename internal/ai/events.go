package ai

import (
	"cmp"
	"encoding/json"
	"strings"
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
	Type           string `json:"type"`
	Text           string `json:"text"`
	Thinking       string `json:"thinking"`
	Summary        string `json:"summary"`
	TextDelta      string `json:"text_delta"`
	Reasoning      string `json:"reasoning"`
	ReasoningDelta string `json:"reasoning_delta"`
	ThinkingDelta  string `json:"thinking_delta"`
}

type stream struct {
	harness  string
	token    string
	redact   func(string) string
	emit     func(Event)
	session  string
	reply    string
	thinking string
	failed   bool
}

func newStream(harness, token string, emit func(Event)) *stream {
	return &stream{harness: harness, token: token, redact: TextRedactor(token), emit: emit}
}

func (s *stream) consume(line []byte) {
	var e struct {
		Type           string          `json:"type"`
		Subtype        string          `json:"subtype"`
		ThreadID       string          `json:"thread_id"`
		SessionID      string          `json:"session_id"`
		ConversationID string          `json:"conversation_id"`
		Item           streamPart      `json:"item"`
		Event          json.RawMessage `json:"event"`
		Result         json.RawMessage `json:"result"`
		IsError        bool            `json:"is_error"`
		Message        struct {
			Content []streamPart `json:"content"`
		} `json:"message"`
		Step struct {
			streamPart
			Kind string `json:"step_type"`
			Tool string `json:"tool_name"`
		} `json:"step_update"`
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	s.setSession(cmp.Or(e.ThreadID, e.SessionID, e.ConversationID))
	switch s.harness {
	case "codex":
		switch e.Type {
		case "turn.failed", "error":
			s.failed = true
		case "item.started", "item.updated", "item.completed":
			switch e.Item.Type {
			case "reasoning":
				s.updateThinking(cmp.Or(e.Item.Text, e.Item.Summary), e.Item.TextDelta)
			case "agent_message", "message":
				s.updateReply(e.Item.Text, e.Item.TextDelta)
			}
		}
	case "claude":
		switch e.Type {
		case "stream_event":
			var delta struct {
				Type  string     `json:"type"`
				Delta streamPart `json:"delta"`
			}
			if json.Unmarshal(e.Event, &delta) != nil || delta.Type != "content_block_delta" {
				return
			}
			s.updateThinking("", delta.Delta.Thinking)
			s.updateReply("", delta.Delta.Text)
		case "assistant":
			if s.reply == "" {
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
		case "result":
			s.failed = e.IsError || (e.Subtype != "" && e.Subtype != "success")
			var text string
			if json.Unmarshal(e.Result, &text) == nil && !s.failed {
				s.updateReply(text, "")
			}
		}
	case "antigravity":
		var kind string
		_ = json.Unmarshal(e.Event, &kind)
		switch kind {
		case "step_update":
			if e.Step.Tool == "call_mcp_tool" || e.Step.Kind == "call_mcp_tool" {
				return
			}
			switch e.Step.Kind {
			case "reasoning", "thinking":
				s.updateThinking(cmp.Or(e.Step.Thinking, e.Step.Reasoning, e.Step.Text), cmp.Or(e.Step.ThinkingDelta, e.Step.ReasoningDelta, e.Step.TextDelta))
			case "agent_response":
				s.updateThinking(cmp.Or(e.Step.Thinking, e.Step.Reasoning), cmp.Or(e.Step.ThinkingDelta, e.Step.ReasoningDelta))
				s.updateReply(e.Step.Text, e.Step.TextDelta)
			}
		case "result":
			var result struct {
				Status         string `json:"status"`
				Response       string `json:"response"`
				ConversationID string `json:"conversation_id"`
			}
			if json.Unmarshal(e.Result, &result) != nil {
				s.failed = true
				return
			}
			s.setSession(result.ConversationID)
			s.failed = result.Status != "SUCCESS"
			if !s.failed {
				s.updateReply(result.Response, "")
			}
		}
	}
}

func (s *stream) setSession(id string) {
	if safeSession.MatchString(id) && id != s.session && s.redact(id) == id {
		s.session = id
		s.emit(Event{Kind: "session", SessionID: id})
	}
}

func (s *stream) updateReply(text, delta string) {
	if text == "" && delta == "" {
		return
	}
	s.reply = bounded(cmp.Or(text, s.reply+delta), responseLimit)
	s.emit(Event{Kind: "response", Text: s.cleanPartial(s.reply)})
}

func (s *stream) updateThinking(text, delta string) {
	if text == "" && delta == "" {
		return
	}
	s.thinking = bounded(cmp.Or(text, s.thinking+delta), 16<<10)
	s.emit(Event{Kind: "thinking", Text: s.cleanPartial(s.thinking)})
}

func (s *stream) cleanPartial(text string) string {
	text = s.redact(text)
	// Hold back a trailing fragment of the bearer until later deltas identify it.
	for n := min(len(s.token)-1, len(text)); n > 0; n-- {
		if strings.HasSuffix(text, s.token[:n]) {
			text = text[:len(text)-n]
			break
		}
	}
	return text
}

func (s *stream) flush() {
	s.emit(Event{Kind: "response", Text: s.redact(s.reply)})
}
