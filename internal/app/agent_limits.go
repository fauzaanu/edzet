package app

import (
	"context"
	"encoding/json"

	"edzet/internal/chat"
	"edzet/internal/model"
)

// AgentSettings holds the user-configurable limits and guardrails for AI chat,
// tool calls, sub-agents, schedules, timeouts, and skill discovery.
type AgentSettings struct {
	MaxToolCallsMain       int  `json:"aiMaxToolCallsMain"`
	MaxToolCallsSubagent   int  `json:"aiMaxToolCallsSubagent"`
	MaxToolRounds          int  `json:"aiMaxToolRounds"`
	MaxConcurrentSubagents int  `json:"aiMaxConcurrentSubagents"`
	MaxSubagentsPerChat    int  `json:"aiMaxSubagentsPerChat"`
	SubagentDefaultWaitMs  int  `json:"aiSubagentDefaultWaitMs"`
	SubagentMaxWaitMs      int  `json:"aiSubagentMaxWaitMs"`
	ChatHistoryWindow      int  `json:"aiChatHistoryWindow"`
	MaxScheduledChain      int  `json:"aiMaxScheduledChain"`
	RunIdleTimeoutMinutes  int  `json:"aiRunIdleTimeoutMinutes"`
	ToolTimeoutSeconds     int  `json:"aiToolTimeoutSeconds"`
	AllowSkillDiscovery    bool `json:"aiAllowSkillDiscovery"`
}

// DefaultAgentSettings returns Edzet's built-in defaults matching historical
// hardcoded behavior.
func DefaultAgentSettings() AgentSettings {
	return AgentSettings{
		MaxToolCallsMain:       0,
		MaxToolCallsSubagent:   0,
		MaxToolRounds:          128,
		MaxConcurrentSubagents: chat.MaxConcurrentChildren,
		MaxSubagentsPerChat:    chat.MaxChildrenPerRoot,
		SubagentDefaultWaitMs:  chat.DefaultWaitMs,
		SubagentMaxWaitMs:      chat.MaxWaitMs,
		ChatHistoryWindow:      chat.HistoryWindow,
		MaxScheduledChain:      10,
		RunIdleTimeoutMinutes:  10,
		ToolTimeoutSeconds:     50,
		AllowSkillDiscovery:    true,
	}
}

func clampInt(v, minVal, maxVal int) int {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

// Normalize clamps every field to its valid bounds and guarantees
// SubagentMaxWaitMs >= SubagentDefaultWaitMs.
func (s AgentSettings) Normalize() AgentSettings {
	s.MaxToolCallsMain = clampInt(s.MaxToolCallsMain, 0, 1000)
	s.MaxToolCallsSubagent = clampInt(s.MaxToolCallsSubagent, 0, 1000)
	s.MaxToolRounds = clampInt(s.MaxToolRounds, 1, 500)
	s.MaxConcurrentSubagents = clampInt(s.MaxConcurrentSubagents, 1, 12)
	s.MaxSubagentsPerChat = clampInt(s.MaxSubagentsPerChat, 1, 200)
	s.SubagentDefaultWaitMs = clampInt(s.SubagentDefaultWaitMs, 5000, 300000)
	s.SubagentMaxWaitMs = clampInt(s.SubagentMaxWaitMs, 5000, 600000)
	if s.SubagentMaxWaitMs < s.SubagentDefaultWaitMs {
		s.SubagentMaxWaitMs = s.SubagentDefaultWaitMs
	}
	s.ChatHistoryWindow = clampInt(s.ChatHistoryWindow, 5, 500)
	s.MaxScheduledChain = clampInt(s.MaxScheduledChain, 1, 100)
	s.RunIdleTimeoutMinutes = clampInt(s.RunIdleTimeoutMinutes, 1, 120)
	s.ToolTimeoutSeconds = clampInt(s.ToolTimeoutSeconds, 10, 600)
	return s
}

// IsAgentSettingKey reports whether key belongs to Settings → Agents & Chat.
func IsAgentSettingKey(key model.SettingKey) bool {
	switch key {
	case model.SettingAIMaxToolCallsMain,
		model.SettingAIMaxToolCallsSubagent,
		model.SettingAIMaxToolRounds,
		model.SettingAIMaxConcurrentSubagents,
		model.SettingAIMaxSubagentsPerChat,
		model.SettingAISubagentDefaultWaitMs,
		model.SettingAISubagentMaxWaitMs,
		model.SettingAIChatHistoryWindow,
		model.SettingAIMaxScheduledChain,
		model.SettingAIRunIdleTimeoutMinutes,
		model.SettingAIToolTimeoutSeconds,
		model.SettingAIAllowSkillDiscovery:
		return true
	default:
		return false
	}
}

func agentSettingsFromRows(rows []model.Setting) AgentSettings {
	cfg := DefaultAgentSettings()
	for _, row := range rows {
		switch row.Key {
		case model.SettingAIMaxToolCallsMain:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.MaxToolCallsMain = v
			}
		case model.SettingAIMaxToolCallsSubagent:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.MaxToolCallsSubagent = v
			}
		case model.SettingAIMaxToolRounds:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.MaxToolRounds = v
			}
		case model.SettingAIMaxConcurrentSubagents:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.MaxConcurrentSubagents = v
			}
		case model.SettingAIMaxSubagentsPerChat:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.MaxSubagentsPerChat = v
			}
		case model.SettingAISubagentDefaultWaitMs:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.SubagentDefaultWaitMs = v
			}
		case model.SettingAISubagentMaxWaitMs:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.SubagentMaxWaitMs = v
			}
		case model.SettingAIChatHistoryWindow:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.ChatHistoryWindow = v
			}
		case model.SettingAIMaxScheduledChain:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.MaxScheduledChain = v
			}
		case model.SettingAIRunIdleTimeoutMinutes:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.RunIdleTimeoutMinutes = v
			}
		case model.SettingAIToolTimeoutSeconds:
			var v int
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.ToolTimeoutSeconds = v
			}
		case model.SettingAIAllowSkillDiscovery:
			var v bool
			if json.Unmarshal(row.Value, &v) == nil {
				cfg.AllowSkillDiscovery = v
			}
		}
	}
	return cfg.Normalize()
}

// InvalidateAgentSettings clears the cached AgentSettings so the next read
// reflects SQLite updates immediately.
func (w *Workspace) InvalidateAgentSettings() {
	if w == nil {
		return
	}
	w.agentSettingsMu.Lock()
	w.agentSettingsCached = false
	w.agentSettingsMu.Unlock()
}

// AgentSettings returns the current normalized Agent & Chat limits, using an
// in-memory cache that refreshes immediately whenever settings are updated.
func (w *Workspace) AgentSettings(ctx context.Context) AgentSettings {
	if w == nil || w.store == nil {
		return DefaultAgentSettings()
	}
	w.agentSettingsMu.RLock()
	if w.agentSettingsCached {
		cfg := w.agentSettings
		w.agentSettingsMu.RUnlock()
		return cfg
	}
	w.agentSettingsMu.RUnlock()

	if ctx == nil {
		ctx = context.Background()
	}
	rows, err := w.store.ListSettings(ctx)
	if err != nil {
		return DefaultAgentSettings()
	}
	cfg := agentSettingsFromRows(rows)
	w.agentSettingsMu.Lock()
	w.agentSettings = cfg
	w.agentSettingsCached = true
	w.agentSettingsMu.Unlock()
	return cfg
}
