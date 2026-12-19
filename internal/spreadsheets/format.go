package spreadsheets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FrontmatterKey is the YAML frontmatter key that holds workbook metadata in
// a spreadsheet's .edzet file. The file's Markdown body holds the cells.
const FrontmatterKey = "workbook"

// storedPrefix starts the one-line metadata header of a stored workbook body.
// The database keeps a spreadsheet as this header plus the file body, so a
// workbook is one text value; vault sync moves the header to frontmatter.
const storedPrefix = "<!-- edzet:workbook "

// Meta is the workbook metadata kept in frontmatter. Unknown keys at the
// workbook and sheet level survive in Extra.
type Meta struct {
	Active      int                     `yaml:"active,omitempty"`
	Date1904    bool                    `yaml:"date1904,omitempty"`
	ScriptCache map[string]ScriptResult `yaml:"script_cache,omitempty"`
	Sheets      []SheetMeta             `yaml:"sheets,omitempty"`
	Extra       map[string]any          `yaml:",inline"`
}

type SheetMeta struct {
	Analyses    []AnalysisSpec   `yaml:"analyses,omitempty"`
	Dashboards  []DashboardSpec  `yaml:"dashboards,omitempty"`
	Stories     []StorySpec      `yaml:"stories,omitempty"`
	Name        string           `yaml:"name"`
	RTL         bool             `yaml:"rtl,omitempty"`
	Cols        map[string]int   `yaml:"cols,omitempty"`
	Rows        map[string]int   `yaml:"rows,omitempty"`
	Freeze      *Freeze          `yaml:"freeze,omitempty"`
	Styles      map[string]Style `yaml:"styles,omitempty"`
	Validation  []Validation     `yaml:"validation,omitempty"`
	Conditional []Conditional    `yaml:"conditional,omitempty"`
	Charts      []Chart          `yaml:"charts,omitempty"`
	Print       *Print           `yaml:"print,omitempty"`
	Extra       map[string]any   `yaml:",inline"`
}

// Encode splits a workbook into frontmatter metadata and the plain-text body:
// a "## Sheet" heading per sheet followed by one "A1<TAB>value" line per
// non-empty cell in row order. Backslash, tab and line breaks in a value are
// escaped as \\, \t, \n and \r.
func Encode(w *Workbook) (Meta, string) {
	meta := Meta{Active: w.Active, Date1904: w.Date1904, ScriptCache: cloneScriptCache(w.ScriptCache), Sheets: make([]SheetMeta, 0, len(w.Sheets)), Extra: w.Extra}
	var body strings.Builder
	for i, sheet := range w.Sheets {
		meta.Sheets = append(meta.Sheets, sheetMetaOf(sheet))
		if i > 0 {
			body.WriteByte('\n')
		}
		body.WriteString("## ")
		body.WriteString(sheet.Name)
		body.WriteString("\n\n")
		for _, ref := range SortedRefs(sheet.Cells) {
			value := sheet.Cells[ref]
			if value == "" {
				continue
			}
			body.WriteString(ref)
			body.WriteByte('\t')
			body.WriteString(escapeValue(value))
			body.WriteByte('\n')
		}
	}
	return meta, body.String()
}

func sheetMetaOf(sheet *Sheet) SheetMeta {
	item := SheetMeta{
		Name: sheet.Name, RTL: sheet.RTL, Cols: sheet.Cols, Rows: sheet.Rows, Styles: sheet.Styles,
		Validation: sheet.Validation, Conditional: sheet.Conditional, Charts: sheet.Charts,
		Analyses: sheet.Analyses, Dashboards: sheet.Dashboards, Stories: sheet.Stories, Extra: sheet.Extra,
	}
	if sheet.Freeze != (Freeze{}) {
		freeze := sheet.Freeze
		item.Freeze = &freeze
	}
	if sheet.Print != (Print{}) {
		printCfg := sheet.Print
		item.Print = &printCfg
	}
	return item
}

func isCanonicalCellRef(ref string, absCol, absRow bool) bool {
	if absCol || absRow {
		return false
	}
	for i := 0; i < len(ref); i++ {
		if ref[i] >= 'a' && ref[i] <= 'z' {
			return false
		}
	}
	return true
}

