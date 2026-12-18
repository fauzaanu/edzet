package spreadsheets

import (
	"fmt"
	"strconv"
	"strings"
)

const MaxMarketRows = 512

// MarketOptions binds each price or volume role to an absolute source
// column. The first selected field supplies the observation labels.
type MarketOptions struct {
	High    string `json:"high" yaml:"high"`
	Low     string `json:"low" yaml:"low"`
	Close   string `json:"close" yaml:"close"`
	Open    string `json:"open,omitempty" yaml:"open,omitempty"`
	Volume  string `json:"volume,omitempty" yaml:"volume,omitempty"`
	Candles bool   `json:"candles,omitempty" yaml:"candles,omitempty"`
}

type MarketProfile struct {
	Count     int     `json:"count"`
	Missing   int     `json:"missing"`
	Min       float64 `json:"min"`
	Max       float64 `json:"max"`
	MaxVolume float64 `json:"maxVolume"`
}

func (c Chart) validateMarket() error {
	if c.Type != "stock" {
		if c.Market != nil {
			return fmt.Errorf("market roles require a stock chart")
		}
		return nil
	}
	m := c.Market
	if m == nil || m.High == "" || m.Low == "" || m.Close == "" {
		return fmt.Errorf("stock charts require explicit high, low and close columns")
	}
	if m.Candles && m.Open == "" {
		return fmt.Errorf("candlesticks require an open column")
	}
	if c.Orientation == "rows" {
		return fmt.Errorf("stock roles require columns")
	}
	_, cols, _, err := c.chartLayout()
	if err != nil {
		return err
	}
	if len(cols) < 4 || len(cols) > 6 {
		return fmt.Errorf("stock charts require a leading category and three to five value columns")
	}
	unused := map[string]bool{}
	for _, col := range cols[1:] {
		unused[ColumnName(col)] = true
	}
	for _, ref := range []string{m.High, m.Low, m.Close, m.Open, m.Volume} {
		if ref == "" {
			continue
		}
		if !unused[ref] {
			return fmt.Errorf("market column %q must be a distinct uppercase value column after the category", ref)
		}
		delete(unused, ref)
	}
	if len(unused) != 0 {
		return fmt.Errorf("assign a stock role to every value column")
	}
	return nil
}

type marketObservation struct {
	high, low, open, close, volume float64
	gap                            string
}

// Reconstruct on export from the private source arrays. A user may have
// changed role assignments since the profile was created.
func (p *ChartPreview) marketRows(c Chart) ([]marketObservation, MarketProfile, error) {
	var profile MarketProfile
	if c.Type != "stock" || c.Market == nil {
		return nil, profile, fmt.Errorf("stock roles are missing")
	}
	if p.Rows > MaxMarketRows {
		return nil, profile, fmt.Errorf("select at most %d stock observations including gaps", MaxMarketRows)
	}
	m := c.Market
	fields := map[string]chartColumn{}
	for _, col := range p.columns {
		fields[ColumnName(col.col)] = col
	}
	if len(p.categoryGaps) != p.Rows || len(p.labels) != p.Rows {
		return nil, profile, fmt.Errorf("refresh the stock preview")
	}
	for _, ref := range []string{m.High, m.Low, m.Close, m.Open, m.Volume} {
		if ref != "" && (len(fields[ref].values) != p.Rows || len(fields[ref].gaps) != p.Rows) {
			return nil, profile, fmt.Errorf("refresh stock column %s", ref)
		}
	}
	rows := make([]marketObservation, p.Rows)
	for i := range rows {
		r := &rows[i]
		suffix := strconv.Itoa(p.firstRow + i + 1)
		var gaps []string
		if kind := p.categoryGaps[i]; kind != "" {
			gaps = append(gaps, ColumnName(p.categoryColumn)+suffix+" "+kind)
		}
		read := func(ref string, dest *float64) bool {
			if ref == "" {
				return false
			}
			col := fields[ref]
			if reason := col.gaps[i]; reason != "" {
				gaps = append(gaps, ref+suffix+" "+reason)
				return false
			}
			*dest = col.values[i]
			return true
		}
		high, low := read(m.High, &r.high), read(m.Low, &r.low)
		open, close := read(m.Open, &r.open), read(m.Close, &r.close)
		volume := read(m.Volume, &r.volume)
		if high && low && r.high < r.low {
			return nil, profile, fmt.Errorf("%s: high is below low at %s", m.High+suffix, m.Low+suffix)
		}
		for _, point := range []struct {
			name, ref string
			present   bool
			v         float64
		}{{"open", m.Open, open, r.open}, {"close", m.Close, close, r.close}} {
			if !point.present {
				continue
			}
			if high && point.v > r.high {
				return nil, profile, fmt.Errorf("%s: %s exceeds high at %s", point.ref+suffix, point.name, m.High+suffix)
			}
			if low && point.v < r.low {
				return nil, profile, fmt.Errorf("%s: %s is below low at %s", point.ref+suffix, point.name, m.Low+suffix)
			}
		}
		if volume && r.volume < 0 {
			return nil, profile, fmt.Errorf("%s: volume must be nonnegative", m.Volume+suffix)
		}
		if len(gaps) != 0 {
			r.gap = strings.Join(gaps, ", ")
			profile.Missing++
			continue
		}
		if profile.Count == 0 {
			profile.Min, profile.Max = r.low, r.high
		}
		profile.Min = min(profile.Min, r.low)
		profile.Max = max(profile.Max, r.high)
		profile.MaxVolume = max(profile.MaxVolume, r.volume)
		profile.Count++
	}
	return rows, profile, nil
}

func (p *ChartPreview) prepareMarket(c Chart) error {
	_, profile, err := p.marketRows(c)
	if err != nil {
		return err
	}
	p.Market = &profile
	for i, reason := range p.categoryGaps {
		if reason == "" {
			continue
		}
		if len(p.Diagnostics) >= maxChartDiagnostics {
			break
		}
		d := ChartDiagnostic{Ref: p.sourceCell(p.firstRow+i, p.categoryColumn).String(), Reason: reason}
		if reason == "error" {
			d.Error = p.labels[i]
		}
		p.Diagnostics = append(p.Diagnostics, d)
	}
	if profile.Missing > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("Skipped %d incomplete stock observations. Check the category and every assigned field.", profile.Missing))
	}
	return nil
}
