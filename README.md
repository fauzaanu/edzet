<p align="center">
  <img src="build/icons/edzet-1024.png" width="128" height="128" alt="Edzet logo: an emerald block letter E">
</p>

<h1 align="center">Edzet</h1>

<p align="center">

[![Build](https://github.com/fauzaanu/edzet/actions/workflows/build.yml/badge.svg?branch=main)](https://github.com/fauzaanu/edzet/actions/workflows/build.yml)

</p>

<p align="center">
  <strong><a href="https://edzet.com">edzet.com</a></strong>: screenshots, interactive demos, features and desktop downloads for macOS, Windows and Linux.
</p>

> [!WARNING]
> **Edzet is alpha software.** Expect bugs, and expect features to change. Keep backups of anything important.

Edzet is an AI-first desktop studio for documents, presentations and spreadsheets, built with Wails v3, Go, SQLite and Svelte 5, with documents stored as Markdown `.edzet` files. It focuses on Dhivehi (Thaana) with English support, and runs AI through locally installed CLIs or AI provider plugins such as the bundled OpenRouter one (your own API key). It is extensible with plugins and Agent Skills, and licensed under AGPL-3.0.

## AI providers

| Provider | How Edzet runs it | Workspace and plugin tools |
| --- | --- | --- |
| Codex | `codex app-server` (`codex exec` for inline images) | Yes |
| Claude Code | `claude` | Yes |
| Antigravity | `agy acp` or `antigravity-acp` | Yes |
| OpenRouter (bundled plugin) | OpenRouter API with your key | Yes, with models that support tool calling |

> [!CAUTION]
> **Coding CLIs run unrestricted.** During a run, a CLI can run commands, read and write any file your account can access, use the network, and use its own MCP servers, plugins and skills, all without asking. Text in a document, including an imported one, can steer the model into doing so. Only use these CLIs with material you trust.

Plugins run inside the app with access to your documents, so enable only the ones you trust.

## Build and run

Building the macOS app needs Go 1.26.2 or later, Node.js with npm, and macOS 15 or later on Apple Silicon with the Xcode command line tools.

```sh
make package-macos   # builds, ad-hoc signs and verifies release/Edzet.app
make build           # builds build/bin/edzet only
make test            # Go tests
```

Frontend checks run from `frontend/`: `npm run check`, `npm test` and `npm run build`.

CI covers macOS (`arm64`), Linux (`amd64`, `arm64`) and Windows (`amd64`, `arm64`). Linux and Windows packages are built with `make package-linux` and `make package-windows`.

Documents live in `~/Documents/Edzet` by default. On macOS, app data lives in `~/Library/Application Support/Edzet/`. Set `EDZET_VAULT_DIR` or `EDZET_DATA_DIR` to change either.

`edzet mcp` serves Edzet's tools to other [Model Context Protocol](https://modelcontextprotocol.io/) clients over stdio. Core tools are listed directly and the rest are reached through tool search. Add `--full` to list every tool.

## Documentation

- [edzet.com](https://edzet.com)
- [Architecture plan](PLAN.md)
- [Plugin guide](docs/PLUGINS.md)
- [Changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md)
- [Security policy](SECURITY.md)

## Licence

Edzet is licensed under the [GNU Affero General Public License v3.0](LICENSE). Copyright (C) 2026 Fauzaan Gasim.
