# Desktop UI Guide

Rules for Edzet's Svelte 5 desktop UI, layout, typography, editor chrome, sidebars, popovers, modals, and visual verification.

Use the [Edzet Design System](DESIGN_SYSTEM.md) for shared primitives, token definitions, Android parity and the UI lint ratchet.

## Visual verification (mandatory for every UI change)

- Render every new/modified UI surface, popover, modal, layout, or CSS change **headlessly** (Chromium/Playwright against Vite dev/preview — never visible GUI) and inspect screenshots of all affected states (open popovers/modals, narrow & normal widths, RTL/Dhivehi) before finishing or committing.
- **Always mount inside `<div class="app" style="color-scheme: light">` (matching `App.svelte`/`app.css`)** so scoped tokens (`--surface`, `--pill`, `--paper`, `--line`, `--bezel`, `--elevated`, `--muted`, `--accent`, `--r-control`) apply.
- Check alignment, wrapping/ellipsis, unwanted horizontal scrollbars, global `app.css` `button` defaults (`justify-content: center`, `white-space: nowrap`, `min-block-size`), clipping, spacing, and duplicates. Save temp screenshots under `agentdocs/` (never repo root).

## Zero-Layout-Shift Interaction Rule (Hard Rule)

Interactive mode toggles, radio/segmented controls, tabs, filter states, and hover/focus/active states must **never** cause sibling controls, list rows, or surrounding containers to shift horizontally or vertically (**`0px` shift**).

- **Do keep secondary and row controls mounted in place.** When switching modes such as **Manual ↔ Auto** in `ChatOptionsModal.svelte` or `SkillsManager.svelte`, keep **All** / **None** mounted and disabled/muted in place (never unmounting them or collapsing the header row), keep the mode hint slot height stable across both hints, and keep each skill row's leading `Checkbox` mounted in place (checked and disabled/muted in `Auto`) rather than swapping it for an unindented label.
- **Do keep interactive labels width-stable.** Tabs, `SegmentedControl` options, filter pills, and buttons must never reflow width or height on selection, hover, or focus (no active-state `font-weight` width jumps or layout-shifting border changes).
- **Do animate genuinely necessary progressive disclosure smoothly.** Use `var(--ease)` for real expand/collapse reveals and provide an instant `prefers-reduced-motion: reduce` fallback.
- **Don't** conditionally unmount sibling buttons with `{#if}` or `display: none` on mode toggles, collapse fixed-slot rows, or change typography metrics between inactive and active states.
- **Verify `0px` shift in Playwright.** Measure `getBoundingClientRect()` before and after toggling interactive states (e.g., `Manual ↔ Auto`) to confirm `0px` X/Y shift across sibling controls, list rows, and the host container, alongside screenshot inspection of every state.

## Compulsory Vertical Row Spacing Rule (Hard Rule)

Consecutive stacked interactive rows, file-tree items, menu options, rail buttons, pickers, history entries, and cards with hover, focus, or selected rounded fills must **always** have explicit vertical separation (`var(--ui-row-gap)` on Desktop, `>= 2–4dp` on Android) so adjacent active and hovered pills never touch or fuse together.

- **Do** set vertical `gap: var(--ui-row-gap)` (or `row-gap: var(--ui-row-gap)`) on vertical flex/grid lists, context/dropdown menus, rail stacks, modal option lists, and sidebars.
- **Don't** stack interactive rounded-fill rows at `0px` gap or strip vertical separation in compact density modes.
- **Verify daylight separation.** Inspect adjacent selected + hovered/focused rows in Light and Dark Playwright screenshots to confirm clean daylight separation between rounded pills.

## Zero Directional Accent Lines & Underline Indicators (Hard Rule)

