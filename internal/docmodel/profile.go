package docmodel

import (
	"strings"
	"unicode/utf8"
)

// ProfileFor chooses the base for a document without an explicit profile.
// Keep the choice virtual so opening a classic file never rewrites it.
func ProfileFor(direction, body string) string {
	dir := strings.ToLower(direction)
	if dir == "rtl" || (dir != "ltr" && DetectDirection(body) == "rtl") {
		return "dhivehi"
	}
	return "english"
}

// Apply the profile to a typed layout, keeping the raw snapshot separate from
// document overrides. A new snapshot can therefore replace it without leaving
// properties of its previous styles in the file.
func applyProfile(v *validation, layout Layout, raw any, settings ResolveBase) Layout {
	if raw == nil {
		return layout
	}
	var profile map[string]any
	switch x := raw.(type) {
	case string:
		profile = builtin.Profiles[x]
	case map[string]any:
		id, _ := x["id"].(string)
		name, _ := x["name"].(string)
		_, defaultsOK := x["defaults"].(map[string]any)
		_, stylesOK := x["styles"].(map[string]any)
		if defaultsOK && stylesOK && ValidName(id) && strings.TrimSpace(name) != "" && utf8.RuneCountInString(name) <= 128 {
			unknownKeys(v, x, "profile", "id", "name", "defaults", "styles")
			profile = x
		}
	}
	if profile == nil {
		v.add(WarnBadValue, "profile must be english, dhivehi or a snapshot with id, name, defaults and styles")
		return layout
	}
	layout.Profile = raw
	base := parseDefaults(v, profile["defaults"])
	styles := parseStyles(v, profile["styles"])
	if layout.automaticProfile {
		// Let customized writing preferences win over an automatic profile
		// while retaining explicit document defaults and named styles.
		if _, ok := SafeFontFamily(settings.EnglishFont); ok {
			delete(base, "enFont")
		}
		if _, ok := SafeFontFamily(settings.DhivehiFont); ok {
			delete(base, "dvFont")
			for _, style := range styles {
				delete(style.Props, "dvFont")
			}
		}
		if lh := settings.LineHeight; lh >= 0.5 && lh <= 5 && lh != 1.85 {
			delete(base, "lineHeight")
		}
	}
	if styles == nil {
		styles = map[string]*Style{}
	}
	// Profile Normal contributes to the base, beneath explicit document defaults.
	if normal := styles["Normal"]; normal != nil {
		base = profileOverlay(base, normal.Props)
		normal.Props = nil
	}
	for name, style := range layout.Styles {
		if prior := styles[name]; prior != nil {
			merged := *prior
			if style.BasedOn != "" {
				merged.BasedOn = style.BasedOn
			}
			if style.Next != "" {
				merged.Next = style.Next
			}
			if style.Type != "" {
				merged.Type = style.Type
			}
			merged.Props = profileOverlay(prior.Props, style.Props)
			styles[name] = &merged
		} else {
			styles[name] = style
		}
	}
	layout.Styles = styles
	layout.Defaults = profileOverlay(base, layout.Defaults)
	return layout
}

func profileOverlay(base, overrides Props) Props {
	result := copyProps(base)
	if _, ok := overrides["font"]; ok {
		delete(result, "dvFont")
		delete(result, "enFont")
	}
	mergeProps(result, overrides)
	return result
}
