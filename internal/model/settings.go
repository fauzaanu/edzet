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
	SettingPhoneticTyping SettingKey = "phoneticTyping"
	SettingTheme          SettingKey = "theme"
	SettingDefaultHarness SettingKey = "defaultHarness"
)

type Setting struct {
	Key       SettingKey      `json:"key"`
	Value     json.RawMessage `json:"value"`
	Version   int             `json:"version"`
	UpdatedAt string          `json:"updatedAt"`
}
