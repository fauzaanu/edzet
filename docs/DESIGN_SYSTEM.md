# Edzet Design System

The same task should look and behave the same in Edzet and Edzet Remote. Review each shared screen in both clients. Compare its hierarchy, copy, action order, selected and disabled states, focus, density, wrapping and error recovery. Keep the writing surface dominant. Use one structural edge per surface, whitespace between groups and a short shadow for elevation. Describe status with text and an icon. Reserve the accent for actions and selection.

## Mandatory mobile-first build order

Follow these steps for every new or changed shared control, block and screen.

1. **Design in Elyx at phone width first.** Start in [design/](../design/) at 360 dp. Check Light and Dark, English and Dhivehi, long labels, keyboard focus, selection, disabled states and empty or error states where relevant.
2. **Implement Android native first.** Use [StudioUi.kt](../android/app/src/main/java/com/edzet/remote/StudioUi.kt) and [ui/](../android/app/src/main/java/com/edzet/remote/ui/). Add the example to the debug gallery. Capture and inspect a Light and a Dark screenshot for each component before starting desktop work.
3. **Match Desktop/Web to the reviewed Android component.** Use [the Svelte UI library](../frontend/src/lib/ui/) with the same sample data, labels, action order, dimensions and states. Preserve native input behavior and accessible touch targets.
4. **Verify side by side in the Unified Web Parity Catalog.** Compare both appearances at default settings, then exercise the live controls. Fix discrepancies in the design and implementations and refresh changed native captures. Record platform-specific behavior explicitly.

## Zero-Layout-Shift Interaction Rule (Hard Rule)

Interactive mode toggles, radio/segmented controls, tabs, filter states, and hover/focus/active states must **never** cause sibling controls, list rows, or surrounding containers to shift horizontally or vertically (**`0px` / `0dp` shift**).

- **Do keep controls mounted in fixed slots and disable them in place.** When a mode makes secondary actions or row controls read-only, keep them mounted with the exact same geometry and communicate inactivity through disabled/muted styling. For example, switching **Manual ↔ Auto** in Chat options (both desktop Svelte and Android `optionsPanel`) keeps **All** / **None** mounted and disabled in place, reserves stable height for the mode hint row, and keeps each skill row's leading checkbox mounted in place (checked and disabled/muted in `Auto`) instead of unmounting buttons or swapping checkboxes for unindented text rows.
- **Do keep tabs, segmented controls, pills, and buttons width-stable.** Never change `font-weight`, padding, or border width on hover, focus, or selection in a way that causes label or sibling reflow.
- **Do animate genuinely necessary progressive disclosure smoothly.** When a panel, drawer, or expandable section truly needs to reveal or hide content, transition it smoothly with `var(--ease)` and honor `prefers-reduced-motion` (and `ValueAnimator.areAnimatorsEnabled()` on Android).
- **Don't** unmount secondary action buttons (`display: none` / `View.GONE`), collapse header or hint row heights, swap leading checkbox/icon slots for plain text, or let hover/active styling nudge neighbors.
- **Verify `0px` shift automatically.** Assert `0px` horizontal and vertical bounding-box delta across toggled states in Playwright (`getBoundingClientRect()`) and Android instrumentation tests (`DesignSystemTest`).

## Compulsory Vertical Row Spacing Rule (Hard Rule)

Consecutive stacked interactive rows, tree items, menu options, rail items, list/picker/history rows, and cards with hover, focus, pressed, or selected rounded fills must **always** have explicit vertical spacing so adjacent active and hovered pills never touch or fuse together.

