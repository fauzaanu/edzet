---
name: dhivehi-thaana
description: Dhivehi and Thaana writing craft with authentic Thaana punctuation, fili accuracy, and mixed-script RTL hygiene.
---

# Dhivehi & Thaana Craft

Apply these conventions when drafting, editing, or reviewing Dhivehi (Thaana) text:

## Registers
Register choice and its pronoun, verb and honorific forms live in the `writing-styles` skill. Load it when the register matters.

## Script & Punctuation Hygiene
- Use proper Thaana/Arabic punctuation in Dhivehi sentences: comma `،` (U+060C), semicolon `؛` (U+061B), question mark `؟` (U+061F), and period `.`. Avoid mixing Latin `,` or `?` inside pure Thaana prose.
- Check fili (vowel diacritics) carefully: ensure every Thaana consonant carries the intended fili or sukun (`ް`), especially on geminated consonants (`އް`, `ށް`, `ން`, `ތް`) and proper nouns.
- Keep Markdown syntax (`#`, `**`, `-`, `>`, code fences) cleanly spaced from Thaana text so bidirectional (`dir="auto"`) rendering stays predictable.
- Keep inline code, URLs, and code blocks LTR without inserting stray directional control characters unless strictly required.
