# Changelog

## 0.7.4

- **Windows In-App Self-Updater Fix (`#178`):** detached the working directory of both `edzet-core.exe` (`cwd: os.tmpdir()`) and the Windows relaunch/swap PowerShell helper (`command.Dir = os.TempDir()` + `Set-Location -LiteralPath $env:TEMP`) from the install folder so the swap helper no longer self-locks `%LOCALAPPDATA%\Programs\Edzet`, added swap error logging to `%TEMP%\edzet-update-error.log`, and synced `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\Edzet\DisplayVersion` after successful swaps.
- **Windows 11 Integrated Titlebar & Boot Theme Polish:** upgraded the Windows 11 integrated `32px` transparent titlebar overlay with synchronized Light/Dark/plugin themes, persisted the boot theme to eliminate dark-to-light startup flash, and removed the non-macOS native menu bar while preserving keyboard shortcuts (`Ctrl+Shift+I`, zoom, `F11`, and dev reload).
- **Native Windows PowerShell Local Build & Stager:** added a native Windows PowerShell local build and test script (`build/windows/build.ps1`) backed by a shared Electron app stager (`build/windows/stage-app.mjs`) with `ELECTRON_RUN_AS_NODE` isolation for `-Run` sessions.
- **Cross-Platform Electron Test Suite:** fixed Windows path handling and shell-less test execution across the Electron test suite.
- There is no schema change.

## 0.7.3

- **Infinite Canvas Stabilization:** added an Export Toast with Open & Show in Finder/File Explorer, fixed moved/stacked/detached Export panel routing, added native Copy as PNG & Copy as SVG and Canvas object Copy/Cut/Paste (`Cmd/Ctrl+C/X/V`), added huge-board export clamping with adaptive dot-grid stride, added vector SVG export (`ExportCanvasSVGFile`) and direct `FlushCanvas` retry, enforced fail-closed corrupt-scene recovery and docked Canvas flush on close/move, extracted the gesture state machine, consolidated text edits into single undo transactions, added proportional group resize, strict lock enforcement, 0px center-aligned card rotation, mixed-layer z-order, 60fps drag virtualization, semantic `'auto'` dark/light ink, smooth pressure-weighted strokes, `Intl.Segmenter` Thaana grapheme-safe wrapping, `"sheet"`/`"chart"` card-kind normalization, and universal pointer-capture resilience for Pen & drawing tools.
- **Browser Downloads to Folder Assets:** routed all browser downloads into the tab's project or active folder's `.edzet-assets/` directory, enabled safe `blob:` and `data:` downloads (such as bank and SPA CSV exports), added Windows `EBUSY`/`EPERM`/`EXDEV` retry fallback and fast-download race protection, added download confirmation and error toasts with Open/Reveal and immediate Assets tab refresh, and surfaced triggered and recent downloads automatically in `edzet_browser_act`, `edzet_browser_evaluate`, and `edzet_browser_status`.
- **Workspace & Project Governance:** changed the default documents folder to `~/Documents/edzet-documents` (removing legacy folder auto-detection) and added `CLA.md` and `TRADEMARK.md`.
- There is no schema change.

## 0.7.2

- **Native Grok Build CLI Harness & Provider Readiness (`#175`):** added native Grok Build CLI harness support with non-interactive auth readiness checks, updated `ModelPicker` to show only available AI providers, and added agent guidance for proactive parallel sub-agent delegation.
- **Screen Recorder v2.1 & Full v2 MCP Control:** added source-aspect frameless video export, a **Hide recording bar** toggle, a dedicated `28px` bottom recording bar, live AI activity markers, the `demo` Auto-Trim preset, calibrated static-screen detection, `ExtractFrame` and `exportProfile` RPC support, and full v2 MCP tool coverage.
- **Spreadsheet Readability Defaults:** widened default spreadsheet columns to `152px` and enabled default cell text wrapping while persisting explicit `wrap: false` overrides.
- **Native Windows 11 & macOS Titlebar Polish:** added a modern Windows 11 integrated titlebar with theme synchronization and Windows PE icon/version stamping, along with macOS native titlebar theme synchronization.
- **Opt-In Language & Writing-Style Plugins:** made the Dhivehi language and writing-styles plugins opt-in and refreshed the `edzet.com` landing page with live inline workspace recordings.
- There is no schema change.

## 0.7.1

