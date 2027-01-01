#!/usr/bin/env node
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  IsolatedEdzetInstance,
  createIsolatedRunDirs,
  pickFreePort,
} from './lib/cdp.mjs'
import {
  installEventTap,
  recordSingleDemo,
  verifyRecorderPermissions,
  waitForAppReady,
} from './lib/runner.mjs'
import {
  buildAdHocManifest,
  checkBinary,
  filterDemos,
  formatBytes,
  formatShowcaseConfig,
  formatTimeoutMs,
  formatUiConfig,
  formatWindowConfig,
  loadManifest,
  loadPromptsFile,
  normalizePrompts,
  parseCliArgs,
  resolveOutputPath,
  resolveShowcaseConfig,
  resolveTimeoutMs,
  resolveUiConfig,
  resolveWindowConfig,
} from './lib/validate.mjs'

const __filename = fileURLToPath(import.meta.url)
const __dirname = path.dirname(__filename)
const REPO_ROOT = path.resolve(__dirname, '..', '..')
const DEFAULT_MANIFEST = path.join(__dirname, 'manifest.json')
const DEFAULT_APP_PATH = path.join(REPO_ROOT, 'release', 'Edzet.app')

function printHelp() {
  console.log(`Edzet Automated Demo Recording Runner (zero-dep Node ESM)

Usage:
  # 1. Single ad-hoc prompt (zero boilerplate)
  node site/demos/record.mjs --prompt "your prompt here" --out my-demo.mp4

  # 2. Plain prompts file (--- separated, # id | project headers, or paragraphs)
  node site/demos/record.mjs --prompts prompts.md --out-dir ./demos-out

  # 3. Declarative manifest (default: site/demos/manifest.json)
  node site/demos/record.mjs [--only id1,id2] [options]

Options:
  --prompt <text>      Run a single ad-hoc prompt with zero manifest boilerplate
  --out <path.mp4>     Output MP4 path for --prompt (default: demos-out/<slug>.mp4)
  --poster <path.png>  Output poster PNG for --prompt (default: <out>.png beside --out)
  --project <name>     Project name for --prompt (default: derived from --out / prompt)
  --prompts <file>     Load plain-text/Markdown prompts file (--- blocks, # id | project, or paragraphs)
  --out-dir <dir>      Output directory for --prompts / --prompt (default: ./demos-out)
  --manifest <path>    Path to declarative demo manifest (default: site/demos/manifest.json)
  --list               Print table of all demos, output paths, and existing file sizes
  --dry-run            Validate inputs, check Edzet.app/ffprobe/dirs, print execution plan (no GUI launch)
  --only <id1,id2,...> Run only the specified scenario IDs
  --skip <id1,id2,...> Skip the specified scenario IDs
  --harness <name>     Override default AI harness (default: codex)
  --model <id>         Override default AI model (default: gpt-6.2-sol)
  --preset <preset>    Override Auto-Trim preset (default: demo)
  --timeout <ms>       Optional per-turn AI timeout in ms (default: 0 = unlimited; waits for AI + sub-agents + synthesis)
  --window <WxH|max>   Override window size (default: maximize to full usable screen, or WxH e.g. 1280x880)
  --focus              Bring isolated Edzet window to foreground on launch (default: background via open -g)
  --no-sync-html       Disable automatic width/height sync in site/public/index.html after poster export
  --keyframes <dir>    Also extract start/mid/end keyframe PNGs via ffmpeg into <dir>
  --keep-tmp           Preserve the isolated /tmp/edzet-demos-* directory after exit
  --help, -h           Show this help message
`)
}

function padRight(str, len) {
  const s = String(str)
  return s.length >= len ? s : s + ' '.repeat(len - s.length)
}

function padLeft(str, len) {
  const s = String(str)
  return s.length >= len ? s : ' '.repeat(len - s.length) + s
}

function printTable(headers, rows, alignments = []) {
  const widths = headers.map((h, i) =>
    Math.max(h.length, ...rows.map(r => String(r[i] ?? '').length)),
  )
  const fmtRow = row =>
    row
      .map((cell, i) => (alignments[i] === 'right' ? padLeft(cell, widths[i]) : padRight(cell, widths[i])))
      .join('  ')
  console.log(fmtRow(headers))
  console.log(widths.map(w => '-'.repeat(w)).join('  '))
  for (const row of rows) {
    console.log(fmtRow(row))
  }
}

