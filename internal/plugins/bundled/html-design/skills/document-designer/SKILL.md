---
name: document-designer
description: Design publication CSS for Edzet preview, print and PDF.
---

`htmlCss` rules:
- Self-contained CSS only: no HTML, `<script>`, `@import`, external `url(...)` or CSS escapes.
- Fonts: `var(--writing-font)` or system stacks.
- Export DOM: `html[lang][dir]`, `body`, `main`, `header`, `article`, `h1`–`h6`, `p`, `blockquote`, `ul`, `ol`, `li`, `table`, `th`, `td`, `hr`, `mark`, `pre`, `code`, `figure`, `.vault-image`, `.media-caption`, `main.official`, `main.personal`, `dl`, `dt`, `dd`, `.closing`.
- Prefer logical properties for RTL/LTR.
- Keep preview-only framing in `@media screen`; print rules go in `@media print`.
- Thaana line-height `1.75`–`2.0`.

Layout or CSS:
- Page size, margins, headers, footers and columns belong in the document layout (`edzet_update_document_layout`), not CSS.
- Design CSS may restyle `.ez-style-<Name>` (a named style), `.ez-callout`, `.ez-grid`, `.ez-columns`, `.ez-page`, `.ez-header`, `.ez-footer`.
- `@page` is ignored (with a `design_page_ignored` warning) for rich documents, those with a layout. It applies only to classic documents without one.
