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

// WarningSet collects unique warning strings in O(1) amortized time per item,
// preserving deterministic first-seen ordering.
type WarningSet struct {
	seen map[string]struct{}
	list []string
}

// Add appends msg if non-empty and not already present.
func (w *WarningSet) Add(msg string) {
	if msg == "" {
		return
	}
	if w.seen == nil {
		w.seen = make(map[string]struct{})
	}
	if _, ok := w.seen[msg]; ok {
		return
	}
	w.seen[msg] = struct{}{}
	w.list = append(w.list, msg)
}

// AddAll appends all non-empty unseen messages in order.
func (w *WarningSet) AddAll(msgs ...string) {
	for _, m := range msgs {
		w.Add(m)
	}
}

// List returns the collected unique warnings in insertion order.
func (w *WarningSet) List() []string {
	return w.list
}

// headerIndex pre-indexes a header list for O(1) exact, case-folded, and
// lazily-built normalized identifier lookups, preserving first-match tie
// breaking in the given header order.
type headerIndex struct {
	headers []string
	exact   map[string]string
	folded  map[string]string
	norm    map[string]string
}

func newHeaderIndex(headers []string) *headerIndex {
	idx := &headerIndex{
		headers: headers,
		exact:   make(map[string]string, len(headers)),
		folded:  make(map[string]string, len(headers)),
	}
	for _, h := range headers {
		if _, exists := idx.exact[h]; !exists {
			idx.exact[h] = h
		}
		folded := strings.ToLower(strings.TrimSpace(h))
		if folded != "" {
			if _, exists := idx.folded[folded]; !exists {
				idx.folded[folded] = h
			}
		}
	}
	return idx
}

func (idx *headerIndex) matchExactOrFold(target string) (string, bool) {
	if target == "" {
		return "", false
	}
	if col, ok := idx.exact[target]; ok {
		return col, true
	}
	trimmed := strings.ToLower(strings.TrimSpace(target))
	if trimmed == "" {
		return "", false
	}
	col, ok := idx.folded[trimmed]
	return col, ok
}

func (idx *headerIndex) match(target string) (string, bool) {
	if col, ok := idx.matchExactOrFold(target); ok {
		return col, true
	}
	normTarget := normalizeIdentifier(target)
	if normTarget == "" {
		return "", false
	}
	if idx.norm == nil {
		idx.norm = make(map[string]string, len(idx.headers))
		for _, h := range idx.headers {
			if n := normalizeIdentifier(h); n != "" {
				if _, exists := idx.norm[n]; !exists {
					idx.norm[n] = h
				}
			}
		}
	}
	col, ok := idx.norm[normTarget]
	return col, ok
}

// AutoMap matches template fields to dataset headers using explicit overrides
// first, followed by automatic matching (exact -> case-insensitive trimmed ->
// normalized identifier match). It returns per-field mapping statuses in the
// order of fields, plus unused headers in their original order.
func AutoMap(fields []string, headers []string, explicit map[string]string) ([]FieldMappingStatus, []string) {
	statuses := make([]FieldMappingStatus, len(fields))
	used := make(map[string]bool, len(fields))
	idx := newHeaderIndex(headers)

	for i, field := range fields {
		status := FieldMappingStatus{
			Field:  field,
			Status: MappingUnmapped,
		}

		if col, hasExplicit := lookupExplicitMapping(explicit, field); hasExplicit {
			if col != "" {
				if resolved, ok := idx.matchExactOrFold(col); ok {
					status.Column = resolved
					status.Status = MappingMapped
					used[resolved] = true
				}
			}
			statuses[i] = status
			continue
		}

		if resolved, ok := idx.match(field); ok {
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

// RecordResolver pre-resolves string field names to dataset column keys once
// so per-record value lookup runs in O(fields) without header sorting.
type RecordResolver struct {
	fields  []string
	columns []string
	mapped  []bool
}

// CompileRecordResolver resolves fields against sorted headers once for batch use.
func CompileRecordResolver(headers []string, fields []string, mapping map[string]string) *RecordResolver {
	sorted := append([]string(nil), headers...)
	sort.Strings(sorted)
	idx := newHeaderIndex(sorted)
	r := &RecordResolver{
		fields:  append([]string(nil), fields...),
		columns: make([]string, len(fields)),
		mapped:  make([]bool, len(fields)),
	}
	for i, field := range fields {
		if col, hasExplicit := lookupExplicitMapping(mapping, field); hasExplicit {
			if col != "" {
				r.columns[i], r.mapped[i] = idx.matchExactOrFold(col)
			}
		} else {
			r.columns[i], r.mapped[i] = idx.match(field)
		}
	}
	return r
}

// Resolve resolves all compiled fields against a single record in O(fields).
func (r *RecordResolver) Resolve(record Record) (values map[string]string, missing []string) {
	values = make(map[string]string, len(r.fields))
	if len(r.fields) == 0 {
		return values, nil
	}
	var seenMissing map[string]bool
	markMissing := func(field string) {
		if seenMissing == nil {
			seenMissing = make(map[string]bool)
		}
		if !seenMissing[field] {
			seenMissing[field] = true
			missing = append(missing, field)
		}
	}
	for i, field := range r.fields {
		if !r.mapped[i] {
			values[field] = ""
			markMissing(field)
			continue
		}
		val := record.Values[r.columns[i]]
		values[field] = val
		if strings.TrimSpace(val) == "" {
			markMissing(field)
		}
	}
	return values, missing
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
	idx := newHeaderIndex(headers)

	var seenMissing map[string]bool
	markMissing := func(field string) {
		if seenMissing == nil {
			seenMissing = make(map[string]bool)
		}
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
				resolvedCol, ok = idx.matchExactOrFold(col)
			}
		} else {
			resolvedCol, ok = idx.match(field)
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