- **Desktop/Web:** Use `var(--ui-row-gap)` for vertical `gap` / `row-gap` between consecutive interactive rows in lists, file trees, dropdown/context menus, popovers, modal option lists, side rails, and pickers.
- **Android Native:** Use explicit `>= 2–4dp` vertical separation (`UI_ROW_GAP_COMPACT` / `UI_ROW_GAP` via `rowParams()`, `space(2..4)`, `ListView.dividerHeight = dp(2..4)`, or vertical margins around hairline dividers) between every consecutive stacked interactive row, menu item, sheet option, or rail destination.
- **Don't** stack rounded-fill interactive rows at `0px` / `0dp` gap, rely on a flush `0px` edge or unpadded `1dp` divider when hover/selected fills abut, or collapse row spacing in compact density modes.
- **Verify daylight separation visually.** Check adjacent selected + hovered/focused items in both Light and Dark themes (Desktop Playwright and Android captures) to confirm crisp daylight separation between their rounded pills.

## Zero Directional Accent Lines & Underline Indicators (Hard Rule)

Decorative side, top, or bottom colored accent border lines (`border-left`, `border-right`, `border-inline-start`, `border-inline-end`, `border-top`, `border-bottom` colored/thick stripes on cards, notes, callouts, banners, quotes, or active rows) and active underline bars (under rail icons, tabs, or buttons) are **STRICTLY BANNED** across Desktop, Browser overlays, Android, and Elyx.

- **Allowed structural seams only:** `1px solid var(--line)` (or Android `1dp` `p.line`) panel/header seams are allowed **only** for panel geometry boundaries.
- **Approved state & semantic treatments:** Express semantic color, grouping, and active states through uniform subtle neutral surfaces/tints, quiet circular status dots (`6–7px`), compact badges/pills, or the **Chemical Light Green Optical Halo** (spanning icon + label together in expanded rails, icon in collapsed rails, with zero underline).
- **Don't** add colored left/right/top/bottom accent stripes on cards, notes, callouts, blockquotes, banners, or active rows, and never draw active underline bars under rail icons, sheet/mode tabs, or buttons.

## Zero OS-Native Dropdowns (`<select>` Ban, Hard Rule)

Raw HTML `<select>` elements and OS-native dropdown popups are **STRICTLY BANNED** across Edzet Desktop.

- **Always use `$lib/ui/Select.svelte`:** Every select control MUST use `$lib/ui/Select.svelte` (custom accessible listbox styled with Edzet tokens, `--ui-row-gap`, Emerald selection indicator, and viewport-aware positioning).
- **Lint-enforced:** `lint-design-system.mjs` rejects any `<select>` element anywhere under `frontend/src/**/*.svelte`.

## Elyx design source

Start with [the design index](../design/index.elyx). Compose controls into blocks, blocks into screens and screens into flows. [elyx.json](../elyx.json) sets project roots, local fonts, assets, color space and exports. [elyx.collections.json](../elyx.collections.json) organizes the corresponding folders and icons in the editor.

Every default Svelte component re-exported by [the public UI module](../frontend/src/lib/ui/index.ts) needs a matching `design/controls/<ExportName>.elyx`, including desktop-only components. Link the implementation with `meta.code` and its native counterpart with `meta.android` where applicable. Use repository-relative paths and an optional `#symbol`. Document layout and behavior in `doc`.

Run the following from the repository root after installing frontend dependencies. The local CLI is available on the shell path after the first command.

```sh
export PATH="$PWD/frontend/node_modules/.bin:$PATH"
npm run sync:ui --prefix frontend
npm run lint:elyx --prefix frontend
npm run render:elyx --prefix frontend
```

- `sync:ui` regenerates Android resources and [Elyx tokens](../design/tokens/) from the shared CSS and Chat options copy. Change the sources and include regenerated files with the change. Hand-authored controls, blocks and screens stay in their own folders.
- `lint:elyx` checks generated token drift, diagnostics, implementation links, **100% control coverage** and the Android manifest when present. The old `--require-coverage` flag is optional. Both errors and warnings fail lint.
- `render:elyx` renders all screens and blocks in Light and Dark. To review a specific control and its host, run `npm run render:elyx --prefix frontend -- design/controls/PanelFrame.elyx design/screens/DesktopWorkspace.elyx`. Inspect both PNGs for each file under `agentdocs/_verify_elyx/`.

