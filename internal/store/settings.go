package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/model"
)

func scanSetting(row scanner) (model.Setting, error) {
	var setting model.Setting
	var value string
	err := row.Scan(&setting.Key, &value, &setting.Version, &setting.UpdatedAt)
	setting.Value = json.RawMessage(value)
	return setting, classify(err)
}

var settingKeys = []model.SettingKey{
	model.SettingFontFamily,
	model.SettingDhivehiFontFamily,
	model.SettingEnglishFontFamily,
	model.SettingUIFontFamily,
	model.SettingCustomFonts,
	model.SettingFontSize,
	model.SettingLineHeight,
	model.SettingPhoneticTyping,
	model.SettingTheme,
	model.SettingAccentColor,
	model.SettingActiveProjectColor,
	model.SettingInactiveProjectColor,
	model.SettingDefaultHarness,
	model.SettingAutoCheckUpdates,
	model.SettingAIMaxToolCallsMain,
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
	model.SettingAIAllowSkillDiscovery,
}

func (s *Store) ListSettings(ctx context.Context) ([]model.Setting, error) {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(settingKeys)), ",")
	args := make([]any, len(settingKeys))
	for i, key := range settingKeys {
		args[i] = string(key)
	}
	return list(ctx, s.reader(), scanSetting,
		`SELECT key, value_json, version, updated_at FROM settings WHERE key IN (`+placeholders+`) ORDER BY key`,
		args...)
}

func (s *Store) GetSetting(ctx context.Context, key model.SettingKey) (model.Setting, error) {
	return getSetting(ctx, s.reader(), key)
}

func getSetting(ctx context.Context, db reader, key model.SettingKey) (model.Setting, error) {
	return scanSetting(db.QueryRowContext(ctx, "SELECT key, value_json, version, updated_at FROM settings WHERE key = ?", key))
}

