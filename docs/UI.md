# Desktop UI Guide

Rules for Edzet's Svelte 5 desktop UI, layout, typography, chrome, sidebars, popovers, modals, and visual verification. See [Edzet Design System](DESIGN_SYSTEM.md) for shared primitives, tokens, Android parity, and UI lint.

## Visual verification (mandatory for every UI change)

- Render every UI/layout/popover/modal/CSS change **headlessly** (Chromium/Playwright against Vite dev/preview — never visible GUI) and inspect screenshots of all affected states (open overlays, narrow & normal widths, RTL/Dhivehi) before finishing or committing.
- Mount inside `<div class="app" style="color-scheme: light">` so scoped tokens (`--surface`, `--pill`, `--paper`, `--line`, `--bezel`, `--elevated`, `--muted`, `--accent`, `--r-control`) apply.
- Check alignment, wrapping/ellipsis, unwanted horizontal scroll, global `button` defaults (`justify-content: center`, `white-space: nowrap`, `min-block-size`), clipping, spacing, and duplicates. Save temporary screenshots under `agentdocs/`.

## Hard UI invariants (Desktop specifics)

All universal hard rules in `AGENTS.md` and [DESIGN_SYSTEM.md](DESIGN_SYSTEM.md) apply strictly:

- **Zero-layout-shift (`0px`):** In `ChatOptionsModal.svelte` / `SkillsManager.svelte` (Manual ↔ Auto), keep All/None and each skill's leading `Checkbox` mounted & disabled/muted in place with stable hint height (never `{#if}` unmount or `display: none`). Verify `0px` X/Y delta via `getBoundingClientRect()` in Playwright.
- **Compulsory vertical row spacing:** Set `gap: var(--ui-row-gap)` / `row-gap: var(--ui-row-gap)` on lists, file trees, menus, rail stacks, modals, and sidebars; verify daylight separation between adjacent selected + hovered/focused pills in Light & Dark.
- **Zero directional accent lines & underline indicators:** No colored/thick directional border stripes or active underline bars; use `1px solid var(--line)` structural seams, subtle neutral fills, or the Chemical Light Green Optical Halo on active rails.
- **Zero `<select>` elements:** Always use `$lib/ui/Select.svelte`.
- **Zero floating workspace toolbars / panels:** Workspace tools, `Controls`, `Usage`, canvas drawing tools, and browser side tools live in the Contextual Left Tool Rail or open as docked panels — never floating pills or `More` popovers over the canvas.

## WebKit / WKWebView CSS rules

macOS uses WKWebView (WebKit), not Chromium. In every popover, modal, and scrollable list/grid:
- Never combine `max-block-size` and `overflow-y: auto` directly on `display: grid` — wrap in a dedicated scroll container and set `align-content: start; grid-auto-rows: max-content;` on the grid.
- Never rely on `aspect-ratio` alone inside a `<button>` flex column — use `display: block` on `<button>` with an inner flex `<span>` wrapper and explicit thumbnail `block-size`.
- Never put `overflow: hidden` on card `<button>` where it clips labels; set `flex: none` on scrollable list rows and `<li>`.

## Language, direction, and typography

- Desktop chrome: English-only LTR (`lang="en"`, `dir="ltr"`).
- Document content, titles, chat paragraphs, and user metadata: `dir="auto"` (LTR, RTL including Thaana, and mixed-script flow); code blocks stay LTR. Preserve native typing, IME, selection, clipboard, and punctuation.
- Profiles include Faruma (Thaana), MV Waheed (Dhivehi headings), Source Serif 4 (English), plus installed system fonts (`dhivehiFontFamily`, `englishFontFamily`, `uiFontFamily`, font size, line-height; Automatic falls back to defaults).

## Layout, chrome, and controls

