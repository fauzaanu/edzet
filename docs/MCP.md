# Connect Edzet via MCP

Edzet uses the Model Context Protocol (MCP) in two workflows. Choose where you want to chat.

## Chat inside Edzet

Open **Chat** and select an installed CLI you’ve signed in to, such as Codex, Claude Code or Antigravity. Ask it to edit the open document and follow the tool activity in Edzet.

Edzet starts the CLI and gives it an authenticated HTTP connection to Edzet’s MCP tools on the same computer (loopback). Access is scoped to the run and respects its tool permissions and read-only settings. The loopback connection is local. The CLI may still send content to its AI provider.

Edzet configures this connection automatically. The **MCP** toolbar setup and the client instructions below are only for external chat.

## Chat in an external client

Use Edzet from an external AI harness without opening Edzet's built-in chat. Your harness keeps its own conversation, model, and login while calling Edzet's MCP tools over `stdio` to read, create, edit, organize, and export documents, presentations, and spreadsheets.

## Packaged executable paths

Replace `<edzet>` in the snippets below with the installed Edzet binary for your platform:

- **macOS:** `/Applications/Edzet.app/Contents/MacOS/Edzet`
- **Linux:** `edzet` (or `/usr/bin/edzet` / the path where you installed the binary)
- **Windows:** `C:\Program Files\Edzet\Edzet.exe`

## In-app setup and connection check

1. In Edzet desktop, click **MCP** in the top bar (next to **Chat**) to open **Connect via MCP**.
2. Click **Check connection** to verify that the packaged executable starts, connects over MCP, discovers tools, and sees your active folder.
3. Select your client and copy the tailored **Setup prompt** (default) to let your AI harness configure Edzet automatically, or switch to **Manual** for raw CLI, JSON, and TOML snippets.

You can also run the same check from a terminal:

```sh
"/Applications/Edzet.app/Contents/MacOS/Edzet" mcp check
"/Applications/Edzet.app/Contents/MacOS/Edzet" mcp check --json
```

Pass `--full` to expose every tool directly instead of the default Search Mode (`edzet_search_tools` + `edzet_call_tool` alongside core tools):

```sh
"/Applications/Edzet.app/Contents/MacOS/Edzet" mcp --full
"/Applications/Edzet.app/Contents/MacOS/Edzet" mcp check --full
```

## Client setup

### Codex

Add via CLI:

```sh
codex mcp add edzet -- "/Applications/Edzet.app/Contents/MacOS/Edzet" mcp
```

Or add to `~/.codex/config.toml`:

```toml
[mcp_servers.edzet]
command = "/Applications/Edzet.app/Contents/MacOS/Edzet"
args = ["mcp"]
```

Verify with `codex mcp list`.

### Claude Code

Add via CLI:

```sh
claude mcp add --scope user edzet -- "/Applications/Edzet.app/Contents/MacOS/Edzet" mcp
```

Or add to `.mcp.json`:

```json
{
  "mcpServers": {
    "edzet": {
      "command": "/Applications/Edzet.app/Contents/MacOS/Edzet",
      "args": ["mcp"]
    }
  }
}
```

Verify with `claude mcp list`.

### Antigravity (`agy`)

Add to your Antigravity `mcp_config.json`:

```json
{
  "mcpServers": {
    "edzet": {
      "command": "/Applications/Edzet.app/Contents/MacOS/Edzet",
      "args": ["mcp"]
    }
  }
}
```

### T3 Code

In **Settings → MCP Servers**, add a `stdio` server named `edzet`:

- **Command:** `/Applications/Edzet.app/Contents/MacOS/Edzet`
- **Args:** `["mcp"]`

Or paste as JSON:

```json
{
  "mcpServers": {
    "edzet": {
      "command": "/Applications/Edzet.app/Contents/MacOS/Edzet",
      "args": ["mcp"]
    }
  }
}
```

### OpenCode

Add to `opencode.json`:

