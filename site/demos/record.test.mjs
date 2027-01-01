import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import {
  DEFAULT_SHOWCASE_CONFIG,
  buildAdHocManifest,
  derivePosterPath,
  filterDemos,
  formatShowcaseConfig,
  formatTimeoutMs,
  formatUiConfig,
  loadManifest,
  normalizePrompts,
  parseCliArgs,
  parseFrameRate,
  parsePromptsFileContent,
  parseWindowArg,
  resolveShowcaseConfig,
  resolveTimeoutMs,
  resolveUiConfig,
  resolveWindowConfig,
  syncPosterDimensionsInHtml,
  validateManifest,
} from './lib/validate.mjs'
import {
  buildIsolatedLaunchEnv,
  buildOpenLaunchArgs,
  isProcessAlive,
  isSafeTempDir,
  parseSingletonLockPid,
  seedInitialWindowState,
} from './lib/cdp.mjs'
import {
  activateHtmlDesignPreview,
  buildAppearanceOverrides,
  buildAutoTrimOptions,
  chunkPromptText,
  classifyShowcaseKind,
  collapseWorkspaceToolsRail,
  computeCutsBreakdown,
  ensureWindowFocused,
  findDocumentBySeedPath,
  fitCanvasToView,
  formatElapsedClock,
  isSubagentActiveStatus,
  isTerminalAiRunEvent,
  normalizeAccentHex,
  orderShowcaseFiles,
  prepareSpreadsheetShowcase,
  protectRangeInCuts,
  selectShowcaseFiles,
  smoothScrollHtmlDesignIframe,
  typePromptViaDomInput,
  waitForAIComplete,
  waitForAiRunCompletion,
} from './lib/runner.mjs'

const __filename = fileURLToPath(import.meta.url)
const __dirname = path.dirname(__filename)
const MANIFEST_PATH = path.join(__dirname, 'manifest.json')
const REPO_ROOT = path.resolve(__dirname, '..', '..')

const EXPECTED_23_IDS = [
  'documents',
  'citations',
  'html-design',
  'sheets',
  'sankey',
  'runtimes',
  'slides',
  'presenter',
  'design',
  'split-layers',
  'canvas',
  'browser',
  'reading-trail',
  'browser-extensions',
  'ai-chat',
  'skills',
  'mcp',
  'voice-usage',
  'screen-recorder',
  'panels',
  'plugins',
  'appearance',
  'dhivehi-features',
]

test('starter manifest validates cleanly and covers all 23 landing-page feature tiles', () => {
  const { manifest } = loadManifest(MANIFEST_PATH)
  assert.equal(manifest.schemaVersion, 1)
  assert.deepEqual(manifest.defaults.window, { maximize: true })
  assert.deepEqual(manifest.defaults.ui, { chatWidth: 520, uiFontSize: 15.5, uiIconSize: 17 })
  assert.deepEqual(manifest.defaults.showcase, {
    enabled: true,
    holdMs: 2600,
    scrollStepMs: 1400,
    excludeKinds: ['browser', 'reading-trail', 'web'],
    order: ['document', 'html-design', 'spreadsheet', 'presentation', 'design', 'canvas'],
  })
  assert.equal(manifest.demos.length, 23)
  assert.deepEqual(
    manifest.demos.map(d => d.id),
    EXPECTED_23_IDS,
  )

  const documentsDemo = manifest.demos.find(d => d.id === 'documents')
  assert.equal(documentsDemo.setup.project, 'Maternity Rights')
  assert.equal(documentsDemo.setup.openFile, undefined)
  assert.deepEqual(documentsDemo.setup.seedFiles, [])
  assert.equal(documentsDemo.timeoutMs, undefined)

  const sheetsDemo = manifest.demos.find(d => d.id === 'sheets')
  assert.equal(sheetsDemo.title, 'Formulas')
  assert.equal(sheetsDemo.outVideo, 'site/public/video/features/sheets.mp4')
  assert.equal(sheetsDemo.outPoster, 'site/public/img/ui/sheets.png')
  assert.equal(sheetsDemo.timeoutMs, undefined)

  // Zero arbitrary wall-clock timeouts anywhere in manifest.json (defaults.timeoutMs === 0, no per-demo cutoffs).
  assert.equal(manifest.defaults.timeoutMs, 0)
  for (const demo of manifest.demos) {
    assert.equal(
      demo.timeoutMs,
      undefined,
      `demo "${demo.id}" should not hardcode a wall-clock timeoutMs`,
    )
  }
  assert.equal(sheetsDemo.setup.project, 'K-Beauty Shop')
  assert.equal(sheetsDemo.setup.openFile, undefined)
  assert.deepEqual(sheetsDemo.setup.seedFiles, [])
  assert.deepEqual(sheetsDemo.setup.plugins, {
    enable: ['recorder', 'html-design'],
    disable: ['dhivehi-thaana'],
  })
  assert.equal(
    sheetsDemo.prompt,
    'thinking of starting a small instagram k-beauty shop in malé importing beauty of joseon sunscreen, anua toner, cosrx snail mucin, laneige lip mask and the ordinary niacinamide from yesstyle (about 20 each). can u use subagents to check actual maldives customs duty/gst and bml card vs street dollar rates, make a sheet figuring out my real landed cost and what mvr prices i need to actually make 30% profit with a chart, design a cute clean price list i can send customers, make an instagram launch poster, and put everything on a canvas?',
  )

  // Verify every manifest demo has canonical site/public output paths and at least one prompt.
  for (const demo of manifest.demos) {
    assert.match(demo.outVideo, /^site\/public\/video\/features\/[a-z0-9-]+\.mp4$/, `${demo.id} outVideo path`)
    assert.match(demo.outPoster, /^site\/public\/img\/ui\/[a-z0-9-]+\.png$/, `${demo.id} outPoster path`)
    assert.ok(normalizePrompts(demo).length >= 1, `${demo.id} must have at least one prompt`)
  }
})

test('manifest validation rejects invalid schemas, duplicate IDs, traversal seed paths, and bad presets', () => {
  const bad = validateManifest({
    schemaVersion: 2,
    defaults: { preset: 'not-a-preset', theme: 'neon', timeoutMs: 10 },
    demos: [
      {
        id: 'Bad ID',
        title: '',
        outVideo: 'foo.webm',
        outPoster: 'bar.jpg',
        prompt: 'a',
        prompts: ['b'],
        setup: {
          openView: 'nonexistent-view',
          seedFiles: [{ path: '../escape.edzet', content: 'x', trust: 'yes' }],
        },
        postActions: [{ type: 'unknownAction' }],
      },
    ],
  })
  assert.equal(bad.valid, false)
  assert.ok(bad.errors.length >= 10, `Expected >= 10 validation errors, got ${bad.errors.length}`)
})