- Keep the writing canvas dominant; group workspace tools on the canvas-facing edge of Projects. Prefer icons or icon + 1 word (cap labels at 3 words, with `title` + accessible labels on icon-only buttons).
- No Home screen: open directly into Docs, Slides, or Sheets (`modeOpen.ts`, `EmptyCanvas.svelte`).
- Projects and Chat span full window height; canvas starts at top. Save errors/retry stay above the file list. Contextual Left Tool Rail adapts to Document/Canvas/Browser with `Controls` anchored at bottom; `Usage` and `Controls` open as standalone dockable/stackable/detachable panels. Chat sits on the right rail; selecting a file opens its editor (no file-type switches in dock/top bar). Sidebar header owns collapse; top bar has one reopen button (`Cmd/Ctrl+\`).
- `accentColor` (`#RRGGBB`): `--accent` for foregrounds, `--accent-solid` + `--on-accent` for fills. Active tabs/Files mode use uniform subtle pill fills (never underline bars); active rails use the Chemical Light Green Optical Halo (zero underline/side stripe).
- **Zero colored status dots** (no green/red dots): use text, dimming, `ProviderIcon.svelte`, or `@lucide/svelte`; drop indicators duplicating a control.
- Settings fills the main canvas beside Projects and Chat (horizontal tab bar `< 680px`, selector `< 440px`), hosting Editor, Runtimes, Skills, Media, Phone, Updates, Browser, and plugin settings. `Escape` dismisses search/confirmation first, then closes Settings and restores focus.
- Use accessible `Modal.svelte` or compact popovers for templates, revision previews, conflicts, and AI setup; avoid config walls and `▸`/`▼` chevrons; preserve focus/dismissal/return.
- Chrome is unselectable; editable/copyable content is selectable (`data-selectable` for new copyable regions).
- **No browser focus outlines or ring shadows** — use uniform surface tint/text change (never active underline bars; keep carets, sheet selections, object handles). **Never draw a focus box around document text** (subtle container cue inside inline slip).

## Skills in Settings

- **Installed Skills:** enabled count, source/status filters, search, defaults, file counts, New Skill (standalone global), Skill Writer for user skills, read-only inspect + Fork to User Skill for vault/plugin/bundled skills.
- **Skill Writer:** syncs structured fields and raw `SKILL.md` (Write/Split/Preview; invalid YAML stays editable in Raw), companion panel for UTF-8 `references/` & `assets/`, inline delete confirmation.
- **Export → Save as Skill:** reviews current Markdown draft (incl. unsaved), edits name/description/default kinds/license, requires explicit overwrite on collision, opens in Skill Writer.
- **Discover:** full Settings canvas (linked from Chat skills popover and `ChatOptionsModal`), filters offline Work Essentials, searches skills.sh, browses knowledge-work repos or custom GitHub `owner/repo[@ref]` / tree URLs, inspects rendered/raw/files/license before install (text-only status notices).
- Test: `node --test tests/skillsStudio.mjs` from `frontend` (Playwright Chromium; `EDZET_SKILL_SCREENSHOTS=1` writes `agentdocs/issue-153/` & `agentdocs/issue-156/`).

## Document views

- Document tools live in the status strip, collapsed by default (saved locally); Export stays visible even when collapsed or Projects hidden. Expanded strip: formatting, undo/redo, page setup, templates, history; selection bubble covers plugin actions and collapsed formatting.
- Editing/Source default to continuous paper; **Page mode** in status strip restores recessed desk + centered sheet (saved locally, independent of layout/Reading/exports).
- View selector in status strip: Editing (default), Source (Markdown), Reading (paginated read-only `PagePreview`). Under AI read-only lock, switch to Reading with live block highlights/navigation and restore on finish.
- Render blocks on `PageSheet` with `FormatPopover`, `PageStyles`, `TableEditor`. `Tab`/`Shift+Tab` (`tabKey.ts`) indent, move table cells, or insert tabs — never during IME.

## Projects sidebar (files) and Usage panel

- Projects remain until removed: active first, then pinned, then others (insertion order). Inside a project, pinned + live working files precede other cards (deduped). Single-line `32px` rows (`8px` gap): type icon, `dir="auto"` name, trailing browser tab count, context menu.
- Active header sits outside the inset scroll panel (draggable scrollbar only on overflow; subfolder in tooltip; Manage folders in menu). External supported files show tinted row, extension, and Import button (keeps source, opens copy, hides imported revision while copy exists).
- Files view filter beside Search toggles pinned/current/working, compact rows, and project counts (saved locally; missing folders marked). Folder switch saves edits and keeps chat turns alive. Active heading shows monogram, Add menu, non-zero type counts, unarchived chat count. Inactive cards switch in 1 click; Remove never deletes files.
- `activeProjectColor` / `inactiveProjectColor` (`#RRGGBB` or `""`), File browser position, and Content width (Full/Comfortable) live in Appearance → General.
- `Usage` is a standalone dockable/stackable/detachable panel (never inside Projects) showing windows, reset times, credits, refresh, and hide/restore providers (provider-reported amounts per [AI runtime](AI_RUNTIME.md), `Permissions unavailable`, or `Unavailable` + reason).

## Browser controls

- Main row: Pages toggle, navigation, address field. Float page cards (favicons + titles) over full page (indented children, root gap, folded-branch search, preserve collapse across agent tab switches); notes/contextual bars stay in flow.
- Target `680px` page width beside Chat (auto-fold Projects when tight; overlay Chat from rail; fold Pages into toolbar `< 800px` page / `< 1100px` window; restore when space returns).
- Active Pages card gets steady inset Edzet green glow; reveal titles 2 s after switch then fade inactive (instant restore on hover/focus/drag/menu; respect reduced motion/high contrast).
- CEF/WebView2 cutouts expose app surface (keep glass/glow inside rounded bounds; never capture pages to fake transparency). App sends `<= 16` non-overlapping rounded card rects + handle/flyout bounds for native clipping/hit-testing; never expose Wails bindings to page content.
- Multi-engine platforms keep `BrowserEngineBar` and `BrowserCompatBanner` in flow above `BrowserViewport` (muted text badge for non-default engine, never colored dot; switch menus use shared `contextMenu`).
- Settings, Plugins, devices, panel visibility, and Connect via MCP live in the docked `Controls` panel (never floating `More` popovers).

## Right sidebar, Chat, and Sub-agents UI

- Resizable full-height right sidebar open by default (overlay in narrow windows), composer pinned at foot, beside Plugins view.
- **Strictly one right sidebar:** right-docked plugin panels and Outline replace Chat at same width (Chat stays mounted, hidden, inert), switched via slim far-right icon rail (Chat first, visible only when a right panel exists; active click collapses).
- Chat header: `History` (`ChatHistory.svelte` modal: project-wide search, Show archived, inline rename, archive/unarchive, delete confirm) and New chat (`MessageSquarePlus`, thread created on first message). Project-scoped chats survive file switches (open file captured at send).
- Safe Markdown (`dir="auto"`); active turns survive navigation/collapse. Group consecutive tool calls beside Thought (collapsed by default: wrench+count, live spinner, separate failure count; expand shows short actions with status icons, wrapping arrows, accessible status words; inspect shows resolved inner `edzet_call_tool` name and redacted args).
- Composer: `SkillsManager.svelte` beside `ModelPicker` and `SubagentToggle.svelte` (`Workflow`, state in words). Dominant input (`min-block-size >= 3.25rem`); controls footer MUST stay one `32px` row (`flex-wrap: nowrap`) at every width, collapsing secondary options into `SlidersHorizontal` → `ChatOptionsModal` below `490px`.
- **Voice input is exclusive to Chat composer:** shared mic + voice picker beside Send; listening/progress/interim (`dir="auto"`)/recovery/errors stay inside composer; `Mod+Shift+M` reveals Chat first; dictation edits draft without sending.
- Adjacent sub-agents render as thread links (`SubagentCard.svelte`: provider logo, title, elapsed, status words+icon); 1 click opens read-only live `SubagentInspector.svelte` (parent chat, delegation, role, model, replies, errors, cancel); Back/Escape returns; wake-ups stream in parent chat.

## ModelPicker and `dhivehiFit`

- Single-column `ModelPicker.svelte` shared by chat & inline slip (chips: `All`, `Picks`, `Pinned`, providers).
- Opens on `writerPicks` (`Best overall`, `Cheapest good`, `Most quota left`, skipping nearly-exhausted providers), then pinned, then providers (logo, quota in words, `Default`; search matches `dhivehi` via `dhivehiFit` and `cheapest`).
- Thinking Level row for active/focused model (hidden if unsupported); shared across chat/slip; arrows, Enter, Escape, `Cmd/Ctrl+1`–`9`, narrow-window support.
- `dhivehiFit`: mark all Gemini & Claude models (any provider, incl. OpenRouter & Claude Code) with `Languages` icon + title (searchable via `dhivehi`); Claude Haiku = `Cheapest`, Gemini Hydrogen = `Best` (Low thinking).

## AI presence glow and document lock

- Map every Edzet MCP call from chat/inline/sub-agent (all providers; excluding delegation/status/cancel/chat-thread tools) to target paragraphs (or page) with rounded emerald glow (soft sweep reads, gradient rim writes, held long enough for instant calls).
- Save pending edits and lock held docs; working file cards / open file title show steady green outline + soft interior light (static for reduced motion), screen-reader announcements, and persistence across switches. Unlock on finish/fail/cancel/Stop/disconnect; never print/export glows.

## Inline Action Slip (`InlineSlip.svelte`)

- One in-flow surface for Draft, Rewrite/Polish, Translate, Grammar/Spelling/Flow, Continue, Insert, HTML Design (plugin-gated), Image Generation.
- Margin marks hidden at rest, shown on block/gutter hover/focus, follow selection & doc direction, never print/export. Open via mark, `Cmd/Ctrl+K`, or `/` on empty line (never mid-sentence/IME).
- Renders in-flow below target text joined by margin rule (never covering selection); Ask line filters/accepts free instructions/Again, auto-dismisses after apply or no-change. Shows live Thinking + Stop, then per-change keep/revert diff or editable preview; errors keep instruction + Retry/other AI. Apply only on confirmation against reviewed revision; inline MCP stays read-only until apply (native tools unrestricted).
