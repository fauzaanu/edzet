# Edzet workbook forecasts

Choose the time field first, then the numeric outcome. For an example with 24 daily observations, enter dates from 2024-01-01 through 2024-01-24 in A2:A25. Copy the `values` array from the [R fixture](../../../internal/spreadsheets/testdata/analysis_forecast.json) into B2:B25 in order. Give both columns headers.

```yaml
schema: 1
id: daily
method: forecast
range: A1:B25
headers: first
values: [A, B]
forecast:
  model: smoothing
  alpha: 0.4
  grain: day
  duplicates: reject
  gaps: reject
  horizon: 3
  origins: 6
  step: 2
  lags: 3
```

The first training window contains 11 days. Each successive window adds two days. The last trains through day 21 and predicts days 22–24. Each window also fits a last-value baseline. The final forecast uses all 24 days to predict January 25–27. Choose settings before validation. Reusing these scores for model selection requires separate test data to assess the chosen model.

- Use ascending workbook dates or serial numbers measured in days from 1899-12-30 UTC. Fractional days support whole hours with a rounding tolerance of 1e-9 days. Each time must start its hour, day, Monday week, month, quarter or year. The source remains in worksheet order.
- Duplicate policies are `reject`, `mean` and `sum`. Empty outcome cells contribute no value. Errors, booleans and text outcomes fail the run. The gap policy must be `reject` or `carry`. Carry uses the last known value for training, including residual diagnostics. Leading gaps fail. Both models skip carried validation targets.
- Choose `naive`, `seasonalNaive` with a season of at least two periods, `smoothing` with alpha in (0, 1], or `arima` with each of p, d and q set to zero or one. Omitted orders are zero. See the [engine conventions](../../../internal/spreadsheets/forecast/README.md) for initialization, fit limitations and Gaussian band assumptions.
- Each horizon reports the final estimate, baseline, 80% and 95% prediction bounds, and both models' held-out MAE, RMSE and coverage fractions. Count and missing give observed and skipped validation targets. A horizon with zero observed targets fails the entire forecast. Equal or higher MAE than the baseline remains visible.
- The first result includes up to 128 recent periods with imputation flags and a count of all periods. Residual ACF and PACF include lag zero and are omitted when undefined. Source drill pages list all contributing worksheet rows for the full fit, including duplicate contributors and excluding empty outcomes.

## Bounds and checks

The adapter reserves an estimated workspace against a shared 128 MiB forecast budget. It reserves for 100,000 periods when carry can expand the calendar. Workbook projection, serialization and retained pages are outside that estimate. It checks the expanded calendar against 100 million training visits and 50,000 validation pairs before fitting.

Run from the repository root.

```sh
go test -race ./internal/spreadsheets -run '^TestAnalysisForecast'
go test ./internal/spreadsheets -run '^$' -bench '^BenchmarkAnalysisForecast$' -benchmem
```

The benchmark projects 10,000 daily observations, fits smoothing over 12 origins with a 64-step horizon and 24 lags, and encodes all result rows. A three-iteration Apple M4 arm64 sample took 16.1 ms per run with 7,910,976 reserved bytes, 8,609,112 cumulative allocated bytes per operation and 39,171 bytes of JSON for the rows. These measurements exclude bridge overhead and do not measure peak resident memory.

The reference generator uses WebR 0.6.1 and R 4.6.0. It compares all three horizons for naïve, seasonal naïve, smoothing and ARIMA(1,0,0), including scores, intervals and residual correlations at tolerance 1e-12 + 1e-9 × |reference|. The AR case uses least squares on centered levels. For regeneration in a scratch directory, use Node 26 and run the following from the repository root.

```sh
scratch=$(mktemp -d)
npm install --prefix "$scratch" webr@0.6.1 ws@8.23.3
cp internal/spreadsheets/testdata/analysis_forecast.mjs "$scratch/"
node "$scratch/analysis_forecast.mjs" "$scratch/reference.json"
cmp "$scratch/reference.json" internal/spreadsheets/testdata/analysis_forecast.json
```