```json
{
  "mcp": {
    "edzet": {
      "type": "local",
      "command": ["/Applications/Edzet.app/Contents/MacOS/Edzet", "mcp"]
    }
  }
}
```

### Pi

Add to `~/.pi/agent/mcp.json`:

```json
{
  "mcpServers": {
    "edzet": {
      "command": "/Applications/Edzet.app/Contents/MacOS/Edzet",
      "args": ["mcp"]
    }
  }
}
```

Or register with `mcporter`:

```sh
mcporter config add edzet --command "/Applications/Edzet.app/Contents/MacOS/Edzet" --args "mcp"
```

### Generic stdio MCP client

Use the standard `mcpServers` stdio configuration:

```json
{
  "mcpServers": {
    "edzet": {
      "command": "/Applications/Edzet.app/Contents/MacOS/Edzet",
      "args": ["mcp"]
    }
  }
}
```

Add `"--full"` to `args` (`["mcp", "--full"]`) if your client works better with the full tool catalog listed upfront.

## Folder discovery and targeting

Call `edzet_get_mcp_context` (or `edzet_list_open_folders`) at the start of a session to see:

- `mode`: `"desktop"` (proxied to the running desktop app) or `"headless"` (standalone workspace owner)
- `activeFolder`: the currently open folder (`projectId`, `name`, `path`)
- `openFolders`: all folders registered in the Edzet sidebar, each with its `projectId`
- `targetingRules` and `boundaries`

Targeting rules:

- **Omit `projectId`** to target `activeFolder`. If you switch folders in Edzet desktop, subsequent calls without `projectId` follow the new active folder.
- **Pass `projectId`** from `openFolders` to pin calls to that specific sidebar folder even if you switch folders in Edzet desktop.
- **Stale or invalid targets are rejected.** Missing, removed, or unregistered `projectId` values return a validation error and are never silently redirected to another folder.

## Desktop open vs. desktop closed

- **Desktop open (`desktop` mode):** `edzet mcp` proxies to the running Edzet desktop app. Edits refresh live in the UI and respect pending unsaved-edit conflict protection.
- **Desktop closed (`headless` mode):** `edzet mcp` acquires the single-owner workspace lease directly and serves core document, folder, presentation, spreadsheet, export, template, skill, and headless WASM plugin tools without launching a GUI window.
- **Reconnect and restart recovery:** If Edzet desktop restarts while an MCP session is open, the stdio proxy reconnects automatically to the new desktop owner (retrying read-only calls once, and asking you to confirm the active folder and retry for mutating calls). If Edzet desktop exits, the proxy returns a clear error explaining how to continue headlessly or reopen desktop and retry.

## Availability boundaries

- **No hidden AI runs:** External MCP calls never start an Edzet chat turn, never create a chat thread, and never invoke Edzet's built-in AI harnesses.
- **Disabled plugins:** Tools from disabled plugins remain unavailable in both desktop and headless modes.
- **Desktop-only plugin tools:** Webview-only plugin tools and the 14 embedded browser tools (`edzet_browser_*`) require Edzet desktop to be running and are unavailable in headless mode.
- **Browser engine & confinement:** The `edzet_browser_*` tools are gated on the bundled `browser` plugin and require the user to install the on-demand Chromium engine from **Settings → Browser** (MCP calls never trigger a silent download). Navigation to `file://`, internal browser schemes, and Edzet's own loopback MCP origin is unconditionally blocked.
- **Scheduled follow-ups** — A writable in-app parent chat can call `edzet_schedule_task` directly and discover `edzet_get_scheduled_task` and `edzet_cancel_scheduled_task`. The grant fixes the target thread. External clients, inline runs and sub-agents cannot schedule.
- **Run-scoped in-app chat tools:** `edzet_read_attachment`, `edzet_orchestrator_capabilities`, `edzet_delegate_task` (supports batch `images`, `style`, `skills`, and `illustration` SVG fallback), `edzet_task_status`, and `edzet_task_cancel` belong to in-app Edzet chat turns and are unavailable in external MCP sessions.

