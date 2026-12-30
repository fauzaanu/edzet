# Edzet design system

Start at [index.elyx](index.elyx) for live Android and desktop previews. The Elyx project root is the repository root, where [elyx.json](../elyx.json) defines asset paths, font discovery and the default appearance.

## Build mobile first

1. **Design in Elyx at 360 dp.** Start with [Android Remote chat](screens/AndroidRemoteChat.elyx). Keep the hierarchy in one column and center 32 dp controls and 36 dp primary faces inside 48 dp touch targets. Keep the toolbar 48 dp tall. Check English and ދިވެހި ލިޔުން together, including Faruma vowel marks, line breaks and final punctuation. Keep chrome in English and let user content follow its own direction.
2. **Implement native Android first.** Use the linked Kotlin controls. Verify the entire target responds, including the area outside the visible face. Check the keyboard, scrolling and dismissal on a narrow device.
3. **Match desktop.** Preserve the visible sizes, labels, selection state and action order in Svelte. The sheet and dialog share `optionsForm` from [AndroidChatOptionsSheet.elyx](blocks/AndroidChatOptionsSheet.elyx). Change the shared form once. Leave the drag handle and modal frame to their hosts.
4. **Review side by side.** Open [PlatformParity](screens/PlatformParity.elyx) in light and dark. Compare the field, Save, Manual/Auto, All/None, filter, skill rows, Sub-agents and Done. Compare both implementations with the board. Check the [catalog](screens/DesignSystemCatalog.elyx) against [the Svelte fixture](../frontend/tests/DesignSystem.svelte) for Actions, Fields, View, Feedback, Export and Overlays.

The boards specify the target design. The Android implementation lives in [ComposerTools.kt](../android/app/src/main/java/com/edzet/remote/ComposerTools.kt) under `optionsPanel`. Both it and [ChatOptionsModal.svelte](../frontend/src/lib/components/ChatOptionsModal.svelte) currently use On/Off segments for Sub-agents. The parity board uses a switch. The desktop implementation also offers skill management and extra skill details.

## Zero-layout-shift interaction rule

Interactive mode toggles, radio/segmented controls, tabs, filter states, and hover/focus/active states must produce **`0px` / `0dp` horizontal and vertical shift** across sibling controls, list rows, and surrounding containers in both Android and Desktop.

- **Keep geometry fixed across mode changes.** In **Manual ↔ Auto** (`AndroidChatOptionsSheet.elyx`, `ComposerTools.kt#optionsPanel`, and `ChatOptionsModal.svelte`), keep **All** / **None** mounted and disabled/muted in place, reserve stable height for the mode hint row, and keep each skill row's leading checkbox mounted in place (checked and disabled/muted in `Auto`) instead of unmounting buttons or swapping checkboxes for unindented labels.
- **Keep selections width-stable.** Tabs, segmented controls, pills, and buttons must never reflow width on hover, focus, or selection (no active-state `font-weight` width jumps).
- **Animate genuine progressive disclosure smoothly.** Use `var(--ease)` when revealing or collapsing an expandable region, with a `prefers-reduced-motion` fallback (and `ValueAnimator.areAnimatorsEnabled()` on Android).
- **Verify zero shift on both platforms.** Check `0px` X/Y shift across state toggles in Playwright and Android `DesignSystemTest`.

## Compulsory vertical row spacing rule

Consecutive stacked interactive rows, tree items, menu options, rail items, picker/history rows, and cards with hover, focus, or selected rounded fills must maintain explicit vertical spacing — `var(--ui-row-gap)` on Desktop and `>= 2–4dp` on Android — so adjacent active and hovered pills never touch or fuse together.

- **Keep explicit vertical rhythm in Elyx boards and code.** Never stack rounded-fill interactive rows at `0px` / `0dp` gap in lists, menus, sheets, sidebars, or rails.
- **Verify daylight separation.** Confirm adjacent selected + hovered/focused items show crisp daylight between their rounded fills in both Light and Dark previews.

## Zero directional accent lines & underline indicators (hard rule)

Decorative side, top, or bottom colored accent border lines (`border-left`, `border-right`, `border-inline-start`, `border-inline-end`, `border-top`, `border-bottom` colored/thick stripes on cards, notes, callouts, banners, quotes, or active rows) and active underline bars (under rail icons, tabs, or buttons) are **STRICTLY BANNED** across Desktop, Browser overlays, Android, and Elyx.

- **Structural seams only:** `1px solid var(--line)` panel/header seams are allowed ONLY for panel geometry boundaries.
- **Approved state & semantic cues:** Express semantic color, grouping, and active states through uniform subtle neutral surfaces/tints, quiet circular status dots (`6–7px`), compact badges/pills, or the Chemical Light Green Optical Halo (spanning icon + label together in expanded rails, icon in collapsed rails, with zero underline).