// StoredValidated normalizes, validates, and renders w as stored workbook text
// in a single pass over each sheet's cells (parsing each cell reference once).
func StoredValidated(w *Workbook) (string, error) {
	if len(w.Sheets) == 0 {
		return "", fmt.Errorf("a workbook needs at least one sheet")
	}
	if len(w.Sheets) > MaxSheets {
		return "", fmt.Errorf("a workbook holds at most %d sheets", MaxSheets)
	}
	for i, sheet := range w.Sheets {
		if sheet == nil {
			return "", fmt.Errorf("sheet %d is missing", i+1)
		}
		migrateCharts(sheet)
		if err := w.ValidateSheetName(sheet.Name, i); err != nil {
			return "", err
		}
		if err := validateSheetAnalyses(sheet); err != nil {
			return "", err
		}
		if err := validateSheetCharts(sheet); err != nil {
			return "", fmt.Errorf("%s: %w", sheet.Name, err)
		}
		if err := validateSheetDashboards(sheet); err != nil {
			return "", fmt.Errorf("%s: %w", sheet.Name, err)
		}
		if err := validateSheetStories(sheet); err != nil {
			return "", fmt.Errorf("%s: %w", sheet.Name, err)
		}
	}
	if w.Active < 0 || w.Active >= len(w.Sheets) {
		w.Active = 0
	}

	type cellEntry struct {
		ref   string
		cell  Cell
		value string
	}

	meta := Meta{Active: w.Active, Date1904: w.Date1904, ScriptCache: cloneScriptCache(w.ScriptCache), Sheets: make([]SheetMeta, 0, len(w.Sheets)), Extra: w.Extra}
	var body strings.Builder
	for i, sheet := range w.Sheets {
		items := make([]cellEntry, 0, len(sheet.Cells))
		dirty := false
		for ref, value := range sheet.Cells {
			if value == "" {
				dirty = true
				continue
			}
			cell, absCol, absRow, ok := parseCellRef(ref)
			if !ok {
				return "", fmt.Errorf("%s: invalid cell reference %q", sheet.Name, ref)
			}
			if !utf8.ValidString(value) {
				return "", fmt.Errorf("%s!%s: expected UTF-8 text", sheet.Name, ref)
			}
			if len(value) > MaxCellText && (len(value) > MaxCellText*4 || utf8.RuneCountInString(value) > MaxCellText) {
				return "", fmt.Errorf("%s!%s: a cell holds at most %d characters", sheet.Name, ref, MaxCellText)
			}
			if !isCanonicalCellRef(ref, absCol, absRow) {
				dirty = true
				ref = cell.String()
			}
			items = append(items, cellEntry{ref: ref, cell: cell, value: value})
		}
		if dirty {
			cells := make(map[string]string, len(items))
			for _, it := range items {
				cells[it.ref] = it.value
			}
			sheet.Cells = cells
			if len(cells) != len(items) {
				items = items[:0]
				for ref, value := range cells {
					cell, _, _, _ := parseCellRef(ref)
					items = append(items, cellEntry{ref: ref, cell: cell, value: value})
				}
			}
		} else if sheet.Cells == nil {
			sheet.Cells = map[string]string{}
		}
		sort.Slice(items, func(a, b int) bool {
			ca, cb := items[a].cell, items[b].cell
			if ca.Row != cb.Row {
				return ca.Row < cb.Row
			}
			return ca.Col < cb.Col
		})

		meta.Sheets = append(meta.Sheets, sheetMetaOf(sheet))
		if i > 0 {
			body.WriteByte('\n')
		}
		body.WriteString("## ")
		body.WriteString(sheet.Name)
		body.WriteString("\n\n")
		for _, it := range items {
			body.WriteString(it.ref)
			body.WriteByte('\t')
			body.WriteString(escapeValue(it.value))
			body.WriteByte('\n')
		}
	}
	return JoinStored(meta, body.String())
}

