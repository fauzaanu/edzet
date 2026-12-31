# Edzet architecture and implementation plan

## Scope and baseline

Edzet is an offline-first, open-file AI desktop workspace for documents, spreadsheets, slides, HTML designs, canvases, and browsing. UI chrome is English-only LTR (`lang="en"`, `dir="ltr"`); document content, titles, chat paragraphs, and user metadata use `dir="auto"` for natural LTR, RTL (including Dhivehi/Thaana), and mixed-script flow. Local files, vault media, plugins, and exports work offline; AI is optional via installed, authenticated Codex, Claude Code, and Antigravity CLIs plus AI provider plugins (incl. bundled `openrouter`).

Toolchain baseline: Go 1.26.2, Wails v3.1.0, `modernc.org/sqlite`, MCP Go SDK, Svelte 5.59.2, Vite 7.3.8, Svelte Vite plugin 6.2.4, TypeScript 5.9.3, `svelte-check` 4.7.8, `@wailsio/runtime` 3.1.0; macOS 15.0+ (Apple Silicon), Windows, and Linux targets.

## Repository layout

```text
<checkout>/
  AGENTS.md / GEMINI.md / PLAN.md / Makefile / go.mod / go.sum
  build/          # bin/ (Wails CLI & Go binary), icons/, macos/{Info.plist,package.sh}, windows/, linux/
  cmd/edzet/      # main.go, desktop_darwin.go, desktop_other.go
  internal/
    model/        # domain structs, commands, errors, settings
    vault/        # .edzet/.fuse/.dives parsing, safe vault I/O, assets/ confinement
    convert/      # document import conversion (PDF, DOCX, HTML, Markdown, etc.)
    store/        # SQLite WAL store, search, snapshots, migrations/
    app/          # workspace, documents, layout, search/duplicate, library, media, exports, ai, batch, owner
    docmodel/     # rich docs: edzet_layout, dialect 2 parser, styles, HTML, block edits, paginator; mirrored in frontend/src/lib/docmodel
    presentations/# Design System v2, 14 layouts + RTL parity, PPTX v2 export
    export/       # HTML, Markdown, DOCX, PDF (Markdown & designed), print
    plugins/      # Plugins 3.0 registry, 20 bundled plugins (13 default-on), permissions, vault plugins, headless tools, tool bridge
    browser/      # multi-engine browser: on-demand Chromium (CEF), macOS WKWebView (webkit/), routing, profiles, URL confinement, diagnostics, pure-Go CDP (cdp/, cef/)
    skills/       # Agent Skills (SKILL.md / skills.md), bundled defaults, user/vault discovery
    chat/         # threads, messages, schedules, sessions, sub-agents; chat:changed / chat:subagent payloads
    updater/      # GitHub release self-update: SemVer, URL policy, SHA-256, safe unpack, swap/rollback
    desktop/      # 15 Wails v3 services (249 methods)
    mcp/          # Streamable HTTP loopback, stdio transport, hybrid Search Mode + ?mode=full/--full
    ai/           # runner, model discovery, codex, claude, antigravity ACP, plugin providers, redaction, minimal prompts
  frontend/
    assets.go     # embeds production dist/
    dist/ bindings/ tests/
    src/          # main.ts, App.svelte, app.css
      lib/        # api/, stores/, components/, editor/, modals/, popovers/, ai/, plugins/, docmodel/, presentations/, spreadsheets/, htmlDesign/, updater/, voice/
  release/Edzet.app  # verified local macOS app bundle (gitignored)
```

**Package boundaries:** keep domain types in `model`, vault I/O in `vault`, SQL/migrations in `store`, transport-independent invariants in `app`, transport adapters in `desktop`/`mcp`, rich-doc logic in `docmodel` (no dependency on `app`, `store`, or transports), renderers in `export`, plugin management in `plugins`, and CLI orchestration in `ai`. Never import `desktop` or `mcp` from core packages. Start Wails via `application.New` with generated services and embedded assets; dispatch `edzet mcp` before desktop init. Pin Wails CLI in `Makefile`, generate TS bindings with the compile Go toolchain, build Vite before Go (`CGO_ENABLED=1` arm64 on macOS), and stage/sign/verify `release/Edzet.app` before replacement ([docs/DELIVERY.md](docs/DELIVERY.md)).

## Vault files and SQLite

Default app data: `~/Library/Application Support/Edzet/` (`EDZET_DATA_DIR` override; earlier-name folders remain in use). `workspace.sqlite` lives there with owner-only permissions outside bundle/checkout. Default vault: `~/Documents/Edzet` (`EDZET_VAULT_DIR` override).

