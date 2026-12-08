# Changelog

## 0.1.6

**Upgrading:** this build upgrades the workspace database to schema 11. Older builds cannot open the database afterwards, so back up the Edzet app data folder first if you may need to go back.

- Expanded Plugins 2.0 platform: extensible plugin-defined document kinds, custom document views, command palette, plugin modals, sidebar badges/context menus/importers, chat slash commands/`@context`/message actions, permissions, sandbox, and authoring SDK.
- Migrated `html-design` to the generic plugin document view system.
- Upgraded GitHub Actions workflows to Node 24 action releases.
- Responsive layout on compact laptop screens such as the MacBook Neo: Chat overlays or clamps its width around docked panels, and the masthead, split views, editor, presentations, spreadsheets and Plugins Studio adapt to the space they have (Refs #75).
- The UI updates in real time after AI and MCP changes, official provider logos are restored, and CI publishes releases only for `v*` tags.

## 0.1.1

**Upgrading:** this build upgrades the workspace database to schema 10. Older builds cannot open the database afterwards, so back up the Edzet app data folder first if you may need to go back.

- Presentations: a slide workspace with layouts, themes, speaker notes, a slide show, print and PDF, PowerPoint export and MCP tools. Printed slides use your chosen writing fonts.
- Spreadsheets: workbooks with sheets (left-to-right or right-to-left), formulas, number formats, conditional formatting, data validation, charts, CSV, TSV and XLSX import and export, print and MCP tools.
- Codex, Claude Code and Antigravity now run unrestricted: shell commands, file writes, network and your own MCP servers, plugins and skills, without approval prompts. Antigravity uses your own CLI profile, so earlier Antigravity chats may need a new chat.
- Codex chat can generate images, which are saved into the vault.
- Chat edits the open presentation or spreadsheet in place, locks it with an AI working · Stop control, glows the slide, sheet tab and canvas it touches, jumps to the slide or sheet it writes, and opens a deck, workbook or document it creates (or offers it when you have unsaved edits).
- Edzet can update itself from its official GitHub releases: Settings > Updates, a quiet check at start (can be turned off), verified downloads and rollback. Automated multi-platform releases publish macOS, Linux and Windows installers with `SHA256SUMS.txt`.
- Fixed Windows CI test compatibility (line endings, path separators, SQLite cleanup, and POSIX permission/script guards).

## 0.1.0

First numbered release. Edzet is alpha: expect bugs and breaking changes, and keep backups of your writing.

**Upgrading:** this build upgrades the workspace database to schema 9. Older builds cannot open the database afterwards, so back up the Edzet app data folder first if you may need to go back.

- A local desktop Markdown writing studio for any language, with first-class Dhivehi/Thaana support.
- Vault folders of `.edzet` documents with search, templates, style profiles, revisions, media and PDF, DOCX, Markdown and HTML export.
- AI chat and inline actions through Codex, Claude Code, Antigravity or OpenRouter.
- Plugins, Agent Skills and an MCP server.
- One version number, shown in Settings and by `edzet version`.
