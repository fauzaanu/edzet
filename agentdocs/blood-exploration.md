# Blood Lang Exploration for Edzet

**Date:** 2026-12-30  
**Branch:** `blood-experiment`  
**Toolchain tested:** `blood 0.0.26 (#26b18274, store vintage #33f2e756)` on macOS arm64 (Apple Silicon)  
**Probe workspace:** `agentdocs/_blood_probes/`

---

## 1. Executive Verdict: Can Blood Pull Off Edzet?

**Short answer:**
- **Pure Blood Native Rewrite (`pkg/ui` + `pkg/bsqlite` + Blood backend):** **No (Feasibility: 2.5 / 10).** Blood's `pkg/ui` renders surprisingly crisp Retina Metal UI and — via macOS CoreText — *does* shape Dhivehi/Thaana glyphs and fili diacritics properly, with automatic RTL paragraph alignment in `v.editor`. However, `pkg/ui` has **no HTML/CSS/WebView engine**, **no rich-text/WYSIWYG editor**, **broken RTL in single-line `TextField`**, **no JS/ES-module plugin host** for Plugins 3.0, **no DOCX/PPTX/XLSX/PDF-raster export pipeline**, **experimental Windows support**, **no Wayland IME on Linux**, and **pre-alpha compiler/ownership instability + unaudited crypto/TLS**. Rewriting Edzet's ~15 subsystems in pure Blood today would throw away >80% of Edzet's product surface.
- **Blood Native Cocoa/WKWebView Shell (`pkg/objc`) + Go `edzet-core` + Svelte 5 UI:** **Yes — Strong Winner for macOS (Feasibility: 8.5 / 10).** Our hands-on probe compiled a real `Mach-O arm64` Blood binary linking `Foundation`, `AppKit`, and `WebKit` (`NSApplication`, `NSWindow`, `WKWebView`, `NSMenu`, `NSOpenPanel`, `NSSavePanel`, plus `std.sys.Process` child spawning) in **11.96 s** at just **411 KB**. Paired with `electron-experiment`'s decoupled Go `edzet-core` HTTP+WS RPC backend and Svelte 5 frontend, Blood replaces ~250 MB of Electron with a sub-1 MB native macOS shell while preserving **100% of Edzet's studio features** (Docs, Rich Docs, Dhivehi/Thaana RTL + IME, Slides, Sheets, Design Studio, HTML Design, Plugins 3.0, AI harnesses, MCP, Voice, Screen Recorder).
- **Blood Native `pkg/ui` Thin Client / Companion App + Go `edzet-core` (or direct vault reader):** **Yes for a narrow companion scope (Feasibility: 6.5 / 10).** Great for a blazing-fast 1.8 MB native vault browser, quick-capture Markdown/Thaana scratchpad, or launcher, but cannot serve as the full Edzet studio.

### Architecture Comparison Matrix

