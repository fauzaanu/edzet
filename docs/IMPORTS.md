# Importing files into Edzet

Use **Import** next to a project root or direct subfolder file, **Add → Import** for external files, or drag-and-drop. Edzet creates an editable copy in Docs, Slides, or Sheets (picking an unused name on collision), leaves the original untouched, and shows a dismissible general fidelity reminder.

The sidebar hides a file once its current revision is imported while the copy exists; editing the source and refreshing re-enables import, and re-picking creates another copy. Project discovery skips hidden files, Office lock files, symlinks, oversized files, and subfolders deeper than one level. Native Edzet documents can also be copied via the picker.

## Optional local converters

**ODP, PPT, ODS, and XLS require local LibreOffice** (Impress/Calc filters). Edzet searches `PATH`, macOS system/user `Applications` (`LibreOffice.app`), and Windows `Program Files` for `soffice`/`libreoffice`, hiding those formats when absent (dropping one explains how to install LibreOffice or save as PPTX/XLSX). Binary PPT/XLS must be Office compound files; raw BIFF, mislabeled, or password-protected files may fail.

LibreOffice runs locally (no manual launch) on a temp copy with a fresh profile disabling macros and untrusted links; Edzet validates resulting DOCX/PPTX/XLSX before writing to the vault. This is not an OS sandbox—keep LibreOffice updated and import trusted files only.

## Desktop fidelity matrix

| Source | Editor / route | Carries over | Check / caveats |
| --- | --- | --- | --- |
| DOCX | Docs (native) | Headings, lists, links, tables, common fonts/sizes/colors, direction, page breaks, inline & floating rasters; final section page size, margins, ≤ 4 columns. | Style inheritance, mixed sections, irregular columns, line heights, headers/footers, complex tables, overlapping anchors; square/tight/through wraps → rectangular floats. |
| DOC, ODT, RTF | Docs (LibreOffice → DOCX; fallback: macOS `textutil` / native ODT text) | Rich route keeps pictures, wrapping, tables, pagination. Other OSes need LibreOffice for DOC/RTF. | Intermediate may shift placement/direction; fallback keeps mainly text, basic emphasis, lists. |
| HTML, HTM | Docs (native) | Structure, links, emphasis, inline direction/align/size/color, page breaks, base64 PNG/JPEG/GIF/WebP (size, L/R floats). | Linked images → alt text; scripts, external/arbitrary CSS, interactivity, exact layout omitted. |
| PDF | Docs (text extraction: macOS cgo PDFKit; else Poppler `pdftotext`) | Selectable text and page breaks between nonempty pages. | Reading order, page size, columns, images, typography, scans, tables lost/reflowed. Unlock & OCR first. |
| MD (`.md`, `.markdown`), TXT | Docs (native) | UTF-8 and BOM UTF-16 text on Markdown canvas. | Markdown/frontmatter syntax can affect plain text. |
| Webarchive | Docs (macOS `textutil`) | Basic HTML content. | Linked resources, styling, interactivity omitted. |
| PPTX, ODP, PPT | Slides (native PPTX post-conversion) | Order, text, simple tables/shapes, notes, hidden slides, theme colors/fonts, placeholder geometry, master art, embedded rasters; nested groups ungrouped; cached bar/line/pie charts editable. | Custom canvases scale into 16:9 or 4:3; check fonts, mixed runs, bullets, crops, effects, rotations/flips. Charts are snapshots (no workbook links). Animations, transitions, complex vectors, linked media may drop; empty decks fail. |
| XLSX, ODS, XLS | Sheets (native XLSX post-conversion) | Order, RTL, values, 217 Excel formulas (incl. shared A1, `_xlfn.` / `_xlfn._xlws.` modern functions, dynamic array spills), 1900 & 1904 date epochs, basic styles, row/col sizes, frozen panes, simple validation & conditional formatting, fit-to-width, repeated top rows; local bar/line/pie ranges → live charts. | Unsupported functions error; untranslatable shared followers → cached/blank. Check merges, hidden rows, drawings, fonts, custom formats, axes, print layout. XLSX re-export omits rules/charts. |
| CSV, TSV | Sheets (native) | Single sheet of UTF-8 comma/tab values; leading `=` kept literal. | No styles, formulas, or extra sheets. |

Plugins may add named import commands/pickers but never extend automatic project discovery.

## Limits and recovery

- **Desktop sources:** **64 MiB** (DOCX, PPTX, ODP, PPT, PDF, DOC, ODT), **32 MiB** (XLSX, ODS, XLS, CSV, TSV), **16 MiB** (other Docs). Drag-and-drop encodes a transport copy.
- **Converters:** 60 s Office timeout; completed outputs ≤ 64 MiB (PPTX/DOCX), ≤ 32 MiB (XLSX), ≤ 16 MiB (HTML); macOS `textutil` 15 s timeout.
- **Word / Slides archives & XML:** ≤ 1,024 entries, ≤ 128 MiB expanded; XML ≤ 250,000 elements/part, depth 64; rasters ≤ 40 MP; slide/note bodies ≤ 16 MiB; ≤ 500 slides, ≤ 20,000 elements; slide charts ≤ 32 series × 1,024 pts.
- **PDF:** 20 s timeout, ≤ 16 MiB text, ≤ 2,000 text pages (PDFKit also checks total pages); image-only PDFs fail.
- **XLSX:** ≤ 4,096 parts, ≤ 64 MiB/part, ≤ 128 MiB total read; ≤ 200 sheets, ≤ 2M cells, ≤ 32 MiB stored; ≤ 128 chart anchors/sheet, local chart ranges ≤ 12 series × 200 pts.
- **MCP:** Document import tool accepts ≤ 2 MiB decoded. Desktop limits do not affect chat attachments or plugin permissions.

## Verification evidence

Run `go test ./internal/convert ./internal/app ./internal/spreadsheets` and (in `frontend/`) `node --test tests/workspace.test.mjs src/lib/presentations/design.test.ts`. Integration tests use [office-import.zip](../internal/app/testdata/office-import.zip) (verifying missing-LibreOffice handling, or full picker/revision/byte imports, collisions, refresh, assets, and formulas when present).

Headless macOS checks vs LibreOffice PDF/browser renders (Linux, Windows, MS Office, and visible GUI untested): DOCX/DOC/ODT/RTF kept images (RTF alignment and 2-column breaks shifted; PDF dropped photos); PPTX/PPT/ODP kept bilingual grouped text, photo, inherited title, notes, and editable chart (chart style, fonts, some ODP colors shifted); XLSX/ODS/XLS kept RTL, styles, live/shared formulas, chart, validation, conditional formatting, and print settings (frozen panes XLSX-only; unsupported `FACT` errored). LibreOffice reference PDFs lacked some Thaana glyphs, so exact glyph/spacing parity is unverified from them.
