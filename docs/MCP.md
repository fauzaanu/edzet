# Connect Edzet via MCP

Edzet uses Model Context Protocol (MCP) in two modes:

- **Chat inside Edzet:** Pick a signed-in local CLI (Codex, Claude Code, Antigravity) in **Chat**. Edzet auto-configures a run-scoped, authenticated loopback HTTP MCP connection obeying run permissions and read-only mode (the CLI may still send content to its AI provider). No manual MCP setup needed.
- **Chat in an external client:** Connect an external harness over `stdio` so it keeps its own model, thread, and login while calling Edzet tools for Docs, Slides, and Sheets.

## Packaged executable paths

Replace `<edzet>` below with your installed binary:
- **macOS:** `/Applications/Edzet.app/Contents/MacOS/Edzet`
- **Linux:** `edzet` (or `/usr/bin/edzet`)
- **Windows:** `C:\Program Files\Edzet\Edzet.exe`

## In-app setup and connection check

Click **MCP** (top bar, next to **Chat**) → **Connect via MCP** to run **Check connection** (tests startup, handshake, tool discovery, active folder) and copy a **Setup prompt** or **Manual** config.

Default mode is **Search Mode** (core tools + `edzet_search_tools` / `edzet_call_tool`); pass `--full` to list every tool upfront:

```sh
"<edzet>" mcp check [--json] [--full]
"<edzet>" mcp --full
```

## Client setup

Standard `mcpServers` stdio JSON (use `["mcp", "--full"]` for full-catalog mode):

```json
{"mcpServers":{"edzet":{"command":"/Applications/Edzet.app/Contents/MacOS/Edzet","args":["mcp"]}}}
```

| Client | CLI or config location | Notes |
| --- | --- | --- |
| **Codex** | `codex mcp add edzet -- "<edzet>" mcp` (`codex mcp list`) | Or `~/.codex/config.toml`: `[mcp_servers.edzet]` (`command`, `args = ["mcp"]`). |
| **Claude Code** | `claude mcp add --scope user edzet -- "<edzet>" mcp` (`claude mcp list`) | Or standard JSON in `.mcp.json`. |
| **Antigravity (`agy`)** | Standard JSON in `mcp_config.json` | — |
| **T3 Code** | **Settings → MCP Servers** (`stdio`, command `<edzet>`, args `["mcp"]`) | Or paste standard JSON. |
| **OpenCode** | `opencode.json`: `{"mcp":{"edzet":{"type":"local","command":["<edzet>","mcp"]}}}` | Uses `"mcp"` + `"type":"local"`. |
| **Pi** | Standard JSON in `~/.pi/agent/mcp.json` | Or `mcporter config add edzet --command "<edzet>" --args "mcp"`. |
| **Generic stdio** | Standard JSON above | Substitute `<edzet>` per OS. |

## Folder discovery and targeting

Call `edzet_get_mcp_context` (or `edzet_list_open_folders`) first to read `mode` (`"desktop"` | `"headless"`), `activeFolder` (`projectId`, `name`, `path`), `openFolders`, `targetingRules`, and `boundaries`:

- **Omit `projectId`** to track `activeFolder` (follows desktop folder switches).
- **Pass `projectId`** from `openFolders` to pin calls to that folder across desktop switches.
- **Invalid/stale `projectId`** fails validation and never silently redirects.

## Desktop open vs. desktop closed

- **`desktop` mode:** Proxies to the running app; edits refresh live in UI with unsaved-edit conflict protection.
- **`headless` mode:** Acquires the single-owner workspace lease directly and serves document, folder, presentation, spreadsheet, export, template, skill, and headless WASM plugin tools with no GUI.
- **Reconnect recovery:** On desktop restart, stdio proxy reconnects automatically (1 auto-retry for read-only calls; mutating calls ask to confirm active folder and retry). If desktop exits, returns an actionable error to continue headlessly or reopen desktop.

## Availability boundaries