function existingSize(filePath) {
  try {
    return formatBytes(fs.statSync(filePath).size)
  } catch {
    return 'missing'
  }
}

function runList(demos, repoRoot) {
  const rows = demos.map(demo => {
    const absVideo = resolveOutputPath(repoRoot, demo.outVideo)
    const absPoster = resolveOutputPath(repoRoot, demo.outPoster)
    return [
      demo.id,
      demo.title,
      String(normalizePrompts(demo).length),
      demo.outVideo,
      existingSize(absVideo),
      demo.outPoster,
      existingSize(absPoster),
    ]
  })
  printTable(
    ['ID', 'Title', 'Turns', 'Video Output', 'Video Size', 'Poster Output', 'Poster Size'],
    rows,
    ['left', 'left', 'right', 'left', 'right', 'left', 'right'],
  )
  console.log(`\nTotal: ${demos.length} demo(s)`)
}

function runDryRun({ sourceLabel, manifest, demos, opts, repoRoot }) {
  const appPath = manifest.appPath ? resolveOutputPath(repoRoot, manifest.appPath) : DEFAULT_APP_PATH
  const appExists = fs.existsSync(appPath)
  const ffprobe = checkBinary('ffprobe')
  const ffmpeg = checkBinary('ffmpeg')

  const defaults = manifest.defaults || {}
  const effHarness = opts.harness || defaults.harness || 'codex'
  const effModel = opts.model || defaults.model || 'gpt-6.2-sol'
  const effPreset = opts.preset || defaults.preset || 'demo'
  const effTimeout = resolveTimeoutMs(opts.timeoutMs, null, defaults.timeoutMs, {
    overrideExplicit: opts.timeoutExplicit,
  })
  const effWindow = resolveWindowConfig(opts.window, null, defaults.window)
  const effUi = resolveUiConfig(null, defaults.ui)
  const effShowcase = resolveShowcaseConfig(null, defaults.showcase)

  const outputDirs = new Set()
  for (const demo of demos) {
    outputDirs.add(path.dirname(resolveOutputPath(repoRoot, demo.outVideo)))
    outputDirs.add(path.dirname(resolveOutputPath(repoRoot, demo.outPoster)))
  }
  if (opts.keyframes) {
    outputDirs.add(path.resolve(opts.keyframes))
  }

  console.log('Dry-Run Preflight Checks:')
  console.log(`  Source          : OK (${sourceLabel}, schemaVersion=${manifest.schemaVersion})`)
  console.log(`  Signed Edzet    : ${appExists ? 'OK' : 'MISSING'} (${appPath})`)
  console.log(`  ffprobe         : ${ffprobe.found ? `OK (${ffprobe.path})` : 'MISSING'}`)
  console.log(
    `  ffmpeg          : ${ffmpeg.found ? `OK (${ffmpeg.path})` : opts.keyframes ? 'MISSING (required for --keyframes)' : 'not found (optional unless --keyframes)'}`,
  )
  console.log(`  Isolation       : ONE Edzet.app instance in /tmp/edzet-demos-<pid>-<ts> (ephemeral CDP port, ELECTRON_RUN_AS_NODE stripped)`)
  console.log(`  Launch mode     : ${opts.background ? 'background (open -g; stays behind your active apps)' : 'foreground (--focus)'}`)
  console.log(`  Input mode      : Node-paced pure DOM InputEvent typing (~${defaults.typingDelayMs ?? 20}ms/char) + DOM .click() (zero key events, throttle-proof)`)
  console.log(`  Defaults        : harness=${effHarness}, model=${effModel}, preset=${effPreset}, timeout=${formatTimeoutMs(effTimeout)}, window=${formatWindowConfig(effWindow)}, ui=[${formatUiConfig(effUi)}], theme=${defaults.theme || 'light'}, accent=${defaults.accent || 'emerald'}`)
  console.log(`  Showcase        : ${formatShowcaseConfig(effShowcase)}`)
  console.log(`  HTML Sync       : ${opts.syncHtml ? 'enabled (auto-updates site/public/index.html poster width/height)' : 'disabled (--no-sync-html)'}`)
  console.log(`  Output dirs     :`)
  for (const dir of [...outputDirs].sort()) {
    const exists = fs.existsSync(dir)
    console.log(`    - ${dir} (${exists ? 'exists' : 'will be created'})`)
  }

  console.log(`\nExecution Plan (${demos.length} scenario${demos.length === 1 ? '' : 's'}):`)
  const rows = demos.map((demo, idx) => {
    const prompts = normalizePrompts(demo)
    const plugins = Array.isArray(demo.setup?.plugins)
      ? demo.setup.plugins.join(',')
      : [
          ...(demo.setup?.plugins?.enable || []).map(p => `+${p}`),
          ...(demo.setup?.plugins?.disable || []).map(p => `-${p}`),
        ].join(',') || 'default'
    const post = (demo.postActions || []).map(a => a.type).join(',') || '—'
    return [
      String(idx + 1),
      demo.id,
      demo.setup?.project || demo.id,
      String(demo.setup?.seedFiles?.length || 0),
      demo.setup?.openView || '—',
      plugins,
      String(prompts.length),
      post,
      opts.preset || demo.preset || defaults.preset || 'demo',
    ]
  })
  printTable(
    ['#', 'ID', 'Project', 'Seeds', 'View', 'Plugins', 'Turns', 'Post-Actions', 'Preset'],
    rows,
    ['right', 'left', 'left', 'right', 'left', 'left', 'right', 'left', 'left'],
  )

  const blockers = []
  if (!appExists) blockers.push(`Missing signed app bundle: ${appPath}`)
  if (!ffprobe.found) blockers.push('Missing ffprobe in PATH')
  if (opts.keyframes && !ffmpeg.found) blockers.push('Missing ffmpeg in PATH (needed for --keyframes)')

  if (blockers.length > 0) {
    console.error('\nDry-run detected missing prerequisites:')
    for (const b of blockers) console.error(`  - ${b}`)
    process.exitCode = 1
    return
  }

  console.log('\nDry-run passed. No Edzet.app window was launched.')
}

