# AI Runtime, Harnesses, Skills, Sub-agents, and Security Guide

Rules for local AI CLI harnesses, provider plugins, Agent Skills, chat persistence, schedules, sub-agents, MCP Tool Search Mode, Thinking Level, Quota, and credential isolation.

## Do not control the models

- Codex, Claude Code, and Antigravity runs (chat, inline, image) keep all native tools and the user's CLI config, MCP servers, plugins, and skills with full access (shell, files, network) and no approval prompts:
  - Codex: `danger-full-access`, approval policy `never`
  - Claude Code: `--dangerously-skip-permissions`
  - Antigravity: `agy acp --dangerously-skip-permissions`
  - Accept every approval/permission request.
- Never add disable flags, tool allow/deny lists, sandboxes, or permission denials. Attach Edzet's MCP server alongside and run each CLI in the open vault (or temp dir if none).

## Harnesses, discovery, Thinking Level, and Quota

- Offer `codex`, `claude`, `agy`, and plugin providers (incl. `openrouter`), each with `Default` + discovered models persisted per harness in `localStorage`: Codex app-server `model/list`, Antigravity ACP session options (`thought_level`), Claude Code documented aliases + `--effort` from `claude --help`.
- **Codex:** chat/inline via `codex app-server` (streaming replies/reasoning); `codex exec` only for one-shot Image. Save `imageGeneration` items to `assets/` via safe media writer, emit `image_generation` activity, and steer turn with each path. Scope `default_tools_approval_mode="approve"` to `mcp_servers.edzet`.
- **Antigravity:** unmodified `agy acp` / `antigravity-acp` JSON-RPC ACP only, `oauth-personal` sign-in, CLI's own profile (never edit its settings), loopback HTTP MCP via ACP `mcpServers`. Refuse `mcpCapabilities.http` false/omitted except Antigravity ACP Server (omits since 1.5.22; fail closed if rejected). Use server-observed MCP events (no duplicate ACP activity), instruct it to copy images to `assets/`, keep `edzet_search_tools` under ~10 KB naming omitted tools. **Never** invoke `-p`/`--print`, scrape/proxy OAuth tokens, or query undocumented quota endpoints.
- **Thinking Level:** show only where applied (Codex `turn/start` effort, Claude `--effort`, plugin efforts / OpenRouter `reasoning.effort`, Antigravity variants or `thought_level`); hide when unsupported. No Default level: start at Low (or lowest) and raise only after user pick (persisted per model).
- **Quota:** read only supported sources — Codex `account/rateLimits/read`, `agy usage --json`, latest Claude Code `rate_limit_event` (saved owner-only to `<appData>/claude-quota.json`), or plugin quota. Show `Unavailable` + reason when absent; never count Edzet runs as quota.
- **Errors and timeouts:** show bounded, redacted provider errors (never show errors, quota, refusals, or pre-tool narration as reply text). End runs only for silence (10 min no output/MCP activity), never total runtime; cancel gracefully (`turn/interrupt` / `session/cancel` / SIGTERM) before force-kill (2 s).

## Bundled AI and audio plugins

- **OpenRouter (`openrouter`):** bundled, default-on; owns requests, models, images, quota, settings, and provider ID `openrouter` (zero core code). Migrate `<appData>/openrouter.key` to secure storage; delete file only after readback matches.
- **Design AI Edit** uses the existing one-shot image runner without an MCP grant. Only configured image editors appear. The runner stages the selected source, optional active raster mask and optional 1200 px artboard preview (16 MiB total) with role names and discards them after the request. Codex receives native image arguments and Antigravity receives ACP image blocks. Plugin models advertise `imageEdit` for image input plus output. Split Layers sends one request per plane to Google: Nano Banana 3 via OpenRouter. A split requires this model even when another model runs Chat. The OpenRouter plugin prefers the native Images API for listed models, including opaque background and transparent foreground requests. Models available only through chat completions receive labeled image parts and Gemini image configuration. Model capabilities determine which options apply. A request for variants or separate cutouts can use several model calls. Cancellation propagates through the desktop binding. Apply checks the reviewed document version and rejects locked layers and groups.
- **Read Aloud (`read-aloud`):** opt-in bundled (default-off); Kokoro-82M v1.0 WASM in a web worker (never OS process). Bundle JS/JSON/CSS only; download model, ONNX Runtime Web, phonemizer, and voices on demand with pinned SHA-256 into global `api.data` via `api.net.downloadToData` in `api.jobs.run` (offline after). English only: skip Thaana with notice.

