# Desktop UI Guide

Rules for Edzet's Svelte 5 desktop UI, layout, typography, editor chrome, sidebars, popovers, modals, and visual verification.

## Visual verification (mandatory for every UI change)

- Whenever any new UI surface, component, popover, modal, layout, or CSS change is added or modified, render it **headlessly** (e.g. headless Chromium / Playwright against the Vite dev or preview build — strictly headless, never launching a visible GUI window) and capture and visually inspect real screenshots of every affected state (including open popovers and modals, narrow and normal panel widths, and RTL/Dhivehi text where relevant) before reporting done or committing.
- **Always mount components inside `<div class="app" style="color-scheme: light">` (matching `App.svelte` / `app.css`)** when capturing headless screenshots, because Edzet's design tokens (`--surface`, `--pill`, `--paper`, `--line`, `--bezel`, `--elevated`, `--muted`, `--accent`, `--r-control`, etc.) are scoped to `.app` — never inspect screenshots rendered without `.app` tokens!
- Inspect every screenshot for:
  - alignment, text wrapping, and ellipsis
  - unwanted horizontal scrollbars
  - global `app.css` `button` defaults (`justify-content: center`, `white-space: nowrap`, `min-block-size`)
  - clipping, spacing, and duplicate items
- Save temporary verification screenshots under `agentdocs/` (never in the repo root).

## WebKit / WKWebView CSS rules

macOS Wails v3 renders in WKWebView (WebKit), not Chromium. Follow these rules in every popover, modal, and scrollable list or grid:

- Never put `max-block-size` and `overflow-y: auto` directly on a `display: grid` container — wrap the grid in a dedicated scroll container and set `align-content: start; grid-auto-rows: max-content;` on the grid so WebKit scrolls instead of compressing grid tracks.
- Never rely on `aspect-ratio` alone inside a `<button>` flex column — use `display: block` on `<button>` with an inner flex `<span>` wrapper and an explicit `block-size` on thumbnails.
- Never put `overflow: hidden` on card `<button>` elements where it can clip text labels, and set `flex: none` on scrollable list rows and `<li>` items so WebKit never squishes them.

## Language, direction, and typography

- Keep the desktop UI chrome English-only and left to right (`lang="en"`, `dir="ltr"`).
- Use `dir="auto"` for document content, titles, chat paragraphs, and user-entered metadata so Dhivehi/Thaana (`RTL`), English (`LTR`), and mixed-script paragraphs flow naturally. Keep code blocks LTR.
- Preserve native typing, IME composition, selection, clipboard, and punctuation handling.
- Document profiles include Faruma for Thaana text, MV Waheed for Dhivehi headings and Source Serif 4 for English. List these alongside installed fonts. Provide searchable system-font dropdown pickers in Settings for Dhivehi (`dhivehiFontFamily`), English (`englishFontFamily`), and interface (`uiFontFamily`) fonts alongside font size and line-height, falling back cleanly to system defaults when set to Automatic.

## Layout, chrome, and controls

- Keep the writing canvas dominant and group workspace tools on the canvas-facing edge of Projects. Use icons or icons with a one-word label where possible. Cap button labels at three words and use `title` tooltips for longer descriptions, with accessible labels for icon-only actions.
- There is no Home screen. The workspace opens directly into Docs, Slides, or Sheets, reopening the item last opened per folder and mode, or showing a minimal blank canvas (`modeOpen.ts`, `EmptyCanvas.svelte`).
- Projects and Chat run the full window height. With Projects open the canvas starts at the window top. Keep save errors and retry actions accessible above the file list. Keep Usage in the footer. Start the vertical toolbar with icons only and let users expand it to show labels. Chat stays on the right rail. Selecting a file opens its editor. Keep file-type switches out of the dock and top bar. The sidebar header owns collapse, with a single reopen button in the top bar while collapsed (Cmd/Ctrl+\).
- Settings → Appearance stores the interface accent as `accentColor` in `#RRGGBB` format. Use `--accent` for foregrounds and `--accent-solid` with `--on-accent` for filled controls. Use the theme tokens for selections and keyboard focus so custom colors follow both themes.
- Mark the active Files mode with an underline and the active right sidebar panel with a straight rule on its inner edge.
- **Never use coloured dots as status indicators**, green dots least of all. Show state with text, dimming, or a proper meaningful icon: `ProviderIcon.svelte` brand logos for AI providers and a fitting `@lucide/svelte` icon per plugin. Drop an indicator that repeats a control already showing the state, such as an enabled toggle.
- Put settings (including typography, vault media, and Agent Skills), templates, revision previews, conflict review, and AI setup in accessible `Modal.svelte` dialogs or compact popovers. Avoid permanent configuration walls and disclosure chevrons `▸` and `▼`. Use functional copy and preserve keyboard focus, modal dismissal, and focus return.
- Keep desktop chrome unselectable. Allow selection in editable fields, documents, chat messages, code and other copyable content. Use `data-selectable` for new copyable regions and keep controls outside them where possible.
- Never add browser focus outlines or ring shadows. Use a surface tint, text change or underline to show keyboard focus. Preserve editing indicators such as carets, spreadsheet selections and object handles.
- **Never draw a focus box around document text.** Focusable blocks show keyboard focus as a rule in the margin, and fields inside the inline slip show it on their container. Keep focus cues subtle and native.