// Decode rebuilds a workbook from frontmatter metadata and a body. Sheet
// metadata is matched to a heading by name, then by position. Lines that are
// not cells are kept in the workbook's "unparsed" metadata so nothing is lost.
func Decode(meta Meta, body string) *Workbook {
	var blocks []*block
	var unparsed []string
	rest := body
	for {
		var line string
		var more bool
		line, rest, more = strings.Cut(rest, "\n")
		line = strings.TrimSuffix(line, "\r")
		if name, ok := strings.CutPrefix(line, "## "); ok {
			blocks = append(blocks, &block{name: strings.TrimSpace(name), cells: map[string]string{}})
		} else if strings.TrimSpace(line) != "" {
			ref, value, ok := strings.Cut(line, "\t")
			cell, absCol, absRow, valid := parseCellRef(ref)
			if !ok || !valid {
				unparsed = append(unparsed, line)
			} else {
				if len(blocks) == 0 {
					blocks = append(blocks, &block{name: "", cells: map[string]string{}})
				}
				if value = unescapeValue(value); value != "" {
					key := ref
					if !isCanonicalCellRef(ref, absCol, absRow) {
						key = cell.String()
					}
					blocks[len(blocks)-1].cells[key] = value
				}
			}
		}
		if !more {
			break
		}
	}
	if len(blocks) == 0 {
		for _, item := range meta.Sheets {
			blocks = append(blocks, &block{name: item.Name, cells: map[string]string{}})
		}
	}
	if len(blocks) == 0 {
		blocks = append(blocks, &block{name: "Sheet1", cells: map[string]string{}})
	}
	w := &Workbook{Active: meta.Active, Date1904: meta.Date1904, ScriptCache: cloneScriptCache(meta.ScriptCache), Extra: meta.Extra}
	used := map[int]bool{}
	names := map[string]bool{}
	for i, item := range blocks {
		found := -1
		for j, candidate := range meta.Sheets {
			if !used[j] && item.name != "" && candidate.Name == item.name {
				found = j
				break
			}
		}
		if found < 0 && i < len(meta.Sheets) && !used[i] && !headingNamed(blocks, meta.Sheets[i].Name) {
			found = i
		}
		sheet := &Sheet{Name: item.name, Cells: item.cells}
		if found >= 0 {
			used[found] = true
			m := meta.Sheets[found]
			if sheet.Name == "" {
				sheet.Name = m.Name
			}
			sheet.RTL, sheet.Cols, sheet.Rows, sheet.Styles = m.RTL, m.Cols, m.Rows, m.Styles
			sheet.Analyses = m.Analyses
			sheet.Dashboards = m.Dashboards
			sheet.Stories = m.Stories
			sheet.Validation, sheet.Conditional, sheet.Charts, sheet.Extra = m.Validation, m.Conditional, m.Charts, m.Extra
			if m.Freeze != nil {
				sheet.Freeze = *m.Freeze
			}
			if m.Print != nil {
				sheet.Print = *m.Print
			}
		}
		migrateCharts(sheet)
		sheet.Name = uniqueSheetName(sheet.Name, names, i)
		w.Sheets = append(w.Sheets, sheet)
	}
	if len(unparsed) > 0 {
		extra := map[string]any{}
		for key, value := range w.Extra {
			extra[key] = value
		}
		if previous, ok := extra["unparsed"].([]any); ok {
			for _, line := range previous {
				if text, ok := line.(string); ok {
					unparsed = append([]string{text}, unparsed...)
				}
			}
		}
		extra["unparsed"] = unparsed
		w.Extra = extra
	}
	if w.Active < 0 || w.Active >= len(w.Sheets) {
		w.Active = 0
	}
	return w
}

type block struct {
	name  string
	cells map[string]string
}

func headingNamed(blocks []*block, name string) bool {
	for _, item := range blocks {
		if item.name == name {
			return true
		}
	}
	return false
}

func uniqueSheetName(name string, taken map[string]bool, index int) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune("\r\n\t[]*?/\\:", r) {
			return ' '
		}
		return r
	}, strings.Trim(strings.TrimSpace(name), "'"))
	if name == "" {
		name = "Sheet" + strconv.Itoa(index+1)
	}
	base := name
	for n := 2; taken[strings.ToLower(name)]; n++ {
		name = base + " " + strconv.Itoa(n)
	}
	taken[strings.ToLower(name)] = true
	return name
}

// SortedRefs orders cell references by row, then column.
func SortedRefs(cells map[string]string) []string {
	type keyed struct {
		ref  string
		cell Cell
	}
	items := make([]keyed, 0, len(cells))
	for ref := range cells {
		cell, err := ParseCell(ref)
		if err != nil {
			cell = Cell{Row: MaxRows, Col: MaxColumns}
		}
		items = append(items, keyed{ref, cell})
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i].cell, items[j].cell
		if a.Row != b.Row {
			return a.Row < b.Row
		}
		if a.Col != b.Col {
			return a.Col < b.Col
		}
		return items[i].ref < items[j].ref
	})
	refs := make([]string, len(items))
	for i, item := range items {
		refs[i] = item.ref
	}
	return refs
}

var cellValueEscaper = strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)

