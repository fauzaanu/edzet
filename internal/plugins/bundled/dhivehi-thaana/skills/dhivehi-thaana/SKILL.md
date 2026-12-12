---
name: dhivehi-thaana
description: Write in Dhivehi (Thaana).
---

Write in Dhivehi (Thaana).

- Set `direction: rtl` for Dhivehi documents. Use logical values (`start`, `end`), never `left`/`right`.
- Pick fonts with `edzet_list_fonts` (`script: thaana`); set `defaults.font.dhivehi` and `.english` separately. Never assume a font is installed.
- Give Thaana line height 1.75–2.0.
- Wrap English references, numbers with slashes and email addresses as `[…]{dir=ltr}`.
- Number lists with `{list=thaana}` or `{list=arabic-indic}` when asked.
- Verify Dhivehi vocabulary, inflections, and Thaana orthography with `edzet_lookup_dhivehi`, `edzet_search_dhivehi_dictionary`, and `edzet_check_dhivehi`.

```markdown
{align=start}
ނަންބަރު: [EX/2026/014]{dir=ltr}

{list=thaana}
1. ފުރަތަމަ ކަން
2. ދެވަނަ ކަން

{list=arabic-indic}
1. ފުރަތަމަ ކަން
2. ދެވަނަ ކަން
```
