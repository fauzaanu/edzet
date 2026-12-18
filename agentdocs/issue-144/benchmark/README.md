# Chart renderer comparison

## Reproduce

From the repository root, use the checked-in frontend lockfile and a disposable directory for trial packages. No adapter adds an Edzet runtime dependency. The scripts use local git history for both chart implementations, pinned at 8893c3fd and b1d39463 respectively.

```sh
npm ci --prefix frontend --no-audit --no-fund
deps=$(mktemp -d)
npm install --prefix "$deps" --no-audit --no-fund --ignore-scripts --save-exact echarts@6.1.0 vega@6.4.3 playwright@1.61.1
PLAYWRIGHT_BROWSERS_PATH="$deps/browsers" "$deps/node_modules/.bin/playwright" install chromium-headless-shell
node agentdocs/issue-144/benchmark/run.mjs "$deps" chromium
node agentdocs/issue-144/benchmark/report.mjs chromium
```

For an installed headless shell, skip the browser download and append `--browser=/absolute/path/to/chrome-headless-shell` to the run command. Use `--only=corrected,canvas` for a subset or `--smoke` for a single unrecorded trial. To test the WebKit port, install `webkit` into the same prefix and substitute `webkit` for `chromium` on both Node commands. The script launches headlessly and blocks network requests in the test page. Raw results and temporary screenshots go under `agentdocs/issue-144/_bench/`. Run the complete matrix before reporting. Do not mix outputs from different revisions.

## Measurement

- Fixed 1440 × 900 page at DPR 2. Each adapter runs on a fresh page with Edzet styles inside the light app container. Trials render one 840 CSS pixel wide chart from an already evaluated snapshot in memory. No disk, bridge, model inference or formula calculation occurs in the interval.
- The fixture has one header, one mixed-script category column, 10,000 observations and four numeric series. Values follow the deterministic function in [run.mjs](run.mjs). The last observation in the fourth series is 900. The edit replaces row 5,000 of the third series with 650. Both spikes sit outside the legacy reader's first 200 observations. It represents only 800 of the 40,000 inputs. Its timings are a failure baseline.
- The original and corrected cases mount the actual Svelte component, including accessible controls where implemented. Other adapters reuse the corrected extractor. Canvas draws axes and paths directly. ECharts includes both SVG and Canvas backends in one modular import with animation, progressive work, and resampling disabled. Vega expands four columns into 40,000 records and groups them into four facets. A real pointer drag must span at least 250 CSS pixels. The benchmark then exercises a shared selection signal. Only Vega implements brushing here. The comparison does not establish feature equivalence.
- First is elapsed time through two animation frames on a fresh page after bundle evaluation. Open, Edit and Brush show p95 milliseconds for work through layout and for the same operation through two animation frames, separated by a slash. A frame callback approximates presentation. It cannot certify compositor completion. The edit recalculates the full selection and updates a mounted view. After the first sample and three warmups, the script collects 30 timed repetitions using nearest-rank percentiles.
- Elements count descendants of the chart host. Backing estimates four bytes per backing pixel for visible canvases. Active and Retained are Chromium JavaScript heap deltas after forced garbage collection, relative to the warm, disposed baseline. Active captures one open chart. Retained follows 50 open and dispose cycles, including the 30 timed trials. These omit native, raster, GPU and system memory. A single cleanup sample cannot establish a leak or certify cleanup on other hardware.
- Bundle columns report standalone minified browser entry sizes including the shared extractor, the adapter and its runtime. They exclude fixture code and app styles. Svelte is already loaded in Edzet, so standalone size overstates the incremental cost of the two native cases. The ECharts figures include both renderers. Trial bundles are temporary and never shipped.

## Observations on 18 December 2026

Apple M4 arm64 with 16 GiB RAM, macOS 27.2.1, Node 26.0.0, Svelte 5.59.2, esbuild 0.28.2 and Playwright 1.61.1. The Chromium run used an existing headless shell via the executable override. The WebKit run used Playwright's WebKit port. Neither is a native Wails test.

### Chromium

| Adapter | Mark | First | Open | Edit | Brush | Elements | Backing MiB | Active MiB | Retained MiB | JS KiB | Gzip KiB |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| legacy | line | 29.8 | 10.7 / 32.4 | 1.6 / 34.8 | — | 1641 | 0.00 | 1.47 | 0.12 | 85.1 | 31.6 |
| legacy | column | 20.8 | 10.9 / 33.2 | 1.8 / 34.4 | — | 1637 | 0.00 | 1.78 | 0.12 | 85.1 | 31.6 |
| corrected | line | 29.8 | 8.0 / 34.2 | 7.4 / 35.1 | — | 50 | 0.00 | 1.35 | 0.20 | 94.0 | 35.1 |
| corrected | column | 30.6 | 9.8 / 32.6 | 9.1 / 34.8 | — | 51 | 0.00 | 1.96 | 0.19 | 94.0 | 35.1 |
| canvas | line | 34.9 | 2.9 / 33.8 | 2.2 / 34.8 | — | 1 | 6.15 | 0.00 | 0.01 | 14.7 | 5.5 |
| canvas | column | 24.1 | 9.9 / 33.1 | 8.4 / 34.8 | — | 1 | 6.15 | 0.00 | 0.01 | 14.7 | 5.5 |
| echarts-canvas | line | 60.6 | 16.3 / 33.6 | 14.3 / 34.5 | — | 2 | 6.15 | 1.29 | 0.48 | 531.6 | 181.8 |
| echarts-canvas | column | 212.5 | 162.0 / 177.1 | 149.2 / 176.4 | — | 2 | 6.15 | 33.86 | 0.47 | 531.6 | 181.8 |
| echarts-svg | line | 55.3 | 15.9 / 33.7 | 15.5 / 34.1 | — | 41 | 0.00 | 2.15 | 0.48 | 531.6 | 181.8 |
| echarts-svg | column | 339.3 | 290.5 / 311.5 | 271.3 / 293.8 | — | 39990 | 0.00 | 41.80 | 0.47 | 531.6 | 181.8 |
| vega | line | 57.9 | 27.7 / 44.0 | 49.3 / 76.9 | 1.7 / 35.1 | 2 | 6.37 | -10.32 | -9.81 | 560.1 | 200.4 |

