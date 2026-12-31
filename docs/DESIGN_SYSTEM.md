# Edzet Design System

Shared tasks must look and behave identically in Edzet Desktop and Edzet Remote (hierarchy, copy, action order, selected/disabled/focus/error states, density, wrapping). Keep the writing surface dominant, one structural edge per surface, whitespace between groups, short elevation shadow, text+icon status, and accent reserved for actions/selection.

## Mandatory mobile-first build order

For every new or changed shared control, block, and screen:
1. **Design in Elyx at 360 dp first** (`design/`): check Light/Dark, LTR/RTL (English/Dhivehi), long labels, focus, selection, disabled, empty, and error states.
2. **Implement Android native first** (`android/app/src/main/java/com/edzet/remote/StudioUi.kt`, `ui/`): add to the debug gallery and inspect Light/Dark screenshots before desktop work.
3. **Match Desktop/Web** (`frontend/src/lib/ui/`): same sample data, labels, action order, dimensions, states, native input behavior, and touch targets.
4. **Verify side by side in the Unified Web Parity Catalog**, fix discrepancies, refresh native captures, and note platform-specific differences explicitly.

## Hard UI invariants (Desktop + Android + Elyx)

Enforced alongside `AGENTS.md` across Desktop, Browser overlays, Android, and Elyx:

- **Zero-layout-shift (`0px`/`0dp`):** Keep secondary/row controls mounted in fixed slots and disabled in place on mode toggles (e.g. Manual ↔ Auto keeps All/None and skill checkboxes mounted & muted with stable hint height; never `display: none` / `View.GONE` or active `font-weight` width jumps). Animate genuine progressive disclosure with `var(--ease)` honoring `prefers-reduced-motion` / `ValueAnimator.areAnimatorsEnabled()`. Assert `0px` delta via Playwright `getBoundingClientRect()` and Android `DesignSystemTest`.
- **Compulsory vertical row spacing:** Consecutive interactive rows/trees/menus/rails/pickers/cards with hover/focus/selected rounded fills MUST have vertical gap (`var(--ui-row-gap)` Desktop; `>= 2–4dp` Android via `UI_ROW_GAP_COMPACT` / `UI_ROW_GAP` / `rowParams()` / `space(2..4)` / `ListView.dividerHeight = dp(2..4)`). Never stack at `0px`/`0dp` or strip in compact density; verify daylight separation visually in Light/Dark.
- **Zero directional accent lines & underline indicators:** Colored/thick `border-left/right/inline-start/inline-end/top/bottom` stripes and active underline bars are strictly banned. Only `1px solid var(--line)` (`1dp` `p.line`) structural panel/header seams are allowed; use subtle neutral tints, `6–7px` status dots, badges/pills, or the **Chemical Light Green Optical Halo** (icon + label in expanded rails, icon in collapsed rails, zero underline).
- **Zero OS-native dropdowns (`<select>` ban):** Every Desktop select MUST use `$lib/ui/Select.svelte` (lint-enforced by `lint-design-system.mjs`).

## Elyx design source

Start at [design/index.elyx](../design/index.elyx) (`elyx.json`, `elyx.collections.json`). Every default Svelte export in [frontend/src/lib/ui/index.ts](../frontend/src/lib/ui/index.ts) (including desktop-only controls) requires `design/controls/<ExportName>.elyx` with repo-relative `meta.code`, `meta.android` (where applicable), and `doc`.

```sh
export PATH="$PWD/frontend/node_modules/.bin:$PATH"
npm run sync:ui --prefix frontend
npm run lint:elyx --prefix frontend
npm run render:elyx --prefix frontend
```

- `sync:ui` regenerates Android resources and `design/tokens/` from shared CSS and `chatOptions.json`; commit regenerated outputs with source edits.
- `lint:elyx` verifies token drift, diagnostics, implementation links, **100% control coverage**, and Android manifest (errors and warnings fail).
- `render:elyx` renders Light/Dark PNGs to `agentdocs/_verify_elyx/` (accepts file paths to scope a review). Normalize edits with `elyx normalize --write <path>`; generate visual diffs with `elyx diff --base HEAD --context appearance=<light|dark> --output agentdocs/_verify_elyx/<light|dark>.html`. Keep automated checks headless.

## Desktop shell and panel invariants

Reference: [DesktopWorkspace.elyx](../design/screens/DesktopWorkspace.elyx).