## Document views

- Keep Document tools in the document status strip, collapsed by default. Remember its visibility locally. Keep Export visible in the status strip whether Document tools is collapsed or expanded, including when Projects is hidden. When expanded, show formatting, undo, redo, page setup and history. Keep the selection bubble for plugin actions and for formatting when the strip is collapsed.
- Keep the document view selector visible in the status strip. Open each document in Editing. Keep text formatted when the caret enters a block or table cell. Source edits the Markdown body directly. Reading shows the paginated `PagePreview` and stays read-only when clicked.
- While AI holds the document read-only, show Reading and keep live block highlighting and navigation available. Restore the selected view when the run ends.
- Render blocks in place on `PageSheet`. Use `FormatPopover` for block and selection formatting, `PageStyles` for page setup, type, styles, headers and numbering, and `TableEditor` for tables.
- `Tab` and `Shift+Tab` indent, move between table cells, or insert tabs (`tabKey.ts`), never during IME composition.

## Projects sidebar (files and quota footer)

- Show the current project, pins and projects used within seven days in one list. Show the active project first, then pins, then other recent projects. Preserve insertion order within each group. Settled holds older and manually settled folders. Opening a settled project restores it. Keep pinned files and live work above the remaining file cards without duplicates. Use single-line rows with a type icon and a name in `dir="auto"`. Default rows are 32px tall with 8px between them. Keep the browser tab count at the trailing edge. Put file actions in the context menu.
- Keep the active project header outside the file scroll area. Show a flat file list in a rounded inset panel with a persistent draggable scrollbar only when files overflow. Let short lists shrink and keep the inactive projects accessible below the panel. Include the subfolder in the title tooltip. Manage folders in the active project menu lists empty folders and folder actions.
- Show supported external files with a tinted row, visible extension and an Import button. Preserve the source and open the new Edzet copy. Hide the imported revision while its copy exists.
- Files view beside Search files can limit the list to pinned, current and working files. It also controls compact rows and project counts. Remember these preferences locally. Keep missing folders marked even when counts are hidden.
- Switching folders saves unsaved edits and keeps chat turns alive. Keep the active project expanded. Its heading shows the monogram, Add menu, file counts by type and unarchived top-level chat count. Omit zero counts in that summary. Inactive cards switch projects with one click anywhere on the row, with a switch icon on the left and the total file count on the right. Keep management actions in the project context menu. Add folder in the Files header appends a folder. Remove from sidebar never deletes files.
- Appearance → General and the agent appearance tool share `activeProjectColor` and `inactiveProjectColor`. Each accepts a `#RRGGBB` background or an empty string to restore the theme default.
- Set the file browser position in Appearance → General → File browser position. Keep the Projects header focused on adding folders and collapsing the sidebar.
- Keep Usage in the Files sidebar footer. Expand it in place for all windows, reset times, credit balances, refresh, and controls to hide and restore providers. Store only hidden IDs locally. Show provider-reported amounts and quotas (see [AI runtime](AI_RUNTIME.md)), with `Permissions unavailable` for denied balance access and `Unavailable` with a reason for missing data.

