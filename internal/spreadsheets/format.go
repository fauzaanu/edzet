package spreadsheets

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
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
	Active int            `yaml:"active,omitempty"`
	Sheets []SheetMeta    `yaml:"sheets,omitempty"`
	Extra  map[string]any `yaml:",inline"`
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
	meta := Meta{Active: w.Active, Extra: w.Extra}
	var body strings.Builder
	for i, sheet := range w.Sheets {
		item := SheetMeta{Name: sheet.Name, RTL: sheet.RTL, Cols: sheet.Cols, Rows: sheet.Rows, Styles: sheet.Styles,
			Validation: sheet.Validation, Conditional: sheet.Conditional, Charts: sheet.Charts, Analyses: sheet.Analyses,
			Dashboards: sheet.Dashboards, Stories: sheet.Stories, Extra: sheet.Extra}
		if sheet.Freeze != (Freeze{}) {
			freeze := sheet.Freeze
			item.Freeze = &freeze
		}
		if sheet.Print != (Print{}) {
			print := sheet.Print
			item.Print = &print
		}
		meta.Sheets = append(meta.Sheets, item)
		if i > 0 {
			body.WriteString("\n")
		}
		body.WriteString("## " + sheet.Name + "\n\n")
		for _, ref := range SortedRefs(sheet.Cells) {
			value := sheet.Cells[ref]
			if value == "" {
				continue
			}
			body.WriteString(ref + "\t" + escapeValue(value) + "\n")
		}
	}
	return meta, body.String()
}

// Decode rebuilds a workbook from frontmatter metadata and a body. Sheet
// metadata is matched to a heading by name, then by position. Lines that are
// not cells are kept in the workbook's "unparsed" metadata so nothing is lost.
func Decode(meta Meta, body string) *Workbook {
	var blocks []*block
	var unparsed []string
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if name, ok := strings.CutPrefix(line, "## "); ok {
			blocks = append(blocks, &block{name: strings.TrimSpace(name), cells: map[string]string{}})
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		ref, value, ok := strings.Cut(line, "\t")
		cell, err := ParseCell(ref)
		if !ok || err != nil {
			unparsed = append(unparsed, line)
			continue
		}
		if len(blocks) == 0 {
			blocks = append(blocks, &block{name: "", cells: map[string]string{}})
		}
		if value = unescapeValue(value); value != "" {
			blocks[len(blocks)-1].cells[cell.String()] = value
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
	w := &Workbook{Active: meta.Active, Extra: meta.Extra}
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

func escapeValue(value string) string {
	return strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`).Replace(value)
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

// JoinStored prefixes a body with its metadata as one line of JSON. JSON
// escapes '>' so the header can never close early.
func JoinStored(meta Meta, body string) (string, error) {
	var node yaml.Node
	if err := node.Encode(meta); err != nil {
		return "", err
	}
	var plain any
	if err := node.Decode(&plain); err != nil {
		return "", err
	}
	data, err := json.Marshal(jsonSafe(plain))
	if err != nil {
		return "", fmt.Errorf("workbook metadata: %w", err)
	}
	return storedPrefix + string(data) + " -->\n" + body, nil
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
	var plain any
	if err := json.Unmarshal([]byte(header), &plain); err != nil {
		return Meta{}, stored
	}
	var node yaml.Node
	if err := node.Encode(plain); err != nil || node.Decode(&meta) != nil {
		return Meta{}, stored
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
