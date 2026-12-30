# Edzet Design System

The same task should look and behave the same in Edzet and Edzet Remote. Review each shared screen in both clients. Compare its hierarchy, copy, action order, selected and disabled states, focus, density, wrapping and error recovery. Keep the writing surface dominant. Use one structural edge per surface, whitespace between groups and a short shadow for elevation. Describe status with text and an icon. Reserve the accent for actions and selection.

## Foundation

Edzet uses [Bits UI](https://bits-ui.com/docs/introduction) 2.24.4 (MIT) for Svelte 5 radio groups, switches, tabs, menus and tooltips. Vite bundles the used code locally. No web fonts, CDN, hosted theme, utility compiler or network request is required. The Chat options dialog remains lazy-loaded. Use direct component imports in startup paths.

The audit found a useful theme and control scale in `frontend/src/app.css`, repeated segmented controls and search fields, and native overlays with desktop-specific focus and browser-view coordination. [Radix Colors](https://www.radix-ui.com/colors/docs/palette-composition/understanding-the-scale) provides a useful reference for surface contrast. [Open Props](https://open-props.style/) offers a broader CSS scale. Both would introduce a second palette or scale alongside Appearance. Bits UI supplies the missing interaction behavior while Edzet retains its colors, typography, native text editing and overlay hosts.

## Token layers

| Layer | Source | How to use it |
| --- | --- | --- |
| Primitives | `:root` defaults and light/dark values in `frontend/src/app.css` | Define numbers, color pairs and font stacks here. One CSS px of base geometry maps to one Android dp. Type maps to sp. |
| Semantics | `frontend/src/lib/appearance/tokens.ts`, `accent.ts` and `.app` | Appearance maps scale, density, spacing, radius and font sizes to root properties. Use `--surface`, `--elevated`, `--ink`, `--muted`, `--line`, `--fs-*`, `--r-*`, `--h-*` and `--raise-*`. Use `--accent` for text and `--accent-solid` with `--on-accent` for fills. |
| Components | `.app` aliases and `frontend/src/lib/ui/controls.css` | Consume roles such as `--ui-choice-bg`, `--ui-choice-selected`, `--ui-choice-height`, `--ui-row-padding` and `--ui-popup-shadow`. Place reusable visual decisions here. |

Mount inside `.app` and inherit its color scheme. Keep chrome English and LTR. Use logical CSS, `dir="auto"` or `bdi` for user data and LTR for code. Preserve IME, selection and copy behavior. Focus uses a tint, underline or text change. Preserve the forced-colors accessibility override. Follow [the desktop UI guide](UI.md) for full layout rules.

## Component catalog

Import from [the UI module](../frontend/src/lib/ui/index.ts). The [headless catalog](../frontend/tests/DesignSystem.svelte) shows every primitive with real Svelte bindings and snippets.

| Need | Use |
| --- | --- |
| Commands | `Button` defaults to a non-submitting button. `IconButton` requires a label and supplies a title. |
| Editing | `Input`, `SearchInput`, `Textarea` and `Select` accept a label, an associated external label or `aria-labelledby` and support `bind:value`. Use native text and selection behavior. |
| Choice | `Switch` binds a boolean. `SegmentedControl` takes a value, options and an onchange callback. Use `Tabs` with a panel snippet when switching content. Give each choice a stable string id. |
| Feedback | `Badge` for short metadata, `Banner` for a callout with optional actions, `EmptyState` for an empty collection. |
| Overlays | `Modal` and `Popover` reuse Edzet's native dialog and top-layer hosts. Use `DropdownMenu` for commands, `Tooltip` for a described icon action. Mount one Bits UI tooltip provider around the shell. Pass the surrounding direction to a menu in an RTL region. |
| Structure | `PanelHeader`, `Section`, `ListRow` and `ScrollArea`. Keep grid tracks in the inner wrapper and the height limit and scroll behavior on the outer region. |

Migrate one complete interaction at a time. Keep the caller's state, callbacks and focus return. Replace local keyboard handlers and duplicate CSS, then remove the obsolete baseline entries. See [Chat options](../frontend/src/lib/components/ChatOptionsModal.svelte), [More tools](../frontend/src/lib/popovers/MoreOptions.svelte) and [import notices](../frontend/src/lib/components/ImportNotice.svelte).

## Android parity

Run `npm run sync:ui --prefix frontend` after changing shared tokens or [Chat options labels and thresholds](../frontend/src/lib/ui/chatOptions.json). Commit the generated [Kotlin constants](../android/app/src/main/java/com/edzet/remote/EdzetUi.kt) and both Android theme color files. The generator translates CSS colors to Android ARGB, resolves shared component aliases and exports base dimensions. It rejects unsupported expressions. `lint:ui` compares the outputs on every run. Gradle can build the committed resources offline with cached dependencies.

Use the native `Palette`, `EdzetUi`, `StudioUi` and `segmentedControl` factories. Keep the same visible control geometry and add invisible hit area for 48 dp touch targets. Respect system font scaling, first-strong user text and platform keyboard navigation. Extend the generator and both test fixtures when introducing a shared role. Compare the same example data in each implementation and record any missing capabilities.

Chat options shares Manual/Auto, All/None, filtering, empty results, Sub-agents On/Off and Done. The phone currently receives skill names only. Descriptions, source badges, defaults and the skill management action remain desktop-only. Remote applies changes on Done. Desktop changes take effect immediately. The generator shares shipped defaults. Live desktop accent and Appearance overrides do not travel over the remote protocol. These differences and the remaining native screens need follow-up before claiming full parity.

## Enforcement

Run from the repository root.

| Command | Effect |
| --- | --- |
| `node frontend/scripts/sync-android-ui.mjs --check` | Verify the generated Android files without writing them. |
| `npm run lint:ui --prefix frontend` | Check generated Android files and reject new findings or stale exceptions in the baseline. The frontend job runs this through `npm run check` for desktop and Android paths on pull requests and pushes to main. |
| `npm run lint:ui --prefix frontend -- --diff` | Check changed files against HEAD, including staged and untracked work. Add `--base origin/main` for a branch comparison. |
| `npm run lint:ui --prefix frontend -- --strict` | Report all findings. Combine with `--diff` to require entire changed files to be clean. |
| `npm run lint:ui --prefix frontend -- --prune` | Remove resolved entries after a migration. This refuses to add debt. Review and commit the smaller baseline. |
| `node --test frontend/tests/designSystemLint.test.mjs` | Exercise positive and negative examples and the ratchet. |

The Svelte compiler and PostCSS inspect production templates, scoped and standalone CSS, inline declarations and style directives. Rules cover literal colors, sizes, radii, shadows, stacking, physical direction, raw selects and dialogs, segmented controls, nested cards, status dots, icon labels, focus rings and grid scrolling. The native scan checks literal colors and type sizes throughout the Remote production Kotlin tree except `EdzetUi.kt` and `Palette.kt`. CI checks sources and generated resources. Compile and run Android instrumentation separately. The baseline counts fingerprints per path and rule. Changing a selector, value or opening tag or adding another occurrence creates a new finding.

Use a single-rule exception immediately before the affected declaration or element only when the coordinate system or content requires it. For example, `/* ui-ignore logical -- x is a physical pointer coordinate */` or `<!-- ui-ignore select -- native form preview reproduces imported markup -->`. Kotlin uses the same syntax after `//`. A reason is required. Never regenerate the baseline to bypass a finding.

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

Inspect the detached native controls, dialogs, bilingual text, and Chat options states in both themes. Keep screenshots local.