// UpdateSetting uses version zero for a key that has not been set.
func (s *Store) UpdateSetting(ctx context.Context, key model.SettingKey, value json.RawMessage, expected int) (model.Setting, error) {
	var updated model.Setting
	if err := validateSetting(key, value); err != nil {
		return updated, err
	}
	err := s.write(ctx, func(tx *sql.Tx) error {
		current, err := getSetting(ctx, tx, key)
		if err != nil && !errors.Is(err, model.ErrNotFound) {
			return err
		}
		if err := checkVersion(current.Version, expected); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value_json, version, updated_at) VALUES (?, ?, 1, ?)
			ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, version = version + 1, updated_at = excluded.updated_at`,
			key, string(value), timestamp())
		if err != nil {
			return err
		}
		updated, err = getSetting(ctx, tx, key)
		return err
	})
	return updated, err
}

func validateSetting(key model.SettingKey, raw json.RawMessage) error {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return failure(model.ErrValidation, "setting must be valid JSON")
	}
	switch key {
	case "vaultPath":
		if path, ok := value.(string); ok && (path == "" || filepath.IsAbs(path)) {
			return nil
		}
	case "recentVaults", "openVaults":
		limit := 10
		if key == "openVaults" {
			limit = 32
		}
		if paths, ok := value.([]any); ok && len(paths) <= limit {
			for _, value := range paths {
				path, ok := value.(string)
				if !ok || !filepath.IsAbs(path) {
					return failure(model.ErrValidation, "invalid recent folder path")
				}
			}
			return nil
		}

	case model.SettingDhivehiFontFamily, model.SettingEnglishFontFamily:
		if name, ok := value.(string); ok && (name == "" || validFontName(name)) {
			return nil
		}
	case model.SettingFontFamily, model.SettingUIFontFamily:
		if name, ok := value.(string); ok && validFontName(name) {
			return nil
		}
	case model.SettingCustomFonts:
		if names, ok := value.([]any); ok && len(names) <= 100 {
			seen := make(map[string]bool, len(names))
			for _, item := range names {
				name, ok := item.(string)
				if !ok || !validFontName(name) || seen[name] {
					return failure(model.ErrValidation, "invalid custom font name")
				}
				seen[name] = true
			}
			return nil
		}
	case model.SettingFontSize:
		if size, ok := value.(float64); ok && size >= 12 && size <= 48 {
			return nil
		}
	case model.SettingLineHeight:
		if height, ok := value.(float64); ok && height >= 1 && height <= 3 {
			return nil
		}
	case model.SettingPhoneticTyping, model.SettingAutoCheckUpdates, model.SettingAIAllowSkillDiscovery:
		if _, ok := value.(bool); ok {
			return nil
		}
	case model.SettingAIMaxToolCallsMain, model.SettingAIMaxToolCallsSubagent:
		if validIntRange(value, 0, 1000) {
			return nil
		}
	case model.SettingAIMaxToolRounds:
		if validIntRange(value, 1, 500) {
			return nil
		}
	case model.SettingAIMaxConcurrentSubagents:
		if validIntRange(value, 1, 12) {
			return nil
		}
	case model.SettingAIMaxSubagentsPerChat:
		if validIntRange(value, 1, 200) {
			return nil
		}
	case model.SettingAISubagentDefaultWaitMs:
		if validIntRange(value, 5000, 300000) {
			return nil
		}
	case model.SettingAISubagentMaxWaitMs:
		if validIntRange(value, 5000, 600000) {
			return nil
		}
	case model.SettingAIChatHistoryWindow:
		if validIntRange(value, 5, 500) {
			return nil
		}
	case model.SettingAIMaxScheduledChain:
		if validIntRange(value, 1, 100) {
			return nil
		}
	case model.SettingAIRunIdleTimeoutMinutes:
		if validIntRange(value, 1, 120) {
			return nil
		}
	case model.SettingAIToolTimeoutSeconds:
		if validIntRange(value, 10, 600) {
			return nil
		}
	case model.SettingActiveProjectColor, model.SettingInactiveProjectColor:
		if value == "" {
			return nil // Follow the theme until a card color is chosen.
		}
		fallthrough
	case model.SettingAccentColor:
		if color, ok := value.(string); ok && len(color) == 7 && color[0] == '#' {
			if _, err := hex.DecodeString(color[1:]); err == nil {
				return nil
			}
		}
	case model.SettingTheme:
		switch value {
		case "system", "light", "dark":
			return nil
		}
	case model.SettingDefaultHarness:
		switch value {
		case "codex", "claude", "agy", "grok":
			return nil
		}
	default:
		return failure(model.ErrValidation, "unknown setting key")
	}
	return failure(model.ErrValidation, "invalid setting value")
}

func validIntRange(value any, minVal, maxVal int) bool {
	n, ok := value.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
		return false
	}
	v := int(n)
	return v >= minVal && v <= maxVal
}

func validFontName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && utf8.RuneCountInString(name) <= 120 &&
		!strings.ContainsAny(name, `;{}<>"'\`) && strings.IndexFunc(name, unicode.IsControl) == -1
}

// SaveChartReceipts keeps a bounded retry journal in the same transaction as
// the corresponding document write. Its key is deliberately absent from both
// settingKeys and validateSetting, so clients cannot read or forge receipts.
func (s *Store) SaveChartReceipts(ctx context.Context, data json.RawMessage) error {
	if s.tx == nil || len(data) > 1<<20 || !json.Valid(data) {
		return failure(model.ErrValidation, "invalid chart receipt transaction")
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO settings (key,value_json,version,updated_at)
 VALUES ('chartReceipts',?,1,?) ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json,
 version=version+1,updated_at=excluded.updated_at`, string(data), timestamp())
	return classify(err)
}

// SaveDashboardReceipts keeps a bounded retry journal for atomic dashboard and
// story writes in the same transaction as the document update.
func (s *Store) SaveDashboardReceipts(ctx context.Context, data json.RawMessage) error {
	if s.tx == nil || len(data) > 1<<20 || !json.Valid(data) {
		return failure(model.ErrValidation, "invalid dashboard receipt transaction")
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO settings (key,value_json,version,updated_at)
 VALUES ('dashboardReceipts',?,1,?) ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json,
 version=version+1,updated_at=excluded.updated_at`, string(data), timestamp())
	return classify(err)
}

const scriptWorkbookTrustKey model.SettingKey = "scriptWorkbookTrust"

// GetScriptWorkbookTrust reports whether docID is locally trusted to execute
// spreadsheet script formulas (=GO, =PYTHON, =PY, =R). Trust is stored strictly
// in Edzet's local SQLite store and is never read from .edzet or .xlsx files.
func (s *Store) GetScriptWorkbookTrust(ctx context.Context, docID string) (bool, error) {
	if strings.TrimSpace(docID) == "" {
		return false, nil
	}
	setting, err := getSetting(ctx, s.reader(), scriptWorkbookTrustKey)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	var trusted map[string]bool
	if err := json.Unmarshal(setting.Value, &trusted); err != nil {
		return false, nil
	}
	return trusted[docID], nil
}

// SetScriptWorkbookTrust updates local script execution trust for docID.
// Its settings key is deliberately absent from settingKeys and validateSetting
// so generic UpdateSettings calls cannot forge workbook trust.
func (s *Store) SetScriptWorkbookTrust(ctx context.Context, docID string, trusted bool) error {
	docID = strings.TrimSpace(docID)
	if docID == "" {
		return failure(model.ErrValidation, "document id is required")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		state := map[string]bool{}
		if cur, err := getSetting(ctx, tx, scriptWorkbookTrustKey); err == nil {
			_ = json.Unmarshal(cur.Value, &state)
		} else if !errors.Is(err, model.ErrNotFound) {
			return err
		}
		if trusted {
			state[docID] = true
		} else {
			delete(state, docID)
		}
		raw, err := json.Marshal(state)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key,value_json,version,updated_at)
 VALUES (?, ?, 1, ?) ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json,
 version=version+1, updated_at=excluded.updated_at`, string(scriptWorkbookTrustKey), string(raw), timestamp())
		return err
	})
}
