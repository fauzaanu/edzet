# AI Runtime, Harnesses, Skills, Sub-agents, and Security Guide

Rules for local AI CLI harnesses, provider plugins, Agent Skills, chat persistence, schedules, sub-agents, MCP Tool Search Mode, Thinking Level, Quota, and credential isolation.

## Do not control the models

- Codex, Claude Code, Antigravity, and Grok Build runs (chat, inline, image) keep all native tools and the user's CLI config, MCP servers, plugins, and skills with full access (shell, files, network) and no approval prompts:
  - Codex: `danger-full-access`, approval policy `never`
  - Claude Code: `--dangerously-skip-permissions`
  - Antigravity: `agy acp --dangerously-skip-permissions`
  - Grok Build: `grok agent --always-approve --no-leader stdio`
  - Accept every approval/permission request.
- Never add disable flags, tool allow/deny lists, sandboxes, or permission denials. Attach Edzet's MCP server alongside and run each CLI in the open vault (or temp dir if none).

## Harnesses, discovery, Thinking Level, and Quota

- Offer `codex`, `claude`, `agy`, `grok`, and plugin providers (incl. `openrouter`), each with `Default` + discovered models persisted per harness in `localStorage`: Codex app-server `model/list`, Antigravity ACP session options (`thought_level`), Claude Code documented aliases + `--effort` from `claude --help`, Grok Build ACP `initialize` `_meta.modelState.availableModels` (with `grok models` + static fallback).
- **Codex:** chat/inline via `codex app-server` (streaming replies/reasoning); `codex exec` only for one-shot Image. Save `imageGeneration` items to `assets/` via safe media writer, emit `image_generation` activity, and steer turn with each path. Scope `default_tools_approval_mode="approve"` to `mcp_servers.edzet`.
- **Antigravity:** unmodified `agy acp` / `antigravity-acp` JSON-RPC ACP only, `oauth-personal` sign-in, CLI's own profile (never edit its settings), loopback HTTP MCP via ACP `mcpServers`. Refuse `mcpCapabilities.http` false/omitted except Antigravity ACP Server (omits since 1.5.22; fail closed if rejected). Use server-observed MCP events (no duplicate ACP activity), instruct it to copy images to `assets/`, keep `edzet_search_tools` under ~10 KB naming omitted tools. **Never** invoke `-p`/`--print`, scrape/proxy OAuth tokens, or query undocumented quota endpoints.
- **Grok Build:** unmodified `grok agent --always-approve --no-leader stdio` JSON-RPC ACP v1, using the user's existing `grok login` credentials (never read `~/.grok/auth.json` or scrape tokens), loopback HTTP MCP via ACP `mcpServers` (`mcpCapabilities.http: true`), native `session/resume` / `session/load`, `--model` + `--reasoning-effort` + ACP `session/set_model` (`_meta.reasoningEffort`), `GROK_DISABLE_AUTOUPDATER=1` on background discovery/usage probes, and `use_tool` proxy deduplication for Edzet MCP calls.
- **Thinking Level:** show only where applied (Codex `turn/start` effort, Claude `--effort`, Grok Build `--reasoning-effort` / ACP `reasoningEffort`, plugin efforts / OpenRouter `reasoning.effort`, Antigravity variants or `thought_level`); hide when unsupported. No Default level: start at Low (or lowest) and raise only after user pick (persisted per model).
- **Quota:** read only supported sources — Codex `account/rateLimits/read`, `agy usage --json`, latest Claude Code `rate_limit_event` (saved owner-only to `<appData>/claude-quota.json`), or plugin quota. Show `Unavailable` + reason when absent; never count Edzet runs as quota.
- **Errors and timeouts:** show bounded, redacted provider errors (never show errors, quota, refusals, or pre-tool narration as reply text). End runs only for silence (10 min no output/MCP activity), never total runtime; cancel gracefully (`turn/interrupt` / `session/cancel` / SIGTERM) before force-kill (2 s).

## Bundled AI and audio plugins

- **OpenRouter (`openrouter`):** bundled, default-on; owns requests, models, images, quota, settings, and provider ID `openrouter` (zero core code). Migrate `<appData>/openrouter.key` to secure storage; delete file only after readback matches.
- **Design AI Edit:** uses the one-shot image runner with no MCP grant (only configured image editors appear). Stages source + optional raster mask + optional 1200 px artboard preview (<= 16 MiB total) with role names and discards after request (Codex native image args; Antigravity ACP image blocks; plugin models advertise `imageEdit`). **Split Layers** sends one request per plane to Google: Nano Banana 3 via OpenRouter regardless of Chat model (native Images API preferred for listed models; chat completions + labeled image parts fallback). Cancellation propagates through desktop binding; Apply checks reviewed doc version and rejects locked layers/groups.
- **Read Aloud (`read-aloud`):** opt-in bundled (default-off); Kokoro-82M v1.0 WASM in a web worker (never OS process). Bundle JS/JSON/CSS only; download weights/ORT/phonemizer/voices on demand with pinned SHA-256 into global `api.data` via `api.net.downloadToData` in `api.jobs.run`. English only (skips Thaana with notice).

## Agent Skills (`SKILL.md` / `skills.md`)

