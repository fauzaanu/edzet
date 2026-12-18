package spreadsheets

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Keep each visual payload well below app's 224 KiB maxChartResponse envelope
// so the enclosing AnalysisResult (spec, profile, group labels, metadata)
// stays strictly under the bridge page limit even in the 16-field worst case.
const visualMaxJSONBytes = 180 << 10

// AnalysisVisual pages physical observations for one selected group. Only
// the local inspector requests these vectors. Ordinary tool results omit them.
type AnalysisVisual struct {
	Group       []string      `json:"group,omitempty"`
	Fields      []string      `json:"fields"`
	SourceRows  []int         `json:"sourceRows"`
	Values      [][]*float64  `json:"values"`
	Weights     []*float64    `json:"weights,omitempty"`
	Pairs       []AnalysisRow `json:"pairs,omitempty"`
	PairIndices []int         `json:"pairIndices,omitempty"`
	Total       int           `json:"total"`
	Offset      int           `json:"offset"`
}

type visualByteCounter int

func (c *visualByteCounter) Write(p []byte) (int, error) {
	*c += visualByteCounter(len(p))
	return len(p), nil
}

func visualNumber(cell *Value) *float64 {
	if !statsNumber(*cell) {
		return nil
	}
	return &cell.Num
}

func visualFloatJSONBytes(f float64, scratch *[32]byte) int {
	abs := math.Abs(f)
	format := byte('f')
	if abs != 0 && (abs < 1e-6 || abs >= 1e21) {
		format = 'e'
	}
	return len(strconv.AppendFloat(scratch[:0], f, format, -1, 64))
}

func visualRowJSONBytes(rowNum int, valueCols [][]Value, weightCol []Value, rowIndex int, scratch *[32]byte) int {
	n := len(strconv.AppendInt(scratch[:0], int64(rowNum), 10)) + 1
	for _, col := range valueCols {
		cell := col[rowIndex]
		if !statsNumber(cell) {
			n += 5 // "null,"
		} else {
			n += visualFloatJSONBytes(cell.Num, scratch) + 1
		}
	}
	if weightCol != nil {
		cell := weightCol[rowIndex]
		if !statsNumber(cell) {
			n += 5
		} else {
			n += visualFloatJSONBytes(cell.Num, scratch) + 1
		}
	}
	return n
}

func matchesAnalysisLabel(v Value, label string) bool {
	switch v.Kind {
	case KindNumber:
		if v.Num == 0 {
			return label == "number:0"
		}
		const prefix = "number:"
		if !strings.HasPrefix(label, prefix) {
			return false
		}
		var buf [32]byte
		return string(strconv.AppendFloat(buf[:0], v.Num, 'g', -1, 64)) == label[len(prefix):]
	case KindBool:
		if v.Bool {
			return label == "boolean:TRUE"
		}
		return label == "boolean:FALSE"
	case KindText:
		const prefix = "text:"
		return len(label) == len(prefix)+len(v.Text) && strings.HasPrefix(label, prefix) && label[len(prefix):] == v.Text
	case KindError:
		const prefix = "error:"
		return len(label) == len(prefix)+len(v.Text) && strings.HasPrefix(label, prefix) && label[len(prefix):] == v.Text
	default:
		return label == "empty:"
	}
}

