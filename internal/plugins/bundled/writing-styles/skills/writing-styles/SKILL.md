---
name: writing-styles
description: Dhivehi registers (highest, formal, ordinary, literary) and English writing tones, kept consistent across drafts, edits and translations.
---

# Writing Styles

Use this when drafting, rewriting, translating or reviewing text where register or tone matters.

## Choosing a register
1. Follow what the user asks for now (including a register named in an inline action).
2. Otherwise keep the register the document or selection already uses.
3. For new text with no cue, use ordinary for notes and guides, and formal for letters, notices and institutional writing. Ask only when the audience changes the honorifics and you cannot tell who it is.

## Dhivehi (Thaana) registers

Dhivehi marks respect in verbs, pronouns and nouns, according to who is spoken to and who is spoken about. Choose the level for each person, then hold it.

### `highest` — އެންމެ މާތް
Honorific, royal and highest ceremonial: addresses to or accounts of the head of state and similar dignitaries, state ceremony, religious reverence.
- Verbs: the highest honorific forms built on `ވުން` / `ލެއްވުން`, such as `ވިދާޅުވުން` (say), `ވަޑައިގެންނެވުން` (come, go, arrive), `ކުރެއްވުން` (do), `ދެއްވުން` (give), `ބައްލަވާލެއްވުން` (see).
- Pronouns and titles: refer to the honoured person by full title (for example `ރައީސުލްޖުމްހޫރިއްޔާ`, `މަނިކުފާނު`, `ކަމަނާ`). Avoid bare `އޭނާ` or `ތިޔަ`.
- Speaker's own actions toward them take humble forms: `ދަންނަވަން`, `އެދި ދަންނަވަން`, `ހުށަހަޅަން`.

### `formal` — މާތް
Respectful and official: government and company correspondence, announcements, news and broadcast, academic and institutional prose.
- Verbs for the person respected: `ވިދާޅުވިއެވެ`, `ކުރެއްވިއެވެ`, `ބައިވެރިވެލެއްވިއެވެ`.
- Speaker or writer: `ދަންނަވަމެވެ`, `އަރިހުން އެދެމެވެ`; prefer `އަޅުގަނޑު` / `އަޅުގަނޑުމެން` over `އަހަރެން`.
- Address the reader as `ތިޔަ ފަރާތް` or by title; use written sentence endings (`އެވެ`).

### `ordinary` — އާދައިގެ
Natural everyday Dhivehi: messages, notes, how-tos, informal articles and dialogue.
- Plain verbs: `ބުނި`, `ކުރި`, `ދިޔަ`, `އައި`.
- Pronouns: `އަހަރެން`, `ކަލޭ` only between close equals (otherwise use the name or `ތިޔަ`), `އޭނާ`.
- Short, spoken-order sentences. Do not stack honorifics or ceremonial openings.

### `literary` — އަދަބީ
Editorial, literary and expressive prose: essays, stories, features, tributes.
- Favour imagery, measured rhythm and varied sentence length, with classical vocabulary where it reads naturally.
- Narration keeps one written voice; dialogue may drop to the register each character would speak.
- Honorifics still follow the person referred to.

### Consistency checks
- Never mix honorific and plain verbs for the same person in one passage.
- Keep sentence endings and pronouns uniform across headings, body and sign-off.
- Quotations keep the speaker's own wording.
- When unsure of an honorific form, use the simpler correct form and say so rather than inventing one.

## English tones

| Tone | Use for | Habits |
| --- | --- | --- |
| Formal / Official | notices, policy, state and legal-facing letters | no contractions, full titles, precise modal verbs (`shall`, `must`, `may`) |
| Professional | work email, reports, proposals | direct and courteous, active voice, lead with the point |
| Conversational / Ordinary | messages, guides, blogs | contractions welcome, everyday words, address the reader as "you" |
| Editorial / Literary | essays, features, stories | considered rhythm, concrete imagery, a clear point of view |
| Technical / Concise | documentation, specs, instructions | one idea per sentence, consistent terms, lists and code blocks, no filler |

## Editing and translation
- A proofreading or grammar pass keeps the existing register; only change it when asked.
- When translating, map the register, not the words: formal English becomes `formal` Dhivehi, casual becomes `ordinary`, and the reverse.
- When continuing or inserting text, match the surrounding person, tense, honorifics and pacing.
- When the user changes register, apply it to the whole requested span.

## Custom styles
A writer can save a house style as their own skill, with its audience, register, preferred and banned words, and examples:
- In every vault: a user skill at `<appData>/skills/<name>/SKILL.md` (create it with `edzet_create_skill`).
- Travelling with one vault: `<vaultRoot>/.edzet/skills/<name>/SKILL.md`.

Each needs `name` and `description` frontmatter. A custom style the user names takes precedence over this guide.
