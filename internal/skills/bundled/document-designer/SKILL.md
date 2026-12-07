---
name: document-designer
description: Design self-contained HTML/CSS publication stylesheets (html_css) for print, PDF, and mixed RTL/LTR typography in Fusedocs.
---

# Document Designer

Use these rules when authoring or refining publication CSS (`htmlCss` on a document) for Fusedocs HTML preview, print, and PDF export:

## Safety & Self-Containment
- Return self-contained CSS only (no HTML tags, no `<script>`, no `@import`, no external `url(...)` assets, no CSS escape sequences).
- Use local font stacks (`MV Faseyha`, `Faruma`, `Noto Sans Thaana`, system sans/serif/monospace), CSS colors, borders, gradients, spacing, and typography.

## Fusedocs Export DOM Structure
Target the semantic HTML emitted by Fusedocs exports:
- Root: `html[lang][dir]` (commonly `lang="dv" dir="rtl"` for Dhivehi or `lang="en" dir="ltr"` for English)
- Layout containers: `body`, `main`, `header`, `article` (when present)
- Typography & blocks: `h1`–`h6`, `p`, `blockquote`, `ul`, `ol`, `li`, `table`, `th`, `td`, `hr`, `mark`, `pre`, `code`
- Media: `figure`, `.vault-image`, `.media-caption`
- Letters (when styled): `main.official`, `main.personal`, `dl`, `dt`, `dd`, `.closing`

## Mixed RTL/LTR & Print Best Practices
- Prefer CSS logical properties (`margin-inline`, `padding-inline`, `border-inline-start`, `text-align: start`) so designs work cleanly for both RTL Thaana and LTR English documents.
- Use `@page` and `@media print` for margins, clean page breaks (`break-after: avoid` on headings, `break-inside: avoid` on figures/tables/blockquotes), and ink-friendly contrast.
- Use `@media screen` for preview-only paper shadows, backdrops, or subtle framing without polluting print output.
- Keep body text selectable, generous in line-height for Thaana fili (typically `1.75`–`2.0`), and comfortable to read.