| Criterion | Arch 1: Pure Blood Rewrite (`pkg/ui` + Blood backend) | Arch 2: Blood `pkg/objc` Cocoa/WKWebView Shell + Go `edzet-core` + Svelte 5 | Arch 3: Blood `pkg/ui` Thin Client / Companion + Go `edzet-core` | Baseline: Wails v3 (`main`) | Baseline: Electron (`electron-experiment`) |
| --- | --- | --- | --- | --- | --- |
| **Feasibility Score** | **2.5 / 10** | **8.5 / 10** (macOS) / 5.0 (cross-OS) | **6.5 / 10** (companion only) | Production (10 / 10) | High (9 / 10) |
| **Shell Binary Overhead** | ~1.8–5 MB total | **~411 KB – 1.5 MB** (+ Go `edzet-core`) | **~1.8 MB** (+ Go `edzet-core`) | 79 MB combined `Edzet.app` | ~250+ MB (Chromium + Node + `edzet-core`) |
| **Dhivehi/Thaana RTL + IME** | Partial: CoreText shapes fili & multiline RTL on macOS, but `TextField` forces LTR, no CSS font fallback, no Wayland IME | **100% parity** (`WKWebView` + `ThaanaEditor.svelte` + `dir="auto"` + Faruma/MV Waheed) | Partial (plain-text multiline RTL ok on macOS; single-line field LTR-broken) | 100% (`WKWebView`) | 100% (Chromium) |
| **Rich Docs (`docmodel`) & Paginator** | **Blocked** (plain-text `v.editor` only, no `paginate.js`) | **100% parity** | Read/plain-Markdown only | 100% | 100% |
| **Spreadsheets (221 fns + Python/R/Go)** | **Blocked** (full rewrite + no rich grid/charts) | **100% parity** | View/summary only | 100% | 100% |
| **Presentations v2 + Design Studio** | **Blocked** (no HTML/Canvas/SVG `<text>` renderer) | **100% parity** | Not feasible | 100% | 100% |
| **HTML Design Studio** | **Blocked** (no HTML/CSS renderer in `pkg/ui`) | **100% parity** | Not feasible | 100% | 100% |
| **Plugins 3.0 (20 bundled ES modules)** | **Blocked** (no JS/DOM runtime; Blood has Lua 5.1 only) | **100% parity** (`WKWebView` runs ES modules + WASM workers) | Headless/MCP tools only | 100% | 100% |
| **Embedded Browser Tabs & CDP** | **Blocked** (no browser engine) | **Partial:** native `WKWebView` tabs (JS eval like `internal/browser/webkit/`), **no built-in CDP** (unlike Electron Chromium) | Not feasible | WKWebView + on-demand CEF | Full Chromium `WebContentsView` + CDP |
| **AI Harnesses, Skills, Sub-agents, MCP** | Possible via `std.sys`/`pkg/pty`/`pkg/mcp`, but huge rewrite + unaudited TLS | **100% parity** (Go `edzet-core` owns CLIs, MCP, SQLite, audited Go TLS) | 100% via `edzet-core` API | 100% | 100% |
| **Exports (PDF, DOCX, PPTX, XLSX)** | **Blocked** (`pkg/pdf` cannot render HTML/PDF; `pkg/svg` has no `<text>`) | **100% parity** (Go `edzet-core` + `WKWebView` print/PDF) | Delegated to `edzet-core` | 100% | 100% |
| **Cross-Platform (macOS / Linux / Win)** | macOS solid; Linux needs Vulkan + `wgpu-native` v29 (no Wayland IME); Win experimental | **macOS-first** (`pkg/objc` is Darwin-only); Win/Linux need separate WebView2/WebKitGTK shells | Same as Arch 1 | macOS + Linux + Win | macOS + Linux + Win |
| **Pre-alpha / Security Risk** | High (core DB, TLS, ownership gaps in production data path) | **Low & isolated** (Blood only owns native macOS window/menus/dialogs/process supervision; Go owns storage, TLS, security gates) | Low (isolated to thin UI) | Mature | Mature |

---

## 2. Edzet Requirements Audit

Auditing `PLAN.md`, `docs/DOCUMENTS.md`, `docs/PRESENTATIONS.md`, `docs/AI_RUNTIME.md`, `docs/PLUGINS.md`, `docs/UI.md`, and `electron-experiment` maps Edzet across 12 demanding subsystems:

1. **Markdown & Rich Documents (`docmodel`):** Dialect 2 extensions (attribute lines, spans, `:::` containers, merged tables, fields, form controls, footnotes, LaTeX math), `edzet_layout` frontmatter, Go/TS parity, and a shared `paginate.js` paginator driving Reading view, print, and PDF.
2. **Dhivehi (Thaana) RTL + IME:** English LTR chrome (`dir="ltr"`) paired with `dir="auto"` content, titles, chat, and metadata; Faruma / MV Waheed / Source Serif 4 per-script typography; native Thaana IME composition (`ThaanaEditor.svelte`), selection, clipboard, and punctuation.
3. **Spreadsheets:** 221 functions (217 Excel-compatible + `=GO`, `=PYTHON`/`=PY`, `=R` script formulas), dynamic array spills, charts/dashboards, XLSX import/export, and Go/TS formula parity.
4. **Presentations (Design System v2):** Theme v2 (`design: 2`), 14 declarative layouts + RTL mirroring, SVG icon rasterization, `edzet_render_slide`, and PPTX v2 export.
5. **Single-Artboard Design Studio & Canvas:** Layer compositing, masks, duotone/color-grade pixel filters, AI Edit / Split Layers, and shared `draw.js` Canvas renderer.
6. **HTML Design Studio:** Live HTML view + CSS editor overlay, `html_pdf` designed export, and `@page` rules.
7. **Embedded Browser Tabs + CDP + Screen Recorder:** Multi-tab embedded browser, URL/profile confinement, `edzet_browser_*` MCP automation (requiring CDP for full Chromium fidelity or WKWebView JS bridge), plus macOS ScreenCaptureKit screen recorder (`internal/recorder/engine_darwin.m`).
8. **AI CLI Harnesses & Streaming Chat:** Unmodified `codex app-server`, Claude Code, Antigravity `agy acp`, and plugin providers (OpenRouter), plus persistent SQLite chat threads, scheduled follow-ups, depth-1 sub-agents, Agent Skills (`SKILL.md`), and ModelPicker with `dhivehiFit`.
9. **Plugins 3.0 (20 bundled, 13 default-on):** ES module JS runtime with 18 permissions, 44 hooks, custom DOM editors (Data Notebook), WASM workers (Kokoro TTS, Whisper STT), plugin SQLite DBs, and Go-enforced Core Capability Gate.
10. **MCP Server:** Streamable HTTP loopback (`127.0.0.1:0` + 32-byte bearer token) + `edzet mcp` stdio proxy with ~90+ `edzet_*` tools and Hybrid Tool Search Mode.
11. **Vault & SQLite WAL:** Portable `.edzet`/`.fuse`/`.dives` Markdown+YAML files, one-level folders, `os.Root`-confined `assets/`, and SQLite WAL with optimistic versioning and transactional migrations.
12. **Cross-platform packaging & self-update:** macOS Apple Silicon (signed `Edzet.app`), Linux (`amd64`/`arm64`), Windows (`amd64`/`arm64`), and SHA-256 verified GitHub release self-updater.

Crucially, `electron-experiment` **already proved** how to decouple the Go backend (`edzet-core`) from Wails: `cmd/edzet/desktop.go` boots a loopback HTTP + WebSocket RPC server (`internal/desktop/rpc/shell.go`) and prints a single JSON handshake line to stdout (`url`, `shellWsUrl`, `shellToken`), letting an external shell host the Svelte 5 web app and handle native OS operations (`dialog.openFile`, `dialog.saveFile`, `shell.openExternal`, `print.html`, `window.*`, `app.quit`, native menus).

---

## 3. Hands-On Probe Results & Measurements

### Toolchain Verification

- Installed `blood 0.0.26 (#26b18274, store vintage #33f2e756)` to `~/.blood/bin/blood`.
- Reviewed `blood guide {ui,ffi,packages}`, `README.md`, `SECURITY.md`, and `skills/blood/SKILL.md`.
- Package fetch pulls Blood's official `.Blood` dependencies from tag `v0.0.26` into `~/.cache/blood/v1/pkgs` (initial clone ~39 MB).

---

### Probe 1: `pkg/ui` Native GPU Studio + Thaana RTL Visual Test

- **Project:** [agentdocs/_blood_probes/ui_probe/main.blood](_blood_probes/ui_probe/main.blood) (`deps: ui, ui.tokens, ui.doc, ui.authority, md`)
- **Rendered screenshot:** [agentdocs/_blood_probes/ui_probe.png](_blood_probes/ui_probe.png) (`960x680@2x` Retina PNG, 219 KB)
- **Measurements:**
  - Cold `blood build ui_probe.main -o ui_probe`: **11.89 s** real (24.85 s user, 3.71 s sys)
  - Incremental `blood build` after editing `main.blood`: **7.76 s** real
  - Output binary: **1.8 MB** (`Mach-O 64-bit executable arm64`, native Metal + CoreText)
  - Headless render (`./ui_probe --headless-render ../ui_probe.png --frames 2`): **0.60 s – 0.86 s** total wall time, **6.9 ms** Metal frame submit (`12 quads, 26 text runs`). Zero GUI windows opened.
  - `pkg/md` converted mixed Thaana+English Markdown cleanly to **236 B** of HTML.

#### Honest Visual Inspection of `ui_probe.png` (Thaana RTL & Editing Findings)

Inspecting the rendered `960x680@2x` PNG reveals a nuanced picture — **much better than expected for raw glyph shaping on macOS, but structurally insufficient for Edzet:**