## Agent Skills (`SKILL.md` / `skills.md`)

- Plugins may ship `skills/<name>/SKILL.md`. The default-on bundled plugins provide `design-studio`, `document-designer`, `presentation-designer`, `moodboard-designer`, `writing-styles`, `dhivehi-thaana`, `plugin-builder`, `workspace-organizer` and `writing-assistant` (`data-notebook` adds its skill when enabled).
- Standalone user skills live in `<appData>/skills/<name>/SKILL.md` across all projects. For a shared name, a user skill takes precedence over a vault skill (`<vaultRoot>/.edzet/skills/`), followed by installed plugin and bundled plugin skills. Disabling an owner hides its skills. Older `skills.md` files remain readable.
- The desktop core gate protects Skill Writer, document conversion, companion file operations, forks and discovery. Skill descriptions support up to 1,024 Unicode characters. The index exposes scalar metadata, while Skill Writer and installation preserve structured YAML fields. Save as Skill uses the current Markdown draft, removes document frontmatter and derives a description and lowercase slug. Titles without ASCII letters or numbers default to `document-skill`. Explicit overwrite replaces the instructions and preserves local companion files.
- The manager confines companion files to `references/` and `assets/` with `os.Root`. Text reads and edits require UTF-8 and at most 256 KiB. Forks copy supporting files, including binary assets, and give the copy a new name. Creation, conversion, forking and installation enable the global skill and emit `skills:changed`. Chat refreshes its available skills immediately. Manual selections remain per chat.
- Discover opens Work Essentials, ten embedded skills for writing, research, documents, data, presentations and office work. Browsing, preview and installation work offline. Installing a skill creates an editable global copy and records `edzet-work-essentials` as its source.
- Search skills.sh sends the search text to `https://skills.sh/api/search` and shows up to 40 results with source and install count. An empty search uses “web research”. Recent results are available in memory if a search fails. Preview resolves the skill folder in the GitHub tree, caches the selected document and records the resolved path on install. Ambiguous matches require choosing a path from the repository.
- The GitHub selector includes Knowledge Work, Office & Business, Academic Research, Research Writing and Scientific & Quantitative skills. Custom public repositories persist in `<appData>/skills-registries.json`. All marketplace requests use anonymous HTTPS without redirects. The timestamped GitHub catalog in `<appData>/skills-registry-cache.json` supports offline inspection. Refresh bypasses the 30-minute freshness interval. Reading text companions and installing third-party skills require GitHub access.
- Discovery considers up to 200 skill documents per repository, each at most 256 KiB. Review third-party instructions before installing. Installation verifies the document against the catalog, checks Git blob IDs for companion downloads and stages at most 100 regular companions (4 MiB each, 16 MiB total). It never runs repository code or installs executable hooks. Reinstall replaces the global skill directory. Frontmatter metadata records `edzet-source-repo`, `edzet-source-ref`, `edzet-source-path` and `edzet-source-version` for update checks.
- `metadata.edzet-default-for` (e.g. `presentation`) preselects skills in new manual-mode chats on matching kinds. New Canvas chats preselect `moodboard-designer` while enabled (applies only to mood boards and visual direction).
- Two `skillMode` modes:
  - `manual` (default): only user-selected skills inject in full (none if empty); `edzet_list_skills`, `edzet_read_skill`, `edzet_read_skill_file`, and `edzet_toggle_skill` are hidden, unsearchable, and refused.
  - `auto`: injects Level-1 summaries of allowed skills and lets the model read only those.
- Turned-off skills are unreadable by any run or client.

## Bare-bones prompts and workspace scoping