async function runLive({ manifest, demos, opts, repoRoot }) {
  const appPath = manifest.appPath ? resolveOutputPath(repoRoot, manifest.appPath) : DEFAULT_APP_PATH
  if (!fs.existsSync(appPath)) {
    throw new Error(`Signed Edzet.app not found at ${appPath}. Build it first with "make build".`)
  }
  const ffprobe = checkBinary('ffprobe')
  if (!ffprobe.found) {
    throw new Error('ffprobe is required to validate exported MP4 files but was not found in PATH.')
  }
  if (opts.keyframes && !checkBinary('ffmpeg').found) {
    throw new Error('ffmpeg is required when --keyframes is set but was not found in PATH.')
  }

  const dirs = createIsolatedRunDirs()
  const port = await pickFreePort()
  const initialWindow = resolveWindowConfig(opts.window, demos[0]?.window, manifest.defaults?.window)
  const instance = new IsolatedEdzetInstance({
    appPath,
    dirs,
    port,
    keepTmp: opts.keepTmp,
    background: opts.background,
    initialWindow,
  })
  instance.installSignalHandlers()

  console.log(`Launching ONE isolated Edzet.app instance...`)
  console.log(`  App        : ${appPath}`)
  console.log(`  Temp root  : ${dirs.root}${opts.keepTmp ? ' (--keep-tmp)' : ''}`)
  console.log(`  CDP port   : 127.0.0.1:${port}`)
  console.log(`  Window     : ${formatWindowConfig(initialWindow)} (${opts.background ? 'background, no focus steal' : 'foreground --focus'})`)

  const results = []
  const failures = []

  try {
    const cdp = await instance.launch()
    await waitForAppReady(cdp)
    await installEventTap(cdp)
    const perms = await verifyRecorderPermissions(cdp)
    console.log(
      `Recorder permissions verified (screenRecording=${perms.screenRecording}, isolated PID=${instance.pid || 'tracked'}).`,
    )

    for (const demo of demos) {
      try {
        const res = await recordSingleDemo({
          cdp,
          demo,
          defaults: manifest.defaults || {},
          repoRoot,
          dirs,
          instance,
          overrides: {
            harness: opts.harness,
            model: opts.model,
            preset: opts.preset,
            timeoutMs: opts.timeoutMs,
            timeoutExplicit: opts.timeoutExplicit,
            window: opts.window,
            keyframes: opts.keyframes,
            syncHtml: opts.syncHtml,
            background: opts.background,
          },
        })
        results.push(res)
      } catch (err) {
        console.error(`[${demo.id}] FAILED: ${err.message}`)
        failures.push({ id: demo.id, error: err.message })
      }
    }
  } finally {
    await instance.close()
  }

  if (results.length > 0) {
    console.log('\nRecording Summary:')
    const rows = results.map(r => [
      r.id,
      `${r.probe.width}x${r.probe.height}`,
      r.probe.codec,
      `${r.probe.fps}`,
      `${r.breakdown?.workRawSec ?? r.rawDurationSec ?? '?'}s -> ${r.breakdown?.workTrimmedSec ?? r.probe.durationSec}s`,
      `${r.breakdown?.showcaseDurationSec ?? 0}s`,
      `${r.probe.durationSec}s`,
      formatBytes(r.probe.bytes),
      r.probe.hasAudio ? 'YES (!)' : 'none',
      formatBytes(r.posterBytes),
      r.htmlSynced ? 'synced' : '—',
    ])
    printTable(
      ['ID', 'Resolution', 'Codec', 'FPS', 'Work Raw->Trim', 'Showcase 1x', 'Total', 'MP4 Size', 'Audio', 'Poster', 'HTML'],
      rows,
      ['left', 'right', 'left', 'right', 'right', 'right', 'right', 'right', 'left', 'right', 'left'],
    )

    const previewUrls = results.filter(r => r.previewUrl)
    if (previewUrls.length > 0) {
      console.log('\nLocal Preview Links:')
      for (const r of previewUrls) {
        console.log(`  - ${r.id}: ${r.previewUrl}`)
      }
    }
  }

  if (failures.length > 0) {
    console.error(`\n${failures.length} demo(s) failed:`)
    for (const f of failures) {
      console.error(`  - ${f.id}: ${f.error}`)
    }
    process.exitCode = 1
  }
}

