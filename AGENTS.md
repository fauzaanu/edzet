# Edzet project instructions

**Product name (hard rule):** Use "Edzet" (`edzet.com`) in UI copy, docs, code identifiers, prompts, tests, packaging, and file names (`edzet_*` stays lowercase). Earlier names exist only in compatibility fallbacks (`internal/legacy`, `frontend/src/lib/legacy.ts`, and their tests).

**Stack:** Electron, Go, SQLite (WAL), Svelte 5, Vite. Offline-first AI workspace for Markdown `.edzet` files (documents, spreadsheets, slides, HTML designs, canvases, and browser) with full multilingual and RTL (including Dhivehi/Thaana) support. AI runs via local CLI harnesses using existing user logins and AI provider plugins (e.g. bundled `openrouter`).

## Maintainer vs. contributor mode

Check for local, gitignored `FACTORY.md` in the repo root (or main worktree root in a linked worktree: `$(dirname "$(git rev-parse --git-common-dir)")/FACTORY.md`).

- **`FACTORY.md` exists (Maintainer mode):** Read and follow it alongside this file. Never commit or push `FACTORY.md` or underscore-prefixed `agentdocs/` paths (`agentdocs/_*`, `agentdocs/**/_*`).
- **`FACTORY.md` absent (Contributor mode):** Follow this file, [CONTRIBUTING.md](CONTRIBUTING.md), and [PLAN.md](PLAN.md). Work on normal branches/PRs; do not bump versions, tag releases, or edit release/maintainer workflows unless asked.

## Universal invariants

- **Local macOS builds & pre-push verification:** CI has no hosted macOS runners (Linux/Windows only). Before pushing or releasing from macOS, run `go test ./cmd/... ./internal/...` and `make build` from repo root so signed, verified `release/Edzet.app` includes current local edits. Leave running instances alone. Use `make package-macos` (DMG) and `make release-macos` (upload macOS assets).
- **Strictly headless verification:** Never launch visible macOS GUI windows, native WebKit smoke-test apps, Finder windows, or `open` during automated tests/verification.
- **Mandatory UI screenshot check:** Render every UI, layout, popover, modal, or CSS change headlessly (e.g. Chromium/Playwright) and visually inspect screenshots of every affected state before reporting done or committing. Save temporary screenshots under `agentdocs/`.
- **Zero-layout-shift UI invariant (hard rule):** Mode toggles, segmented/radio controls, filters, and hover/active states must cause `0px` horizontal/vertical shift to siblings, rows, or containers. Use fixed slots, disable controls in place (never unmount secondary buttons or swap leading checkboxes), and avoid active `font-weight` width jumps. Animate true progressive disclosure with `var(--ease)` honoring `prefers-reduced-motion`.
- **Compulsory vertical row spacing invariant (hard rule):** Stacked interactive rows, tree items, menus, rail items, picker/history rows, and cards with hover/focus/selected rounded fills MUST have vertical spacing (`var(--ui-row-gap)` Desktop, `>= 2–4dp` Android) — never `0px`/`0dp` gap.
- **Zero directional accent lines & underline indicators (hard rule):** Colored/thick side, top, or bottom accent borders (`border-left/right/inline-start/inline-end/top/bottom`) on cards, notes, callouts, banners, or active rows, and active underline bars (under rail icons, tabs, or buttons) are **STRICTLY BANNED** across Desktop, Browser overlays, Android, and Elyx. Only `1px solid var(--line)` structural panel/header seams are allowed; express state via uniform subtle neutral surfaces/tints, quiet circular status dots (`6–7px`), compact badges/pills, or the Chemical Light Green Optical Halo (icon + label in expanded rails, icon in collapsed rails, zero underline).
- **Zero OS-native dropdowns (`<select>` ban, hard rule):** Raw HTML `<select>` elements are **STRICTLY BANNED** across Edzet Desktop. Always use `$lib/ui/Select.svelte`.
- **Zero floating workspace toolbars / floating shell panels (hard rule):** Workspace tools, `Controls`, `Usage`, canvas drawing tools, and browser side tools MUST open as docked panels or live in the Contextual Left Tool Rail — never floating pill toolbars or floating `More` popovers over the canvas (excluding small contextual menus like `+ New` / `PanelLayoutMenu` and the B2 bottom status bar).
- **Contextual Left Tool Rail & standalone `Usage` / `Controls` panels:** Left vertical rail adapts to the active workspace (Document, Canvas, Browser) with `Controls` anchored at the bottom. `Usage` (never glued inside Projects) and `Controls` (settings, devices, panels) are independent dockable/stackable/detachable panels.
- **Credential & secret hygiene:** Use only locally installed CLI logins or Edzet-designated credentials. Never read, borrow, copy, or print secrets/tokens from other projects, logs, URLs, args, IPC events, or `localStorage`.
- **Git hygiene:** Push only when explicitly asked; never use `--no-verify`; never include AI attribution (`Co-Authored-By` or "Generated with").
- **Instruction parity:** Keep `AGENTS.md` and `GEMINI.md` byte-identical (`cmp -s AGENTS.md GEMINI.md`).

## Read on demand (Topic Guides)

Read **only** the guide(s) relevant to your task:

- **Mobile-first design system, Elyx source & parity catalog:** [docs/DESIGN_SYSTEM.md](docs/DESIGN_SYSTEM.md)
- **Desktop UI, Svelte, CSS, popovers, modals, visual verification:** [docs/UI.md](docs/UI.md)
- **Documents, Rich Documents (`docmodel`), vaults, templates, media, exports, HTML Design:** [docs/DOCUMENTS.md](docs/DOCUMENTS.md)
- **Presentations, Slides, Design System v2, `slide-design`, PPTX:** [docs/PRESENTATIONS.md](docs/PRESENTATIONS.md)
- **AI chat, harnesses, ModelPicker, skills, sub-agents, MCP Tool Search, security:** [docs/AI_RUNTIME.md](docs/AI_RUNTIME.md)
- **Plugins 3.0 & plugin API/security:** [docs/PLUGINS.md](docs/PLUGINS.md) and [docs/PLUGIN_SECURITY.md](docs/PLUGIN_SECURITY.md)
- **MCP server setup & external clients:** [docs/MCP.md](docs/MCP.md)
- **Testing, wave coordination, packaging, self-update, versioning, CI & releases:** [docs/DELIVERY.md](docs/DELIVERY.md)
- **Architecture, package boundaries & SQLite schema:** [PLAN.md](PLAN.md)
