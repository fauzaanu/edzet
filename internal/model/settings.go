package model

import "encoding/json"

type SettingKey string

const (
	SettingFontFamily     SettingKey = "fontFamily"
	SettingFontSize       SettingKey = "fontSize"
	SettingLineHeight     SettingKey = "lineHeight"
	SettingPhoneticTyping SettingKey = "phoneticTyping"
)

type Setting struct {
	Key       SettingKey      `json:"key"`
	Value     json.RawMessage `json:"value"`
	Version   int             `json:"version"`
	UpdatedAt string          `json:"updatedAt"`
}
