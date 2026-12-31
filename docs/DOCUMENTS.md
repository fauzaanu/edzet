# Documents, Vaults, Rich Documents, and Exports Guide

Rules for vault storage, one-level folders, Rich Documents (`docmodel`), designs, spreadsheets, exports, media, templates, HTML Design, and legacy compatibility.

## Vault storage, imports, and SQLite boundaries

- Store docs as portable `.edzet` Markdown with YAML frontmatter (`edzet: 1`) in an open vault with **one-level folders** directly in vault root (reject nested folders everywhere).
- Support full-text title/body search, duplication, document imports, reusable templates (CRUD, save from doc, apply), and print, PDF, DOCX, Markdown, and HTML exports.
- **Imports:** Optional local LibreOffice converters (ODP/PPT/ODS/XLS/DOC/RTF) run on a temp copy with a fresh profile disabling macros and untrusted links (not an OS sandbox); validate outputs before writing to the vault. Full format fidelity matrix, size limits, and converter caveats live in `docs/IMPORTS.md`.
- Confine vault media to `assets/` (doc refs & orphan detection, import, confirm delete if referenced) and MCP exports to Edzet-owned dirs via `os.Root` + symlink/traversal checks. Native save pickers stay under desktop user control.
- Use one SQLite WAL+FK connection per workspace owner; Wails and MCP share domain services; emit `workspace:changed` without clobbering unsaved edits.

## Single-artboard designs

A `kind: design` file has standard frontmatter (optional `context_docs` project doc IDs indexed as backlinks; no `edzet_layout`) and one fenced `edzet-design` v1 JSON block (`version: 1`, `artboard`, `layers`). Arrange multiple designs via Canvas cards (`cardKind: "design"`, `docId`).

- **Rendering & schema:** Layers paint back-to-front in artboard-origin pixel coords (including `group` children via `parentId`); rotation is degrees around center; visibility defaults true, opacity 1; colors accept hex/`transparent`; gradient stops use `offset` 0–1 + `color`; image `src` uses `assets/<filename>`; focal/crop use source fractions; keep Thaana in logical Unicode with `direction: "auto"|"rtl"`. Preserve unknown fields. Canonical schema/presets/zones/renderer: `internal/design/{scene.go,presets.json,zones.json,draw.js}` (shared by editor, Canvas previews, and headless exports).
- **Layers pane & inspector:** Layers divider drags/keys (arrows 12px, Home/End/Enter, double-click resets 256px), clamped 180–440px (narrower in small windows). Inspector previews live and commits on release.
- **Effects & color:** `effects` ranges: `brightness`, `contrast`, `saturation` (0–3, neutral 1), `exposure` (−4..4), `blur` (0–100px), `hue` (−180..180°), `temperature`/`tint`/`vibrance`/`highlights`/`shadows` (−100..100), `grayscale`/`sepia`/`invert`/`vignette` (0–1); preserve older v1 out-of-range values on unrelated edits. `duotone` maps Rec. 709 luminance (`shadow`→`highlight`; legacy `dark`/`light` readable); `colorGrade` tints `shadows`/`midtones`/`highlights` (hex + optional preset ID). Both default full intensity, no-op at explicit 0, preserve alpha. Renderer caches <= 24 processed surfaces within 64 MiB.
- **AI Edit, Split Layers & masks:** **AI Edit** sends source + enabled raster mask / artboard reference to provider; preview before applying. **Split Layers** requires Google: Nano Banana 3 via OpenRouter (2–4 names in paint order starting with clean background) and saves full-frame PNGs in a named group (**Apply as Cutout Layers** preserves genuine alpha or extracts opaque subjects; single undo restores scene while retaining generated assets for redo). Non-text layers support `mask` (`clip-shape`, `text-clip`, `gradient`, `subject`, `alpha`, plus `invert` and `feather`); subject masks store grayscale PNGs in `assets/` via `maskSrc` (new asset per refinement for undo).

## Rich Documents (`docmodel`)

- Core feature: page setup, named styles, headers/footers, watermark, and numbering live in `edzet_layout` frontmatter (`documents.layout`, `012_document_layout.sql`, schema 13); body uses dialect 2 extensions (attribute lines, spans, `:::` containers, merged tables, fields, form controls, footnotes, math) when `edzet_layout.dialect` is `2`.
- New docs default to dialect 2; classic docs stay dialect 1 until a deliberate rich action upgrades them (after a snapshot).
- `internal/docmodel` (Go) and `frontend/src/lib/docmodel` (TS) are one model: update together, keep shared golden fixtures passing, and preserve unknown keys in `edzet_layout`.
- MCP tools: direct `edzet_update_document_layout` (JSON merge patch) and `edzet_edit_document_blocks` (atomic block-ref edits); searchable `edzet_get_document_blocks`, `edzet_get_document_report`, `edzet_get_document_syntax`. `edzet_create_document` accepts `layout` or `preset`.

## Exports and pagination