func (a AnalysisOutput) VisualPage(ctx context.Context, index, offset int) (*AnalysisVisual, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d, s := a.data, a.Spec
	if d == nil || d.rows < 0 || len(s.Values) == 0 || index < 0 || index >= len(a.Results) || offset < 0 || (s.Method != "summary" && s.Method != "correlation") {
		return nil, fmt.Errorf("select a summary or correlation result")
	}
	group := a.Results[index].Group
	if len(group) != len(s.Groups) {
		return nil, fmt.Errorf("selected result group does not match analysis groups")
	}
	groupCols := make([][]Value, len(s.Groups))
	for j, col := range s.Groups {
		vals := d.fields[col]
		if len(vals) < d.rows {
			return nil, fmt.Errorf("analysis field %s does not span the source", col)
		}
		groupCols[j] = vals
	}
	valueCols := make([][]Value, len(s.Values))
	for j, col := range s.Values {
		vals := d.fields[col]
		if len(vals) < d.rows {
			return nil, fmt.Errorf("analysis field %s does not span the source", col)
		}
		valueCols[j] = vals
	}
	var weightCol []Value
	if s.Weight != "" {
		weightCol = d.fields[s.Weight]
		if len(weightCol) < d.rows {
			return nil, fmt.Errorf("analysis field %s does not span the source", s.Weight)
		}
	}
	v := &AnalysisVisual{
		Group:  slices.Clone(group),
		Fields: slices.Clone(s.Values),
		Offset: offset,
		Values: make([][]*float64, len(s.Values)),
	}
	// Use the result index to select typed group keys. No arbitrary source
	// offsets may bypass the group boundary.
	if offset == 0 && s.Method == "correlation" {
		pairCap := min(len(a.Results), 2*len(s.Values)*(len(s.Values)-1))
		for i, row := range a.Results {
			if !slices.Equal(row.Group, group) {
				continue
			}
			if v.Pairs == nil {
				v.Pairs = make([]AnalysisRow, 0, pairCap)
				v.PairIndices = make([]int, 0, pairCap)
			}
			row.Group = nil
			row.sourceRows = nil
			row.diagnostics = nil
			v.Pairs = append(v.Pairs, row)
			v.PairIndices = append(v.PairIndices, i)
		}
	}
	var counter visualByteCounter
	if err := json.NewEncoder(&counter).Encode(v); err != nil {
		return nil, err
	}
	var scratch [32]byte
	// json.Encoder appends a trailing newline; subtract 1 byte and reserve
	// space for Total digits and the optional weights array key.
	usedBytes := int(counter) - 1 + len(strconv.AppendInt(scratch[:0], int64(d.rows), 10))
	if weightCol != nil {
		usedBytes += len(`,"weights":[]`)
	}
	if usedBytes >= visualMaxJSONBytes {
		return nil, fmt.Errorf("analysis visual metadata exceeds size budget, select fewer fields or shorten group labels")
	}
	cols := len(s.Values) + 1
	if weightCol != nil {
		cols++
	}
	limit := max(1, 4800/cols)
	pageFull := false
rows:
	for i := 0; i < d.rows; i++ {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		for j, col := range groupCols {
			if !matchesAnalysisLabel(col[i], group[j]) {
				continue rows
			}
		}
		v.Total++
		if v.Total <= offset || pageFull {
			continue
		}
		rowBytes := visualRowJSONBytes(d.firstRow+i, valueCols, weightCol, i, &scratch)
		if usedBytes+rowBytes > visualMaxJSONBytes {
			if len(v.SourceRows) == 0 {
				return nil, fmt.Errorf("analysis visual page exceeds size budget, select fewer fields or shorten group labels")
			}
			pageFull = true
			continue
		}
		if v.SourceRows == nil {
			capHint := min(limit, d.rows-i)
			v.SourceRows = make([]int, 0, capHint)
			for j := range v.Values {
				v.Values[j] = make([]*float64, 0, capHint)
			}
			if weightCol != nil {
				v.Weights = make([]*float64, 0, capHint)
			}
		}
		v.SourceRows = append(v.SourceRows, d.firstRow+i)
		for j, col := range valueCols {
			v.Values[j] = append(v.Values[j], visualNumber(&col[i]))
		}
		if weightCol != nil {
			v.Weights = append(v.Weights, visualNumber(&weightCol[i]))
		}
		usedBytes += rowBytes
		if len(v.SourceRows) >= limit {
			pageFull = true
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if offset >= v.Total {
		return nil, fmt.Errorf("visual offset outside the group")
	}
	return v, nil
}
