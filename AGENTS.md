# Edzet project instructions

**Product name (hard rule):** the name is "Edzet" (domain `edzet.com`) in UI copy, docs, code identifiers, prompts, tests, packaging, and file names. Lowercase identifiers such as `edzet_*` stay lowercase. Earlier names survive only in compatibility fallbacks for existing user data (`internal/legacy`, `frontend/src/lib/legacy.ts`, and their tests).

**Stack:** Electron, Go, SQLite (WAL), Svelte 5, and Vite. Offline-first AI document studio powered by Markdown `.edzet` files, focused on Dhivehi (Thaana) with English support. AI runs through local CLI harnesses using existing user logins and AI provider plugins (such as the bundled `openrouter` plugin).

## Maintainer vs. contributor mode

Before starting work, check for a local, gitignored `FACTORY.md` in the repository root. Inside a linked git worktree, check the main worktree root instead: `$(dirname "$(git rev-parse --git-common-dir)")/FACTORY.md`.

- **`FACTORY.md` exists (Maintainer mode):** Read and follow it in addition to this file. Never commit or push `FACTORY.md` or underscore-prefixed paths under `agentdocs/` (`agentdocs/_*`, `agentdocs/**/_*`).
- **`FACTORY.md` does not exist (Contributor mode):** Follow this file, [CONTRIBUTING.md](CONTRIBUTING.md), and [PLAN.md](PLAN.md). Work on normal branches and pull requests; do not bump release versions, create release tags, or modify release/maintainer workflows unless asked.

## Universal invariants

- **Local macOS builds & pre-push verification:** GitHub Actions runs Linux and Windows only (no hosted macOS runners). Run local Go tests (`go test ./cmd/... ./internal/...`) and `make build` from the repository root before pushing or releasing from macOS so `release/Edzet.app` is built, signed, verified, and ready for the next launch before changes ship. Keep local edits in the build unless the user specifies a different revision. Leave running instances alone. Use `make package-macos` for a disk image and `make release-macos` to upload macOS release assets.
- **Strictly headless verification:** Never launch visible macOS GUI windows, native WebKit smoke-test apps, Finder windows, or `open` commands during automated tests or verification.
- **Mandatory UI screenshot check:** Any UI, layout, popover, modal, or CSS change MUST be rendered headlessly (e.g., headless Chromium/Playwright) and visually verified by inspecting screenshots of every affected state before reporting done or committing. Save temporary screenshots under `agentdocs/`.
- **Zero-layout-shift UI invariant (hard rule):** Interactive mode toggles, radio/segmented controls, filter states, and hover/active states must NEVER cause sibling controls, list rows, or surrounding containers to shift horizontally or vertically (`0px` shift). Keep geometry stable with fixed slots, disabled-in-place controls (never unmounting secondary buttons or swapping leading checkboxes for unindented labels), and no active-state `font-weight` width jumps. Animate any genuinely necessary progressive disclosure smoothly with `var(--ease)`, respecting `prefers-reduced-motion`.
- **Compulsory vertical row spacing invariant (hard rule):** Consecutive stacked interactive rows, tree items, menu options, rail items, picker/history rows, and cards with hover, focus, or selected rounded fills MUST have explicit vertical spacing (`var(--ui-row-gap)` on Desktop, `>= 2–4dp` on Android) so adjacent active, focused, or hovered pills never touch or fuse together. Never stack interactive rounded-fill rows at `0px` / `0dp` gap.
- **Zero directional accent lines & underline indicators (hard rule):** Decorative side, top, or bottom colored accent border lines (`border-left`, `border-right`, `border-inline-start`, `border-inline-end`, `border-top`, `border-bottom` colored/thick stripes on cards, notes, callouts, banners, or active rows) and active underline bars (under rail icons, tabs, or buttons) are **STRICTLY BANNED** across Desktop, Browser overlays, Android, and Elyx. Structural `1px solid var(--line)` panel/header seams are allowed ONLY for panel geometry boundaries; semantic color, grouping, and active states MUST be expressed through uniform subtle neutral surfaces/tints, quiet circular status dots (`6–7px`), compact badges/pills, or the Chemical Light Green Optical Halo (spanning icon + label together in expanded rails, icon in collapsed rails, with zero underline).
- **Zero OS-native dropdowns (`<select>` ban, hard rule):** Raw HTML `<select>` elements and OS-native dropdown popups are **STRICTLY BANNED** across Edzet Desktop. Every select control MUST use `$lib/ui/Select.svelte` (custom accessible listbox styled with Edzet tokens, `--ui-row-gap`, Emerald selection indicator, and viewport-aware positioning).
- **Zero floating workspace toolbars / floating shell panels (hard rule):** Workspace tools, utility launchers (`Controls`), `Usage`, canvas drawing tools, and browser side tools MUST open as docked panels or live in the Contextual Left Tool Rail — NEVER as floating pill toolbars inside a workspace or floating `More` popovers over the canvas. (Small contextual action menus like `+ New` or `PanelLayoutMenu` and the B2 bottom document status bar are distinct from workspace tool panels.)
- **Contextual Left Tool Rail & standalone `Usage` / `Controls` panels:** The left vertical rail adapts to the active workspace (Document tools, Canvas tools, Browser tools) with `Controls` anchored at the bottom. `Usage` is an independent dockable/stackable/detachable panel (never glued inside Projects), and `Controls` is the dedicated dockable panel for workspace settings, devices, and panels.
- **Credential & secret hygiene:** Use only locally installed CLI logins or credentials explicitly designated for Edzet. Never read, borrow, copy, or print secrets/tokens from other projects, logs, URLs, arguments, IPC events, or `localStorage`.
- **Git hygiene:** Push to a Git remote only when the user explicitly asks, never use `--no-verify`, and never include AI attribution (`Co-Authored-By` or "Generated with") in commits.
- **Instruction parity:** Keep `AGENTS.md` and `GEMINI.md` byte-identical (`cmp -s AGENTS.md GEMINI.md`).

## Read on demand (Topic Guides)

Read **only** the guide(s) relevant to the area your task touches:

- **Mobile-first design system, Elyx source and parity catalog** — [docs/DESIGN_SYSTEM.md](docs/DESIGN_SYSTEM.md)
- **Desktop UI, Svelte, CSS, popovers, modals, visual verification:** [docs/UI.md](docs/UI.md)
- **Documents, Rich Documents (`docmodel`), vaults, templates, media, exports, HTML Design:** [docs/DOCUMENTS.md](docs/DOCUMENTS.md)
- **Presentations, Slides, Design System v2, `slide-design`, PPTX:** [docs/PRESENTATIONS.md](docs/PRESENTATIONS.md)
- **AI chat, harnesses, ModelPicker, skills, sub-agents, MCP Tool Search, security:** [docs/AI_RUNTIME.md](docs/AI_RUNTIME.md)
- **Plugins 3.0 & plugin API/security:** [docs/PLUGINS.md](docs/PLUGINS.md) and [docs/PLUGIN_SECURITY.md](docs/PLUGIN_SECURITY.md)
- **MCP server setup & external clients:** [docs/MCP.md](docs/MCP.md)
- **Testing, wave coordination, packaging, self-update, versioning, CI & releases:** [docs/DELIVERY.md](docs/DELIVERY.md)
- **Architecture, package boundaries & SQLite schema:** [PLAN.md](PLAN.md)