- New docs save as portable `.edzet` Markdown with YAML frontmatter (`edzet: 1`). `.fuse`/`.dives` keep their extension/format keys and opaque unknown YAML keys on save.
- Vault folders are strictly **one level deep** (`parentId == nil`); nested folders are rejected across services, Wails, MCP, and batch.
- Vault media lives in `<vault>/assets/` confined via `os.Root` (rejecting `..`, nested paths, hidden files, symlinks, unsupported types).
- One SQLite connection per owner (`journal_mode=WAL`, `foreign_keys=ON`, bounded busy timeout, transactional migrations), app-generated UUID PKs, UTF-8 JSON TEXT (`json_valid`), UTC RFC 3339 timestamps.

| Table | Schema and constraints |
| --- | --- |
| `projects` | `id PK, name, default_style_id FK nullable, version, created_at, updated_at, deleted_at nullable`. One row per opened vault folder. |
| `folders` | `id PK, project_id FK, parent_id FK nullable (NULL on write/move), name, position, version, created_at, updated_at, deleted_at nullable`. |
| `documents` | `id PK, project_id FK, folder_id FK nullable, kind, title, body, html_css nullable, layout nullable (JSON edzet_layout, schema 13, 012_document_layout.sql), style_id FK nullable, custom_type_id nullable, position, version, created_at, updated_at, deleted_at nullable`. |
| `style_profiles` | `id PK, project_id FK nullable, name, register CHECK(highest,formal,ordinary,literary), instructions, version, created_at, updated_at, deleted_at nullable`. Delete clears assignments; inert/legacy in UI. |
| `templates` | `id PK, project_id FK nullable, name, kind, content_json, version, created_at, updated_at, deleted_at nullable`. |
| `revisions` | `id PK, document_id FK, version, label, source CHECK(user,ai,mcp,restore), snapshot_json, created_at`. Immutable; restore snapshots current content first. |
| `settings` | `key PK, value_json, version, updated_at`. Allowlisted non-secret keys: `fontFamily`, `uiFontFamily`, `customFonts`, `fontSize`, `lineHeight`, `phoneticTyping` (read compat), `theme`, `defaultHarness`, `autoCheckUpdates`. |
| `ai_usage` | Per-harness local run log (compat only; never shown as quota). |
| `vault_entries` | Vault file/folder paths, keys, and content hashes for conflict-safe sync. |
| `chat_threads` | One chat/row (schema 12): project, latest doc context, title, skill mode/names, sub-agents flag, harness, model, effort, archive time; sub-agent links parent/root (depth 1). |
| `chat_messages` | Ordered (`seq`): role, text, harness, model, effort, run ID, status, origin (`wake`/`scheduled`), error, attachment refs, redacted activity JSON. Uncapped; turns send latest 50. |
| `chat_schedules` | One pending follow-up/thread (schema 15): unique cancel ID, UTC due time, task, originating doc (schema 16). Archive/delete cancels. |
| `chat_thread_sessions` | Provider session ID per thread and harness. |
| `chat_subagents` | Sub-agent tasks: parent/child thread & run, role, mode, title, task, target harness/model/effort, status, result, error, canceller, delivered flag. |
| `chat_imports` | `localStorage` keys (`edzet.chat.v1.*`) imported once per key. |

Legacy tables (`letter_metadata`, `story_outlines`, `sections`, `glossary_entries`, `reference_notes`, `content_types`) remain in migrations for upgrades and round-trips, with no active services, MCP tools, or prompt injection. Editable rows use optimistic `version` checks; committed mutations emit one `workspace:changed` event (IDs/versions only — never text or tokens).

## Desktop bindings and exports

`internal/desktop` registers 15 Wails services (249 methods) with stable error codes (`validation`, `not found`, `version conflict`, `authorization`, `busy`, `unavailable`):

