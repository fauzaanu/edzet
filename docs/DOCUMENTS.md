# Documents, Vaults, Rich Documents, and Exports Guide

Rules for vault storage, one-level folders, Rich Documents (`docmodel`), exports, media, templates, HTML Design, style profiles, and legacy compatibility.

## Vault storage and SQLite boundaries

See [Importing files](IMPORTS.md) for format support, platform dependencies, fidelity, and size limits.

- Store docs as portable `.edzet` Markdown with YAML frontmatter (`edzet: 1`) in an open vault with **one-level folders** directly in the vault root (reject nested folders everywhere).
- Support full-text title/body search, duplication, document imports, reusable templates (CRUD, save from doc, apply), and print, PDF, DOCX, Markdown, and HTML exports.
- Confine vault media to `assets/` (list with doc refs & orphan detection, import, confirm delete if referenced) and MCP exports to Edzet-owned dirs via `os.Root` + symlink/traversal checks. Native save pickers stay under desktop user control.
- Use one SQLite WAL+FK connection per workspace owner; Wails and MCP share domain services; emit `workspace:changed` so views refresh without clobbering unsaved edits.

## Single-artboard designs

A `kind: design` file contains standard Edzet frontmatter and one fenced `edzet-design` JSON block. Optional `context_docs` in the frontmatter lists document IDs from the same project. Edzet indexes those references as backlinks. The file has no `edzet_layout`. Each design owns one artboard. Use Canvas cards with `cardKind: "design"` and `docId` to arrange several designs together.

```edzet-design
{
  "version": 1,
  "artboard": {
    "presetId": "ig-portrait", "width": 1080, "height": 1350,
    "backgroundColor": "#fbf6ec", "safeZonePreset": "ig-feed",
    "caption": "Island light", "altText": "Dark green lettering on cream"
  },
  "layers": [
    {
      "id": "title", "kind": "text", "x": 90, "y": 220, "width": 900, "height": 300,
      "content": "Island light", "color": "#153d33", "fontSize": 112, "autoFit": true
    }
  ]
}
```

Layers paint back to front. Their pixel coordinates use the artboard origin, including within a `group` linked by `parentId`. Rotation is in degrees about the layer center. Visibility defaults to true and opacity defaults to 1. Colors accept hex and `transparent`. Gradient stops use `offset` from 0 to 1 and `color`. Image `src` points directly to `assets/<filename>` in the vault. Focal and crop coordinates are fractions of the source image. Keep Thaana in logical Unicode order with `direction: "auto"` or `"rtl"`.

See [the version 1 fields and validation](../internal/design/scene.go), [presets](../internal/design/presets.json) and [safe zones](../internal/design/zones.json). Preserve unknown fields while editing. The editor, Canvas previews and headless exports share [one drawing routine](../internal/design/draw.js).

Drag the Layers divider, double-click it to reset to 256 px, or focus it and use the arrows (12 px), Home, End or Enter. Its saved width stays between 180 and 440 px. The canvas temporarily limits that width in a small window.

The inspector previews adjustments while dragging and commits one edit on release. Layer `effects` use `brightness`, `contrast`, `saturation` (0–3, neutral 1), `exposure` (−4 to 4), `blur` (0–100 px), `hue` (−180 to 180 degrees), `temperature`, `tint`, `vibrance`, `highlights`, `shadows` (−100 to 100) and `grayscale`, `sepia`, `invert`, `vignette` (0–1). Other neutral values are zero. Older v1 values outside the inspector ranges survive unrelated edits.

Duotone maps Rec. 709 luminance from `shadow` to `highlight`. Legacy `dark` and `light` remain readable. A `colorGrade` can tint `shadows`, `midtones` and `highlights` independently. Supply hex colors with any optional preset ID. Both effects default to full intensity when omitted and do nothing at explicit zero. Color operations preserve alpha. The shared renderer caches up to 24 processed image surfaces within a 64 MiB pixel budget.