Normalize edited designs with `elyx normalize --write design/controls/PanelFrame.elyx`, substituting each changed path. For a visual Git diff, run `elyx diff --base HEAD --context appearance=light --output agentdocs/_verify_elyx/light.html` after rendering. Repeat with `appearance=dark` and `dark.html`. The working tree is the comparison target unless you specify `--head <ref>`. For interactive design work with the matching desktop app installed, open the project with `elyx .`. Keep automated verification headless.

## Desktop shell and panel invariants

Use [DesktopWorkspace.elyx](../design/screens/DesktopWorkspace.elyx) as the reference for the docked layout.

- **Zero floating workspace toolbars / floating shell panels (hard rule):** Workspace tools, utility launchers (`Controls`), `Usage`, canvas drawing tools, and browser side tools must open as docked panels or live in the Contextual Left Tool Rail — never as floating pill toolbars inside a workspace or floating `More` popovers over the canvas. (Small contextual action menus such as `+ New` or `PanelLayoutMenu` and the B2 bottom document status bar are distinct from workspace tool panels.)
- **Contextual Left Tool Rail:** The left vertical rail adapts to the active workspace (Document tools, Canvas tools, Browser tools) with `Controls` anchored at the bottom.
- **Standalone `Usage` and `Controls` panels:** `Usage` is an independent dockable, stackable, and detachable panel (never glued inside Projects), and `Controls` is the dedicated dockable/detachable panel for workspace settings, devices, and panels.
- Rail tools always open as docked sidebars. History, Export and Appearance share the tool slot. Browser and Citations dock beside the document. Never float a rail panel above the writing surface.
- Align the tops and bottom rules of Projects, History, Document, Browser, Citations and every other docked header. Use `--h-workspace-header` (44px) and its Elyx counterpart `height.workspaceHeader`. Put secondary toolbars and filters below that line.
- Place one [`<PanelFrame />`](../frontend/src/lib/ui/PanelFrame.svelte) inside each positioned panel, including Browser. The pointer-transparent overlay covers all four edges without changing layout. The 1px seam and inset top highlight stay neutral. One [event-driven WebGL2 context](../frontend/src/lib/ui/chromeShader.ts) paints a shared brushed reflection for the 44px headers and rail tops. CSS layers it behind the controls over silver or graphite, brightens the diffuse Chemical Light reflection on hover or focus and supplies the fallback for reduced motion or unavailable WebGL. Forced colors use the system border.
- On **both rails**, express open/active panel buttons with the Chemical Light Green Optical Halo (spanning icon + label together in expanded rails, centered on the icon in collapsed rails) with **zero underline bars** and **zero thin side indicators**.
- Projects is a collapsible IDE-style folder tree. Give each project a flat root row, a disclosure chevron and indented children with vertical guides. Keep the clickable **Edzet**, **Assets** and **All** filters above the tree and scoped to the active project. Do not wrap projects in cards.

## Unified Interactive Web Parity Catalog and Android Gallery

