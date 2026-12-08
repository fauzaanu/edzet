package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// AllTools returns the combined catalog of webview-synced tools and headless
// tools declared by currently enabled plugins.
func (m *Manager) AllTools() []Tool {
	if m == nil {
		return []Tool{}
	}
	result := m.Tools()
	seen := make(map[string]bool, len(result))
	for _, t := range result {
		seen[t.PluginID+"\x00"+t.Name] = true
	}
	list, err := m.List()
	if err != nil {
		return result
	}
	for _, p := range list {
		if !p.Enabled || p.Error != "" || len(p.HeadlessTools) == 0 {
			continue
		}
		for _, ht := range p.HeadlessTools {
			key := p.ID + "\x00" + ht.Name
			if seen[key] {
				continue
			}
			seen[key] = true
			schema := ht.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object"}
			}
			result = append(result, Tool{
				PluginID:    p.ID,
				Name:        ht.Name,
				Description: ht.Description,
				InputSchema: schema,
			})
		}
	}
	slices.SortStableFunc(result, func(a, b Tool) int {
		return strings.Compare(a.PluginID+"\x00"+a.Name, b.PluginID+"\x00"+b.Name)
	})
	return result
}

// ExecuteHeadlessTool executes a manifest-declared headless tool on an enabled
// plugin without requiring a desktop webview. It returns (resultJSON, handled, err).
func (m *Manager) ExecuteHeadlessTool(ctx context.Context, pluginID, toolName string, args map[string]any, reader any) (string, bool, error) {
	if m == nil {
		return "", false, nil
	}
	if _, ok := m.enabled(pluginID); !ok {
		return "", false, nil
	}
	plugin, err := m.Get(pluginID)
	if err != nil || !plugin.Enabled || plugin.Error != "" {
		return "", false, nil
	}
	var spec *HeadlessToolSpec
	for i := range plugin.HeadlessTools {
		if plugin.HeadlessTools[i].Name == toolName {
			spec = &plugin.HeadlessTools[i]
			break
		}
	}
	if spec == nil {
		return "", false, nil
	}
	if args == nil {
		args = map[string]any{}
	}
	if err := ValidateToolInput(spec.InputSchema, args); err != nil {
		return "", true, err
	}
	if err := ctx.Err(); err != nil {
		return "", true, err
	}

	switch spec.Handler {
	case "template":
		out := spec.Template
		for k, v := range args {
			out = strings.ReplaceAll(out, "{{"+k+"}}", fmt.Sprint(v))
		}
		raw, _ := json.Marshal(map[string]any{"output": out})
		return string(raw), true, nil

	case "word_count":
		text, _ := args["text"].(string)
		words := len(strings.Fields(text))
		chars := utf8.RuneCountInString(text)
		lines := 0
		if text != "" {
			lines = strings.Count(text, "\n") + 1
		}
		raw, _ := json.Marshal(map[string]any{
			"words":      words,
			"characters": chars,
			"lines":      lines,
		})
		return string(raw), true, nil

	case "reading_stats":
		text, _ := args["text"].(string)
		wpm := 200.0
		if v, ok := asFloat(args["wordsPerMinute"]); ok && v > 0 {
			wpm = v
		}
		words := len(strings.Fields(text))
		chars := utf8.RuneCountInString(text)
		minutes := 0.0
		if words > 0 {
			minutes = math.Round((float64(words)/wpm)*10) / 10
		}
		paragraphs := 0
		for _, block := range strings.Split(strings.TrimSpace(text), "\n\n") {
			if strings.TrimSpace(block) != "" {
				paragraphs++
			}
		}
		raw, _ := json.Marshal(map[string]any{
			"words":          words,
			"characters":     chars,
			"paragraphs":     paragraphs,
			"wordsPerMinute": wpm,
			"readingMinutes": minutes,
		})
		return string(raw), true, nil

	case "json_transform":
		if keysRaw, ok := args["keys"]; ok {
			keys := toStringSlice(keysRaw)
			data, _ := args["data"].(map[string]any)
			picked := map[string]any{}
			for _, k := range keys {
				if val, exists := data[k]; exists {
					picked[k] = val
				}
			}
			raw, _ := json.Marshal(picked)
			return string(raw), true, nil
		}
		raw, _ := json.Marshal(args)
		return string(raw), true, nil

	case "frontmatter_read":
		text, _ := args["text"].(string)
		meta := parseSimpleFrontmatter(text)
		raw, _ := json.Marshal(meta)
		return string(raw), true, nil

	default:
		return "", true, invalid("unsupported headless tool handler %q", spec.Handler)
	}
}

func parseSimpleFrontmatter(text string) map[string]string {
	result := map[string]string{}
	trimmed := strings.TrimPrefix(text, "\uFEFF")
	if !strings.HasPrefix(trimmed, "---\n") && !strings.HasPrefix(trimmed, "---\r\n") {
		return result
	}
	rest := trimmed[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return result
	}
	for _, line := range strings.Split(rest[:end], "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" {
			result[k] = v
		}
	}
	return result
}
