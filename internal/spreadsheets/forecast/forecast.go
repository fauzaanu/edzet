package forecast

import (
	"context"
	"fmt"
	"math"
	"time"
)

type Spec struct {
	Calendar Calendar `json:"calendar"`
	Model    Model    `json:"model"`
	Horizon  int      `json:"horizon"`
	Origins  int      `json:"origins"`
	Step     int      `json:"step"`
	Lags     int      `json:"lags"`
}

type Cost struct {
	FirstTrainingSize int   `json:"firstTrainingSize"`
	TrainingVisits    int64 `json:"trainingVisits"`
	ValidationPairs   int   `json:"validationPairs"`
}

// Estimate takes the expanded calendar length, including gaps. TrainingVisits
// bounds model passes in units of periods, excluding residual correlograms.
func Estimate(n int, s Spec) (Cost, error) {
	minTrain, err := s.Model.minimum()
	if err != nil {
		return Cost{}, err
	}
	if n < 1 || n > MaxPeriods || s.Origins < 1 || s.Origins > MaxOrigins || s.Step < 1 || s.Step > MaxPeriods || s.Horizon < 1 || s.Horizon > MaxHorizon || s.Lags < 1 || s.Lags > MaxLag {
		return Cost{}, fmt.Errorf("require 1..%d periods, 1..%d origins, positive step <=%d, horizon 1..%d and lags 1..%d", MaxPeriods, MaxOrigins, MaxPeriods, MaxHorizon, MaxLag)
	}
	first := n - s.Horizon - (s.Origins-1)*s.Step
	if first < minTrain {
		return Cost{}, fmt.Errorf("first training prefix needs %d periods, reduce origins, step or horizon", minTrain)
	}
	if s.Lags >= n-max(1, s.Model.Season, s.Model.D+s.Model.P) {
		return Cost{}, fmt.Errorf("reduce lags below residual count")
	}
	passes := int64(12)
	if s.Model.Q == 1 {
		passes = 230
	}
	cost := Cost{first, int64(n) * int64(s.Origins+1) * passes, s.Origins * s.Horizon}
	if cost.TrainingVisits > 100000000 || cost.ValidationPairs > 50000 {
		return cost, fmt.Errorf("reduce origins, horizon or series length to stay within 100M model visits and 50k validation pairs")
	}
	return cost, nil
}

type Prediction struct {
	Time  time.Time `json:"time"`
	Model Band      `json:"model"`
	Naive Band      `json:"naive"`
}

type Trial struct {
	TrainSize int  `json:"trainSize"`
	Horizon   int  `json:"horizon"`
	Model     Band `json:"model"`
	Naive     Band `json:"naive"`
}

type Metrics struct {
	MAE        float64 `json:"mae"`
	RMSE       float64 `json:"rmse"`
	Coverage80 float64 `json:"coverage80"`
	Coverage95 float64 `json:"coverage95"`
}

type Score struct {
	Horizon       int     `json:"horizon"`
	Count         int     `json:"count"`
	Skipped       int     `json:"skipped"`
	Model         Metrics `json:"model"`
	Naive         Metrics `json:"naive"`
	BeatsNaiveMAE bool    `json:"beatsNaiveMAE"`
}

type Result struct {
	Engine              string       `json:"engine"`
	Spec                Spec         `json:"spec"`
	Cost                Cost         `json:"cost"`
	History             []Period     `json:"history"`
	Fit                 Fit          `json:"fit"`
	ResidualCorrelation *Correlation `json:"residualCorrelation,omitempty"`
	Future              []Prediction `json:"future"`
	Trials              []Trial      `json:"trials"`
	Scores              []Score      `json:"scores"`
	Warnings            []string     `json:"warnings"`
}

func (m *Metrics) add(b Band, actual float64, n int) {
	e := math.Abs(actual - b.Estimate)
	m.MAE += (e - m.MAE) / float64(n)
	m.RMSE = math.Hypot(m.RMSE, e)
	if actual >= b.Lower80 && actual <= b.Upper80 {
		m.Coverage80++
	}
	if actual >= b.Lower95 && actual <= b.Upper95 {
		m.Coverage95++
	}
}