- **Precedence & storage:** `<appData>/skills/<name>/SKILL.md` (user) > `<vaultRoot>/.edzet/skills/` (vault) > installed plugin > bundled plugin (`academic-research`, `design-studio`, `document-designer`, `presentation-designer`, `moodboard-designer`, `plugin-builder`, `workspace-organizer`, `writing-assistant`, plus opt-in default-off `dhivehi-thaana`, `writing-styles`, `data-notebook`). Disabling an owner hides its skills; legacy `skills.md` stays readable.
- **Authoring & confinement:** Core gate protects Skill Writer, Save as Skill, companion ops, forks, and discovery. Descriptions <= 1,024 Unicode chars; preserve structured YAML fields. Save as Skill strips doc frontmatter, derives description + lowercase slug (`document-skill` fallback), and requires explicit overwrite (preserving companions). Companions are `os.Root`-confined to `references/` & `assets/` (UTF-8 edits <= 256 KiB); forks copy binary assets too. Mutations enable the global skill and emit `skills:changed`.
- **Discovery & marketplace:** Offline **Work Essentials** (10 embedded skills, source `edzet-work-essentials`); **skills.sh** search (`https://skills.sh/api/search`, <= 40 results, empty query = "web research"); curated + custom public GitHub repos persisted in `<appData>/skills-registries.json`, cached 30 min in `<appData>/skills-registry-cache.json`. All marketplace requests use anonymous HTTPS without redirects. Per repo: <= 200 skills (<= 256 KiB each), <= 100 regular companions (<= 4 MiB each, 16 MiB total), verified against catalog + Git blob IDs; never runs repo code or hooks. Records `edzet-source-{repo,ref,path,version}` in frontmatter.
- **Defaults & `skillMode`:** `metadata.edzet-default-for` (e.g. `presentation`) preselects skills in new manual chats on matching kinds; Canvas chats preselect `moodboard-designer` while enabled.
  - `manual` (default): only user-selected skills inject in full (none if empty); `edzet_list_skills`, `edzet_read_skill`, `edzet_read_skill_file`, and `edzet_toggle_skill` are hidden, unsearchable, and refused.
  - `auto`: injects Level-1 summaries of allowed skills and lets the model read only those.
- Disabled skills are unreadable by any run or client.

## Bare-bones prompts and workspace scoping

- Keep hardcoded chat/inline system prompts minimal: identity, active scope pointer, tools hint (call core tools directly; `edzet_search_tools`/`edzet_call_tool` for the rest), and loaded skills only (full in `manual`, Level-1 in `auto`/inline; disabled/unloaded omitted).
- **Never trim workspace scoping:** every chat turn for every provider states active folder name, working directory, project ID, blank-folder vs. open-doc state, and workspace rules (create/save Edzet docs via MCP in that folder; never create unadded folders, standalone doc files, or writes outside Edzet folders). Run CLIs in that folder. MCP create tools default omitted `projectId` to open folder and reject projects neither open nor a sidebar card (scoping, not a native-tool sandbox).

## Chat persistence, schedules, and sub-agents

- **Persistence (`internal/chat`):** SQLite (`chat_*`, schema 16): uncapped messages (latest 50 sent/turn; paged Load earlier), per-harness `SessionID`, thread settings (skills, sub-agents, harness, model, effort). `allDocuments` spans project history; `documentId` captures turn context at send; file switches never switch chats; validate project membership before updates. Import `localStorage` (`edzet.chat.v1.*`) once per key without deleting; keep only UI conveniences in `localStorage`.
- **Scheduled follow-ups:** Stored top-level chats call `edzet_schedule_task` (independent of sub-agent toggle) with task + `delaySeconds` or RFC3339 `runAt` (with TZ, <= 30 days). Limits: 1 pending/chat, <= 10 consecutive scheduled turns before a user message. Survives restart (desktop-only once idle); claim before start to prevent crash replay; saves reply (`origin: scheduled`); stop/archive/delete cancels pending work.
- **Sub-agents:** Default on/thread (`SubagentToggle.svelte`): `edzet_orchestrator_capabilities`, `edzet_delegate_task` (batch `images`+`style`, `illustration` SVG fallback, child `skills`), `edzet_task_status`, `edzet_task_cancel`, plus read-only `edzet_list_chat_threads`/`edzet_read_chat_thread`. For named models, call `edzet_orchestrator_capabilities` once with `{"query":"..."}` (`search` alias), reuse IDs across parallel tasks, ask if ambiguous/unavailable; omit `target` to inherit parent (fresh session). Constant limits: **depth 1**, **3 running**, **20 per chat**. Settled sub-agents trigger one parent wake-up (`chat:changed` `wake`), never if archived/deleted/stopped. Plugins cannot auto-invoke Chat or CLIs.

## MCP transport and Hybrid Tool Search Mode

- Authenticated Streamable HTTP on `127.0.0.1:0` (random per-session bearer token) + `edzet mcp` stdio with shared catalog and validation.
- Default both to **hybrid MCP Tool Search Mode**: core direct tools (doc get/list/search/create/update, `edzet_update_document_layout`, `edzet_edit_document_blocks`, folder/open-folder lists, HTML Design tools while on, browser tools while desktop plugin on, core presentation/spreadsheet/design/masking/Canvas tools, media inspection/listing, font listing, `edzet_read_attachment` when attached, `edzet_read_skill`/`edzet_read_skill_file` except Manual mode) alongside `edzet_search_tools` & `edzet_call_tool` (respecting read-only grants/plugin gates, emitting resolved inner names). Flat opt-out: `?mode=full` / `--full`. `edzet_search_tools` never returns empty (partial matches → category directory).

## Security and credential isolation

- Use only local CLI logins or Edzet-designated credentials. Never read, copy, export, inject, or borrow another project's secrets from envs, caches, logs, threads, or fixtures (Spinoff is read-only reference); never print secrets. Report missing logins and continue independent work.
- Keep tokens out of URLs, args, logs, Wails events, and `localStorage`. Minimize subprocess envs, use owner-only temp files removed on session end, and redact nested secrets/tokens before emitting or persisting activity.
