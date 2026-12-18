# Edzet offline graph geometry

Import `edzet/internal/spreadsheets/graphlayout` from the spreadsheet adapter.
The package uses the Go standard library and accepts a caller-owned context.
It reads no files or workbook state. See [runnable examples](example_test.go).

| Entry point | Input | Result |
| --- | --- | --- |
| `Network(ctx, graph, Options{Seed: 17})` | Node and edge tables | `NetworkScene` with resolved options, centers and cubic curves |
| `Sankey(ctx, graph)` | Directed acyclic graph | `FlowScene` with blocks and vertical ribbon endpoints |
| `Alluvial(ctx, rows)` | One `Path` per source row | `FlowScene` with consecutive stages |
| `Chord(ctx, graph, directed)` | Directed observations, cycles allowed | `ChordScene` with sectors and angular ribbon endpoints |

Each function returns a scene and an error. Discard the result on error.
Pass the preview job context for cancellation. Preserve the source revision,
bindings, stable IDs and resolved options for replay. Recompute geometry on
refresh. Page the returned arrays by encoded byte size before bridge transfer.
The full scene can exceed 256 KiB. Budget concurrent jobs in the caller.

## Mapping and validation

- Map explicit nodes, including isolated ones, to `Node{ID, Label, Ref}`.
  A blank label can display the ID. Repeated labels are legal. Use separate
  stable, unique edge IDs and exact source and target IDs. Set `Ref` to the
  source cell or row key for drill-through. Input order does not define identity.
- Validate typed cells before constructing Go values. A missing Go number
  defaults to zero. Exclude and report blanks and errors upstream. Set weight
  to one explicitly for an unweighted network. Real zeroes retain their
  topology and provenance. Negative or nonfinite weights, totals that overflow,
  unknown endpoints and duplicate IDs fail the whole request.
- Select 1–512 nodes and up to 4,096 edges. IDs and references accept up to
  256 UTF-8 bytes, labels 1,024 bytes. IDs cannot be whitespace only.
  Text must be valid UTF-8 without NUL. Escape text in the renderer.
- For stage columns supply 2–64 nodes per path, equal lengths, a unique
  row ID, weight and row reference. Each transition counts as one edge.
  Category and row IDs reserve three bytes for a zero-based `00:` stage
  prefix. A link ID uses its starting stage. Equal IDs in different columns
  are separate categories. Within one stage, category labels must agree.
  The first row by ID supplies the block reference. Each ribbon retains
  the individual row reference. Join incident links to recover all rows.

## Drawing and diagnostics

All scenes sort nodes and edges by exact ID. Parallel observations stay
separate. Every vertex reports incoming and outgoing weight and incident edge
count. A self-loop contributes twice to degree. Never infer isolation from a
zero weight. All geometry uses float64.

**Network.** Fit the unit square uniformly. Draw a cubic from the source
center through `Control1` and `Control2` to the target center. Add arrows
according to the binding. Zero options select force mode, seed 0 and 64
iterations. Force accepts 1–200 iterations and uses pairwise repulsion and
weighted attraction independent of direction. Runtime scales with iterations
times the sum of squared node count and edge count. The seed initializes
Go rand/v2 PCG with stream arguments (seed, 1). The force layout draws X
then Y in node order. Radial and packed modes draw one rotation and require
zero iterations. Packed places high-degree nodes on inner concentric rings.
Centers do not account for label or image sizes.

**Sankey and alluvial.** X is the normalized stage position. Inset it for
bar width. Draw each block over its Y span. Connect the source's right side
at `From` to the target's left side at `To`. Heights share one global scale.
Zero spans consume no weight. Longest paths determine stages. Cycles,
including zero-weight cycles, return an offending edge and reference.
`Difference` equals incoming minus outgoing. Show `Imbalanced` for internal
nodes with absolute difference above 1e-12 times the larger total. Sources
and sinks retain signed differences. No synthetic balancing links are added.

**Chord.** Measure radians clockwise from the top. Each end occupies a
share of available angle proportional to its weight divided by twice the
total weight. Directed sectors stack outgoing ends before incoming ends.
Undirected sectors interleave ends by edge ID. Suppress arrows there.
Reciprocal weights remain independently inspectable in both modes.

Flows and chords require positive total weight. If a positive ribbon collapses
or its width loses more than 1e-8 relative precision, split the selection.
Use original weights for data tables and totals.

## Verification

Run from the repository root.

```sh
go test -race -shuffle=on -cover ./internal/spreadsheets/graphlayout
go vet ./internal/spreadsheets/graphlayout
go test -run '^$' -bench . -benchmem ./internal/spreadsheets/graphlayout
```

The [hand-calculated ledger](testdata/transfer.json) includes parallel links,
a zero and a three-unit discrepancy. The benchmark uses 512 nodes with 4,096
edges or 1,024 five-stage rows. It measures Go layout only. Workbook bindings,
rendering, accessible tables, export and interactive highlighting belong to
the integrating chart layer.