## Browser controls

- Keep the Pages toggle, navigation and address field on the main row. Float individual page cards with favicons and titles over the full page. Indent children, leave extra space between roots, search across folded branches and preserve the user’s collapse choice when agents change tabs. Keep Notes and contextual bars in flow.
- In the Browser workspace, aim for 680px of page width with Chat beside it. Temporarily fold Projects when space runs short and keep Chat accessible from the rail in overlay mode. Keep Pages in the toolbar by default below 800px of page width or at window widths up to 1100px. Restore wider layout preferences when space returns.
- Give the active Pages card a steady inset Edzet green glow. Reveal all visible titles for two seconds after a selection (including agent switches), then fade inactive cards. Restore them immediately on hover, keyboard focus, drag or menu use. Skip animation for reduced motion and keep titles visible for increased contrast.
- Native CEF and WebView2 cutouts expose the app surface. Keep glass tint, highlights and glow inside the rounded bounds. Never capture the page to simulate transparency.
- Keep browser controls in the trusted app. Send a separate non-overlapping rounded rectangle for the handle, each visible card (up to 16) and any flyout with viewport bounds for native clipping and hit testing. Never expose Wails bindings to page content.
- Adaptive Browser multi-engine controls (shown only when the platform exposes more than one engine, such as Chromium and WebKit on macOS) stay in flow above `BrowserViewport` (`BrowserEngineBar` for per-tab engine switching, reload/separate-cookie notice, remember-for-site, and dirty-form confirmation; `BrowserCompatBanner` for Automatic compatibility suggestions and Ask-first AI switch approval). Tab cards show a muted text badge (never a colored dot) when running a non-default engine, and open engine-switch actions through the shared `contextMenu` so native views yield cleanly while open.
- Settings, Plugins and Benchmark have direct buttons in the Projects footer. Connect via MCP is in More tools. When Projects is hidden the same tools move above the canvas.

## Right sidebar, Chat, and Sub-agents UI

- Show chat as a resizable, full-height right sidebar, open by default, with its composer pinned at the bottom, beside the Plugins view; in narrow windows it starts closed and overlays the workspace.
- There is only ever **one right sidebar**: right-docked plugin panels and Outline show in it in place of Chat at the same width (Chat stays mounted, hidden, and inert), switched from a slim far-right icon rail (Chat first, then each right panel) that shows only while a right-side panel exists. Clicking the active rail button collapses the sidebar.
- Give the Chat header two compact icon triggers: Chat history (`History`) and New chat (`MessageSquarePlus`). Chat history is a `Modal.svelte` switcher (`ChatHistory.svelte`) with project-wide search, Show archived, inline rename, archive and unarchive, and delete behind a confirmation that names the messages and sub-agent threads going with it. Chats belong to a project. File switches keep the active conversation, draft, and running turn in place. Capture the open file as context at send time. Opening a chat from history leaves the current file open. A new chat's thread is created with its first message.
- Render chat messages as safe formatted Markdown with `dir="auto"`. Keep active turns and event subscriptions alive across navigation, thread switches, and chat collapse.
- Show live Thinking and MCP activity in the chat. Use exact `edzet_*` names (resolving inner tool names dispatched through `edzet_call_tool`), formatted redacted arguments, and `Running`, `Done`, and `Failed` status.
- Provide a per-chat Skills Manager (`SkillsManager.svelte`) beside `ModelPicker` in the chat composer, and a `SubagentToggle.svelte` (`Workflow` icon, state in words) to switch sub-agents on/off per thread.
- **Chat composer hierarchy & single-row footer:** Keep the writing input the primary, dominant element of the chat bar (`min-block-size >= 3.25rem`, taller than the control row). The controls footer MUST stay strictly one single 32px row (`flex-wrap: nowrap`) at every sidebar width, collapsing secondary options (`Skills`, `Sub-agents`) into a single compact `SlidersHorizontal` trigger that opens `ChatOptionsModal` below `490px`.
- Voice input is exclusive to the Chat composer. The microphone and voice model picker share one control beside Send. Keep listening, progress, interim text, transcript recovery and errors inside the composer. `Mod+Shift+M` and voice commands reveal Chat first. Dictation edits the draft without sending it.
- Show each sub-agent as a card inside the assistant turn that started it (`SubagentCard.svelte`): provider logo, role icon, title, model, status in words with a Lucide icon (`Clock`, `Loader`, `Check`, `CircleX`, `Ban`), a short result or error, Open thread, and, while it runs, Cancel task.
- Open thread shows the sub-agent's own thread read-only inside the Chat sidebar (`SubagentInspector.svelte`, Back to chat), streaming live while it runs; it is never a second right sidebar. The wake-up turn streams in the parent chat like any other turn.

