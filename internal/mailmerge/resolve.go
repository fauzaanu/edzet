package mailmerge

import (
	"sort"
	"strings"

	"edzet/internal/docmodel"
	"edzet/internal/spreadsheets"
)

const (
	minExcelDateSerial = 1
	maxExcelDateSerial = 2958466 // exclusive, matching spreadsheets/display.go
)

// ResolveTypedValues resolves each discovered template merge field against
// record using explicit mapping overrides with automatic header fallback.
//
// Values are returned in canonical unformatted form so each token occurrence in
// docmodel/DOCX applies its own format modifier and default fallback without
// double-formatting or multi-occurrence collisions:
//   - Spreadsheet date serials (style.Format == "date" or a date:* modifier)
//     are converted to ISO "YYYY-MM-DD" via spreadsheets.SerialDate.
//   - Numeric cells with a percent:* modifier are scaled to "<pct>%" so
//     docmodel.FormatMergeValue formats any precision cleanly.
//   - Numeric cells with currency:* or number[:N] modifiers pass the raw
//     decimal string via spreadsheets.NumberText so multiple occurrences with
//     different formats (e.g. currency:MVR and number:0) each format cleanly.
//   - Numeric cells without a template format modifier preserve the
//     spreadsheet cell's formatted display text.
//   - Unmapped or empty cells are omitted/empty in values (never pre-populated
//     with field.Default), so each token occurrence falls back to its own
//     default="..." attribute unformatted. Fields with no default are added to
//     missing in document order.
// FieldResolver pre-resolves template MergeFieldInfo entries against a
// dataset's headers once so batch resolution runs in O(fields) per record
// without re-sorting headers or re-normalizing identifiers.
type FieldResolver struct {
	bindings []resolvedField
}

type resolvedField struct {
	name      string
	defVal    string
	fieldFmt  string
	column    string
	hasColumn bool
}

// CompileFieldResolver precomputes the header mapping for fields against
// headers and explicit mapping overrides.
func CompileFieldResolver(headers []string, fields []docmodel.MergeFieldInfo, mapping map[string]string) *FieldResolver {
	sorted := append([]string(nil), headers...)
	sort.Strings(sorted)
	idx := newHeaderIndex(sorted)
	bindings := make([]resolvedField, len(fields))
	for i, field := range fields {
		rf := resolvedField{
			name:     field.Name,
			defVal:   field.Default,
			fieldFmt: strings.ToLower(strings.TrimSpace(field.Format)),
		}
		if col, hasExplicit := lookupExplicitMapping(mapping, field.Name); hasExplicit {
			if col != "" {
				rf.column, rf.hasColumn = idx.matchExactOrFold(col)
			}
		} else {
			rf.column, rf.hasColumn = idx.match(field.Name)
		}
		bindings[i] = rf
	}
	return &FieldResolver{bindings: bindings}
}

// Resolve resolves all precompiled fields against a single record in O(fields).
func (r *FieldResolver) Resolve(record Record) (values map[string]string, missing []string) {
	values = make(map[string]string, len(r.bindings))
	if len(r.bindings) == 0 {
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
	for _, rf := range r.bindings {
		if !rf.hasColumn {
			if rf.defVal == "" {
				markMissing(rf.name)
			}
			continue
		}
		display := record.Values[rf.column]
		rawVal, hasRaw := record.RawValues[rf.column]
		if isEmptyCell(display, rawVal, hasRaw) {
			if rf.defVal == "" {
				markMissing(rf.name)
			}
			continue
		}
		style := record.Styles[rf.column]
		values[rf.name] = canonicalFieldValueLower(display, rawVal, hasRaw, style, rf.fieldFmt)
	}
	return values, missing
}

func ResolveTypedValues(record Record, fields []docmodel.MergeFieldInfo, mapping map[string]string) (values map[string]string, missing []string) {
	values = make(map[string]string, len(fields))
	if len(fields) == 0 {
		return values, nil
	}

	// Build a deterministically ordered header list from record.Values (and
	// RawValues in case a caller populated only RawValues).
	var headers []string
	if len(record.RawValues) == 0 {
		headers = make([]string, 0, len(record.Values))
		for k := range record.Values {
			headers = append(headers, k)
		}
	} else {
		headerSet := make(map[string]struct{}, len(record.Values)+len(record.RawValues))
		for k := range record.Values {
			headerSet[k] = struct{}{}
		}
		for k := range record.RawValues {
			headerSet[k] = struct{}{}
		}
		headers = make([]string, 0, len(headerSet))
		for k := range headerSet {
			headers = append(headers, k)
		}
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

		if col, hasExplicit := lookupExplicitMapping(mapping, field.Name); hasExplicit {
			if col != "" {
				resolvedCol, ok = idx.matchExactOrFold(col)
			}
		} else {
			resolvedCol, ok = idx.match(field.Name)
		}

		if !ok {
			if field.Default == "" {
				markMissing(field.Name)
			}
			continue
		}

		display := record.Values[resolvedCol]
		rawVal, hasRaw := record.RawValues[resolvedCol]

		if isEmptyCell(display, rawVal, hasRaw) {
			if field.Default == "" {
				markMissing(field.Name)
			}
			continue
		}

		style := record.Styles[resolvedCol]
		values[field.Name] = canonicalFieldValue(display, rawVal, hasRaw, style, field.Format)
	}

	return values, missing
}

func isEmptyCell(display string, rawVal spreadsheets.Value, hasRaw bool) bool {
	if strings.TrimSpace(display) != "" {
		return false
	}
	if !hasRaw || rawVal.Kind == spreadsheets.KindEmpty {
		return true
	}
	if rawVal.Kind == spreadsheets.KindText && strings.TrimSpace(rawVal.Text) == "" {
		return true
	}
	return false
}

func canonicalFieldValue(display string, rawVal spreadsheets.Value, hasRaw bool, style spreadsheets.Style, fieldFormat string) string {
	return canonicalFieldValueLower(display, rawVal, hasRaw, style, strings.ToLower(strings.TrimSpace(fieldFormat)))
}

func canonicalFieldValueLower(display string, rawVal spreadsheets.Value, hasRaw bool, style spreadsheets.Style, fieldFmt string) string {
	styleFmt := strings.ToLower(strings.TrimSpace(style.Format))

	if hasRaw && rawVal.Kind == spreadsheets.KindNumber {
		if styleFmt == "date" || strings.HasPrefix(fieldFmt, "date:") {
			if rawVal.Num >= minExcelDateSerial && rawVal.Num < maxExcelDateSerial {
				return spreadsheets.SerialDate(rawVal.Num)
			}
		}
		if strings.HasPrefix(fieldFmt, "percent") {
			return spreadsheets.NumberText(rawVal.Num*100) + "%"
		}
		if fieldFmt != "" {
			return spreadsheets.NumberText(rawVal.Num)
		}
		if display != "" {
			return display
		}
		return spreadsheets.FormatValue(rawVal, style)
	}

	if display != "" {
		return display
	}
	if hasRaw {
		return spreadsheets.FormatValue(rawVal, style)
	}
	return ""
}
