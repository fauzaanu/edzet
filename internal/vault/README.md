# Edzet file format

An `.edzet` file is UTF-8 text. It contains GitHub Flavored Markdown with optional YAML frontmatter. Frontmatter starts on the first line and ends at the next standalone `---`. Edzet writes a blank separator line before the Markdown body.

```markdown
---
edzet: 1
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

A file without a title uses its filename stem. The UUID lets Edzet recognize a document when it moves. `style_id` is a retired legacy key: Edzet leaves it as found and never writes a new one. Edzet also uses `kind`, `custom_type_id`, and `edzet_details` for writing types, letter fields, outlines, and chapters. Other YAML keys survive edits in Edzet.

Edzet also reads `.fuse` documents (`fuse`, `fuse_details`) and `.dives` documents (`dives`, `dives_details`). Saving one keeps its extension and keys; duplicates and imports are new `.edzet` files.

The desktop opens a folder, using `~/Documents/Edzet` on first launch or the path in `EDZET_VAULT_DIR` when set. An existing workspace data folder or default vault from an earlier name stays in use where it is. The SQLite sidecar in `~/Library/Application Support/Edzet` indexes files and stores revisions and workspace settings. Set `EDZET_DATA_DIR` to use a different data directory. The sidebar discovers external changes automatically and also offers Refresh. Edzet ignores symlinks, Git's internal directory, and its own hidden staging directories.
