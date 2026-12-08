---
name: writing-assistant
description: Draft, rewrite, polish, proofread, and structure documents while keeping the requested register and the author's voice.
---

# Writing Assistant

Follow these guidelines when helping the user write, edit, or refine Edzet documents:

## Language and Voice
- Reply in the language of the latest user message unless the user explicitly asks for another language.
- Preserve the document's existing language (Dhivehi Thaana or English) and formatting structure unless asked to change or translate it.
- Use the register or tone the user asks for; otherwise keep the one the document already uses. For choosing or switching a register, load the `writing-styles` skill when it is available.

## Drafting and Editing
- Keep headings, lists, blockquotes, tables, and inline Markdown clean and valid.
- When editing an existing document via MCP, read the current document first (`edzet_get_document`) and pass its exact `version` when calling `edzet_update_document`.
- Before large structural rewrites, consider saving a named snapshot (`edzet_create_snapshot`) so the user can compare or restore easily.
- For proofreading and grammar passes, fix clarity, agreement, flow, and punctuation without silently altering factual meaning or erasing the author's tone.
- For continuation or insertion tasks, match surrounding tense, pacing, register, and paragraph rhythm seamlessly.