- **Windows Electron 45 Packaging & Upgraded Self-Updater:** packaged full Electron 45 desktop bundles for Windows (`amd64` and `arm64` `.zip` archives and NSIS `-setup.exe` installers), hid the `edzet-core` subprocess console window on Windows (`windowsHide: true`), and upgraded `internal/updater` to safely verify, stage, swap, and relaunch full Electron application bundles with rollback protection.
- **Electron Runtime, Browser & Metal Recorder Optimizations (`#173`):** cached Chrome extension permissions, commands, and pre-compiled host matchers in memory; eliminated redundant startup extension manifest hydration; made main-window and detached-panel bounds persistence debounced and asynchronous; dirty-checked browser tab resize, device emulation, and overlay z-order updates; eliminated redundant CDP focus guards; routed browser viewport bounds over a direct preload IPC fast-path with throttled scroll handling; continuously drained `edzet-core` stdout after handshake; and accelerated macOS Metal recorder compositing and FFmpeg export with cached shadow/backdrop intermediates.
- **Dynamic Per-Video Auto-Trim Categories & Recorder Studio Polish:** replaced fixed trim rules with dynamic, full-coverage per-video Auto-Trim categories (including Agent Browsing classification), cleaner permission errors, and improved Export Studio progress and size feedback.
- **Focused macOS + Windows CI & Landing Page Refresh:** focused GitHub Actions CI and releases on Windows (paired with local signed macOS Apple Silicon releases; Linux packaging scripts remain in `build/linux/` for community self-builds), and updated `edzet.com` to document Chrome extensions, opt-in AI extension access, 4-edge panels & Floatables, Citations, and Screen Recorder Studio.
- There is no schema change.

## 0.7.0

- **Electron 45 Desktop Shell, WebSocket RPC & Performance Overhaul:** replaced the Wails desktop shell with Electron 45.8.2 (Chromium 156) paired with a multiplexed WebSocket RPC Go core and code-generated typed dispatcher, overlapping startup, native OS filesystem watchers, pooled `goja` VMs, warm stdio Python/R spreadsheet workers, O(1) disjoint spill skipping, and faster FTS5 indexing, SQLite write transactions, and SIGTERM shutdown.
- **Edzet Design System, Elyx Adoption & Desktop Polish:** established shared desktop, Android, and Elyx semantic design tokens with Edzet emerald and Chemical Light accents, Solar Linear icons by default, custom accessible `Select` controls, live Icon/Text size controls, zero-layout-shift and compulsory row-spacing invariants, and seamless full-space document and HTML Design surfaces.
- **4-Edge Docking, Multi-Monitor Detached Windows & Edzet Floatables:** rebuilt the desktop workspace around 2D panel tiling, vertical stacking, 4-edge docking (`Left` / `Right` / `Top` / `Bottom`), multi-monitor detached Electron windows, a symmetric Contextual Left Edge Rail with standalone dockable `Usage` and `Controls` panels, universal File-to-Panel multitasking, and **Edzet Floatables**.
- **Realtime Canvas Sync & Editing Fixes:** added Go realtime in-memory Canvas sync, fixed pointer-capture drag snap-back and lock ordering, prevented autosave from interrupting active inline text edits, and fixed in-place text focus and height growth.
- **Citations, Academic Integrity & Inline PDF:** added a 6-style citation engine (BibTeX/RIS import, RTL support, live formatted citations in Editing mode, equation numbering, and academic presets), an offline Academic Integrity engine with jump highlights, quick fixes, and persistent audits, academic MCP tools and research skill, inline PDF rendering in the Electron browser, and `edzet_read_asset`.
- **Chrome Extensions & Browser Upgrades:** added Chrome Extension management with Chrome Web Store "Add to Edzet" install, MV3 API bridge (`sidePanel`, `cookies`, `tabGroups`, `action.onClicked`, session storage, and docked popup view), opt-in AI-authorized (`allowAiChat`) popup inspection, debugger-free human browsing with lazy on-demand AI CDP attach, Google sign-in User-Agent / Client Hints / OAuth alignment, and configurable default Agent browser viewport (`defaultAgentViewport`).
- **Recorder v2 Studio & FFmpeg Export:** rebuilt screen recording with an FFmpeg Export Studio modal, granular Auto-Trim rules with static-screen detection, DOM-aware 9:16 Smart Pane, Split Stack, and semantic HTML-boundary framing, draggable Studio custom crop box, and 5 animated 60fps "Made with Edzet" End Cards.
- **Unlinked Cross-Folder Chats & Agent Controls:** added standalone unlinked cross-folder chat threads, editable synthetic chat history, per-folder Edzet/Assets/All views, and Settings → Agents & Chat limits.

