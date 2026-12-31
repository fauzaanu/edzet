# Edzet Automated Demo Recording Runner

Zero-dependency, one-command CLI for recording real AI sessions inside an isolated, signed `release/Edzet.app` instance — with **zero arbitrary timeouts**, live terminal progress, automatic `1×` End-of-Take Showcase Walkthrough, adaptive multi-tier Auto-Trim, atomic MP4 + poster PNG output, and automatic `site/public/index.html` poster dimension sync.

## Prerequisites

- macOS with signed `release/Edzet.app` built from this repo (`make build`)
- Screen Recording permission granted to `Edzet.app` in **System Settings → Privacy & Security → Screen & System Audio Recording**
- Node.js `>= 22` (built-in `WebSocket`, `fetch`, `node:fs`, `node:net`, `node:child_process` — zero npm installs)
- `ffprobe` in `PATH` (and `ffmpeg` if using `--keyframes`)

## Quick Start (3 Ways to Run)

### 1. Single Ad-Hoc Prompt (Zero Boilerplate)

```bash
# Automatically creates my-demo.mp4 + my-demo.png beside it in a clean blank project
node site/demos/record.mjs --prompt "make a budget sheet for my coffee shop with a chart and a launch poster" --out my-demo.mp4

# Optional: set custom project name or poster path
node site/demos/record.mjs --prompt "draft a product launch plan" --out /tmp/launch.mp4 --poster /tmp/launch-cover.png --project "Launch Plan"

# Preflight check without launching any GUI
node site/demos/record.mjs --dry-run --prompt "test prompt" --out /tmp/test.mp4
```

Defaults automatically applied: blank project, `["recorder", "html-design"]` enabled, maximized full usable screen (`1920×948`), `520px` / `15.5px` Chat UI, unlimited AI wait, automatic `1×` Showcase Walkthrough, and adaptive Auto-Trim.

### 2. Plain Prompts File (`--prompts`)

Create a simple `.txt` or `.md` file using `---` separators, optional `# id | Project Name` headers, or plain blank-line-separated paragraphs:

```markdown
# k-beauty | K-Beauty Shop
thinking of starting a small instagram k-beauty shop in malé...
---
# maternity | Maternity Rights
i work at a private company in malé and just told hr i'm pregnant...
```

Then run one command to batch-record `<id>.mp4` + `<id>.png` into `--out-dir` (default `./demos-out`):

```bash
node site/demos/record.mjs --prompts my-prompts.md --out-dir ./demos-out

# Inspect or dry-run your prompts file first
node site/demos/record.mjs --list --prompts my-prompts.md
node site/demos/record.mjs --dry-run --prompts my-prompts.md --out-dir ./demos-out
```

### 3. Manifest Mode (`site/demos/manifest.json`)

```bash
# Inspect all 23 landing-page scenarios, output paths, and current file sizes
node site/demos/record.mjs --list

# Validate manifest, binaries, and execution plan (NO GUI launched)
node site/demos/record.mjs --dry-run --only sheets

# Record specific demos (auto-syncs site/public/index.html poster width/height)
node site/demos/record.mjs --only documents,sheets,sankey

# Record all 23 demos in one unattended pass
node site/demos/record.mjs

# Record without touching site/public/index.html
node site/demos/record.mjs --only sheets --no-sync-html
```

## CLI Flags