| Service | Scope |
| --- | --- |
| `WorkspaceService` | Vault folders, recent list, refresh, 1-level folders, doc import, `assets/` media, non-secret settings, atomic `Batch` |
| `WritingService` | Doc CRUD, search, duplicate, move/reorder, revisions, snapshots, restore |
| `LibraryService` | Template CRUD/apply, legacy style compat |
| `ExportService` | Plain/styled/custom exports, HTML preview, native print, platform/open/reveal |
| `AIService` | Harnesses, models, `GetUsage`, chat attachments, `StartChat`, `StartInlineAction`, `CancelRun`, `GetRun`, `ApplyInlineAction` |
| `ChatService` | Stored threads, paged messages, thread settings, legacy import, sub-agents list/get/cancel |
| `PluginService` / `PluginHostService` | Registry, GitHub/local install, enable/update/remove, settings, tool sync/resolution, host RPC |
| `SkillsService` | Skills list/get/toggle/CRUD/reload |
| `UpdateService` | Release check, status, download/install, cancel, restart |
| `BrowserService` | Embedded Chromium lifecycle, diagnostics, tabs/nav/find/bounds, extensions, annotations, Browser files |
| `PresentationService`, `SpreadsheetService`, `DhivehiService` | Slides v2, workbooks/charts/dashboards, Dhivehi tools |

Exports read a saved snapshot, escape HTML, apply `dir="auto"`, and support Markdown, HTML, DOCX, PDF, and desktop-only print (see [docs/DOCUMENTS.md](docs/DOCUMENTS.md)).

## MCP transport and tools

One server serves desktop Streamable HTTP (`127.0.0.1:0`, 32-byte random per-session bearer token, constant-time compare, Host/Origin check, no browser CORS, bounded body/lifetime) and standalone `edzet mcp` stdio (proxying over loopback HTTP when desktop holds the exclusive workspace lease, else acquiring it directly; stdout = protocol only, stderr = redacted diagnostics). Both default to hybrid Tool Search Mode (`?mode=full`/`--full` opt-out); read-only runs expose only `get_*`, `list_*`, `read_*`, `search_*`, and `check_updates`. See [docs/MCP.md](docs/MCP.md) and [docs/AI_RUNTIME.md](docs/AI_RUNTIME.md).

| Category | Count | Highlights / gates |
| --- | --- | --- |
| Workspace & folders | 12 | Projects (5) + 1-level folders (7) |
| Documents & Rich Docs | 18 | Doc CRUD/search/duplicate/import/meta (12) + `docmodel` (6) |
| Templates, styles, revisions, media | 18 | Templates (6), styles (5), revisions/snapshots (4), `assets/` media (3) |
| Exports, settings, batch, updates | 6 | `export_document`, `get/update_settings`, `batch`, read-only update status/check |
| HTML Design (plugin-gated) | 2 | `get_document_design`, `update_document_design` (doc tools omit `htmlCss`) |
| Plugins & Skills | 17 + dyn | Plugins (10 + live `edzet_plugin_<id>__<tool>` & headless tools), Skills (7; hidden in manual chat mode) |
| Presentations | 16 | 7 core direct + 9 searchable |
| Sub-agents, chats, attachments | 6 + 1 | `orchestrator_capabilities`, `delegate_task`, `task_status`, `task_cancel`, `list/read_chat_thread`, run-scoped `read_attachment`, scheduled follow-ups |
| Browser (plugin-gated, desktop) | 17 | 5 read-only + 11 interactive + `add_annotation` |

`edzet_batch` runs 1–64 atomic typed commands and rolls back all DB + vault writes on failure.

## Topic guides

Subsystem rules live in their dedicated guides: [docs/AI_RUNTIME.md](docs/AI_RUNTIME.md), [docs/DOCUMENTS.md](docs/DOCUMENTS.md), [docs/PRESENTATIONS.md](docs/PRESENTATIONS.md), [docs/PLUGINS.md](docs/PLUGINS.md), [docs/PLUGIN_SECURITY.md](docs/PLUGIN_SECURITY.md), [docs/UI.md](docs/UI.md), [docs/MCP.md](docs/MCP.md), and [docs/DELIVERY.md](docs/DELIVERY.md).

## Verification gate (strictly headless)

Never launch visible macOS GUI windows, native WebKit smoke-test apps, Finder windows, or `open` commands. Run:

```sh
make bindings
go test -race -skip 'TestNativePDF|TestPDFRoundTrip|TestVaultMediaExport|TestRunScopedReadAttachment|TestPublicationDesignExports/(pdf|html_pdf)' ./...
npm run check --prefix frontend
npm test --prefix frontend
npm run build --prefix frontend
make package-macos
file release/Edzet.app/Contents/MacOS/edzet
codesign --verify --strict release/Edzet.app
cmp -s AGENTS.md GEMINI.md
git diff --check
```

Require `svelte-check` 0 errors/0 warnings, Mach-O arm64 binary, `codesign --verify --strict` pass, zero `▸`/`▼` in `frontend/src/`, and zero `agy -p`/`--print` calls.
