# Presentations module (issue #62)

## Storage

- A deck is a document with `kind = "presentation"` (migration 009 widens the kind
  CHECK to `presentation` and `spreadsheet`; schema version 10).
- Vault file: `.edzet` with frontmatter `edzet: 1`, `kind: presentation`, `deck:` (theme,
  size, default transition, layout masters). Unknown frontmatter keys are preserved.
- Database body: `<!-- edzet:deck {settings JSON} -->` line, then the slides. The vault
  layer (`internal/app/presentations.go`) moves settings between frontmatter and body.
- Slides are Marp-style: separated by `\n---\n\n`; each starts with
  `<!-- slide {json} -->`, holds `<!-- el {json} -->` blocks (text Markdown, `![alt](src)`
  for media, GFM table) and ends with `<!-- notes ... -->`. Marker-looking lines in text
  are escaped with one extra backslash. Plain Marp Markdown (no markers) is also read.
- Go (`internal/presentations`) and TS (`frontend/src/lib/presentations/deck.ts`) produce
  the same bytes; both are tested against `internal/presentations/testdata/deck.md`.

## Rendering and export

- One HTML renderer (`render.ts`) for canvas, thumbnails, show, presenter and print.
  Paragraphs are `<p dir="auto">`; colours and fonts pass `safeColor`/`safeFont`.
- Print/PDF: the webview builds a self-contained layout (images inlined) and
  `PresentationService.PrintSlides` / `SaveSlidesPDF` print or render it.
- PPTX: `internal/presentations/pptx.go` (archive/zip + encoding/xml) through the
  existing `ExportService` with format `pptx`. Thaana paragraphs get `rtl="1"`,
  `algn="r"`, `lang="dv-MV"`. Charts become native shapes (pie as a table);
  audio/video become labelled boxes.

## Merge notes for Spreadsheets

- `stores/mode.svelte.ts`: add `{ id: 'spreadsheets', kind: 'spreadsheet', ... }` to
  `workspaceModes`; `ModeSwitch` and App mode handling pick it up.
- Migration 009 already allows `kind = 'spreadsheet'`.
- MCP: presentations add one Tool Search category (14 total); expect a count bump.
- `cmd/edzet/desktop.go`: `exportService` is now a named variable shared with the
  new `PresentationService`.
