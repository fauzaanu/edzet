<p align="center">
  <img src="build/icons/edzet-1024.png" width="128" height="128" alt="Edzet logo: an emerald block letter E">
</p>

<h1 align="center">Edzet</h1>

<p align="center"><strong>The open, generative studio for Dhivehi.</strong></p>

<p align="center">
  AI-first Docs, Sheets and Slides in Dhivehi and English.<br>
  Bring your own coding CLI subscription or OpenRouter key.
</p>

<p align="center">

[![Build](https://github.com/fauzaanu/edzet/actions/workflows/build.yml/badge.svg?branch=main)](https://github.com/fauzaanu/edzet/actions/workflows/build.yml)
[![Licence: AGPL-3.0](https://img.shields.io/badge/licence-AGPL--3.0-blue.svg)](LICENSE)

</p>

<p align="center">
  <a href="https://edzet.com"><strong>edzet.com</strong></a> ·
  <a href="https://github.com/fauzaanu/edzet/releases">Download</a> ·
  <a href="docs/PLUGINS.md">Plugin guide</a> ·
  <a href="PLAN.md">Architecture</a>
</p>

<p align="center">
  <img src="site/public/img/crm-catalogue-poster.png" width="900" alt="Edzet Sheets with 50 Maldives technology shops filled in from a web search, beside the chat listing the finished Edzet tool calls">
</p>

> [!WARNING]
> **Edzet is alpha software.** Expect bugs and changes between releases, and keep backups of anything important.

Edzet is a desktop app for documents, presentations and spreadsheets where the AI does the writing. It runs the coding CLI you already pay for (Claude Code, Codex or Antigravity) headlessly, or any OpenRouter model with your own key, and gives it Edzet's MCP tools to read and write your files. Edzet never resells tokens or adds a per-seat AI bill.

Files are Markdown on your disk. Edzet has no telemetry. It only contacts GitHub for updates and plugins, and OpenRouter if you add a key.

## What people make with it

| | |
| --- | --- |
| <img src="site/public/img/uc-worksheets.png" alt="Edzet Docs with a Grade 7 coral reef worksheet in English and Dhivehi, a generated labelled reef diagram and the chat's finished tool calls"> | <img src="site/public/img/uc-pitch.png" alt="Edzet Slides with a 10-slide investor deck, a generated illustration and speaker notes"> |
| **Teachers.** A bilingual worksheet, labelled diagram, answer key and 6-slide lesson deck from one prompt. | **Founders.** A 10-slide deck with custom artwork and speaker notes, plus the 3-year revenue sheet behind it. |
| <img src="site/public/img/uc-gst.png" alt="Edzet Sheets with a quarterly sales register, GST columns and a filing summary"> | <img src="site/public/img/uc-letters.png" alt="Edzet Docs with an official Dhivehi letter flowing right to left, styled for A4"> |
| **Finance.** A sales register with zero-rated invoices split out, 8% GST on every row and monthly totals on a summary sheet. | **Offices and councils.** Official Dhivehi in the highest, formal, ordinary or literary register, in your system fonts, ready for A4 PDF. |
| <img src="site/public/img/uc-research.png" alt="Edzet Docs with a research report on solar energy across Maldivian islands, with numbered citations"> | <img src="site/public/img/uc-ops.png" alt="Edzet Sheets with a monthly staff shift roster beside an employee handbook"> |
| **Students.** Web research with numbered sources beside every claim, even on fast, cheap models like Claude Haiku. | **Operations.** Rough notes turned into a leave handbook and a monthly shift roster, side by side. |

## Bring your own subscription

| Provider | Cost to you | How Edzet runs it | Edzet tools |
| --- | --- | --- | --- |
| Claude Code | Your Claude plan, `claude login` | `claude` stream-json | Yes |
| Codex | Your ChatGPT plan, `codex login` | `codex app-server` (`codex exec` for inline images) | Yes |
| Antigravity | Free or your Google plan | `agy acp` or `antigravity-acp` (ACP over JSON-RPC) | Yes |
| OpenRouter | Pay as you go, your key | Bundled `openrouter` plugin | Yes, on models with tool calling |

Edzet runs the unmodified CLI you installed, signed in through its own flow. It never sees your logins and keeps your OpenRouter key in the OS keychain. Quota left per CLI shows in the Files sidebar.

> [!CAUTION]
> **Coding CLIs run unrestricted.** During a run, a CLI can run commands, read and write any file your account can access, use the network, and use its own MCP servers, plugins and skills, all without asking. Text in a document, including an imported one, can steer the model into doing so. Use these CLIs only with material you trust.

## For developers

### Stack

- **Desktop:** [Wails v3](https://v3alpha.wails.io/) with a Go 1.26 backend and a Svelte 5 + Vite frontend.
- **Storage:** documents are portable `.edzet` files (YAML frontmatter with `edzet: 1` and a Markdown body) in one-level folders. SQLite with WAL holds the index, revisions, chats and settings.
- **Rich documents:** page setup, styles, headers, footers and numbering live in `edzet_layout` frontmatter. One document model is implemented twice, in Go (`internal/docmodel`) and TypeScript (`frontend/src/lib/docmodel`), and kept in step by shared golden fixtures. One paginator lays out the page preview, PDF and print.
- **Export:** DOCX, HTML, PDF, print and Markdown, with fidelity warnings instead of silent loss.

### MCP

Every workspace action goes through domain services shared by the UI and an MCP server. Chat runs get the server over authenticated Streamable HTTP on `127.0.0.1` with a per-session token. External clients use stdio:

```sh
edzet mcp          # hybrid mode: core tools listed, the rest via edzet_search_tools / edzet_call_tool
edzet mcp --full   # flat catalog of every tool
```

Point Claude Desktop, Cursor or any MCP client at it to create and edit Edzet documents, slides and sheets from outside the app.

### Plugins and Agent Skills

Plugins are JavaScript bundles with a manifest, permissions and a typed API (`packages/plugin-types/index.d.ts`): editor, export and UI hooks, workspace tabs, settings pages, AI provider plugins (`api.ai.registerProvider`), AI tools bridged into MCP, keychain secrets, confined storage and outbound-only networking. Install from GitHub or a local folder, or ask the chat to build one with the bundled `plugin-builder` skill. Third-party plugins start disabled and ask for trust on enable.

Twelve plugins ship bundled and use only the public API, including OpenRouter, HTML Design, Read Aloud (Kokoro-82M in WebAssembly) and six Agent Skills (`SKILL.md`). Start with [docs/PLUGINS.md](docs/PLUGINS.md) and [docs/PLUGIN_SECURITY.md](docs/PLUGIN_SECURITY.md).

<p align="center">
  <img src="site/public/img/plugins.png" width="760" alt="The Plugins view listing the bundled plugins with their permissions">
</p>

### Dhivehi benchmarks

`internal/benchmark` runs FENVARU Dhivehi NLP (a Go port of [FENVARU](https://github.com/muhammedjailam/fenvaru)'s scoring), Dhivehi OCR on rendered Thaana images and a Blind Writing Arena with Elo, against any model your providers expose. The latest results are on [edzet.com](https://edzet.com/#benchmarks).

### Repository layout

| Path | What lives there |
| --- | --- |
| `cmd/edzet` | App entry point and the `edzet mcp` command |
| `internal/vault`, `internal/store` | `.edzet` files, folders and SQLite |
| `internal/docmodel`, `internal/export`, `internal/convert` | Rich document model, pagination, import and export |
| `internal/ai`, `internal/chat` | CLI harnesses, provider runs, chat threads and sub-agents |
| `internal/mcp` | MCP catalog, both transports and tool search |
| `internal/plugins`, `internal/skills` | Plugin host, bundled plugins and Agent Skills |
| `internal/presentations`, `internal/spreadsheets` | Slides and Sheets |
| `internal/updater` | Signed, checksummed self-update from GitHub releases |
| `frontend/` | Svelte 5 UI |
| `packages/plugin-types` | Public plugin API types |
| `site/` | edzet.com |

### Build and run

You need Go 1.26.2 or later and Node.js with npm. Building the macOS app also needs macOS 15 or later on Apple Silicon with the Xcode command line tools.

```sh
make hooks           # once per clone: enable the pre-push hook
make package-macos   # build, ad-hoc sign and verify release/Edzet.app
make build           # build build/bin/edzet only
make test            # Go tests
make package-linux   # Linux packages
make package-windows # Windows packages
```

Frontend checks run from `frontend/`: `npm run check`, `npm test` and `npm run build`. CI builds and tests macOS (`arm64`), Linux (`amd64`, `arm64`) and Windows (`amd64`, `arm64`).

Documents live in `~/Documents/Edzet` by default. On macOS, app data lives in `~/Library/Application Support/Edzet/`. Set `EDZET_VAULT_DIR` or `EDZET_DATA_DIR` to change either.

Read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request, and [PLAN.md](PLAN.md) for package boundaries, schema and MCP parity.

## Documentation

- [edzet.com](https://edzet.com): demo, use cases, benchmarks, FAQ and downloads
- [Architecture plan](PLAN.md)
- [Plugin guide](docs/PLUGINS.md) and [plugin security](docs/PLUGIN_SECURITY.md)
- [Changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md)
- [Security policy](SECURITY.md)

## Licence

Edzet is free and open source under the [GNU Affero General Public License v3.0](LICENSE). Copyright (C) 2026 Fauzaan Gasim.