- **Docked tools only (zero floating workspace toolbars):** Workspace tools, `Controls`, `Usage`, canvas drawing tools, and browser side tools open as docked panels or live in the Contextual Left Tool Rail — never floating pill toolbars or `More` popovers over the canvas (excluding small contextual menus like `+ New`/`PanelLayoutMenu` and B2 bottom status bar).
- **Contextual Left Tool Rail & standalone `Usage` / `Controls`:** Left rail adapts to Document/Canvas/Browser with `Controls` anchored at bottom. `Usage` (never inside Projects) and `Controls` are standalone dockable/stackable/detachable panels. History/Export/Appearance share the tool slot; Browser/Citations dock beside the document.
- **Header alignment & chrome:** Align all docked headers with `--h-workspace-header` (44px / `height.workspaceHeader`); secondary toolbars/filters go below. Place one `<PanelFrame />` (`frontend/src/lib/ui/PanelFrame.svelte`) inside each positioned panel (incl. Browser); one event-driven WebGL2 context (`chromeShader.ts`) paints brushed header/rail reflections with CSS/reduced-motion/forced-colors fallbacks.
- **Rails & Projects tree:** Both rails indicate active panels with the Chemical Light Green Optical Halo (zero underline/side stripe). Projects is a flat collapsible IDE-style folder tree (root row, disclosure chevron, indented children with vertical guides; no cards) with **Edzet**, **Assets**, and **All** filters scoped to the active project.

## Unified Web Parity Catalog and Android Gallery

Use the isolated headless emulator setup in `android/README.md` (section "Headless developer checks") with `ANDROID_SERIAL` set and debug + androidTest APKs installed. Launch the debug gallery with `adb shell am start -n com.edzet.remote/.DesignSystemGalleryActivity`.

| Command (from repo root) | Result |
| --- | --- |
| `npm run sync:android-shots --prefix frontend` | Runs `ComponentCatalogShotsTest`, validates both themes, writes PNGs + `frontend/catalog/android/manifest.json`. |
| `npm run ui:catalog --prefix frontend` | Starts standalone Vite catalog (`frontend/catalog/CatalogApp.svelte`; Parity/Mobile/Desktop views). |
| `npm run build:catalog --prefix frontend` | Builds standalone catalog to ignored `frontend/dist-catalog/`. |

In Parity view, compare the 360 dp native snapshot (3×) against the live Svelte component across themes, accents, sizes, density, and RTL. Every native entry must reference existing Light and Dark local PNGs; desktop-only entries may omit native snapshots.

## Foundation & token layers

Edzet uses local Bits UI 2.24.4 (MIT) for Svelte 5 radio groups, switches, tabs, menus, and tooltips (no CDN/web fonts/utility compiler). Lazy-load Chat options; use direct component imports on startup paths. Default Desktop icons are **Linear** Solar (configurable in Appearance → Icon style: Linear, Line Duotone, Bold Duotone, Bold).

| Layer | Source | Usage |
| --- | --- | --- |
| Primitives | `:root` in `frontend/src/app.css` | Base numbers, color pairs, fonts (1 CSS px = 1 Android dp; type = sp). |
| Semantics | `frontend/src/lib/appearance/{tokens,accent}.ts`, `.app` | `--surface`, `--elevated`, `--ink`, `--muted`, `--line`, `--fs-*`, `--r-*`, `--h-*`, `--raise-*`, `--accent` (text), `--accent-solid` + `--on-accent` (fills). |
| Components | `.app` aliases, `frontend/src/lib/ui/controls.css` | `--ui-choice-bg`, `--ui-choice-selected`, `--ui-choice-height`, `--ui-row-padding`, `--ui-row-gap`, `--ui-popup-shadow`. |

Mount inside `.app`, keep chrome English/LTR, use logical CSS and `dir="auto"`/`bdi` for user data (LTR for code), preserve IME/selection/forced-colors, and use uniform tint/text focus (no underline bars). See [Desktop UI guide](UI.md).

## Component catalog (`frontend/src/lib/ui/index.ts`)

Import individual files on startup/overlay/SSR paths. Headless fixture: `frontend/tests/DesignSystem.svelte`.

