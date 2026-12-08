# Edzet Screenshot Mock Content (`content.json`)

This folder contains realistic, natural Dhivehi (Thaana) and English mock content for Edzet v2 product screenshots (tracking issue [#72](https://github.com/fauzaanu/edzet/issues/72)).

## Structure of `content.json`

- `vault`: Vault name (`ދިވެހި ލިޔުންތައް`), 2 root documents, and 3 one-level folders (`ރަސްމީ ސިޓީ`, `ރިޕޯޓްތައް`, `ވާހަކަ`) with 9 documents total, each having a short excerpt and relative English `updated` timestamp.
- `documents`: 3 full Markdown documents:
  - `formalLetter` (`a`): Official letter from a school to an island council in `highest` (`އެންމެ މާތް`) register.
  - `newsReport` (`b`): News-style report on an island reef clean-up in `formal` (`މާތް`) register.
  - `literaryStory` (`c`): Literary story opening about a fisherman at dawn in `literary` (`އަދަބީ`) register.
- `inline`: Sample inputs/outputs for the inline AI action slip (`polish`, `translate`, `continue`, and `instruction`).
- `chat`: Scoped chat transcript for document `b` with 2 user prompts, 2 Dhivehi assistant replies, and MCP tool-activity labels (`edzet_get_document`, `edzet_update_document`).
- `presentation`: 6-slide deck on Maldivian fishing heritage and dhoni craftsmanship (`Oceanic Heritage` theme) with Dhivehi bullets, speaker notes, and English image-generation prompts.
- `spreadsheet`: 8-row island Eid festival budget in `MVR` with Dhivehi headers, realistic figures, and Excel-style formulas (`=B2*C2`, `=SUM(D2:D9)`).
- `templates` & `styles`: 4 Dhivehi document templates with English glosses, and the 4 Edzet register profiles (`highest`, `formal`, `ordinary`, `literary`) with Dhivehi descriptions.
