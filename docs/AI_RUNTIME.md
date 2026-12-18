# AI Runtime, Harnesses, Skills, Sub-agents, and Security Guide

Rules for local AI CLI harnesses, AI provider plugins, Agent Skills, Chat persistence, Sub-agents, MCP Tool Search Mode, Thinking Level, Quota, and security/credential hygiene.

## Do not control the models

- Codex, Claude Code, and Antigravity runs (chat, inline, and image) keep every native tool and the user's own CLI configuration, MCP servers, plugins, and skills, with full access: shell commands, file writes, and network, without approval prompts:
  - Codex: `danger-full-access` with approval policy `never`
  - Claude Code: `--dangerously-skip-permissions`
  - Antigravity: `agy acp --dangerously-skip-permissions`
  - Every approval or permission request is accepted.
- Never add disable flags, tool allow or deny lists, sandboxes, or permission denials.
- Add Edzet's MCP server alongside, and run each CLI in the open vault (a temporary directory when there is none). The owner accepted that text in a document can steer a model into running commands as the user.

## Harnesses, discovery, Thinking Level, and Quota

- Offer Codex (`codex`), Claude Code (`claude`), Antigravity (`agy`), and the providers plugins add (OpenRouter among them) with a `Default` model choice and discovered models per provider. Persist model selection per harness in `localStorage`.
- Discover models from each CLI's supported source:
  - Codex: app-server `model/list`
  - Antigravity: ACP session options including `thought_level`
  - Claude Code: documented aliases with `--effort` levels from `claude --help`
- **Codex**: run chat and inline turns through `codex app-server` so replies and reasoning stream; keep `codex exec` for the one-shot inline Image action only. Save each `imageGeneration` item of an app-server turn into the vault `assets/` through the safe media writer, show it as `image_generation` activity, and steer the turn with the asset path so the model can place it. Scope `default_tools_approval_mode="approve"` to `mcp_servers.edzet` so authenticated Edzet MCP writes and deletes can finish.
- **Antigravity**: must use standard JSON-RPC ACP exclusively through the installed, unmodified `agy acp` or `antigravity-acp` binary. Use native `oauth-personal` sign-in and pass authenticated loopback HTTP MCP via ACP `mcpServers`. Refuse an agent that reports `mcpCapabilities.http` false or omits it, except the Antigravity ACP Server, which omits it since 1.5.22 while accepting HTTP servers; session setup still fails closed if it rejects the server. Use run-scoped, server-observed Edzet MCP events to avoid duplicate tool activity from ACP updates. Antigravity has no image item, so tell it to copy images into `assets/` itself. Keep `edzet_search_tools` results under about 10 KB, naming the tools left out. Never invoke the Antigravity print flags (`-p` or `--print`), scrape or proxy OAuth tokens, or query undocumented quota endpoints. Use the CLI's own profile, so never write its settings.
- **Thinking Level**: offer only where the provider really applies it — Codex `turn/start` effort, Claude Code `--effort`, a plugin provider's reported efforts (OpenRouter `reasoning.effort`), and Antigravity effort model variants (or `thought_level`). List only each model's reported levels and hide the control for models without any. There is no Default level: a model with levels starts at Low (or its lowest level without Low) and sends it, and runs use a higher level only after the user picks one, which is persisted per model.
- **Quota**: read quota left only from each CLI's supported source — Codex app-server `account/rateLimits/read`, `agy usage --json`, and the latest Claude Code stream-json `rate_limit_event` from an Edzet run (Claude Code has no on-demand quota command). Show `Unavailable` with the reason when a CLI reports none.
- **Errors and timeouts**: show each provider's own bounded, redacted error instead of a generic failure, and never show error, quota, refusal, or pre-tool narration text as a reply. End a run for silence (no provider output or MCP activity), never for total run time, and cancel CLIs gracefully before force-killing them.

## Bundled AI and audio plugins

