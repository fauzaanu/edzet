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

Edzet is a desktop app for documents, presentations and spreadsheets where the models in your coding CLIs get the work done through Edzet's own tools. It runs the CLI you already pay for (Claude Code, Codex or Antigravity) headlessly, or any OpenRouter model with your own key. Edzet never resells tokens or adds a per-seat AI bill.

Edzet is AI-first: nothing is kept from AI agents. Anything you can do in Edzet's interface, an agent can do through tool calls, and then some.

Files are Markdown on your disk. Edzet has no telemetry. It only contacts GitHub for updates and plugins, and OpenRouter if you add a key.

> [!CAUTION]
> **Coding CLIs run unrestricted.** During a run, a CLI can run commands, read and write any file your account can access, use the network, and use its own MCP servers, plugins and skills, all without asking. Text in a document, including an imported one, can steer the model into doing so. Use these CLIs only with material you trust.

## Build and run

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
