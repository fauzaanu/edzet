// Package pivotengine reduces projected, already evaluated Edzet columns.
// It has no workbook, formula evaluation, persistence or UI dependencies.
package pivotengine

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	ResultLimit   = 1024
	Other         = "(Other)"
	maxRows       = 1_000_000
	maxRanks      = 100_000
	maxReferences = 2_000_000
)

type Kind int

const (
	Empty Kind = iota
	Number
	Text
	Bool
	Error
)

type Value struct {
	Kind Kind
	Num  float64
	Text string
	Bool bool
}

// Column reads zero-based offsets from an immutable snapshot.
type Column struct {
	Len int
	At  func(int) Value
}

// Source.FirstRow is the one-based worksheet row after header removal.
// For a filtered projection supply strictly increasing RowIDs instead.
type Source struct {
	FirstRow, Rows int
	RowIDs         []int
	Fields         map[string]Column
}

func (s Source) id(i int) int {
	if s.RowIDs != nil {
		return s.RowIDs[i]
	}
	return s.FirstRow + i
}

type Calculation struct{ Name, Left, Op, Right string }
type Spec struct {
	Groups, Columns, Values, Measures []string
	DateBins                          map[string]string
	Calculations                      []Calculation
	Totals                            bool
	ShowAs, Sort                      string
	Top                               int
}

func (s Spec) defaults() Spec {
	if len(s.Measures) == 0 {
		s.Measures = []string{"sum"}
	}
	if s.Sort == "" {
		s.Sort = "source"
	}
	if s.ShowAs == "" {
		s.ShowAs = "value"
	}
	return s
}

func validName(key string) bool {
	return len(key) > 0 && len(key) <= 128 && utf8.ValidString(key) && strings.TrimSpace(key) == key
}

// Validate checks recipe semantics. The caller owns sheet and range validation.
func Validate(s Spec) error {
	s = s.defaults()
	if len(s.Groups) > 4 || len(s.Columns) > 4 || len(s.Values) < 1 || len(s.Values) > 16 || len(s.Measures) > 5 || len(s.Calculations) > 8 {
		return fmt.Errorf("invalid pivot field dimensions")
	}
	if s.Sort != "source" && s.Sort != "ascending" && s.Sort != "descending" {
		return fmt.Errorf("invalid pivot sort")
	}
	if s.ShowAs != "value" && s.ShowAs != "percent" && s.ShowAs != "running" {
		return fmt.Errorf("invalid pivot display mode")
	}
	if s.Top < 0 || s.Top >= ResultLimit {
		return fmt.Errorf("pivot top must be between 0 and %d", ResultLimit-1)
	}
	if len(s.Groups) == 0 && (s.Top != 0 || s.Sort != "source" || s.ShowAs == "running") {
		return fmt.Errorf("top, sorting and running totals require row groups")
	}
	for i, m := range s.Measures {
		switch m {
		case "count", "sum":
		case "min", "max", "mean":
			if s.ShowAs != "value" {
				return fmt.Errorf("percent and running totals require additive measures")
			}
		default:
			return fmt.Errorf("unknown pivot measure at index %d", i)
		}
		if slices.Contains(s.Measures[:i], m) {
			return fmt.Errorf("duplicate measure %s", m)
		}
	}
	names := map[string]bool{}
	for _, k := range slices.Concat(s.Groups, s.Columns, s.Values) {
		if !validName(k) || names[strings.ToLower(k)] {
			return fmt.Errorf("invalid or duplicate pivot field")
		}
		names[strings.ToLower(k)] = true
	}
	for k, b := range s.DateBins {
		if !slices.Contains(s.Groups, k) && !slices.Contains(s.Columns, k) {
			return fmt.Errorf("date bins require a group or column")
		}
		switch b {
		case "year", "quarter", "month", "week", "day":
		default:
			return fmt.Errorf("invalid date bin for %s", k)
		}
	}
	for i, c := range s.Calculations {
		if !validName(c.Left) || !validName(c.Right) || !slices.Contains([]string{"+", "-", "*", "/"}, c.Op) {
			return fmt.Errorf("invalid operands or operator in calculation %d", i+1)
		}
		names[strings.ToLower(c.Left)] = true
		names[strings.ToLower(c.Right)] = true
	}
	for i, c := range s.Calculations {
		name := strings.ToLower(c.Name)
		if !validName(c.Name) || names[name] {
			return fmt.Errorf("invalid or conflicting name in calculation %d", i+1)
		}
		names[name] = true
	}
	return nil
}

type Row struct {
	Group, Column         []string
	Field, Metric, Status string
	Count, Missing        int
	Estimate              *float64
	// Raw describes this cell before display transforms. Denominator is the
	// grand aggregate for a percentage, including a defined zero.
	Raw, Denominator *float64
	source           []int
}

// Drill returns an independent page and the full included population size.
func (r Row) Drill(offset int) ([]int, int, error) {
	n := len(r.source)
	if offset < 0 || offset > n {
		return nil, 0, fmt.Errorf("source offset outside the result")
	}
	return slices.Clone(r.source[offset:min(n, offset+200)]), n, nil
}

// SourceRows is a read-only view for zero-copy in-process adapters.
// Use Drill when handing identifiers to other callers.
func (r Row) SourceRows() []int { return r.source[:len(r.source):len(r.source)] }

type Result struct {
	Rows     []Row
	Excluded map[string]map[string]int
}
