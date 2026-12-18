# Importing files into Edzet

In Projects, choose **Import** next to a file in the project root or a direct project subfolder. Edzet opens a new copy in the corresponding editor and leaves the original in place. Use **Add → Import** for files elsewhere, or drop files into the project. When names collide Edzet chooses an unused filename.

The sidebar hides a revision imported from that row while the copy exists. Change the source and refresh the project to import the new revision. Picking the same file again creates another copy. Hidden files, Office lock files, symlinks, oversized sources and files in deeper folders are excluded from discovery. The picker can also copy native Edzet documents, which already appear as documents in Projects.

## Format matrix

The results below describe the built-in desktop routes. macOS fixtures exercise conversion and content checks. Linux and Windows dependency information comes from the platform implementations and needs separate runtime verification.

| Source | Editor and route | What to expect |
| --- | --- | --- |
| DOCX | Docs, native | Headings, basic emphasis, lists, links, tables and embedded raster images. Page layout, floating objects and advanced Word styles can change or disappear. |
| PDF | Docs, text extraction | macOS uses PDFKit with cgo. Other builds need Poppler's `pdftotext`. Selectable Dhivehi and English survive the macOS fixture. Columns, page geometry, images and table structure are lost. |
| PPTX | Slides, native | Editable text, simple tables and embedded PNG, JPEG, GIF and WebP pictures in presentation order. Positions scale to 16:9 or 4:3. Inherited placeholders use approximate placement. Fonts, themes, backgrounds, grouped objects, animations, notes, charts, linked media and vector drawings can be lost. A deck with no supported elements fails. |
| XLSX | Sheets, native | Ordered sheets, cell values, formulas and some styles. Formula evaluation depends on Edzet's supported functions. Check charts, conditional formatting, merged cells and complex styles against the source. |
| CSV, TSV | Sheets, native | One sheet of UTF-8 comma- or tab-separated values. Leading equals signs stay literal. No styling. |
| Markdown (.md, .markdown), TXT | Docs, native | Markdown and plain text use the Markdown canvas. UTF-8 and BOM-marked UTF-16 are accepted. Markdown punctuation can affect rendering. |
| HTML, HTM | Docs, native | Converts structure and inline formatting to Markdown. Scripts, interactive behavior and exact CSS layout do not carry over. |
| DOC, RTF | Docs, system conversion | macOS uses textutil. Other systems need LibreOffice. The HTML intermediate keeps basic text and emphasis. Check tables, images and pagination. |
| ODT | Docs, system conversion or native | macOS uses textutil. Other systems extract headings, paragraphs and lists from content.xml. Complex styles and media can be lost. |
| Webarchive | Docs, macOS textutil | Basic HTML content only. |
| ODP, PPT | No built-in route | Save as PPTX first. Direct import remains a gap. |
| ODS, XLS | No built-in route | Save as XLSX to retain multiple sheets and formulas. Direct import remains a gap. |

Installed plugins may add their own named import commands and file pickers. Their extensions, limits and output depend on the plugin. They do not add formats to automatic project discovery.

## Limits and recovery

- Desktop source limits are **64 MiB** for DOCX, PPTX, PDF, DOC and ODT, **32 MiB** for XLSX, CSV and TSV, and **16 MiB** for other Docs inputs. The desktop reads the source into memory. Drag and drop also encodes a copy for transport. Split larger files or compress embedded media.
- DOCX, PPTX and ODT archives allow 1,024 entries and 128 MiB expanded. Parsed Office XML is bounded at 250,000 elements and 64 levels per part. Raster images are limited to 40 megapixels. Converted note or slide bodies are limited to 16 MiB. PPTX allows 500 slides and 20,000 imported elements.
- PDF extraction has a 20-second timeout and 16 MiB text budget. PDFKit accepts up to 2,000 pages. Unlock password-protected files before import. Run OCR on scans first. Image-only PDFs fail and image-only pages in mixed PDFs can be skipped. Edzet does not run OCR.
- macOS textutil and LibreOffice have 15- and 60-second timeouts respectively. Their HTML output is limited to 16 MiB.
- XLSX permits 4,096 archive parts, 64 MiB per expanded part and 128 MiB total read. Workbooks allow 200 sheets and 2 million imported cells. The stored workbook must fit in 32 MiB. Split large workbooks across files.
- The separate MCP document import tool accepts up to 2 MiB of decoded input. Desktop limits do not change chat attachments or plugin permissions.

## Verification

Run `go test ./internal/convert ./internal/app ./internal/spreadsheets` and `cd frontend && node --test tests/workspace.test.mjs`. Fixtures cover mixed scripts, DOCX and PPTX pictures and tables, slide relationships in a different order from filenames, workbook formulas, repeated imports, stale sources, invalid archives and editor routing. Native macOS tests also exercise PDFKit and textutil.