func (m *Metrics) finish(n int) error {
	m.RMSE /= math.Sqrt(float64(n))
	m.Coverage80 /= float64(n)
	m.Coverage95 /= float64(n)
	if !finite(m.MAE) || !finite(m.RMSE) {
		return fmt.Errorf("validation error overflow, rescale input")
	}
	return nil
}

// Run refits the requested model and random walk at every expanding origin.
// Any failed fit invalidates the run. No fallback or partial forecast is returned.
func Run(ctx context.Context, in []Observation, s Spec) (Result, error) {
	history, err := Prepare(ctx, in, s.Calendar)
	if err != nil {
		return Result{}, err
	}
	n := len(history)
	cost, err := Estimate(n, s)
	if err != nil {
		return Result{}, err
	}
	r := Result{Engine: Engine, Spec: s, Cost: cost, History: history,
		Trials: make([]Trial, 0, cost.ValidationPairs), Scores: make([]Score, s.Horizon),
		Warnings: []string{"Gaussian prediction bands assume independent constant-variance innovations and exclude parameter uncertainty."}}
	if s.Model.Method == ARIMA {
		r.Warnings = append(r.Warnings, "Conditional least squares with zero initial innovations. Low-order bounded fit, no global optimum guarantee.")
	}
	if s.Step < s.Horizon && s.Origins > 1 {
		r.Warnings = append(r.Warnings, "Validation windows overlap. Forecast errors may be dependent.")
	}
	x := make([]float64, n)
	gaps := 0
	for i, p := range history {
		x[i] = p.Value
		if p.Imputed {
			gaps++
		}
	}
	if gaps > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf("%d carried periods enter training and residuals but are excluded as validation targets.", gaps))
	}
	for origin := cost.FirstTrainingSize; origin <= n-s.Horizon; origin += s.Step {
		_, model, base, err := compare(ctx, x[:origin:origin], s)
		if err != nil {
			return Result{}, fmt.Errorf("training prefix %d: %w", origin, err)
		}
		for i, b := range model {
			r.Trials = append(r.Trials, Trial{origin, i + 1, b, base[i]})
			score := &r.Scores[i]
			score.Horizon = i + 1
			target := history[origin+i]
			if target.Imputed {
				score.Skipped++
				continue
			}
			score.Count++
			score.Model.add(b, target.Value, score.Count)
			score.Naive.add(base[i], target.Value, score.Count)
		}
	}
	for i := range r.Scores {
		score := &r.Scores[i]
		if score.Count == 0 {
			return Result{}, fmt.Errorf("no observed validation targets at horizon %d, adjust origins", i+1)
		}
		for _, metrics := range []*Metrics{&score.Model, &score.Naive} {
			if err := metrics.finish(score.Count); err != nil {
				return Result{}, err
			}
		}
		score.BeatsNaiveMAE = score.Model.MAE < score.Naive.MAE
	}
	f, model, base, err := compare(ctx, x, s)
	if err != nil {
		return Result{}, fmt.Errorf("final fit: %w", err)
	}
	r.Fit = f
	if s.Origins < 10 {
		r.Warnings = append(r.Warnings, "Fewer than ten origins. Empirical coverage and error estimates may be unstable.")
	}
	if f.Sigma == 0 {
		r.Warnings = append(r.Warnings, "Zero estimated innovation scale. Collapsed bands do not imply certainty.")
	}
	corr, err := Correlate(ctx, f.Residuals, s.Lags)
	if err != nil {
		r.Warnings = append(r.Warnings, err.Error())
	} else {
		r.ResidualCorrelation = &corr
	}
	t := history[n-1].Time
	for i, b := range model {
		t = s.Calendar.Grain.next(t)
		if t.Year() > 9999 {
			return Result{}, fmt.Errorf("forecast year exceeds 9999, shorten horizon")
		}
		r.Future = append(r.Future, Prediction{t, b, base[i]})
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return r, nil
}

func compare(ctx context.Context, x []float64, s Spec) (Fit, []Band, []Band, error) {
	if err := ctx.Err(); err != nil {
		return Fit{}, nil, nil, err
	}
	f, model, err := fit(ctx, x, s.Model, s.Horizon)
	if err != nil {
		return Fit{}, nil, nil, err
	}
	_, base, err := fit(ctx, x, Model{Method: Naive}, s.Horizon)
	return f, model, base, err
}
