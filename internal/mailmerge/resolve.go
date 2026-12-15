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
// When a field specifies a Format modifier (such as currency:MVR, number:2,
// percent:1, date:dv, date:long, or date:iso):
//   - Numeric RawValues (spreadsheets.KindNumber) are formatted via
//     spreadsheets.FormatNumberWithSpec, or converted via spreadsheets.SerialDate
//     and docmodel.FormatDate for date:* specs.
//   - All other values are formatted via docmodel.FormatMergeValue.
//
// When a field is unmapped or its cell is empty, field.Default is used if set;
// otherwise the field name is added to missing in document order.
func ResolveTypedValues(record Record, fields []docmodel.MergeFieldInfo, mapping map[string]string) (values map[string]string, missing []string) {
	values = make(map[string]string, len(fields))
	if len(fields) == 0 {
		return values, nil
	}

	// Build a deterministically ordered header list from record.Values (and
	// RawValues in case a caller populated only RawValues).
	headerSet := make(map[string]bool, len(record.Values)+len(record.RawValues))
	for k := range record.Values {
		headerSet[k] = true
	}
	for k := range record.RawValues {
		headerSet[k] = true
	}
	headers := make([]string, 0, len(headerSet))
	for k := range headerSet {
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

		if col, hasExplicit := lookupExplicitMapping(mapping, field.Name); hasExplicit {
			if col != "" {
				resolvedCol, ok = matchHeaderExactOrFold(col, headers)
			}
		} else {
			resolvedCol, ok = matchHeader(field.Name, headers)
		}

		if !ok {
			if field.Default != "" {
				values[field.Name] = field.Default
			} else {
				values[field.Name] = ""
				markMissing(field.Name)
			}
			continue
		}

		display := record.Values[resolvedCol]
		rawVal, hasRaw := record.RawValues[resolvedCol]

		if isEmptyCell(display, rawVal, hasRaw) {
			if field.Default != "" {
				values[field.Name] = field.Default
			} else {
				values[field.Name] = ""
				markMissing(field.Name)
			}
			continue
		}

		if field.Format == "" {
			if display != "" {
				values[field.Name] = display
			} else if hasRaw {
				values[field.Name] = spreadsheets.FormatValue(rawVal, record.Styles[resolvedCol])
			} else {
				values[field.Name] = ""
			}
			continue
		}

		values[field.Name] = formatFieldValue(display, rawVal, hasRaw, field.Format)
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

func formatFieldValue(display string, rawVal spreadsheets.Value, hasRaw bool, formatSpec string) string {
	spec := strings.TrimSpace(formatSpec)
	if spec == "" {
		return display
	}
	lower := strings.ToLower(spec)
	if hasRaw && rawVal.Kind == spreadsheets.KindNumber {
		if strings.HasPrefix(lower, "date:") {
			dateFmt := strings.TrimSpace(lower[len("date:"):])
			if rawVal.Num >= minExcelDateSerial && rawVal.Num < maxExcelDateSerial {
				iso := spreadsheets.SerialDate(rawVal.Num)
				if formatted := docmodel.FormatDate(iso, dateFmt); formatted != "" {
					return formatted
				}
			}
		} else if formatted, ok := spreadsheets.FormatNumberWithSpec(rawVal.Num, spec); ok {
			return formatted
		}
	}
	if display == "" && hasRaw {
		display = rawVal.String()
	}
	return docmodel.FormatMergeValue(display, spec)
}
