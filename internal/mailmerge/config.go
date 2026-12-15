// Package mailmerge holds Edzet's pure mail-merge domain logic: configuration,
// workbook and delimited dataset loading, template field auto-mapping, and
// cross-platform safe output filename rendering. It has no storage, app,
// desktop, or transport dependencies.
package mailmerge

import (
	"fmt"
	"strings"

	"edzet/internal/spreadsheets"
)

const (
	// FrontmatterNamespace is the key under document frontmatter (meta.merge)
	// used to store a template's mail-merge configuration.
	FrontmatterNamespace = "merge"

	// MaxRecords is the default safety cap on records produced by a merge run.
	MaxRecords = 1000

	// HardMaxRecords is the upper bound a caller may request via LoadOptions.
	HardMaxRecords = 10000

	// MaxGroupItems bounds how many rows can be collected into one grouped record.
	MaxGroupItems = 500
)

// SourceKind values identify where merge data is loaded from.
const (
	SourceSpreadsheet = "spreadsheet"
	SourceExternal    = "external"
)

// OutputMode values control how merged outputs are packaged.
const (
	OutputCombined = "combined"
	OutputFolder   = "folder"
	OutputZIP      = "zip"
)

// MissingPolicy values control how missing template field values are handled.
const (
	MissingWarn    = "warn"
	MissingEmpty   = "empty"
	MissingSkipRow = "skip_row"
	MissingError   = "error"
)

// Config describes a document template's mail-merge setup. It is stored under
// frontmatter's meta.merge namespace and passed across UI and service layers.
type Config struct {
	SourceKind      string            `json:"sourceKind,omitempty" yaml:"source_kind,omitempty"`
	SpreadsheetID   string            `json:"spreadsheetId,omitempty" yaml:"spreadsheet_id,omitempty"`
	Sheet           string            `json:"sheet,omitempty" yaml:"sheet,omitempty"`
	HeaderRow       int               `json:"headerRow,omitempty" yaml:"header_row,omitempty"`
	Mapping         map[string]string `json:"mapping,omitempty" yaml:"mapping,omitempty"`
	FilenamePattern string            `json:"filenamePattern,omitempty" yaml:"filename_pattern,omitempty"`
	OutputMode      string            `json:"outputMode,omitempty" yaml:"output_mode,omitempty"`
	OnMissing       string            `json:"onMissing,omitempty" yaml:"on_missing,omitempty"`
	RowStart        int               `json:"rowStart,omitempty" yaml:"row_start,omitempty"`
	RowEnd          int               `json:"rowEnd,omitempty" yaml:"row_end,omitempty"`
	FilterColumn    string            `json:"filterColumn,omitempty" yaml:"filter_column,omitempty"`
	FilterValue     string            `json:"filterValue,omitempty" yaml:"filter_value,omitempty"`
	GroupBy         string            `json:"groupBy,omitempty" yaml:"group_by,omitempty"`
}

// NormalizeConfig returns a cleaned copy of cfg with default values filled in
// for omitted fields and whitespace trimmed from string fields. Invalid
// negative row numbers are preserved so ValidateConfig can reject them.
func NormalizeConfig(cfg Config) Config {
	out := Config{
		SourceKind:      strings.ToLower(strings.TrimSpace(cfg.SourceKind)),
		SpreadsheetID:   strings.TrimSpace(cfg.SpreadsheetID),
		Sheet:           strings.TrimSpace(cfg.Sheet),
		HeaderRow:       cfg.HeaderRow,
		FilenamePattern: strings.TrimSpace(cfg.FilenamePattern),
		OutputMode:      strings.ToLower(strings.TrimSpace(cfg.OutputMode)),
		OnMissing:       strings.ToLower(strings.TrimSpace(cfg.OnMissing)),
		RowStart:        cfg.RowStart,
		RowEnd:          cfg.RowEnd,
		FilterColumn:    strings.TrimSpace(cfg.FilterColumn),
		FilterValue:     strings.TrimSpace(cfg.FilterValue),
		GroupBy:         strings.TrimSpace(cfg.GroupBy),
	}

	if out.SourceKind == "" && out.SpreadsheetID != "" {
		out.SourceKind = SourceSpreadsheet
	}
	if out.HeaderRow == 0 {
		out.HeaderRow = 1
	}
	if out.OutputMode == "" {
		out.OutputMode = OutputCombined
	}
	if out.OnMissing == "" {
		out.OnMissing = MissingWarn
	}

	if len(cfg.Mapping) > 0 {
		mapping := make(map[string]string, len(cfg.Mapping))
		for k, v := range cfg.Mapping {
			key := strings.TrimSpace(k)
			if key == "" {
				continue
			}
			mapping[key] = strings.TrimSpace(v)
		}
		if len(mapping) > 0 {
			out.Mapping = mapping
		}
	}

	return out
}

