package mailmerge

import (
	"sort"
	"strings"
	"unicode"
)

// Mapping status constants reported by AutoMap.
const (
	MappingMatched  = "matched"
	MappingMapped   = "mapped"
	MappingUnmapped = "unmapped"
)

// FieldMappingStatus describes how a single template field resolved against a
// dataset's column headers.
type FieldMappingStatus struct {
	Field  string `json:"field"`
	Column string `json:"column"`
	Status string `json:"status"` // "matched" | "mapped" | "unmapped"
	Sample string `json:"sample,omitempty"`
}

// AutoMap matches template fields to dataset headers using explicit overrides
// first, followed by automatic matching (exact -> case-insensitive trimmed ->
// normalized identifier match). It returns per-field mapping statuses in the
// order of fields, plus unused headers in their original order.
func AutoMap(fields []string, headers []string, explicit map[string]string) ([]FieldMappingStatus, []string) {
	statuses := make([]FieldMappingStatus, len(fields))
	used := make(map[string]bool, len(fields))

	for i, field := range fields {
		status := FieldMappingStatus{
			Field:  field,
			Status: MappingUnmapped,
		}

		if col, hasExplicit := lookupExplicitMapping(explicit, field); hasExplicit {
			if col != "" {
				if resolved, ok := matchHeaderExactOrFold(col, headers); ok {
					status.Column = resolved
					status.Status = MappingMapped
					used[resolved] = true
				}
			}
			statuses[i] = status
			continue
		}

		if resolved, ok := matchHeader(field, headers); ok {
			status.Column = resolved
			status.Status = MappingMatched
			used[resolved] = true
		}
		statuses[i] = status
	}

	var unused []string
	for _, h := range headers {
		if !used[h] {
			unused = append(unused, h)
		}
	}
	return statuses, unused
}

// ResolveRecordValues resolves each template field against a record using
// mapping (field -> column header). Fields without an explicit entry fall back
// to automatic header matching against record.Values. Missing or empty values
// are reported in the returned missing slice in field order.
func ResolveRecordValues(record Record, fields []string, mapping map[string]string) (values map[string]string, missing []string) {
	values = make(map[string]string, len(fields))
	if len(fields) == 0 {
		return values, nil
	}

	// Build a deterministically ordered header list from record.Values so
	// case-insensitive and normalized fallback lookups are always stable.
	headers := make([]string, 0, len(record.Values))
	for k := range record.Values {
		headers = append(headers, k)
	}
	sort.Strings(headers)

	seenMissing := make(map[string]bool)
	markMissing := func(field string) {
		if !seenMissing[field] {
			seenMissing[field] = true
			missing = append(missing, field)
		}
	}

	for _, field := range fields {
		var resolvedCol string
		var ok bool

		if col, hasExplicit := lookupExplicitMapping(mapping, field); hasExplicit {
			if col != "" {
				resolvedCol, ok = matchHeaderExactOrFold(col, headers)
			}
		} else {
			resolvedCol, ok = matchHeader(field, headers)
		}

		if !ok {
			values[field] = ""
			markMissing(field)
			continue
		}

		val := record.Values[resolvedCol]
		values[field] = val
		if strings.TrimSpace(val) == "" {
			markMissing(field)
		}
	}

	return values, missing
}

// lookupExplicitMapping finds an explicit mapping entry for field, trying
// exact key lookup first and trimmed key fallback second.
func lookupExplicitMapping(explicit map[string]string, field string) (string, bool) {
	if len(explicit) == 0 {
		return "", false
	}
	if col, ok := explicit[field]; ok {
		return strings.TrimSpace(col), true
	}
	trimmed := strings.TrimSpace(field)
	if trimmed != field {
		if col, ok := explicit[trimmed]; ok {
			return strings.TrimSpace(col), true
		}
	}
	return "", false
}

// matchHeader resolves target against headers using the 3-tier priority:
// 1. exact match
// 2. case-insensitive trimmed match
// 3. normalized identifier match (collapsing spaces, '-', '_', punctuation)
func matchHeader(target string, headers []string) (string, bool) {
	if col, ok := matchHeaderExactOrFold(target, headers); ok {
		return col, true
	}
	normTarget := normalizeIdentifier(target)
	if normTarget == "" {
		return "", false
	}
	for _, h := range headers {
		if normalizeIdentifier(h) == normTarget {
			return h, true
		}
	}
	return "", false
}

func matchHeaderExactOrFold(target string, headers []string) (string, bool) {
	if target == "" {
		return "", false
	}
	for _, h := range headers {
		if h == target {
			return h, true
		}
	}
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return "", false
	}
	for _, h := range headers {
		if strings.EqualFold(strings.TrimSpace(h), trimmed) {
			return h, true
		}
	}
	return "", false
}

// normalizeIdentifier collapses whitespace, hyphens, underscores, and
// punctuation while keeping letters, digits, and Unicode combining marks
// (such as Thaana fili vowel signs) in lowercase form.
func normalizeIdentifier(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}