- **No hidden AI runs:** External MCP never starts chat turns, creates threads, or invokes Edzet AI harnesses.
- **Plugin gating:** Disabled plugin tools are unavailable everywhere. Webview-only plugin tools and all 17 `edzet_browser_*` tools require Edzet desktop (unavailable in headless mode).
- **Browser engines & confinement:** `edzet_browser_*` requires the bundled `browser` plugin. macOS supports on-demand **Chromium** (CEF via **Settings → Browser**) and ready **WebKit** (`WKWebView`) per tab; Windows uses **WebView2**; Linux uses on-demand **Chromium**. MCP never auto-downloads an engine. `file://`, internal browser schemes, and Edzet's loopback MCP origin are blocked on all engines.
- **Scheduled follow-ups:** Writable in-app parent chats can call `edzet_schedule_task` and discover `edzet_get_scheduled_task` / `edzet_cancel_scheduled_task` (pinned to target thread); external clients, inline runs, and sub-agents cannot schedule.
- **Run-scoped in-app tools:** `edzet_read_attachment`, `edzet_orchestrator_capabilities`, `edzet_delegate_task` (batch `images`, `style`, `skills`, `illustration` SVG fallback), `edzet_task_status`, and `edzet_task_cancel` are in-app only.

## Browser tools

All 17 tools appear directly in desktop Search Mode while `browser` is enabled (category `browser`). Page calls focus the target tab (`edzet_browser_status`/`edzet_browser_engines` keep view; `edzet_browser_open` accepts `background: true`).

- `edzet_browser_status` lists saved Browser files, live tabs (with `engine`), and available engines. Start a research stream with `edzet_browser_open {"newFileTitle":"Primary sources","url":"https://example.org"}` (optional `"engine":"chromium"|"webkit"`), then reuse `documentId` and `id` (`tabId`). Agents must pass a topic-specific `newFileTitle` or reuse a named `documentId` (children may omit after first open; main chats may reuse selected/latest named file; unnamed manual files stay untouched).
- Research/review agents with interactive permission may open, navigate, act, wait, switch engines on their tabs, create Browser files, and save Trails; inline runs and read-only grants stay read-only.
- **Read-only (5):** `edzet_browser_status`, `edzet_browser_engines`, `edzet_browser_diagnostics`, `edzet_browser_list_annotations`, `edzet_browser_snapshot` (works under human control).
- **Interactive/mutating (11; rejected with `human_control` or `ai_disabled`):** `edzet_browser_open`, `edzet_browser_navigate`, `edzet_browser_act`, `edzet_browser_wait_for`, `edzet_browser_evaluate`, `edzet_browser_resize`, `edzet_browser_set_appearance`, `edzet_browser_dialog`, `edzet_browser_close`, `edzet_browser_download`, `edzet_browser_switch_engine`.
- **Workspace edits (1; writable runs only):** `edzet_browser_add_annotation`.

### Multi-engine capabilities & switching policy

On macOS, `chromium` (CEF) and `webkit` (`WKWebView`, isolated via dedicated `WKWebsiteDataStore`) coexist in one Browser file. Inspect capabilities via `edzet_browser_engines` and corroborated codec/compat failures via `edzet_browser_diagnostics`.

| Capability | `chromium` (macOS/Linux CEF) | `webkit` (macOS `WKWebView`) | `webview2` (Windows) |
| --- | --- | --- | --- |
| Snapshots / actions | `full` (CDP AXTree & trusted input) | `dom_js` (isolated DOM/ARIA) | `full` (COM CDP) |
| Frames / Annotations | `all_frames` / `full` | `same_origin` / `full` | `all_frames` / `full` |
| Ad filtering | `network_and_cosmetic` (`blockedCount: true`) | `content_rules_and_cosmetic` (`blockedCount: false`) | `network_and_cosmetic` (`blockedCount: true`) |
| Media codecs | `open_codecs` (VP8/VP9/AV1/Opus) | `system_codecs` (H.264/HEVC/AAC/HLS/AV1) | `system_codecs` |
| Screenshots / DevTools | `full` / `full` | `viewport` / `diagnostics_only` | `full` / `full` |

