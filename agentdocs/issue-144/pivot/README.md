# Pivot calculation checks

## Recipe semantics

The pivot visits the full selected range after header handling. Group and
column keys are typed. A text label such as `1` stays distinct from the
number 1. Empty cells, empty strings and formula errors form distinct groups.
A date bin requires an evaluated date serial in calendar years 1900–9999.
ISO dates are parsed by the normal worksheet evaluator. Bins use the UTC
calendar day and return `YYYY`, `YYYY-Qn` or `YYYY-MM`. An invalid date
stops the run with the source address.

Each value field and each named calculation receives the selected measures.
Calculations apply +, −, × or ÷ to two numeric source fields on each
observation before reduction. The recipe stores the ASCII operators.
Division by zero, numeric overflow and underflow, missing or nonnumeric
operands, and nonfinite operands appear in the exclusion profile.
Count means included finite numbers. An empty numeric population has count
zero and no sum, mean, minimum or maximum. The engine records missing
observations separately. A compensated sum with binary rescaling keeps
representable means available even when the unscaled sum overflows.

The pivot emits only observed row and column group combinations. Enabling
totals adds every observed pair of grouping prefixes. A shorter key denotes
a subtotal and two empty keys denote the grand total. A subtotal is computed
from the original observations. Its mean therefore respects unequal group
sizes. Column keys retain first occurrence within each branch.

Top ranks complete row keys by the first field and first measure across all
columns. Ties use first occurrence and undefined scores follow defined ones.
After the highest N keys are selected, source, ascending or descending order
controls the display. Each discarded key contributes to an `(Other)` child
of its deepest retained ancestor. A literal source label `(Other)` is
distinct because it retains its type prefix. Branches stay together and
each parent subtotal follows its children.

Percent means 100 times the result divided by the full grand aggregate
for the same field and measure. A zero or unavailable denominator yields
`undefined_total`. Running values accumulate visible leaf groups and residuals
in display order, independently for each column key. Parent subtotal and
grand rows retain their raw aggregates. Both display transforms support sum
and count. Drill-through returns included worksheet row numbers, one-based.
Running drill lists follow displayed groups and then physical source order
within each group. Measures sharing a population share an immutable source
slice. The engine limits output to 1,024 results and fails on excess.

## Independent fixture

Python 3.15.2 generated `internal/spreadsheets/testdata/analysis_pivot_reference.json`
with the standard library's Fraction and date implementations. The generator
independently filters the source for each pair of grouping prefixes. The
fixture contains 120 populations, five measures per population, two levels
on each axis, quarter boundaries, one missing revenue, an error, a zero
divisor, unequal group sizes and two calculated fields. The Go test checks
all 600 results, inclusion lists, missing counts and defined or undefined
states. Numeric tolerance is 1e-12 absolute plus 1e-9 relative.

Additional tests cover date errors, typed keys, ties, nested residuals,
per-column running and percentage values, edited formula inputs, drill
paging, invalid recipes, cardinality caps, cancellation, cancellation of
opposite numeric terms and overflow. This fixture checks pivot arithmetic.
It provides no independent R, NIST or desktop spreadsheet application result.

## Reproduction

Run from the repository root. The first command regenerates the fixture.

```sh
python3 agentdocs/issue-144/pivot/reference.py
go test -p 1 ./internal/spreadsheets -count=1
go test -p 1 ./internal/spreadsheets -run '^$' -bench '^BenchmarkPivot' -benchmem -benchtime=1x -count=1
go test -p 1 ./internal/spreadsheets -run '^$' -bench '^BenchmarkPivot' -benchmem -benchtime=1x -count=30
```

On 18 December 2026, Go 1.26.2 darwin/arm64, Apple M4, after one warmup,
the 30 single-operation repetitions gave these medians.

| Go pivot only | Time | Allocated bytes per operation | Allocations per operation |
|---|---:|---:|---:|
| 50,000 distinct keys, highest 10 plus residual and grand, five measures | 19.74 ms | 26,583,016 | 100,472 |
| 50,000 observations, 1,000 displayed groups, running sum | 9.31 ms | 5,941,512 | 62,109 |

The benchmarks start from evaluated fields. They exclude source extraction,
serialization, paging, rendering and application startup. Allocation totals
measure cumulative allocations, not peak heap or process memory.
