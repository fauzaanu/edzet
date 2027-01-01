# Connect Edzet via MCP

Edzet supports MCP in two modes:
- **Chat inside Edzet:** Pick a signed-in CLI (Codex, Claude Code, Antigravity) in Chat; Edzet auto-attaches a run-scoped, authenticated loopback HTTP MCP server honoring run permissions and read-only mode.
- **External client (`stdio`):** Connect an external harness over `stdio` to call Edzet tools for Docs, Slides, and Sheets.

## Packaged executable paths & connection check

Replace `<edzet>`: macOS `/Applications/Edzet.app/Contents/MacOS/Edzet`, Linux `edzet` (`/usr/bin/edzet`), Windows `C:\Program Files\Edzet\Edzet.exe`.

In-app: **MCP** (top bar) → **Connect via MCP** runs **Check connection** and copies a Setup prompt or Manual config. Default mode is **Search Mode** (core tools + `edzet_search_tools` / `edzet_call_tool`); pass `--full` for the flat catalog:

```sh
"<edzet>" mcp check [--json] [--full]
"<edzet>" mcp --full
```

Standard stdio JSON (`["mcp", "--full"]` for full catalog):

```json
{"mcpServers":{"edzet":{"command":"/Applications/Edzet.app/Contents/MacOS/Edzet","args":["mcp"]}}}
```

| Client | CLI or config location | Notes |
| --- | --- | --- |
| **Codex** | `codex mcp add edzet -- "<edzet>" mcp` (`codex mcp list`) | Or `~/.codex/config.toml`: `[mcp_servers.edzet]`. |
| **Claude Code** | `claude mcp add --scope user edzet -- "<edzet>" mcp` | Or `.mcp.json`. |
| **Antigravity (`agy`)** | Standard JSON in `mcp_config.json` | — |
| **T3 Code** | **Settings → MCP Servers** (`stdio`, `<edzet>`, `["mcp"]`) | Or paste JSON. |
| **OpenCode** | `opencode.json`: `{"mcp":{"edzet":{"type":"local","command":["<edzet>","mcp"]}}}` | Uses `"mcp"` + `"type":"local"`. |
| **Pi** | `~/.pi/agent/mcp.json` | Or `mcporter config add edzet --command "<edzet>" --args "mcp"`. |
| **Generic stdio** | Standard JSON above | Substitute `<edzet>` per OS. |

## Folder targeting, desktop vs. headless, and boundaries

Call `edzet_get_mcp_context` (or `edzet_list_open_folders`) first for `mode` (`"desktop"` | `"headless"`), `activeFolder`, `openFolders`, `targetingRules`, and `boundaries`. Omit `projectId` to track `activeFolder`; pass `projectId` to pin calls across desktop folder switches; invalid/stale `projectId` fails validation (never silently redirects).

- **`desktop` mode:** Proxies to running app with live UI refresh and unsaved-edit conflict protection. Reconnects automatically on desktop restart (1 auto-retry for read-only; mutating calls ask to confirm active folder). If desktop exits, returns an actionable error to continue headlessly or reopen desktop.
- **`headless` mode:** Acquires the single-owner workspace lease directly and serves docs, folders, presentations, spreadsheets, exports, templates, skills, and headless WASM/Go plugin tools with no GUI.
- **No hidden AI runs:** External MCP never starts chat turns, creates threads, or invokes Edzet AI harnesses.
- **Plugin & run gating:** Disabled plugin tools are unavailable everywhere. Webview-only plugin tools and all 17 `edzet_browser_*` tools require desktop. `edzet_schedule_task` / `edzet_{get,cancel}_scheduled_task` are writable in-app parent chats only. `edzet_read_attachment`, `edzet_orchestrator_capabilities`, `edzet_delegate_task`, `edzet_task_status`, and `edzet_task_cancel` are in-app only.
- **Browser confinement:** Requires bundled `browser` plugin; macOS supports on-demand Chromium (CEF via **Settings → Browser**) + ready WebKit (`WKWebView`) per tab, Windows uses WebView2, Linux uses on-demand Chromium; MCP never auto-downloads an engine; `file://`, internal schemes, and Edzet's loopback MCP origin are blocked on all engines.