async function main() {
  const opts = parseCliArgs(process.argv.slice(2))
  if (opts.help) {
    printHelp()
    return
  }

  let sourceLabel = ''
  let manifest = null
  let outputBaseRoot = REPO_ROOT

  if (opts.prompt !== null) {
    outputBaseRoot = process.cwd()
    manifest = buildAdHocManifest({
      prompt: opts.prompt,
      out: opts.out ? path.resolve(opts.out) : null,
      poster: opts.poster ? path.resolve(opts.poster) : null,
      outDir: opts.outDir ? path.resolve(opts.outDir) : path.resolve('demos-out'),
      project: opts.project,
    })
    sourceLabel = 'ad-hoc --prompt'
  } else if (opts.prompts) {
    outputBaseRoot = process.cwd()
    const resolvedOutDir = opts.outDir ? path.resolve(opts.outDir) : path.resolve('demos-out')
    const loaded = loadPromptsFile(opts.prompts, { outDir: resolvedOutDir })
    manifest = loaded.manifest
    sourceLabel = loaded.absPath
  } else {
    const manifestPath = opts.manifest ? path.resolve(opts.manifest) : DEFAULT_MANIFEST
    const loaded = loadManifest(manifestPath)
    manifest = loaded.manifest
    sourceLabel = loaded.absPath
  }

  const selected = filterDemos(manifest.demos, { only: opts.only, skip: opts.skip })

  if (selected.length === 0) {
    console.log('No demos matched the current --only / --skip filters.')
    return
  }

  if (opts.list) {
    runList(selected, outputBaseRoot)
    return
  }

  if (opts.dryRun) {
    runDryRun({ sourceLabel, manifest, demos: selected, opts, repoRoot: REPO_ROOT })
    return
  }

  await runLive({ manifest, demos: selected, opts, repoRoot: REPO_ROOT })
}

main().catch(err => {
  console.error(`Error: ${err.message}`)
  process.exitCode = 1
})