- **OpenRouter (`openrouter`)**: bundled plugin, enabled by default for new and existing plugin registries. It owns the OpenRouter requests, models, images, quota, and settings page; core holds no OpenRouter code. A key from an earlier version (`<appData>/openrouter.key`) moves to the plugin's secure storage, and the file is deleted only after the stored key reads back identical. The `openrouter` provider id belongs to the bundled plugin.
- **Read Aloud (`read-aloud`)**: opt-in bundled plugin (disabled by default): Kokoro-82M v1.0 in WebAssembly inside the webview, in a web worker and never an OS process. Bundle only its small JavaScript, JSON, and CSS; the model, ONNX Runtime Web, the phonemizer, and the voices are downloaded on demand with pinned SHA-256 checksums into `api.data` (global scope) through `api.net.downloadToData` inside `api.jobs.run`, and reading works offline afterwards. Kokoro v1.0 reads English: Dhivehi (Thaana) text is skipped with a clear notice.

## Agent Skills (`SKILL.md` / `skills.md`)

- All 8 bundled default skills ship inside bundled plugins enabled by default (`html-design` owns `document-designer`, `slide-design` owns `presentation-designer`, plus `moodboard-designer`, `writing-styles`, `dhivehi-thaana`, `plugin-builder`, `workspace-organizer`, and `writing-assistant`).
- Installed plugins can ship `skills/<name>/SKILL.md`. Writable user skills (`<appData>/skills/`) and optional read-only vault skills (`<vaultRoot>/.edzet/skills/`) keep precedence with `os.Root`-confined companion `references/` and `assets/` files.
- Skills can declare `metadata.edzet-default-for` (e.g. `presentation`) so new manual-mode chats on matching document kinds preselect them automatically. New Canvas chats preselect `moodboard-designer` while enabled. Its instructions apply only to mood boards and visual direction.
- Chats have two skills modes (`skillMode`):
  - `manual` (default): only the skills the user selected apply (none when nothing is selected), their full `SKILL.md` instructions go straight into the prompt, and the run has no `edzet_list_skills`, `edzet_read_skill`, `edzet_read_skill_file`, or `edzet_toggle_skill` (not listed, not searchable, refused when called).
  - `auto`: lists the allowed skills at Level 1 and lets the model read only those.
- No run or client can read a turned-off skill.

## Bare-bones prompts and workspace scoping