func escapeValue(value string) string {
	if !strings.ContainsAny(value, "\\\t\n\r") {
		return value
	}
	return cellValueEscaper.Replace(value)
}

func unescapeValue(value string) string {
	if !strings.Contains(value, `\`) {
		return value
	}
	var out strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' || i+1 == len(value) {
			out.WriteByte(value[i])
			continue
		}
		i++
		switch value[i] {
		case 'n':
			out.WriteByte('\n')
		case 't':
			out.WriteByte('\t')
		case 'r':
			out.WriteByte('\r')
		default:
			out.WriteByte(value[i])
		}
	}
	return out.String()
}

// Stored renders a workbook as the single text value the database keeps.
func Stored(w *Workbook) (string, error) {
	meta, body := Encode(w)
	return JoinStored(meta, body)
}

// FromStored reads a stored workbook. Text without the metadata header is
// read as a body alone, so any spreadsheet document opens.
func FromStored(stored string) *Workbook {
	meta, body := SplitStored(stored)
	return Decode(meta, body)
}

// storedFreeze and storedPrint mirror the YAML field names of Freeze and Print
// so JoinStored/SplitStored encode directly as JSON without a yaml.Node round-trip.
type storedFreeze struct {
	Rows int `json:"rows,omitempty"`
	Cols int `json:"cols,omitempty"`
}

type storedPrint struct {
	FitWidth   bool `json:"fit_width,omitempty"`
	RepeatRows int  `json:"repeat_rows,omitempty"`
}

func jsonKnownKeys(t reflect.Type) map[string]struct{} {
	keys := make(map[string]struct{}, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Name == "Extra" {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name != "" {
			keys[name] = struct{}{}
		}
	}
	return keys
}

type storedChart Chart

var storedChartKnownKeys = jsonKnownKeys(reflect.TypeOf(Chart{}))

func (c storedChart) MarshalJSON() ([]byte, error) {
	v := Chart(c)
	extra := v.Extra
	v.Extra = nil
	return marshalJSONWithExtra(v, extra)
}

func (c *storedChart) UnmarshalJSON(data []byte) error {
	var v Chart
	if err := unmarshalJSONWithExtra(data, &v, storedChartKnownKeys, &v.Extra); err != nil {
		return err
	}
	*c = storedChart(v)
	return nil
}

type storedAnalysis AnalysisSpec

var storedAnalysisKnownKeys = jsonKnownKeys(reflect.TypeOf(AnalysisSpec{}))

func (a storedAnalysis) MarshalJSON() ([]byte, error) {
	v := AnalysisSpec(a)
	extra := v.Extra
	v.Extra = nil
	return marshalJSONWithExtra(v, extra)
}

func (a *storedAnalysis) UnmarshalJSON(data []byte) error {
	var v AnalysisSpec
	if err := unmarshalJSONWithExtra(data, &v, storedAnalysisKnownKeys, &v.Extra); err != nil {
		return err
	}
	*a = storedAnalysis(v)
	return nil
}

type storedDashboard DashboardSpec

var storedDashboardKnownKeys = jsonKnownKeys(reflect.TypeOf(DashboardSpec{}))

func (d storedDashboard) MarshalJSON() ([]byte, error) {
	v := DashboardSpec(d)
	extra := v.Extra
	v.Extra = nil
	return marshalJSONWithExtra(v, extra)
}

func (d *storedDashboard) UnmarshalJSON(data []byte) error {
	var v DashboardSpec
	if err := unmarshalJSONWithExtra(data, &v, storedDashboardKnownKeys, &v.Extra); err != nil {
		return err
	}
	*d = storedDashboard(v)
	return nil
}

type storedStory StorySpec

var storedStoryKnownKeys = jsonKnownKeys(reflect.TypeOf(StorySpec{}))

func (s storedStory) MarshalJSON() ([]byte, error) {
	v := StorySpec(s)
	extra := v.Extra
	v.Extra = nil
	return marshalJSONWithExtra(v, extra)
}

func (s *storedStory) UnmarshalJSON(data []byte) error {
	var v StorySpec
	if err := unmarshalJSONWithExtra(data, &v, storedStoryKnownKeys, &v.Extra); err != nil {
		return err
	}
	*s = storedStory(v)
	return nil
}

type storedSheetMetaWire struct {
	Analyses    []storedAnalysis  `json:"analyses,omitempty"`
	Dashboards  []storedDashboard `json:"dashboards,omitempty"`
	Stories     []storedStory     `json:"stories,omitempty"`
	Name        string            `json:"name"`
	RTL         bool              `json:"rtl,omitempty"`
	Cols        map[string]int    `json:"cols,omitempty"`
	Rows        map[string]int    `json:"rows,omitempty"`
	Freeze      *storedFreeze     `json:"freeze,omitempty"`
	Styles      map[string]Style  `json:"styles,omitempty"`
	Validation  []Validation      `json:"validation,omitempty"`
	Conditional []Conditional     `json:"conditional,omitempty"`
	Charts      []storedChart     `json:"charts,omitempty"`
	Print       *storedPrint      `json:"print,omitempty"`
}

type storedSheetMeta struct {
	wire  storedSheetMetaWire
	extra map[string]any
}

var storedSheetKnownKeys = map[string]struct{}{
	"analyses": {}, "dashboards": {}, "stories": {},
	"name": {}, "rtl": {}, "cols": {}, "rows": {}, "freeze": {},
	"styles": {}, "validation": {}, "conditional": {}, "charts": {}, "print": {},
}

func (s storedSheetMeta) MarshalJSON() ([]byte, error) {
	return marshalJSONWithExtra(s.wire, s.extra)
}

func (s *storedSheetMeta) UnmarshalJSON(data []byte) error {
	return unmarshalJSONWithExtra(data, &s.wire, storedSheetKnownKeys, &s.extra)
}

type storedMetaWire struct {
	Active      int                     `json:"active,omitempty"`
	Date1904    bool                    `json:"date1904,omitempty"`
	ScriptCache map[string]ScriptResult `json:"script_cache,omitempty"`
	Sheets      []storedSheetMeta       `json:"sheets,omitempty"`
}

type storedMeta struct {
	wire  storedMetaWire
	extra map[string]any
}

var storedMetaKnownKeys = map[string]struct{}{
	"active": {}, "date1904": {}, "script_cache": {}, "sheets": {},
}

func (m storedMeta) MarshalJSON() ([]byte, error) {
	return marshalJSONWithExtra(m.wire, m.extra)
}

func (m *storedMeta) UnmarshalJSON(data []byte) error {
	return unmarshalJSONWithExtra(data, &m.wire, storedMetaKnownKeys, &m.extra)
}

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
	buf.Grow(len(trimmed) + len(keys)*24)
	buf.Write(trimmed[:len(trimmed)-1])
	hasContent := len(bytes.TrimSpace(trimmed[1:len(trimmed)-1])) > 0
	for _, k := range keys {
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(jsonSafe(extra[k]))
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

func unmarshalJSONWithExtra(data []byte, dst any, known map[string]struct{}, extra *map[string]any) error {
	if err := json.Unmarshal(data, dst); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	var unk map[string]any
	for k, rawVal := range raw {
		if _, ok := known[k]; ok {
			continue
		}
		var v any
		if err := json.Unmarshal(rawVal, &v); err != nil {
			return err
		}
		if unk == nil {
			unk = make(map[string]any)
		}
		unk[k] = v
	}
	*extra = unk
	return nil
}

// JoinStored prefixes a body with its metadata as one line of JSON. JSON
// escapes '>' so the header can never close early.
func JoinStored(meta Meta, body string) (string, error) {
	wire := storedMeta{
		wire: storedMetaWire{
			Active:      meta.Active,
			Date1904:    meta.Date1904,
			ScriptCache: meta.ScriptCache,
		},
		extra: meta.Extra,
	}
	if len(meta.Sheets) > 0 {
		wire.wire.Sheets = make([]storedSheetMeta, len(meta.Sheets))
		for i, s := range meta.Sheets {
			sm := storedSheetMeta{
				wire: storedSheetMetaWire{
					Name: s.Name, RTL: s.RTL, Cols: s.Cols, Rows: s.Rows,
					Styles: s.Styles, Validation: s.Validation, Conditional: s.Conditional,
				},
				extra: s.Extra,
			}
			if len(s.Analyses) > 0 {
				sm.wire.Analyses = make([]storedAnalysis, len(s.Analyses))
				for j, a := range s.Analyses {
					sm.wire.Analyses[j] = storedAnalysis(a)
				}
			}
			if len(s.Dashboards) > 0 {
				sm.wire.Dashboards = make([]storedDashboard, len(s.Dashboards))
				for j, d := range s.Dashboards {
					sm.wire.Dashboards[j] = storedDashboard(d)
				}
			}
			if len(s.Stories) > 0 {
				sm.wire.Stories = make([]storedStory, len(s.Stories))
				for j, st := range s.Stories {
					sm.wire.Stories[j] = storedStory(st)
				}
			}
			if len(s.Charts) > 0 {
				sm.wire.Charts = make([]storedChart, len(s.Charts))
				for j, c := range s.Charts {
					sm.wire.Charts[j] = storedChart(c)
				}
			}
			if s.Freeze != nil {
				sm.wire.Freeze = &storedFreeze{Rows: s.Freeze.Rows, Cols: s.Freeze.Cols}
			}
			if s.Print != nil {
				sm.wire.Print = &storedPrint{FitWidth: s.Print.FitWidth, RepeatRows: s.Print.RepeatRows}
			}
			wire.wire.Sheets[i] = sm
		}
	}
	data, err := json.Marshal(wire)
	if err != nil {
		return "", fmt.Errorf("workbook metadata: %w", err)
	}
	var out strings.Builder
	out.Grow(len(storedPrefix) + len(data) + len(" -->\n") + len(body))
	out.WriteString(storedPrefix)
	out.Write(data)
	out.WriteString(" -->\n")
	out.WriteString(body)
	return out.String(), nil
}

// SplitStored separates a stored workbook into metadata and body.
func SplitStored(stored string) (Meta, string) {
	var meta Meta
	rest, ok := strings.CutPrefix(stored, storedPrefix)
	if !ok {
		return meta, stored
	}
	header, body, _ := strings.Cut(rest, "\n")
	header, ok = strings.CutSuffix(strings.TrimSuffix(header, "\r"), " -->")
	if !ok {
		return meta, stored
	}
	var wire storedMeta
	if err := json.Unmarshal([]byte(header), &wire); err != nil {
		return Meta{}, stored
	}
	meta.Active = wire.wire.Active
	meta.Date1904 = wire.wire.Date1904
	meta.ScriptCache = wire.wire.ScriptCache
	meta.Extra = wire.extra
	if len(wire.wire.Sheets) > 0 {
		meta.Sheets = make([]SheetMeta, len(wire.wire.Sheets))
		for i, sm := range wire.wire.Sheets {
			s := SheetMeta{
				Name: sm.wire.Name, RTL: sm.wire.RTL, Cols: sm.wire.Cols, Rows: sm.wire.Rows,
				Styles: sm.wire.Styles, Validation: sm.wire.Validation, Conditional: sm.wire.Conditional,
				Extra: sm.extra,
			}
			if len(sm.wire.Analyses) > 0 {
				s.Analyses = make([]AnalysisSpec, len(sm.wire.Analyses))
				for j, a := range sm.wire.Analyses {
					s.Analyses[j] = AnalysisSpec(a)
				}
			}
			if len(sm.wire.Dashboards) > 0 {
				s.Dashboards = make([]DashboardSpec, len(sm.wire.Dashboards))
				for j, d := range sm.wire.Dashboards {
					s.Dashboards[j] = DashboardSpec(d)
				}
			}
			if len(sm.wire.Stories) > 0 {
				s.Stories = make([]StorySpec, len(sm.wire.Stories))
				for j, st := range sm.wire.Stories {
					s.Stories[j] = StorySpec(st)
				}
			}
			if len(sm.wire.Charts) > 0 {
				s.Charts = make([]Chart, len(sm.wire.Charts))
				for j, c := range sm.wire.Charts {
					s.Charts[j] = Chart(c)
				}
			}
			if sm.wire.Freeze != nil {
				s.Freeze = &Freeze{Rows: sm.wire.Freeze.Rows, Cols: sm.wire.Freeze.Cols}
			}
			if sm.wire.Print != nil {
				s.Print = &Print{FitWidth: sm.wire.Print.FitWidth, RepeatRows: sm.wire.Print.RepeatRows}
			}
			meta.Sheets[i] = s
		}
	}
	return meta, body
}

// jsonSafe converts YAML maps with non-string keys so they encode as JSON.
func jsonSafe(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			v[key] = jsonSafe(item)
		}
		return v
	case map[any]any:
		result := make(map[string]any, len(v))
		for key, item := range v {
			result[fmt.Sprint(key)] = jsonSafe(item)
		}
		return result
	case []any:
		for i, item := range v {
			v[i] = jsonSafe(item)
		}
		return v
	default:
		return v
	}
}
