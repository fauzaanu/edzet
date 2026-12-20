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

In this example, a summit has 320 bookings and 80 seats left. The team checks access at the venue, forecasts revenue and presents a bilingual launch plan. One project chat follows the work across files. Review individual edits or restore an earlier version.

| Open a screenshot | What you can do |
| --- | --- |
| [Documents](site/public/img/ui/docs.png) | Write Markdown with automatic paragraph direction and separate fonts for Dhivehi Thaana and English. Style the page with HTML Design and export PDF, DOCX or HTML. |
| [Design & social graphics](site/public/img/ui/design.png) | Build a poster or social post on one artboard. Resize the Layers panel, mask images and apply duotone or three-way color grading. [Split Layers](site/public/img/ui/split.png) turns an image into editable cutouts through OpenRouter. |
| [Canvas](site/public/img/ui/canvas.png) | Plan the launch on an infinite board. Connect rich notes, browser clippings, documents, live sheet charts and media. Export the whole board as PDF, PNG or JPEG. |
| [Spreadsheets](site/public/img/ui/sheets.png) | Use 217 spreadsheet functions and 26 chart types across 13 families. Trace revenue through a [Sankey diagram](site/public/img/ui/sankey.png) and repeat analyses with sandboxed `=GO` or managed `=PYTHON` and `=R` formulas. |
| [Presentations](site/public/img/ui/slides.png) | Choose a deck pack, edit bilingual slides with Design System v2 and export PPTX or PDF. |
| [Browser & AI Studio](site/public/img/ui/browser.png) | Compare sources beside a draft and ask chat to bring findings into the project. Connect Claude Code, Codex, Antigravity or OpenRouter. |

[Voice Input and Usage](site/public/img/ui/voice-usage.png) let you dictate a draft in Chat and check provider limits, reset times and credits in Projects. On a paired phone, [Edzet Remote for Android](site/public/img/ui/remote-android.png) (experimental) shows the same project’s launch board and live chart.

### Skills and full-screen Settings

Open **Settings → Skills** to write reusable instructions in [Skill Writer](site/public/img/ui/writer.png). You can also turn a Markdown draft into a standalone skill with **Export → Save as Skill**. These skills work across projects without a plugin.

In [Discover Skills](site/public/img/ui/skills.png), browse ten Work Essentials offline or search skills.sh online. Review third-party instructions and supporting files before installing them.

## Plugins 3.0

- Declare `fileFormats` and register a full-canvas editor for a custom vault file.
- Store a searchable index in an isolated per-plugin SQLite database with `api.db`. Edzet’s core database stays private.
- Run sandboxed Go or managed Python and R through `api.runtime`. Package a Go script as a headless MCP tool with `handler: "go"`.

[Plugins Studio](site/public/img/ui/plugins.png) shows the code and requested permissions before you enable a third-party plugin. Go enforces access to protected APIs. Enabled plugins share Edzet’s webview, and native Python and R scripts run with your operating system permissions. Enable only code you trust.

[Build your first plugin](https://edzet.com/plugins.html) · [API and 18 permissions](docs/PLUGINS.md) · [Security and trust](docs/PLUGIN_SECURITY.md)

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
