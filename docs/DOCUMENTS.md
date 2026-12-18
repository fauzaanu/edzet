# Documents, Vaults, Rich Documents, and Exports Guide

Rules for vault storage, one-level folders, Rich Documents (`docmodel`), exports, media, templates, HTML Design, style profiles, and legacy compatibility.

## Vault storage and SQLite boundaries

See [Importing files](IMPORTS.md) for format support, platform dependencies, fidelity, and size limits.

- Store docs as portable `.edzet` Markdown with YAML frontmatter (`edzet: 1`) in an open vault with **one-level folders** directly in the vault root (reject nested folders everywhere).
- Support full-text title/body search, duplication, document imports, reusable templates (CRUD, save from doc, apply), and print, PDF, DOCX, Markdown, and HTML exports.
- Confine vault media to `assets/` (list with doc refs & orphan detection, import, confirm delete if referenced) and MCP exports to Edzet-owned dirs via `os.Root` + symlink/traversal checks. Native save pickers stay under desktop user control.
- Use one SQLite WAL+FK connection per workspace owner; Wails and MCP share domain services; emit `workspace:changed` so views refresh without clobbering unsaved edits.

## Rich Documents (`docmodel`)

- Core feature: page setup, named styles, headers/footers, watermark, and numbering live in `edzet_layout` frontmatter (`documents.layout`, `012_document_layout.sql`, schema 13); body uses dialect 2 extensions (attribute lines, spans, `:::` containers, merged tables, fields, form controls, footnotes, math) when `edzet_layout.dialect` is `2`.
- New docs default to dialect 2; classic docs stay dialect 1 until a deliberate rich action upgrades them (after a snapshot).
- `internal/docmodel` (Go) and `frontend/src/lib/docmodel` (TS) are one model: update together, keep shared golden fixtures passing, and preserve unknown keys in `edzet_layout`.
- MCP tools: direct `edzet_update_document_layout` (JSON merge patch) and `edzet_edit_document_blocks` (atomic block-ref edits); searchable `edzet_get_document_blocks`, `edzet_get_document_report`, `edzet_get_document_syntax`, `edzet_list_fonts`. `edzet_create_document` accepts `layout` or `preset`.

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
