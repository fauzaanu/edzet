package model

import "encoding/json"

type SettingKey string

const (
	SettingFontFamily        SettingKey = "fontFamily"
	SettingDhivehiFontFamily SettingKey = "dhivehiFontFamily"
	SettingEnglishFontFamily SettingKey = "englishFontFamily"
	SettingUIFontFamily      SettingKey = "uiFontFamily"
	SettingCustomFonts       SettingKey = "customFonts"
	SettingFontSize          SettingKey = "fontSize"
	SettingLineHeight        SettingKey = "lineHeight"
	// SettingPhoneticTyping is still read from older workspaces.
	SettingPhoneticTyping       SettingKey = "phoneticTyping"
	SettingTheme                SettingKey = "theme"
	SettingAccentColor          SettingKey = "accentColor"
	SettingActiveProjectColor   SettingKey = "activeProjectColor"
	SettingInactiveProjectColor SettingKey = "inactiveProjectColor"
	SettingDefaultHarness       SettingKey = "defaultHarness"
	// SettingAutoCheckUpdates checks for a new release shortly after start.
	SettingAutoCheckUpdates SettingKey = "autoCheckUpdates"
	// Agent & Chat runtime limits and guardrails.
	SettingAIMaxToolCallsMain       SettingKey = "aiMaxToolCallsMain"
	SettingAIMaxToolCallsSubagent   SettingKey = "aiMaxToolCallsSubagent"
	SettingAIMaxToolRounds          SettingKey = "aiMaxToolRounds"
	SettingAIMaxConcurrentSubagents SettingKey = "aiMaxConcurrentSubagents"
	SettingAIMaxSubagentsPerChat    SettingKey = "aiMaxSubagentsPerChat"
	SettingAISubagentDefaultWaitMs  SettingKey = "aiSubagentDefaultWaitMs"
	SettingAISubagentMaxWaitMs      SettingKey = "aiSubagentMaxWaitMs"
	SettingAIChatHistoryWindow      SettingKey = "aiChatHistoryWindow"
	SettingAIMaxScheduledChain      SettingKey = "aiMaxScheduledChain"
	SettingAIRunIdleTimeoutMinutes  SettingKey = "aiRunIdleTimeoutMinutes"
	SettingAIToolTimeoutSeconds     SettingKey = "aiToolTimeoutSeconds"
	SettingAIAllowSkillDiscovery    SettingKey = "aiAllowSkillDiscovery"
)

type Setting struct {
	Key       SettingKey      `json:"key"`
	Value     json.RawMessage `json:"value"`
	Version   int             `json:"version"`
	UpdatedAt string          `json:"updatedAt"`
}
