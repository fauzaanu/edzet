# Dives file format

A `.dives` file is UTF-8 text. It contains GitHub Flavored Markdown with optional YAML frontmatter. Frontmatter starts on the first line and ends at the next standalone `---`. Dives writes a blank separator line before the Markdown body.

```markdown
---
dives: 1
id: "747be7b9-8fad-4801-b855-429c023e3dac"
title: "Notes"
lang: dv
dir: rtl
created: 2026-11-27T14:20:00Z
updated: 2026-11-27T18:40:00Z
---

# Notes

- [ ] Review the draft
```

A file without a title uses its filename stem. The UUID lets Dives recognize a document when it moves. `style_id` optionally links to a style profile in the local SQLite sidecar. Dives also uses `kind`, `custom_type_id`, and `dives_details` for writing types, letter fields, outlines, and chapters. Other YAML keys survive edits in Dives.

The desktop opens a folder, using `~/Documents/Dives` on first launch or the path in `DIVES_VAULT_DIR` when set. The SQLite sidecar in the Dives application data directory indexes files and stores revisions and workspace settings. The sidebar discovers external changes automatically and also offers Refresh. Dives ignores symlinks, Git's internal directory, and its own hidden staging directories.