**AI Edit** sends the original image and any enabled raster mask or artboard reference to the chosen provider. Check the preview before adding a layer or replacing its source. Select an image and choose **Split Layers** to open Decompose into Layers. Splitting requires Google: Nano Banana 3 via OpenRouter. Enter two to four names in paint order, starting with a clean background. **Apply as Cutout Layers** saves full-frame PNGs in a named group. A subject with genuine alpha keeps it. For opaque subjects Edzet removes a border-connected backdrop or uses on-device subject isolation. Regenerate with a contrasting background if extraction fails. Hide original layer leaves the source available. A single undo restores the previous scene. Like mask assets, generated files remain available for redo.

Non-text layers accept a `mask` with kind `clip-shape`, `text-clip`, `gradient`, `subject` or `alpha`, plus `invert` and `feather`. Subject masks store a grayscale PNG under `assets/` and reference it by `maskSrc`. White keeps the source pixel. Each brush or edge refinement creates a new asset so undo can restore the prior matte. Alpha masks use a vault image’s transparency or opaque grayscale values.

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

- Bundled `html-design` (default-on, toggleable in Plugins Studio) owns the HTML view/CSS editor, masthead HTML toggle, `design_html` inline action & prompt, designed PDF (`html_pdf`), saved design base for HTML exports, `edzet_get_document_design` / `edzet_update_document_design`, and the `document-designer` skill.
- When off, none appear and plain Markdown/HTML/PDF exports still work; keep `html_css` intact in SQLite and frontmatter so re-enabling restores designs.

## Writing styles

- Registers (`highest`/`އެންމެ މާތް`, `formal`/`މާތް`, `ordinary`/`އާދައިގެ`, `literary`) live in the bundled `writing-styles` skill; there is no Styles dialog, service, or MCP toolset.

## Legacy data compatibility

- Keep reading/saving `.fuse` and `.dives` in place with original extension, format keys, and opaque unknown YAML keys (no forced migration).
- Never orphan earlier-name data: keep existing app data/vault paths, copy webview storage to `com.edzet.app` without deleting originals, and keep loading earlier plugin manifests, `<vaultRoot>/.fusedocs/skills/`, env vars, and webview routes.
- Keep legacy SQLite tables and frontmatter (`style_profiles`, `style_id`, etc.) intact and inert; keep retired entities (Glossary, References, Custom Content Types, Styles, Letters, Outlines, Sections, Project Create/Delete) out of active services, MCP tools, and prompts.

## Document style profiles

- **Page & Styles** picks English (Source Serif 4), Dhivehi (Faruma body, MV Waheed headings), Automatic (from doc direction/text; leaves profile-less files untouched), or a saved custom profile (copied per doc so library edits never alter existing docs; defaults/named styles layer over profile; direct formatting wins).
- Agents inspect via `edzet_get_document_blocks`, patch via `edzet_update_document_layout` (`{"profile":"dhivehi"}`, `{"profile":"english"}`, custom `{id, name, defaults, styles}`, or `{"profile":null}` for Automatic), and override blocks via `edzet_edit_document_blocks`. Profiles live in `edzet_layout`, never retired style tables.

## Spreadsheets & formulas

