<p align="center">
  <img src="build/icons/edzet-1024.png" width="128" height="128" alt="Edzet logo: an emerald block letter E">
</p>

<h1 align="center">Edzet</h1>

<p align="center">
  A local desktop writing studio with first-class Dhivehi (Thaana) support.<br>
  Your documents are Markdown files in a folder you choose. AI is optional — use the CLIs you already have or an OpenRouter API key — and you can tailor Edzet to your workflow with plugins built right inside the app.
</p>

> [!WARNING]
> **Edzet is alpha software.** It is experimental and not yet stable: expect bugs, and features and behaviour may change without notice. Keep backups of anything important.

![A Dhivehi and English document open in Edzet, with the Files sidebar on the left](docs/screenshots/editor.png)

## What it is

Edzet began as a Dhivehi writing tool. The aim now is to let you write in any language, while Dhivehi keeps first-class support. Support for other languages is still a goal in progress.

Thaana runs right to left, English runs left to right, and a paragraph that mixes them flows the way you expect. Everything you write is saved as a plain Markdown file with a small YAML header, in a folder on your own disk.

You never have to turn on AI — writing, organising, media, plugins and export all work offline. When you do want a hand, Edzet works with the coding CLIs you already use (Codex, Claude Code or Antigravity) using your existing sign-in, or you can add an OpenRouter API key for chat, inline edits and image generation. With a coding CLI, the AI can also work directly on your workspace through built-in tools, showing you right on the page where it is reading and writing.

When you want Edzet to fit a specific workflow, plugins can extend the studio with custom commands, panels, buttons, themes, export formats, hooks and extra tools for Chat. You do not even have to leave the app to make one: open **Plugins**, press **Build with AI**, and describe what you need — your coding CLI writes, installs and loads the plugin live.