- **Zero directional accent lines & underline indicators (hard rule):** Decorative side, top, or bottom colored accent border lines (`border-left`, `border-right`, `border-inline-start`, `border-inline-end`, `border-top`, `border-bottom` colored/thick stripes on cards, notes, callouts, banners, quotes, or active rows) and active underline bars (under rail icons, tabs, or buttons) are **STRICTLY BANNED** across Desktop, Browser overlays, Android, and Elyx.
- **Structural seams vs. semantic state:** Structural `1px solid var(--line)` panel/header seams are allowed ONLY for panel geometry boundaries; semantic color, grouping, and active states MUST be expressed through uniform subtle neutral surfaces/tints, quiet circular status dots (`6–7px`), compact badges/pills, or the Chemical Light Green Optical Halo (spanning icon + label together in expanded rails, icon in collapsed rails, with zero underline).

## Zero OS-Native Dropdowns (`<select>` Ban, Hard Rule)

- **Zero OS-native dropdowns (`<select>` ban, hard rule):** Raw HTML `<select>` elements and OS-native dropdown popups are **STRICTLY BANNED** across Edzet Desktop. Every select control MUST use `$lib/ui/Select.svelte` (custom accessible listbox styled with Edzet tokens, `--ui-row-gap`, Emerald selection indicator, and viewport-aware positioning).

## Zero Floating Workspace Toolbars & Docked Panels (Hard Rule)

- **Zero floating workspace toolbars / floating shell panels (hard rule):** Workspace tools, utility launchers (`Controls`), `Usage`, canvas drawing tools, and browser side tools MUST open as docked panels or live in the Contextual Left Tool Rail — NEVER as floating pill toolbars inside a workspace or floating `More` popovers over the canvas. (Small contextual action menus like `+ New` or `PanelLayoutMenu` and the B2 bottom document status bar are distinct from workspace tool panels.)
- **Contextual Left Tool Rail:** The left vertical rail adapts to the active workspace (Document tools, Canvas tools, Browser tools) with `Controls` anchored at the bottom.
- **Standalone `Usage` and `Controls` panels:** `Usage` is an independent dockable/stackable/detachable panel (never glued inside Projects), and `Controls` is the dedicated dockable/detachable panel for workspace settings, devices, and panels.

## WebKit / WKWebView CSS rules

macOS Wails v3 uses WKWebView (WebKit), not Chromium. In every popover, modal, and scrollable list/grid:

- Never put `max-block-size` and `overflow-y: auto` directly on `display: grid` — wrap the grid in a dedicated scroll container and set `align-content: start; grid-auto-rows: max-content;` on the grid so WebKit scrolls instead of compressing tracks.
- Never rely on `aspect-ratio` alone inside a `<button>` flex column — use `display: block` on `<button>` with an inner flex `<span>` wrapper and explicit `block-size` on thumbnails.
- Never put `overflow: hidden` on card `<button>` elements where it clips labels; set `flex: none` on scrollable list rows and `<li>` items so WebKit never squishes them.

## Language, direction, and typography

- Desktop chrome: English-only LTR (`lang="en"`, `dir="ltr"`).
- Document content, titles, chat paragraphs, and user metadata: `dir="auto"` (Thaana RTL, English LTR, mixed flow); code blocks stay LTR. Preserve native typing, IME composition, selection, clipboard, and punctuation.
- Document profiles include Faruma (Thaana), MV Waheed (Dhivehi headings), and Source Serif 4 (English) plus installed fonts. Settings offers searchable system-font pickers (`dhivehiFontFamily`, `englishFontFamily`, `uiFontFamily`), font size, and line-height, falling back cleanly to system defaults on Automatic.

## Layout, chrome, and controls

