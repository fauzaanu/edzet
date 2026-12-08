# Spreadsheets module (#63): integration notes

- Storage: a spreadsheet is a document with `kind: spreadsheet`. The vault file keeps workbook metadata under the
  `workbook:` frontmatter key and one `## Sheet` section of `A1<TAB>value` lines per sheet. In SQLite the body is
  `<!-- edzet:workbook {json} -->` followed by the same sheet text (`internal/spreadsheets/format.go`).
- Migration 009 (shared with Presentations) rebuilds `documents` so the kind CHECK allows `presentation` and
  `spreadsheet`, then re-runs 008 (FTS). schemaVersion is 10.
- Formula engines: Go (`internal/spreadsheets`) and TS (`frontend/src/lib/spreadsheets/formula.ts`) both run
  `internal/spreadsheets/testdata/formulas.json`. Add cases there for both.
- Limits: formula chains over 512 cells evaluated from the far end are `#REF!` (bulk reads run top-down, so
  running totals evaluate); nesting over 128 is a parse error. XLSX reads allow 64 MiB per part, 128 MiB in all.
- Mode: `workspaceMode` in `frontend/src/lib/stores/mode.svelte.ts`, one `workspaceModes` entry per module.
- `editor.attach(save)` lets a view that edits the open document itself save on every `editor.flush()`.
- MCP: 11 tools in the `spreadsheets` category (`internal/mcp/spreadsheets.go`); 16 categories in all.
- Regenerate bindings (`make bindings`) after merging branches that add services.