| Need | Use |
| --- | --- |
| Commands | `Button` (default secondary non-submit; `variant="plain"` custom), `IconButton` (requires label). |
| Editing | `Input` (also numbers/dates/datetimes), `SearchInput`, `Textarea`, `Select` (options/groups/children; use children for numeric values) with `bind:value` + accessible label. |
| Choices | `Checkbox` (`bind:checked`, `bind:indeterminate`), `Radio` (`name`, `bind:group`), `Switch`, `SegmentedControl`, `Tabs` (stable string IDs). |
| Specialized | `Slider`, `ColorInput`, `FileInput`. |
| Feedback | `Badge`, `Banner`, `EmptyState`. |
| Overlays | `Modal`, `Popover`, `DropdownMenu` (pass direction in RTL), `Tooltip` (one shell Bits UI provider). |
| Structure | `PanelFrame`, `PanelHeader`, `Section`, `ListRow`, `ScrollArea` (grid tracks inside inner wrapper, height/scroll on outer). |

Use `bind:ref` for focus restoration/file pickers; scope overrides under a local parent (`.toolbar :global(.ui-button)`).

## Android parity

Run `npm run sync:ui --prefix frontend` after changing shared tokens or `frontend/src/lib/ui/chatOptions.json` and commit generated `EdzetUi.kt` + Android theme color files (`lint:ui` checks drift; Gradle builds offline).

Use `Palette`, `EdzetUi`, `StudioUi.kt`, and `ui/`: `StudioUi.button` (`ButtonKind`), `Toolbar.action`, `segmentedControl`, `StudioUi.studioInput` (unboxed `EditText`, first-strong dir, 48 dp min height; `singleLine = true` for search; `field()` for styled), and `studioDialog(context)`. Keep visible geometry matched with invisible 48 dp hit targets, font scaling, first-strong text, and keyboard nav.

Known Remote vs Desktop diffs: Chat options shares Manual/Auto, All/None, filter, empty state, Sub-agents, Done; Remote receives skill names only (descriptions/badges/defaults/manage stay desktop-only), applies on Done (Desktop immediate), and uses shipped defaults (no live desktop accent/Appearance sync).

## Enforcement

Keep `frontend/scripts/design-system-baseline.json` empty (zero exceptions for `control`, `select`, `android-control`). `npm run check --prefix frontend` runs `lint:ui`, `lint:elyx`, and `svelte-check`.

| Command (from repo root) | Effect |
| --- | --- |
| `node frontend/scripts/sync-android-ui.mjs --check` | Check generated Android files without writing. |
| `npm run lint:ui --prefix frontend` | Check Android sync + reject new findings or stale baseline entries (`--diff`, `--base origin/main`, `--strict`, `--prune`). |
| `node --test frontend/tests/designSystemLint.test.mjs` | Test lint rules and ratchet. |
| `node --test frontend/tests/elyxSync.test.mjs` | Test generated tokens, links, 100% coverage, and Android PNG checks. |

Lint rules check literal colors/sizes/radii/shadows/stacking, physical direction, segmented controls, nested cards, status dots, icon labels, focus rings, grid scrolling, plus:
- `control`: native `button`/`input`/`textarea` restricted to `src/lib/ui/`, `dialog` to `components/Modal.svelte`.
- `select`: bans raw `<select>` across `frontend/src/**/*.svelte` (use `$lib/ui/Select.svelte`).
- `accent-border`: bans directional borders `>= 2px` (allows `1px` seams and markdown `blockquote`).
- `android-control`: enforces `StudioUi.kt`/`StudioType.kt`/`ui/` factory usage in Android production Kotlin.

Use inline `/* ui-ignore <rule> -- <reason> */` (or `// ui-ignore ...` in Kotlin) only when coordinates/content genuinely require it.

## Headless verification

Desktop (`frontend/`):

```sh
npm install --prefix node_modules/.verify playwright-core@1.66.1
node_modules/.verify/node_modules/.bin/playwright-core install chromium
NODE_PATH="$PWD/node_modules/.verify/node_modules" node --test tests/designSystem.mjs
```

Inspect PNGs in `agentdocs/_verify_design_system/desktop/` (both themes, 390/1024 px, LTR/RTL, custom appearance, keyboard, menus, dialogs).

Android (isolated headless emulator per `android/README.md`, `ANDROID_SERIAL` set):

```sh
adb shell am instrument -w -e class com.edzet.remote.DesignSystemTest,com.edzet.remote.SystemControlsTest com.edzet.remote.test/androidx.test.runner.AndroidJUnitRunner
out=agentdocs/_verify_design_system/android && mkdir -p "$out"
for file in $(adb shell run-as com.edzet.remote find files -name '*.png' | tr -d '\r' | grep -E 'files/(component-shots/options-|system-)'); do
  adb exec-out run-as com.edzet.remote cat "$file" > "$out/${file##*/}"
done
```

Keep temporary screenshots under `agentdocs/` local; commit catalog PNGs + manifest when updating shared native examples.
