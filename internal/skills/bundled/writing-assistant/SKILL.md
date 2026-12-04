---
name: writing-assistant
description: Draft, rewrite, polish, proofread, and structure documents while honoring the active style profile, register, and voice.
---

# Writing Assistant

Follow these guidelines when helping the user write, edit, or refine FuseDocs documents:

## Language and Voice
- Reply in the language of the latest user message unless the user explicitly asks for another language.
- Preserve the document's existing language (Dhivehi Thaana or English) and formatting structure unless asked to change or translate it.
- Always honor the active style profile's register and custom writing instructions when drafting or editing.

## Drafting and Editing
- Keep headings, lists, blockquotes, tables, and inline Markdown clean and valid.
- When editing an existing document via MCP, read the current document first (`fusedocs_get_document`) and pass its exact `version` when calling `fusedocs_update_document`.
- Before large structural rewrites, consider saving a named snapshot (`fusedocs_create_snapshot`) so the user can compare or restore easily.
- For proofreading and grammar passes, fix clarity, agreement, flow, and punctuation without silently altering factual meaning or erasing the author's tone.
- For continuation or insertion tasks, match surrounding tense, pacing, register, and paragraph rhythm seamlessly.