## Browser tools (17)

Direct in desktop Search Mode while `browser` is enabled (category `browser`). Page calls focus target tab (`edzet_browser_status`/`edzet_browser_engines` keep view; `edzet_browser_open` accepts `background: true`).

- Start research streams with `edzet_browser_open {"newFileTitle":"Primary sources","url":"https://example.org"}` (optional `"engine":"chromium"|"webkit"`), then reuse `documentId` and `id` (`tabId`). Pass a topic-specific `newFileTitle` or reuse a named `documentId` (unnamed manual files stay untouched).
- Research/review agents with interactive permission may open, navigate, act, wait, switch engines on their tabs, create Browser files, and save Trails; inline/read-only runs stay read-only.
- **Read-only (5):** `edzet_browser_status`, `edzet_browser_engines`, `edzet_browser_diagnostics`, `edzet_browser_list_annotations`, `edzet_browser_snapshot` (works under human control).
- **Interactive/mutating (11; rejected with `human_control` or `ai_disabled`):** `edzet_browser_open`, `edzet_browser_navigate`, `edzet_browser_act`, `edzet_browser_wait_for`, `edzet_browser_evaluate`, `edzet_browser_resize`, `edzet_browser_set_appearance`, `edzet_browser_dialog`, `edzet_browser_close`, `edzet_browser_download`, `edzet_browser_switch_engine`.
- **Workspace edits (1; writable runs only):** `edzet_browser_add_annotation`.
- **Downloads:** All browser downloads (including `blob:` and `data:` exports from allowed origins) always save into the tab's project or active folder `.edzet-assets/` directory. `edzet_browser_act` (`click`/`press`) and `edzet_browser_evaluate` return triggered `downloads` (`filename`, `vaultPath`, `fullPath`, `mimeType`, `sizeBytes`, `state`, `error`), and `edzet_browser_status` surfaces `recentDownloads`.

### Multi-engine capabilities & switching policy

| Capability | `chromium` (macOS/Linux CEF) | `webkit` (macOS `WKWebView`) | `webview2` (Windows) |
| --- | --- | --- | --- |
| Snapshots / actions | `full` (CDP AXTree & trusted input) | `dom_js` (isolated DOM/ARIA) | `full` (COM CDP) |
| Frames / Annotations | `all_frames` / `full` | `same_origin` / `full` | `all_frames` / `full` |
| Media codecs | `open_codecs` (VP8/VP9/AV1/Opus) | `system_codecs` (H.264/HEVC/AAC/HLS/AV1) | `system_codecs` |
| Screenshots / DevTools | `full` / `full` | `viewport` / `diagnostics_only` | `full` / `full` |

On macOS, `chromium` and `webkit` (isolated `WKWebsiteDataStore`) coexist in one Browser file. Switches respect **Settings → Browser → Agent engine switching** and remembered per-site prefs (which always win):
- **`automatic` (default):** One clean-tab switch per host (anti-loop + dirty-form guards) + dismissible compat suggestions.
- **`ask`:** Focuses tab with approval banner (Allow once / Always for site / Keep `<current>`).
- **`manual`:** Refuses AI switches and hides suggestions.

Sub-agents may switch only tabs they opened. Switches keep `tabId`, Trail, and annotations, reload via `GET` (never `POST`), and invalidate prior refs/epochs.

## Design tools

