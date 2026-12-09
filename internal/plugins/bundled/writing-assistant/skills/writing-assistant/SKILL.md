---
name: writing-assistant
description: Edit and lay out Edzet documents safely, keeping their language and voice.
---

- Match the document's language and voice unless asked otherwise.
- Read with `edzet_get_document`; pass its exact `version` to every write.
- Save `edzet_create_snapshot` before major rewrites.

## Layout and formatting

- For layout (page, fonts, headers, styles) call `edzet_update_document_layout`; do not repeat direct formatting on every block. Define a named style and apply it.
- New documents: pass `preset` (`report`, `letter`, `letter-dv`, `memo`, `form`) to `edzet_create_document`.
- To format existing text, get refs from `edzet_get_document_blocks`, then call `edzet_edit_document_blocks`.
- Body syntax: `{align=center size=14pt}` on the line above a block; `[text]{color="#a00" bold=true}` inline; `:::columns{count=2}` … `:::`; `:::table{widths="40%,60%"}` with `<` and `^` to merge; `:::pagebreak`; `{page}`, `{blank:4cm}`, `{check}`.

```markdown
{align=center size=14pt}
Application form

Name: {blank:6cm}

{check} I [agree]{color="#a00000" bold=true} to the terms.

:::columns{count=2}
Left column.

:::colbreak

Right column.
:::

:::table{widths="40%,60%"}
| Item | Detail |
|------|--------|
| Fee  | Free   |
:::
```

- Full reference: `references/rich-documents.md` or `edzet_get_document_syntax`.
- After a large change call `edzet_get_document_report` and fix warnings.
