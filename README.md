<h1 align="center"><img src="build/icons/edzet-1024.png" width="36" alt=""> Edzet</h1>

<p align="center">
  <strong>The open, generative studio for work.</strong><br>
  Keep your notes, designs, research, spreadsheets and slides in one local project.
</p>

<p align="center">
  <a href="https://edzet.com/#download"><strong>Download alpha</strong></a> ·
  <a href="#get-started">Setup</a> ·
  <a href="https://github.com/fauzaanu/edzet/releases">Releases</a>
</p>

[![The Q4 Operations Brief in Dhivehi and English with project files, provider usage and AI chat](site/public/img/ui/hero-studio.png)](https://edzet.com/#workspace)

## Workspace

One project folder and one AI chat across every file type. Review every edit inline or restore an earlier version.

| Tool | Highlights |
| --- | --- |
| [Documents](site/public/img/ui/docs.png) | Markdown with automatic RTL/LTR direction and separate Dhivehi Thaana and English fonts. Style pages with HTML Design and export PDF, DOCX or HTML. |
| [Design & social graphics](site/public/img/ui/design.png) | Artboards, resizable layers, masks, duotone and three-way color grading. [Split Layers](site/public/img/ui/split.png) turns images into editable cutout layers via OpenRouter. |
| [Canvas](site/public/img/ui/canvas.png) | Infinite board connecting rich notes, browser clippings, documents, live sheet charts and media. Export to PDF, PNG or JPEG. |
| [Spreadsheets](site/public/img/ui/sheets.png) | 217 functions, 26 chart types (including [Sankey diagrams](site/public/img/ui/sankey.png)) and sandboxed `=GO` or managed `=PYTHON` and `=R` formulas. |
| [Presentations](site/public/img/ui/slides.png) | Bilingual slides with curated deck packs, Design System v2 and PPTX or PDF export. |
| [Browser & AI Studio](site/public/img/ui/browser.png) | Research beside your draft and bring findings straight into the project with Claude Code, Codex, Antigravity or OpenRouter. |

[Voice Input & Usage](site/public/img/ui/voice-usage.png) add offline or Dhivehi voice dictation in Chat alongside live provider limits and credit balances. [Edzet Remote for Android](site/public/img/ui/remote-android.png) (experimental) pairs with your desktop workspace over your network.

### Skills

Create reusable instructions in [Skill Writer](site/public/img/ui/writer.png), save any document as a standalone skill, or browse offline Work Essentials and `skills.sh` in [Discover Skills](site/public/img/ui/skills.png).

## Plugins 3.0

Extend Edzet with custom vault file formats, full-canvas editors, isolated per-plugin SQLite databases and sandboxed Go or managed Python and R runtimes. [Plugins Studio](site/public/img/ui/plugins.png) lets you review code and permissions before enabling any third-party plugin.

[Plugin guide](https://edzet.com/plugins.html) · [API & permissions](docs/PLUGINS.md) · [Security & trust](docs/PLUGIN_SECURITY.md)

## <img src="build/icons/edzet-electron-1024.png" width="24" alt="" align="absmiddle"> Edzet Electron (Experimental)

An ongoing Wails-free Electron edition is being built on the [`electron-experiment`](https://github.com/fauzaanu/edzet/tree/electron-experiment) branch (tracked in [#171](https://github.com/fauzaanu/edzet/issues/171)).

- **Single unified Chromium runtime:** Electron 45 (Chromium 156) shell + Go `edzet-core` RPC daemon with native `WebContentsView` browser tabs (no separate CEF runtime download, no multi-engine switching) and OS default browser support.
- **Side-by-side install:** Builds as `release/Edzet Electron.app` with the blue gradient icon, its own bundle identifier (`com.edzet.electron`), and isolated app data (`~/Library/Application Support/Edzet Electron/`), so developers can run both `Edzet.app` and `Edzet Electron.app` simultaneously on the same machine.

```sh
git fetch origin electron-experiment
git checkout electron-experiment
make build
```

## Get started

[Download Edzet](https://edzet.com/#download) for macOS 15+ (Apple Silicon), Windows 10 or 11 (WebView2) or Linux (GTK 3 and WebKit2GTK 4.1). Windows and Linux builds support x64 and ARM64. **Keep backups of important files.**

**Start a project.** Open a folder or use `~/Documents/Edzet`. Edzet saves documents as Markdown files with the `.edzet` extension. Export to PDF, DOCX or HTML.

**Connect AI.** Install and sign in to Codex, Claude Code or Antigravity, or add an API key to the bundled OpenRouter plugin. Your [provider](https://edzet.com/#providers) may receive prompts and project content and charge for usage. Edzet collects no telemetry. Connected tools have their own settings.

> [!CAUTION]
> **Coding CLIs run without approval prompts.** They can run commands, read or change any file your account can access, use the network and invoke their own MCP servers, plugins and skills. Even text in an imported document can trigger these actions. Use CLIs only with material you trust.

## Build from source

Install Go 1.26.2 or later, Node.js 22.12+ with npm, and Make. On macOS, install the Xcode command line tools.

For a local Apple Silicon build, run this from the repository root.

```sh
make build
```

This builds the current working tree and replaces the signed, verified `release/Edzet.app`. If Edzet is running, quit it and relaunch that same app to use the new build. A failed build leaves the previous app in place.

For contributor setup, tests and distribution packages, use the relevant targets below.

```sh
make hooks           # once per clone
make test            # Go tests
make package-macos
make package-windows
make package-linux
```

Choose the package target for your platform. The macOS package target also produces `release/Edzet-macos-arm64.dmg`. In [frontend](frontend/), run `npm ci`, `npm run check`, `npm test` and `npm run build`.

Set `EDZET_VAULT_DIR` to change the document folder or `EDZET_DATA_DIR` to choose the app data directory (default on macOS is `~/Library/Application Support/Edzet/`).

## Contribute

Edzet welcomes fixes, tests and documentation during alpha. Read the [contribution guide](CONTRIBUTING.md) before opening a pull request. For vulnerabilities, follow the [security policy](SECURITY.md).

[Architecture](PLAN.md) · [MCP](docs/MCP.md) · [Plugins](docs/PLUGINS.md) · [Plugin security](docs/PLUGIN_SECURITY.md) · [Changelog](CHANGELOG.md)

© 2026 Fauzaan Gasim · [GNU Affero General Public License v3.0](LICENSE)
