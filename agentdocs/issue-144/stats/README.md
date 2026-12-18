# Edzet grouped summaries and paired statistics

The Go engine evaluates the selected worksheet cells once per analysis. It groups rows in source order using the complete tuple of typed values. A blank, an empty text value, a formula error, and a literal string such as `error:#N/A` remain separate groups. The shared reader limits group text to 256 bytes. The output includes one-based worksheet row IDs for drilling into the numeric observations of each metric block.

## Summary contract

- Each group and field uses its own finite numeric observations. Booleans, text, blanks and errors count as missing. The source profile also reports exclusion reasons per field.
- An optional frequency is a nonnegative integer replication count. A numeric negative, fractional or nonfinite weight stops the request with the cell reference. A missing or nonnumeric weight excludes that row. Each group allows at most one billion total frequency units, checked before dropping missing values.
- `count` is the number of included physical rows. `frequency` is their summed weight. `zeroWeight` counts rows with a valid numeric observation and zero weight. A missing observation with zero weight counts only as missing. Every result in the block drills to the same included physical rows in original order, even for `missing` and `zeroWeight`.
- The summary reports sum, arithmetic mean, minimum, maximum, sample variance with denominator N − 1, and population variance with denominator N. N is the included frequency, or the included row count without weights.
- Median, IQR and the requested percentile use R quantile type 7. At probability p, interpolate between the surrounding zero-based ranks of (N − 1)p. The recipe defaults to p = 0.5 and accepts 0 < p ≤ 1. IQR is Q(0.75) − Q(0.25). MAD is 1.4826 times the median absolute deviation from the median. Integer frequencies give the same ranks as explicit replication without allocating replicated observations.
- All-missing or zero-total groups keep their counts and report `insufficient` for every other estimate, including sum. Sample variance needs at least two frequency units. Constant data have zero variance whenever the denominator is positive.

## Paired contract

Each unordered field pair uses only rows with finite numbers on both sides. A row missing both sides counts once. Each result carries its pair-specific count, missing count and included worksheet row IDs. The engine calculates sample covariance, Pearson correlation, Spearman correlation with average ranks for ties, and Kendall tau-b. With fewer than two complete pairs every estimate is `insufficient`. A constant margin gives covariance zero and `constant` for the three undefined correlations. No weights or hypothesis tests apply to these pair statistics.

Kendall uses a Fenwick tree of Y ranks. Each block of tied X values queries the tree before any member enters it. This excludes ties on X, and strict comparisons exclude ties on Y. Divide the concordant minus discordant count by the geometric mean of the two marginal counts of untied pairs. The implementation uses O(n log n) work and O(n) scratch per pair. No pairwise distance matrix is built.

## Limits and precision

The shared reader permits 100,000 cells, 16 value columns and four grouping columns. The engine checks the number of groups and metrics before computing results. The output cap is 1,024 rows. Each field uses 12 summary rows, or 14 with frequencies. Each pair uses four rows. At 16 fields the source cap permits at most 750,000 total observation visits across the distinct field pairs before accounting for missing data. Cancellation is checked between chunks and around bounded sorts. No partial result is returned.

The engine uses compensated reductions, power-of-two scaling and centering around an observed value. Covariance and variance are rescaled separately from correlations so an overflowing covariance can still have a meaningful correlation. A nonfinite estimate yields `overflow`. A nonzero scaled moment rounded to zero on rescaling yields `underflow`. Unavailable estimates have no numeric value. These checks cannot recover distinctions already lost in binary64 input or guarantee relative accuracy under extreme cancellation or large differences in magnitude. Display rounding does not feed the calculations.

## Independent checks

The fixture generator uses WebR 0.6.1 with R 4.6.0 and checks both versions. Run it from a temporary npm directory. Edzet has no runtime R dependency. From the repository root, use the following commands to reproduce the comparison without overwriting the committed fixture.

```sh
work=$(mktemp -d)
npm install --prefix "$work" --save-exact --no-audit --no-fund webr@0.6.1 ws@8.23.3
cp agentdocs/issue-144/stats/generate.mjs "$work/"
node "$work/generate.mjs" "$work/analysis_stats_r.json"
cmp internal/spreadsheets/testdata/analysis_stats_r.json "$work/analysis_stats_r.json"
go test -p 1 ./internal/spreadsheets -run AnalysisStats -count=1
```

Seven summary and six paired fixtures cover independent ties, inverse order, missing rows, integer frequencies, a replicated singleton, constants, large offsets and near collinearity. Tests compare the exact selected row IDs, counts and unavailable statuses. Numeric tolerance is 1e-12 + 1e-9 × |reference|. Regeneration was byte-identical. The fixture SHA-256 is `8bf6d106479465b6fff5ab76ba1846c5ef978751dacf11cce2fe089d2cee25c8`.

The [NIST StRD NumAcc1 dataset](https://www.itl.nist.gov/div898/strd/univ/data/NumAcc1.dat) independently certifies a mean of 10000002 and sample standard deviation of 1. The test checks that mean and the squared certified standard deviation exactly. Other tests compare Kendall against direct pair counts for 74 small samples and exercise overflow, underflow, grouped missingness, invalid weights, cancellation during a second field, and recalculation after a formula precedent changes.

## Local calculation benchmark

Run `go test -p 1 ./internal/spreadsheets -run '^$' -bench '^BenchmarkAnalysisStats$' -benchtime=30x -benchmem` on a deterministic 25,000 × 4 input with repeated ranks. The Apple M4 macOS arm64 run measured the following averages.

| Calculation | Milliseconds per operation | Allocated bytes per operation | Allocations per operation |
|---|---:|---:|---:|
| Four unweighted summaries | 9.16 | 3,315,492 | 82 |
| Six pairs with all four statistics | 26.67 | 10,716,776 | 98 |

These means cover the statistics engine with pre-extracted numeric values. Workbook decoding, formula evaluation, browser work, peak memory, and release-build p95 timing remain outside this benchmark.
