# FuseDocs file format

A `.fuse` file is UTF-8 text. It contains GitHub Flavored Markdown with optional YAML frontmatter. Frontmatter starts on the first line and ends at the next standalone `---`. FuseDocs writes a blank separator line before the Markdown body.

```markdown
---
fuse: 1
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

A file without a title uses its filename stem. The UUID lets FuseDocs recognize a document when it moves. `style_id` optionally links to a style profile in the local SQLite sidecar. FuseDocs also uses `kind`, `custom_type_id`, and `fuse_details` for writing types, letter fields, outlines, and chapters. Other YAML keys survive edits in FuseDocs.

FuseDocs reads legacy `.dives` documents and their `dives` and `dives_details` metadata. Saving an edit writes the file as `.fuse` with the new metadata keys.

The desktop opens a folder, using `~/Documents/FuseDocs` on first launch or the path in `FUSEDOCS_VAULT_DIR` when set. The SQLite sidecar in `~/Library/Application Support/FuseDocs` indexes files and stores revisions and workspace settings. Set `FUSEDOCS_DATA_DIR` to use a different data directory. The sidebar discovers external changes automatically and also offers Refresh. FuseDocs ignores symlinks, Git's internal directory, and its own hidden staging directories.
