# Edzet architecture and implementation plan

## Scope and baseline

Edzet is a local desktop writing studio for Dhivehi/Thaana and English Markdown writing. The desktop UI chrome is English-only and left to right (`lang="en"`, `dir="ltr"`), while document content, titles, chat paragraphs and user-entered metadata use `dir="auto"` so Thaana (`RTL`), English (`LTR`) and mixed-script text flow naturally. The writing workspace, vault media, plugins and exports work offline. AI is optional and uses installed, authenticated Codex, Claude Code and Antigravity CLIs (plus AI provider plugins, including the bundled OpenRouter plugin with the user's own API key).

Use Go 1.26.2, Wails v3.1.0, modernc.org/sqlite, MCP Go SDK, Svelte 5.59.2, Vite 7.3.8, Svelte Vite plugin 6.2.4, TypeScript 5.9.3, svelte-check 4.7.8 and @wailsio/runtime 3.1.0. Use macOS 15.0 as the macOS deployment target, with cross-platform packaging targets in `Makefile` for macOS, Windows and Linux.

## Repository layout

```text
<checkout>/
  AGENTS.md
  GEMINI.md
  PLAN.md
  Makefile
  go.mod
  go.sum
  build/
    bin/                            # generated Wails CLI and Go executable
    icons/
    macos/{Info.plist,package.sh}
    windows/
    linux/
  cmd/edzet/{main.go,desktop_darwin.go,desktop_other.go}
  internal/
    model/                          # domain structs, commands, errors, settings
    vault/                          # .edzet/.fuse/.dives parsing, safe vault I/O, assets/ media confinement
    convert/                        # document import conversion (PDF, DOCX, HTML, Markdown, etc.)
    store/                          # SQLite WAL store, search, snapshots, migrations/
    app/                            # workspace, documents, layout, search/duplicate, library, media, exports, ai, batch, owner
    docmodel/                       # rich documents: edzet_layout, dialect 2 parser, style resolution, HTML, block edits, paginator asset; mirrored in frontend/src/lib/docmodel
    export/                         # HTML, Markdown, DOCX, PDF (Markdown & designed), print
    plugins/                        # Plugins 3.0 registry, 17 bundled plugins (12 default-on incl. browser, html-design, slide-design, openrouter), permissions, vault plugins, headless tools, tool bridge
    browser/                        # Adaptive multi-engine browser: on-demand Chromium (CEF), macOS WKWebView (`webkit/`), per-tab engine routing & capability matrix, profiles, URL confinement, corroborated diagnostics, pure-Go CDP bridge (`cdp/`, `cef/`)
    skills/                         # Agent Skills (SKILL.md / skills.md), 8 bundled defaults, user/vault discovery
    chat/                           # stored chat threads, messages, sessions and sub-agent tasks: structs, limits, validation, chat:changed / chat:subagent payloads
    updater/                        # self-update from the official GitHub releases: SemVer, URL policy, checksums, safe unpack, swap and rollback
    desktop/                        # Wails v3 services (workspace, writing, library, exports, ai, chat, benchmark, dhivehi, spreadsheets, presentations, plugins, skills, updates, browser)
    mcp/                            # Streamable HTTP loopback, stdio transport, Search Mode + ?mode=full/--full catalog (incl. plugin-gated browser tools)
    ai/                             # runner, model discovery, codex, claude, antigravity ACP, plugin providers, redaction, minimal prompts
  frontend/
    assets.go                       # embed the production dist directory
    dist/                           # generated Vite assets
    package.json
    package-lock.json
    tsconfig.json
    vite.config.ts
    bindings/                       # generated from the Go services
    tests/                          # headless Node tests for plugin hooks and runtime
    src/
      main.ts
      App.svelte
      app.css
      lib/
        api/{workspace.ts,writing.ts,ai.ts,exports.ts,plugins.ts,skills.ts,errors.ts}
        stores/{workspace.svelte.ts,editor.svelte.ts,settings.svelte.ts,assistant.svelte.ts,presence.svelte.ts,modelPicker.svelte.ts,layout.svelte.ts,contextMenu.svelte.ts}
        components/{Masthead,DocumentTree,FolderCardsHeading,DockPanel,StartScreen,StarterCards,OutlinePanel,PluginsView,PluginPanel,PluginToasts,SnapshotPreview,Modal,Popover,ContextMenu,ExportToast,SidebarUsage,Status}.svelte
        editor/{ThaanaEditor,InlineSlip}.svelte        # margin marks and the in-flow inline action slip
        editor/{inlineActions,commands}.ts             # action options, word diff, slash and shortcut rules; block commands
        modals/{Settings,Style,Templates,Setup,Conflict}.svelte
        popovers/{ExportOptions,HistoryOptions,MoreOptions}.svelte
        ai/{BottomChat,MCPActivity,RunActivity,Thinking}.svelte
        ai/{presence,modelPicker,providers,quota}.ts   # AI presence targets from tool calls; grouped models and Thinking Levels
        plugins/{core.svelte.ts,runtime.svelte.ts,hooks.ts,editorBridge.ts,types.ts}
        htmlDesign/{HTMLDesign.svelte,feature.svelte.ts}   # HTML Design plugin UI, gated on the html-design plugin
        updater/{UpdateSettings,UpdateModal,UpdateButton}.svelte  # plus store and rules; api/updates.ts binds it
  release/Edzet.app              # verified local macOS app bundle (gitignored)
```

Keep domain types in `model`, vault filesystem operations in `vault`, SQL and migrations in `store`, authorization-independent application invariants in `app`, transport adapters in `desktop` and `mcp`, the rich document model in `docmodel` (no dependency on `app`, `store` or transports), renderers in `export`, plugin management in `plugins`, and process management in `ai`. Avoid imports from the core into `desktop` or `mcp`. Start Wails with `application.New`, generated services and the production asset handler. Dispatch the `mcp` subcommand before desktop initialization.

Pin the Wails CLI in `Makefile`. Generate TypeScript bindings from the same Go version used to compile. Generate Vite assets before the production build. Build with CGO enabled for macOS arm64. Stage the app under `release/`, install the executable and `Info.plist`, lint the plist, ad-hoc sign and strictly verify with `codesign --verify --strict` before moving into place. Preserve the last valid bundle if packaging fails.

## Vault files and SQLite

Default workspace data location is `~/Library/Application Support/Edzet/`, with an `EDZET_DATA_DIR` override; an existing folder from an earlier name stays in use where it is. Store `workspace.sqlite` there with owner-only access, outside the bundle and checkout. The default vault is `~/Documents/Edzet`, with an `EDZET_VAULT_DIR` override.

- New documents are stored as portable `.edzet` files using YAML frontmatter (`edzet: 1`) and a Markdown body. `.fuse` and `.dives` files remain readable and keep their extension and format keys when saved. Opaque unknown YAML frontmatter keys are preserved across edits and duplicates.
- Vault folders are strictly **one level deep**: every folder sits directly in the vault root (`parentId == nil`). Nested folders are rejected across domain services, Wails, MCP and batch commands.
- Vault media lives in `assets/` inside the open vault. Listing, importing and deleting media use `os.Root` path confinement, rejecting `..`, nested paths, hidden files, symlinks and unsupported file types.
- Use one SQLite connection per workspace owner with `journal_mode=WAL`, `foreign_keys=ON` and a bounded busy timeout. Apply versioned migrations transactionally. All IDs are application-generated UUID strings; JSON columns are UTF-8 TEXT checked with `json_valid`; timestamps are UTC RFC 3339 strings.

| Table | Purpose and constraints |
| --- | --- |
| `projects` | `id PK, name, default_style_id FK nullable, version, created_at, updated_at, deleted_at nullable`. Each opened vault folder is represented as a workspace project. |
| `folders` | `id PK, project_id FK, parent_id FK nullable (must be NULL for new/updated/moved folders), name, position, version, created_at, updated_at, deleted_at nullable`. |
| `documents` | `id PK, project_id FK, folder_id FK nullable, kind, title, body, html_css nullable, layout nullable (JSON `edzet_layout`, schema 13, `012_document_layout.sql`), style_id FK nullable, custom_type_id nullable, position, version, created_at, updated_at, deleted_at nullable`. |
| `style_profiles` | `id PK, project_id FK nullable, name, register CHECK(highest,formal,ordinary,literary), instructions, version, created_at, updated_at, deleted_at nullable`. Deleting a style safely clears active project/document assignments. |
| `templates` | `id PK, project_id FK nullable, name, kind, content_json, version, created_at, updated_at, deleted_at nullable`. |
| `revisions` | `id PK, document_id FK, version, label, source CHECK(user,ai,mcp,restore), snapshot_json, created_at`. Immutable ordered history; restore snapshots current content first. |
| `settings` | `key PK, value_json, version, updated_at`. Allowlisted non-secret keys: `fontFamily`, `uiFontFamily`, `customFonts`, `fontSize`, `lineHeight`, `phoneticTyping` (read compatibility), `theme`, `defaultHarness`, `autoCheckUpdates`. |
| `ai_usage` | Local run log per harness, kept for compatibility. Not shown in the UI: quota left comes from the CLIs. |
| `vault_entries` | Tracks vault file/folder paths, keys and content hashes for conflict-safe synchronization. |
| `chat_threads` | One chat per row (schema 12): project, most recent document context, title, skills mode and names, sub-agents on or off, harness, model, effort, archive time. A sub-agent's thread points at its parent and root thread and is one level deep. |
| `chat_messages` | Every message of a thread in order (`seq`): role, text, harness, model, effort, run ID, status, origin (`wake` for a completion wake-up), error, attachment refs and redacted activity JSON. No cap; a turn sends the latest 50 as history. |
| `chat_schedules` | One pending follow-up per thread (schema 15), with a unique cancellation ID, UTC due time, task and originating document (schema 16). Archive or deletion cancels it. |
| `chat_thread_sessions` | The provider session of a thread per harness. |
| `chat_subagents` | One sub-agent task per row: parent and child thread, parent and child run, role, mode, title, task, target harness, model and effort, status, result, error, who cancelled it and whether the result was delivered to the parent. |
| `chat_imports` | The localStorage keys (`edzet.chat.v1.*`) already imported, so an import runs once per key. |

Legacy SQLite tables (`letter_metadata`, `story_outlines`, `sections`, `glossary_entries`, `reference_notes`, `content_types`) remain in migrations for backward-compatible upgrades and historical snapshot/frontmatter round-tripping, with no active editing services, MCP tools or AI prompt injection.

Use optimistic versions on editable rows. Publish one `workspace:changed` event per committed mutation or transaction with operation, project IDs, document IDs, affected entity IDs and applicable versions. Carry no text or tokens in these events.

## Desktop bindings and exports

Register the 15 Wails services in `internal/desktop` using `application.NewService` (249 methods total; core services summarized below alongside `ChatService`, `BenchmarkService`, `DhivehiService`, `SpreadsheetService`, `PluginHostService`, and `PresentationService`). Use stable error codes for validation, not found, version conflict, authorization, busy and unavailable.

| Service | Binding methods |
| --- | --- |
| `WorkspaceService` | `GetOpenFolder, OpenFolder, ListRecentFolders, RefreshVault, GetWorkspace, UpdateProject, ListFolders, GetFolder, CreateFolder, UpdateFolder, MoveFolder, ReorderFolders, DeleteFolder, ImportDocument, ImportDocumentBytes, PickMedia, ImportMediaBytes, ListMedia, DeleteMedia, GetSettings, UpdateSettings, Batch` |
| `WritingService` | `ListDocuments, GetDocument, SearchDocuments, CreateDocument, DuplicateDocument, UpdateDocument, MoveDocument, ReorderDocuments, DeleteDocument, ListRevisions, GetRevision, CreateSnapshot, RestoreRevision` |
| `LibraryService` | `ListTemplates, GetTemplate, CreateTemplate, UpdateTemplate, DeleteTemplate, ApplyTemplate, ListStyles, GetStyle, CreateStyle, UpdateStyle, DeleteStyle` |
| `ExportService` | `ExportDocument, ExportDocumentStyled, SaveCustomExport, PreviewHTML, PrintDocument, Platform, OpenExportedFile, RevealExportedFile` |
| `AIService` | `ListHarnesses, ListModels, GetUsage, PickChatAttachments, StageChatAttachmentBytes, StartChat, StartInlineAction, CancelRun, GetRun, ApplyInlineAction` |
| `PluginService` | `ListPlugins, InstallPluginFromGitHub, AddLocalPlugin, SetPluginEnabled, UpdatePlugin, RemovePlugin, GetPluginSettings, SetPluginSettings, SyncPluginTools, ResolvePluginToolCall` |
| `SkillsService` | `ListSkills, GetSkill, ToggleSkill, CreateSkill, UpdateSkill, DeleteSkill, ReloadSkills` |
| `UpdateService` | `CheckForUpdates, GetUpdateStatus, DownloadAndInstallUpdate, CancelUpdateDownload, RestartToApplyUpdate` |
| `BrowserService` | `GetStatus, InstallEngine, CancelInstall, VerifyEngine, UpdateEngine, UninstallEngine, ListEngines, SwitchTabEngine, GetTabDiagnostics, DismissCompatibilitySuggestion, SetSiteEnginePreference, ClearSiteEnginePreferences, RespondEngineSwitchRequest, ListTabs, OpenTab, CloseTab, ActivateTab, Navigate, GoBack, GoForward, Reload, Stop, SetZoom, SetMuted, SetAppearance, SetViewport, FindInPage, StopFindInPage, SyncBounds, SetViewportVisible, CaptureViewportPreview, ClearBrowsingData, GetAdBlockStatus, SetAdBlockEnabled, ToggleAdBlockSite, SyncAnnotations, StartPinMode, CancelPinMode, FocusAnnotation, SetPinsVisible, CreateBrowserFile, EnsureBrowserDocument, GetBrowserFile, SaveBrowserFile, ExtractBrowserNode, GetSettings, UpdateSettings` |

Export from a consistent saved document snapshot. Escape HTML and apply `dir="auto"` / directional metadata as applicable. Support Markdown, HTML, DOCX, PDF and native print. Rich documents (`edzet_layout` or dialect 2) render through `docmodel`: Word-grade DOCX, flow HTML, paginated PDF and print, and plain Markdown, each reporting fidelity warnings. `export_document` refuses decks and spreadsheets. While the `html-design` plugin is enabled, HTML exports use the saved publication CSS and the designed PDF format (`html_pdf`) is available. While it is off, `html_pdf`, `PreviewHTML` and the `design_html` inline action are refused and HTML exports ignore the saved design, which stays stored. Keep print dialogs in desktop only. MCP exports return bounded inline content or a relative artifact in an Edzet-owned export directory, rejecting traversal, symlinks and unsafe overwrites.

## MCP transport and tools

Use one server registration for desktop Streamable HTTP and standalone stdio. Bind TCP4 on `127.0.0.1:0` and protect `/mcp` with a 32-byte random per-session bearer token. Compare credentials in constant time, validate Host/Origin, avoid browser CORS grants, and bound body size and request lifetime.

Use an exclusive workspace owner lease. When the desktop owns the DB, `edzet mcp` proxies tool requests over its authenticated loopback endpoint via an owner-only runtime descriptor. When no owner exists, stdio acquires the lease and opens the DB directly. Use stdout for MCP protocol only and stderr for redacted diagnostics.

All tool names begin with `edzet_`. Both loopback HTTP and `edzet mcp` stdio default to Cloudflare-style **MCP Tool Search Mode**, exposing only `edzet_search_tools` (category directory, keyword/category/exact-name lookup returning full JSON input schemas on demand, including live dynamic plugin tools) and `edzet_call_tool` (permission-checked, schema-validated execution emitting the resolved inner `edzet_*` tool name to chat activity). External clients can opt out to the flat catalog via `?mode=full` on HTTP or `edzet mcp --full` on stdio.

The full catalog spans the categories below (the 2 HTML Design tools exist only while the `html-design` plugin is enabled) (read-only runs expose only `get_*`, `list_*`, `read_*` and `search_*` tools and `check_updates`), plus dynamic plugin tools and a run-scoped `edzet_read_attachment` tool when chat runs carry staged attachments.

| Category | Count | Tool suffixes |
| --- | --- | --- |
| Workspace and projects | 5 | `get_workspace`, `list_projects`, `list_open_folders`, `get_project`, `update_project` |
| Folders (1-level) | 7 | `list_folders`, `get_folder`, `create_folder`, `update_folder`, `move_folder`, `reorder_folders`, `delete_folder` |
| Documents | 12 | `list_documents`, `get_document`, `search_documents`, `create_document`, `duplicate_document`, `import_document`, `update_document`, `move_document`, `reorder_documents`, `delete_document`, `get_document_meta`, `set_document_meta` (supports extensible document kinds and `meta.<namespace>` frontmatter) |
| Rich documents (in the Documents category) | 6 | `update_document_layout`, `edit_document_blocks` (both listed directly in hybrid mode), `get_document_blocks`, `get_document_report`, `get_document_syntax`, `list_fonts` (searchable). `create_document` takes `layout` or `preset`. |
| Templates | 6 | `list_templates`, `get_template`, `create_template`, `update_template`, `delete_template`, `apply_template` |
| Styles and registers | 5 | `list_styles`, `get_style`, `create_style`, `update_style`, `delete_style` |
| Revisions and history | 4 | `list_revisions`, `get_revision`, `create_snapshot`, `restore_revision` |
| Vault media | 3 | `list_media`, `import_media`, `delete_media` |
| Exports, settings and batch | 4 | `export_document`, `get_settings`, `update_settings`, `batch` |
| HTML Design (plugin-gated) | 2 | `get_document_design`, `update_document_design` (document tools no longer take `htmlCss`) |
| Plugins 2.0 | 10 + dynamic | `list_plugins`, `get_plugin`, `read_plugin_file`, `create_plugin`, `update_plugin_file`, `enable_plugin`, `disable_plugin`, `reload_plugins`, `list_plugin_tools`, `call_plugin_tool` (plus JSON-Schema-validated live dynamic `edzet_plugin_<id>__<tool>` and headless plugin tools in both Search Mode and `--full` mode) |
| Agent Skills | 7 | `list_skills`, `read_skill`, `read_skill_file`, `create_skill`, `update_skill`, `delete_skill`, `toggle_skill` |
| Updates (read-only) | 2 | `get_update_status`, `check_updates` (never download or install) |
| Run-scoped chat attachment | +1 dynamic | `read_attachment` (registered only on per-run HTTP MCP servers with attached files) |
| Presentations | 16 | `list_presentations`, `create_presentation`, `get_presentation`, `get_slide`, `set_slide`, `add_slide`, `delete_slide`, `reorder_slides`, `set_slide_notes`, `update_presentation_theme`, `export_presentation`, `list_deck_designs`, `check_presentation`, `set_presentation_sections`, `save_deck_design`, `render_slide` (`create_presentation`, `get_presentation`, `set_slide`, `add_slide`, `update_presentation_theme`, `list_deck_designs`, `check_presentation` listed directly in hybrid mode) |
| Sub-agents and chat threads | 6 | `orchestrator_capabilities`, `delegate_task` (supports batch `images` + `style`, `illustration` SVG fallback, and child `skills`), `task_status`, `task_cancel` (a chat run of a stored thread with sub-agents on; a sub-agent cannot start or manage others), `list_chat_threads`, `read_chat_thread` (read-only chat history) |
| Browser (plugin-gated, desktop) | 17 | `browser_status`, `browser_engines`, `browser_diagnostics`, `browser_list_annotations`, `browser_snapshot` (read-only allowed), `browser_open`, `browser_navigate`, `browser_act`, `browser_wait_for`, `browser_evaluate`, `browser_resize`, `browser_set_appearance`, `browser_dialog`, `browser_close`, `browser_download`, `browser_switch_engine`, `browser_add_annotation` (gated on the `browser` plugin; enforces multi-engine routing & capability matrix, agent switch policy, remembered site preferences, URL confinement, and global AI toggle) |

`edzet_batch` executes 1–64 ordered typed domain commands atomically (`update_project`, `create_folder`, `update_folder`, `delete_folder`, `move_folder`, `reorder_folders`, `create_document`, `update_document`, `delete_document`, `duplicate_document`, `move_document`, `reorder_documents`, `create_snapshot`, `restore_revision`, `create_template`, `update_template`, `delete_template`, `apply_template`, `create_style`, `update_style`, `delete_style`, `update_settings`, `update_document_layout`) and rolls back all DB and vault file writes on failure.

## AI runtime, Plugins 2.0 and frontend

- Start each CLI through an argument array using its installed binary and native login. Run it in the open vault with full access and no approval prompts, keeping the user's own configuration and adding Edzet's MCP server. Edzet restricts no native tool.
  - **Codex:** chat and inline turns run through `codex app-server` over stdio (`thread/start` / `thread/resume`, `turn/start`, `turn/steer`, `turn/interrupt`), which streams reply and reasoning deltas and labels pre-tool narration as `commentary`. `codex exec` is used only for the one-shot Image action. Pass `sandbox_mode="danger-full-access"`, `approval_policy="never"` and `mcp_servers.edzet` with `default_tools_approval_mode="approve"` and the bearer token in a dedicated child env var. Accept every approval and elicitation request. Save `imageGeneration` items to `assets/` and steer the turn with each path.
  - **Claude Code:** `--dangerously-skip-permissions` with Edzet's server in an extra `--mcp-config`. A failed Edzet MCP server in `system/init` fails the run.
  - **Antigravity:** standard JSON-RPC ACP over stdio via unmodified `agy acp` / `antigravity-acp` with `--dangerously-skip-permissions` and the CLI's own profile, native `oauth-personal` sign-in, authenticated loopback HTTP MCP via ACP `mcpServers`, and every permission request allowed. Never invoke `-p` / `--print`, scrape/proxy OAuth tokens, or query undocumented quota endpoints.
- **Plugin providers:** an enabled plugin with `ai:provider` registers providers; Go calls them through the webview, owns the run-scoped loopback MCP grant (read-only for inline runs until apply, tool search mode), the silence watchdog and redaction of the plugin's secrets. The bundled `openrouter` plugin streams `/chat/completions` through `api.net` with the key from secure storage: text before a tool call moves to Thinking, `reasoning_details` go back with tool calls, a run stops after 128 model rounds, and a model whose `supported_parameters` lack `tools` fails a chat run and runs inline actions without tools. `<appData>/openrouter.key` from an earlier version is moved into secure storage at start.
- **Quota left (`GetUsage`):** per CLI, percent left, window and reset time from each CLI's supported source: Codex app-server `account/rateLimits/read`; `agy usage --json` (per model group); the latest Claude Code stream-json `rate_limit_event` seen in an Edzet run, saved owner-only to `<appData>/claude-quota.json` because Claude Code has no on-demand quota command. A window whose reset time has passed shows its full quota. CLIs that report none show `Unavailable` with a reason. A plugin provider reports its own quota (OpenRouter: the key's credit limit, if it has one). Never count Edzet runs as quota.
- Normalize provider streams into `ai:run` events with redacted arguments and server-observed MCP call correlation (`Running`, `Done`, `Failed`). Text a model writes before a tool call is narration: it moves to Thinking so a partial or cancelled run never offers it as the reply. The run snapshot keeps only the latest text of each reply or thinking streak so status, session and MCP events survive long streams.
- **Failures:** show the provider's own error (bounded and redacted, never as reply text): Codex `error` / failed `turn`, Claude Code synthetic API-error messages and `result.errors`, ACP RPC errors on setup, model selection and prompt, OpenRouter error bodies (401 key, 403 moderation or permission block) and `choices[].error`, falling back to the CLI's last stderr line. Abnormal stops (refusal, output or turn limit, content filter, Antigravity's in-band quota notice) fail the run instead of returning partial text.
- **Thinking Level (reasoning effort):** `ChatRequest`, `InlineRequest` and `ai.Request` carry an optional `effort` (`minimal`, `low`, `medium`, `high`, `xhigh`, `max`), validated in `Runner.Start`. `ListModels` reports each model's `efforts`: Codex from `supported_reasoning_levels` in its model cache (its delegating `ultra` level is dropped), Claude Code `low` to `max` for `fable`, `opus` and `sonnet` (none for `haiku`), OpenRouter `minimal` to `xhigh` for models whose `supported_parameters` include `reasoning`. Antigravity model IDs already carry the level (`gemini-4-neon-high`), so their variants are the levels. The effort is passed as Codex `turn/start` `effort`, Claude Code `--effort`, OpenRouter `reasoning.effort` (`max` sent as `xhigh`) and agy's `thought_level` config option when offered. The ModelPicker shows only the levels a model supports (`Extra` sends `xhigh`) and hides the Thinking Level where a model has none.
- **AI presence (`stores/presence.svelte.ts`):** every Edzet MCP call of a chat or inline run (all four providers, from the server-observed `ai:run` `mcp` events) is mapped to the open document's paragraphs from its exact tool name and arguments: an `edzet_update_document` or `edzet_batch` body is diffed by block against the open text, a `edzet_search_documents` query glows the matching blocks, and a call that names the document without a paragraph (a read, a write over the argument display limit, a design change) glows the page. A reload of the open document while a run works on it glows the changed blocks from the before and after text. Reads show a soft emerald halo with a light sweep; writes add a gradient rim and a breathing glow. Each call stays visible at least 1.4 s. A chat run scoped to the open document, or one that writes it, locks human editing (after saving pending edits) and shows `AI writing` / `AI reading` with Stop; the lock lifts at once on done, failure, cancel, Stop or a lost connection. Inline runs keep the slip's own read-only state and glow their target. Glows respect reduced motion, never print and never reach exports.
- **Run lifetime:** no overall deadline. A run fails after 10 minutes without any provider frame, streamed text or MCP activity, and that idle failure is reported apart from user cancellation. Cancelling sends SIGTERM (Codex: `turn/interrupt` first; ACP: `session/cancel`) and force-kills the process group only if it is still running 2 seconds later.
- **Chat threads and sub-agents (`internal/chat`, `internal/app/chat.go`, `internal/app/subagents.go`):** `ChatService` (`ListThreads`, `GetThread`, `ListMessages`, `CreateThread`, `RenameThread`, `ArchiveThread`, `DeleteThread`, `UpdateSettings`, `ImportLegacyChats`, `ListSubagents`, `GetSubagent`, `CancelSubagent`) is bound for Edzet's own frontend. `StartChat` with a `threadId` stores the user message and the reply on the thread, keeps the provider session and fills an empty history (latest 50 messages) or session from it. A sub-agent runs on the parent's scope with its own thread; limits are constants (depth 1, 3 running, 20 per chat, 16 KB task, 256 KB result). When sub-agents settle, Edzet starts one continuation turn of the parent (`origin: wake`) at once if the chat is idle, otherwise when its live run ends; never for an archived, deleted or user-stopped chat or a task the user cancelled. `chat:changed` (`created`, `updated`, `deleted`, `messages`, `wake` with `runId`) and `chat:subagent` (the task on every transition) carry IDs and status, no message text. Frontend: `stores/chatThreads.svelte.ts` (threads per scope, paged messages, sub-agents, wake-up runs attached to `assistant`), `lib/chat/legacyImport.ts` (one-time localStorage import, keys kept), `lib/chat/subagentState.ts`, and `ChatHistory`, `SubagentCard`, `SubagentInspector` and `SubagentToggle` under `lib/ai/`.
- **Presentations Design System v2 (`internal/presentations/`, `frontend/src/lib/presentations/`, `internal/app/deck_designs.go`):** Theme v2 (`design: 2`, semantic roles, variants, per-script fonts, motif, `Background` solid/gradient/image+scrim, `icon` elements, SVG support, unknown-key preservation), 14 declarative layouts + RTL mirroring (`layout.go` / `layout.ts` with shared golden fixtures), `sections`, merged core/plugin/user/vault deck design packs (`decks/{themes,layouts,starters}/*.json`), bundled `slide-design` plugin (enabled by default, owning `presentation-designer` skill with `metadata.edzet-default-for: presentation`), Design tab UI + deterministic Design check (`edzet_check_presentation`), headless slide render (`edzet_render_slide`), and PPTX v2 export (`ExportPPTXWithWarnings`) with headless SVG rasterization and fidelity warnings.
- **Agent Skills (`SKILL.md` / `skills.md`) & Minimal Prompts:** 3-tier progressive disclosure in `internal/skills/` with 8 bundled toggleable default skills (`writing-assistant`, `writing-styles`, `dhivehi-thaana`, `document-designer`, `moodboard-designer`, `presentation-designer`, `plugin-builder`, `workspace-organizer`; `document-designer` is hidden while `html-design` is off and `presentation-designer` while `slide-design` is off), writable user skills (`<appData>/skills/`), and read-only vault skills (`<vaultRoot>/.edzet/skills/`), with `os.Root`-confined `references/` and `assets/`. Skills can declare `metadata.edzet-default-for` so new manual-mode chats on matching document kinds preselect them. Disabled states persist in `skills-state.json`. Hardcoded chat and inline prompts stay bare-bones, injecting only Level-1 `name: description` lines for enabled skills.
- **Plugins 2.0:** Plugins Studio 2.0 (`PluginsView.svelte` with Inspector, Logs, Files viewer/editor, Settings UI, Tool test runner, Safe update preview & ref pinning, and Review-before-Enable), 17 bundled plugins (12 enabled by default: `browser`, `html-design`, `slide-design`, `moodboard-designer`, `dhivehi-thaana`, `plugin-builder`, `workspace-organizer`, `writing-assistant`, `writing-styles`, `openrouter`, `openrouter-voice`, `whisper-voice`; 5 opt-in: `callouts`, `editorial-theme`, `read-aloud`, `reading-stats`, `toc-generator`), 12-capability permission gating & per-plugin liveness enforcement, `isolation: "sandbox"` iframe RPC runner, 28 lifecycle/editor/AI/export/media/theme hooks (`hooks.ts`), extensible document kinds, custom document views, binary exports, pluggable importers & publishers, theme & content packs, per-vault plugins & scoped storage, `@edzet/plugin-types`, and bidirectional/headless MCP tool execution (`SyncPluginTools` / `ResolvePluginToolCall` / `ExecuteHeadlessTool`).
- **Frontend UI:** Persistent Svelte 5 shell with compact single-row masthead, dockable Files and Outline panels (Files shows each opened folder as a card in the order added, persisted in the `openVaults` setting; only the active card is the open vault and lists every file, with subfolder files slightly indented, while the others stay collapsed with a file count; clicking one switches the single active vault after saving edits, and removing a card never deletes files), live Markdown/Thaana editor (`ThaanaEditor.svelte`), HTML Design view (`htmlDesign/`, shown only while the `html-design` plugin is enabled), resizable full-height right Chat sidebar with the composer pinned at its foot (overlaying the workspace in narrow windows; persisting latest 50 messages and per-harness `SessionID`/model), inline actions through the margin-line slip (`editor/InlineSlip.svelte`: a margin mark per block that moves beside a selection, opened by the mark, `Cmd/Ctrl+K` or `/` on an empty line; ask line with filter, free instruction and Again; register dial; live Thinking with Stop; in-page diff with per-change keep or revert, or an editable preview; errors that keep the instruction and offer Retry or another AI; apply only on confirmation against the reviewed revision; no focus box around document text), revision preview modal (`SnapshotPreview.svelte`), style CRUD with safe delete fallback, template CRUD (save from document, edit, delete), and Settings modal (theme, synced `uiFontFamily`, editor typography, custom fonts, vault Media management, and Agent Skills toggle/editor UI).

## Self-update

`internal/updater` follows `fauzaanu/edzet` releases; design notes are in `agentdocs/updater/design.md`. A `v*` tag push builds the packages and `build/ci/jobs.sh release` publishes them with `SHA256SUMS.txt`. Asset names are `Edzet-macos-arm64.zip`, `Edzet-linux-{amd64,arm64}.tar.gz` and, when published by hand, `Edzet-windows-{amd64,arm64}.zip`. `DownloadAndInstallUpdate` returns once the download starts; `updater:progress` events (`stage`, `downloadedBytes`, `totalBytes`, `percent`) follow it.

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

Require `svelte-check` to report 0 errors and 0 warnings, `file` to identify Mach-O arm64, `codesign --verify --strict` to pass, zero `▸`/`▼` disclosure chevrons in `frontend/src/`, and zero `agy -p`/`--print` invocations. Review the diff and commit locally on `main` without pushing to a Git remote.
