# Distribution charts

## Population and display

A histogram or Pareto chart takes one numeric field. Box charts take up to
32 fields and evaluate each independently. All included values contribute,
including zero. The standard chart profile records missing and excluded
inputs. Empty box fields render without a box. At count zero only the
column, count and missing count are defined. The remaining zero-valued
properties keep a uniform bridge shape and have no statistical meaning.

A full local preview can page contributing A1 addresses through
`DistributionRefs` using a zero-based display index, offset and page size of
1–200. References belong to the designated source sheet. Box exceptions
are available separately in ascending numeric order through
`DistributionOutlierRefs`. Retained profiles exclude both sets of source
lists. SVG titles include contributing cells, combining adjacent locations
without crossing excluded gaps. Coincident outlier marks share a title
listing every contributing address.

## Bins and cumulative frequency

The default regular bin count is one plus the ceiling of the base-two
logarithm of the in-range population. Regular bins include their upper
boundary. The first regular bin includes the observed minimum unless a
separate underflow bin owns that boundary. Underflow includes its threshold
and overflow is strictly greater than its threshold.

The count option supports 1–100 regular bins. Optional tails add up to two
more. A fixed width starts at the underflow cutoff or the observed minimum.
The last interval ends at the overflow cutoff or observed maximum. An
unrepresentable step or a width needing more than 100 intervals fails.
Explicit cut points instead partition the whole number line with unbounded
tails. Equal-frequency cuts use one-based ceiling ranks. Ties share a bin
and repeated boundaries collapse, with a warning. An entirely coincident
sample forms one regular bin in the absence of separate cutoffs.

The SVG uses count bars, with equal display space per interval even for
unequal numeric spans. Its short axis labels may round endpoints. Tooltips
and the profile retain exact binary64 boundaries. Pareto orders bins by
decreasing count and preserves numeric interval order on ties. Its
cumulative shares use integer counts divided by the full population. The
last share is exactly 1 for any nonempty population.

## Quartiles and whiskers

Quartiles use medians of the sorted halves. An odd sample includes its
median in both halves by default. Exclusive mode omits it. A singleton
collapses to its observed value. Whiskers end on observations within 1.5
interquartile ranges of the box. Hiding outlier marks preserves counts and
axis bounds. Optional crosses show arithmetic means. A dashed line joins
adjacent means and breaks at empty series.

For 1, 2, 3, 4, 5, 6, 50 the inclusive hinges are 2.5 and 5.5 and the
exclusive hinges are 2 and 6. Both give median 4, whiskers 1 and 6 and one
outlier at 50.

## Evidence and reproduction

The Python standard library reference uses Fraction and median for 14 box
cases. A separate interval comparison against manually chosen cut points
checks 12 histogram and Pareto cases. The Go suite also covers mixed input
types, automatic source growth, cancellation, finite arithmetic near the
binary64 limits, malformed options, source paging, changed style options,
unselected columns and an SVG for all 100,000 observations.

Run from the repository root. The first command regenerates the fixture.
The last command writes the temporary SVGs to the ignored `_screens`
directory beside this guide.

```sh
python3 agentdocs/issue-144/distribution/reference.py
go test -p 1 ./internal/spreadsheets -count=1
go run agentdocs/issue-144/distribution/render.go
```

On 18 December 2026, ten strictly headless Chromium screenshots were
visually inspected under `agentdocs/issue-144/distribution/_screens/`.
They cover ordinary, equal-frequency and tail intervals, sparse and dense
Pareto charts, mixed-script boxes, visible and hidden outliers, the mean
line, coincident values, empty fields and the 32-field limit. The second
inspection confirmed improved numeric interval labels and field IDs for
dense boxes. No external spreadsheet application or desktop window was
launched.
