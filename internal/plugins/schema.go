package plugins

import (
	"encoding/json"
	"fmt"
	"math"
	"unicode/utf8"
)

// ValidateToolInput validates args against a JSON Schema subset (type, required,
// properties, enum, minimum, maximum, minLength, maxLength, additionalProperties,
// nested objects and array items).
func ValidateToolInput(schema map[string]any, args map[string]any) error {
	if len(schema) == 0 {
		return nil
	}
	if args == nil {
		args = map[string]any{}
	}
	return validateValue("", schema, args)
}

func validateValue(path string, schema map[string]any, value any) error {
	if len(schema) == 0 {
		return nil
	}
	label := path
	if label == "" {
		label = "arguments"
	}

	if expectedType, ok := schema["type"].(string); ok && expectedType != "" {
		if !matchesType(expectedType, value) {
			return invalid("%s must be of type %s", label, expectedType)
		}
	}

	if rawEnum, ok := schema["enum"].([]any); ok && len(rawEnum) > 0 {
		matched := false
		for _, candidate := range rawEnum {
			if jsonEqual(value, candidate) {
				matched = true
				break
			}
		}
		if !matched {
			return invalid("%s must be one of the allowed enum values", label)
		}
	}

	switch v := value.(type) {
	case string:
		runeLen := utf8.RuneCountInString(v)
		if minLen, ok := asFloat(schema["minLength"]); ok && float64(runeLen) < minLen {
			return invalid("%s must be at least %d characters", label, int(minLen))
		}
		if maxLen, ok := asFloat(schema["maxLength"]); ok && float64(runeLen) > maxLen {
			return invalid("%s must be at most %d characters", label, int(maxLen))
		}
	case float64, float32, int, int64, int32, uint, uint64, json.Number:
		num, ok := asFloat(v)
		if ok {
			if minVal, hasMin := asFloat(schema["minimum"]); hasMin && num < minVal {
				return invalid("%s must be >= %v", label, minVal)
			}
			if maxVal, hasMax := asFloat(schema["maximum"]); hasMax && num > maxVal {
				return invalid("%s must be <= %v", label, maxVal)
			}
		}
	case map[string]any:
		if reqRaw, ok := schema["required"]; ok {
			for _, reqName := range toStringSlice(reqRaw) {
				if _, exists := v[reqName]; !exists {
					return invalid("missing required property %q", joinPath(path, reqName))
				}
			}
		}
		props, _ := schema["properties"].(map[string]any)
		if addProps, ok := schema["additionalProperties"].(bool); ok && !addProps {
			for k := range v {
				if _, declared := props[k]; !declared {
					return invalid("unexpected property %q", joinPath(path, k))
				}
			}
		}
		for k, propSchemaRaw := range props {
			val, exists := v[k]
			if !exists {
				continue
			}
			propSchema, ok := propSchemaRaw.(map[string]any)
			if !ok {
				continue
			}
			if err := validateValue(joinPath(path, k), propSchema, val); err != nil {
				return err
			}
		}
	case []any:
		if itemSchema, ok := schema["items"].(map[string]any); ok {
			for i, item := range v {
				itemPath := fmt.Sprintf("%s[%d]", label, i)
				if err := validateValue(itemPath, itemSchema, item); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func joinPath(base, key string) string {
	if base == "" {
		return key
	}
	return base + "." + key
}

func matchesType(expected string, value any) bool {
	switch expected {
	case "null":
		return value == nil
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		_, ok := asFloat(value)
		return ok
	case "integer":
		num, ok := asFloat(value)
		return ok && math.Trunc(num) == num
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	default:
		return true
	}
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func toStringSlice(raw any) []string {
	switch s := raw.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}

func jsonEqual(a, b any) bool {
	if fa, okA := asFloat(a); okA {
		if fb, okB := asFloat(b); okB {
			return fa == fb
		}
	}
	ba, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(ba) == string(bb)
}