Agent switches (`edzet_browser_switch_engine` / non-default `open.engine`) respect **Settings → Browser → Agent engine switching** and remembered per-site preferences (which always win):
- **`automatic` (default):** One clean-tab switch per host (anti-loop + dirty-form guards) + dismissible compatibility suggestions.
- **`ask`:** Focuses tab with approval banner (**Allow once**, **Always for site**, **Keep `<current>`**).
- **`manual`:** Refuses AI switches and hides suggestions.

Sub-agents may switch only tabs they opened. Switches keep `tabId`, Trail mapping, and annotations, reload via `GET` (never `POST`), and invalidate prior refs/epochs.

## Design tools

Use `edzet_list_designs`, `edzet_create_design` and `edzet_get_design` for [single-artboard graphics](DOCUMENTS.md#single-artboard-designs). Pass `documentId` and the latest `version` to `edzet_edit_design` or `edzet_resize_design`. An edit accepts an atomic `operations` array and an optional `contextDocs` list of guide IDs. A `layerId` focuses that layer in the desktop app. Set `background: true` for work that should leave the current view alone.

Design, masking, Canvas creation and editing, media listing and inspection, and font listing are available directly in Search Mode, subject to the run’s permissions. Use `edzet_design_catalog` for field examples, icons and presets. Inspect vault images with `edzet_inspect_media`. For image layers, `edzet_mask_layer` supports subject isolation on all platforms and person or object selection with Apple Vision. Use `edzet_detect_mask_targets` to identify objects and `edzet_refine_mask_edge` to adjust the saved matte.

For desktop image editing, call `edzet_design_edit_image_layer` with `documentId`, `layerId`, `version` and `prompt`. Omit `harness` and `model` for automatic selection. Splitting always uses Google: Nano Banana 3 via OpenRouter. Optional fields include `aspectRatio`, `imageSize`, `editMode`, `includeArtboardContext`, `useMask` and `outputMode` (`new_layer`, `replace` or `cutouts`). Set `editMode` to `decompose` with `planes` such as `["Clean Background","Subject"]`, an optional `groupName` and `hideSource` (default true). The tool inserts the native group in a single edit. The nested `imageOptions` object accepts provider controls including `seed`, `quality` and `background`. The top-level `background` flag controls the workspace follow behavior.

Run `edzet_lint_design` and inspect the PNG returned by `edzet_preview_design` with `showSafeZones: true`. Use `edzet_export_design` with `format` set to `png`, `jpeg`, `webp` or `pdf` and `scale` of 1, 2 or 3. The desktop renders these through its own WebView. Standalone MCP and WebViews without a WebP encoder for WebP exports use local headless Chromium. Previews have a 1200 px longest-side limit and include the original artboard dimensions and version. Exported PDFs contain a single rasterized artboard.

## Presentation tools

- **Core (Search Mode direct):** `edzet_create_presentation`, `edzet_get_presentation`, `edzet_set_slide`, `edzet_add_slide`, `edzet_update_presentation_theme`, `edzet_list_deck_designs`, `edzet_check_presentation`.
- **Searchable (`edzet_search_tools` / `--full`):** `edzet_list_presentations`, `edzet_get_slide`, `edzet_delete_slide`, `edzet_reorder_slides`, `edzet_set_slide_notes`, `edzet_set_presentation_sections`, `edzet_save_deck_design`, `edzet_render_slide`, `edzet_export_presentation`.

## Adjust the desktop interface

Search `appearance` or `screenshot` via `edzet_search_tools` (direct in `--full`) while desktop is open:

1. `edzet_get_appearance` (`{"query":"document width"}`, `offset`/`limit`): returns live control IDs, current/default values, bounds, units.
2. `edzet_update_appearance` (`{"values":{"document-width":920,"document-gutter":18,"files-width":280}}`): validates ≤ 100 values together, opens Appearance (`"background":true` on read/update/reset keeps current view).
3. `edzet_screenshot_ui` (`{}` or `{"workspace":true}` to close Appearance): returns PNG of Edzet UI (excludes credentials, embedded browser pages, other apps).
4. `edzet_reset_appearance` (`{"keys":[...]}` or `{"all":true}` for full reset incl. theme/fonts).

Settings apply device-wide across folders; reading width and spacing never affect page setup or export dimensions.