- `internal/spreadsheets` (Go) and `frontend/src/lib/spreadsheets` (TS) share one formula engine, kept in lockstep against `internal/spreadsheets/testdata/formulas.json`.
- **221 supported functions (217 Excel-compatible + 4 script formulas):**
  - *Aggregation & Criteria (17):* `SUM`, `AVERAGE`, `MIN`, `MAX`, `COUNT`, `COUNTA`, `COUNTBLANK`, `COUNTIF`, `COUNTIFS`, `SUMIF`, `SUMIFS`, `AVERAGEIF`, `AVERAGEIFS`, `MINIFS`, `MAXIFS`, `SUMPRODUCT`, `SUBTOTAL`.
  - *Lookup & Reference (15):* `VLOOKUP`, `HLOOKUP`, `XLOOKUP`, `LOOKUP`, `INDEX`, `MATCH`, `XMATCH`, `CHOOSE`, `ROW`, `COLUMN`, `ROWS`, `COLUMNS`, `OFFSET`, `INDIRECT`, `ADDRESS`.
  - *Logical & Information (18):* `IF`, `IFS`, `SWITCH`, `AND`, `OR`, `XOR`, `NOT`, `IFERROR`, `IFNA`, `ISBLANK`, `ISNUMBER`, `ISTEXT`, `ISLOGICAL`, `ISERROR`, `ISNA`, `ISERR`, `ERROR.TYPE`, `NA`.
  - *Date & Time (24):* `DATE`, `DATEVALUE`, `TIME`, `TIMEVALUE`, `TODAY`, `NOW`, `YEAR`, `MONTH`, `DAY`, `HOUR`, `MINUTE`, `SECOND`, `WEEKDAY`, `ISOWEEKNUM`, `WEEKNUM`, `EDATE`, `EOMONTH`, `DATEDIF`, `DAYS`, `NETWORKDAYS`, `NETWORKDAYS.INTL`, `WORKDAY`, `WORKDAY.INTL`, `YEARFRAC`.
  - *Text & Regex (31):* `CONCAT`, `TEXTJOIN`, `TEXT`, `VALUE`, `NUMBERVALUE`, `LEN`, `TRIM`, `CLEAN`, `LEFT`, `RIGHT`, `MID`, `LOWER`, `UPPER`, `PROPER`, `FIND`, `SEARCH`, `SUBSTITUTE`, `REPLACE`, `REPT`, `SPLIT`, `TEXTSPLIT`, `TEXTBEFORE`, `TEXTAFTER`, `EXACT`, `CHAR`, `CODE`, `UNICODE`, `UNICHAR`, `REGEXMATCH`, `REGEXEXTRACT`, `REGEXREPLACE`.
  - *Math & Trig (32):* `ABS`, `ROUND`, `ROUNDUP`, `ROUNDDOWN`, `INT`, `TRUNC`, `MOD`, `POWER`, `SQRT`, `SIGN`, `CEILING`, `FLOOR`, `MROUND`, `PI`, `EXP`, `LN`, `LOG`, `LOG10`, `RAND`, `RANDBETWEEN`, `PRODUCT`, `QUOTIENT`, `GCD`, `LCM`, `FACT`, `COMBIN`, `PERMUT`, `SIN`, `COS`, `TAN`, `RADIANS`, `DEGREES`.
  - *Statistics & Distributions (38):* `MEDIAN`, `MODE`, `MODE.SNGL`, `STDEV`, `STDEV.S`, `STDEVP`, `STDEV.P`, `VAR`, `VAR.S`, `VARP`, `VAR.P`, `PERCENTILE`, `PERCENTILE.INC`, `PERCENTILE.EXC`, `QUARTILE`, `QUARTILE.INC`, `QUARTILE.EXC`, `PERCENTRANK`, `PERCENTRANK.INC`, `RANK`, `RANK.EQ`, `RANK.AVG`, `LARGE`, `SMALL`, `CORREL`, `RSQ`, `SLOPE`, `INTERCEPT`, `FORECAST`, `FORECAST.LINEAR`, `NORM.DIST`, `NORM.INV`, `NORM.S.DIST`, `NORM.S.INV`, `T.DIST`, `T.INV`, `CHISQ.DIST`, `CONFIDENCE.NORM`.
  - *Financial (17):* `PMT`, `IPMT`, `PPMT`, `PV`, `FV`, `NPER`, `RATE`, `NPV`, `XNPV`, `IRR`, `XIRR`, `MIRR`, `SLN`, `DB`, `DDB`, `EFFECT`, `NOMINAL`.
  - *Dynamic Arrays (15):* `FILTER`, `SORT`, `SORTBY`, `UNIQUE`, `SEQUENCE`, `TOCOL`, `TOROW`, `VSTACK`, `HSTACK`, `TAKE`, `DROP`, `CHOOSECOLS`, `CHOOSEROWS`, `TRANSPOSE`, `FREQUENCY`.
  - *Lambda & Functional (9):* `LET`, `LAMBDA`, `ISOMITTED`, `MAP`, `REDUCE`, `SCAN`, `BYROW`, `BYCOL`, `MAKEARRAY`.
  - *Sparkline (1):* `SPARKLINE`.
  - *Script Formulas (4):* `GO`, `PYTHON`, `PY`, `R`.
