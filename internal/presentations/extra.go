package presentations

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"
)

// marshalJSONWithExtra marshals known (which must be a struct or pointer to
// struct without custom MarshalJSON) and appends any keys from extra in
// deterministic sorted order. When extra is empty, it returns the exact
// encoding/json output of known so v1 decks stay byte-identical.
func marshalJSONWithExtra(known any, extra map[string]any) ([]byte, error) {
	base, err := json.Marshal(known)
	if err != nil || len(extra) == 0 {
		return base, err
	}
	trimmed := bytes.TrimSpace(base)
	if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return base, nil
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var buf bytes.Buffer
	buf.Write(trimmed[:len(trimmed)-1])
	hasContent := len(bytes.TrimSpace(trimmed[1:len(trimmed)-1])) > 0
	for _, k := range keys {
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(extra[k])
		if err != nil {
			return nil, err
		}
		if hasContent {
			buf.WriteByte(',')
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vb)
		hasContent = true
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// unmarshalJSONWithExtra decodes a JSON object into dst (an alias struct) and
// stores any key not in knownKeys into *extra without recursively double-unmarshaling
// nested child structs.
func unmarshalJSONWithExtra(data []byte, dst any, knownKeys map[string]struct{}, extra *map[string]any) error {
	if err := json.Unmarshal(data, dst); err != nil {
		return err
	}
	*extra = scanUnknownJSONKeys(data, knownKeys)
	return nil
}

// scanUnknownJSONKeys scans only top-level keys of a valid JSON object byte slice
// with zero allocations when all keys are known, and unmarshals only unknown keys.
func scanUnknownJSONKeys(data []byte, knownKeys map[string]struct{}) map[string]any {
	i := skipJSONSpace(data, 0)
	if i >= len(data) || data[i] != '{' {
		return nil
	}
	i++
	var unk map[string]any
	for {
		i = skipJSONSpace(data, i)
		if i >= len(data) || data[i] == '}' {
			return unk
		}
		if data[i] == ',' {
			i = skipJSONSpace(data, i+1)
			if i >= len(data) || data[i] == '}' {
				return unk
			}
		}
		if data[i] != '"' {
			return unk
		}
		keyStart := i
		keyEnd, hasEscape := scanJSONString(data, i)
		if keyEnd < 0 {
			return unk
		}
		i = skipJSONSpace(data, keyEnd)
		if i >= len(data) || data[i] != ':' {
			return unk
		}
		valStart := skipJSONSpace(data, i+1)
		valEnd := skipJSONValue(data, valStart)
		if valEnd < 0 {
			return unk
		}
		i = valEnd

		var known bool
		var key string
		if !hasEscape {
			keyBytes := data[keyStart+1 : keyEnd-1]
			_, known = knownKeys[string(keyBytes)]
			if !known {
				key = string(keyBytes)
			}
		} else {
			if err := json.Unmarshal(data[keyStart:keyEnd], &key); err != nil {
				continue
			}
			_, known = knownKeys[key]
		}
		if !known {
			var v any
			if err := json.Unmarshal(data[valStart:valEnd], &v); err == nil {
				if unk == nil {
					unk = make(map[string]any)
				}
				unk[key] = v
			}
		}
	}
}

func skipJSONSpace(data []byte, i int) int {
	for i < len(data) {
		switch data[i] {
		case ' ', '\t', '\n', '\r':
			i++
		default:
			return i
		}
	}
	return i
}

// scanJSONString returns the index immediately after the closing quote of a JSON
// string starting at i, and reports whether any backslash escape was seen.
func scanJSONString(data []byte, i int) (int, bool) {
	i++ // skip opening '"'
	hasEscape := false
	for i < len(data) {
		c := data[i]
		if c == '"' {
			return i + 1, hasEscape
		}
		if c == '\\' {
			hasEscape = true
			i += 2
			continue
		}
		i++
	}
	return -1, hasEscape
}

// skipJSONValue returns the index immediately after one JSON value starting at i.
func skipJSONValue(data []byte, i int) int {
	if i >= len(data) {
		return -1
	}
	switch data[i] {
	case '"':
		end, _ := scanJSONString(data, i)
		return end
	case '{', '[':
		depth := 1
		i++
		for i < len(data) && depth > 0 {
			switch data[i] {
			case '"':
				end, _ := scanJSONString(data, i)
				if end < 0 {
					return -1
				}
				i = end
			case '{', '[':
				depth++
				i++
			case '}', ']':
				depth--
				i++
			default:
				i++
			}
		}
		if depth != 0 {
			return -1
		}
		return i
	default:
		for i < len(data) {
			switch data[i] {
			case ',', '}', ']', ' ', '\t', '\n', '\r':
				return i
			}
			i++
		}
		return i
	}
}

// marshalYAMLWithExtra encodes known as a YAML mapping node and appends sorted
// unknown keys from extra.
func marshalYAMLWithExtra(known any, extra map[string]any) (any, error) {
	var node yaml.Node
	if err := node.Encode(known); err != nil {
		return nil, err
	}
	if len(extra) == 0 || node.Kind != yaml.MappingNode {
		return &node, nil
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		var valNode yaml.Node
		if err := valNode.Encode(extra[k]); err != nil {
			return nil, err
		}
		node.Content = append(node.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: k},
			&valNode,
		)
	}
	return &node, nil
}

// unmarshalYAMLWithExtra decodes a YAML mapping node into dst and captures any
// unknown keys into *extra.
func unmarshalYAMLWithExtra(node *yaml.Node, dst any, knownKeys map[string]struct{}, extra *map[string]any) error {
	if err := node.Decode(dst); err != nil {
		return err
	}
	if node.Kind != yaml.MappingNode {
		return nil
	}
	var unk map[string]any
	for i := 0; i+1 < len(node.Content); i += 2 {
		k := node.Content[i].Value
		if _, ok := knownKeys[k]; !ok {
			var v any
			if err := node.Content[i+1].Decode(&v); err != nil {
				return fmt.Errorf("decode unknown key %q: %w", k, err)
			}
			if unk == nil {
				unk = make(map[string]any)
			}
			unk[k] = v
		}
	}
	*extra = unk
	return nil
}

// backgroundUnion is a helper for marshaling/unmarshaling a "background" field
// that may be either a string ("#ffffff") or a *Background object.
type backgroundUnion struct {
	str  string
	fill *Background
}

func (b backgroundUnion) isEmpty() bool { return b.str == "" && b.fill == nil }

func (b backgroundUnion) MarshalJSON() ([]byte, error) {
	if b.fill != nil {
		return json.Marshal(b.fill)
	}
	if b.str != "" {
		return json.Marshal(b.str)
	}
	return []byte("null"), nil
}

func (b *backgroundUnion) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		return json.Unmarshal(trimmed, &b.str)
	}
	var bg Background
	if err := json.Unmarshal(trimmed, &bg); err != nil {
		return err
	}
	b.fill = &bg
	return nil
}

func (b backgroundUnion) MarshalYAML() (any, error) {
	if b.fill != nil {
		return b.fill, nil
	}
	if b.str != "" {
		return b.str, nil
	}
	return nil, nil
}

func (b *backgroundUnion) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		b.str = node.Value
		return nil
	}
	if node.Kind == yaml.MappingNode {
		var bg Background
		if err := node.Decode(&bg); err != nil {
			return err
		}
		b.fill = &bg
		return nil
	}
	return nil
}

func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