- Export rich docs Word-grade to DOCX, HTML, PDF, print, and plain Markdown with fidelity warnings instead of silent drops.
- One paginator (`internal/docmodel/assets/paginate.js`) drives preview, PDF, and print.
- Core page layout works with `html-design` off; HTML Design CSS is an optional overlay whose `@page` rules are ignored for rich docs (`design_page_ignored`).
- Presentations and spreadsheets have no `edzet_layout`; `edzet_export_document` refuses them and names their export tool.

## HTML Design bundled plugin

- Bundled `html-design` (default-on, toggleable in Plugins Studio) owns HTML view/CSS editor, masthead HTML toggle, `design_html` inline action/prompt, designed PDF (`html_pdf`), saved design base for HTML exports, `edzet_get_document_design` / `edzet_update_document_design`, and `document-designer` skill.
- When off, plain Markdown/HTML/PDF exports keep working and `html_css` stays intact in SQLite/frontmatter for re-enable.

## Writing styles & document style profiles

- Registers (`highest`/`އެންމެ މާތް`, `formal`/`މާތް`, `ordinary`/`އާދައިގެ`, `literary`) live in the opt-in bundled `writing-styles` plugin skill (default-off; no Styles dialog/service/MCP toolset).
- **Page & Styles** picks English (Source Serif 4), Dhivehi (Faruma body, MV Waheed headings), Automatic (from doc text; leaves profile-less files untouched), or a saved custom profile (copied per doc; defaults/styles layer over profile; direct formatting wins). Agents patch via `edzet_update_document_layout` (`{"profile":"dhivehi"|"english"|null|{id,name,defaults,styles}}`) — profiles live in `edzet_layout`, never retired style tables.

## Legacy data compatibility

- Keep reading/saving `.fuse` and `.dives` in place with original extension, format keys, and opaque unknown YAML keys (no forced migration).
- Never orphan earlier-name data: keep existing app data/vault paths, copy webview storage to `com.edzet.app` without deleting originals, and keep loading earlier plugin manifests, `<vaultRoot>/.fusedocs/skills/`, env vars, and webview routes.
- Keep legacy SQLite tables and frontmatter (`style_profiles`, `style_id`, etc.) intact and inert; keep retired entities (Glossary, References, Custom Content Types, Styles, Letters, Outlines, Sections, Project Create/Delete) out of active services, MCP tools, and prompts.

## Spreadsheets & formulas

- `internal/spreadsheets` (Go) and `frontend/src/lib/spreadsheets` (TS) share one formula engine in lockstep against `internal/spreadsheets/testdata/formulas.json` and `frontend/src/lib/spreadsheets/formulaCatalog.ts` (**221 functions**: 217 Excel-compatible across Aggregation 17, Lookup 15, Logical/Info 18, Date/Time 24, Text/Regex 31, Math/Trig 32, Stats 38, Financial 17, Dynamic Arrays 15, Lambda/Functional 9, Sparkline 1 + **4 script formulas**: `GO`, `PYTHON`, `PY`, `R`).
- **Script formulas & managed isolated runtimes:** `=GO`, `=PYTHON`/`=PY`, and `=R` accept args + `xl("A1:B10")` ranges, return scalars or 2D spills, and cache SHA-256 outputs in `workbook.scriptCache`. `=GO` runs offline in Edzet's zero-dep sandboxed Go-subset interpreter (`math`, `strings`, `sort`, `strconv`, `regexp`, `json`, `stats`). `=PYTHON`/`=PY` (CPython 3.12.7) and `=R` (R 4.4.2) run strictly inside `<appDataDir>/runtimes` (never host `PATH` Python/R) with curated data libraries (`numpy`, `pandas`, `scipy`, `statsmodels`, `scikit-learn`, `polars`; `dplyr`, `tidyr`, `data.table`, `lubridate`, `stringr`, `jsonlite`, `MASS`). Users approve custom PyPI/CRAN packages explicitly in **Settings → Runtimes** (shared with authorized plugins; OS permissions apply; Remove uninstalls and clears approval).
- **Local per-workbook trust gating:** Script formulas never auto-run on untrusted workbooks (`#BLOCKED!` or read-only `scriptCache`). Trust lives strictly in local SQLite settings (never synced in `.edzet`), managed via `ScriptTrustBanner.svelte` and `ScriptRuntimesModal.svelte`.
- **Dynamic arrays, volatility, XLSX & assist:** Automatic 2D spills, `#` spill refs (`=SUM(A2#)`), `#SPILL!` on obstruction/OOB, bounded array size & lambda recursion (`#NUM!`). Evaluators accept injectable `now` and `rand` hooks for deterministic `TODAY`/`NOW`/`RAND`/`RANDBETWEEN`. XLSX import/export strips/re-emits `_xlfn.`/`_xlfn._xlws.` and preserves 1900 (incl. Lotus serial 60) and 1904 (`date1904`) epochs. `formulaCatalog.ts` + `FormulaAssist.svelte` cover 1:1 autocomplete and signatures in Light/Dark & LTR/RTL.
