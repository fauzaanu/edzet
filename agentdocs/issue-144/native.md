# Edzet native chart options · registry 1

Generated from the native chart registry. See [the evidence ledger](README.md) for verified paths and outstanding tests. A check indicates a supported control within the family. Compatibility varies by combination.

| Mark | Required roles | Stacking | Elapsed dates | Numeric scale | Point colors | Disjoint | Row series |
|---|---|---|---|---|---|---|---|
| Column | category?, value+ | grouped, stacked, percent | – | ✓ | ✓ | ✓ | ✓ |
| Line | category?, value+ | grouped, stacked, percent | ✓ | ✓ | – | ✓ | ✓ |
| Pie | category?, weight |  | – | – | ✓ | ✓ | ✓ |
| Combo | category?, value+ | grouped, stacked | – | – | – | ✓ | – |
| Bar | category?, value+ | grouped, stacked, percent | – | ✓ | ✓ | ✓ | ✓ |
| Area | category?, value+ | grouped, stacked, percent | ✓ | ✓ | – | ✓ | ✓ |
| Stepped area | category?, value+ | grouped, stacked, percent | ✓ | – | – | ✓ | ✓ |
| Doughnut | category?, weight |  | – | – | ✓ | ✓ | ✓ |
| Scatter | x, y |  | – | – | – | – | – |
| Radar | category, value+ |  | – | – | – | ✓ | – |
| Stock | category, volume?, open?, high, low, close |  | – | – | – | ✓ | – |
| Waterfall | category?, change |  | – | – | – | ✓ | – |
| Funnel | category?, level |  | – | – | – | ✓ | – |
| Histogram | value |  | – | – | – | ✓ | – |
| Pareto | value |  | – | – | – | ✓ | – |
| Box and whisker | value+ |  | – | – | – | ✓ | – |
| Bubble | x, y, size |  | – | – | – | – | – |
| Network | source, target, weight? |  | – | – | – | ✓ | – |
| Sankey | source, target, weight |  | – | – | – | ✓ | – |
| Alluvial | stage+, weight |  | – | – | – | ✓ | – |
| Chord | source, target, weight |  | – | – | – | ✓ | – |
| Projection map | key, value? |  | – | – | – | ✓ | – |
| Marker map | lat, lon, value?, label? |  | – | – | – | ✓ | – |
| Arc map | fromLat, fromLon, toLat, toLon, weight? |  | – | – | – | ✓ | – |
| Treemap | id, parent?, value, label? |  | – | – | – | ✓ | – |
| Sunburst | id, parent?, value, label? |  | – | – | – | ✓ | – |
