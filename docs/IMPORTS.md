# Importing files into Edzet

In Projects, choose **Import** next to a file in the project root or a direct project subfolder. Use **Add → Import** for files elsewhere, or drop files into the project. Edzet opens an editable copy in Docs, Slides or Sheets and leaves the original in place. When names collide Edzet chooses an unused filename. A dismissible reminder in the editor lists features worth comparing with the original. It gives general guidance for that editor and does not detect every difference in a specific file.

The sidebar hides a revision imported from that row while the copy exists. Change the source and refresh the project to import the new revision. Picking the same file again creates another copy. Hidden files, Office lock files, symlinks, oversized sources and files in deeper folders are excluded from discovery. The picker can also copy native Edzet documents, which already appear as documents in Projects.

## Optional local converters

**ODP, PPT, ODS and XLS require a local LibreOffice installation** with the appropriate Impress or Calc filters. Edzet looks for an executable named `soffice` or `libreoffice` on PATH, in the system and user Applications folders on macOS (LibreOffice.app), and under Program Files on Windows. The picker and project list hide these formats if the executable is missing. Dropping one explains how to install the dependency or save as PPTX or XLSX first. An executable alone cannot guarantee that a particular filter works. Binary PPT and XLS inputs must use the Office compound file format. Earlier raw BIFF streams, mislabeled files and password-protected documents may fail.

Conversion runs locally in a temporary directory with a fresh profile configured to disable macros and block untrusted links. Edzet passes a copy to LibreOffice and validates the resulting PPTX, XLSX or DOCX before writing to the vault. This is not an OS sandbox. Use an up-to-date converter and open files from trusted sources. There is no need to start LibreOffice manually.

## Desktop fidelity matrix

| Source | Editor and route | What carries over | What to check |
| --- | --- | --- | --- |
| DOCX | Docs, native | Editable headings, lists, links, tables, common run fonts, sizes and colors, direction, page breaks, inline and floating raster images. The final section supplies page dimensions, margins and up to four columns. | Word style inheritance, mixed sections, irregular columns, exact line heights, headers, footers, complex tables and absolute or overlapping anchors. Square, tight and through wraps become rectangular floats when the side can be determined. |
| DOC, ODT, RTF | Docs, preferably through DOCX with LibreOffice | The rich route can retain pictures, text wrapping, tables and pagination. Without that route macOS uses textutil. Other systems read ODT text natively and require LibreOffice for DOC and RTF. | The intermediate can change placement and paragraph direction. The fallback keeps mostly text and simple emphasis or lists. |
| HTML, HTM | Docs, native | Structure, links and emphasis. Selected inline direction, alignment, size, color and page breaks. Base64 data images in PNG, JPEG, GIF and WebP can retain size and left or right floats. | Linked images use alt text. Scripts, external stylesheets, arbitrary CSS, interactive content and precise browser layout are omitted. |
| PDF | Docs, text extraction | Selectable text and explicit breaks between nonempty text pages. macOS with cgo uses PDFKit. Other builds need Poppler's pdftotext. | Reading order, original page size, columns, images, typography, blank or scanned pages and table structure are lost or can change. Text may reflow onto additional pages. Unlock files and run OCR on scans first. |
| Markdown (.md, .markdown), TXT | Docs, native | UTF-8 and BOM-marked UTF-16 text on the Markdown canvas. | Markdown and frontmatter syntax can affect plain text. |
| Webarchive | Docs, macOS textutil | Basic HTML content. | Linked resources, styling and interaction. |
| PPTX, ODP, PPT | Slides, native PPTX reader after any required conversion | Presentation order, editable text, simple tables and shapes, notes, hidden slides, common theme colors and fonts, inherited placeholder geometry, master artwork and embedded raster pictures. Nested groups become separate editable items. Complete cached bar, line and pie charts can become editable charts. | Custom canvases are scaled uniformly and centered in 16:9 or 4:3. Check missing fonts, mixed runs, bullets, crops, effects, group rotation and flips. Chart data is a snapshot without workbook links. Animations, transitions, complex vectors and linked media can disappear. Decks without supported content fail. |
| XLSX, ODS, XLS | Sheets, native XLSX reader after any required conversion | Sheet order and RTL direction, values, formulas including common shared A1 formulas, 1904 date adjustment, basic styles, row heights, column widths, frozen panes, simple validation and conditional formatting, fit to width and repeated top rows. Local rectangular bar, line and pie chart ranges can become live charts. | Unsupported functions can return errors. Untranslatable shared followers may use cached values or be blank. Check merged cells, hidden rows, drawings, fonts, custom formats, chart axes and print layout. Charts appear in the chart panel. XLSX re-export omits rules and charts. |
| CSV, TSV | Sheets, native | One sheet of UTF-8 comma- or tab-separated values. Leading equals signs stay literal. | No styles, formulas or additional sheets. |

