---
name: document-designer
description: Design publication CSS for Edzet preview, print and PDF.
---

`htmlCss` rules:
- Self-contained CSS only: no HTML, `<script>`, `@import`, external `url(...)` or CSS escapes.
- Fonts: `var(--writing-font)` or system stacks.
- Export DOM: `html[lang][dir]`, `body`, `main`, `header`, `article`, `h1`–`h6`, `p`, `blockquote`, `ul`, `ol`, `li`, `table`, `th`, `td`, `hr`, `mark`, `pre`, `code`, `figure`, `.vault-image`, `.media-caption`, `main.official`, `main.personal`, `dl`, `dt`, `dd`, `.closing`.
- Prefer logical properties for RTL/LTR.
- Set margins and breaks with `@page`/`@media print`; keep preview-only framing in `@media screen`.
- Thaana line-height `1.75`–`2.0`.
