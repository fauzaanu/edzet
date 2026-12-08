---
name: workspace-organizer
description: Organize Edzet vaults with one-level folders, templates, vault media, full-text search, duplication, snapshots, and atomic batch edits.
---

# Workspace Organizer

Follow these Edzet vault invariants when organizing files, folders, media, templates, and revisions:

## One-Level Folder Rule
- Vault folders are strictly **one level deep**: every folder lives directly inside the vault root.
- Always leave `parentId` empty when creating, updating, or moving folders; nested folders are rejected.

## Discovery & Safe Mutations
- Use `edzet_list_projects` to find the active workspace ID and `edzet_list_folders` / `edzet_list_documents` to inspect structure.
- Use `edzet_search_documents` for full-text title and body search (with optional `folderId` filter).
- Use `edzet_duplicate_document` to clone a note with its body, style, and preserved frontmatter metadata.
- Pass exact optimistic `version` numbers on updates, moves, and deletes.
- For multi-step reorganizations (creating folders, moving/reordering documents, creating templates or styles), prefer `edzet_batch` so all database and document file changes commit atomically or roll back together.

## Templates, Media & Revisions
- Templates (`templates` category): create reusable templates or instantiate documents with `edzet_apply_template`.
- Vault media (`media` category): files live in `assets/`; check `edzet_list_media` to see `documentIds` and `orphan` status before calling `edzet_delete_media` (never pass `force: true` on referenced assets without user confirmation).
- Snapshots (`revisions` category): capture `edzet_create_snapshot` before major bulk edits and use `edzet_restore_revision` to safely revert (Edzet snapshots current text before restoring).
