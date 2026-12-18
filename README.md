<h1 align="center"><img src="build/icons/edzet-1024.png" width="36" alt=""> Edzet</h1>

<p align="center">
  <strong>An open-source desktop studio for Dhivehi and English.</strong><br>
  Write documents, build slides and analyze spreadsheets in one workspace.
</p>

<p align="center">
  <a href="https://edzet.com/#download"><strong>Download alpha</strong></a> ·
  <a href="#get-started">Setup</a> ·
  <a href="https://github.com/fauzaanu/edzet/releases">Releases</a>
</p>

<p align="center">
  <a href="https://edzet.com/#childrens-stories"><img src="https://cdn.edzet.com/video/childrens-stories.jpg" width="720" alt="Watch Edzet write and illustrate a Dhivehi story about a hermit crab"></a><br>
  <a href="https://edzet.com/#childrens-stories"><strong>▶ Watch the Dhivehi storybook demo</strong></a><br>
  Ask Edzet to use your family’s word for “shell” on every page.
</p>

Edzet detects text direction as you type. You can override it and choose separate fonts for Thaana and English.

From one project chat, ask Edzet to compare sources in the browser, put the figures in a sheet and turn the findings into bilingual slides. Review the edits or restore an earlier version.

## More video demos

<table>
  <tr>
    <td valign="top" width="50%"><a href="https://edzet.com/#quick-data-analysis"><img src="https://cdn.edzet.com/video/quick-data-analysis.jpg" alt="Restaurant reviews from Malé"><br><strong>▶ Bilingual slides</strong></a><br>Turn restaurant reviews from Malé into a slide deck.</td>
    <td valign="top" width="50%"><a href="https://edzet.com/#entrepreneurs"><img src="https://cdn.edzet.com/video/entrepreneurs.jpg" alt="Café business plan"><br><strong>▶ Café budget</strong></a><br>Could you open a café in Hulhumalé for MVR 500,000?</td>
  </tr>
  <tr>
    <td valign="top"><a href="https://edzet.com/#daily-news-brief"><img src="https://cdn.edzet.com/video/daily-news-brief.jpg" alt="Daily news brief"><br><strong>▶ Daily brief</strong></a><br>Compare Maldivian news reports and check the sources.</td>
    <td valign="top"><a href="https://edzet.com/#researchers"><img src="https://cdn.edzet.com/video/idea-collection.jpg" alt="Dhivehi research notes"><br><strong>▶ Traffic in Malé</strong></a><br>Summarize research on congestion in Dhivehi.</td>
  </tr>
  <tr>
    <td valign="top"><a href="https://edzet.com/#teachers"><img src="https://cdn.edzet.com/video/islam-worksheet-042.jpg" alt="Printable Dhivehi worksheet"><br><strong>▶ Worksheet</strong></a><br>Print a Dhivehi worksheet. Uses the separate LessonFuse MCP plugin.</td>
    <td valign="top"><a href="https://edzet.com/#take-a-break"><img src="https://cdn.edzet.com/video/take-a-break.jpg" alt="Chess in Edzet Browser"><br><strong>▶ Chess break</strong></a><br>Watch an AI agent play chess in Edzet’s browser.</td>
  </tr>
</table>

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