**Upgrading** from 0.6.1 moves the workspace database from schema 19 to 20. Migration `020_unlinked_chats.sql` allows `project_id` to be `NULL` on `chat_threads` for standalone cross-folder chats while preserving folder-linked foreign keys and archive triggers. Older builds cannot open the upgraded database. Back up the Edzet app data folder before upgrading if you may need to go back.

## 0.6.1

- **Compact Chat Tool Activity & One-Click Sub-Agent Threads:** redesigned main-chat tool-call display into compact collapsed-by-default tool and failure badges that expand into linked arrow-connected actions with icon-only statuses, and enabled one-click navigation directly into dedicated sub-agent threads with delegation details and cancellation inside the child view.
- **Sub-Agent Inspector Consistency (`#165`):** ensured opening a sub-agent thread from any entry point — including the top-right Working Agents indicator — always resolves its parent chat and opens the read-only sub-agent inspector with Back/Escape return, sub-agent identity, and no top-level composer.
- **Workspace Menu & Templates Cleanup:** moved **Templates** out of the global More tools popover into document-specific surfaces (`Add → Document → From template` and document tools) and moved **Content width** into Appearance settings.
- **Faster CI & Releases:** moved hosted macOS Go unit tests to nightly scheduled runs while standardizing local macOS pre-push testing and builds so PRs, `main` pushes, and `v*` tag releases no longer stall on hosted macOS runner capacity.

## 0.6.0

- **Chat QoL — Scheduling v2, Settings Management & Standalone Threads (`#162`, `#163`):** slimmed resumed scheduled continuation prompts so existing CLI sessions skip redundant workspace/tools/skill context, added atomic **Send now** (running immediately and cancelling the pending timer), added a full-canvas **Settings → Schedules** studio panel across all projects (create, edit, pause/resume, run now, delete, and open thread), and enabled scheduled tasks to run either inside an existing chat or as their own fresh individual chat thread.
- **Chat QoL — Message Queuing & Steering (`#162`, `#163`):** kept the composer (including attachments, `@` mentions, and voice dictation) usable during active turns with a single-row footer offering **Queue** (`Enter`, auto-sent on clean turn completion, paused on error/Stop, with inline edit, reorder, delete, and **Steer now**) and **Steer** (`Cmd/Ctrl+Enter`, gracefully interrupting and sending immediately without suppressing wake-ups or cancelling pending schedules).
- **Chat QoL — Cross-Thread Reading, Multi-Project Concurrency & Follow Opt-Out (`#162`, `#163`):** promoted `edzet_list_chat_threads` and `edzet_read_chat_thread` to core tools with visible sidebar-project scope, archive filtering, and message-body search; fixed background-project MCP, search, media, browser, and disk-sync scoping so multiple projects can run agents concurrently while keeping the canvas focused on the active project; narrowed document locking to active writes; and added a user toggle to disable live tool-call following alongside a top-right Working Agent indicator and **Focus agent** jump across projects.
- **Data Notebook & Managed Runtime Approvals (`#157`, `#158`):** bundled the opt-in **Data Notebook** plugin (disabled by default) with offline Go, vault SQLite, and optional Python cells, added explicit user approval for custom PyPI and CRAN libraries in managed runtimes, and fixed live saving for custom file editors and browser workspaces.
- **Release Optimization Cadence:** added automated GitHub Actions tracking to open a `neon`-labeled whole-project optimization pass issue after every 5 releases following `v0.5.0` and gate subsequent releases until it is closed.

**Upgrading** from 0.5.0 moves the workspace database from schema 18 to 19. Migration `019_chat_schedules_v2.sql` expands `chat_schedules` for multi-schedule and standalone-thread execution and tracks autonomous schedule chain depth on `chat_threads`. Older builds cannot open the upgraded database. Back up the Edzet app data folder before upgrading if you may need to go back.

## 0.5.0

