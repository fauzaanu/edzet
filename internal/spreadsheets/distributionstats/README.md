# Edzet offline distribution statistics

Call `distributionstats.Analyze(ctx, rows, options) (Report, error)` on one immutable source snapshot. See [the executable example](example_test.go). This package uses only the Go standard library. It has no workbook, chart, network or storage dependencies.

## Adapter contract

1. Resolve filters, formulas, source revision, units and grouping in the caller. Assign each physical row a unique positive worksheet ID and a stable group key. An empty group string pools ungrouped data. For multiple typed grouping fields, use an opaque key and keep the tuple in the caller. Separate waves can be separate groups or separate calls.
2. Supply distinct field names and aligned numeric pointers in each row. Map unavailable cells to nil and retain detailed cell reasons in the caller. A nonfinite numeric input rejects the request. Pass nil weights in unit mode. Frequency mode accepts integer replication counts, with nil for unavailable weights. A group may have at most one billion units before exclusions.
3. Enable Pairs for every unordered field pair and CrossTab for the two optional categorical keys. A table-only request may omit numeric fields. Empty strings are valid categories. A nil category excludes that row from the table alone. Group and cell slices follow first occurrence. Fields and requested probabilities follow input order.
4. Inspect each estimate's Status before reading Value. Only ok has a number. Other statuses are insufficient, constant, overflow and underflow. Validation failure or cancellation returns an empty report and an error. Reject stale revisions in the caller and page large row lists before bridge delivery.

## Populations and calculations

Each summary, pair and table partitions the group's physical rows into Included, Missing and ZeroWeight IDs. Their lengths sum to Group.Rows. Missing values or weights take precedence over zero weights. Pair deletion is local to the two fields. Use Included IDs to recover scatter points from the same snapshot and Missing IDs for the missingness grid. Correlations from different pairs may use different populations.

Frequency N counts included units. Sample variance and covariance divide by N − 1 and require N ≥ 2. Population estimates divide by N and are zero for a singleton. Empty populations have no estimates. Constant margins yield zero covariance and undefined correlations. Pearson uses centered products, Spearman uses average replicated ranks and Kendall tau-b divides Concordant − Discordant by the geometric mean of UntiedX and UntiedY. The pair counters are exact int64 values. Preserve them as decimal strings in any JavaScript adapter when they exceed the safe integer range.

Type 7 percentiles interpolate at zero-based position (N − 1)p for p in [0, 1]. IQR is Q3 − Q1. Whiskers are the extreme observed values within the inclusive 1.5 IQR fences. MAD uses R's 1.4826 scale. The report records the conventions. Sparse table entries give physical counts, frequencies and source IDs. Missing combinations have zero count. RowTotals, ColumnTotals and the table population supply denominators for proportions.

Each field or pair uses O(n log n) work and O(n) scratch for n physical rows. Frequencies are never expanded. Result IDs scale with the requested fields and pairs. Limits are 100,000 rows or numeric cells, 16 fields, 32 probabilities, 256 UTF-8 bytes per label, 2,048 total summary/pair/table blocks and 4,096 observed table cells across groups. Cancellation is cooperative between chunks and bounded calculations. Power-of-two scaling and compensated sums reduce rounding error. Binary64 may lose relative precision with extreme scale differences or cancellation. Underflow diagnostics cover nonzero moments that round to zero during rescaling.

## Verification

Run from this directory.

```sh
go vet .
go test -race -shuffle=on -cover .
go test -run '^$' -bench . -benchmem -benchtime=30x .
```

The pinned [R generator](testdata/generate.mjs) explicitly replicates rows, including joint and marginal ties. Tests compare exact IDs and frequencies, then require absolute error at most 1e-12 + 1e-9 × |reference|. Separate checks cover direct pair enumeration, [NIST NumAcc1](https://www.itl.nist.gov/div898/strd/univ/data/NumAcc1.dat), invalid inputs, large offsets, extreme scales, cancellation and sparse totals. The committed fixture runs offline. Regenerate in an isolated npm workspace with R 4.6.0 via WebR 0.6.1.

```sh
work=$(mktemp -d)
npm install --prefix "$work" --ignore-scripts --no-audit --no-fund webr@0.6.1 ws@8.23.3
cp testdata/generate.mjs "$work/"
node "$work/generate.mjs" | cmp testdata/reference.json -
```

On Apple M4 macOS arm64, 30 iterations over 25,000 rows × 4 weighted fields with ties and missing cells averaged the following. Allocation totals exclude input construction and are separate from peak resident memory.

| Groups | Computation | ms/op | Bytes allocated/op |
| ---: | --- | ---: | ---: |
| 1 | Summaries | 10.19 | 3,554,945 |
| 1 | Summaries and six pairs | 34.48 | 5,139,193 |
| 25 | Summaries | 11.65 | 3,411,208 |
| 25 | Summaries and six pairs | 41.38 | 8,212,801 |

Workbook extraction, peak process memory, rendering and bridge throughput remain integration measurements.