test('CLI flag parsing and --only / --skip filtering work accurately', () => {
  const parsed = parseCliArgs([
    '--only',
    'documents,sheets',
    '--skip=sheets',
    '--harness',
    'codex',
    '--model=gpt-6.2-sol',
    '--preset',
    'punchy',
    '--keyframes',
    '/tmp/kf',
    '--keep-tmp',
    '--dry-run',
  ])
  assert.deepEqual(parsed.only, ['documents', 'sheets'])
  assert.deepEqual(parsed.skip, ['sheets'])
  assert.equal(parsed.harness, 'codex')
  assert.equal(parsed.model, 'gpt-6.2-sol')
  assert.equal(parsed.preset, 'punchy')
  assert.equal(parsed.keyframes, '/tmp/kf')
  assert.equal(parsed.keepTmp, true)
  assert.equal(parsed.dryRun, true)

  const { manifest } = loadManifest(MANIFEST_PATH)
  const filtered = filterDemos(manifest.demos, { only: parsed.only, skip: parsed.skip })
  assert.deepEqual(
    filtered.map(d => d.id),
    ['documents'],
  )

  assert.throws(() => filterDemos(manifest.demos, { only: ['does-not-exist'] }), /Unknown demo ID/)
  assert.throws(() => filterDemos(manifest.demos, { skip: ['nope'] }), /Unknown demo ID/)
  assert.throws(() => parseCliArgs(['--preset', 'invalid']), /Invalid --preset/)
  assert.throws(() => parseCliArgs(['--unknown-flag']), /Unknown argument/)

  const winExplicit = parseCliArgs(['--window', '1920x1080'])
  assert.deepEqual(winExplicit.window, { maximize: false, width: 1920, height: 1080 })
  const winEq = parseCliArgs(['--window=1280x880'])
  assert.deepEqual(winEq.window, { maximize: false, width: 1280, height: 880 })
  const winMax = parseCliArgs(['--window=maximize'])
  assert.deepEqual(winMax.window, { maximize: true })
  assert.throws(() => parseWindowArg('100x100'), /Invalid --window/)
  assert.throws(() => parseWindowArg('wide'), /Invalid --window/)

  assert.deepEqual(
    resolveWindowConfig(null, null, { maximize: true }),
    { maximize: true },
  )
  assert.deepEqual(
    resolveWindowConfig(null, { width: 1440, height: 900 }, { maximize: true }),
    { maximize: false, width: 1440, height: 900 },
  )
  assert.deepEqual(
    resolveWindowConfig({ maximize: false, width: 1600, height: 1000 }, { maximize: true }, { maximize: true }),
    { maximize: false, width: 1600, height: 1000 },
  )

  const badWin = validateManifest({
    schemaVersion: 1,
    defaults: { window: { maximize: false, width: 1200 } },
    demos: [
      {
        id: 'ok',
        title: 'OK',
        outVideo: 'site/public/video/features/ok.mp4',
        outPoster: 'site/public/img/ui/ok.png',
        prompt: 'hello',
        window: { width: 300, height: 200 },
      },
    ],
  })
  assert.equal(badWin.valid, false)
  assert.ok(badWin.errors.some(e => e.includes('manifest.defaults.window')))
  assert.ok(badWin.errors.some(e => e.includes('demo "ok": window')))

  // UI config validation, per-demo overrides, and edzet.appearance.v1 mapping.
  assert.deepEqual(
    resolveUiConfig({ chatWidth: 560 }, { chatWidth: 520, uiFontSize: 15.5, uiIconSize: 17 }),
    { chatWidth: 560, uiFontSize: 15.5, uiIconSize: 17 },
  )
  assert.equal(
    formatUiConfig({ chatWidth: 520, uiFontSize: 15.5, uiIconSize: 17 }),
    'chatWidth=520px, uiFontSize=15.5px, uiIconSize=17px',
  )
  assert.deepEqual(
    buildAppearanceOverrides(
      { 'ui-radius': 10, 'tools-width': 420 },
      { chatWidth: 520, uiFontSize: 15.5, uiIconSize: 17 },
    ),
    {
      'ui-radius': 10,
      'chat-width': 520,
      'ui-font-size': 15.5,
      'ui-icon-size': 17,
    },
  )

  const badUi = validateManifest({
    schemaVersion: 1,
    defaults: { ui: { chatWidth: 100, uiFontSize: 25, bogusKey: 5 } },
    demos: [
      {
        id: 'ok',
        title: 'OK',
        outVideo: 'site/public/video/features/ok.mp4',
        outPoster: 'site/public/img/ui/ok.png',
        prompt: 'hello',
        ui: { uiIconSize: 50 },
      },
    ],
  })
  assert.equal(badUi.valid, false)
  assert.ok(badUi.errors.some(e => e.includes('manifest.defaults.ui.chatWidth')))
  assert.ok(badUi.errors.some(e => e.includes('manifest.defaults.ui.uiFontSize')))
  assert.ok(badUi.errors.some(e => e.includes('manifest.defaults.ui.bogusKey')))
  assert.ok(badUi.errors.some(e => e.includes('demo "ok": ui.uiIconSize')))
})

test('zero forbidden CDP key-event dispatch calls exist anywhere in site/demos/', () => {
  const forbidden = 'Input.' + 'dispatchKeyEvent'
  const filesToScan = [
    path.join(__dirname, 'record.mjs'),
    path.join(__dirname, 'manifest.json'),
    path.join(__dirname, 'lib', 'cdp.mjs'),
    path.join(__dirname, 'lib', 'runner.mjs'),
    path.join(__dirname, 'lib', 'validate.mjs'),
  ]
  for (const file of filesToScan) {
    const content = fs.readFileSync(file, 'utf8')
    assert.equal(
      content.includes(forbidden),
      false,
      `${path.basename(file)} must NEVER contain ${forbidden}`,
    )
  }
})

test('isolated launch env, SingletonLock PID parsing, and temp-dir cleanup guards are safe', () => {
  const env = buildIsolatedLaunchEnv(
    { PATH: '/usr/bin', ELECTRON_RUN_AS_NODE: '1', HOME: '/Users/test' },
    {
      dataDir: '/tmp/edzet-demos-123-456/data',
      electronDir: '/tmp/edzet-demos-123-456/electron',
      vaultDir: '/tmp/edzet-demos-123-456/init-vault',
    },
  )
  assert.equal('ELECTRON_RUN_AS_NODE' in env, false)
  assert.equal(env.EDZET_DATA_DIR, '/tmp/edzet-demos-123-456/data')
  assert.equal(env.EDZET_USER_DATA, '/tmp/edzet-demos-123-456/electron')
  assert.equal(env.EDZET_VAULT_DIR, '/tmp/edzet-demos-123-456/init-vault')
  assert.equal(env.PATH, '/usr/bin')

  assert.equal(parseSingletonLockPid('MacBook-Pro.local-54321'), 54321)
  assert.equal(parseSingletonLockPid('host-name-with-dashes-9876'), 9876)
  assert.equal(parseSingletonLockPid('invalid-lock'), null)
  assert.equal(parseSingletonLockPid('host-1'), null)

  assert.equal(isSafeTempDir('/tmp/edzet-demos-1234-1700000000000'), true)
  assert.equal(isSafeTempDir('/tmp/edzet-demos-1234-1700000000000/..'), false)
  assert.equal(isSafeTempDir('/Users/strawberry/Library/Application Support/Edzet'), false)
  assert.equal(isSafeTempDir('/tmp/other-folder'), false)
  assert.equal(isSafeTempDir('/'), false)

  const tmpElectronDir = fs.mkdtempSync('/tmp/edzet-window-state-test-')
  try {
    const maxSeed = seedInitialWindowState(tmpElectronDir, { maximize: true })
    assert.deepEqual(JSON.parse(fs.readFileSync(maxSeed.statePath, 'utf8')), {
      width: 1920,
      height: 1080,
      maximized: true,
    })
    const sizedSeed = seedInitialWindowState(tmpElectronDir, { maximize: false, width: 1440, height: 900 })
    assert.deepEqual(JSON.parse(fs.readFileSync(sizedSeed.statePath, 'utf8')), {
      width: 1440,
      height: 900,
      maximized: false,
    })
  } finally {
    fs.rmSync(tmpElectronDir, { recursive: true, force: true })
  }
})