## Zero OS-native dropdowns (`<select>` ban, hard rule)

Raw HTML `<select>` elements and OS-native dropdown popups are **STRICTLY BANNED** across Edzet Desktop. Every select control MUST use `$lib/ui/Select.svelte` (custom accessible listbox styled with Edzet tokens, `--ui-row-gap`, Emerald selection indicator, and viewport-aware positioning).

## Layers and imports

Build in this order. Imports point back toward the foundations. Keep dependencies acyclic and reuse exported instances, including for previews.

| Layer | Responsibility |
| --- | --- |
| [tokens](tokens/) and [resources/assets](resources/assets/) | Generated semantic colors, spacing, type, radii and copy, plus the Edzet mark and SVG glyphs. Bundled fonts live in [internal/fonts/assets](../internal/fonts/assets/). |
| [controls](controls/) | Shared primitives and their states. Use the existing exported variant before adding another. |
| [blocks](blocks/) | Compose controls into the sheet, dialog, More tools menu, import notice, workspace header and History sidebar. Keep shared sublayouts in the owning block. |
| [screens](screens/) | Arrange blocks and controls into complete screens or review boards. Use layout tokens for board dimensions and the shared rhythm for controls. |
| [flows](flows/) | Place screen and block instances together and connect them with labeled `connections`. [MobileFirstParityFlow](flows/MobileFirstParityFlow.elyx) shows the three entry points with persistent arrows. |

Use project-root imports such as `import "design/controls/SearchInput.elyx" as search`. Instantiate `search.searchInputFilter` and override only the content or sizing that the host needs. Keep `meta.code` and `meta.android` relative to the repository root. An optional `#symbol` helps readers locate an implementation. Lint checks the path, so verify the symbol separately.

## Workspace shell

[DesktopWorkspace](screens/DesktopWorkspace.elyx) shows the 1440 × 900 reference layout.

- **Zero floating workspace toolbars / floating shell panels (hard rule):** Workspace tools, utility launchers (`Controls`), `Usage`, canvas drawing tools, and browser side tools must open as docked panels or live in the Contextual Left Tool Rail — never as floating pill toolbars inside a workspace or floating `More` popovers over the canvas. (Small contextual action menus like `+ New` or `PanelLayoutMenu` and the B2 bottom document status bar are distinct from workspace tool panels.)
- **Contextual Left Tool Rail:** The left vertical rail adapts to the active workspace (Document tools, Canvas tools, Browser tools) with `Controls` anchored at the bottom.
- **Standalone `Usage` and `Controls` panels:** `Usage` is an independent dockable, stackable, and detachable panel (never glued inside Projects), and `Controls` is the dedicated dockable/detachable panel for workspace settings, devices, and panels.
- Dock History, Files, Browser, Citations, Usage and Controls inside the workspace. Never float a tool panel over the writing sheet.
- Use `dock` and `workspaceHeader` from [WorkspaceHeader.elyx](blocks/WorkspaceHeader.elyx). Align every panel at the same top coordinate and keep the bar at `rhythm.height.workspaceHeader` (44 px).
- Preserve a continuous four-sided metallic edge, including between Browser and Citations. Layer the bezel with a subtle reflection from `brand.aiGreen`, `brand.aiTeal` and `brand.aiLime`. Keep the recessed `surfaces.frame` visible around `surfaces.paper` in both appearances.

## Local workflow

From the repository root, install the frontend dependencies once with `npm ci --prefix frontend`. Put the pinned CLI on the current shell’s path.

```sh
export PATH="$PWD/frontend/node_modules/.bin:$PATH"
```

When shared values change, edit [app.css](../frontend/src/app.css) or [chatOptions.json](../frontend/src/lib/ui/chatOptions.json) and run `npm run sync:ui --prefix frontend`. This rewrites the generated Android and Elyx files. Skip regeneration for changes confined to hand-authored boards.

Normalize each edited document and check the entire project. The render script defaults to all blocks and screens and accepts explicit paths for individual boards.

```sh
elyx normalize --write design/screens/PlatformParity.elyx
elyx diagnostics
npm run lint:elyx --prefix frontend
npm run render:elyx --prefix frontend
npm run render:elyx --prefix frontend -- design/index.elyx design/flows/MobileFirstParityFlow.elyx
elyx diff --base HEAD --output agentdocs/_verify_elyx/review.html
```

Require zero errors and warnings. Inspect both theme PNGs under `agentdocs/_verify_elyx/` for clipping, overlapping labels, contrast, header alignment and visible panel edges. Keep review output local. Use `elyx .` from the root for an interactive design session. Automated verification stays headless.
