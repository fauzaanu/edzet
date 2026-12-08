# Spreadsheets module (#63): integration notes

- Storage: a spreadsheet is a document with `kind: spreadsheet`. The vault file keeps workbook metadata under the
  `workbook:` frontmatter key and one `## Sheet` section of `A1<TAB>value` lines per sheet. In SQLite the body is
  `<!-- edzet:workbook {json} -->` followed by the same sheet text (`internal/spreadsheets/format.go`).
- Migration 009 rebuilds `documents` so the kind CHECK allows `spreadsheet` and `presentation`, then re-runs 008
  (FTS). schemaVersion is 10. The Presentations branch needs no rebuild of its own.
- Formula engines: Go (`internal/spreadsheets`) and TS (`frontend/src/lib/spreadsheets/formula.ts`) both run
  `internal/spreadsheets/testdata/formulas.json`. Add cases there for both.
- Mode: `frontend/src/lib/stores/mode.svelte.ts` (`'documents' | 'presentations' | 'spreadsheets'`), `ModeSwitch.svelte`
  in the masthead. `modeForKind` maps `presentation` already; Presentations adds its button and home.
- `editor.attach(save)` lets a view that edits the open document itself save on every `editor.flush()`.
- MCP: 11 tools in the `spreadsheets` category (`internal/mcp/spreadsheets.go`). Merge `mcp_test.go` expected
  list and `search_test.go` category count (now 14) with other branches' additions.
- Regenerate bindings (`make bindings`) after merging branches that add services.
