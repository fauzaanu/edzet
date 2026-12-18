# Edzet offline time series engine

Import `edzet/internal/spreadsheets/forecast`. The package uses only the Go standard library, performs no I/O and has no mutable global state. See the executable `ExampleRun` in [forecast_test.go](forecast_test.go).

## Integration

```go
s := forecast.Spec{
    Calendar: forecast.Calendar{
        Grain: forecast.Month, Duplicates: forecast.RejectDuplicates,
        Gaps: forecast.RejectGaps,
    },
    Model: forecast.Model{Method: forecast.Smoothing, Alpha: 0.4},
    Horizon: 6, Origins: 12, Step: 1, Lags: 12,
}
r, err := forecast.Run(ctx, rows, s)
if err != nil {
    return err
}
// Bind r.History, r.Future, r.Scores, r.Warnings and r.ResidualCorrelation.
```

- Supply ascending `[]forecast.Observation` with a source row number and a timestamp. Convert workbook dates and local civil periods to UTC bucket labels upstream. Hour, day, Monday week, month, calendar quarter and year start on exact UTC boundaries. Irregular input requires an explicit grain. The engine rejects unaligned timestamps and never sorts. Set Missing for blanks. Resolve text, errors, filtering and units upstream and retain the exclusions.
- Choose duplicate handling explicitly. Reject, sum or average rows within each timestamp. Missing rows are traced separately and excluded from arithmetic. An empty bucket is a gap. Reject gaps or carry the last observation forward. Leading gaps always fail. Prepare returns bucket provenance and an imputation mask. These transformations depend only on the current timestamp and its past, so every prefix equals preparing that prefix separately.
- For admission, call Prepare then Estimate with the **expanded** length. Run repeats both checks. Limits are 100k rows and periods, 365 steps ahead, 512 origins, 50k origin/horizon pairs, 256 lags and 100M estimated training visits. The visit budget excludes calendar and diagnostic work. Pass a cancellable context. Any invalid training fit, missing horizon score, overflow or cancellation fails the whole run with an empty result.
- Persist Spec, engine version, source binding, revision, content hash, filters, units, locale and date conversion in the caller. Keep results transient and page detailed arrays. Check revision before publishing. Only accept engine versions the caller understands.
- Draw history through the final bucket and identify carried points. For each Future timestamp, plot Model.Estimate inside nested Lower95–Upper95 and Lower80–Upper80 bands, with Naive.Estimate as a separate line. Show both sets of scores for **every** horizon including losses and ties, counts, skipped targets and all warnings. A missing residual correlogram is undefined. Do not replace it with zeros.

## Evaluation and conventions

Each origin trains on `History[:TrainSize]`. The last origin reserves exactly Horizon buckets and earlier origins step backwards by Step. All fitted quantities are recomputed on the training prefix. Trial targets are at zero-based index `TrainSize + Horizon - 1` using the trial's one-based horizon. Carried targets are skipped in both models. Coverage is the fraction of observed targets inside each inclusive band. MAE and RMSE use the same denominator. BeatsNaiveMAE is a strict comparison, with no significance claim. Fix hyperparameters before evaluation. Selecting them on these scores requires a separate test period.

| Method | Convention |
| --- | --- |
| Naive | Last observation, random walk variance multiplier h |
| SeasonalNaive | Repeat the last Season values, multiplier ceil(h / Season), minimum two cycles |
| Smoothing | Simple exponential smoothing initialized at the first observation, user-specified 0 < Alpha ≤ 1, multiplier 1 + (h − 1) Alpha² |
| ARIMA | Each of P, D and Q is 0 or 1. Center levels by the training mean for D=0. Use first differences without drift for D=1. No seasonal ARIMA or automatic order selection. |

ARIMA uses conditional squared errors with the first P values conditioned on and initial errors zero. The convention is z[t] = Phi z[t−1] + e[t] + Theta e[t−1]. The scalar AR coefficient is profiled by least squares. MA fitting searches 65 grid points over ±0.999 and bisects the profile derivative near the best point to width 1e−13. This is a local numerical tolerance. There is no global objective error guarantee. Failed interior searches, boundary fits and near-cancelling AR/MA terms are rejected. Evaluations counts objective calls. Residuals map to History starting at ResidualStart.

Innovation variance is residual sum of squares divided by residual count less P, Q and any estimated mean. ARIMA variance multipliers sum squared impulse responses, cumulatively integrated for D=1. Gaussian bands ignore parameter uncertainty, possible dependence, non-normality and imputation uncertainty. Zero estimated scale collapses the bands. Inspect validation coverage and residual correlations before using forecasts.

Call Correlate separately for raw data. It uses mean-centered autocovariance with a common divisor and Durbin–Levinson partial correlations including lag zero. Decompose is classical additive retrospective decomposition with centered moving averages, half-weighted endpoints for even periods, and a zero-sum seasonal cycle. Trend and Remainder start at Offset and omit both unsupported edges. Never feed full-series decomposition into rolling validation.

## Verification

Run from this package directory.

```sh
go test -race -shuffle=on .
go test -cover .
go vet .
go test -fuzz=FuzzRun -fuzztime=3s .
go test -bench . -benchmem .
python3 testdata/reference.py
```

The Python 3.15 reference independently solves a conditional ARIMA(1,1,1) fixture using 60-digit decimal Newton iteration and computes exact rational Yule–Walker solutions by elimination. Go tests compare with absolute tolerance 1e−12 plus 1e−9 times magnitude. Additional cases cover analytic trend and season recovery, held-out perturbations, missing targets and closed-form predictions. The benchmark uses 10k daily periods, eight origins, a 12-period horizon and 24 lags. Allocated bytes per run do not measure peak resident memory. Version-pinned R cross-checks, workbook integration, fan rendering and bridge resource measurements remain separate release work.
