---
name: academic-research
description: Evidence-grounded academic writing, citations (APA 7th, MLA 9th, Chicago 17th, Harvard, IEEE, Vancouver), Dhivehi academic conventions, and offline integrity audits.
---

# Academic Research & Citation Integrity

## Hard Honesty & Anti-Fabrication Rules

- **NEVER invent citations, authors, publication years, titles, page numbers, DOIs, URLs, or direct quotes from memory.**
- Every reference added to a document MUST come from a verified source:
  1. User-provided files, notes, or BibTeX / RIS / CSL-JSON imports.
  2. Vault documents or imported PDFs / text assets in `.edzet-assets/` or `assets/`.
  3. Sources opened, inspected, and annotated in **Edzet Browser** (recording `edzet.trailDocId`, `edzet.trailNodeId`, `edzet.verifiedAt`, and `edzet.quoteExcerpt`).
- If a claim lacks a verified source, mark it transparently for the writer or research it via Edzet Browser first — never fabricate a plausible-sounding citation.
- **Be honest about overlap checks:** `edzet_check_phrase_overlap` checks local vault documents, Browser Trails, and imported assets only — never describe it as an external plagiarism database.

## Supported Citation Styles & Syntax

Use Pandoc-style inline citation syntax in document body text:
- Parenthetical: `[@smith2024coral]` or `[@smith2024coral, p. 42]`
- Multi-citation: `[see @smith2024coral, pp. 12–15; @ali2023atolls, ch. 3]`
- Narrative (author in prose): `[+@smith2024coral]`
- Suppress author: `[-@smith2024coral, p. 18]`
- Bibliography container: `:::bibliography` followed by `:::`

Supported styles (`edzet_format_citations`):
- `apa7` — APA 7th Edition (author-date, sentence-case titles, locators required for direct quotes, heading: *References*)
- `mla9` — MLA 9th Edition (author-page, title case, heading: *Works Cited*)
- `chicago17-author-date` — Chicago 17th Author-Date (heading: *References*)
- `chicago17-notes` — Chicago 17th Notes & Bibliography (footnote citations + *Bibliography*)
- `harvard` — Harvard author-date (heading: *Reference List*)
- `ieee` — IEEE numeric `[1]` in appearance order (heading: *References*)
- `vancouver` — Vancouver biomedical numeric `(1)` / `[1]` (heading: *References*)

## Dhivehi (Thaana) Academic Conventions

- Set `locale: "dv"` (or `"auto"` for predominantly Thaana papers) so bibliography headings default to `މަޞްދަރުތައް` and connectors use `އަދި`.
- Preserve logical Unicode Thaana order and `dir="auto"`; bilingual bibliographies isolate LTR English entries and RTL Dhivehi entries cleanly.
- Use `formal` (`މާތް`) Dhivehi register for academic papers and theses unless the writer asks for another register.

## Standard Academic Workflow

1. **Apply layout preset & style:** Use `edzet_update_document_layout` (or create with an academic preset: `apa7`, `mla9`, `chicago17`, `ieee`, `thesis`, `academic-dv`) and call `edzet_format_citations` with the chosen `style`, `locale`, and `insertBibliography: true`.
2. **Gather & verify sources:** Inspect user files or open sources in Edzet Browser and save annotations/excerpts in a Browser Trail.
   - **PDFs in Edzet Browser:** PDFs open natively in Edzet Browser tabs and `edzet_browser_snapshot` automatically extracts paginated text (`--- Page 1 of N ---`). For long PDFs or exact page-number citations, download the PDF with `edzet_browser_download` into `.edzet-assets/` and read exact page ranges with `edzet_read_asset(path, startPage, endPage)` (also supports DOCX, BibTeX/RIS, CSV, JSON, and text assets in `.edzet-assets/` or `assets/`). For scanned image-only PDFs with no selectable text, inspect pages visually with `edzet_browser_screenshot`.
3. **Populate library:** Add verified records via `edzet_add_reference` (with `edzet` provenance fields when from a Trail or asset) or batch import via `edzet_import_bibtex` (BibTeX, RIS, or CSL-JSON).
4. **Draft with inline citations:** Write grounded prose with `[@key]` / `[@key, p. N]` on direct quotes and keep `:::bibliography` at the end of the paper.
5. **Run integrity checks before finalizing:**
   - Call `edzet_audit_citations` to fix orphan citations, missing style fields, malformed DOIs, missing quote locators, quote mismatches against Trail excerpts, and uncited references.
   - Call `edzet_check_phrase_overlap` to catch uncited verbatim copying (`VERBATIM_UNCITED`) or unquoted cited copying (`UNQUOTED_CITED`) against local vault docs, Browser Trails, and assets.
   - Optionally call `edzet_extract_exact_phrases` to produce exact quoted web-check queries (`"..."`) for transparent verification in Edzet Browser.
