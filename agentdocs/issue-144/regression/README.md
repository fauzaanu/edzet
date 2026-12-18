# Grouped simple linear regression

## Model and source rows

Choose `method: regression` with exactly two distinct numeric fields in predictor, outcome order. Each group receives a separate intercept and slope for the least-squares model Y = intercept + slope × X + error. Groups follow first occurrence in source order. A blank, error, text or boolean in either numeric field removes that pair from the fit. The count and missing fields refer to physical worksheet rows, and the source profile breaks down exclusions by field. Group keys remain typed, including missing labels. Weights, additional predictors, interactions and factor coding are unsupported.

Every group produces 20 summary metrics, each linked to the same included source row IDs. Drill pages hold up to 200 records, in the same order as the IDs. Changing a referenced formula input changes the evaluated data fingerprint. No residual or influence threshold removes records. Each observation contributes once, including influential observations.

## Model summary and diagnostics

- Each coefficient has an estimate, standard error, t statistic for a zero coefficient, raw two-sided p value, its natural logarithm, and lower and upper limits of a pointwise 95% confidence interval. The confidence intervals describe coefficients. No prediction interval or simultaneous coverage is implied.
- The remaining metrics give residual degrees of freedom n − 2, residual standard error, R², adjusted R², the model F statistic with 1 and n − 2 degrees of freedom, and its upper-tail probability. For this one-predictor model the F statistic equals the slope t statistic squared.
- A diagnostic record gives the source row, fitted value, signed residual (observed minus fitted), leverage h, internally standardized residual z = residual / (residual SE × sqrt(1 − h)), and Cook’s distance z²h / (2(1 − h)). Standardized residuals use the residual variance from the full fit.
- Inference conditions on the observed predictor and assumes a correctly specified linear conditional mean, independent normal errors with mean zero and common variance. Standard errors use the ordinary homoscedastic model. No robust covariance, weighting or multiplicity adjustment is applied. A fitted association alone cannot establish causality.

## Numerical and failure policy

The two-column design has an explicit orthonormal basis formed by the constant vector divided by sqrt(n) and the centered predictor divided by its Euclidean norm. The engine projects directly onto this basis. It centers relative to an observed value, uses compensated sums and rescales each axis by a power of two. This specialized solution applies to one predictor plus an intercept. General multiple regression, pivoted model selection and omitted-term inference remain outside its scope.

The Student t tail uses a regularized incomplete beta continued fraction, switching to the complementary probability in the opposite tail. It retains the log probability when the ordinary p value falls below binary64 range. The iteration limit is 256 pairs of updates with a relative convergence threshold of 4e-15. Failure to converge rejects the calculation. A 55-step bisection on [0, 13] solves the two-sided 95% threshold for positive integer degrees of freedom. Ordinary numerical error is tested against R, without claiming a universal bound for ill-conditioned inputs. In particular, an intercept extrapolated far from the observed predictor range can lose precision.

| Status | Interpretation |
|---|---|
| ok | Estimate available |
| insufficient | Fewer than two complete pairs |
| rankDeficient | Constant predictor, so no unique intercept and slope |
| insufficientDF | Two pairs determine a line but leave no residual degrees of freedom |
| constantOutcome | No outcome variation, so R² and error-based inference are unavailable |
| perfectFit | Residual norm at most 16 binary64 machine epsilons times the centered outcome norm. The engine suppresses error-based inference and influence statistics |
| leverageOne | Leverage within 16 machine epsilons of one. Standardized residual and Cook’s distance are undefined |
| overflow or underflow | The requested estimate is outside the representable range. For very small probabilities inspect the corresponding log probability |

The shared source budget is 100,000 cells. Up to four grouping columns and 51 distinct groups fit within 1,024 summary rows. A two-column source without group fields allows up to 50,000 observations. Working storage is linear in source size. Each group holds its diagnostics once. Cancellation returns no partial results.

## Reproduction

The independent fixture uses R 4.6.0 in WebR 0.6.1. It evaluates `lm`, `summary`, `confint`, `fitted`, `residuals`, `hatvalues`, `rstandard`, `cooks.distance`, `pt`, `qt` and `pf`. Both versions are checked at generation time. Run these commands from the repository root to reproduce the fixture in a temporary npm directory.

```sh
work=$(mktemp -d)
npm install --prefix "$work" --save-exact --no-audit --no-fund webr@0.6.1 ws@8.23.3
cp agentdocs/issue-144/regression/generate.mjs "$work/"
node "$work/generate.mjs" "$work/analysis_regression_r.json"
cmp internal/spreadsheets/testdata/analysis_regression_r.json "$work/analysis_regression_r.json"
go test -p 1 ./internal/spreadsheets -run AnalysisRegression -count=1
```

Regeneration was byte-identical. The SHA-256 is `2670cc9ca062db0e46b8ef810ea85e8575a7aa5ffbe43ec3cf7f5ef717b3c915`.

Five independent model fits include ties, missing and influential observations, a single residual degree of freedom, small residuals, and the [NIST StRD Norris calibration dataset](https://www.itl.nist.gov/div898/strd/lls/data/LINKS/DATA/Norris.dat). Tests compare the included row IDs exactly, then all 20 metrics and five diagnostics per included row using tolerance 1e-12 + 1e-9 × |reference|. The Norris test also compares the NIST-certified coefficients, standard errors, residual standard deviation, R², F statistic and degrees of freedom. Eight Student t cases cover 1 through 49,998 residual degrees of freedom, including a p value with log probability below −1,800. Additional tests cover large predictor offsets, constant data, leverage one, exact fits, cancellation, group limits, formula refresh and mutation of detached diagnostic pages.

For a local engine-only benchmark, run `go test -p 1 ./internal/spreadsheets -run '^$' -bench '^BenchmarkAnalysisRegression$' -benchtime=30x -benchmem`. On an Apple M4 with macOS arm64 the 50,000-pair calculation including diagnostics averaged 3.63 ms over 30 repetitions, 8,374,121 allocated bytes and 66 allocations per operation. These figures exclude worksheet extraction, transport and UI work and do not measure peak resident memory or end-to-end p95 latency.
