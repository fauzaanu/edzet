# Issue 144 — M2 Statistical Hypothesis Testing (`method: "hypothesis"`)

Acceptance tracking for `gates.md` L188 and L196–L199.

## Supported Methods (`InferenceOptions`)

Pure Go standard library implementation (`internal/spreadsheets/analysis_inference.go`, zero new external dependencies):

| `inference.test` | Description | Layouts | Notes |
|---|---|---|---|
| `welch_t` | Two-sample Welch t-test (unequal variances, Welch–Satterthwaite fractional df) | Long (`1 group + 1..16 values`) or wide (`2 values`) | Shifted compensated moments; exact `(1-alpha)` CI |
| `student_t` | Two-sample Student pooled-variance t-test (`df = n1 + n2 - 2`) | Long or wide | Exact pooled SE and `(1-alpha)` CI |
| `paired_t` | Paired t-test (`df = n - 1`) | Long (`pairId + 1 group + 1..16 values`) or wide (`2 values`, optional `pairId`) | Strictly rejects duplicate or unpaired `pairId`; reports `excludedPairs` explicitly |
| `mann_whitney` | Two-sample Mann–Whitney U / Wilcoxon rank-sum | Long or wide | Exact DP when no ties and `n1+n2 ≤ 50, n1*n2 ≤ 2000`; continuity-corrected tie-corrected normal approximation otherwise; Hodges–Lehmann shift |
| `wilcoxon_signed` | Paired Wilcoxon signed-rank | Long (`pairId`) or wide | Drops & reports zero differences (`zeroDiffs`), exact DP when no zeros/ties & `m ≤ 40`, continuity-corrected tie-corrected normal approximation otherwise; Walsh pseudomedian |
| `anova` | One-way ANOVA (`F`, `df1`, `df2`, `SS`/`MS`, `etaSquared`) | Long (`1 group + 1..16 values`) or wide (`2..16 values`) | Optional pairwise Welch post-hoc contrasts with Holm/BH adjusted p-values |
| `chi_square` | Pearson chi-square test of independence (`df`, `cramersV`, expected table) | `2 categorical values` + `0..4 strata groups` | Reports `minExpected`, `sparseCellsLT5`, `sparseCellsLT1`, and explicit sparse-cell warnings |
| `fisher_exact` | Exact hypergeometric test for 2×2 tables | `2 categorical values` + `0..4 strata groups` | Log-scale `math.Lgamma` + `logSumExp` prevents overflow/underflow; rejects non-2×2 tables (never silently switches) |

## Options, Multiplicity, Resampling & Invariants

- **Alternatives:** `"two.sided"` (default), `"less"`, `"greater"` (ANOVA and Chi-square require `"two.sided"`).
- **Alpha:** `0 < alpha < 1` (default `0.05`); computes `(1 - alpha)` two-sided or one-sided confidence intervals where defined.
- **P-value adjustment (`adjust`):** `"none"`, `"holm"` (default for ANOVA contrasts and multi-outcome families), `"bh"` (Benjamini–Hochberg FDR). Every row reports `adjustMethod`, `adjustFamily`, `familySize`, `pValue`, `logP`, and `adjustedP`.
- **Seeded resampling (`seed`, `resamples` in `100..10000`):** deterministic single-stream Go `math/rand/v2` PCG (`pcg64(seed,1)`) in fixed reduction order; capped at `resamples * N ≤ 2,000,000` before allocation and cancellable every 64 resamples; emits permutation `resampleP`, `monteCarloSE`, bootstrap percentile CI (`bootstrapLower`, `bootstrapUpper`), and exchangeability warnings.
- **Provenance & drill-through:** every `AnalysisRow` retains exact sorted 1-based physical worksheet row numbers (`sourceRows`) accessible via `Drill` / `resultIndex`.
- **Guardrails:** never infers causality; never silently switches tests (e.g. 3×3 to `fisher_exact` or 3 groups to `welch_t` fails with actionable errors); degenerate all-missing, constant, or tiny groups return structured statuses (`insufficient` / `constant`) with zero `NaN`/`Inf` values.

## Reference Accuracy & Tolerances

Validated against `internal/spreadsheets/testdata/inference_reference.json` (generated with an independent 60-digit `Decimal` + exact `Fraction` combinatorics oracle matching R 4.6.0 `stats::t.test`, `wilcox.test`, `aov`, `chisq.test`, `fisher.test`):

- **Tolerance:** `|got - ref| ≤ 1e-12 + 1e-9 * |ref|` for all well-conditioned test statistics, df, SE, CIs, raw/adjusted p-values, and `logP` (including extreme Fisher `[[80, 0], [0, 80]]` at `logP = -107.44546095894171`, `p = 2.172847266293351e-47`).
- **Large-offset conditioning:** shifted compensated summation keeps `1e9 + x` datasets accurate to `≤ 1e-6` (bounded only by float64 input precision at `1e9`).

## Verification Commands & Benchmarks

```bash
go test -race -count=1 ./internal/spreadsheets/... ./internal/app ./internal/desktop ./internal/mcp \
  -run 'Inference|Hypothesis|Analysis'
go vet ./internal/spreadsheets/... ./internal/app ./internal/desktop ./internal/mcp
go test -run='^$' -bench='BenchmarkInference' -benchmem ./internal/spreadsheets
```

Measured on Apple M4 (`darwin/arm64`):
- `BenchmarkInferenceWelchT1000` (1,000 rows, 2 groups): `0.53 ms/op`, `278 KiB/op`, `17,927 allocs/op`
- `BenchmarkInferenceAnova500x4` (500 rows, 4 groups + 6 Holm pairwise Welch contrasts): `0.37 ms/op`, `164 KiB/op`, `9,074 allocs/op`
