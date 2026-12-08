<p align="center">
  <img src="build/icons/edzet-1024.png" width="128" height="128" alt="Edzet logo: an emerald block letter E">
</p>

<h1 align="center">Edzet</h1>

<p align="center">
  An AI-first document studio for Dhivehi (Thaana) and English.<br>
  Your work stays in plain Markdown files in folders you choose.
</p>

<p align="center">

[![Build](https://github.com/fauzaanu/edzet/actions/workflows/build.yml/badge.svg?branch=main)](https://github.com/fauzaanu/edzet/actions/workflows/build.yml)

</p>

> [!WARNING]
> **Edzet is alpha software.** Expect bugs, and expect features to change. Keep backups of anything important.

![A Dhivehi and English document open in Edzet, with the Files sidebar on the left](docs/screenshots/editor.png)

## Highlights

- **Dhivehi and English writing.** Thaana runs right to left and English left to right. Mixed paragraphs flow naturally. Edzet uses the Dhivehi and English fonts installed on your system, chosen from Settings. It bundles no fonts. Other languages can be written, but get no extra font or language support.
- **Style registers.** Set `highest`, `formal`, `ordinary` or `literary` for a whole workspace or a single document. The register is passed to the AI.
- **Powered by Markdown files.** Each document is a portable `.edzet` file: Markdown with YAML frontmatter, in a folder you choose. Folders are one level deep. Export to Markdown, HTML, DOCX or PDF, or print.
- **AI-first.** Chat works on your open document or the whole workspace. Inline actions (Draft, Polish, Translate, Grammar, Continue) show each change as a diff you keep or revert. Edzet's MCP tools let the AI read and edit your workspace. While the AI works, the paragraph it changes glows on the page.
- **Plugins and skills.** Starter plugins ship in Plugins Studio, and so do the bundled skills. Build a plugin or skill in the app with **Build with AI**. In Chat, a Skills Manager picks which skills stay loaded for each chat.

![The inline action slip under a paragraph, listing Polish, Grammar, Translate, Continue and Design](docs/screenshots/inline-actions.png)

![Chat running an edit: the second paragraph glows emerald while the page shows AI writing](docs/screenshots/chat-ai-glow.png)

## Writing and files

- Text and titles pick their direction from their content. You can also set a document to Auto, RTL or LTR from the status bar.
- Settings lets you pick installed system fonts for Dhivehi, English and the interface, plus size and line height.
- Open several folders at once. Each is a card in the Files sidebar, and removing a card never deletes files.
- Search covers titles and body text. Snapshots keep a history you can preview and restore.
- Templates can be created, saved from a document, edited and applied.
- Import PDF, DOC, DOCX, RTF, ODT, HTML, Markdown and plain text. Media lives in the vault's `assets/` folder, where Settings flags unused files.

| Shortcut | Action |
| --- | --- |
| `Cmd/Ctrl+K` or `/` on an empty line | Open the action slip |
| `Cmd/Ctrl+L` | Show or hide Chat |
| `Cmd/Ctrl+S` | Save now (Edzet also saves as you type) |

## Chat, MCP and plugins

- Chat is a resizable sidebar. It keeps the latest 50 messages per document or workspace, and each call shows its exact `edzet_*` name with `Running`, `Done` or `Failed`.
- You can attach files to a message.
- Edzet exposes its workspace as [Model Context Protocol](https://modelcontextprotocol.io/) tools. Run `edzet mcp` to use them from another client. The default mode offers two tools, `edzet_search_tools` and `edzet_call_tool`. Add `--full` to list every tool.

![The Plugins view listing the five built-in starter plugins](docs/screenshots/plugins.png)

Plugins are small folders with a manifest and a plain JavaScript module, with no build step. Install one from GitHub, link a local folder, or press **Build with AI**. Plugins run inside the app with access to your documents, so enable only the ones you trust, including ones Chat wrote. The [plugin guide](docs/PLUGINS.md) covers the details.

## Skills

Skills are `SKILL.md` files that teach the AI a task. The bundled skills ship as plugins, so you can turn each one on or off in Plugins Studio. Write your own in the app data folder, or keep them in a vault under `.edzet/skills/`. Chat's Skills Manager chooses which enabled skills stay loaded for the current chat.

![The Edzet start screen with recent documents, templates and folder cards](docs/screenshots/home.png)

## AI providers

Edzet does not ship a model. It uses a coding CLI you already have signed in to, or an OpenRouter API key.

| Provider | How Edzet runs it | Workspace and plugin tools |
| --- | --- | --- |
| Codex | `codex app-server` | Yes |
| Claude Code | `claude` | Yes |
| Antigravity | `agy acp` | Yes |
| OpenRouter | Direct API with your key | No |

Writing, organising, media, plugins and export all work without AI. The sidebar footer shows each CLI's quota left, as the CLI reports it. Images generated through Codex are saved into the vault's `assets/` folder.

> **Coding CLIs run unrestricted.** During a run, a CLI can run commands, read and write any file your account can access, use the network, and use its own MCP servers, plugins and skills, all without asking. Text in a document, including an imported one, can steer the model into doing so. Only use these CLIs with material you trust.

## Build and run

Requirements: Go 1.26.2 or later, Node.js with npm, and macOS 15 or later on Apple Silicon with the Xcode command line tools.

```sh
make package-macos   # builds, ad-hoc signs and verifies release/Edzet.app
make build           # builds build/bin/edzet only
make test            # Go tests
```

Frontend checks run from `frontend/`: `npm run check`, `npm test` and `npm run build`.

CI builds and tests macOS (`arm64`), Linux (`amd64`, `arm64`) and Windows (`amd64`, `arm64`), and publishes `.zip`/`.dmg`, `.tar.gz`/`.deb` and `.zip`/`-setup.exe` release packages (`make package-macos`, `make package-linux`, `make package-windows`).

Documents live in `~/Documents/Edzet` by default. App data lives in `~/Library/Application Support/Edzet/`. Set `EDZET_VAULT_DIR` or `EDZET_DATA_DIR` to change either.

For the architecture, see [PLAN.md](PLAN.md). For writing plugins, see [docs/PLUGINS.md](docs/PLUGINS.md). For release history, see [CHANGELOG.md](CHANGELOG.md). To contribute, see [CONTRIBUTING.md](CONTRIBUTING.md).

## Licence

Edzet is licensed under the [GNU Affero General Public License v3.0](LICENSE). Copyright (C) 2026 Fauzaan Gasim.
