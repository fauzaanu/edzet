# Edzet offline map geometry

The package takes bytes and lookup keys supplied by the caller. It opens no files, URLs, tile services or geocoders. The executable [example](example_test.go) uses the original synthetic [island fixture](testdata/islands.geojson), version 1, under the repository license. These coordinates do not represent surveyed boundaries.

## Integration

1. Authorize and size-limit the local asset before reading it. Store its content hash, selected properties and source, license notice and dataset version with the workbook recipe. Confirm rights separately. Call `Import(ctx, data, Options{Attribution: ...})` once per asset revision. The dataset owns its decoded coordinates and is safe for concurrent reads.
2. Call `ds.Join(ctx, ids)` with the stable key column in source order. Keep a parallel vector of workbook row references and typed values. Use `Regions[i].Row` to index that vector. A value of -1 means no unambiguous match. Preserve true zero and missing values separately. Rejoin after sorting or changing keys.
3. Show every diagnostic. Codes are `duplicate-feature`, `duplicate-row`, `unmatched-feature`, `unmatched-row` and `missing-row`. Each includes the key and all zero-based indexes on that side. An unmatched key is absent on the opposite side. A duplicate key on either side prevents all matches for that key. Labels may repeat. Empty lookup keys are missing. Invalid feature keys fail import.
4. Call `ds.Project(ctx, view)` for each camera change. Use `joined.Regions[mark.Feature]` for identity and label, with zero-based `mark.Part` identifying a component of a multi-geometry. Wrap copies can repeat a component. Count records from the join, never from visible marks. Persist the view and recompute the scene on reopen.
5. Render each Point, independent LineString fragments in traversal order, or closed Polygon paths together with even-odd fill. Pixel origin is top left. For `Tiny` polygons both projected dimensions are below one pixel. Preserve the actual outline and offer an additional locator or hit target at a visible vertex. Display scene attribution in both preview and export. Escape all text and isolate mixed-direction labels. Treat scenes as internal Go data and page large outputs before bridge delivery.

## Input and limits

WGS84 GeoJSON FeatureCollection with Point, LineString, Polygon and their Multi forms. Positions are longitude, latitude and optional finite altitude (discarded). Use closed rings and split polar caps or paths wider than a world first. Custom CRS and GeometryCollection are unsupported. Feature.id or a selected top-level property must be an exact string or signed 64-bit JSON integer. Integers become decimal strings. Leading zeros in string keys remain significant. No trimming, case folding, display-name fallback or fuzzy matching occurs. NameProperty defaults to name.

Limits per call are 8 MiB input, 10,000 features, 20,000 paths including holes, 100,000 positions including closure, 50,000 lookup rows, 40,000 marks and 200,000 output positions. Parsed objects allow 256 members, keys and IDs up to 256 bytes, positions up to 256 bytes and names and each attribution field up to 1,024 bytes. Exceeding a limit fails the operation. Cancellation is cooperative between decoded items and projection chunks. Callers own job admission and bridge byte limits.

## Camera and precision

Width and height are 1–16,384 pixels. Zoom 0 fits one world horizontally and each additional level doubles scale up to 22. Longitude and latitude specify the center in degrees. The default is equirectangular. Mercator clamps latitude at approximately ±85.05113°. Edges are straight in projected space with shortest longitude wrapping. Exactly half a turn retains the input direction. Polygon holes follow the exterior across the seam. Degenerate projected rings and pole-winding rings return errors.

Tolerance is 0–8 pixels. Zero disables simplification. Depth-bounded Douglas–Peucker runs after rectangular clipping and keeps unresolved spans. Rings that would collapse or reverse orientation retain their clipped vertices. Use zero for shared borders and topology-sensitive work. This engine assumes valid simple input polygons and does not validate self-intersections, reconstruct disconnected clipped contours for stroke rendering or guarantee topology across independently simplified rings. It provides flat geometry only. Styling, globe occlusion, geodesic curves, marker clustering, licensed packs, persistence and export belong to downstream integrations.

## Verification

Run from this directory with Go 1.26.

```sh
go test -race -shuffle=on .
go test -cover .
go test -run '^$' -fuzz FuzzImport -fuzztime=10s .
go test -run '^$' -bench . -benchmem .
```

The tests use hand-calculated world coordinates, clipped areas, a known Mercator latitude, exact source joins and camera replay. The large polygon benchmark generates a 100,000-position circle and reports encoded scene bytes separately from projection time. Allocated bytes per operation measure cumulative allocations, not peak live memory.