Edzet is built with Go, [Wails v3](https://v3.wails.io/), SQLite and Svelte 5.

## A quick tour

### Start where you left off

The start screen lists your recent documents and your templates. Each folder you open is a card in the sidebar, and the footer shows the quota left on each AI CLI.

![The Edzet start screen with recent documents, templates and three folder cards](docs/screenshots/home.png)

### Ask for a change without leaving the page

Press `Cmd/Ctrl+K` on any paragraph, or click the mark in its margin. The action slip opens in the page under your text, so it never covers what you selected.

![The inline action slip under a paragraph, listing Polish, Grammar, Translate, Continue and Design](docs/screenshots/inline-actions.png)

### See where the AI is working

In Chat, every tool call the AI makes is listed by name with its status. The paragraph it is changing glows on the page, and the document is locked against your edits until the run ends or you press Stop.

![Chat running an edit: the second paragraph glows emerald and the page shows AI writing with a Stop button](docs/screenshots/chat-ai-glow.png)

### Extend it with plugins

Five starter plugins ship inside the app. You can also install one from GitHub, link a local folder, or press **Build with AI** to have your coding CLI write and load a custom plugin for you.

![The Plugins view listing the five built-in starter plugins](docs/screenshots/plugins.png)

The screenshots show the real interface with invented sample documents.

## Features

### Writing in Dhivehi and English

- Document text, titles and chat messages pick their direction from their content. You can also set a document to Auto, RTL or LTR from the status bar.
- Writing text uses MV Faseyha, Faruma or Noto Sans Thaana, in that order, when they are installed. Settings lets you change the editor font, interface font, size and line height, and import your own fonts.
- Style profiles carry a register (`highest` / އެންމެ މާތް, `formal` / މާތް, `ordinary` / އާދައިގެ, or `literary`) and your own instructions. Set one for the whole workspace or for a single document, and Edzet passes it to the AI.
- Templates can be created, saved from a document, edited and applied.
- Snapshots keep a history of each document that you can preview and restore.

### Folders and files

- A vault is an ordinary folder. New documents are `.edzet` files: Markdown with YAML frontmatter.
- Folders are one level deep, directly inside the vault.
- Open several folders at once. Each is a card in the sidebar, and clicking a card switches to it after saving your edits. Removing a card never deletes files.
- Search covers titles and body text.
- Import PDF, DOC, DOCX, RTF, ODT, webarchive, HTML, Markdown and plain text files.
- Images and other media live in the vault's `assets/` folder. Settings lists them, shows which documents use each one, and flags the unused ones.

### Inline actions and shortcuts

| Shortcut | What it does |
| --- | --- |
| `Cmd/Ctrl+K` | Open the action slip for the current paragraph or selection |
| `/` on an empty line | Open the action slip |
| `Cmd/Ctrl+L` | Show or hide Chat |
| `Cmd/Ctrl+S` | Save now (Edzet also saves as you type) |

The slip offers Draft, Polish, Translate, Grammar, Continue, Insert, HTML Design and image generation. Type in its ask line to filter the actions or to give your own instruction. The register dial sets the tone for that one run.

When the AI answers, the changes appear in the page as a diff. Keep or revert each change on its own. Nothing is applied until you confirm.

### Chat

- Chat is a resizable sidebar on the right. It works on the open document or on the whole workspace.
- It keeps the latest 50 messages for each document and workspace.
- Thinking and tool calls stream live. Each call shows its exact `edzet_*` name and `Running`, `Done` or `Failed`.
- You can attach files to a message.

### AI providers and quota

AI is optional, and Edzet does not ship a model of its own. It runs whichever coding CLI you already have installed using your existing sign-in, or connects to OpenRouter with your own API key.

| Provider | How Edzet runs it |
| --- | --- |
| Codex | `codex app-server` |
| Claude Code | `claude` |
| Antigravity | `agy acp` (the standard Agent Client Protocol) |
| OpenRouter | Direct API with your own key in AI Setup |

- **Coding CLIs vs OpenRouter:** Codex, Claude Code and Antigravity connect to Edzet's built-in MCP tools, so Chat can read and edit your workspace, call plugin tools and build plugins live. OpenRouter works for chat replies, inline actions and image generation without needing a CLI installed, though it does not call MCP workspace or plugin tools.
- Choose a model per provider, or leave it on Default. The Thinking Level control appears only for models that support it.
- The sidebar footer shows the quota left for each CLI, with its window and reset time, as the CLI itself reports it. If a CLI reports none, Edzet shows `Unavailable` with the reason.
- **Coding CLIs run unrestricted.** Edzet does not limit them: during a chat or inline run the model can run any command, read and write any file your account can, use the network and use your own CLI's MCP servers, plugins and skills, **without asking you first**. Text inside a document, including one you imported, can steer a model into doing so. Only use these CLIs with material you trust. Changes a model makes to files directly skip Edzet's revisions and review.
- Runs work in the open vault folder. Images Codex generates are saved into `assets/`.

### Plugins

Plugins let you adapt Edzet to the way you write and organise work. Each plugin is a small folder with a manifest and a plain JavaScript module (no build step), and can add slash commands, masthead buttons, dockable panels, selection actions, export formats, custom CSS, lifecycle and Markdown/AI hooks, and new tools that Chat can call.

- **Build plugins inside Edzet:** Open **Plugins** and press **Build with AI** — or just describe what you want in Chat — using Codex, Claude Code or Antigravity. With the bundled `plugin-builder` skill and Edzet's MCP tools, Chat writes the plugin, installs it and loads it live, so you can iterate on a workflow tool without leaving the app. (OpenRouter does not call MCP tools, so live plugin building needs one of the coding CLIs.)
- **Expose new tools to Chat:** Any enabled plugin can register tools via `api.ai.registerTool`. They appear under **Plugin Tools** and become callable by Chat (and external MCP clients while the desktop app is open).
- **Install or develop locally:** Install a plugin from GitHub or link a local folder with **Add Local Folder…** and reload it in place.

| Built-in plugin | Adds |
| --- | --- |
| HTML Design (on by default) | An HTML view with a CSS editor, Design with AI and designed PDF export |
| Reading Time & Stats | A Stats panel, `/stats` and `/reading-time`, and the `reading_stats` AI tool |
| Callouts & Admonitions | Styled `[!NOTE]`, `[!TIP]` and `[!WARNING]` cards |
| Table of Contents | The `/toc` command and the `generate_toc` AI tool |
| Editorial Theme | A serif reading style for the canvas and exports |

Plugins run inside the app with access to your documents, so enable only the ones you trust, including ones Chat wrote. See [docs/PLUGINS.md](docs/PLUGINS.md) for the full guide.

### Agent Skills

Skills are `SKILL.md` files that teach the AI a task. Five are bundled: `writing-assistant`, `dhivehi-thaana`, `document-designer`, `plugin-builder` and `workspace-organizer`. Turn each one on or off in Settings, write your own, or keep skills inside a vault under `.edzet/skills/`.

### MCP server

Edzet exposes the workspace as [Model Context Protocol](https://modelcontextprotocol.io/) tools: documents, folders, templates, styles, snapshots, media, exports, settings, plugins and skills.

To use it from another MCP client, run the server over stdio:

```sh
edzet mcp          # two tools: edzet_search_tools and edzet_call_tool
edzet mcp --full   # every edzet_* tool listed directly
```

If the desktop app is open, the command works through it. Otherwise it opens the workspace itself.

### Export

Export a document as Markdown, HTML, DOCX or PDF, or print it. With the HTML Design plugin on, HTML exports use the document's saved design and a designed PDF format is available.

## Requirements

To build Edzet you need:

- Go 1.26.2 or later
- Node.js and npm
- macOS 15 or later on Apple Silicon, with the Xcode command line tools, for the macOS app

The `Makefile` also has Windows and Linux packaging targets. macOS is the platform the project is packaged and checked on day to day. GitHub Actions builds and tests macOS and Linux; Windows is not checked in CI.

AI is optional. To use it, either install and sign in to at least one coding CLI (needed for workspace tools, plugin tools and building plugins in-app):

- [Codex CLI](https://developers.openai.com/codex/cli)
- [Claude Code](https://code.claude.com/docs/en/setup)
- [Antigravity CLI](https://antigravity.google/docs/cli-getting-started)

Or add an [OpenRouter](https://openrouter.ai/) API key in AI Setup for chat, inline actions and image generation.

Installing plugins from GitHub needs `git`.

## Build and run

Clone the repository, then from its root:

```sh
make package-macos
```

This installs the pinned Wails CLI and the frontend dependencies, generates the bindings, builds the app, signs it ad hoc and verifies the signature. The result is `release/Edzet.app`.

Other targets:

| Command | Result |
| --- | --- |
| `make build` | The executable at `build/bin/edzet` |
| `make test` | Go tests |
| `make package-windows` | `release/Edzet-windows-{amd64,arm64}.zip` |
| `make package-linux` | `release/Edzet-linux-<arch>.tar.gz` |
| `make package-all` | All three platforms |
| `make check-cross` | Compiles for Windows and Linux without packaging |
| `make hooks` | Enables the pre-push check that rejects AI credit lines |
| `make icons` | Regenerates the icons from `build/icons/edzet.svg` |

Frontend checks run from `frontend/`:

```sh
npm run check   # svelte-check
npm test        # Node tests
npm run build   # production assets
```

## Versioning

The version is set in [internal/version/VERSION](internal/version/VERSION) and shown in Settings and by `edzet version`. See [CHANGELOG.md](CHANGELOG.md). To bump it:

1. Edit `internal/version/VERSION` (`MAJOR.MINOR.PATCH`).
2. Run `npm version --no-git-tag-version "$(cat ../internal/version/VERSION)"` in `frontend/`.
3. Set both version strings in `build/macos/Info.plist`.
4. Add a `## <version>` entry to `CHANGELOG.md`, noting any database schema upgrade.
5. Run `go test ./internal/version`, which fails if these disagree.

## Data and privacy

- **Documents** stay in the vault folder you open. The default is `~/Documents/Edzet`.
- **App data** (the SQLite database, settings, plugins and your skills) is in `~/Library/Application Support/Edzet/` on macOS.
- Set `EDZET_VAULT_DIR` or `EDZET_DATA_DIR` to use other locations.
- Edzet has no account and no server of its own. Text leaves your computer only when you run an AI action, and then it goes through the provider you picked.
- The built-in MCP server listens on `127.0.0.1` only and needs a random token that changes every session.
- Files from earlier versions (`.fuse` and `.dives`) still open, and saving one keeps its extension.

## Project layout

```text
cmd/edzet/          App entry point and the `edzet mcp` subcommand
internal/
  model/            Domain types
  vault/            Reading and writing vault files and media
  store/            SQLite store, search, snapshots and migrations
  app/              Workspace, document, library, media and AI services
  convert/          Document import
  export/           HTML, Markdown, DOCX, PDF and print
  plugins/          Plugin registry and the bundled plugins
  skills/           Agent Skills and the bundled skills
  desktop/          Wails services the UI calls
  mcp/              MCP server over loopback HTTP and stdio
  ai/               CLI runners for each provider
frontend/           Svelte 5 UI (src/), generated bindings and tests
build/              Icons and per-platform packaging scripts
docs/               Plugin guide and screenshots
```

[PLAN.md](PLAN.md) describes the architecture in detail, and [AGENTS.md](AGENTS.md) holds the project rules.

## Contributing

Bug fixes are welcome. New features are on hold until the core is stable. See [CONTRIBUTING.md](CONTRIBUTING.md).

## Licence

Copyright (C) 2026 Fauzaan Gasim.

Edzet is licensed under the [GNU Affero General Public License v3.0](LICENSE). If you distribute a modified version, or let others use it over a network, you must offer its source under the same licence. Third-party components keep their own licences.
