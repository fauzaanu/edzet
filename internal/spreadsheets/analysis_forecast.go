package spreadsheets

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"edzet/internal/spreadsheets/forecast"
)

type ForecastOptions struct {
	Model      string  `json:"model" yaml:"model"`
	Grain      string  `json:"grain" yaml:"grain"`
	Duplicates string  `json:"duplicates" yaml:"duplicates"`
	Gaps       string  `json:"gaps" yaml:"gaps"`
	Horizon    int     `json:"horizon" yaml:"horizon"`
	Origins    int     `json:"origins" yaml:"origins"`
	Step       int     `json:"step" yaml:"step"`
	Lags       int     `json:"lags" yaml:"lags"`
	Season     int     `json:"season,omitempty" yaml:"season,omitempty"`
	Alpha      float64 `json:"alpha,omitempty" yaml:"alpha,omitempty"`
	P          int     `json:"p,omitempty" yaml:"p,omitempty"`
	D          int     `json:"d,omitempty" yaml:"d,omitempty"`
	Q          int     `json:"q,omitempty" yaml:"q,omitempty"`
}

type ForecastPoint struct {
	Time    string  `json:"time"`
	Value   float64 `json:"value"`
	Imputed bool    `json:"imputed"`
}

type ForecastMetrics struct {
	MAE        float64 `json:"mae"`
	RMSE       float64 `json:"rmse"`
	Coverage80 float64 `json:"coverage80"`
	Coverage95 float64 `json:"coverage95"`
}

// The first horizon carries the bounded history and residual diagnostics once.
type ForecastHorizon struct {
	Horizon      int             `json:"horizon"`
	Time         string          `json:"time"`
	Naive        float64         `json:"naive"`
	Lower80      float64         `json:"lower80"`
	Upper80      float64         `json:"upper80"`
	Lower95      float64         `json:"lower95"`
	Upper95      float64         `json:"upper95"`
	ModelScore   ForecastMetrics `json:"modelScore"`
	NaiveScore   ForecastMetrics `json:"naiveScore"`
	HistoryCount int             `json:"historyCount,omitempty"`
	History      []ForecastPoint `json:"history,omitempty"`
	ResidualACF  []float64       `json:"residualACF,omitempty"`
	ResidualPACF []float64       `json:"residualPACF,omitempty"`
}

func (o ForecastOptions) spec() forecast.Spec {
	return forecast.Spec{
		Calendar: forecast.Calendar{Grain: forecast.Grain(o.Grain), Duplicates: forecast.DuplicatePolicy(o.Duplicates), Gaps: forecast.GapPolicy(o.Gaps)},
		Model:    forecast.Model{Method: forecast.Method(o.Model), Season: o.Season, Alpha: o.Alpha, P: o.P, D: o.D, Q: o.Q},
		Horizon:  o.Horizon, Origins: o.Origins, Step: o.Step, Lags: o.Lags,
	}
}

func validateForecast(s AnalysisSpec) error {
	if s.Forecast == nil || len(s.Values) != 2 || len(s.Groups) != 0 || s.Weight != "" {
		return errors.New("forecast requires settings, a time field and an outcome without groups or weights")
	}
	spec := s.Forecast.spec()
	c := spec.Calendar
	switch c.Grain {
	case forecast.Hour, forecast.Day, forecast.Week, forecast.Month, forecast.Quarter, forecast.Year:
	default:
		return errors.New("choose hour, day, week, month, quarter or year")
	}
	if c.Duplicates != forecast.RejectDuplicates && c.Duplicates != forecast.Sum && c.Duplicates != forecast.Average {
		return errors.New("choose duplicate policy reject, mean or sum")
	}
	if c.Gaps != forecast.RejectGaps && c.Gaps != forecast.Carry {
		return errors.New("choose gap policy reject or carry")
	}
	if spec.Origins < 1 || spec.Origins > forecast.MaxOrigins {
		return fmt.Errorf("choose 1..%d validation origins", forecast.MaxOrigins)
	}
	// Validate the model (including ARIMA orders), horizon, step and lags
	// against the largest possible calendar. The real visit budget depends on
	// the expanded calendar length and is checked again before fitting.
	check := spec
	check.Origins = 1
	if _, err := forecast.Estimate(forecast.MaxPeriods, check); err != nil {
		return err
	}
	if spec.Origins*spec.Horizon > 50000 || spec.Horizon+(spec.Origins-1)*spec.Step >= forecast.MaxPeriods {
		return errors.New("reduce the validation windows to at most 50k pairs within the calendar")
	}
	return nil
}