Use [the isolated Android setup](../android/README.md#headless-developer-checks) with the debug and androidTest APKs installed on a dedicated headless emulator. Set `ANDROID_SERIAL` to that emulator. The debug-only [DesignSystemGalleryActivity](../android/app/src/debug/java/com/edzet/remote/DesignSystemGalleryActivity.kt) offers Light/Dark and English/Bilingual switches. Launch it explicitly on that emulator with `adb shell am start -n com.edzet.remote/.DesignSystemGalleryActivity`.

| Command from the repository root | Result |
| --- | --- |
| `npm run sync:android-shots --prefix frontend` | Runs [ComponentCatalogShotsTest](../android/app/src/androidTest/java/com/edzet/remote/ComponentCatalogShotsTest.kt), validates both themes and writes the per-component PNGs and [manifest](../frontend/catalog/android/manifest.json) under `frontend/catalog/android/`. |
| `npm run ui:catalog --prefix frontend` | Starts the standalone [Vite catalog](../frontend/catalog/CatalogApp.svelte). Use the printed local URL and select Parity, Mobile or Desktop. |
| `npm run build:catalog --prefix frontend` | Builds the standalone site into the ignored `frontend/dist-catalog/` directory, separate from the desktop bundle. |

The catalog groups complete panels under **High-level blocks**. Select a block to exercise the live example. Follow **Composed of** to inspect a control, or **Source & spec** to view the Elyx, Android and Svelte sources. The catalog uses local sample documents and conversations.

In Parity view, compare the **360 dp native snapshot** (captured at 3×) with the **live Svelte example**. Changing the theme selects the corresponding PNG. Props, accent, size, density and RTL controls exercise the web example. Verify native interaction and font scaling on Android. Use the parity matrix to check coverage and **Copy link** to reproduce a review state. A desktop-only entry can lack a native example. Every native entry must point to an existing local PNG for each theme.

## Foundation

Edzet uses [Bits UI](https://bits-ui.com/docs/introduction) 2.24.4 (MIT) for Svelte 5 radio groups, switches, tabs, menus and tooltips. Vite bundles the used code locally. No web fonts, CDN, hosted theme, utility compiler or network request is required. The Chat options dialog remains lazy-loaded. Use direct component imports in startup paths.

Desktop uses **Linear** Solar icons by default. In **Appearance → Icon style**, choose Linear, Line Duotone, Bold Duotone or Bold. Edzet remembers the selection across sessions. Resetting Appearance restores Linear.

## Token layers

| Layer | Source | How to use it |
| --- | --- | --- |
| Primitives | `:root` defaults and light/dark values in `frontend/src/app.css` | Define numbers, color pairs and font stacks here. One CSS px of base geometry maps to one Android dp. Type maps to sp. |
| Semantics | `frontend/src/lib/appearance/tokens.ts`, `accent.ts` and `.app` | Appearance maps scale, density, spacing, radius and font sizes to root properties. Use `--surface`, `--elevated`, `--ink`, `--muted`, `--line`, `--fs-*`, `--r-*`, `--h-*` and `--raise-*`. Use `--accent` for text and `--accent-solid` with `--on-accent` for fills. |
| Components | `.app` aliases and `frontend/src/lib/ui/controls.css` | Consume roles such as `--ui-choice-bg`, `--ui-choice-selected`, `--ui-choice-height`, `--ui-row-padding` and `--ui-popup-shadow`. Place reusable visual decisions here. |

Mount inside `.app` and inherit its color scheme. Keep chrome English and LTR. Use logical CSS, `dir="auto"` or `bdi` for user data and LTR for code. Preserve IME, selection and copy behavior. Focus uses a uniform surface tint or text change (never an active underline bar). Preserve the forced-colors accessibility override. Follow [the desktop UI guide](UI.md) for full layout rules.

## Component catalog

See [the UI module](../frontend/src/lib/ui/index.ts) for the public exports. Import individual Svelte files in startup paths, overlay hosts and server-rendered components to avoid loading unrelated controls. The [headless catalog](../frontend/tests/DesignSystem.svelte) shows every primitive with real Svelte bindings and snippets.

| Need | Use |
| --- | --- |
| Commands | `Button` defaults to a non-submitting secondary button. Use `variant="plain"` for custom geometry. `IconButton` requires a label and uses it as the default title. |
| Editing | `Input`, `SearchInput`, `Textarea` and `Select` accept a label, an associated external label or `aria-labelledby` and support `bind:value`. Use `Input` for numbers, dates and local date-times too. `Select` accepts options, groups or native option children. Use children for numeric values. |
| Native choices | Bind `Checkbox` with `bind:checked` and optionally `bind:indeterminate`. Give related `Radio` controls the same name and bind their shared value with `bind:group`. |
| Specialized inputs | Bind `Slider` to a number and `ColorInput` to a color string with `bind:value`. Use `FileInput` with `bind:files` or a native change handler. |
| Choice | `Switch` binds a boolean. `SegmentedControl` takes a value, options and an onchange callback. Use `Tabs` with a panel snippet when switching content. Give each choice a stable string id. |
| Feedback | `Badge` for short metadata, `Banner` for a callout with optional actions, `EmptyState` for an empty collection. |
| Overlays | `Modal` and `Popover` reuse Edzet's native dialog and top-layer hosts. Use `DropdownMenu` for commands, `Tooltip` for a described icon action. Mount one Bits UI tooltip provider around the shell. Pass the surrounding direction to a menu in an RTL region. |
| Structure | `PanelFrame` draws the dock boundary. Place it alongside the panel content. Use `PanelHeader`, `Section`, `ListRow` and `ScrollArea` for the content. Keep grid tracks in the inner wrapper and the height limit and scroll behavior on the outer region. |

Use `bind:ref` for the underlying button or form element when restoring focus or opening a native file picker. Preserve the caller's state and callbacks. Scope any additional styling under a local parent, as in `.toolbar :global(.ui-button)`. See [Chat options](../frontend/src/lib/components/ChatOptionsModal.svelte), [More tools](../frontend/src/lib/popovers/MoreOptions.svelte) and [import notices](../frontend/src/lib/components/ImportNotice.svelte).

## Android parity

Run `npm run sync:ui --prefix frontend` after changing shared tokens or [Chat options labels and thresholds](../frontend/src/lib/ui/chatOptions.json). Commit the generated [Kotlin constants](../android/app/src/main/java/com/edzet/remote/EdzetUi.kt) and both Android theme color files. The generator translates CSS colors to Android ARGB, resolves shared component aliases and exports base dimensions. It rejects unsupported expressions. `lint:ui` compares the outputs on every run. Gradle can build the committed resources offline with cached dependencies.

Use `Palette` and `EdzetUi` for colors and dimensions. Build native controls with [StudioUi](../android/app/src/main/java/com/edzet/remote/StudioUi.kt) and the shared `ui/` components.

| Need | Use |
| --- | --- |
| Actions and choices | `StudioUi.button` with a `ButtonKind`, `Toolbar.action` for toolbar commands and `segmentedControl` for an exclusive choice. |
| Text entry | `StudioUi.studioInput(placeholder, …)` creates an unboxed `EditText` with first-strong text direction, themed colors, a 48 dp minimum height and IME defaults. Set `singleLine = true` for search or use `field(placeholder)` for a styled field. |
| Dialogs | `studioDialog(context)` returns the shared native alert builder. Supply the title, content, actions and dismissal behavior at the call site. |

Keep the same visible control geometry and add invisible hit area for 48 dp touch targets. Respect system font scaling, first-strong user text and platform keyboard navigation. Extend the generator and both test fixtures when introducing a shared role. Compare the same example data in each implementation and record any missing capabilities.

Chat options shares Manual/Auto, All/None, filtering, empty results, Sub-agents On/Off and Done. The phone currently receives skill names only. Descriptions, source badges, defaults and the skill management action remain desktop-only. Remote applies changes on Done. Desktop changes take effect immediately. The generator shares shipped defaults. Live desktop accent and Appearance overrides do not travel over the remote protocol. These feature differences remain after the control migration.

## Enforcement

Keep the [UI lint baseline](../frontend/scripts/design-system-baseline.json) empty. Production sources have no exceptions for `control`, `select` or `android-control`. The frontend `check` script runs both UI and Elyx lint before Svelte checks.

Run from the repository root.

| Command | Effect |
| --- | --- |
| `node frontend/scripts/sync-android-ui.mjs --check` | Verify the generated Android files without writing them. |
| `npm run lint:ui --prefix frontend` | Check generated Android files and reject new findings or stale exceptions in the baseline. The frontend job runs this through `npm run check` for desktop and Android paths on pull requests and pushes to main. |
| `npm run lint:ui --prefix frontend -- --diff` | Check changed files against HEAD, including staged and untracked work. Add `--base origin/main` for a branch comparison. |
| `npm run lint:ui --prefix frontend -- --strict` | Reject all findings regardless of the baseline. Combine with `--diff` to require entire changed files to be clean. |
| `npm run lint:ui --prefix frontend -- --prune` | Remove resolved entries only. This command cannot add findings. |
| `node --test frontend/tests/designSystemLint.test.mjs` | Exercise positive and negative examples and the ratchet. |
| `node --test frontend/tests/elyxSync.test.mjs` | Test generated tokens, source links, default coverage enforcement and Android PNG checks. |

The Svelte compiler and PostCSS inspect production templates, scoped and standalone CSS, inline declarations and style directives. Rules cover literal colors, sizes, radii, shadows, stacking, physical direction, segmented controls, nested cards, status dots, icon labels, focus rings and grid scrolling. The native scan checks literal colors and type sizes throughout the Remote production Kotlin tree except `EdzetUi.kt` and `Palette.kt`.

- `control` restricts native Svelte `button`, `input` and `textarea` elements to `src/lib/ui/` and native `dialog` to `components/Modal.svelte`.
- `select` bans raw HTML `<select>` elements everywhere under `frontend/src/**/*.svelte`; every select control must use the custom accessible listbox in `$lib/ui/Select.svelte`.
- `accent-border` bans decorative directional borders with thickness `>= 2px` (`border-left`, `border-right`, `border-inline-start`, `border-inline-end`, `border-top`, `border-bottom`, `border-block-start`, `border-block-end`), allowing `1px` structural seams and markdown prose `blockquote`.
- `android-control` checks direct construction of buttons, text inputs, switches, checkboxes, radio buttons, spinners and alert dialogs or builders. The shared factory layer lives in `StudioUi.kt`, `StudioType.kt` and `ui/`.

Use a single-rule exception immediately before the affected declaration or element only when the coordinate system or content requires it. For example, `/* ui-ignore logical -- x is a physical pointer coordinate */`. Kotlin uses the same syntax after `//`. A reason is required. Existing exceptions cover document and chart colors, physical coordinates and exported recording corners. Use shared controls for new interactions.

Static checks cannot resolve arbitrary runtime expressions, the full CSS cascade, accessible names supplied by a caller, or visual equivalence. Keep the visual checks below alongside lint.

## Headless verification

From `frontend`, with Playwright Core and its matching Chromium installed, run `node --test tests/designSystem.mjs`. For an isolated local installation use the following commands.

```sh
npm install --prefix node_modules/.verify playwright-core@1.66.1
node_modules/.verify/node_modules/.bin/playwright-core install chromium
NODE_PATH="$PWD/node_modules/.verify/node_modules" node --test tests/designSystem.mjs
```

The fixture blocks external requests and uses an in-memory desktop transport. Inspect every PNG in `agentdocs/_verify_design_system/desktop/` for both themes, 390 and 1024 px widths, LTR and RTL content, custom appearance, keyboard states, menus and dialogs.

For native review use [the isolated Android setup](../android/README.md#headless-developer-checks). With both APKs installed on the dedicated headless emulator and `ANDROID_SERIAL` set, run the following from the root.

```sh
adb shell am instrument -w -e class com.edzet.remote.DesignSystemTest,com.edzet.remote.SystemControlsTest com.edzet.remote.test/androidx.test.runner.AndroidJUnitRunner
out=agentdocs/_verify_design_system/android
mkdir -p "$out"
for file in $(adb shell run-as com.edzet.remote find files -name '*.png' | tr -d '\r' | grep -E 'files/(component-shots/options-|system-)')
do
  adb exec-out run-as com.edzet.remote cat "$file" > "$out/${file##*/}"
done
```

Inspect the detached native controls, dialogs, bilingual text and Chat options states in both themes. Keep temporary review screenshots under `agentdocs/` local. Include the catalog PNGs and manifest together when updating the shared native examples.