- Keep hardcoded chat/inline system prompts minimal: identity, active scope pointer, tools hint (call core tools directly; `edzet_search_tools`/`edzet_call_tool` for the rest), and loaded skills only (full in `manual`, Level-1 in `auto`/inline; disabled/unloaded omitted).
- **Never trim workspace scoping:** every chat turn for every provider states active folder name, working directory, project ID, blank-folder vs. open-doc state, and workspace rules (create/save Edzet docs via MCP in that folder; never create unadded folders, standalone doc files, or writes outside Edzet folders). Run CLIs in that folder. MCP create tools default omitted `projectId` to open folder and reject projects neither open nor a sidebar card (scoping, not a native-tool sandbox).

## Chat persistence (`internal/chat`)

- Store project-scoped threads in SQLite (`chat_*`, schema 16): uncapped messages (latest 50 sent/turn; paged Load earlier), per-harness `SessionID`, and thread settings (skills, sub-agents, harness, model, effort).
- `allDocuments` covers project history; `documentId` tracks latest turn context (captured at send). File switches never switch chats. Validate project membership before updates.
- Import `localStorage` (`edzet.chat.v1.*`) once per key without deleting keys; keep only UI conveniences (sidebar width, last thread/project, model picks) in `localStorage`.

## Scheduled follow-ups

- Stored top-level chats call `edzet_schedule_task` (independent of sub-agent toggle) with a task + `delaySeconds` or RFC3339 `runAt` (with timezone, <= 30 days). Limits: 1 pending/chat, <= 10 consecutive scheduled turns before a user message.
- Survives restart; runs desktop-only once providers load and thread is idle, using thread folder, captured doc, current settings, session, and recent history; emits wake and saves reply (`origin: scheduled`).
- Claim before provider start to prevent crash replay; report start errors in Chat. Stopping, archiving, or deleting cancels pending work.

## Sub-agents

- Core chat feature (default on/thread via `SubagentToggle.svelte`): `edzet_orchestrator_capabilities`, `edzet_delegate_task` (batch `images`+`style`, `illustration` SVG fallback, child `skills`), `edzet_task_status`, `edzet_task_cancel`, plus read-only `edzet_list_chat_threads` / `edzet_read_chat_thread`.
- Named models: call `edzet_orchestrator_capabilities` once with `{"query":"..."}` (`search` alias), reuse harness/model IDs across parallel tasks, ask if ambiguous/unavailable. Omit `target` to inherit parent (fresh session); harness-only picks its default model.
- Constant limits: **depth 1**, **3 running**, **20 per chat**.
- Settled sub-agents trigger one parent wake-up (`chat:changed` `wake`), delivered once, never if archived/deleted/user-stopped. Plugins cannot auto-invoke Chat or CLIs.

## MCP transport and Hybrid Tool Search Mode

- Authenticated Streamable HTTP on `127.0.0.1:0` (random per-session bearer token) + `edzet mcp` stdio with shared catalog and validation.
- Default both to **hybrid MCP Tool Search Mode**: core direct tools (doc get/list/search/create/update, `edzet_update_document_layout`, `edzet_edit_document_blocks`, folder/open-folder lists, HTML Design tools while on, browser tools while desktop plugin on, core presentation, spreadsheet, design, masking and Canvas tools, media inspection and listing, font listing, `edzet_read_attachment` when attached, `edzet_read_skill`/`edzet_read_skill_file` except Manual mode) alongside `edzet_search_tools` & `edzet_call_tool` (respecting read-only grants/plugin gates, emitting resolved inner names). Flat opt-out: `?mode=full` / `--full`.
- Maintain `edzet_*` parity across workspace/projects, 1-level folders, documents, templates, revisions, media, exports, non-secret settings, batch, Plugins 3.0 (incl. live dynamic tools), read-only updates, and Skills. `edzet_search_tools` never returns empty (partial matches → category directory).

## Security and credential isolation

- Use only local CLI logins or Edzet-designated credentials. Never read, copy, export, inject, or borrow another project's secrets from envs, caches, logs, threads, or fixtures (Spinoff is read-only reference); never print secrets. Report missing logins and continue independent work.
- Keep tokens out of URLs, args, logs, Wails events, and `localStorage`. Minimize subprocess envs, use owner-only temp files removed on session end, and redact nested secrets/tokens before emitting or persisting activity.
