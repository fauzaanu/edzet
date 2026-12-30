package spreadsheets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"edzet/internal/spreadsheets/forecast"
)

func forecastSheet(n int) (*Workbook, *Sheet, AnalysisSpec) {
	wb := NewWorkbook("Forecast", false)
	sh := wb.Sheets[0]
	sh.Cells = map[string]string{"A1": "Date", "B1": "Amount"}
	for i := range n {
		r := strconv.Itoa(i + 2)
		sh.Cells["A"+r] = SerialDate(45292 + float64(i))
		sh.Cells["B"+r] = strconv.Itoa(i % 7)
	}
	return wb, sh, AnalysisSpec{Schema: 1, ID: "projection", Method: "forecast", Range: fmt.Sprintf("A1:B%d", n+1), Values: []string{"A", "B"},
		Forecast: &ForecastOptions{Model: "naive", Grain: "day", Duplicates: "reject", Gaps: "reject", Horizon: 3, Origins: 6, Step: 2, Lags: 3}}
}

func TestAnalysisForecastR(t *testing.T) {
	t.Parallel()
	var ref struct {
		R, WebR string
		Values  []int
		Cases   []struct {
			Model     string
			Rows      [][]float64
			ACF, PACF []float64
		}
	}
	data, err := os.ReadFile("testdata/analysis_forecast.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &ref); err != nil || ref.R != "4.6.0" || ref.WebR != "0.6.1" || len(ref.Cases) != 4 {
		t.Fatal("invalid R reference", err)
	}
	for _, tc := range ref.Cases {
		t.Run(tc.Model, func(t *testing.T) {
			wb, sh, s := forecastSheet(len(ref.Values))
			for i, x := range ref.Values {
				sh.Cells["B"+strconv.Itoa(i+2)] = fmt.Sprintf("=%d+0", x)
			}
			o := s.Forecast
			o.Model = tc.Model
			switch o.Model {
			case "smoothing":
				o.Alpha = .4
			case "seasonalNaive":
				o.Season = 4
			case "arima":
				o.P = 1
			}
			out, err := RunAnalysis(t.Context(), wb, sh, s)
			if err != nil || len(out.Results) != 3 || len(out.Warnings) == 0 {
				t.Fatal(err, len(out.Results))
			}
			check := func(label string, got, want []float64) {
				t.Helper()
				if len(got) != len(want) {
					t.Fatalf("%s got %d values, want %d", label, len(got), len(want))
				}
				for j, x := range got {
					if !(math.Abs(x-want[j]) <= 1e-12+1e-9*math.Abs(want[j])) {
						t.Fatalf("%s[%d] got %.17g want %.17g", label, j, x, want[j])
					}
				}
			}
			for i, r := range out.Results {
				h := r.Forecast
				if h == nil || h.Horizon != i+1 || h.Time != fmt.Sprintf("2024-01-%dT00:00:00Z", 25+i) || r.Estimate == nil || r.Count != 6 || r.Missing != 0 || r.Status != "ok" || r.Metric != "forecast" || r.Field != "B" || r.Other != "A" {
					t.Fatal(r, h)
				}
				a, b := h.ModelScore, h.NaiveScore
				check(h.Time, []float64{*r.Estimate, h.Naive, h.Lower80, h.Upper80, h.Lower95, h.Upper95,
					a.MAE, a.RMSE, a.Coverage80, a.Coverage95, b.MAE, b.RMSE, b.Coverage80, b.Coverage95}, tc.Rows[i])
				if i == 0 {
					check("acf", h.ResidualACF, tc.ACF)
					check("pacf", h.ResidualPACF, tc.PACF)
				} else if h.HistoryCount != 0 || h.History != nil || h.ResidualACF != nil || h.ResidualPACF != nil {
					t.Fatal("repeated diagnostics")
				}
			}
		})
	}
}

func TestAnalysisForecastHistory(t *testing.T) {
	t.Parallel()
	wb, sh, s := forecastSheet(260)
	o := s.Forecast
	o.Gaps = "carry"
	o.Duplicates = "mean"
	sh.Cells["A3"] = sh.Cells["A2"]
	delete(sh.Cells, "B259")
	out, err := RunAnalysis(t.Context(), wb, sh, s)
	if err != nil {
		t.Fatal(err)
	}
	r := out.Results[0]
	h := r.Forecast
	if h.HistoryCount != 260 || len(h.History) != 128 || !h.History[125].Imputed || h.History[125].Value != h.History[124].Value || r.Count != 5 || r.Missing != 1 || out.Profile.Missing["B"] != 1 {
		t.Fatal(h, r.Count, r.Missing)
	}
	rows, total, err := r.Drill(200)
	if err != nil || total != 259 || len(rows) != 59 || rows[0] != 202 || slices.Contains(rows, 259) || rows[58] != 261 {
		t.Fatal(rows, total, err)
	}
	if !strings.Contains(strings.Join(out.Warnings, " "), "last 128 of 260") {
		t.Fatal(out.Warnings)
	}
}

