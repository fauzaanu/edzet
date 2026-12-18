# Edzet grouped summaries, paired statistics and cross-tabs

The worksheet adapter sends one evaluated source snapshot to [distributionstats.Analyze](../../../internal/spreadsheets/distributionstats/README.md). It groups rows in source order using the complete tuple of typed values. A blank, an empty text value, a formula error, and a literal string such as `error:#N/A` remain separate groups. The shared reader limits group text to 256 bytes. The output includes one-based worksheet row IDs for drilling into the numeric observations of each metric block.

## Summary contract

- Each group and field uses its own finite numeric observations. Booleans, text, blanks and errors count as missing. The source profile also reports exclusion reasons per field.
- An optional frequency is a nonnegative integer replication count. A numeric negative, fractional or nonfinite weight stops the request with the cell reference. A missing or nonnumeric weight excludes that row. Each group allows at most one billion total frequency units, checked before dropping missing values.
- `count` is the number of included physical rows. `frequency` is their summed weight. `zeroWeight` counts rows with a valid numeric observation and zero weight. A missing observation with zero weight counts only as missing. Every result in the block drills to the same included physical rows in original order, even for `missing` and `zeroWeight`.
- The summary reports sum, arithmetic mean, minimum, maximum, sample variance with denominator N − 1, and population variance with denominator N. N is the included frequency, or the included row count without weights.
- Median, IQR and the requested percentile use R quantile type 7. At probability p, interpolate between the surrounding zero-based ranks of (N − 1)p. The recipe defaults to p = 0.5 and accepts 0 < p ≤ 1. IQR is Q(0.75) − Q(0.25). MAD is 1.4826 times the median absolute deviation from the median. Integer frequencies give the same ranks as explicit replication without allocating replicated observations.
- All-missing or zero-total groups keep their counts and report `insufficient` for every other estimate, including sum. Sample variance needs at least two frequency units. Constant data have zero variance whenever the denominator is positive.

## Paired contract

Each unordered field pair uses only rows with finite numbers on both sides. A row missing both sides counts once. Each result carries its pair-specific count, missing count and included worksheet row IDs. The engine calculates sample covariance, Pearson correlation, Spearman correlation with average ranks for ties, and Kendall tau-b. Frequency weights follow the same replication and exclusion rules as summaries. Each metric includes the physical count and the included frequency N. With N < 2 every estimate is `insufficient`. With N ≥ 2 a constant margin gives covariance zero and `constant` for the three undefined correlations. The flags `constantX` and `constantY` identify which margins have zero variance in this pair. No hypothesis tests apply.

Kendall uses a Fenwick tree of Y ranks. Each block of tied X values queries the tree before any member enters it. This excludes ties on X, and strict comparisons exclude ties on Y. Divide the concordant minus discordant count by the geometric mean of the two marginal counts of untied pairs. The implementation uses O(n log n) work and O(n) scratch per pair. No pairwise distance matrix is built.

## Cross-tab contract

Choose two categorical fields in row then column order. Optional groups partition the table and the same frequency rules apply. Blank cells, errors and missing weights exclude rows and contribute to the table-wide missing count. Empty text is a valid key. Each typed category, including its prefix, is limited to 256 UTF-8 bytes. A zero weight on an otherwise complete row contributes to neither the missing count nor the table.

Each group emits observed cells (`frequency`), then `rowTotal`, `columnTotal` and `grandTotal`. Each section follows first occurrence among included rows. The row category follows the grouping labels in `group`, and the column category appears in `column`. Totals omit the aggregated keys. Every estimate is the summed frequency. Counts and drill IDs refer to physical rows in worksheet order. Unobserved combinations have zero frequency and are omitted. A fully excluded group still emits its grand total of zero.

## Limits and precision

The shared reader permits 100,000 cells, 16 value columns and four grouping columns. The adapter checks the projected number of groups and metrics before calculation and verifies each sparse table including margins before emitting its rows. The output cap is 1,024 rows. Each field uses 12 summary rows, or 14 with frequencies. Each pair uses four rows. At 16 fields the source cap permits at most 750,000 total observation visits across the distinct field pairs before accounting for missing data. Cancellation is checked between chunks and around bounded sorts. No partial result is returned.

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

The [NIST StRD NumAcc1 dataset](https://www.itl.nist.gov/div898/strd/univ/data/NumAcc1.dat) independently certifies a mean of 10000002 and sample standard deviation of 1. The test checks that mean and the squared certified standard deviation exactly. Other tests compare Kendall against direct pair counts for 74 small samples and exercise overflow, underflow, grouped missingness, invalid weights, cancellation during calculation, and recalculation after a formula precedent changes.

The [shared R fixture](../../../internal/spreadsheets/distributionstats/testdata/reference.json) also verifies weighted sample covariance and all three weighted correlations through the adapter against explicit replication. Tests exercise formula-driven data, per-method missing counts, typed keys, exact margin drill IDs and the 1,024-result boundary.

## Local calculation benchmark

On Apple M4 macOS arm64, each unweighted benchmark used 100,000 pre-extracted cells. Summaries and correlations used 25,000 rows × 4 fields with repeated ranks. The cross-tab used 50,000 rows × 2 fields with 20 categories per axis and 400 observed cells. Run each method in its own test process from the repository root.

```sh
work=$(mktemp -d)
go test -p 1 -c -o "$work/stats.test" ./internal/spreadsheets
for method in summary correlation crosstab; do
  /usr/bin/time -l "$work/stats.test" -test.run '^$' -test.bench "^BenchmarkAnalysisStats$/^${method}$" -test.benchtime=30x -test.benchmem
done
```

| Calculation | Mean ms/op | Allocated bytes/op | Allocations/op | Peak resident bytes |
|---|---:|---:|---:|---:|
| Four summaries | 11.84 | 6,110,723 | 268 | 26,705,920 |
| Six pairs including internal summaries | 29.46 | 7,538,570 | 363 | 30,146,560 |
| Cross-tab including totals | 13.52 | 16,279,787 | 200,429 | 38,305,792 |

Per-operation metrics cover the adapter from `analysisData` to `AnalysisRow`, including the shared engine and drill IDs. Maximum resident set size covers the entire test process across 30 iterations, including runtime, test harness and input construction. These measurements exclude workbook decoding, formula evaluation, bridge delivery and rendering. They do not measure release-build p95 latency or worst-case memory.