Installed plugins may provide separate named import commands and file pickers. They do not add formats to automatic project discovery.

## Limits and recovery

- Desktop sources allow **64 MiB** for DOCX, PPTX, ODP, PPT, PDF, DOC and ODT, **32 MiB** for XLSX, ODS, XLS, CSV and TSV, and **16 MiB** for other Docs inputs. Drag and drop also encodes a copy for transport.
- Office conversions time out after 60 seconds each. Converted PPTX and DOCX are limited to 64 MiB, XLSX to 32 MiB and HTML to 16 MiB. These checks apply to completed output. Allow free disk space for intermediate files. macOS textutil times out after 15 seconds.
- DOCX, PPTX and OpenDocument archives passed to the converter allow 1,024 entries and 128 MiB expanded. The native Word and presentation XML parser limits each part to 250,000 elements and 64 levels. Raster images are limited to 40 megapixels. Converted note and slide bodies allow 16 MiB. Presentations allow 500 slides and 20,000 imported elements. Supported slide charts allow 32 series and 1,024 points per series.
- PDF extraction allows 20 seconds, 16 MiB text and 2,000 text pages. PDFKit also checks total page count. An image-only PDF fails.
- XLSX permits 4,096 archive parts, 64 MiB per expanded part and 128 MiB total read. Workbooks allow 200 sheets and 2 million imported cells. The stored workbook must fit in 32 MiB. The reader considers up to 128 chart anchors per sheet and supports local chart ranges with up to 12 series of 200 points. Split large workbooks across files.
- The separate MCP document import tool accepts up to 2 MiB of decoded input. Desktop limits do not change chat attachments or plugin permissions.

## Verification evidence

Run `go test ./internal/convert ./internal/app ./internal/spreadsheets` and, from the frontend directory, `node --test tests/workspace.test.mjs src/lib/presentations/design.test.ts`. The desktop integration test uses four real Office files in [office-import.zip](../internal/app/testdata/office-import.zip). Without LibreOffice it checks dependency handling and skips conversion. With LibreOffice it exercises picker, project revision and byte imports, colliding names, vault refresh, editor kinds, assets, formulas and unchanged sources.

The following observations come from macOS headless comparisons with LibreOffice PDF or browser source renders and reopened Edzet content. Linux and Windows runtime behavior, Microsoft Office itself and a visible desktop session were not tested.

- A bilingual landscape document retained its two pages, text to the left of a 192 × 115 pixel image, a smaller inline image and a table image in the paginated preview. DOC, ODT and RTF intermediates also retained the images. RTF paragraph alignment differed. The two-column sample moved text into column two earlier. The HTML float remained on the right. The selectable PDF retained the page break and lost the photos.
- PPTX, PPT and ODP samples retained grouped English and Thaana text, the right-hand photo, a title inherited from a layout, notes and an editable chart on an otherwise empty slide. Chart styling, font metrics and some ODP colors changed.
- XLSX, ODS and XLS samples retained the second RTL sheet, cell styles, live formulas, a column chart, a list rule, numeric highlighting and basic print settings. Only the XLSX sample retained frozen panes. Editing a precedent recalculated a shared formula. The unsupported FACT function produced an error.
- Some LibreOffice reference PDFs lacked Thaana glyphs. Edzet rendered the imported text, but those references cannot establish exact glyph or spacing fidelity.