func TestAnalysisForecastHours(t *testing.T) {
	t.Parallel()
	wb, sh, s := forecastSheet(24)
	s.Forecast.Grain = "hour"
	for i := range 24 {
		sh.Cells["A"+strconv.Itoa(i+2)] = strconv.FormatFloat(45292+float64(i)/24, 'g', -1, 64)
	}
	out, err := RunAnalysis(t.Context(), wb, sh, s)
	if err != nil || out.Results[0].Forecast.Time != "2024-01-02T00:00:00Z" {
		t.Fatal(err)
	}
}

func TestAnalysisForecastRejections(t *testing.T) {
	t.Parallel()
	wb, sh, s := forecastSheet(24)
	for _, change := range []func(*ForecastOptions){
		func(o *ForecastOptions) { o.Grain = "" },
		func(o *ForecastOptions) { o.Duplicates = "last" },
		func(o *ForecastOptions) { o.Gaps = "linear" },
		func(o *ForecastOptions) { o.Model = "auto" },
		func(o *ForecastOptions) { o.Model = "arima"; o.P = 2 },
		func(o *ForecastOptions) { o.Model = "arima"; o.D = -1 },
		func(o *ForecastOptions) { o.Model = "arima"; o.Q = 3 },
		func(o *ForecastOptions) { o.Model = "smoothing"; o.Alpha = math.NaN() },
		func(o *ForecastOptions) { o.Season = 4 },
		func(o *ForecastOptions) { o.Origins = 0 },
		func(o *ForecastOptions) { o.Step = 0 },
		func(o *ForecastOptions) { o.Lags = 0 },
		func(o *ForecastOptions) { o.Horizon = 0 },
		func(o *ForecastOptions) { o.Origins = 512; o.Horizon = 100 },
	} {
		v := s.clone()
		change(v.Forecast)
		if _, err := v.normalized(); err == nil {
			t.Fatal(v.Forecast)
		}
	}
	for _, v := range []AnalysisSpec{
		{Values: s.Values}, {Forecast: s.Forecast, Values: []string{"A"}}, {Forecast: s.Forecast, Values: s.Values, Groups: []string{"C"}}, {Forecast: s.Forecast, Values: s.Values, Weight: "D"},
	} {
		if validateForecast(v) == nil {
			t.Fatal(v)
		}
	}
	for _, tc := range []struct{ field, value string }{
		{"A2", ""}, {"A3", sh.Cells["A2"]}, {"A3", "45293.01"}, {"A3", "1900-12-31"}, {"B3", "text"}, {"B3", "TRUE"}, {"B3", "=1/0"}, {"B3", ""},
	} {
		prev := sh.Cells[tc.field]
		sh.Cells[tc.field] = tc.value
		if out, err := RunAnalysis(t.Context(), wb, sh, s); err == nil || len(out.Results) != 0 {
			t.Fatal(tc, err)
		}
		sh.Cells[tc.field] = prev
	}
	s.Forecast.Gaps = "carry"
	s.Forecast.Origins = 1
	delete(sh.Cells, "B25")
	if out, err := RunAnalysis(t.Context(), wb, sh, s); err == nil || !strings.Contains(err.Error(), "horizon 3") || len(out.Results) != 0 {
		t.Fatal(err)
	}
	if _, _, err := forecastRows(s, forecast.Result{}, nil); err == nil {
		t.Fatal("accepted partial fit")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := analyzeForecast(ctx, s, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	forecastWorkspace.Add(forecastWorkspaceLimit)
	defer forecastWorkspace.Add(-forecastWorkspaceLimit)
	if _, _, err := analyzeForecast(t.Context(), s, &analysisData{rows: 24}); err == nil || !strings.Contains(err.Error(), "workspace") {
		t.Fatal(err)
	}
}

func TestAnalysisForecastExpandedBudget(t *testing.T) {
	t.Parallel()
	wb, sh, s := forecastSheet(24)
	sh.Cells["A25"] = SerialDate(45292 + 99999)
	s.Forecast.Gaps = "carry"
	s.Forecast.Origins = 100
	if out, err := RunAnalysis(t.Context(), wb, sh, s); err == nil || !strings.Contains(err.Error(), "model visits") || len(out.Results) > 0 {
		t.Fatal(err)
	}
}

func BenchmarkAnalysisForecast(b *testing.B) {
	wb, sh, s := forecastSheet(10000)
	s.Forecast.Model = "smoothing"
	s.Forecast.Alpha = .4
	s.Forecast.Horizon = 64
	s.Forecast.Origins = 12
	s.Forecast.Lags = 24
	b.ReportAllocs()
	for b.Loop() {
		out, err := RunAnalysis(b.Context(), wb, sh, s)
		if err != nil {
			b.Fatal(err)
		}
		payload, err := json.Marshal(out.Results)
		if err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(len(payload)), "result-bytes")
		b.ReportMetric(float64(forecastWorkspaceBytes(10000, s.Forecast.spec())), "reserved-bytes")
	}
}