- Keep hardcoded chat and inline system prompts bare-bones: identity, active scope pointer, a tools hint (call core Edzet tools directly; use `edzet_search_tools` / `edzet_call_tool` only for the rest), and the loaded skills only (full instructions in Manual mode, a compact Level-1 list in Auto mode and inline runs; disabled or per-chat unloaded skills omitted completely).
- **The one exception that must never be trimmed away**: every chat turn, for every provider, states the active folder name, its exact working directory, the project ID, the blank-folder or open-document state, and the workspace rules (create and save Edzet documents in that folder through Edzet MCP tools; never create unadded folders, write standalone document files, or write outside the user's Edzet folders). Run the CLI in that folder.
- New content goes only where the user can see it: MCP create tools default an omitted `projectId` to the open folder and reject projects that are neither open nor a sidebar card. This is prompt and MCP scoping, not a sandbox on the models' native tools.

## Chat persistence (`internal/chat`)

- Persist chats in SQLite (`internal/chat`, `chat_*` tables, schema 16) as threads per project: every message, each harness's `SessionID`, and the thread's settings (skills, sub-agents, harness, model, and effort).
- Use `allDocuments` for project history, including older file chats. The thread's document ID is the latest turn's context. Sending a message captures the open file or an empty folder context. Changing files alone never switches chats. Validate project membership before updating a thread.
- There is no message cap in storage; a turn still sends only the latest 50 messages as its prompt window, and the chat loads messages in pages with Load earlier.
- Chats an earlier version kept in `localStorage` (`edzet.chat.v1.*`) are imported once per storage key and the keys are never deleted. Only per-device conveniences stay in `localStorage` (sidebar width, the last open thread per project, model picks).

## Scheduled follow-ups

- A stored top-level chat can use `edzet_schedule_task` independently of the sub-agent toggle. Provide a task and either `delaySeconds` or an RFC3339 `runAt` with time zone, up to 30 days ahead. Each chat can have one pending task. After ten consecutive scheduled turns, another user message is required.
- Pending tasks survive restart. Only the desktop runs them, once providers have loaded and the thread is idle. The continuation uses the thread’s folder, the document captured when scheduled, current settings, session and recent history. It emits a wake event and saves the assistant reply with origin `scheduled`.
- Chat shows the task, local time and Cancel. Stopping the chat, archiving it or deleting it cancels pending work. A task is claimed before starting the provider so a crash cannot replay an action automatically. If the provider cannot start, Chat reports the failure.

## Sub-agents

- Sub-agents are a core chat feature, not a plugin one: a chat run can hand tasks to another run on any available provider (`edzet_orchestrator_capabilities`, `edzet_delegate_task`, `edzet_task_status`, `edzet_task_cancel`), and read stored chats (`edzet_list_chat_threads`, `edzet_read_chat_thread`).
- For a named model, call `edzet_orchestrator_capabilities` once with a query such as `{"query":"5.6 Luna"}` (`search` remains an alias). Reuse the available harness and model IDs as `target.harness` and `target.model` across parallel tasks. Ask for clarification when the match is ambiguous or unavailable. Omit the entire target to inherit the parent provider and model with a fresh session. Specifying only a harness selects its default model.
- `edzet_delegate_task` also supports image batches (`images` + `style`), `illustration` SVG fallback, and child `skills`.
- Limits are constants: **one level deep**, **3 running at once**, **20 per chat**.
- When sub-agents finish, Edzet continues the chat that started them with one turn (the completion wake-up, `chat:changed` with `wake`), never while the chat is archived, deleted, or stopped by its user, and each result is delivered once. Plugins cannot auto-invoke Edzet Chat or the AI CLIs.
- Sub-agents are on by default per thread and switch off from the composer (`SubagentToggle.svelte`).

## MCP transport and Hybrid Tool Search Mode

- Serve authenticated Streamable HTTP in-process on `127.0.0.1:0` with a cryptographically random, per-session bearer token. Provide `edzet mcp` over stdio for external clients and keep the same catalog and validation in both transports.
- Default both transports to **hybrid MCP Tool Search Mode**: the core everyday tools are listed directly (document get, list, search, create, and update; `edzet_update_document_layout` and `edzet_edit_document_blocks`; folder and open-folder lists; HTML Design get and update while that plugin is on; embedded browser tools while the desktop browser plugin is on; presentation create, get, set slide, add slide, update theme, `edzet_list_deck_designs`, and `edzet_check_presentation`; spreadsheet create, list sheets, read and write range; `edzet_read_attachment` when files are attached; `edzet_read_skill` and `edzet_read_skill_file` unless the run is in Manual skills mode) beside `edzet_search_tools` and `edzet_call_tool` for everything else, respecting read-only grants and plugin gates, with direct calls reporting the same activity as dispatched ones, and a flat-catalog opt-out via `?mode=full` on HTTP and `--full` on `edzet mcp`.
- Provide `edzet_*` parity across workspace/projects (read/update), one-level folders, documents (including search, duplicate, and import), templates, snapshots/revisions, vault media, exports, non-secret settings, batch operations, Plugins 2.0/3.0 (including live dynamic plugin tools and the HTML Design tools while that plugin is enabled), read-only update checks, and Agent Skills (plus run-scoped `edzet_read_attachment` for chat attachments).
- `edzet_search_tools` never answers a free-text query with nothing: fall back to partial matches, then the category directory.

## Security and credential isolation

- Use only locally installed CLI login mechanisms or credentials explicitly designated for Edzet. Never search for, read, copy, export, inject, or borrow another project's credentials, including from process environments, caches, logs, thread history, or test fixtures. Spinoff is a read-only source reference. If Edzet credentials or a CLI login are unavailable, continue independent work and report which login or credential is missing. Never print secrets.
- Keep tokens out of URLs, arguments, logs, Wails events, and `localStorage`. Minimize the subprocess environment. Protect token-bearing temporary files with owner-only permissions and remove them when their session ends. Redact nested secret fields and token values before emitting or persisting activity.
