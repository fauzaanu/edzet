# Edzet pivot engine

`pivotengine.Run(ctx, spec, source)` computes sparse pivot rows over an
immutable evaluated snapshot. `Validate(spec)` checks the pivot recipe alone.
An invalid recipe, source error, budget rejection or context cancellation
returns an error and an empty result. The Go standard library is sufficient.

## Integration with spreadsheets

Keep workbook ownership, range and uppercase column checks, header selection,
formula evaluation, source hash, version checks and permission checks in
the caller. Preserve existing workbook limits. Map the normalized recipe
as follows inside the spreadsheets package, importing
`edzet/internal/spreadsheets/pivotengine`.

```go
recipe := pivotengine.Spec{
    Groups: s.Groups, Columns: s.Columns, Values: s.Values,
    Measures: s.Measures, DateBins: s.DateBins, Calculations: nil,
    Totals: s.Totals, ShowAs: s.ShowAs, Top: s.Top, Sort: s.Sort,
}
for _, c := range s.Calculations {
    recipe.Calculations = append(recipe.Calculations, pivotengine.Calculation(c))
}
src := pivotengine.Source{
    FirstRow: d.firstRow, Rows: d.rows,
    Fields: make(map[string]pivotengine.Column, len(d.fields)),
}
for name, values := range d.fields {
    src.Fields[name] = pivotengine.Column{
        Len: len(values),
        At: func(i int) pivotengine.Value {
            v := values[i]
            return pivotengine.Value{
                Kind: pivotengine.Kind(v.Kind), Num: v.Num, Text: v.Text, Bool: v.Bool,
            }
        },
    }
}
result, err := pivotengine.Run(ctx, recipe, src)
```

Both Kind enumerations currently order empty, number, text, boolean and
error identically. Pin this in adapter tests. Each At callback must serve
all zero-based offsets through Rows-1, remain deterministic and finish
quickly. Ranking rereads the first numeric field. Pass RowIDs for filtered
projections, using strictly increasing one-based worksheet positions.
Recompute on source edits and scope IDs to the snapshot revision.

After checking err, copy Group, Column, Field, Metric, Count, Missing,
Estimate and Status into AnalysisRow. Assign its private sourceRows from
`r.SourceRows()` for shared backing storage. Treat this view, labels and
estimate pointers as immutable. For external drill requests use
`r.Drill(offset)`, which copies at most 200 IDs and reports the full count.
Keep the result in process and page responses through the existing service.
Raw holds the original cell estimate and Denominator holds the grand
aggregate in percent mode. A nil estimate is a gap. Check Status for
insufficient, undefined_total, underflow or overflow.

Result.Excluded counts each reason once per field per input row.
Use the calculation entries to populate profile exclusions and sum them
for missing counts. Skip the former separate calculation scan. Keep the
source profiler for raw fields since it knows formula origin. Do not add
both scans' counts for the same field.

## Recipe and reconciliation

- Use up to four group levels per axis, 1–16 numeric fields, and up to
  eight named binary calculations over source fields. Each of +, -, *
  and / runs before aggregation. Invalid operands, zero divisors, overflow
  and underflow are excluded. Each field receives every requested measure
  in order. Choose sum (default), count, mean, min or max. Count includes
  only finite numeric observations. Blank, empty text, error, boolean and
  numeric group keys are distinct.
- Dates use the Edzet UTC epoch of 1899-12-30 and serials in [2, 2958466).
  Year, quarter and month match the worksheet contract. ISO week and day
  are engine options only. Keep existing schema restrictions when adapting.
- Source order is the default. Ascending and descending use the first
  field and measure across all columns. Top selects the highest N complete
  row keys before display ordering. Ties use first occurrence. Missing
  scores follow valid ones. Discarded leaves fold into (Other) under
  their deepest retained ancestor. Typed labels avoid collisions.
- Totals adds every observed row and column prefix pair after its children.
  Shorter paths denote subtotals unless they end in (Other). Two empty
  paths give the grand aggregate. Reductions use source observations,
  including residuals exactly once. Reconcile additive raw leaves only.
  A parent mean uses its own valid count. Unobserved crossings stay absent.
- ShowAs defaults to value. Percent divides by the entire field and
  measure total and multiplies by 100. Running accumulates displayed
  leaves by column path and leaves parent totals unchanged. Both accept
  sum and count only. Running drill order follows displayed groups, then
  source order within each group. Other populations use worksheet order.
- Numeric reductions use compensated float64 sums with binary rescaling.
  Extremely small terms can lose precision alongside near-overflow terms.
  No sampling or rounding is applied.

## Bounds and evidence

The engine accepts at most 1M projected rows, 100k distinct row paths,
16 MiB of row path labels, 256 bytes per typed label, 1,024 output rows
including measures, and 2M potential drill references before missingness.
Running prefixes share one extra list per column and field. Work scales
with observed crossings and required prefix updates. The caller owns
aggregate job admission, cache eviction and bridge byte limits.

Run from this package directory.

```sh
go test -run '^ExampleRun$' -v .
go test -race -shuffle=on -cover .
go vet .
python3 testdata/reference.py
go test -run '^$' -bench . -benchmem -benchtime=1x -count=31 .
```

The checked-in SQLite 3.54.1 fixture exercises tied ranks, residuals,
month boundaries, ratios, missingness, filtered source IDs and windows.
Python is needed only to regenerate it. Tests also reuse the spreadsheet
package's independent rational fixture for all 600 results. Sixty seeded
cases check every subtotal against its leaves and grand IDs against source.

Median of 30 single-operation runs after one warmup on Apple M4,
darwin/arm64, Go 1.26.2. Allocation figures are cumulative per operation.
These measurements exclude snapshot setup, workbook evaluation, transport,
rendering and peak resident memory.

| Workload | ms | Bytes allocated | Allocations |
| --- | ---: | ---: | ---: |
| 50k distinct keys, top 10, five measures and totals | 10.47 | 16,253,848 | 50,677 |
| 50k observations, 1k running groups | 6.19 | 3,205,952 | 8,130 |
| 1M observations, 100 running groups | 106.77 | 22,203,600 | 877 |
| 100k distinct keys, top 10, five measures and totals | 21.79 | 32,374,040 | 101,132 |