// ValidateConfig checks cfg for invalid enum values, row bounds, and
// inconsistent options. Zero values for optional fields are treated as their
// defaults.
func ValidateConfig(cfg Config) error {
	sourceKind := strings.ToLower(strings.TrimSpace(cfg.SourceKind))
	spreadsheetID := strings.TrimSpace(cfg.SpreadsheetID)
	switch sourceKind {
	case "":
		// Optional when unspecified or bound dynamically.
	case SourceSpreadsheet:
		if spreadsheetID == "" {
			return fmt.Errorf("spreadsheetId is required when sourceKind is %q", SourceSpreadsheet)
		}
	case SourceExternal:
		// External files do not require a spreadsheet ID.
	default:
		return fmt.Errorf("invalid sourceKind %q (expected %q or %q)", cfg.SourceKind, SourceSpreadsheet, SourceExternal)
	}

	outputMode := strings.ToLower(strings.TrimSpace(cfg.OutputMode))
	switch outputMode {
	case "", OutputCombined, OutputFolder, OutputZIP:
	default:
		return fmt.Errorf("invalid outputMode %q (expected %q, %q, or %q)", cfg.OutputMode, OutputCombined, OutputFolder, OutputZIP)
	}

	onMissing := strings.ToLower(strings.TrimSpace(cfg.OnMissing))
	switch onMissing {
	case "", MissingWarn, MissingEmpty, MissingSkipRow, MissingError:
	default:
		return fmt.Errorf("invalid onMissing %q (expected %q, %q, %q, or %q)", cfg.OnMissing, MissingWarn, MissingEmpty, MissingSkipRow, MissingError)
	}

	headerRow := cfg.HeaderRow
	if headerRow == 0 {
		headerRow = 1
	}
	if err := validateRowBounds(headerRow, cfg.RowStart, cfg.RowEnd); err != nil {
		return err
	}

	if strings.TrimSpace(cfg.FilterValue) != "" && strings.TrimSpace(cfg.FilterColumn) == "" {
		return fmt.Errorf("filterValue requires filterColumn to be set")
	}

	return nil
}

func validateRowBounds(headerRow, rowStart, rowEnd int) error {
	if headerRow < 1 || headerRow > spreadsheets.MaxRows {
		return fmt.Errorf("headerRow %d must be between 1 and %d", headerRow, spreadsheets.MaxRows)
	}
	if rowStart < 0 || rowStart > spreadsheets.MaxRows {
		return fmt.Errorf("rowStart %d must be between 0 and %d", rowStart, spreadsheets.MaxRows)
	}
	if rowEnd < 0 || rowEnd > spreadsheets.MaxRows {
		return fmt.Errorf("rowEnd %d must be between 0 and %d", rowEnd, spreadsheets.MaxRows)
	}
	if rowStart > 0 && rowStart <= headerRow {
		return fmt.Errorf("rowStart %d must be greater than headerRow %d", rowStart, headerRow)
	}
	if rowEnd > 0 && rowEnd <= headerRow {
		return fmt.Errorf("rowEnd %d must be greater than headerRow %d", rowEnd, headerRow)
	}
	if rowStart > 0 && rowEnd > 0 && rowEnd < rowStart {
		return fmt.Errorf("rowEnd %d must be greater than or equal to rowStart %d", rowEnd, rowStart)
	}
	return nil
}