test('helper utilities match seed paths, AI terminal events, and ffprobe frame rates', () => {
  const docs = [
    { id: 'doc-1', title: 'Cohort Revenue Sensitivity', path: 'Cohort-Monte-Carlo.edzet' },
    { id: 'doc-2', title: 'Q4-Board-Brief' },
    { id: 'doc-3', title: 'Maternity Leave & HR Response' },
  ]
  assert.equal(findDocumentBySeedPath(docs, 'Cohort-Monte-Carlo.edzet')?.id, 'doc-1')
  assert.equal(findDocumentBySeedPath(docs, 'Q4-Board-Brief.edzet')?.id, 'doc-2')
  assert.equal(
    findDocumentBySeedPath(docs, 'Maternity-Leave-HR-Brief.edzet', [
      { path: 'Maternity-Leave-HR-Brief.edzet', content: '---\ntitle: Maternity Leave & HR Response\n---\n# Hi' },
    ])?.id,
    'doc-3',
  )

  assert.equal(isTerminalAiRunEvent({ kind: 'done' }), true)
  assert.equal(isTerminalAiRunEvent({ kind: 'status', status: 'completed' }), true)
  assert.equal(isTerminalAiRunEvent({ kind: 'status', status: 'failed' }), true)
  assert.equal(isTerminalAiRunEvent({ kind: 'status', status: 'running' }), false)
  assert.equal(isTerminalAiRunEvent({ kind: 'delta', text: 'hello' }), false)

  assert.equal(isSubagentActiveStatus('queued'), true)
  assert.equal(isSubagentActiveStatus('running'), true)
  assert.equal(isSubagentActiveStatus('done'), false)
  assert.equal(isSubagentActiveStatus('failed'), false)
  assert.equal(isSubagentActiveStatus('cancelled'), false)

  // Blank-project scenario (no openFile, seedFiles: []) validates cleanly.
  const blankProjectCheck = validateManifest({
    schemaVersion: 1,
    demos: [
      {
        id: 'blank-demo',
        title: 'Blank Demo',
        outVideo: 'site/public/video/features/blank.mp4',
        outPoster: 'site/public/img/ui/blank.png',
        setup: { project: 'Fresh Workspace', seedFiles: [] },
        prompt: 'build everything from scratch',
      },
    ],
  })
  assert.equal(blankProjectCheck.valid, true)

  assert.equal(parseFrameRate('30/1'), 30)
  assert.equal(parseFrameRate('30000/1001').toFixed(2), '29.97')
  assert.equal(parseFrameRate('0/0'), 0)

  assert.equal(normalizeAccentHex('emerald'), '#087450')
  assert.equal(normalizeAccentHex('#2563EB'), '#2563eb')
  assert.equal(normalizeAccentHex('unknown'), '#087450')
})