- Keep the writing canvas dominant; group workspace tools on the canvas-facing edge of Projects. Prefer icons or icon + 1 word; cap button labels at 3 words, with `title` tooltips and accessible labels for icon-only actions.
- No Home screen: open directly into Docs, Slides, or Sheets (reopening last item per folder/mode or blank canvas via `modeOpen.ts`, `EmptyCanvas.svelte`).
- Projects and Chat span full window height; canvas starts at window top. Save errors/retry stay above the file list. The Contextual Left Tool Rail adapts to the active workspace (Document, Canvas, Browser) with `Controls` anchored at the bottom; `Usage` and `Controls` open as standalone dockable/stackable/detachable panels (never glued inside Projects or floated over the canvas). Chat sits on the right rail; selecting a file opens its editor; keep file-type switches out of dock/top bar. Sidebar header owns collapse; top bar has one reopen button (`Cmd/Ctrl+\`).
- Appearance stores `accentColor` (`#RRGGBB`): `--accent` for foregrounds, `--accent-solid` + `--on-accent` for filled controls, theme tokens for selections/focus.
- Active Files mode and active tabs use a uniform subtle surface/pill fill (never an underline bar); active left and right rail buttons use the Chemical Light Green Optical Halo (spanning icon + label together in expanded rails, icon in collapsed rails, with zero underline or inner-edge stripe).
- **Zero coloured dots as status indicators** (no green/red dots). Show state with text, dimming, `ProviderIcon.svelte`, or `@lucide/svelte`; drop indicators that duplicate a toggle/control.
- Settings fills the main canvas alongside Projects and Chat. The section rail becomes a horizontal tab bar below 680px and a selector below 440px. Appearance commands and agent requests reveal the requested control inside Settings. Editor, Runtimes, Skills, Media, Phone, Updates and enabled plugin and Browser settings share the same view. Escape dismisses an active search or confirmation first, then closes Settings and returns focus to the Settings toggle.
- Put templates, revision previews, conflict review, and AI setup in accessible `Modal.svelte` dialogs or compact popovers. Avoid config walls and `▸`/`▼` disclosure chevrons; preserve focus, dismissal, and focus return.
- Chrome is unselectable; editable/copyable content is selectable (`data-selectable` for new copyable regions, controls outside).
- **No browser focus outlines or ring shadows** — use a uniform surface tint or text change (never active underline bars; keep carets, sheet selections, object handles). **Never draw a focus box around document text** (subtle container cue inside inline slip).

## Skills in Settings

- **Installed Skills** lists the enabled count, source and status filters, search, document defaults and file counts. Use New Skill for a standalone global skill. Open a user row in Skill Writer or inspect a read-only vault, installed plugin or bundled skill and choose Fork to User Skill.
- **Skill Writer** keeps structured fields and raw `SKILL.md` synchronized. Write, Split and Preview share the Markdown body. Invalid YAML stays editable in Raw. Use the companion panel for UTF-8 files under `references/` and `assets/`. Skill and file deletion use inline confirmation.
- **Export → Save as Skill** opens a review of the current Markdown draft, including unsaved text. Edit the suggested name, description, default document kinds and license. A name collision requires explicit overwrite. Open in Skill Writer takes the saved copy directly to Settings.
- **Discover** fills the Settings canvas. The Chat skills popover and compact Chat options dialog both link here through Manage & Discover Skills. Filter offline Work Essentials by category, search skills.sh by topic or phrase, choose a knowledge-work repository or add a public GitHub `owner/repo`, `owner/repo@ref` or HTTPS tree URL. Inspect rendered instructions, raw YAML, files, license and source before installing. Cache, offline, update and conflict notices use text.
- Run `node --test tests/skillsStudio.mjs` from `frontend` with `playwright-core` on `NODE_PATH` and Chromium installed. Set `EDZET_SKILL_SCREENSHOTS=1` for the light and dark, desktop and narrow screenshot matrix in `agentdocs/issue-153/` and the Discover states in `agentdocs/issue-156/`.

## Document views

- Keep Document tools in the status strip, collapsed by default (saved locally). Keep Export visible even when collapsed or Projects is hidden. Expanded strip shows formatting, undo/redo, page setup, templates, history; selection bubble covers plugin actions and collapsed formatting.
- Editing and Source default to a continuous paper surface. **Page mode** in the status strip restores the recessed desk and centered sheet, including rich page margins, headers, footers and watermarks. Save this choice locally across documents. Keep it independent of the file layout, Reading view and exports.
- View selector stays in status strip: Editing opens by default (formatted at caret), Source edits Markdown, Reading renders paginated `PagePreview` read-only. Under an AI read-only lock, switch to Reading with live block highlights/navigation and restore view on finish.
- Render blocks on `PageSheet` with `FormatPopover`, `PageStyles`, and `TableEditor`. `Tab`/`Shift+Tab` (`tabKey.ts`) indent, move table cells, or insert tabs — never during IME composition.

## Projects sidebar (files and quota footer)

- Projects stay in the work area until removed. The active project comes first, followed by pinned projects and then all others, in insertion order within each group. Within a project, pinned + live working files precede remaining cards without duplicates. Single-line rows (`32px` tall, `8px` gap): type icon, `dir="auto"` name, trailing browser tab count, context-menu actions.
- Active header sits outside the rounded inset scroll panel (persistent draggable scrollbar only on overflow; short lists shrink; subfolder in title tooltip; Manage folders in menu lists empty folders/actions).
- External supported files show tinted row, extension, and Import button (keeps source, opens Edzet copy, hides imported revision while copy exists).
- Files view beside Search files filters to pinned/current/working and toggles compact rows & project counts (saved locally; missing folders stay marked).
- Folder switch saves edits and keeps chat turns alive. Active heading shows monogram, Add menu, non-zero type counts, and unarchived top-level chat count. Inactive cards switch in 1 click (switch icon left, total right; management in context menu). Add folder appends; Remove never deletes files.
- `activeProjectColor` / `inactiveProjectColor` (Appearance → General & agent tool) accept `#RRGGBB` or `""` (theme default). File browser position and Content width (Full / Comfortable) live in Appearance → General.
- `Usage` is a standalone dockable/stackable/detachable panel (never glued inside the Projects footer) showing windows, reset times, credits, refresh, and hide/restore providers (hidden IDs stored locally). Show provider-reported amounts ([AI runtime](AI_RUNTIME.md)), `Permissions unavailable` for denied balance access, or `Unavailable` + reason.

## Browser controls

- Main row: Pages toggle, navigation, address field. Float page cards (favicons + titles) over full page; indent children, root gap, search folded branches, preserve user collapse state across agent tab switches. Notes and contextual bars stay in flow.
- Target `680px` page width beside Chat (auto-fold Projects when tight; overlay Chat from rail; default Pages into toolbar below `800px` page / `1100px` window; restore when space returns).
- Active Pages card gets a steady inset Edzet green glow; reveal visible titles for 2 s after selection/agent switch, then fade inactive (instant restore on hover/focus/drag/menu; respect reduced motion / increased contrast).
- CEF/WebView2 cutouts expose app surface; keep glass/glow inside rounded bounds and never capture pages to fake transparency. Trusted app owns controls, sending <= 16 non-overlapping rounded card rects + handle/flyout bounds for native clipping/hit-testing; never expose Wails bindings to page content.
- Multi-engine controls (multi-engine platforms only) stay in flow above `BrowserViewport`: `BrowserEngineBar` (switch, reload/cookie notice, remember-for-site, dirty-form confirm) and `BrowserCompatBanner` (Automatic suggestions, Ask-first AI approval). Non-default engine tab cards show a muted text badge (never a colored dot); switch menus use shared `contextMenu` so native views yield.
- Settings, Plugins, devices, panel visibility, and Connect via MCP are surfaced through the dedicated docked `Controls` panel (anchored at the bottom of the Contextual Left Tool Rail), never via floating `More` tool popovers over the canvas.

## Right sidebar, Chat, and Sub-agents UI

- Resizable full-height right sidebar open by default (overlay in narrow windows), composer pinned at foot, beside Plugins view.
- **Strictly one right sidebar:** right-docked plugin panels and Outline replace Chat at the same width (Chat stays mounted, hidden, inert), switched via a slim far-right icon rail (Chat first, visible only when a right panel exists; clicking active button collapses).
- Chat header: `History` (`ChatHistory.svelte` modal: project-wide search, Show archived, inline rename, archive/unarchive, delete confirm naming messages & sub-agent threads) and New chat (`MessageSquarePlus`, thread created on first message). Project-scoped chats survive file switches (open file captured at send time).
- Safe Markdown with `dir="auto"`; active turns & subscriptions survive navigation/collapse. Group consecutive calls beside Thought, collapsed by default. Use a wrench and count, a live spinner and a separate failure count. Expand to show short actions with status icons and connecting arrows that follow the line wraps. Keep status words accessible. Inspect an action for its exact tool name (resolving inner `edzet_call_tool` names) and redacted arguments.
- Composer includes `SkillsManager.svelte` beside `ModelPicker` and `SubagentToggle.svelte` (`Workflow`, state in words).
- **Composer hierarchy & single-row footer:** dominant input (`min-block-size >= 3.25rem`); controls footer MUST stay one `32px` row (`flex-wrap: nowrap`) at every width, collapsing secondary options (`Skills`, `Sub-agents`) into `SlidersHorizontal` → `ChatOptionsModal` below `490px`.
- **Voice input is exclusive to Chat composer:** shared mic + voice picker beside Send; listening, progress, interim text (`dir="auto"`), recovery, and errors stay inside composer; `Mod+Shift+M` and voice commands reveal Chat first; dictation edits draft without sending.
- Show adjacent sub-agents as a group of direct thread links inside their parent turn (`SubagentCard.svelte`, provider logo, title, elapsed time, status words and icon). One click opens the read-only live thread in the same sidebar. Show the parent chat name, delegation, role, model, replies, errors and cancellation in `SubagentInspector.svelte`. Back or Escape returns to the originating row. Wake-up turns stream in parent chat.

## ModelPicker and `dhivehiFit`

- Single-column `ModelPicker.svelte` shared by chat & inline slip (chips: `All`, `Picks`, `Dhivehi`, `Pinned`, providers).
- Opens on `writerPicks` (`Best Dhivehi`, `Cheapest good`, `Most quota left`, skipping nearly-exhausted providers and naming setup providers if none match), then pinned models, then providers with brand logo, quota in words, and `Default` (`pickerSections`; full search covers `dhivehi`/`cheapest`).
- Thinking Level row for active/focused model (hidden if none). Shared choice across chat/slip; supports arrows, Enter, Escape, `Cmd/Ctrl+1`–`9`, narrow windows.
- `dhivehiFit` (single tested rule): mark all Gemini & Claude models from any provider (incl. OpenRouter & Claude Code) with `Languages` icon + title, Claude Haiku = `Cheapest`, Gemini Hydrogen = `Best` (uses Low thinking).

## AI presence glow and document lock

- Map every Edzet MCP call from chat, inline, or sub-agent runs (all four providers; excluding delegation/status/cancel/chat-thread tools) to target paragraphs (from tool/args or before/after diff, or page if unnamed) with a rounded emerald gradient glow (soft sweep for reads, gradient rim for writes), held long enough for instant calls.
- Save pending edits and lock held docs. Working file cards (incl. search results) or open file title (if Projects hidden) show a steady green outline + soft interior light animation (static for reduced motion), screen-reader announcements, and persistence across calls/file switches. Unlock on done, failure, cancel, Stop, or disconnect; never print/export glows.

## Inline Action Slip (`InlineSlip.svelte`)

- One in-flow surface for Draft, Rewrite/Polish, Translate, Grammar/Spelling/Flow, Continue, Insert, HTML Design (plugin-gated), and Image Generation.
- Margin marks stay hidden at rest, show on block/gutter hover or focus, move beside selections and fill in, follow doc direction, and never print/export. Open via mark, `Cmd/Ctrl+K`, or `/` on empty line (never mid-sentence or IME).
- Render in-flow below target text joined by a margin rule (never covering selection). Ask line filters, accepts free instructions, supports Again, and auto-dismisses after apply or no-change beat.
- Show live Thinking + Stop, then in-page diff (per-change keep/revert) or editable preview; errors preserve instruction + Retry/other AI. Apply only on confirmation against reviewed revision; inline MCP stays read-only until apply (native tools unrestricted).