## Browser tools

All 14 browser tools are listed directly in desktop Search Mode while the bundled `browser` plugin is enabled, subject to the run’s permissions. They remain discoverable under the `browser` category. The browser follows the tab targeted by each page operation, including snapshots and evaluations. Set `background: true` on `edzet_browser_open` to leave the current page selected until a tool targets the new tab.

Use `edzet_browser_status` to find saved Browser files and live tabs in the open project. Each file can hold multiple tabs and saves a separate Trail. Start a parallel research stream with `edzet_browser_open {"newFileTitle":"Primary sources","url":"https://example.org"}`. Pass the returned `documentId` to open related tabs and the returned `id` as `tabId` for page operations. Agents must provide a topic-specific `newFileTitle` for new files or reuse a named `documentId`. A child can omit the target after its first open. Main chats can reuse the selected or latest named file. Unnamed manual files remain untouched.

Research and review agents keep document read access. With interactive browser permission they can also open, navigate, act and wait for pages. These calls may create Browser files and save Trails. Inline requests and explicit browser read-only grants remain limited to reads.

- **Read-only (also allowed in read-only AI runs):** `edzet_browser_status`, `edzet_browser_list_annotations`, `edzet_browser_snapshot` (snapshots remain allowed even while a human holds control of the tab).
- **Interactive / mutating (subject to the browser and role permissions above, rejected with `human_control` while a human owns the tab or `ai_disabled` when AI browser access is turned off):** `edzet_browser_open`, `edzet_browser_navigate`, `edzet_browser_act`, `edzet_browser_wait_for`, `edzet_browser_evaluate`, `edzet_browser_resize`, `edzet_browser_set_appearance`, `edzet_browser_dialog`, `edzet_browser_close`, `edzet_browser_download`.
- **Workspace edits** (writable runs only) use `edzet_browser_add_annotation`.

## Presentation tools

- **Core (listed directly in Search Mode):** `edzet_create_presentation`, `edzet_get_presentation`, `edzet_set_slide`, `edzet_add_slide`, `edzet_update_presentation_theme`, `edzet_list_deck_designs`, `edzet_check_presentation`.
- **Searchable (via `edzet_search_tools` / `edzet_call_tool` or `--full`):** `edzet_list_presentations`, `edzet_get_slide`, `edzet_delete_slide`, `edzet_reorder_slides`, `edzet_set_slide_notes`, `edzet_set_presentation_sections`, `edzet_save_deck_design`, `edzet_render_slide`, `edzet_export_presentation`.

## Adjust the desktop interface

With the Edzet window running, search for `appearance` or `screenshot` through `edzet_search_tools`. The same tools are available directly in full mode.

1. Call `edzet_get_appearance` with `{"query":"document width"}`. Each control includes its ID, current value, default and, where relevant, numeric bounds and unit. Use `offset` and `limit` to page through results. Use IDs returned by the running version.
2. Call `edzet_update_appearance` with `{"values":{"document-width":920,"document-gutter":18,"files-width":280}}`. Up to 100 changes are validated together. The workspace opens Appearance and reveals the first control. Pass `"background":true` on a read, update or reset to leave the current view in place.
3. An image-capable MCP client can call `edzet_screenshot_ui` with `{}` for the current view or `{"workspace":true}` to close Appearance first. The tool returns a PNG directly, including visible documents and chats. It renders Edzet's web interface and excludes credential fields, embedded browser pages and other applications. Use a vision-capable model to inspect the image.
4. Call `edzet_reset_appearance` with `{"keys":["document-width","document-gutter"]}` to undo specific overrides. Use `{"all":true}` only when the user wants to restore all appearance defaults, including theme and fonts.

Appearance settings apply across folders on this device. Reading width and outer spacing do not change page setup or export dimensions.