test('CLI --list and --dry-run render non-empty tables without launching Edzet.app', () => {
  const cliPath = path.join(__dirname, 'record.mjs')
  const listOut = execFileSync(process.execPath, [cliPath, '--list'], { encoding: 'utf8' })
  assert.match(listOut, /Total: 23 demo\(s\)/)
  assert.match(listOut, /documents\s+Rich documents\s+1\s+site\/public\/video\/features\/documents\.mp4\s+\S+/)
  assert.match(listOut, /appearance\s+Appearance\s+2\s+site\/public\/video\/features\/appearance\.mp4/)

  const dryOut = execFileSync(
    process.execPath,
    [cliPath, '--dry-run', '--only', 'documents,sheets,presenter'],
    { encoding: 'utf8' },
  )
  assert.match(dryOut, /Execution Plan \(3 scenarios\):/)
  assert.match(dryOut, /1\s+documents\s+Maternity Rights\s+0\s+—/)
  assert.match(dryOut, /2\s+sheets\s+K-Beauty Shop\s+0\s+—\s+\+recorder,\+html-design,-dhivehi-thaana/)
  assert.match(dryOut, /window=maximize \(full usable screen\)/)
  assert.match(dryOut, /ui=\[chatWidth=520px, uiFontSize=15\.5px, uiIconSize=17px\]/)
  assert.match(dryOut, /Showcase\s+: enabled \(hold=2600ms, scroll=1400ms/)
  assert.match(dryOut, /Dry-run passed\. No Edzet\.app window was launched\./)
})

function assertContiguousPartition(segments, expectedStart, expectedEnd) {
  assert.ok(Array.isArray(segments) && segments.length > 0, 'segments must be non-empty')
  assert.equal(segments[0].srcStartMs, expectedStart, 'timeline must start at expectedStart')
  assert.equal(
    segments[segments.length - 1].srcEndMs,
    expectedEnd,
    'timeline must end at expectedEnd',
  )
  const ids = new Set()
  for (let i = 0; i < segments.length; i++) {
    const seg = segments[i]
    assert.ok(seg.srcEndMs > seg.srcStartMs, `segment ${i} must have positive duration`)
    if (i > 0) {
      assert.equal(
        seg.srcStartMs,
        segments[i - 1].srcEndMs,
        `segment ${i} must be contiguous with segment ${i - 1} (no gaps or overlaps)`,
      )
    }
    assert.ok(seg.id && !ids.has(seg.id), `segment ${i} must have a unique id`)
    ids.add(seg.id)
  }
}

test('protectRangeInCuts splits mid-segment, forces 1x keep in range, preserves 0..dur partition, and leaves work phase untouched', () => {
  const baseCuts = {
    schemaVersion: 1,
    takeId: 'take-1',
    canvas: { aspectRatio: 'source' },
    segments: [
      { id: 's1', srcStartMs: 0, srcEndMs: 12000, action: 'speed', speed: 3.0, reason: 'typing' },
      { id: 's2', srcStartMs: 12000, srcEndMs: 50000, action: 'speed', speed: 6.0, reason: 'ai_thinking' },
      { id: 's3', srcStartMs: 50000, srcEndMs: 64000, action: 'cut', speed: 1.0, reason: 'idle' },
      { id: 's4', srcStartMs: 64000, srcEndMs: 78000, action: 'speed', speed: 2.5, reason: 'agent_tools' },
      { id: 's5', srcStartMs: 78000, srcEndMs: 90000, action: 'cut', speed: 1.0, reason: 'idle' },
    ],
    camera: [],
  }

  // Case 1: Protected showcase starts mid-segment (inside s3) and runs to take end (90000).
  const tailProtected = protectRangeInCuts(baseCuts, 55000, 90000)
  assertContiguousPartition(tailProtected.segments, 0, 90000)
  assert.deepEqual(tailProtected.segments, [
    { id: 's1', srcStartMs: 0, srcEndMs: 12000, action: 'speed', speed: 3.0, reason: 'typing' },
    { id: 's2', srcStartMs: 12000, srcEndMs: 50000, action: 'speed', speed: 6.0, reason: 'ai_thinking' },
    { id: 's3', srcStartMs: 50000, srcEndMs: 55000, action: 'cut', speed: 1.0, reason: 'idle' },
    { id: 's4', srcStartMs: 55000, srcEndMs: 90000, action: 'keep', speed: 1.0, reason: 'showcase' },
  ])

  // Case 2: Protected range starts AND ends mid-segment (inside s2 and inside s4).
  const midProtected = protectRangeInCuts(baseCuts, 40000, 70000)
  assertContiguousPartition(midProtected.segments, 0, 90000)
  assert.deepEqual(midProtected.segments, [
    { id: 's1', srcStartMs: 0, srcEndMs: 12000, action: 'speed', speed: 3.0, reason: 'typing' },
    { id: 's2', srcStartMs: 12000, srcEndMs: 40000, action: 'speed', speed: 6.0, reason: 'ai_thinking' },
    { id: 's3', srcStartMs: 40000, srcEndMs: 70000, action: 'keep', speed: 1.0, reason: 'showcase' },
    { id: 's4', srcStartMs: 70000, srcEndMs: 78000, action: 'speed', speed: 2.5, reason: 'agent_tools' },
    { id: 's5', srcStartMs: 78000, srcEndMs: 90000, action: 'cut', speed: 1.0, reason: 'idle' },
  ])

  // Case 3: Single-segment take split in the middle.
  const singleSeg = {
    takeId: 'take-2',
    segments: [{ id: 's1', srcStartMs: 0, srcEndMs: 30000, action: 'speed', speed: 4.0, reason: 'ai_thinking' }],
  }
  const splitSingle = protectRangeInCuts(singleSeg, 10000, 20000)
  assertContiguousPartition(splitSingle.segments, 0, 30000)
  assert.equal(splitSingle.segments.length, 3)
  assert.equal(splitSingle.segments[0].action, 'speed')
  assert.equal(splitSingle.segments[1].action, 'keep')
  assert.equal(splitSingle.segments[1].speed, 1.0)
  assert.equal(splitSingle.segments[2].action, 'speed')

  // Case 4: Clamped out-of-bounds range and empty range are safe and preserve invariants.
  const clamped = protectRangeInCuts(baseCuts, 80000, 150000)
  assertContiguousPartition(clamped.segments, 0, 90000)
  const lastSeg = clamped.segments[clamped.segments.length - 1]
  assert.equal(lastSeg.srcStartMs, 80000)
  assert.equal(lastSeg.srcEndMs, 90000)
  assert.equal(lastSeg.action, 'keep')
  assert.equal(lastSeg.speed, 1.0)

  const noop = protectRangeInCuts(baseCuts, 50000, 50000)
  assertContiguousPartition(noop.segments, 0, 90000)
  assert.equal(noop.segments.length, baseCuts.segments.length)
})

test('orderShowcaseFiles and selectShowcaseFiles exclude browser tabs and sort docs -> html-design -> sheets -> slides -> design -> canvas', () => {
  const mixedDocs = [
    { id: 'c1', kind: 'canvas', title: 'K-Beauty Launch Board', createdAt: '2027-01-01T00:06:00Z' },
    { id: 'b1', kind: 'browser', title: 'Maldives Customs Tariff Search', createdAt: '2027-01-01T00:01:00Z' },
    { id: 'rt1', kind: 'reading-trail', title: 'YesStyle Trail', createdAt: '2027-01-01T00:01:30Z' },
    { id: 'w1', kind: 'web', title: 'BML Rates Page', createdAt: '2027-01-01T00:01:45Z' },
    { id: 'des1', kind: 'design', title: 'Instagram Launch Poster', createdAt: '2027-01-01T00:05:00Z' },
    { id: 'sh1', kind: 'spreadsheet', title: 'Landed Cost & Margin Model', createdAt: '2027-01-01T00:03:00Z' },
    { id: 'sl1', kind: 'presentation', title: 'Launch Deck', createdAt: '2027-01-01T00:04:00Z' },
    {
      id: 'hd1',
      kind: 'document',
      title: 'Customer Price List',
      htmlCss: 'body { background: #fff7fb; }',
      createdAt: '2027-01-01T00:02:30Z',
    },
    { id: 'doc2', kind: 'note', title: 'Customs & FX Notes', createdAt: '2027-01-01T00:02:10Z' },
    { id: 'doc1', kind: 'document', title: 'Import Strategy Brief', createdAt: '2027-01-01T00:02:00Z' },
  ]

  assert.equal(classifyShowcaseKind(mixedDocs.find(d => d.id === 'hd1')), 'html-design')
  assert.equal(classifyShowcaseKind(mixedDocs.find(d => d.id === 'doc1')), 'document')
  assert.equal(classifyShowcaseKind(mixedDocs.find(d => d.id === 'doc2')), 'document')

  const ordered = orderShowcaseFiles(mixedDocs)
  assert.deepEqual(
    ordered.map(d => d.id),
    ['doc1', 'doc2', 'hd1', 'sh1', 'sl1', 'des1', 'c1'],
  )
  assert.deepEqual(
    ordered.map(d => d.showcaseKind),
    ['document', 'document', 'html-design', 'spreadsheet', 'presentation', 'design', 'canvas'],
  )

  // selectShowcaseFiles filters to newly created or newly modified docs relative to beforeSnapshot.
  const beforeSnapshot = {
    ids: new Set(['doc1', 'doc2']),
    byId: new Map([
      ['doc1', { id: 'doc1', version: 1, updatedAt: '2027-01-01T00:00:00Z', bodyLen: 50, htmlCss: '' }],
      ['doc2', { id: 'doc2', version: 1, updatedAt: '2027-01-01T00:00:00Z', bodyLen: 40, htmlCss: '' }],
    ]),
  }
  const afterDocs = [
    { id: 'doc1', kind: 'document', title: 'Unchanged Seed', version: 1, updatedAt: '2027-01-01T00:00:00Z', body: 'x'.repeat(50), htmlCss: '' },
    { id: 'doc2', kind: 'document', title: 'Modified Seed', version: 2, updatedAt: '2027-01-01T00:03:00Z', body: 'y'.repeat(120), htmlCss: '' },
    { id: 'b2', kind: 'browser', title: 'Research Tab', version: 1 },
    { id: 'sh2', kind: 'spreadsheet', title: 'New Sheet', version: 1 },
    { id: 'c2', kind: 'canvas', title: 'New Canvas', version: 1 },
  ]
  const selected = selectShowcaseFiles(afterDocs, beforeSnapshot)
  assert.deepEqual(
    selected.map(d => d.id),
    ['doc2', 'sh2', 'c2'],
  )

  // Plain Set snapshot also works (selects only brand-new IDs).
  const selectedFromSet = selectShowcaseFiles(afterDocs, new Set(['doc1', 'doc2']))
  assert.deepEqual(
    selectedFromSet.map(d => d.id),
    ['sh2', 'c2'],
  )
})

test('showcase config and autoTrimOverrides validate cleanly and long-run auto-trim accelerates multi-agent work phase', () => {
  const defaultResolved = resolveShowcaseConfig(null, null)
  assert.equal(defaultResolved.enabled, true)
  assert.equal(defaultResolved.holdMs, DEFAULT_SHOWCASE_CONFIG.holdMs)
  assert.equal(defaultResolved.scrollStepMs, DEFAULT_SHOWCASE_CONFIG.scrollStepMs)
  assert.match(formatShowcaseConfig(defaultResolved), /enabled \(hold=2600ms, scroll=1400ms/)
  assert.equal(formatShowcaseConfig({ enabled: false }), 'disabled')

  const mergedShowcase = resolveShowcaseConfig({ holdMs: 3200 }, { scrollStepMs: 1600 })
  assert.equal(mergedShowcase.enabled, true)
  assert.equal(mergedShowcase.holdMs, 3200)
  assert.equal(mergedShowcase.scrollStepMs, 1600)

  const validCheck = validateManifest({
    schemaVersion: 1,
    defaults: {
      showcase: {
        enabled: true,
        holdMs: 2600,
        scrollStepMs: 1400,
        excludeKinds: ['browser', 'reading-trail', 'web'],
        order: ['document', 'html-design', 'spreadsheet', 'presentation', 'design', 'canvas'],
      },
      autoTrimOverrides: {
        agent_browsing: { action: 'speed', speed: 6 },
      },
    },
    demos: [
      {
        id: 'kbeauty',
        title: 'Formulas',
        outVideo: 'site/public/video/features/kbeauty.mp4',
        outPoster: 'site/public/img/ui/kbeauty.png',
        prompt: 'build kit',
        showcase: { holdMs: 2800 },
        autoTrimOverrides: { agent_tools: { action: 'speed', speed: 3.5 } },
      },
    ],
  })
  assert.equal(validCheck.valid, true, `Expected valid manifest, got errors: ${validCheck.errors.join('; ')}`)

  const invalidCheck = validateManifest({
    schemaVersion: 1,
    defaults: {
      showcase: {
        enabled: 'yes',
        holdMs: 50,
        scrollStepMs: 99999,
        excludeKinds: [''],
        order: [],
        unknownField: true,
      },
      autoTrimOverrides: {
        fake_category: { action: 'speed', speed: 2 },
        agent_browsing: { action: 'warp', speed: 50 },
      },
    },
    demos: [
      {
        id: 'bad-demo',
        title: 'Bad',
        outVideo: 'site/public/video/features/bad.mp4',
        outPoster: 'site/public/img/ui/bad.png',
        prompt: 'hello',
        showcase: 'nope',
      },
    ],
  })
  assert.equal(invalidCheck.valid, false)
  assert.ok(invalidCheck.errors.some(e => e.includes('defaults.showcase.enabled')))
  assert.ok(invalidCheck.errors.some(e => e.includes('defaults.showcase.holdMs')))
  assert.ok(invalidCheck.errors.some(e => e.includes('defaults.showcase.scrollStepMs')))
  assert.ok(invalidCheck.errors.some(e => e.includes('defaults.showcase.order')))
  assert.ok(invalidCheck.errors.some(e => e.includes('defaults.showcase.unknownField')))
  assert.ok(invalidCheck.errors.some(e => e.includes('defaults.autoTrimOverrides.fake_category')))
  assert.ok(invalidCheck.errors.some(e => e.includes('defaults.autoTrimOverrides.agent_browsing.action')))
  assert.ok(invalidCheck.errors.some(e => e.includes('demo "bad-demo": showcase')))

  // Multi-tier adaptive Auto-Trim option builder (<=60s, 60-180s, 180-420s, >420s) + explicit overrides.
  const tier1 = buildAutoTrimOptions('demo', 45_000)
  assert.equal(tier1.preset, 'demo')
  assert.equal(tier1.useVisualStatic, true)
  assert.equal(tier1.categories.typing.speed, 3.0)
  assert.equal(tier1.categories.ai_thinking.speed, 6.0)
  assert.equal(tier1.categories.agent_browsing.speed, 3.0)
  assert.equal(tier1.categories.agent_tools.speed, 2.0)

  const tier2 = buildAutoTrimOptions('demo', 120_000)
  assert.equal(tier2.categories.typing.speed, 4.0)
  assert.equal(tier2.categories.ai_thinking.speed, 8.0)
  assert.equal(tier2.categories.agent_browsing.speed, 6.0)
  assert.equal(tier2.categories.agent_tools.speed, 3.0)

  const tier3 = buildAutoTrimOptions({ preset: 'demo', workPhaseDurationMs: 260_000 })
  assert.equal(tier3.categories.typing.speed, 5.0)
  assert.equal(tier3.categories.ai_thinking.speed, 10.0)
  assert.equal(tier3.categories.agent_browsing.speed, 8.0)
  assert.equal(tier3.categories.agent_tools.speed, 4.0)

  const tier4 = buildAutoTrimOptions('demo', 600_000)
  assert.equal(tier4.categories.typing.speed, 6.0)
  assert.equal(tier4.categories.ai_thinking.speed, 12.0)
  assert.equal(tier4.categories.agent_browsing.speed, 10.0)
  assert.equal(tier4.categories.agent_tools.speed, 5.0)

  // Explicit overrides still win over tier defaults.
  const overriddenLongOpts = buildAutoTrimOptions({
    preset: 'demo',
    workPhaseDurationMs: 260_000,
    defaultOverrides: { agent_tools: { action: 'speed', speed: 3.5 } },
    demoOverrides: { agent_tools: { action: 'speed', speed: 4.5 } },
  })
  assert.equal(overriddenLongOpts.categories.agent_tools.speed, 4.5)
  assert.equal(overriddenLongOpts.categories.agent_browsing.speed, 8.0)

  const positionalOverride = buildAutoTrimOptions('demo', 500_000, {
    ai_thinking: { action: 'speed', speed: 9.0 },
  })
  assert.equal(positionalOverride.categories.ai_thinking.speed, 9.0)
  assert.equal(positionalOverride.categories.agent_browsing.speed, 10.0)

  const rawLongOpts = buildAutoTrimOptions({ preset: 'raw', workPhaseDurationMs: 600_000 })
  assert.deepEqual(rawLongOpts, { preset: 'raw', useVisualStatic: true })

  // Cuts breakdown calculates exact work raw -> trimmed and showcase 1x durations.
  const breakdown = computeCutsBreakdown({
    segments: [
      { id: 's1', srcStartMs: 0, srcEndMs: 12000, action: 'speed', speed: 4.0, reason: 'typing' },
      { id: 's2', srcStartMs: 12000, srcEndMs: 92000, action: 'speed', speed: 8.0, reason: 'ai_thinking' },
      { id: 's3', srcStartMs: 92000, srcEndMs: 100000, action: 'cut', speed: 1.0, reason: 'idle' },
      { id: 's4', srcStartMs: 100000, srcEndMs: 118000, action: 'keep', speed: 1.0, reason: 'showcase' },
    ],
  })
  assert.equal(breakdown.workRawSec, 100)
  assert.equal(breakdown.workTrimmedSec, 13)
  assert.equal(breakdown.showcaseDurationSec, 18)
  assert.equal(breakdown.totalTrimmedSec, 31)
})

test('default timeoutMs is 0 (unlimited) across CLI and manifest, with opt-in --timeout support', () => {
  const defaultCli = parseCliArgs([])
  assert.equal(defaultCli.timeoutMs, 0)
  assert.equal(defaultCli.timeoutExplicit, false)
  assert.equal(defaultCli.syncHtml, true)

  const noSyncCli = parseCliArgs(['--no-sync-html', '--timeout', '0'])
  assert.equal(noSyncCli.syncHtml, false)
  assert.equal(noSyncCli.timeoutMs, 0)
  assert.equal(noSyncCli.timeoutExplicit, true)

  const optInTimeout = parseCliArgs(['--timeout=90000'])
  assert.equal(optInTimeout.timeoutMs, 90000)
  assert.equal(optInTimeout.timeoutExplicit, true)

  assert.throws(() => parseCliArgs(['--timeout', '500']), /Invalid --timeout/)
  assert.throws(() => parseCliArgs(['--timeout', '-1']), /Invalid --timeout/)

  assert.equal(resolveTimeoutMs(0, undefined, 0), 0)
  assert.equal(resolveTimeoutMs(0, 60000, 0, { overrideExplicit: true }), 0)
  assert.equal(resolveTimeoutMs(0, 60000, 0, { overrideExplicit: false }), 60000)
  assert.equal(resolveTimeoutMs(120000, 60000, 0, { overrideExplicit: true }), 120000)
  assert.equal(formatTimeoutMs(0), 'unlimited')
  assert.equal(formatTimeoutMs(90000), '90000ms')
  assert.equal(typeof isProcessAlive, 'function')
  assert.equal(waitForAIComplete, waitForAiRunCompletion)
})

test('ad-hoc --prompt mode synthesizes complete zero-boilerplate scenario and passes --dry-run', () => {
  const parsed = parseCliArgs([
    '--prompt',
    'build a k-beauty pricing sheet and poster',
    '--out',
    '/tmp/my-demo.mp4',
    '--project',
    'K-Beauty Demo',
  ])
  assert.equal(parsed.prompt, 'build a k-beauty pricing sheet and poster')
  assert.equal(parsed.out, '/tmp/my-demo.mp4')
  assert.equal(parsed.project, 'K-Beauty Demo')
  assert.equal(derivePosterPath('/tmp/my-demo.mp4'), '/tmp/my-demo.png')
  assert.equal(derivePosterPath('/tmp/my-demo.mp4', '/tmp/custom.png'), '/tmp/custom.png')

  const manifest = buildAdHocManifest({
    prompt: parsed.prompt,
    out: parsed.out,
    project: parsed.project,
  })
  assert.equal(manifest.defaults.timeoutMs, 0)
  assert.deepEqual(manifest.defaults.window, { maximize: true })
  assert.deepEqual(manifest.defaults.ui, { chatWidth: 520, uiFontSize: 15.5, uiIconSize: 17 })
  assert.equal(manifest.defaults.showcase.enabled, true)
  assert.equal(manifest.demos.length, 1)
  assert.equal(manifest.demos[0].id, 'my-demo')
  assert.equal(manifest.demos[0].outVideo, '/tmp/my-demo.mp4')
  assert.equal(manifest.demos[0].outPoster, '/tmp/my-demo.png')
  assert.equal(manifest.demos[0].setup.project, 'K-Beauty Demo')
  assert.deepEqual(manifest.demos[0].setup.plugins, ['recorder', 'html-design'])
  assert.deepEqual(manifest.demos[0].setup.seedFiles, [])

  assert.throws(() => parseCliArgs(['--prompt', 'hi', '--prompts', 'file.txt']), /Cannot combine/)
  assert.throws(() => buildAdHocManifest({ prompt: 'hi', out: '/tmp/bad.mov' }), /must end with \.mp4/)

  const cliPath = path.join(__dirname, 'record.mjs')
  const dryOut = execFileSync(
    process.execPath,
    [cliPath, '--dry-run', '--prompt', 'test prompt', '--out', '/tmp/test.mp4'],
    { encoding: 'utf8' },
  )
  assert.match(dryOut, /Source\s+: OK \(ad-hoc --prompt/)
  assert.match(dryOut, /timeout=unlimited/)
  assert.match(dryOut, /1\s+test\s+Test\s+0\s+—\s+recorder,html-design\s+1/)
  assert.match(dryOut, /Dry-run passed\. No Edzet\.app window was launched\./)
})

test('--prompts plain-text/Markdown parser supports --- blocks, # id | project headers, paragraphs, and --dry-run', () => {
  // Style 1: --- separated with optional # id | project headers and multi-paragraph prompt body.
  const hrDoc = `
# k-beauty | K-Beauty Shop
Check Maldives customs duty and GST.

Then build a pricing sheet and launch poster.
---
# maternity
Draft a polite HR reply about Maldives maternity leave law.
---
Build a simple weekend itinerary for Addu City.
`
  const parsedHr = parsePromptsFileContent(hrDoc, { outDir: '/tmp/out-demos' })
  assert.equal(parsedHr.defaults.timeoutMs, 0)
  assert.equal(parsedHr.demos.length, 3)
  assert.equal(parsedHr.demos[0].id, 'k-beauty')
  assert.equal(parsedHr.demos[0].setup.project, 'K-Beauty Shop')
  assert.equal(parsedHr.demos[0].outVideo, '/tmp/out-demos/k-beauty.mp4')
  assert.equal(parsedHr.demos[0].outPoster, '/tmp/out-demos/k-beauty.png')
  assert.match(parsedHr.demos[0].prompt, /Check Maldives customs duty[\s\S]*Then build a pricing sheet/)
  assert.equal(parsedHr.demos[1].id, 'maternity')
  assert.equal(parsedHr.demos[1].setup.project, 'maternity')
  assert.equal(parsedHr.demos[2].id, 'demo-3')
  assert.equal(parsedHr.demos[2].setup.project, 'Demo 3')

  // Style 2: # headings without --- separators (with duplicate ID deduplication).
  const headingDoc = `
# launch | Q4 Launch
Build a launch war room board.

# launch | Q4 Launch Followup
Summarize the launch metrics in a slide deck.
`
  const parsedHeadings = parsePromptsFileContent(headingDoc, { outDir: 'demos-out' })
  assert.deepEqual(
    parsedHeadings.demos.map(d => d.id),
    ['launch', 'launch-2'],
  )

  // Style 3: Plain blank-line-separated paragraphs (1 prompt per paragraph).
  const paraDoc = `
First prompt about a coffee shop budget.

Second prompt about a coral reef impact report.
`
  const parsedParas = parsePromptsFileContent(paraDoc, { outDir: 'demos-out' })
  assert.equal(parsedParas.demos.length, 2)
  assert.deepEqual(
    parsedParas.demos.map(d => d.id),
    ['demo-1', 'demo-2'],
  )
  assert.equal(parsedParas.demos[0].prompt, 'First prompt about a coffee shop budget.')
  assert.equal(parsedParas.demos[1].prompt, 'Second prompt about a coral reef impact report.')

  // Verify CLI --dry-run and --list against a real temp prompts file.
  const tmpFile = path.join('/tmp', `edzet-prompts-test-${process.pid}-${Date.now()}.md`)
  fs.writeFileSync(tmpFile, hrDoc, 'utf8')
  try {
    const cliPath = path.join(__dirname, 'record.mjs')
    const listOut = execFileSync(
      process.execPath,
      [cliPath, '--list', '--prompts', tmpFile, '--out-dir', '/tmp/prompts-out'],
      { encoding: 'utf8' },
    )
    assert.match(listOut, /Total: 3 demo\(s\)/)
    assert.match(listOut, /k-beauty\s+K-Beauty Shop\s+1\s+\/tmp\/prompts-out\/k-beauty\.mp4/)

    const dryOut = execFileSync(
      process.execPath,
      [cliPath, '--dry-run', '--prompts', tmpFile, '--out-dir', '/tmp/prompts-out'],
      { encoding: 'utf8' },
    )
    assert.match(dryOut, /Execution Plan \(3 scenarios\):/)
    assert.match(dryOut, /Dry-run passed\. No Edzet\.app window was launched\./)
  } finally {
    fs.rmSync(tmpFile, { force: true })
  }
})

test('syncPosterDimensionsInHtml updates ONLY target <article id> <img> width/height and leaves everything else byte-identical', () => {
  const sampleHtml = [
    '<section id="use-cases">',
    '  <article id="documents"><img src="/img/ui/hero-studio.png" width="1280" height="880" loading="lazy"></article>',
    '  <article id="sheets"><img src="/img/ui/sheets.png" width="2400" height="1650" loading="lazy"></article>',
    '</section>',
  ].join('\n')
  const updated = syncPosterDimensionsInHtml(sampleHtml, 'sheets', 1920, 948)

  assert.notEqual(updated, sampleHtml)
  const expected = sampleHtml.replace(
    '<img src="/img/ui/sheets.png" width="2400" height="1650" loading="lazy">',
    '<img src="/img/ui/sheets.png" width="1920" height="948" loading="lazy">',
  )
  assert.equal(updated, expected)

  // Calling again with identical dimensions is a pure no-op.
  assert.equal(syncPosterDimensionsInHtml(updated, 'sheets', 1920, 948), updated)

  // Unknown article ID leaves real site/public/index.html byte-identical.
  const realIndexHtml = fs.readFileSync(path.join(REPO_ROOT, 'site', 'public', 'index.html'), 'utf8')
  assert.equal(syncPosterDimensionsInHtml(realIndexHtml, 'nonexistent-tile', 1920, 948), realIndexHtml)

  // Synthetic single-quote and missing-attribute edge cases.
  const synth = `<article class="card" id='custom'><img src='/x.png' alt='Cost $100'></article><article id="other"><img src="/y.png" width="100" height="50"></article>`
  const synthUpdated = syncPosterDimensionsInHtml(synth, 'custom', 1920, 948)
  assert.equal(
    synthUpdated,
    `<article class="card" id='custom'><img width="1920" height="948" src='/x.png' alt='Cost $100'></article><article id="other"><img src="/y.png" width="100" height="50"></article>`,
  )
})

test('typePromptViaDomInput drives chunked DOM typing from Node.js with zero renderer setTimeout', async () => {
  const evalCalls = []
  const sleepDelays = []
  let textareaValue = ''

  const mockCdp = {
    async evaluate(fn, args = []) {
      const fnSrc = fn.toString()
      // Critical anti-throttling invariant: NEVER run setTimeout inside renderer evaluate!
      assert.equal(
        fnSrc.includes('setTimeout'),
        false,
        'typePromptViaDomInput must NOT run setTimeout inside Runtime.evaluate',
      )
      evalCalls.push({ fnSrc, args })
      if (args.length === 0) {
        textareaValue = ''
        return { ok: true, length: 0 }
      }
      textareaValue += args[0]
      return { ok: true, length: textareaValue.length }
    },
  }

  assert.deepEqual(chunkPromptText('ab\ncd👋', 2), ['ab', '\n', 'cd', '👋'])

  const result = await typePromptViaDomInput(mockCdp, 'hi\nދިވެހި', {
    delayMs: 20,
    chunkSize: 2,
    sleepFn: async ms => {
      sleepDelays.push(ms)
    },
  })

  assert.equal(result.ok, true)
  assert.equal(textareaValue, 'hi\nދިވެހި')
  // 1 init call + 5 chunk calls ('hi', '\n', 'ދި', 'ވެ', 'ހި')
  assert.equal(evalCalls.length, 6)
  assert.deepEqual(sleepDelays, [40, 20, 40, 40])
})

test('ensureWindowFocused is non-fatal when another window holds focus and handles best-effort PID activation safely', async () => {
  const logs = []
  let activatedPids = []
  const unfocusedCdp = {
    async evaluate() {
      return false
    },
  }

  const res = await ensureWindowFocused(unfocusedCdp, {
    pid: 42424,
    tryActivate: true,
    timeoutMs: 0,
    activatePid: pid => {
      activatedPids.push(pid)
      throw new Error('Accessibility permission denied')
    },
    sleepFn: async () => {},
    logger: { log: msg => logs.push(msg) },
  })

  assert.deepEqual(res, { focused: false, activated: false })
  assert.deepEqual(activatedPids, [42424])
  assert.ok(logs.some(line => line.includes('continuing anyway')))

  const focusedCdp = {
    async evaluate() {
      return true
    },
  }
  const focusedRes = await ensureWindowFocused(focusedCdp, {
    pid: 42424,
    timeoutMs: 0,
    sleepFn: async () => {},
    logger: { log: () => {} },
  })
  assert.deepEqual(focusedRes, { focused: true, activated: false })
})

test('waitForAiRunCompletion enforces process/WS liveness, waits for sub-agents + wake synthesis + quiet settle, and logs live heartbeats', async () => {
  assert.equal(formatElapsedClock(0), '00:00')
  assert.equal(formatElapsedClock(84_000), '01:24')

  // 1. Fails immediately when isolated Edzet PID exits (even with timeoutMs: 0 unlimited!).
  const deadCdp = {
    isOpen: () => true,
    async evaluate() {
      return []
    },
  }
  await assert.rejects(
    waitForAiRunCompletion(deadCdp, {
      sinceSeq: 0,
      timeoutMs: 0,
      pid: 99999,
      isAliveFn: () => false,
      pollIntervalMs: 1,
      sleepFn: async () => {},
      logger: { log: () => {} },
    }),
    /exited unexpectedly/,
  )

  // 2. Fails immediately when CDP WebSocket closes unexpectedly.
  const closedWsCdp = {
    isOpen: () => false,
    async evaluate() {
      return []
    },
  }
  await assert.rejects(
    waitForAiRunCompletion(closedWsCdp, {
      sinceSeq: 0,
      timeoutMs: 0,
      pid: 12345,
      isAliveFn: () => true,
      pollIntervalMs: 1,
      sleepFn: async () => {},
      logger: { log: () => {} },
    }),
    /CDP WebSocket closed unexpectedly/,
  )

  // 3. Full multi-subagent + wake synthesis + quiet settle + live heartbeat test.
  const tmpProjDir = fs.mkdtempSync('/tmp/edzet-wait-test-')
  fs.writeFileSync(path.join(tmpProjDir, 'Brief.edzet'), '# hi', 'utf8')
  fs.writeFileSync(path.join(tmpProjDir, 'Sheet.edzet'), '# sheet', 'utf8')

  try {
    const logs = []
    let tick = 0
    const scriptedEvents = [
      { seq: 1, name: 'ai:run', data: { runId: 'run-p1', kind: 'status', status: 'running' } },
      { seq: 2, name: 'ai:run', data: { runId: 'run-p1', kind: 'mcp', toolName: 'edzet_spawn_subagent', toolCallId: 'tc1' } },
      { seq: 3, name: 'chat:subagent', data: { taskId: 'sub-1', status: 'running', childRunId: 'run-c1', role: 'research' } },
      { seq: 4, name: 'ai:run', data: { runId: 'run-p1', kind: 'done' } },
      { seq: 5, name: 'ai:run', data: { runId: 'run-c1', kind: 'mcp', toolName: 'edzet_write_document', toolCallId: 'tc2' } },
      { seq: 6, name: 'chat:subagent', data: { taskId: 'sub-1', status: 'done', childRunId: 'run-c1', role: 'research' } },
      { seq: 7, name: 'chat:changed', data: { operation: 'wake', runId: 'run-p2' } },
      { seq: 8, name: 'ai:run', data: { runId: 'run-p2', kind: 'done' } },
    ]

    const scriptedCdp = {
      isOpen: () => true,
      async evaluate(fn, args = []) {
        const src = fn.toString()
        // readEventsSince
        if (src.includes('__edzetDemoTap?.events')) {
          tick += 1
          const since = args[0] || 0
          const maxSeq = Math.min(scriptedEvents.length, tick * 2)
          return scriptedEvents.filter(e => e.seq > since && e.seq <= maxSeq)
        }
        // inspectDomRunState
        if (src.includes('domRunningSubagents')) {
          return { hasStop: false, domRunningSubagents: 0, wakeBadges: 1 }
        }
        return null
      },
    }

    const res = await waitForAIComplete(scriptedCdp, {
      sinceSeq: 0,
      timeoutMs: 0,
      demoId: 'sheets',
      pid: 12345,
      isAliveFn: () => true,
      projectDir: tmpProjDir,
      quietSettleMs: 10,
      heartbeatIntervalMs: 1,
      pollIntervalMs: 5,
      sleepFn: ms => new Promise(r => setTimeout(r, Math.min(ms, 5))),
      logger: { log: msg => logs.push(msg) },
    })

    assert.equal(res.runId, 'run-p2')
    assert.equal(res.wakeCount, 1)
    assert.equal(res.toolCallCount, 2)
    assert.equal(res.subagents.length, 1)
    assert.equal(res.subagents[0].status, 'done')
    assert.ok(
      logs.some(line => /\[\d{2}:\d{2}\] Working.*sub-agents: .* · tools: \d+ · files: 2/.test(line)),
      `Expected live progress heartbeat line in logs, got:\n${logs.join('\n')}`,
    )
  } finally {
    fs.rmSync(tmpProjDir, { recursive: true, force: true })
  }
})

test('showcase helpers: Canvas Fit all objects, HTML Design toggle (collapsed + expanded rail), Spreadsheet breathing room, and sandboxed iframe scroll', async () => {
  const noSleep = async () => {}

  // Helper to run evaluate functions against a minimal mock DOM in Node.
  function runWithMockDocument(mockDoc, fn, args = []) {
    const prev = globalThis.document
    globalThis.document = mockDoc
    try {
      return fn(...args)
    } finally {
      if (prev === undefined) delete globalThis.document
      else globalThis.document = prev
    }
  }

  function makeBtn({ ariaLabel = '', title = '', text = '', ariaPressed = null, ariaExpanded = null, onClick = null } = {}) {
    const attrs = new Map()
    if (ariaLabel) attrs.set('aria-label', ariaLabel)
    if (title) attrs.set('title', title)
    if (ariaPressed !== null) attrs.set('aria-pressed', String(ariaPressed))
    if (ariaExpanded !== null) attrs.set('aria-expanded', String(ariaExpanded))
    return {
      disabled: false,
      offsetParent: {},
      textContent: text,
      clicked: 0,
      getAttribute(name) {
        return attrs.has(name) ? attrs.get(name) : null
      },
      setAttribute(name, val) {
        attrs.set(name, String(val))
      },
      click() {
        this.clicked += 1
        onClick?.(this)
      },
    }
  }

  // 1. Canvas Fit all objects: collapses expanded tools rail, then clicks button[aria-label="Fit all objects"].
  {
    let railExpanded = true
    const collapseBtn = makeBtn({
      ariaLabel: 'Collapse workspace tools',
      ariaExpanded: 'true',
      onClick(el) {
        railExpanded = false
        el.setAttribute('aria-expanded', 'false')
      },
    })
    const fitBtn = makeBtn({ ariaLabel: 'Fit all objects', title: 'Fit all (1)' })
    const countLabel = { textContent: '9 objects' }
    const mockDoc = {
      querySelector(sel) {
        if (sel.includes('Fit all objects') || sel.includes('Fit all')) return fitBtn
        if (sel === '.canvas-workspace .count-label') return countLabel
        if (sel.includes('rail-toggle[aria-expanded="true"]') || sel.includes('Collapse workspace tools')) {
          return railExpanded ? collapseBtn : null
        }
        return null
      },
      querySelectorAll() {
        return []
      },
    }
    const cdp = {
      async evaluate(fn, args = []) {
        return runWithMockDocument(mockDoc, fn, args)
      },
    }
    const res = await fitCanvasToView(cdp, { sleepFn: noSleep, timeoutMs: 500 })
    assert.deepEqual(res, { fitted: true, railCollapsed: true, objectCount: 9 })
    assert.equal(collapseBtn.clicked, 1)
    assert.equal(fitBtn.clicked, 1)
    assert.equal(railExpanded, false)
  }

  // 2a. HTML Design toggle on collapsed icon-only rail (aria-label="HTML", no text shown) mounts designer + iframe.
  {
    let designerVisible = false
    let iframeMounted = false
    let pollCount = 0
    const htmlBtn = makeBtn({
      ariaLabel: 'HTML',
      title: 'HTML',
      text: 'HTML',
      ariaPressed: 'false',
      onClick(el) {
        el.setAttribute('aria-pressed', 'true')
        designerVisible = true
      },
    })
    const designerEl = {
      querySelector(sel) {
        if (sel === 'iframe') return iframeMounted ? { tagName: 'IFRAME' } : null
        return null
      },
    }
    const mockDoc = {
      querySelector(sel) {
        if (sel === 'section.designer:not([hidden])') {
          if (designerVisible) {
            pollCount += 1
            if (pollCount >= 2) iframeMounted = true
            return designerEl
          }
          return null
        }
        return null
      },
      querySelectorAll(sel) {
        if (sel.includes('header.masthead')) return [htmlBtn]
        return [htmlBtn]
      },
    }
    const cdp = {
      async evaluate(fn, args = []) {
        return runWithMockDocument(mockDoc, fn, args)
      },
    }
    const res = await activateHtmlDesignPreview(cdp, { sleepFn: noSleep, timeoutMs: 1000 })
    assert.deepEqual(res, { ok: true, alreadyOpen: false, clicked: true, hasIframe: true })
    assert.equal(htmlBtn.clicked, 1)
  }

  // 2b. HTML Design toggle expands rail if HTML button is hidden until rail expands.
  {
    let railExpanded = false
    let designerOpen = false
    const expandBtn = makeBtn({
      ariaLabel: 'Expand workspace tools',
      ariaExpanded: 'false',
      onClick(el) {
        railExpanded = true
        el.setAttribute('aria-expanded', 'true')
      },
    })
    const htmlBtn = makeBtn({
      ariaLabel: 'HTML',
      title: 'HTML',
      text: 'HTML',
      ariaPressed: 'false',
      onClick(el) {
        el.setAttribute('aria-pressed', 'true')
        designerOpen = true
      },
    })
    const designerEl = { querySelector: sel => (sel === 'iframe' ? { tagName: 'IFRAME' } : null) }
    const mockDoc = {
      querySelector(sel) {
        if (sel === 'section.designer:not([hidden])') return designerOpen ? designerEl : null
        if (sel.includes('aria-expanded="false"') || sel.includes('Expand workspace tools')) {
          return railExpanded ? null : expandBtn
        }
        return null
      },
      querySelectorAll() {
        return railExpanded ? [htmlBtn] : []
      },
    }
    const cdp = {
      async evaluate(fn, args = []) {
        return runWithMockDocument(mockDoc, fn, args)
      },
    }
    const res = await activateHtmlDesignPreview(cdp, { sleepFn: noSleep, timeoutMs: 1000 })
    assert.deepEqual(res, { ok: true, alreadyOpen: false, clicked: true, hasIframe: true })
    assert.equal(expandBtn.clicked, 1)
    assert.equal(htmlBtn.clicked, 1)
  }

  // 3. Spreadsheet showcase: expands collapsed Charts drawer AND collapses Document tools rail for horizontal room.
  {
    let chartsOpen = false
    let railExpanded = true
    const chartsToggle = makeBtn({
      text: 'Charts (2)',
      onClick() {
        chartsOpen = true
      },
    })
    const collapseBtn = makeBtn({
      ariaLabel: 'Collapse workspace tools',
      ariaExpanded: 'true',
      onClick(el) {
        railExpanded = false
        el.setAttribute('aria-expanded', 'false')
      },
    })
    const mockDoc = {
      querySelector(sel) {
        if (sel === '.spreadsheet aside.charts.collapsed') return chartsOpen ? null : {}
        if (sel === '.spreadsheet aside.charts:not(.collapsed)') return chartsOpen ? {} : null
        if (sel.includes('rail-toggle[aria-expanded="true"]') || sel.includes('Collapse workspace tools')) {
          return railExpanded ? collapseBtn : null
        }
        return null
      },
      querySelectorAll(sel) {
        if (sel === '.spreadsheet .status-row button') return [chartsToggle]
        return []
      },
    }
    const cdp = {
      async evaluate(fn, args = []) {
        return runWithMockDocument(mockDoc, fn, args)
      },
    }
    const res = await prepareSpreadsheetShowcase(cdp, { sleepFn: noSleep })
    assert.deepEqual(res, { chartsExpanded: true, hasChartsOpen: true, railCollapsed: true })
    assert.equal(chartsToggle.clicked, 1)
    assert.equal(collapseBtn.clicked, 1)

    // Without charts open, tools rail is left untouched.
    let railExpanded2 = true
    const collapseBtn2 = makeBtn({
      ariaLabel: 'Collapse workspace tools',
      ariaExpanded: 'true',
      onClick() {
        railExpanded2 = false
      },
    })
    const noChartsCdp = {
      async evaluate(fn, args = []) {
        return runWithMockDocument(
          {
            querySelector(sel) {
              if (sel.includes('Collapse workspace tools') || sel.includes('rail-toggle[aria-expanded="true"]')) {
                return railExpanded2 ? collapseBtn2 : null
              }
              return null
            },
            querySelectorAll: () => [],
          },
          fn,
          args,
        )
      },
    }
    const noChartsRes = await prepareSpreadsheetShowcase(noChartsCdp, { sleepFn: noSleep })
    assert.deepEqual(noChartsRes, { chartsExpanded: false, hasChartsOpen: false, railCollapsed: false })
    assert.equal(collapseBtn2.clicked, 0)
  }

  // 4. collapseWorkspaceToolsRail + smoothScrollHtmlDesignIframe use pure DOM / mouseWheel (zero keyboard events).
  {
    const wheelEvents = []
    const iframeEl = {
      getBoundingClientRect: () => ({ left: 200, top: 80, width: 900, height: 700 }),
    }
    const cdp = {
      async evaluate(fn, args = []) {
        return runWithMockDocument(
          {
            querySelector(sel) {
              if (sel === 'section.designer:not([hidden]) iframe') return iframeEl
              return null
            },
            querySelectorAll: () => [],
          },
          fn,
          args,
        )
      },
      async send(method, params) {
        wheelEvents.push({ method, params })
        return {}
      },
    }
    const scrollRes = await smoothScrollHtmlDesignIframe(cdp, {
      scrollStepMs: 400,
      totalDeltaY: 600,
      steps: 8,
      sleepFn: noSleep,
    })
    assert.equal(scrollRes.scrolled, true)
    assert.ok(wheelEvents.length >= 6)
    assert.ok(wheelEvents.every(e => e.method === 'Input.dispatchMouseEvent' && e.params.type === 'mouseWheel'))
    assert.equal(wheelEvents[0].params.x, 650)
    assert.equal(wheelEvents[0].params.y, 430)
    const totalScrolled = wheelEvents.reduce((sum, e) => sum + e.params.deltaY, 0)
    assert.ok(totalScrolled >= 580 && totalScrolled <= 620, `expected ~600px scrolled, got ${totalScrolled}`)
    assert.equal(typeof collapseWorkspaceToolsRail, 'function')
  }
})

test('background launch is default (open -g + Chromium non-throttling flags) and --focus opts into foreground', () => {
  const defaultOpts = parseCliArgs([])
  assert.equal(defaultOpts.background, true)

  const focusOpts = parseCliArgs(['--focus'])
  assert.equal(focusOpts.background, false)

  const explicitBgOpts = parseCliArgs(['--focus', '--background'])
  assert.equal(explicitBgOpts.background, true)

  const dirs = {
    dataDir: '/tmp/edzet-demos-1-1/data',
    electronDir: '/tmp/edzet-demos-1-1/electron',
    initVaultDir: '/tmp/edzet-demos-1-1/init-vault',
  }

  const bgArgs = buildOpenLaunchArgs({
    appPath: '/repo/release/Edzet.app',
    dirs,
    port: 9333,
    background: true,
  })
  assert.equal(bgArgs[0], '-g')
  assert.ok(bgArgs.includes('-n'))
  assert.ok(bgArgs.includes('--disable-renderer-backgrounding'))
  assert.ok(bgArgs.includes('--disable-backgrounding-occluded-windows'))

  const fgArgs = buildOpenLaunchArgs({
    appPath: '/repo/release/Edzet.app',
    dirs,
    port: 9333,
    background: false,
  })
  assert.ok(!fgArgs.includes('-g'))
  assert.equal(fgArgs[0], '-n')
  assert.ok(fgArgs.includes('--disable-renderer-backgrounding'))
  assert.ok(fgArgs.includes('--disable-backgrounding-occluded-windows'))
})


