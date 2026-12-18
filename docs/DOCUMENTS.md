# Documents, Vaults, Rich Documents, and Exports Guide

Rules for vault storage, one-level folders, Rich Documents (`docmodel`), exports, media, templates, HTML Design, and legacy compatibility.

## Vault storage and SQLite boundaries

See [Importing files](IMPORTS.md) for the format matrix, platform dependencies, fidelity and file size limits.

- Store documents as portable `.edzet` Markdown files using YAML frontmatter with `edzet: 1` and a Markdown body inside an open vault folder with **one-level folders** directly in the vault root (reject nested folders everywhere).
- Support full-text title and body search, document duplication, import of common document formats, reusable templates (create, save from document, edit, delete, apply), and print, PDF, DOCX, Markdown, and HTML export.
- Manage vault media safely inside `assets/` (list with document references and orphan detection, import, and delete with confirmation for referenced files).
- Share one SQLite connection per workspace owner. Enable WAL and foreign keys. Route Wails and MCP operations through the same domain services. Emit `workspace:changed` after successful mutations so open views refresh without overwriting unsaved edits.
- Keep native file output selection under desktop user control and keep media and MCP exports strictly confined to safe vault/output locations using `os.Root` and symlink/traversal checks.

## Rich Documents (`docmodel`)

- Support **Rich Documents** as a core feature: page setup, named styles, headers, footers, watermark, and numbering live in the `edzet_layout` frontmatter (stored as `documents.layout`, migration `012_document_layout.sql`, schema 13), and the body uses the dialect 2 extensions (attribute lines, spans, `:::` containers, merged tables, fields, form controls, footnotes, and math) when `edzet_layout.dialect` is `2`.
- New documents are dialect 2; a classic document stays dialect 1 until a deliberate rich action upgrades it, after a snapshot.
- `internal/docmodel` (Go) and `frontend/src/lib/docmodel` (TypeScript) are one model: change them together and keep their shared golden fixtures passing. Preserve unknown keys inside `edzet_layout`.
- Rich documents have 2 direct MCP tools — `edzet_update_document_layout` (JSON merge patch over `edzet_layout`) and `edzet_edit_document_blocks` (atomic operations on block refs) — and 4 searchable ones: `edzet_get_document_blocks`, `edzet_get_document_report`, `edzet_get_document_syntax`, and `edzet_list_fonts`. `edzet_create_document` takes `layout` or `preset`.

## Exports and pagination

- Export rich documents Word-grade to DOCX, HTML, PDF, print, and plain Markdown, returning fidelity warnings instead of dropping content silently.
- One paginator (`internal/docmodel/assets/paginate.js`) lays out the page preview, PDF, and print.
- Page layout is core and works with HTML Design off; HTML Design CSS is an optional overlay, and `@page` in it is ignored for rich documents (`design_page_ignored`).
- Presentations and spreadsheets have no document layout and keep their own export tools. `edzet_export_document` refuses presentations and spreadsheets and names their export tool.

## HTML Design bundled plugin

- Ship **HTML Design** as the bundled `html-design` plugin, enabled by default for new and existing plugin registries and toggleable in Plugins Studio.
- It owns the HTML view and CSS editor, the masthead HTML toggle, the Design with AI inline action and its prompt, designed PDF export, the saved design as the base of HTML exports, the `edzet_get_document_design` / `edzet_update_document_design` MCP tools, and the `document-designer` skill.
- While it is off, none of these remain, and plain Markdown, HTML, and PDF export still work. Keep saved `html_css` in SQLite and document frontmatter untouched so re-enabling restores every design.

## Writing styles

- Ship writing registers and tones (`highest` / `އެންމެ މާތް`, `formal` / `މާތް`, `ordinary` / `އާދައިގެ`, and `literary`) as the bundled `writing-styles` Agent Skill. There is no Styles dialog, service, or MCP toolset.

## Legacy data compatibility

- Keep reading `.fuse` and `.dives` files found in a vault; saving one keeps its extension and format keys, and no existing user file is rewritten or renamed just to migrate. Preserve opaque unknown YAML frontmatter keys.
- Never orphan data from an earlier name: keep an existing app data folder and default vault folder where they are, copy webview storage to the new bundle identifier (`com.edzet.app`) without removing the original, and keep loading earlier plugin manifests, `<vaultRoot>/.fusedocs/skills/`, environment variables, and webview routes.
- Keep legacy SQLite tables and `.dives`/`.fuse`/`.edzet` frontmatter keys backward-compatible for zero data loss, while keeping retired legacy entities (Glossary, References, Custom Content Types, Styles, Letters, Outlines, Sections, and Project Create/Delete) out of active services, MCP tools, and prompts. Legacy `style_profiles` rows and `style_id` frontmatter in `.edzet`/`.fuse`/`.dives` files stay intact and inert.

## Document style profiles

Use **Page & Styles** to choose English, Dhivehi or a saved custom profile. Automatic chooses a base from the document direction and text. Opening a file without a profile leaves the file untouched. The Dhivehi profile uses Faruma for body text and MV Waheed for headings. English text uses Source Serif 4.

Adjust the type and named styles, then save a custom profile to reuse it on this device. Each document keeps its own copy. Future library changes leave existing documents intact. Document defaults and named styles layer over the profile, and direct block and inline formatting take precedence.

For agents, use `edzet_get_document_blocks` to inspect the profile and `edzet_update_document_layout` with a patch such as `{"profile":"dhivehi"}` or `{"profile":"english"}`. A custom profile holds `id`, `name`, `defaults` and `styles`. A patch of `{"profile":null}` restores automatic selection. Use `edzet_edit_document_blocks` for one-off overrides. Profiles live inside `edzet_layout` and do not use the retired style tables.