- **Script formulas, managed runtimes & trust gating:**
  - `=GO(code, [arg1...])`, `=PYTHON(code, [arg1...])` / `=PY(...)`, and `=R(code, [arg1...])` accept spreadsheet arguments and `xl("A1:B10")` range references, return scalars or 2D dynamic-array spills, and store SHA-256 content-addressed outputs in `workbook.scriptCache`.
  - **Edzet-managed isolated runtimes:** `=GO` runs offline in a zero-dependency sandboxed Go-subset interpreter built into Edzet with built-in safe packages (`math`, `strings`, `sort`, `strconv`, `regexp`, `json`, `stats`). `=PYTHON`/`=PY` (CPython 3.12.7) and `=R` (R 4.4.2) run strictly inside Edzet-managed isolated runtimes under `<appDataDir>/runtimes` (never invoking host system Python/R or `PATH`) and offer curated data libraries (Python: `numpy`, `pandas`, `scipy`, `statsmodels`, `scikit-learn`, `polars`; R: `dplyr`, `tidyr`, `data.table`, `lubridate`, `stringr`, `jsonlite`, `MASS`).
  - In **Settings → Runtimes**, choose **Add custom library** and enter one PyPI distribution (such as `requests==2.32.3` or `pydantic>=2,<3`) or one CRAN name (such as `ggplot2`). Review the registry, package and target before choosing **Approve & Install**. Packages and dependencies can run code with your operating system permissions. Approve only sources you trust. Installed libraries are shared with authorized plugins. **Remove** uninstalls the package and clears its local approval.
  - **Local per-workbook trust gating:** Script formulas never auto-run on untrusted workbooks (displaying `#BLOCKED!` or read-only cached values from `scriptCache`). Local trust is stored per workbook in Edzet's local SQLite settings (never synced inside `.edzet` files) and controlled via the Sheets trust banner and **Sheets script runtimes** modal (`ScriptTrustBanner.svelte`, `ScriptRuntimesModal.svelte`).
- **Dynamic arrays & spills:** Array-returning formulas automatically spill into adjacent empty cells, support `#` spill-range references (e.g., `=SUM(A2#)`), emit `#SPILL!` when obstructed or out of sheet bounds, and enforce bounded array sizes and lambda recursion depth (`#NUM!`).
- **Deterministic volatile evaluation:** Evaluators accept injectable clock (`now`) and PRNG (`rand`) hooks so `TODAY`, `NOW`, `RAND`, and `RANDBETWEEN` are deterministic in tests and reproducible recalculations.
- **XLSX compatibility:** Importer strips Excel `_xlfn.` / `_xlfn._xlws.` prefixes and normalizes them on evaluation; exporter re-emits `_xlfn.` / `_xlfn._xlws.` prefixes for modern functions and preserves both 1900 (including Lotus 1-2-3 leap-day serial 60) and 1904 (`date1904`) workbook date systems.
- **Formula bar assist:** `formulaCatalog.ts` and `FormulaAssist.svelte` provide 1:1 autocomplete and live parameter signature hints for all 221 functions in both light/dark themes and LTR/RTL sheets.
