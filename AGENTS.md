# FuseDocs project instructions

FuseDocs is a desktop Dhivehi Writing Studio. Use Wails v3, Go, SQLite with WAL, Svelte 5 and Vite. Keep the workspace usable offline for writing, organization and export. AI runs through locally installed CLI harnesses using existing user logins. Follow [PLAN.md](PLAN.md) for package boundaries, schema, interfaces, MCP parity and verification.

## Writing and organization

- Default to Dhivehi and Thaana with `lang="dv"` and `dir="rtl"` in the writing canvas. Use `dir="auto"` for mixed-language fields and content, including chat paragraphs, titles and user-entered metadata. Keep code blocks LTR. Test punctuation, text selection, clipboard, native input composition and mixed-script paragraphs.
- Use MV Faseyha, Faruma, Noto Sans Thaana and a clean system fallback in that order. Provide comfortable defaults and font size and line-height controls in a typography modal. Keep the optional phonetic Latin-to-Thaana helper opt-in and preserve native typing and composition.
- Include official and personal letters (`ސިޓީ`) with sender, recipient, date, subject, body and closing. Support print and PDF, DOCX, Markdown and HTML export.
- Include stories (`ވާހަކަ`) with overall plot, outline and ordered chapters or sections. Include essays and articles (`މަޒުމޫނު / ލިޔުން`) and general notes.
- Make style and tone profiles reusable. Support `އެންމެ މާތް`, `މާތް`, `އާދައިގެ` and literary registers, Dhivehi glossary terms, and reference snippets. Use the applicable profile, terms and references in AI writing prompts. Keep project defaults and document overrides together in the control that changes them.

## Desktop UI

- Keep the writing canvas dominant and use a compact single-row masthead. Use icons or icons with a one-word label where possible. Cap button labels at three words and use `title` tooltips for longer descriptions, with accessible labels for icon-only actions.
- Put settings, typography, register, templates, exports and setup in accessible `Modal.svelte` dialogs. Avoid permanent configuration walls and disclosure chevrons `▸` and `▼`. Use functional copy and preserve keyboard focus, modal dismissal and focus return.
- Persist the latest 50 chat messages per project/document and a `SessionID` per harness for that scope in localStorage. Keep active turns and event subscriptions alive across navigation and sidebar collapse. Render safe formatted Markdown with `dir="auto"`.
- Offer Codex (`codex`), Claude Code (`claude`) and Antigravity (`agy`) with a `Default` model choice and discovered models per CLI. Persist model selection per harness in localStorage.
- Show live Thinking and MCP activity in the chat. Use exact `fusedocs_*` names, formatted redacted arguments and `Running`, `Done` and `Failed` status. For Antigravity, use run-scoped, server-observed FuseDocs MCP events to avoid duplicate tool activity from ACP updates.
- Offer inline Draft, Rewrite/Polish, Translate (English and Dhivehi), Grammar/Spelling/Flow and Continue. Show live Thinking and an editable diff or preview. Apply only on explicit review confirmation and against the revision reviewed by the user. Keep inline runs read-only until apply.

## Storage, MCP and CLI boundaries

- Write portable `.fuse` files using YAML frontmatter with `fuse: 1` and a Markdown body. Read legacy `.dives` files found in a vault.
- Share one SQLite connection per workspace owner. Enable WAL and foreign keys. Route Wails and MCP operations through the same domain services. Emit `workspace:changed` after successful mutations so open views refresh without overwriting unsaved edits.
- Serve authenticated Streamable HTTP in-process on `127.0.0.1:0` with a cryptographically random, per-session bearer token. Provide `fusedocs mcp` over stdio for external clients and keep the same catalog and validation in both transports.
- Provide `fusedocs_*` parity across documents, folders/projects, sections/chapters, letter metadata, plot/outline, templates, style profiles, glossary, reference notes, snapshots/revisions, exports, non-secret settings and batch operations.
- Scope `default_tools_approval_mode="approve"` to `mcp_servers.fusedocs` in Codex sidebar runs so authenticated MCP writes and deletes can finish. Keep model filesystem writes and shell execution denied. Permit only FuseDocs MCP for workspace access in sidebar runs.
- Antigravity must use standard JSON-RPC ACP exclusively through the installed, unmodified `agy acp` or `antigravity-acp` binary. Use native `oauth-personal` sign-in and pass authenticated loopback HTTP MCP via ACP `mcpServers`. Never invoke the Antigravity print flags (`-p` or `--print`), scrape or proxy OAuth tokens, or query undocumented quota endpoints. Track Antigravity usage in the local `ai_usage` table. In the FuseDocs-owned ACP profile, limit model file access to read-only spill and FuseDocs MCP schema directories and deny model writes and shell execution.
- Use only locally installed CLI login mechanisms or credentials explicitly designated for FuseDocs. Never search for, read, copy, export, inject or borrow another project's credentials, including from process environments, caches, logs, thread history or test fixtures. Spinoff is a read-only source reference. If FuseDocs credentials or a CLI login are unavailable, continue independent work and report which login or credential is missing. Never print secrets.
- Keep tokens out of URLs, arguments, logs, Wails events and localStorage. Minimize the subprocess environment. Protect token-bearing temporary files with owner-only permissions and remove them when their session ends. Redact nested secret fields and token values before emitting or persisting activity. Keep native file output selection under desktop user control and MCP exports bounded to safe output locations or returned content.

## Delivery

- Never launch visible macOS GUI windows, native WebKit smoke-test apps, Finder windows, or open commands during automated tests or verification so agents never steal focus or interrupt the user's desktop. Keep all automated verification strictly headless.
- The lead owns contracts and integration. Assign disjoint Go and frontend paths to parallel delegates and put shared build, binding and contract files under explicit ownership. Include credential isolation and the no-remote-push rule in every handoff.
- The lead coordinates asynchronous waves with a scheduled T3 watchdog for checks that require waiting. The watchdog tracks the wave, delegates and completion condition. Schedule a follow-up if work is still active and retire the watchdog after the wave is verified. The lead checks integration and records verification before advancing.
- Run the post-wave checks after each delegate wave, including `go test ./...`, frontend `npm run check` with zero errors and warnings, `npm run build` and `make package`. Inspect the results from all owners before advancing. Keep Phase 0 limited to setup and planning.
- Package with the `Makefile` and `build/macos/package.sh`. Stage the Apple Silicon app, lint Info.plist, ad-hoc sign it, strictly verify it with `codesign --verify --strict` and publish locally to `release/FuseDocs.app` only after verification. Preserve the last valid app if a packaging attempt fails.
- Review and commit completed work locally. Never push to a Git remote.
