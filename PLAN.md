# Edzet architecture and implementation plan

## Scope and baseline

Edzet is an offline-first desktop studio for Dhivehi (Thaana) and English Markdown writing. UI chrome is English-only LTR (`lang="en"`, `dir="ltr"`); document content, titles, chat paragraphs, and user metadata use `dir="auto"` for natural Thaana (`RTL`), English (`LTR`), and mixed flow. Writing, vault media, plugins, and exports work offline; AI is optional via installed, authenticated Codex, Claude Code, and Antigravity CLIs plus AI provider plugins (incl. bundled `openrouter` with the user's API key).

Stack: Go 1.26.2, Wails v3.1.0, `modernc.org/sqlite`, MCP Go SDK, Svelte 5.59.2, Vite 7.3.8, Svelte Vite plugin 6.2.4, TypeScript 5.9.3, `svelte-check` 4.7.8, `@wailsio/runtime` 3.1.0. macOS deployment target: macOS 15.0 (Apple Silicon), plus `Makefile` targets for Windows and Linux.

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
    plugins/      # Plugins 3.0 registry, 17 bundled plugins (12 default-on), permissions, vault plugins, headless tools, tool bridge
    browser/      # multi-engine browser: on-demand Chromium (CEF), macOS WKWebView (webkit/), routing, profiles, URL confinement, diagnostics, pure-Go CDP (cdp/, cef/)
    skills/       # Agent Skills (SKILL.md / skills.md), 8 bundled defaults, user/vault discovery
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

**Package boundaries:** keep domain types in `model`, vault I/O in `vault`, SQL/migrations in `store`, transport-independent invariants in `app`, transport adapters in `desktop`/`mcp`, rich-doc logic in `docmodel` (no dependency on `app`, `store`, or transports), renderers in `export`, plugin management in `plugins`, and CLI orchestration in `ai`. Never import `desktop` or `mcp` from core packages. Start Wails via `application.New` with generated services and embedded assets; dispatch `edzet mcp` before desktop init. Pin the Wails CLI in `Makefile`, generate TS bindings with the compile Go toolchain, build Vite before Go (`CGO_ENABLED=1` arm64 on macOS), and stage/sign/verify `release/Edzet.app` before replacement ([docs/DELIVERY.md](docs/DELIVERY.md)).

## Vault files and SQLite

Default app data: `~/Library/Application Support/Edzet/` (`EDZET_DATA_DIR` override; earlier-name folders remain in use). `workspace.sqlite` lives there with owner-only permissions outside bundle/checkout. Default vault: `~/Documents/Edzet` (`EDZET_VAULT_DIR` override).

- New docs save as portable `.edzet` Markdown with YAML frontmatter (`edzet: 1`). `.fuse`/`.dives` stay readable and keep their extension/format keys on save; opaque unknown YAML keys are preserved across edits and duplicates.
- Vault folders are strictly **one level deep** (`parentId == nil`); nested folders are rejected across services, Wails, MCP, and batch.
- Vault media lives in `<vault>/assets/`; list/import/delete use `os.Root` confinement (rejecting `..`, nested paths, hidden files, symlinks, unsupported types).
- One SQLite connection per owner (`journal_mode=WAL`, `foreign_keys=ON`, bounded busy timeout, transactional migrations). App-generated UUID PKs; UTF-8 JSON TEXT with `json_valid`; UTC RFC 3339 timestamps.

| Table | Schema and constraints |
| --- | --- |
| `projects` | `id PK, name, default_style_id FK nullable, version, created_at, updated_at, deleted_at nullable`. One row per opened vault folder. |
| `folders` | `id PK, project_id FK, parent_id FK nullable (NULL on write/move), name, position, version, created_at, updated_at, deleted_at nullable`. |
| `documents` | `id PK, project_id FK, folder_id FK nullable, kind, title, body, html_css nullable, layout nullable (JSON `edzet_layout`, schema 13, `012_document_layout.sql`), style_id FK nullable, custom_type_id nullable, position, version, created_at, updated_at, deleted_at nullable`. |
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

Legacy tables (`letter_metadata`, `story_outlines`, `sections`, `glossary_entries`, `reference_notes`, `content_types`) stay in migrations for upgrades and snapshot/frontmatter round-trips, with no active services, MCP tools, or prompt injection.

Editable rows use optimistic `version` checks. Committed mutations emit one `workspace:changed` event (operation, project/doc/entity IDs, versions — never text or tokens).

## Desktop bindings and exports

`internal/desktop` registers 15 Wails services via `application.NewService` (249 methods) with stable error codes (`validation`, `not found`, `version conflict`, `authorization`, `busy`, `unavailable`):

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
| `BrowserService` | Adaptive Chromium/WebKit/WebView2 lifecycle, switching, diagnostics, tabs/nav/find/bounds, adblock, annotations, Browser files |
| `PresentationService`, `SpreadsheetService`, `DhivehiService`, `BenchmarkService` | Slides v2, workbooks/charts/dashboards, Dhivehi tools, benchmarks |

Exports read a saved snapshot, escape HTML, apply `dir="auto"`, and support Markdown, HTML, DOCX, PDF, and desktop-only print. Rich docs (`edzet_layout` / dialect 2) export via `docmodel` with fidelity warnings; `export_document` refuses decks/spreadsheets. With `html-design` on, HTML exports apply saved CSS and `html_pdf`/`PreviewHTML`/`design_html` are available; when off, they are refused while `html_css` stays preserved. MCP exports return bounded inline content or a confined relative artifact in an Edzet-owned directory. See [docs/DOCUMENTS.md](docs/DOCUMENTS.md).

## MCP transport and tools

One server registration serves desktop Streamable HTTP (`127.0.0.1:0`, 32-byte random per-session bearer token, constant-time compare, Host/Origin check, no browser CORS, bounded body/lifetime) and standalone `edzet mcp` stdio. An exclusive owner lease coordinates DB access: when desktop owns the DB, stdio proxies over loopback HTTP via an owner-only runtime descriptor; else stdio acquires the lease directly. Stdout = protocol only; stderr = redacted diagnostics.

All tools start with `edzet_`. Both transports default to **hybrid MCP Tool Search Mode** (`edzet_search_tools` + `edzet_call_tool` + core direct tools, emitting resolved inner `edzet_*` names), with flat-catalog opt-out via `?mode=full` / `--full`. Read-only runs expose only `get_*`, `list_*`, `read_*`, `search_*`, and `check_updates`. See [docs/MCP.md](docs/MCP.md) and [docs/AI_RUNTIME.md](docs/AI_RUNTIME.md).

| Category | Count | Highlights / gates |
| --- | --- | --- |
| Workspace & folders | 12 | Projects (5) + 1-level folders (7) |
| Documents & Rich Docs | 18 | Doc CRUD/search/duplicate/import/meta (12) + `docmodel` (6: direct `update_document_layout`, `edit_document_blocks`; searchable `get_document_blocks`, `get_document_report`, `get_document_syntax`, `list_fonts`) |
| Templates, styles, revisions, media | 18 | Templates (6), styles (5), revisions/snapshots (4), `assets/` media (3) |
| Exports, settings, batch, updates | 6 | `export_document`, `get_settings`, `update_settings`, `batch`, read-only `get_update_status` / `check_updates` |
| HTML Design (plugin-gated) | 2 | `get_document_design`, `update_document_design` (when `html-design` on; doc tools omit `htmlCss`) |
| Plugins & Skills | 17 + dyn | Plugins (10 + live dynamic `edzet_plugin_<id>__<tool>` & headless tools), Skills (7; read/list/toggle hidden in manual chat mode) |
| Presentations | 16 | 7 core direct + 9 searchable (incl. `render_slide`, `export_presentation`) |
| Sub-agents, chats, attachments | 6 + 1 | `orchestrator_capabilities`, `delegate_task` (batch `images`+`style`, `illustration` SVG fallback, child `skills`), `task_status`, `task_cancel`, `list_chat_threads`, `read_chat_thread`; run-scoped `read_attachment`; scheduled follow-ups |
| Browser (plugin-gated, desktop) | 17 | 5 read-only (`status`, `engines`, `diagnostics`, `list_annotations`, `snapshot`) + 12 interactive/edit (`open`, `navigate`, `act`, `wait_for`, `evaluate`, `resize`, `set_appearance`, `dialog`, `close`, `download`, `switch_engine`, `add_annotation`) |

`edzet_batch` runs 1–64 atomic typed commands (project, folder, document, template, style, snapshot/restore, settings, layout) and rolls back all DB + vault writes on failure.

## Subsystems summary (see topic guides)

- **AI runtime & harnesses ([docs/AI_RUNTIME.md](docs/AI_RUNTIME.md)):** Unmodified CLIs run in the open vault with native login, full access, no approval prompts, and Edzet MCP attached: `codex app-server` (`codex exec` only for one-shot Image, saving `imageGeneration` to `assets/`), Claude Code (`--dangerously-skip-permissions`), Antigravity JSON-RPC `agy acp` / `antigravity-acp` (never `-p`/`--print` or OAuth scraping). Enabled `ai:provider` plugins (incl. bundled `openrouter`, migrating `<appData>/openrouter.key` to secure storage) run via webview with Go-owned MCP grants, redaction, and silence watchdog. Quota (`GetUsage`) reads only supported CLI/plugin sources. Normalized `ai:run` events redact args, move pre-tool narration to Thinking, and fail on abnormal stops. No overall deadline; 10 min silence watchdog; graceful cancel before SIGKILL (2 s). Thinking Level (`minimal`–`max`) validated in `Runner.Start`.
- **Chat threads, schedules & sub-agents ([docs/AI_RUNTIME.md](docs/AI_RUNTIME.md)):** `internal/chat` stores project threads, uncapped messages (latest 50 sent/turn), sessions, `chat_schedules`, and depth-1 sub-agents (max 3 running, 20/chat, 16 KB task, 256 KB result) with single completion wake-ups (`origin: wake`). `chat:changed`/`chat:subagent` emit IDs/status only.
- **Agent Skills ([docs/AI_RUNTIME.md](docs/AI_RUNTIME.md)):** `internal/skills/` 3-tier progressive disclosure: **8 bundled toggleable defaults** (`writing-assistant`, `writing-styles`, `dhivehi-thaana`, `document-designer`, `moodboard-designer`, `presentation-designer`, `plugin-builder`, `workspace-organizer`), writable user `<appData>/skills/`, read-only vault `<vaultRoot>/.edzet/skills/` (`os.Root`-confined `references/` & `assets/`). `metadata.edzet-default-for` preselects matching kinds; Canvas chats preselect `moodboard-designer` while enabled. Bare-bones prompts.
- **Presentations Design System v2 ([docs/PRESENTATIONS.md](docs/PRESENTATIONS.md)):** Theme v2 (`design: 2`), 14 layouts + RTL golden parity (`layout.go`/`layout.ts`), sections, merged `decks/{themes,layouts,starters}/*.json`, default-on `slide-design` plugin, `edzet_check_presentation`, `edzet_render_slide`, PPTX v2 export with headless SVG rasterization.
- **Plugins 3.0 ([docs/PLUGINS.md](docs/PLUGINS.md), [docs/PLUGIN_SECURITY.md](docs/PLUGIN_SECURITY.md)):** Plugins Studio, **17 bundled plugins** (**12 default-on**: `browser`, `html-design`, `slide-design`, `moodboard-designer`, `dhivehi-thaana`, `plugin-builder`, `workspace-organizer`, `writing-assistant`, `writing-styles`, `openrouter`, `openrouter-voice`, `whisper-voice`; **5 opt-in**: `callouts`, `editorial-theme`, `read-aloud`, `reading-stats`, `toc-generator`), 14 permissions, trust-on-enable host runtime with Go-enforced boundaries, 44 hooks, extensible kinds/views/importers/exporters, vault plugins, `@edzet/plugin-types`, bidirectional/headless MCP tools.
- **Desktop UI & AI presence ([docs/UI.md](docs/UI.md)):** Svelte 5 shell, full-height Projects (`openVaults` folder cards), single right sidebar (Chat/Outline/plugin panels), `ThaanaEditor.svelte`, gated `htmlDesign/`, `InlineSlip.svelte`, `ModelPicker.svelte`, and `stores/presence.svelte.ts` (server-observed MCP emerald paragraph/page glow >= 1.4 s + human edit lock with Stop).

## Self-update

`internal/updater` follows official `fauzaanu/edzet` GitHub releases (`agentdocs/updater/design.md`). `v*` tags publish `Edzet-macos-arm64.zip`, `Edzet-linux-{amd64,arm64}.tar.gz`, and (when published) `Edzet-windows-{amd64,arm64}.zip` with `SHA256SUMS.txt`. `DownloadAndInstallUpdate` returns on start and emits `updater:progress` (`stage`, `downloadedBytes`, `totalBytes`, `percent`). See [docs/DELIVERY.md](docs/DELIVERY.md).

## Verification gate (strictly headless)

Never launch visible macOS GUI windows, native WebKit smoke-test apps, Finder windows, or `open` commands during automated verification. Run:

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

Require `svelte-check` 0 errors/0 warnings, Mach-O arm64 binary, `codesign --verify --strict` pass, zero `▸`/`▼` in `frontend/src/`, and zero `agy -p`/`--print` calls. Review diff and commit locally on `main`; push only when asked.
