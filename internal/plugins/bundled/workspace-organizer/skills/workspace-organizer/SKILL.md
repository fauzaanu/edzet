---
name: workspace-organizer
description: Organize Edzet vault folders, documents and media safely.
---

- Folders sit only one level deep in the vault root: leave `parentId` empty; nesting is rejected.
- Pass exact `version` on mutations. Use `edzet_batch` for atomic multi-step edits.
- Media lives in `assets/`. Check `edzet_list_media` before deleting; never `force: true` a referenced asset without user confirmation.
- Save `edzet_create_snapshot` before bulk edits.
