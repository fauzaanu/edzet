package spreadsheets

import (
	"fmt"
	"strconv"
)

// A native stack exists inside one areaChart element. Interleaved area
// columns must therefore be grouped on export. idx and order continue to
// describe the original source order across different mark groups.
func xlsxSeriesGroups(marks []ChartSeries, stackCombo bool) [][]int {
	var groups [][]int
	type groupKey struct{ mark, axis string }
	indexes := map[groupKey]int{}
	for i, s := range marks {
		key := groupKey{s.Mark, s.Axis}
		group, ok := indexes[key]
		if !ok || (!stackCombo && group != len(groups)-1) {
			group = len(groups)
			groups = append(groups, nil)
			indexes[key] = group
		}
		groups[group] = append(groups[group], i)
	}
	return groups
}

type nativeAreaStacks struct {
	groups     map[string]bool
	largest    int
	otherStack bool
	grouping   map[string]string
}

func (a *nativeAreaStacks) record(mark, axis, stack string, count int) error {
	if a.grouping == nil {
		a.grouping = map[string]string{}
	}
	if before, ok := a.grouping[mark]; ok && before != stack {
		return fmt.Errorf("incompatible series groupings")
	}
	a.grouping[mark] = stack
	if mark == "area" && stack == "stacked" {
		if a.groups == nil {
			a.groups = map[string]bool{}
		}
		if a.groups[axis] {
			return fmt.Errorf("separate area stacks on one axis cannot be merged")
		}
		a.groups[axis] = true
		a.largest = max(a.largest, count)
	} else if stack != "" {
		a.otherStack = true
	}
	return nil
}

// Readers may emit local series order inside each chart group. Only honor
// an order vector that unambiguously describes the whole source selection.
func orderedStackSeries(series []ChartSeries, order []string) []ChartSeries {
	result := make([]ChartSeries, len(series))
	for i, raw := range order {
		pos, err := strconv.Atoi(raw)
		if err != nil || pos < 0 || pos >= len(result) || result[pos].Column != "" {
			return series
		}
		result[pos] = series[i]
	}
	return result
}

type stackSigns struct{ positive, negative [2]bool }

func (s *stackSigns) mixed(axis int, v float64) bool {
	s.positive[axis] = s.positive[axis] || v > 0
	s.negative[axis] = s.negative[axis] || v < 0
	return s.positive[axis] && s.negative[axis]
}

func stackedAreaAxes(c Chart) map[int]int {
	axes := map[int]int{}
	for _, s := range c.Series {
		if s.Mark == "area" {
			axes[ColumnIndex(s.Column)] = boolInt(s.Axis == "secondary")
		}
	}
	return axes
}
func mixedAreaSigns(c Chart, p *ChartPreview) bool {
	axes := stackedAreaAxes(c)
	for i := 0; i < p.Rows; i++ {
		var signs stackSigns
		for _, col := range p.columns {
			axis, ok := axes[col.col]
			if !ok || col.gaps[i] != "" {
				continue
			}
			if signs.mixed(axis, col.values[i]) {
				return true
			}
		}
	}
	return false
}
