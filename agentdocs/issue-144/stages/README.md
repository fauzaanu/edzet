# Stage calculations and SVG export

A waterfall or funnel accepts one numeric column and an optional leading category column. It preserves source order and allows up to 128 observations, including gaps. Each stage references the physical value cell, including for disjoint and cross-sheet selections. Missing observations stay in place and have a reason instead of a numeric value.

A waterfall starts at zero. The first numeric value sets the opening level. Later signed changes use compensated summation. A gap keeps the running level. An explicit subtotal must name a distinct numeric observation after the opening value and match the running balance within a relative tolerance of 1e-12. Its bar starts at zero and leaves the balance unchanged. A subtotal of 13 after 10, +7 and −4 therefore leaves 13. Nonfinite running totals fail at the contribution cell.

Funnels use nonnegative levels, with width relative to the largest observed level. A later stage may grow. The display distinguishes a missing stage, zero, and a positive width below one pixel. The export grows vertically after twelve observations.

Run `go test -p 1 ./internal/spreadsheets -run '^TestStage' -count=1`. The shared fixture in `internal/spreadsheets/testdata/stages_reference.json` records hand-calculated balances and levels. Headless Chromium review in `_svg/` covered signed openings, zero, gaps, subtotals, 128 observations, a widening funnel, a single unlabeled source, mixed-direction text, extreme ratios and extended height. Screenshots are private.