func forecastObservations(ctx context.Context, s AnalysisSpec, d *analysisData) ([]forecast.Observation, []int, error) {
	times, values := d.fields[s.Values[0]], d.fields[s.Values[1]]
	obs := make([]forecast.Observation, d.rows)
	rows := make([]int, 0, d.rows)
	for i, t := range times {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		row := d.firstRow + i
		if !statsNumber(t) || t.Num < minDateSerial || t.Num >= maxDateSerial {
			return nil, nil, fmt.Errorf("%s%d: use a date or a spreadsheet date serial", s.Values[0], row)
		}
		// Permit floating point rounding of fractional-day hour serials only.
		hours := math.Round(t.Num * 24)
		if math.Abs(t.Num-hours/24) > 1e-9 || hours >= 24*maxDateSerial {
			return nil, nil, fmt.Errorf("%s%d: align timestamps to a whole UTC hour", s.Values[0], row)
		}
		v := values[i]
		if v.Kind != KindEmpty {
			if !statsNumber(v) {
				return nil, nil, fmt.Errorf("%s%d: use a finite number or an empty cell", s.Values[1], row)
			}
			rows = append(rows, row)
		}
		obs[i] = forecast.Observation{Time: time.Unix(excelEpochDays.Unix()+int64(hours)*3600, 0).UTC(), Row: row, Value: v.Num, Missing: v.Kind == KindEmpty}
	}
	return obs, rows, nil
}

const forecastHistoryLimit = 128
const forecastWorkspaceLimit = 128 << 20

var forecastWorkspace atomic.Int64

// Reserve for observation and provenance slices, both calendar passes,
// solver arrays, validation trials and published rows. Carry can expand even
// two input rows to the full calendar limit before Estimate is available.
func forecastWorkspaceBytes(n int, s forecast.Spec) int64 {
	periods := n
	if s.Calendar.Gaps == forecast.Carry {
		periods = forecast.MaxPeriods
	}
	return 128*int64(n) + 640*int64(periods) + 128*int64(s.Horizon*s.Origins) + 1024*int64(s.Horizon) + 64*int64(s.Lags+1) + 65536
}

func analyzeForecast(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := validateForecast(s); err != nil {
		return nil, nil, err
	}
	spec := s.Forecast.spec()
	bytes := forecastWorkspaceBytes(d.rows, spec)
	reserved := forecastWorkspace.Add(bytes)
	defer forecastWorkspace.Add(-bytes)
	if reserved > forecastWorkspaceLimit {
		return nil, nil, errors.New("forecast workspace busy, retry after another analysis finishes")
	}
	obs, rows, err := forecastObservations(ctx, s, d)
	if err != nil {
		return nil, nil, err
	}
	history, err := forecast.Prepare(ctx, obs, spec.Calendar)
	if err != nil {
		return nil, nil, err
	}
	if _, err = forecast.Estimate(len(history), spec); err != nil {
		return nil, nil, err
	}
	fit, err := forecast.Run(ctx, obs, spec)
	if err != nil {
		return nil, nil, err
	}
	return forecastRows(s, fit, rows)
}

func forecastRows(s AnalysisSpec, fit forecast.Result, rows []int) ([]AnalysisRow, []string, error) {
	n := s.Forecast.Horizon
	if n < 1 || len(fit.Future) != n || len(fit.Scores) != n || len(fit.History) == 0 {
		return nil, nil, errors.New("forecast did not produce a complete history and all horizons")
	}
	out := make([]AnalysisRow, n)
	for i, p := range fit.Future {
		score := fit.Scores[i]
		if score.Horizon != i+1 || score.Count < 1 || score.Count+score.Skipped != s.Forecast.Origins || p.Time.IsZero() {
			return nil, nil, fmt.Errorf("forecast missing prediction or validation at horizon %d", i+1)
		}
		h := &ForecastHorizon{Horizon: i + 1, Time: p.Time.Format(time.RFC3339), Naive: p.Naive.Estimate,
			Lower80: p.Model.Lower80, Upper80: p.Model.Upper80, Lower95: p.Model.Lower95, Upper95: p.Model.Upper95,
			ModelScore: ForecastMetrics(score.Model), NaiveScore: ForecastMetrics(score.Naive)}
		estimate := p.Model.Estimate
		out[i] = AnalysisRow{Field: s.Values[1], Other: s.Values[0], Metric: "forecast", Estimate: &estimate, Status: "ok", Count: score.Count, Missing: score.Skipped, Forecast: h, sourceRows: rows}
	}
	first := out[0].Forecast
	first.HistoryCount = len(fit.History)
	for _, p := range fit.History[max(0, len(fit.History)-forecastHistoryLimit):] {
		first.History = append(first.History, ForecastPoint{Time: p.Time.Format(time.RFC3339), Value: p.Value, Imputed: p.Imputed})
	}
	if c := fit.ResidualCorrelation; c != nil {
		first.ResidualACF = c.ACF
		first.ResidualPACF = c.PACF
	}
	warnings := append(fit.Warnings, fmt.Sprintf("%s uses UTC periods. Each expanding window refits the model and last-value baseline before scoring held-out observations. Choosing settings from these scores requires a separate test period.", fit.Engine))
	if first.HistoryCount > forecastHistoryLimit {
		warnings = append(warnings, fmt.Sprintf("History shows the last %d of %d periods. The final fit uses all periods.", forecastHistoryLimit, first.HistoryCount))
	}
	return out, warnings, nil
}