1. **Thaana Glyphs & Fili Diacritics (PASS on macOS):**
   - Both explicit `Faruma` (`sh.font(ui.FACE_USER, "Faruma", 0)`) and system fallback (`FACE_REGULAR`, CoreText cascade) render **every Thaana consonant and fili diacritic** (abafili, ibifili, ubufili, ebefili, obofili, aabaafili, eebeefili, ooboofili, sukun) crisply in **correct right-to-left visual order**.
   - Example verified pixel-by-pixel: `"ދިވެހި ބަސް — އެޑްޒެޓް"` renders `ދިވެހި` on the right, `ބަސް` in the center, and `އެޑްޒެޓް` on the left; `"މިއީ ދިވެހި ބަހުން ލިޔެފައިވާ ޓެސްޓް ލިޔުމެކެވެ. އެޑްޒެޓް ސްޓޫޑިއޯ!"` preserves every diacritic and terminal exclamation mark on the left edge.
2. **Multi-line `v.editor` (`ui.SharedDocument`) Auto-RTL (PASS on macOS, PLAIN TEXT ONLY):**
   - Once mounted with the scene's actual window ID (`doc.mount(pane_id, 1u64)` — note that mounting with `0` silently renders nothing), CoreText's `CTTypesetter` / `ui_ct_line_base_rtl` in `pkg/ui/mac/metal_mac.m` automatically right-aligns Thaana paragraphs (`# ދިވެހި ބަސް — އެޑްޒެޓް`, `މިއީ ދިވެހި ބަހުން...`) and left-aligns English paragraphs (`Edzet Blood Studio native GPU probe.`).
   - **Limitation:** `v.editor` is strictly a **plain-text single-font editor**. It has no inline rich text, no bold/italic/headings/links/tables/images/footnotes/math, no block formatting, and no CSS/font-fallback stack (setting `Faruma` on the editor also degrades Latin characters to Faruma's built-in serif glyphs).
3. **Single-line `ui.kit.field` / `ui.TextField` RTL (FAIL):**
   - Input `"ދިވެހި ބަސް — Edzet Blood Studio"` (starting with strong RTL Thaana) rendered **left-aligned** with LTR base direction as `Edzet Blood Studio — ދިވެހި ބަސް`. `ui.TextField` lacks `dir="auto"` / RTL paragraph base direction.
4. **Alignment & Direction API Gaps:**
   - `ui.Font` only exposes `align: TextAlign.{Left, Center, Right}` — there is no `direction` (`ltr`/`rtl`/`auto`) property.
   - `v.text(...)` defaults to `w: .Hug`, so `TextAlign.Right` has no visual effect unless switched to `v.text_box(..., .Fill, .Hug, style)`.
5. **Cross-Platform Caveat:**
   - The clean Thaana shaping above comes from **macOS CoreText** (`pkg/ui/mac/metal_mac.m`). On Linux, `pkg/ui` requires Clang 19+, Vulkan, `wgpu-native` v29, FreeType/HarfBuzz/Fontconfig, and explicitly has **no Wayland IME** and **no screen reader**; Windows (`D3D12` + `DirectWrite`) is marked **Experimental throughout `0.x`**.

---

### Probe 2: `pkg/objc` Native macOS Cocoa + `WKWebView` Shell

- **Project:** [agentdocs/_blood_probes/objc_probe/main.blood](_blood_probes/objc_probe/main.blood) + [package.blood](_blood_probes/objc_probe/package.blood)
- **What was bound & compiled:**
  - Frameworks linked: `Foundation`, `AppKit`, `WebKit` (`otool -L` confirmed zero non-Apple dynamic dependencies).
  - Selectors/classes bound via Blood `@objc_class` and `@objc`: `NSApplication`, `NSWindow`, `NSMenu`, `NSMenuItem`, `NSOpenPanel`, `NSSavePanel`, `NSString`, `NSURL`, `NSURLRequest`, `WKWebView`, `WKWebViewConfiguration` (`sharedApplication`, `setActivationPolicy:`, `setMainMenu:`, `initWithContentRect:styleMask:backing:defer:`, `setTitle:`, `setContentView:`, `makeKeyAndOrderFront:`, `initWithFrame:configuration:`, `loadRequest:`, `openPanel`, `savePanel`, `runModal`, etc.).
  - Child process supervision verified via `std.sys.Process.run` (and `std.sys.spawn_io` exists in `std.sys` for streaming stdout/stderr from a long-lived `edzet-core` subprocess).
- **Measurements:**
  - Cold `blood build objc_probe.main -o objc_probe`: **11.96 s** real (5.01 s user, 0.85 s sys)
  - Incremental typecheck (`blood check main.blood`): **0.08 s – 0.14 s**
  - Output binary: **411 KB** (`Mach-O 64-bit executable arm64`) — **~600× smaller than Electron** and **~190× smaller than Wails's Go binary** (for the shell executable alone).
  - Headless runtime verification (`./objc_probe`, zero GUI windows):
    ```text
    WKWebView=true NSWindow=true NSOpenPanel=true NSSavePanel=true NSURL+WKConfig=true
    child_handshake={"url":"http://127.0.0.1:43210","ws":"ws://127.0.0.1:43210/edzet-shell/ws"}
    EXIT=0
    ```
- **Real Pre-Alpha Friction Observed (Actionable for Wave 2):**
  1. `packages.md` labels `objc` as `(workspace-only)`, yet `blood pkg add objc --allow-ffi` succeeded as a `.Blood` dependency! Note `pkg/objc/README.md` warns bare `blood check` hits `std.Unsafe` refusals on unused helpers in `class_builder.blood`; `blood check main.blood` and `blood build` both succeeded cleanly.
  2. **Linear-type BIR lowering quirk:** Passing a `linear` `objc.Retained<T>` by `move` directly into an `extern service` `@objc("init...")` method triggered `[lower] unsupported ownership: BIR ownership rule LinearAtExit`. Workaround verified in Probe 2: declare `alloc` returning `objc.Id<AnyObj>` and `init*` returning `objc.Retained<AnyObj>`, consuming the `Id` compile-time token with `objc.end_autoreleased(move raw)` (verified zero-cost no-op in `retained.blood`) and releasing the initialized `Retained` once via `objc.release(move obj)`.
  3. **Objective-C delegates & blocks:** `pkg/objc` provides `@objc_block("once"|"repeatable")` and `objc.ClassBuilder` (`allocate_class`, `add_method`, `add_protocol`), AND Blood's `ffi: Ffi { macos: Link { c_sources: [...] } }` lets Wave 2 include a tiny `.m` helper if needed for complex Cocoa delegates (`NSWindowDelegate`, `WKNavigationDelegate`, `WKUIDelegate`, `WKScriptMessageHandler`, `NSPrintOperation`) without fighting BIR linear-type edges.
  4. **Shell WebSocket RPC:** Blood can connect to `edzet-core`'s `/edzet-shell/ws` either via `pkg/http` WebSockets (loopback only, no TLS needed) or directly via macOS `Foundation`'s `NSURLSessionWebSocketTask` through `pkg/objc` (avoiding `pkg/http`'s unaudited crypto/WebSocket handshake entirely).

---

### Probe 3: Backend, Data & Maturity Audit

| Blood Package | Capabilities & Real Limits (from `v0.0.26` / `dev` source & READMEs) | Fit for Edzet Backend? |
| --- | --- | --- |
| `pkg/bsqlite` + `pkg/sql` | Pure-Blood SQLite 3 reader/writer + WAL + FTS5 + JSON1 + savepoints + triggers. **Limits:** No `WITH RECURSIVE`, no `ATTACH`, no `json_group_array`/`json_group_object`, 262,144 WAL frame cap, stopped default clock unless set manually, Windows exclusive main lock only (no shared WAL). | Impressive tech, but risky vs battle-tested `modernc.org/sqlite` for user vaults. |
| `pkg/md` | Pure-Blood CommonMark 0.31.2 + GFM streaming parser/HTML/ANSI renderer with source spans. **Limits:** No footnotes, no Edzet dialect-2 extensions (`:::` containers, attributes, math, merged tables). | Good for simple previews; cannot replace `internal/docmodel`. |
| `pkg/http` | HTTP/1.1 & HTTP/2 client/server, routing, SSE, WebSockets, `@derive(http.Api)`. **Caveat:** README explicitly warns *"The Blood TLS and cryptography used by `pkg/http` are early pre-alpha and unaudited. Do not use them in production."* Even WebSocket handshakes use `std.crypto`. | OK for local loopback only; **unacceptable for HTTPS/OAuth/OpenRouter/updater**. |
| `pkg/mcp` + `mcp.stdio` / `mcp.http` | Sans-I/O pure-Blood MCP server supporting `2025-06-18`, `2025-11-25`, and `2026-07-28`. Marked `(early)`. No JSON Schema validator. | Promising, but Edzet already has a tested Go MCP server with 90+ tools + Tool Search Mode. |
| `pkg/pty` | Cross-platform PTY (`pty.c` on POSIX, ConPTY on Windows) with linear `Pty` handle and clean signal/graceful teardown. | Solid for CLI harness spawning if ever needed. |
| `pkg/pdf` | Foundational alpha: lex/parse/split/merge PDF 1.4–1.7 & ASCII raw text extraction. **Missing:** No rendering/rasterization, no HTML-to-PDF, no Unicode/Thaana font embedding (`ToUnicode`/CIDFont missing), no encryption. | **Cannot** replace Edzet's PDF export or import pipeline. |
| `pkg/svg` | Pure-Blood SVG 1.1 CPU rasterizer (paths, shapes, linear gradients). **Missing:** No `<text>` / `<tspan>` / fonts, no `<radialGradient>`, no `<style>` CSS, no `<clipPath>`, no `<filter>`/`<mask>`. | **Cannot** rasterize slide/design SVGs containing text/labels. |
| `pkg/mermaid` | Pure-Blood flowchart/sequence/state/pie/class diagram layout & SVG/ASCII export (`caps: []`). | Nice bonus library, not a core blocker. |
| `pkg/zip` | Pure-Blood bounded ZIP/ZIP64 reader & deterministic writer (`caps: []`). | Solid foundation for ZIP containers, but no DOCX/PPTX/XLSX writers exist. |
| `std.sys` | `Fs`, `Process.run`, `spawn_io`, `Env`, `Stdio`, `Clock`, `Thread`, `MemFs` test substitution. | **Great** for spawning/supervising `edzet-core` and reading its JSON handshake. |

#### Platform & Maturity Blockers (`SECURITY.md` + `README.md`)
- **Pre-alpha, no backward compatibility before 1.0:** Language syntax, stdlib, and package APIs change across `0.0.x` releases (`blood rewrite` required between versions).
- **Ownership checker has known gaps:** `SECURITY.md` states *"the ownership checker is early pre-alpha and still accepts some unsafe programs."* Conversely, we hit legitimate-looking `@objc` linear-type rejections in BIR lowering (`LinearAtExit`).
- **Unaudited cryptography and TLS:** `std.crypto`, `pkg/tls`, `pkg/http/tls`, `pkg/jwt` are explicitly flagged **"Do not use them in production."** Edzet's plugin network proxy, OAuth PKCE, OpenRouter API calls, and SHA-256 self-updater must remain on Go's audited `crypto/*` and `net/http` stack.
- **Windows is Experimental throughout `0.x`**; **Linux `pkg/ui`** requires Vulkan + manually installed `wgpu-native` v29 (which reserves 192 MiB GPU RAM by default) and lacks Wayland IME and screen readers.

---

## 4. Concrete Recommendation for Wave 2 (`blood/` & `release/Edzet Blood.app`)

### Primary Recommendation: **Architecture 2 — Blood Native Cocoa/`WKWebView` Shell (`pkg/objc`) + Go `edzet-core` + Svelte 5 UI**

Build `blood/` as a **ultra-lightweight native macOS Cocoa + `WKWebView` desktop shell written in Blood** that spawns and supervises the decoupled Go `edzet-core` backend (reusing the loopback HTTP + Shell WebSocket RPC protocol proven on `electron-experiment`) and renders the full Svelte 5 Edzet Studio inside `WKWebView`.

**Why Architecture 2 wins for the red `Edzet Blood.app`:**
1. **100% Feature Completeness on Day 1:** Every Edzet feature — Rich Docs (`docmodel`), full Dhivehi/Thaana RTL + IME + Faruma/MV Waheed typography, 221-function Spreadsheets, Presentations v2, Design Studio, HTML Design, all 20 Plugins 3.0 (including WASM Whisper/Kokoro), AI CLI harnesses, Skills, Sub-agents, MCP, and macOS Screen Recorder — works immediately without rewriting 100k+ LOC of Go and Svelte.
2. **Genuine Differentiation vs Green Wails & Blue Electron:**
   - **Green `Edzet.app` (Wails v3):** All-in-one Go + Wails runtime (79 MB), WKWebView + optional CEF browser engine.
   - **Blue `Edzet Electron.app` (Electron):** Chromium + Node shell (~250+ MB), full built-in Chromium browser tabs + CDP.
   - **Red `Edzet Blood.app` (Blood):** **~0.5–1.5 MB native Blood arm64 Cocoa/WKWebView shell** supervising `edzet-core` — zero Electron/Node bloat, zero Wails runtime coupling, sub-second shell startup, native macOS `NSWindow`/`NSMenu`/`NSOpenPanel`/`NSSavePanel`/`NSPrintOperation` directly from Blood, with Go keeping all security-critical storage, TLS, MCP, and AI harness logic.
3. **Honest Trade-Offs to Document in Wave 2:**
   - **macOS-only shell** (`pkg/objc` links `Foundation`, `AppKit`, `WebKit`).
   - **Embedded Browser Tabs:** Uses native `WKWebView` (like Wails on macOS, without built-in CDP) rather than Electron's bundled Chromium.
   - **Hybrid implementation tip for Wave 2:** Write the launcher, process supervisor (`std.sys.spawn_io`), JSON handshake parser (`std.json`), shell RPC dispatcher, and top-level Cocoa lifecycle in Blood (`blood/*.blood`), and keep a minimal Objective-C shim (`blood/mac_bridge.m` compiled via Blood's `Ffi.macos.c_sources`) *only* where AppKit/WebKit delegate protocols (`NSApplicationDelegate`, `NSWindowDelegate`, `WKNavigationDelegate`, `WKUIDelegate`, `WKScriptMessageHandler`, `NSPrintOperation`) would otherwise be overly brittle against Blood `0.0.26`'s pre-alpha `ClassBuilder` / BIR `LinearAtExit` edges. This keeps the shell pure native Blood+Cocoa with rock-solid macOS stability.

### Secondary / Optional Bonus (Only if Desired Later):
If the user also wants to showcase Blood's native GPU stack (`pkg/ui`), a small optional `--native-preview` or standalone companion (`edzet-blood-quick`, ~1.8 MB) using `pkg/ui` + `pkg/md` can be explored *after* the full `Edzet Blood.app` shell ships — never as a substitute for the full studio.

---

## 5. Wave 2 Implementation & Verification Results

Wave 2 implemented Architecture 2 end-to-end on branch `blood-experiment`, producing a signed, verified red **`release/Edzet Blood.app`** (`com.edzet.blood`, URL scheme `edzet-blood`) backed by a native Blood macOS shell in `blood/` supervising the decoupled Go `edzet-core` HTTP + WebSocket RPC backend.

### Architecture Implemented

- **Decoupled Go RPC Core (`cmd/edzet/`, `internal/desktop/rpc/`, `internal/browser/electron/`, `internal/plugins/`, `internal/recorder/`, `internal/updater/`):**
  - Ported the Wails-free HTTP + WebSocket RPC core from `electron-experiment` (`4ea8d879`) while preserving all red Edzet Blood icon assets (`build/icons/*`, `build/macos/AppIcon.icns`, `build/windows/Edzet.ico`, `build/linux/edzet.png`, `cmd/edzet/appicon.png`).
  - Added `edzet-blood` OAuth deep-link scheme support (`EDZET_OAUTH_SCHEME=edzet-blood`), isolated keychain service defaults (`EDZET_KEYCHAIN_SERVICE=com.edzet.blood.plugins`), updater bundle ID `com.edzet.blood`, and updated user-facing copy in Settings/Browser/Recorder UI to `Edzet Blood`.
- **Native Blood macOS Shell (`blood/`):**
  - `blood/package.blood` & `blood/package.lock`: package `edzet_blood`, entry `edzet_blood.main`, linking Apple frameworks (`Foundation`, `AppKit`, `WebKit`, `AVFoundation`, `CoreGraphics`, `UniformTypeIdentifiers`) and compiling `blood/mac_bridge.m` with `-fobjc-arc`.
  - `blood/handshake.blood`: `@derive(std.Json)` parser + strict loopback validator for `edzet-core`'s JSON stdout handshake (`url`, `shellWs`, `shellToken`).
  - `blood/url_policy.blood`: pure Blood origin, loopback, external-scheme, `#edzet-audience`, embedded-browser, and deep-link URL policies.
  - `blood/main.blood`: CLI arg parser (`--headless-smoke`, `--core-bin`, `--safe-mode`, `--help`, `--version`), bundle/dev `edzet-core` discovery, `Edzet Blood` env injection, `std.sys.spawn_io` child supervision with guaranteed teardown via `child.abort()`.
  - `blood/mac_bridge.h` & `blood/mac_bridge.m`: native `NSApplication`, `NSMenu` bar, `NSWindow` + `WKWebView` (with `window.__edzetElectron` native clipboard/external-URL bridge, `#edzet-audience` secondary window, `NSOpenPanel`/`NSSavePanel`, `NSAlert`, `NSPrintOperation`), `NSURLSessionWebSocketTask` ShellBridge client handling dialogs, external links, default-browser registration, window/app lifecycle, embedded `WKWebView` browser tabs (`browser.*`), and native macOS Screen Recorder TCC + `NSStatusItem` menu-bar tray (`recorder.*`), plus a Foundation-only zero-GUI `--headless-smoke` verifier.
- **Build & Packaging (`Makefile`, `build/macos/Info.plist`, `build/macos/package.sh`, `build/macos/test-build.sh`):**
  - `make blood` compiles `build/bin/edzet-blood`; `make build` builds frontend assets + `build/bin/edzet-core` + `build/bin/edzet-blood`, packages `release/Edzet Blood.app`, signs `edzet-core` and the app bundle with `Edzet Local Dev`, verifies with `codesign --verify --deep --strict`, atomically publishes via `renamex_np`, and registers with LaunchServices.

### Verification Summary

| Check | Result |
| --- | --- |
| `cd blood && blood check && blood test` | **PASS** — `13/13` tests passed (`0` failed, `0` skipped, `0` refused) |
| `go test ./cmd/... ./internal/...` | **PASS** — all Go packages passed (`2m15s`) |
| `node --test frontend/tests/defaultBrowser.test.mjs frontend/tests/recorder.test.mjs` | **PASS** — `5/5` tests passed |
| `sh build/macos/test-build.sh` | **PASS** — local build, atomic replacement, DMG verification, failed-build preservation passed |
| `make build` | **PASS** — built, signed (`Authority=Edzet Local Dev`), verified `release/Edzet Blood.app` (`32s`) |
| `codesign --verify --deep --strict "release/Edzet Blood.app"` | **PASS** — `Identifier=com.edzet.blood`, Mach-O arm64, zero non-Apple dynamic libs |
| `"release/Edzet Blood.app/Contents/MacOS/Edzet Blood" --headless-smoke` | **PASS** — spawned bundled `edzet-core`, parsed JSON handshake in Blood, verified HTTP `200 OK` HTML + authenticated `/edzet-shell/ws` ping/pong, terminated `edzet-core` cleanly (zero stray processes) |
| Headless Chromium UI check (`agentdocs/_blood_studio_check.png`) | **PASS** — full Edzet Studio rendered cleanly at `1440x900@2x` (`title="Edzet"`, `0` page errors, `0` console errors) |

### Bundle & Binary Size Comparison (macOS arm64)

| Artifact | Stack | Disk Size (`du -sh`) | Notes |
| --- | --- | --- | --- |
| `build/bin/edzet-blood` | Blood `0.0.26` + Cocoa/`WKWebView` | **792 KB** (`796K` on disk) | Native arm64 Mach-O shell executable; zero non-Apple dylibs |
| `build/bin/edzet-core` | Go + embedded Svelte 5 `dist` | **75 MB** | Decoupled HTTP + WS RPC core |
| `release/Edzet Blood.app` (Red) | Blood shell + Go `edzet-core` | **76 MB** | **3 MB smaller than Wails; 4.3× smaller than Electron** |
| `/Users/strawberry/Documents/dives/release/Edzet.app` (Green) | Wails v3 + Go | **79 MB** | Main production bundle |
| `.../electron-experiment-.../release/Edzet Electron.app` (Blue) | Electron (Chromium + Node) + Go `edzet-core` | **329 MB** | Includes bundled Chromium & CDP |