Direct in Search Mode (subject to run permissions) alongside masking, Canvas, media (`edzet_inspect_media`), and fonts. Use `edzet_list_designs`, `edzet_create_design`, `edzet_get_design`, `edzet_edit_design` (atomic `operations`, optional `contextDocs`, `layerId` focus, `background: true`), `edzet_resize_design`, and `edzet_design_catalog` for [single-artboard graphics](DOCUMENTS.md#single-artboard-designs) (pass latest `version`).

- **Masking:** `edzet_mask_layer` (cross-platform subject isolation; person/object via Apple Vision), `edzet_detect_mask_targets`, `edzet_refine_mask_edge`.
- **Desktop image editing:** `edzet_design_edit_image_layer` (`documentId`, `layerId`, `version`, `prompt`; omit `harness`/`model` for auto; splitting always uses Google: Nano Banana 3 via OpenRouter; supports `aspectRatio`, `imageSize`, `editMode` incl. `decompose` with `planes`/`groupName`/`hideSource`, `includeArtboardContext`, `useMask`, `outputMode`: `new_layer`|`replace`|`cutouts`, nested `imageOptions`, top-level `background`).
- **QA & export:** `edzet_lint_design`, `edzet_preview_design` (`showSafeZones: true`, <= 1200 px longest side + original dims/version), `edzet_export_design` (`png`|`jpeg`|`webp`|`pdf`, `scale` 1–3; desktop renders via WebView, standalone/no-WebP falls back to headless Chromium; PDF = single rasterized artboard).

## Presentation tools

- **Direct (Search Mode):** `edzet_create_presentation`, `edzet_get_presentation`, `edzet_set_slide`, `edzet_add_slide`, `edzet_update_presentation_theme`, `edzet_list_deck_designs`, `edzet_check_presentation`.
- **Searchable (`edzet_search_tools` / `--full`):** `edzet_list_presentations`, `edzet_get_slide`, `edzet_delete_slide`, `edzet_reorder_slides`, `edzet_set_slide_notes`, `edzet_set_presentation_sections`, `edzet_save_deck_design`, `edzet_render_slide`, `edzet_export_presentation`.

## Screen Recorder tools (10)

Gated behind the opt-in `recorder` plugin (macOS 15+):
- **Capture:** `edzet_recorder_status`, `edzet_recorder_start` (`title`, `fps`, `desktopAudio`, `desktopAudioScope`, `microphone`, `hideFloatingHud`), `edzet_recorder_stop`, `edzet_recorder_list_takes`, `edzet_recorder_get_markers`.
- **Analyze & edit:** `edzet_recorder_analyze` (`takeId`, `staticMinMs`, optional `preset` -> static spans, detected categories, recommended defaults), `edzet_recorder_set_cuts` (all 7 `autoTrimPreset` values: `demo`, `punchy`, `balanced`, `tutorial`, `tight`, `gentle`, `raw`; granular `autoTrimOptions`; `canvas` including frameless `aspectRatio: "source"` with `padding: 0`, `cornerRadius: 0`, `shadow: "none"`, `excludeHud`, and `endCard`).
- **Export & snapshots:** `edzet_recorder_export` (`exportProfile`, `format`, `codec`, `fps`, `resolution` incl. `"source"`, `crf`, `endCard`, `includeAudio`, `wait`), `edzet_recorder_export_status` (`jobId`), `edzet_recorder_extract_frame` (`takeId` or confined `sourcePath`, `atMs` integer or `"end"` -> lossless `.png`). All output paths are strictly confined to the recorder or active vault `exports/` directory.

## Desktop appearance & UI screenshots

Search `appearance` / `screenshot` while desktop is open:
1. `edzet_get_appearance` (`query`, `offset`/`limit`): live control IDs, current/default values, bounds, units.
2. `edzet_update_appearance` (`values`, <= 100/call; `"background":true` keeps view).
3. `edzet_screenshot_ui` (`{}` or `{"workspace":true}` to close Appearance): PNG of Edzet UI (excludes credentials, browser pages, other apps).
4. `edzet_reset_appearance` (`keys` or `{"all":true}`).

Applies device-wide across folders; never alters page setup or export dimensions.
