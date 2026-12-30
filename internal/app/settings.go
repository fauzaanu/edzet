package app

import (
	"context"
	"encoding/json"

	"edzet/internal/model"
	"edzet/internal/store"
)

var settingDefaults = []model.Setting{
	{Key: model.SettingAccentColor, Value: json.RawMessage(`"#1a73e8"`)},
	{Key: model.SettingActiveProjectColor, Value: json.RawMessage(`""`)},
	{Key: model.SettingInactiveProjectColor, Value: json.RawMessage(`""`)},
	{Key: model.SettingAutoCheckUpdates, Value: json.RawMessage(`true`)},
	{Key: model.SettingDefaultHarness, Value: json.RawMessage(`"codex"`)},
	{Key: model.SettingDhivehiFontFamily, Value: json.RawMessage(`""`)},
	{Key: model.SettingEnglishFontFamily, Value: json.RawMessage(`""`)},
	{Key: model.SettingFontSize, Value: json.RawMessage(`20`)},
	{Key: model.SettingLineHeight, Value: json.RawMessage(`1.85`)},
	{Key: model.SettingPhoneticTyping, Value: json.RawMessage(`false`)},
	{Key: model.SettingTheme, Value: json.RawMessage(`"light"`)},
	{Key: model.SettingUIFontFamily, Value: json.RawMessage(`"system-ui"`)},
	{Key: model.SettingAIMaxToolCallsMain, Value: json.RawMessage(`0`)},
	{Key: model.SettingAIMaxToolCallsSubagent, Value: json.RawMessage(`0`)},
	{Key: model.SettingAIMaxToolRounds, Value: json.RawMessage(`128`)},
	{Key: model.SettingAIMaxConcurrentSubagents, Value: json.RawMessage(`3`)},
	{Key: model.SettingAIMaxSubagentsPerChat, Value: json.RawMessage(`20`)},
	{Key: model.SettingAISubagentDefaultWaitMs, Value: json.RawMessage(`30000`)},
	{Key: model.SettingAISubagentMaxWaitMs, Value: json.RawMessage(`45000`)},
	{Key: model.SettingAIChatHistoryWindow, Value: json.RawMessage(`50`)},
	{Key: model.SettingAIMaxScheduledChain, Value: json.RawMessage(`10`)},
	{Key: model.SettingAIRunIdleTimeoutMinutes, Value: json.RawMessage(`10`)},
	{Key: model.SettingAIToolTimeoutSeconds, Value: json.RawMessage(`50`)},
	{Key: model.SettingAIAllowSkillDiscovery, Value: json.RawMessage(`true`)},
}

func (w *Workspace) GetSettings(ctx context.Context) ([]model.Setting, error) {
	saved, err := w.store.ListSettings(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[model.SettingKey]model.Setting, len(saved))
	for _, setting := range saved {
		byKey[setting.Key] = setting
	}
	result := make([]model.Setting, 0, len(settingDefaults))
	for _, setting := range settingDefaults {
		if value, ok := byKey[setting.Key]; ok {
			result = append(result, value)
		} else {
			setting.Value = append(json.RawMessage(nil), setting.Value...)
			result = append(result, setting)
		}
	}
	return result, nil
}

func (w *Workspace) UpdateSettings(ctx context.Context, updates []model.SettingUpdate) ([]model.Setting, error) {
	if len(updates) == 0 || len(updates) > len(settingDefaults) {
		return nil, invalid("invalid number of settings")
	}
	result := make([]model.Setting, 0, len(updates))
	err := w.mutate(ctx, "update_settings", func(tx *store.Store, event *changeSet) error {
		seen := make(map[model.SettingKey]bool, len(updates))
		for _, update := range updates {
			if update.Key == vaultPathKey || update.Key == recentVaultsKey || update.Key == openVaultsKey {
				return invalid("use Open Folder to change the active folder")
			}
			if seen[update.Key] {
				return invalid("duplicate setting key")
			}
			seen[update.Key] = true
			setting, err := tx.UpdateSetting(ctx, update.Key, update.Value, update.Version)
			if err != nil {
				return err
			}
			result = append(result, setting)
			event.entity(string(setting.Key), setting.Version)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, update := range updates {
		if IsAgentSettingKey(update.Key) {
			w.InvalidateAgentSettings()
			break
		}
	}
	return result, nil
}