| Flag | Description |
| --- | --- |
| `--prompt <text>` | Record a single ad-hoc prompt directly from CLI (zero manifest needed) |
| `--out <path.mp4>` | Output MP4 path for `--prompt` (default: `./demos-out/<slug>.mp4`) |
| `--poster <path.png>` | Output poster PNG for `--prompt` (default: `<out>.png` beside `--out`) |
| `--project <name>` | Project name for `--prompt` (default: derived from `--out` or prompt) |
| `--prompts <file>` | Batch-record from a plain-text / Markdown prompts file (`---` blocks, `# id \| project`, or paragraphs) |
| `--out-dir <dir>` | Output directory for `--prompts` / `--prompt` (default: `./demos-out`) |
| `--manifest <path>` | Path to declarative manifest JSON (default: `site/demos/manifest.json`) |
| `--list` | Print table of demo IDs, titles, turns, outputs, and existing sizes |
| `--dry-run` | Validate inputs, check `Edzet.app`, `ffprobe`, and output directories without launching any GUI |
| `--only <id1,id2,...>` | Run only matching scenario IDs |
| `--skip <id1,id2,...>` | Skip matching scenario IDs |
| `--harness <name>` | Override default AI harness (`codex`) |
| `--model <id>` | Override default AI model (`gpt-6.2-sol`) |
| `--preset <preset>` | Override Auto-Trim preset (`demo`, `punchy`, `balanced`, `tutorial`, `tight`, `gentle`, `raw`) |
| `--timeout <ms>` | Optional opt-in AI completion cutoff in ms (default: `0` = **unlimited**) |
| `--window <WxH\|max>` | Override window size (default: `maximize` to full usable screen; or `WxH` like `1280x880`) |
| `--no-sync-html` | Disable automatic `width`/`height` attribute sync in `site/public/index.html` |
| `--keyframes <dir>` | Extract `<id>-start.png`, `<id>-mid.png`, `<id>-end.png` via `ffmpeg` |
| `--keep-tmp` | Keep the isolated `/tmp/edzet-demos-<pid>-<ts>` directory for debugging |
| `--help`, `-h` | Print CLI usage |

## Unlimited Wait, Live Progress & Adaptive Pacing

1. **Zero arbitrary wall-clock timeouts (`timeoutMs: 0`):** By default, the runner NEVER kills a slow or multi-subagent AI run mid-work. It monitors both the isolated `Edzet.app` PID and CDP WebSocket liveness (failing immediately only if the app actually crashes), tracks parent turns, parallel sub-agents (RPC + DOM), and `After sub-agents` synthesis turns, and requires a clean `2.5s` quiet settle (`0` running sub-agents, no Stop button, no new non-terminal `ai:run` events) before completing.
2. **Live terminal progress heartbeat:** Every `~8s` while working, stdout prints a clean status line such as:
   ```text
   [01:24] Working... sub-agents: 2 running · tools: 18 · files: 4
   ```
3. **Adaptive multi-tier Auto-Trim + protected `1×` Showcase:** Every newly created or modified non-browser workspace file is automatically walked through at the end of the take and protected at `1×` real time (`protectRangeInCuts`), while the work phase scales smoothly by raw duration:
   - `<= 60s`: `typing 3× · ai_thinking 6× · agent_browsing 3× · agent_tools 2×`
   - `60s – 180s`: `typing 4× · ai_thinking 8× · agent_browsing 6× · agent_tools 3×`
   - `180s – 420s`: `typing 5× · ai_thinking 10× · agent_browsing 8× · agent_tools 4×`
   - `> 420s`: `typing 6× · ai_thinking 12× · agent_browsing 10× · agent_tools 5×`
4. **Automatic `site/public/index.html` poster dimension sync:** When outputting under `site/public/`, the runner reads the exported poster's exact PNG dimensions and updates only `<article id="<id>">`’s `<img width="..." height="...">` (leaving every other byte untouched), then prints the exact `work raw -> trimmed`, `showcase 1×`, total MP4 size, and clickable `http://127.0.0.1:4321/#<id>` preview link.

## Isolation & Reliability Guarantees

- **Single isolated `Edzet.app` instance:** Launches ONE fresh instance in `/tmp/edzet-demos-<pid>-<ts>` with an ephemeral CDP port and `ELECTRON_RUN_AS_NODE` stripped, tracking only that isolated PID via `SingletonLock` / port.
- **100% dictation-free, background-throttle-proof typing:** Types via pure DOM `InputEvent` paced in **Node.js** (never running `setTimeout` loops inside Chromium's renderer and never dispatching CDP/OS key events), so typing never stalls when unfocused and macOS never triggers Dictation popups.
- **Non-fatal focus handling:** Optionally activates only the isolated PID once at launch (best-effort via System Events) and never aborts if another window has macOS focus — ScreenCaptureKit and DOM input continue cleanly.

## Running Headless Tests

```bash
node --check site/demos/record.mjs site/demos/lib/validate.mjs site/demos/lib/cdp.mjs site/demos/lib/runner.mjs
node --test site/demos/record.test.mjs
```