- **Design Studio (`#152`, `#155`):** added the lightweight single-artboard Design format (`kind: design`) for generative social graphics and posters with WebView render parity, object/subject masking, a resizable persistent Layers panel (`256px` default), 15 tone and color adjustments, duotone presets, 3-way color grading, OpenRouter Gemini Nano Banana 3 layer-based image editing (native transparent PNG backgrounds, `1K`–`8K` resolution, aspect ratios, masks, and artboard context), and one-click **Split Layers** / **Decompose into Layers** into native grouped Edzet cutout layers.
- **Unified Full-Screen Settings (`#129`):** replaced the modal Settings dialog with a full-canvas Settings studio view unifying Appearance, Editor, Runtimes, Skills, Media, Phone, Updates, Plugins, and Browser.
- **Standalone Skills Studio & Work-Focused Skill Discovery (`#153`, `#156`):** added a dedicated global Skill Manager & Skill Writer (structured metadata, Markdown Write/Split/Preview & Raw `SKILL.md` editor, companion `references/`/`assets/` files, one-click forking), **Save as Skill** directly from open Markdown documents, and full-screen **Discover Skills** featuring 10 offline **Work Essentials** skills, live `skills.sh` directory search, and curated public knowledge-work GitHub registries.
- **Plugins 3.0 — Custom Vault File Formats, Isolated SQLite & Script Runtimes (`#142`, `#154`):** enabled plugins to register standalone text/binary vault file formats (`fileFormats`) with full-canvas editors and optimistic revision-checked atomic saves, own isolated per-plugin SQLite databases (`api.db`, strictly separated from Edzet's core DB), and execute Go, Python, and R code (`api.runtime` plus headless `handler: "go"` MCP tools) using Edzet's built-in Go sandbox and managed runtimes.
- **OpenRouter Catalog & Streaming Reliability:** fixed OpenRouter `/images/models` schema parsing so all live models (including Google Nano Banana 3) load cleanly, raised SSE stream line caps to 32 MiB for multimodal responses, and routed Nano Banana 3 image edits through OpenRouter's `/api/v1/images` endpoint.

## 0.4.44

- **Edzet Sheets — Expanded Formula Engine (`#151`):** expanded from 28 to 217 Excel/Google Sheets functions with Go↔TypeScript parity across conditional aggregation, lookups (`XLOOKUP`, `XMATCH`, `OFFSET`, `INDIRECT`), logic/errors, date/time, text/regex, math/rounding, descriptive statistics, probability distributions, financial functions, dynamic arrays (`FILTER`, `SORT`, `SORTBY`, `UNIQUE`, `SEQUENCE`, `TOCOL`/`TOROW`, `VSTACK`/`HSTACK`, `TAKE`/`DROP`, `CHOOSECOLS`/`CHOOSEROWS`, `TRANSPOSE`, `FREQUENCY` with `#SPILL!` and `#` spill-range references), and `LET`/`LAMBDA`/higher-order helpers; added OOXML `_xlfn.` and 1900/1904 date epoch compatibility plus formula bar autocomplete and live parameter signatures.
- **Edzet Sheets — Sandboxed Script Formulas & Managed Runtimes:** added `=GO(...)` (built-in sandboxed Go interpreter), `=PYTHON(...)`/`=PY(...)`, and `=R(...)` with Edzet-managed isolated runtimes, a hardcoded curated data-library allowlist, dynamic array spill support, and a private local per-workbook trust gate with runtime manager UI.
- **Canvas:** added rich note/text overlays, connector flow polish, chromeless image cards, smart auto-flow layout engine with viewport-balanced placement, and whole-board snapshot export to PDF, JPEG, and PNG.

## 0.4.43

- **Edzet Remote for Android:** live rendering of Edzet Sheets charts (including Sankey, alluvial, chord, treemap, geomaps, and all 26 native chart types) directly on Canvas cards and tap-to-inspect dialogs, with automatic cache invalidation when linked spreadsheets change.
- **Canvas:** normalize `text`/`label`/`title` aliases on create and edit (`#149`), document per-type fields in MCP schemas, and defensively render legacy boards saved with misplaced text keys.
- **CI & Cross-Platform Reliability:** run the full 4-OS test matrix (`Linux amd64`, `Linux arm64`, `macOS arm64`, `Windows amd64`) on every `main` push, add shared desktop-session / PDF-browser / file-permission test guards, and add `make check-cross`.

## 0.4.42

- **Canvas whiteboard** adds an infinite visual workspace with linked document, slide, live sheet chart, media, and browser cards, JSON Canvas 1.0 import/export, fill-mode image framing with optional fixed aspect ratios, and one-click Browser-to-Canvas clipping.
- **Sheets expansion** introduces network, Sankey, alluvial, chord, treemap, sunburst, and offline geomap visualizations alongside interactive dashboards, slicers, timelines, offline story playback, calendar-aware forecasting, specialist statistics (multivariate, survival, mixed effects, and hypothesis testing), live editable charts with 2× PNG/PDF/SVG export, and native XLSX chart and sparkline round-tripping.
- **Adaptive Browser** supports per-tab engine routing with native macOS WebKit (`WKWebView`) and fullscreen playback, element inspection, screenshot capture, navigation history, and hardened bridge and loopback isolation.
- **Edzet Remote** adds multi-project switching, native Cloudflare Tunnel support with hardened tunnel management, simplified Phone Settings, native Canvas viewing on Android, faster progressive transport, and fullscreen browser mode.
- **Voice Input & workspace UX** aligns dictation controls with Chat using a simplified picker and processing state, moves workspace actions to an expandable sidebar rail with customizable project card colors, and surfaces OpenRouter and plugin credit balances in sidebar Usage.
- **Bundled `moodboard-designer` plugin** ships enabled by default to preselect visual direction and mood-board guidance for Canvas chats (17 bundled plugins, 12 enabled by default, 8 default Agent Skills).
- **Security, performance, and reliability** hardens Canvas boundaries, AI streaming redaction, vault writes, slide/Office/PDF/DOCX rendering, popover focus and RTL context menus, Dhivehi lexicon handling, and backend storage/search indexing.

**Upgrading** from 0.4.41 moves the workspace database from schema 16 to 18. Migrations `016_canvas_search.sql` and `017_performance_indexes.sql` add Canvas-aware full-text search indexing and workspace query indexes. Older builds cannot open the upgraded database. Back up the Edzet app data folder before upgrading if you may need to go back.

## 0.4.41

- **Edzet Remote for Android** pairs with your desktop from Settings → Phone. Use a trusted phone to read saved files, preview slides, chat and manage files in the current project.
- **Projects** lets you remove the last project without reopening inactive folders.
- **Document style profiles** give each document an English or Dhivehi starting point. Save custom profiles and override individual blocks. Faruma, MV Waheed and Source Serif 4 are included for offline use.
- **Appearance** opens in the workspace with searchable controls for text, icons, spacing, document width and sidebars. Changes are saved on this device and can be reset individually.
- **AI tools** can inspect, adjust and reset appearance. Agents can capture the Edzet interface directly.

## 0.4.4

- **Document export** is available beside Document tools and from the workspace toolbar. The file download and right-click menus now offer Markdown PDF, HTML Design PDF when enabled, and plugin export formats for the selected document.

## 0.4.3

- **Windows Browser** fixes a blank page that could appear even after the tab title and icon loaded. The active page stays visible when switching tabs or returning from a dialog.
- **Chat history** now saves each reply after the message that prompted it, even when a provider responds or reports an error immediately.

## 0.4.2

- **Projects** shows file details, save status, linked chats and activity in the sidebar. Delete confirmations open near the control you used.
- **Edzet Browser** adds floating page controls and keeps pages visible when sidebar menus fit beside them. Resizing and switching pages are smoother.
- **Sub-agents** can research in separate project tabs. Choose a model by name and follow each task in chronological order alongside other chat activity.
- **Desktop interactions** include faster keyboard navigation in the model picker, lighter AI highlights and improved reduced-motion support.

## 0.4.1

- **Project chat** keeps its conversation and CLI session when you switch files. Schedule a follow-up in the same chat and Edzet remembers which file it concerns.
- **Projects** now groups files, pinned items and recent activity in one sidebar. Follow along as Edzet opens the file, slide, sheet or browser page it is working on.
- **Edzet Browser** saves pages in your project, keeps navigation history in Trails and uses WebView2 on Windows.
- **Editing and export** improvements include quick access to paragraph actions and formatting controls, custom accent colors and fixes for PDF page breaks.

**Upgrading** from 0.4.0 moves the workspace database from schema 14 to 16. Migrations `014_chat_schedules.sql` and `015_schedule_document.sql` store scheduled follow-ups and their original file references. Older builds cannot open the upgraded database. Back up the Edzet app data folder before upgrading if you may need to go back.

## 0.4.0

- **Built-in Browser plugin (`browser`, Issue #120 / PR #124):**
  - Added an enabled-by-default `browser` plugin backed by an on-demand native Chromium (CEF 156) runtime installer (`<appData>/browser-runtime/`) with SHA-256 verification, `os.Root`-confined extraction, and a zero-link dynamic C-API bridge so the base installer stays lean.
  - Added persistent and incognito browser profiles, a Browser workspace tab and resizable side pane, hardened URL policies, a pure-Go CDP controller with human/AI turn-taking (`TakeControl` / `HandBack`), and 11 plugin-gated `edzet_browser_*` MCP tools (16 bundled plugins total, 11 enabled by default).
- **Document Edit History & unified Undo/Redo (Issue #123 / PR #126):**
  - Added automatic AI turn checkpoints (`ai_before` / `ai_after`), external MCP / disk-resync safety snapshots, coalesced automatic human edit checkpoints (`auto_human`), SHA-256 content deduplication, and bounded retention across Docs, Slides, and Sheets.
  - Replaced fragmented Docs undo with unified `DocHistory` undo/redo (`Cmd/Ctrl+Z`, `Cmd+Shift+Z`/`Ctrl+Y`), added Slides and Sheets history parity, upgraded the History popover with paired AI Turn cards (`All` / `AI` / `Manual`), added mode-aware `SnapshotPreview` and diffs across Docs/Slides/Sheets, and added inline Chat turn checkpoint chips (`View changes` / `Revert`).
- **Voice Input API & built-in Voice plugins (Issue #117 / PR #122):**
  - Added Plugin 3.0 voice provider support (`voice:provider` permission, `api.voice.registerProvider`, lifecycle hooks), host microphone capture, and dictation UI (`Status`, `VoicePicker`, `VoiceBar`, `BottomChat`, `InlineSlip`, `CommandPalette`, `Mod+Shift+M`).
  - Added two bundled default-enabled voice provider plugins: offline `whisper-voice` (in-worker WASM ONNX with on-demand SHA-256-verified weights) and cloud `openrouter-voice` (any OpenRouter audio-input or STT model using an OS Keychain API key).
- **Sheet-to-Document Mail Merge (Issue #119 / PR #121):**
  - Added Dialect-2 `{{field}}` dynamic merge fields with Go/TypeScript golden parity, Go-side spreadsheet cell formatting, batch export (`combined`, `zip`, `folder` across HTML, PDF, and DOCX), the `MailMerge` modal, inline **Make Dynamic Field** and `{{` autocomplete in the editor, and 4 MCP tools (`edzet_convert_to_merge_fields`, `edzet_inspect_merge_fields`, `edzet_configure_merge`, `edzet_export_mail_merge`).
- **Dhivehi language tools & desktop polish (Issues #113, #114, #116):**
  - Added Thaana spell checking, orthography linting, an upgraded 38.7k offline Radheef dictionary (with `Option`/`Alt` hover lookup), on-demand AI word explain and language review, prompt-first Connect via MCP setup, and desktop UI/popover/composer polish.

**Upgrading:** this build upgrades the workspace database from schema 13 to schema 14 (migration `013_revision_metadata.sql`: revision metadata, AI turn attribution, content hashes, and indexes). Older builds cannot open the database afterwards, so back up the Edzet app data folder first if you may need to go back.

## 0.3.2

- Presentations Design System v2 (Issue #110):
  - **Theme v2 & declarative layouts:** semantic color roles, surface variants, per-script Dhivehi/English fonts, visual motifs, solid/gradient/image+scrim slide backgrounds, `icon` elements, SVG support, unknown-key preservation, 14 new declarative layouts with RTL mirroring (shared Go/TypeScript golden fixtures), and ordered deck `sections`.
  - **Bundled `slide-design` plugin & deck design packs:** new enabled-by-default `slide-design` plugin (13 bundled plugins total) shipping curated themes, layouts, starter decks (`decks/{themes,layouts,starters}/*.json`), and the `presentation-designer` Agent Skill (7 bundled skills total), plus merged core/plugin/user/vault deck design packs.
  - **Design tab, Design check & PPTX v2 export:** new Design tab UI and deterministic Design check (`edzet_check_presentation`), headless slide rendering (`edzet_render_slide`), and PPTX v2 export with headless SVG rasterization and fidelity warnings.
  - **MCP & AI improvements:** promoted `edzet_list_deck_designs`, `edzet_check_presentation`, and `edzet_update_presentation_theme` to core MCP tools, added `edzet_save_deck_design`, `edzet_set_presentation_sections`, and `edzet_render_slide`, added default-on skills by document kind (`metadata.edzet-default-for`), and extended `edzet_delegate_task` with batch `images`/`style`, `illustration` SVG fallback, and child `skills`.
- There is no schema change.

## 0.3.1

- First-class MCP-only mode for external AI harnesses:
  - Added a top-bar `MCP` button near Chat that opens the Connect via MCP dialog with a live `Check connection` test and copy-paste setup commands and configs for Codex, Claude Code, Antigravity (`agy`), T3 Code, OpenCode, Pi, and generic stdio MCP clients (supporting both default Search Mode and `--full` catalog mode).
  - Added `edzet mcp check [--json] [--full]` on the CLI and the direct `edzet_get_mcp_context` MCP tool for discovering active and sidebar folders, targeting rules, runtime mode (`desktop` or `headless`), and tool boundaries without leaking credentials.
  - `edzet_list_open_folders` now includes each folder's `projectId`. Explicit `projectId` targeting works reliably across desktop folder switches, and missing, removed, or invalid targets are rejected without silently redirecting writes.
  - Added resilient desktop-owner disconnect and restart recovery in the `edzet mcp` stdio proxy, plus clear availability boundary errors for desktop-only webview plugin tools and run-scoped in-app chat tools.
- There is no schema change.

## 0.3.0

- Rich Documents: word-processor layout in plain Markdown files. Set page size, margins, columns, headers, footers, watermark, numbering and named styles, use different Dhivehi and English fonts per style or selection, and add merged tables, callouts, footnotes, math, a table of contents and form fields.
- Edit them in place with a page sheet, Format popover, Page & Styles dialog, table editor, page preview and Tab handling.
- Word-grade DOCX export, and HTML, PDF, print and plain Markdown exports that follow the same layout and report what they cannot reproduce.
- AI can lay out and edit documents block by block through new MCP tools (`edzet_update_document_layout`, `edzet_edit_document_blocks`, `edzet_get_document_blocks`, `edzet_get_document_report`, `edzet_get_document_syntax`, `edzet_list_fonts`).
- `edzet_export_document` now refuses presentations; use `edzet_export_presentation`.
- Chats are now kept in the workspace database instead of the browser's local storage, with no 50-message limit. A turn still sends the latest 50 messages to the AI, and older messages load with Load earlier.
- Chat history: each folder and document can hold many chats. Search them, switch between them, start a new one, rename, archive or delete them from the Chat header.
- Sub-agents: a chat can hand tasks to another AI on any provider you have set up. Each task shows as a card in the chat with its provider, status and result, opens as its own read-only thread in the Chat sidebar and can be cancelled while it runs. When the tasks finish, Edzet continues the chat with their results. Turn sub-agents off per chat from the composer.
- Chats saved by earlier versions are imported the first time a folder's chat opens. The old copies are left in place.
- Benchmark: a built-in Dhivehi benchmark for the AI models you have set up, with FENVARU (Dhivehi language tasks), Dhivehi OCR and a Writing Arena, plus a leaderboard and a view of each answer.
- Plugins and Benchmark now open inside the main content area, beside the Files and Chat sidebars.
- Plugins can register up to 1024 MCP tools, and one invalid tool no longer drops a plugin's valid tools when they sync.

**Upgrading:** this build upgrades the workspace database from schema 11 to schema 13 (schema 12: chat threads, messages, sessions and sub-agent tasks; schema 13: document layout, migration `012_document_layout.sql`). Older builds cannot open the database afterwards, so back up the Edzet app data folder first if you may need to go back.

## 0.2.0

- Plugins 3.0 platform rebuild:
  - Security: a Core Capability Gate, Safe Mode and a startup crash guard. The sandbox runtime is retired (`isolation: "sandbox"` is ignored with a warning).
  - Network and credentials: an `api.net` HTTP, SSE and WebSocket proxy with SSRF protection and rate limits, `api.secrets` in the OS Keychain, and PKCE OAuth with an `edzet://` callback.
  - Data and background work: `os.Root`-confined `api.data` with quotas and streaming I/O, a live vault index with change events, tracked `api.jobs` and a headless WASM runner for MCP.
  - Interface: dynamic workspace tabs and settings tabs, a richer interactive editor surface, Slides and Sheets parity, and one export pipeline.
- Plugins can add AI providers (`ai:provider` permission, `api.ai.registerProvider`). OpenRouter is now a bundled plugin, enabled by default; a saved OpenRouter key moves to your system's secure storage and its settings are in the plugin's own page.
- New bundled Read Aloud plugin, off by default: reads English text with Kokoro-82M v1.0 running locally in WebAssembly, without starting any processes. The model and voices are downloaded on demand.
- One full-height right sidebar with a far-right icon rail for Chat, Outline and plugin panels.
- There is no schema change.

## 0.1.8

- Internal and native LLM tool calls (web search, page fetch, commands, file operations, subagents, external MCP tools) now appear live and in saved chat history across Codex, Claude Code, Antigravity, and OpenRouter.
- Consecutive bursts of multiple tool calls now collapse into a single expandable row by default in chat.
- Every chat turn now includes the active folder name, working directory, project ID, and workspace rules; MCP create tools default to the open folder and reject folders outside the sidebar; `edzet_search_tools` falls back to partial matches and the full tool directory.
- Hybrid MCP mode now exposes core everyday tools directly alongside `edzet_search_tools` and `edzet_call_tool`, and Chat Skills now default to Manual mode (injecting only checked skills directly and hiding skill-read tools) with an opt-in Auto mode.
- Rebuilt the Plugins 2.0 runtime foundation (capability gate, outbound network proxy, secrets, OAuth, trust review, confined plugin storage, live vault index/events, headless WASM runner, tracked jobs, and MCP parity) and tightened bundled default skills for conciseness.

## 0.1.7

- Removed the Home page and button. The workspace opens directly into Docs, Slides or Sheets, with the mode tabs at the left edge and the sidebar toggle inside the Files header (`Cmd/Ctrl+\`).
- Simplified the top bar: no folder name, the active file name centred across Docs, Slides and Sheets, and a square AI working indicator.
- Added `doc` / `ppt` / `sheet` badges to the Files sidebar and fixed creating each type from the `+` menu.
- Writing Styles is now the bundled `writing-styles` Agent Skill; the Styles dialog, service and MCP tools are gone. There is no schema change, and saved style profiles and `style_id` frontmatter stay intact. Custom instructions from older profiles are no longer added to AI prompts; recreate them as Agent Skills.
- Made the inline action slip compact, and it now closes after you accept a draft or when there are no changes.
- The model picker matches the chat sidebar and adds provider, Picks, Dhivehi and Pinned filter chips.
- Better default line height, letter spacing and Thaana/RTL-safe spacing in presentations, documents and spreadsheets.

## 0.1.6

**Upgrading:** this build upgrades the workspace database to schema 11. Older builds cannot open the database afterwards, so back up the Edzet app data folder first if you may need to go back.

- Expanded Plugins 2.0 platform: extensible plugin-defined document kinds, custom document views, command palette, plugin modals, sidebar badges/context menus/importers, chat slash commands/`@context`/message actions, permissions, sandbox, and authoring SDK.
- Migrated `html-design` to the generic plugin document view system.
- Upgraded GitHub Actions workflows to Node 24 action releases.
- Responsive layout on compact laptop screens such as the MacBook Neo: Chat overlays or clamps its width around docked panels, and the masthead, split views, editor, presentations, spreadsheets and Plugins Studio adapt to the space they have (Refs #75).
- The UI updates in real time after AI and MCP changes, official provider logos are restored, and CI publishes releases only for `v*` tags.

## 0.1.1

**Upgrading:** this build upgrades the workspace database to schema 10. Older builds cannot open the database afterwards, so back up the Edzet app data folder first if you may need to go back.

- Presentations: a slide workspace with layouts, themes, speaker notes, a slide show, print and PDF, PowerPoint export and MCP tools. Printed slides use your chosen writing fonts.
- Spreadsheets: workbooks with sheets (left-to-right or right-to-left), formulas, number formats, conditional formatting, data validation, charts, CSV, TSV and XLSX import and export, print and MCP tools.
- Codex, Claude Code and Antigravity now run unrestricted: shell commands, file writes, network and your own MCP servers, plugins and skills, without approval prompts. Antigravity uses your own CLI profile, so earlier Antigravity chats may need a new chat.
- Codex chat can generate images, which are saved into the vault.
- Chat edits the open presentation or spreadsheet in place, locks it with an AI working · Stop control, glows the slide, sheet tab and canvas it touches, jumps to the slide or sheet it writes, and opens a deck, workbook or document it creates (or offers it when you have unsaved edits).
- Edzet can update itself from its official GitHub releases: Settings > Updates, a quiet check at start (can be turned off), verified downloads and rollback. Automated multi-platform releases publish macOS, Linux and Windows installers with `SHA256SUMS.txt`.
- Fixed Windows CI test compatibility (line endings, path separators, SQLite cleanup, and POSIX permission/script guards).

## 0.1.0

First numbered release. Edzet is alpha: expect bugs and breaking changes, and keep backups of your writing.

**Upgrading:** this build upgrades the workspace database to schema 9. Older builds cannot open the database afterwards, so back up the Edzet app data folder first if you may need to go back.

- A local desktop Markdown writing studio for any language, with first-class Dhivehi/Thaana support.
- Vault folders of `.edzet` documents with search, templates, style profiles, revisions, media and PDF, DOCX, Markdown and HTML export.
- AI chat and inline actions through Codex, Claude Code, Antigravity or OpenRouter.
- Plugins, Agent Skills and an MCP server.
- One version number, shown in Settings and by `edzet version`.