Browser 159.0.8154.6 · chart.ts SHA-256 prefix 3de3281889db

Chromium reported a higher disposed baseline for Vega than its subsequent live chart. Two additional frames before each forced collection reproduced the negative deltas. Those samples cannot establish active memory or retained memory for Vega. Treat values near zero for Canvas as below the resolution of this test. Its visible backing allocation is separate.

### WebKit

| Adapter | Mark | First | Open | Edit | Brush | Elements | Backing MiB | Active MiB | Retained MiB | JS KiB | Gzip KiB |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| legacy | line | 46.0 | 12.0 / 27.0 | 1.0 / 28.0 | — | 1641 | 0.00 | — | — | 85.1 | 31.6 |
| legacy | column | 44.0 | 14.0 / 27.0 | 2.0 / 29.0 | — | 1637 | 0.00 | — | — | 85.1 | 31.6 |
| corrected | line | 52.0 | 13.0 / 26.0 | 8.0 / 29.0 | — | 50 | 0.00 | — | — | 94.0 | 35.1 |
| corrected | column | 71.0 | 23.0 / 39.0 | 14.0 / 38.0 | — | 51 | 0.00 | — | — | 94.0 | 35.1 |
| canvas | line | 24.0 | 6.0 / 27.0 | 6.0 / 28.0 | — | 1 | 6.15 | — | — | 14.7 | 5.5 |
| canvas | column | 24.0 | 7.0 / 28.0 | 7.0 / 29.0 | — | 1 | 6.15 | — | — | 14.7 | 5.5 |
| echarts-canvas | line | 70.0 | 18.0 / 29.0 | 17.0 / 29.0 | — | 2 | 6.15 | — | — | 531.6 | 181.8 |
| echarts-canvas | column | 195.0 | 145.0 / 151.0 | 141.0 / 158.0 | — | 2 | 6.15 | — | — | 531.6 | 181.8 |
| echarts-svg | line | 78.0 | 22.0 / 28.0 | 21.0 / 29.0 | — | 41 | 0.00 | — | — | 531.6 | 181.8 |
| echarts-svg | column | 378.0 | 306.0 / 356.0 | 351.0 / 395.0 | — | 39990 | 0.00 | — | — | 531.6 | 181.8 |
| vega | line | 72.0 | 50.0 / 64.0 | 78.0 / 84.0 | 3.0 / 28.0 | 2 | 6.37 | — | — | 560.1 | 200.4 |

Browser 26.5 · chart.ts SHA-256 prefix 3de3281889db

## M0 recommendation

Keep the corrected Svelte SVG path for the three current marks. Both browsers show the final spike in the corrected line and column views. The legacy views lose it. The corrected view includes a legend, counts and a keyboard-reachable source table. A standalone render grew by about 3.5 KiB gzipped from the legacy entry. The corrected component opened and refreshed within 39 ms at p95 in this browser-only test.

For 10,000 categories, even a correct full-range column calculation cannot make four adjacent subpixel bars distinguishable. In both engines the corrected view shows the upper envelope and an overlap warning. The direct Canvas and ECharts column trials lost a clearly visible final spike at the tested scale. Their line trials retained it. The native and trial titles also differ in ordering for mixed-direction text. Review these behaviors again before changing backends. A denser interactive view needs explicit reduction semantics, extrema and gap preservation, drill-through, and a table. Avoid deriving statistics from screen marks.

The direct Canvas trial had low line drawing overhead. Investigate it with a bounded scene if the workload grows. ECharts SVG needed nearly 40,000 elements for the same column workload. Its Canvas adapter reduced element count, with a substantial Chromium heap cost. Vega demonstrated linked selection across four charts, but it copied each input number into a separate tuple and needed a second dataflow. Neither external library justified adding a runtime dependency for this slice.

These results leave the proposed release gates open. Repeat on an 8 GiB reference system with a headless bridge harness, style-only patches, independent process memory and native timings. Verify keyboard operation, actual assistive technology, print fidelity, zoom and safe resource disposal for any future adapter. No three-dimensional, geographical or animated workload was tested.

## Related Go measurements

A separate extraction run on the same machine used Go 1.26.2 and 30 samples per input. The dense 203 × 15 profile took a median 645.1 µs ±4%, 156.5 KiB and 14.07k allocations per operation. The dense 10,000 × 4 profile took 8.893 ms ±1%, 2.061 MiB and 209.7k allocations. Each cell in that benchmark is a numeric literal. The Go fixture has no category labels or headers and therefore differs from the browser input. These timings exclude chart rendering and cannot be added to the browser measurements to estimate end-to-end latency.

```sh
go test ./internal/spreadsheets -run '^$' -bench '^BenchmarkPreviewChart$' -benchmem -count=30 -benchtime=100ms > agentdocs/issue-144/_bench/go.txt
go run golang.org/x/perf/cmd/benchstat@v0.0.0-20261209194708-331cfee220ce agentdocs/issue-144/_bench/go.txt
```