## ModelPicker and `dhivehiFit`

- Build `ModelPicker.svelte` around the writer, not a provider rail: one single-column sheet used by both the chat composer and the inline action slip, matching the chat sidebar's width in chat and compact in the slip, with filter chips for `All`, `Picks`, `Dhivehi`, `Pinned`, and each provider.
- It opens on the writer's picks — `Best Dhivehi`, `Cheapest good`, and `Most quota left` — each naming the model and provider it resolves to (the tested `writerPicks`, which follows `dhivehiFit`, passes over a provider that is nearly out of quota, and names the providers to set up when none offers a pick).
- Below come pinned models, then every provider under its brand logo with quota left in words and its models, including `Default`; a long list is shortened until opened and search covers every provider's whole list and words such as `dhivehi` or `cheapest`, so every model stays reachable (`pickerSections`).
- Thinking Level is one row for the model in use or under the keyboard (hide the control for models without reported levels). Keep one shared choice for chat and slip, arrow keys, Enter, Escape, and `Cmd/Ctrl+1` to `9`, and a layout that works in narrow windows.
- In `ModelPicker`, mark every Gemini and Claude model from any provider (including OpenRouter, and all Claude Code models) as great at Dhivehi with the `Languages` icon and a title, mark Claude Haiku `Cheapest`, and mark Gemini Hydrogen `Best` (picking it uses Low thinking). Keep the rule in the one tested `dhivehiFit` function.

## AI presence glow and document lock

- Show where the AI works on the open document: map each Edzet MCP call of any chat or inline run (all four providers) to its paragraphs from the tool name and arguments, or from the before and after text, and give them a rounded emerald gradient glow — a softer sweep for reads and a gradient rim for writes — held long enough that even an instant call shows. Glow the page when no paragraph can be named.
- Save pending edits and lock each document a run holds. Keep a steady green outline around each working file card, including search results. Animate only the soft light inside the row. Announce provider and activity to screen readers. If Projects is hidden, use the same outline around the open file title. Keep the indicator visible between calls and across file switches, with a static border for reduced motion. Unlock on completion, failure, cancellation, Stop or lost connection. Runs stop from the chat composer or inline slip.
- Sub-agent runs hold and glow the documents they work on like chat runs, while the delegation, status, cancel, and chat-thread tools themselves never glow or lock a document.
- Respect reduced motion, and never print or export the glow.

## Inline Action Slip (`InlineSlip.svelte`)

- Offer inline Draft, Rewrite/Polish, Translate, Grammar/Spelling/Flow, Continue, Insert, HTML Design (while its plugin is enabled), and Image Generation through one surface, the compact action slip (`InlineSlip.svelte`).
- Keep margin marks hidden at rest. Reveal only the hovered block’s mark, including when the pointer is in its gutter, or the keyboard-focused block’s mark. The mark moves beside a selection and fills in. Open the slip from the mark, `Cmd/Ctrl+K`, or `/` on an empty line, never mid-sentence or during IME composition.
- Keep the slip in the page flow under its text, joined by a rule in the margin, so it never covers the selection.
- Its ask line filters actions, takes a free instruction, and repeats the last action with Again. It dismisses itself after an accepted apply, and after a short beat when there are no changes.
- Show live Thinking with Stop, then the diff in the page with each change kept or reverted on its own, or an editable preview. Errors keep the instruction and offer Retry or another AI.
- Apply only on explicit review confirmation and against the revision reviewed by the user. Keep Edzet's MCP server read-only for inline runs until apply; the model's native tools stay unrestricted.
- Margin marks follow the document direction and never print or export.
