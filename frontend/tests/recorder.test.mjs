import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

let server
let render
let recorderStore
let RecorderSidebarPanel
let RecorderStudio

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-recorder-test', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    define: { __EDZET_VERSION__: '"0.6.1-test"' },
    plugins: [],
    optimizeDeps: { noDiscovery: true },
  })
  ;({ render } = await server.ssrLoadModule('svelte/server'))
  recorderStore = (await server.ssrLoadModule('/src/lib/recorder/store.svelte.ts')).recorderStore
  RecorderSidebarPanel = (await server.ssrLoadModule('/src/lib/recorder/RecorderSidebarPanel.svelte')).default
  RecorderStudio = (await server.ssrLoadModule('/src/lib/recorder/RecorderStudio.svelte')).default
})

after(async () => {
  recorderStore?.dispose()
  if (typeof globalThis.window !== 'undefined') {
    delete globalThis.window.__EDZET_RECORDER_MOCK__
  }
  await server?.close()
})

test('recorder bindings and frontend modules contain zero legacy runtime imports and expose all RPC methods', () => {
  const bindingSrc = read('../bindings/edzet/internal/desktop/recorderservice.ts')
  const rpcSrc = read('../src/lib/recorder/rpc.ts')
  const indexSrc = read('../bindings/edzet/internal/desktop/index.ts')
  const legacyRuntimePattern = new RegExp('@' + 'wailsio')

  assert.doesNotMatch(bindingSrc, legacyRuntimePattern)
  assert.doesNotMatch(rpcSrc, legacyRuntimePattern)
  assert.match(bindingSrc, /from "\.\.\/\.\.\/\.\.\/\.\.\/src\/lib\/core\/runtime\.js"/)
  assert.match(indexSrc, /import \* as RecorderService from "\.\/recorderservice\.js"/)

  const expectedMethods = [
    'AutoTrim', 'CancelExport', 'CancelRecording', 'CheckPermissions',
    'DeleteTake', 'DropManualMarker', 'GenerateCamera', 'GetCapabilities',
    'GetPreviewURL', 'GetState', 'GetTake', 'IngestMarkers', 'ListTakes',
    'OpenPermissionSettings', 'OpenScreenRecordingSettings', 'PauseRecording',
    'RequestPermissions', 'ResumeRecording', 'RevealFile', 'SaveCuts',
    'StartExport', 'StartRecording', 'StopRecording', 'SyncClock',
  ]
  for (const method of expectedMethods) {
    assert.match(
      bindingSrc,
      new RegExp(`export function ${method}\\b[\\s\\S]*?\\$Call\\.ByName\\("RecorderService", "${method}"`),
      `recorderservice.ts must export ${method} via $Call.ByName("RecorderService", "${method}", ...)`,
    )
  }
})

test('recorderStore requestPermissions, openPermissionsSettings, and sidebar/studio relaunch UI', async () => {
  const calls = []
  let permissions = {
    granted: false,
    screenRecording: 'denied',
    microphone: 'not_determined',
    isAdHocSigned: false,
    needsRelaunch: false,
    hint: 'Allow Edzet to capture your screen.',
  }

  const prevWindow = globalThis.window
  globalThis.window = {
    __EDZET_RECORDER_MOCK__: {
      on: () => () => {},
      GetState: async () => ({ state: 'idle', elapsedMs: 0, desktopAudio: false, microphone: false }),
      GetCapabilities: async () => ({
        supported: true,
        platform: 'darwin',
        supportsDesktopAudio: true,
        supportsMicrophone: true,
        isAdHocSigned: false,
      }),
      CheckPermissions: async () => {
        calls.push(['CheckPermissions'])
        return permissions
      },
      RequestPermissions: async req => {
        calls.push(['RequestPermissions', req])
        permissions = {
          ...permissions,
          needsRelaunch: true,
          hint: 'Quit and reopen Edzet for macOS Screen Recording permission to take effect.',
        }
        return permissions
      },
      OpenPermissionSettings: async pane => {
        calls.push(['OpenPermissionSettings', pane])
      },
      ListTakes: async () => [],
    },
  }

  try {
    recorderStore.dispose()
    await recorderStore.init()
    assert.equal(recorderStore.permissions?.granted, false)
    assert.equal(recorderStore.permissions?.needsRelaunch, false)

    const initialSidebar = render(RecorderSidebarPanel, { props: { onopenstudio: () => {} } }).body
    assert.match(initialSidebar, /Hide recording bar/)
    assert.match(initialSidebar, /menu bar or press Cmd\+Shift\+R/)
    assert.match(initialSidebar, /Allow Screen Recording/)
    assert.match(initialSidebar, /Open System Settings/)

    await recorderStore.requestPermissions({ screen: true })
    assert.deepEqual(
      calls.find(([name]) => name === 'RequestPermissions'),
      ['RequestPermissions', { screen: true, microphone: false }],
    )
    assert.equal(recorderStore.permissions?.needsRelaunch, true)

    const relaunchSidebar = render(RecorderSidebarPanel, { props: { onopenstudio: () => {} } }).body
    assert.match(relaunchSidebar, /Quit and reopen Edzet/)
    assert.match(relaunchSidebar, /Open System Settings/)

    const relaunchStudio = render(RecorderStudio, { props: { onopensidebar: () => {} } }).body
    assert.match(relaunchStudio, /Quit and reopen Edzet/)

    await recorderStore.openPermissionsSettings('screen')
    assert.deepEqual(
      calls.find(([name]) => name === 'OpenPermissionSettings'),
      ['OpenPermissionSettings', 'screen'],
    )
  } finally {
    recorderStore.dispose()
    if (prevWindow === undefined) delete globalThis.window
    else globalThis.window = prevWindow
  }
})

test('Hide recording bar defaults off, persists, and applies per take until live state takes over', async () => {
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  const prevWindow = globalThis.window
  const saved = new Map()
  const starts = []
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: {
    getItem: key => saved.get(key) ?? null,
    setItem: (key, value) => saved.set(key, value),
  } })
  globalThis.window = { __EDZET_RECORDER_MOCK__: {
    GetState: async () => ({ state: 'idle', elapsedMs: 0, desktopAudio: false, microphone: false }),
    StartRecording: async opts => {
      starts.push(opts)
      return { takeId: 'rec_test', desktopAudio: false, microphone: false }
    },
    SyncClock: async () => 0,
    PauseRecording: async () => ({ state: 'paused', takeId: 'rec_test', elapsedMs: 500, hideFloatingHud: true }),
  } }
  const Store = recorderStore.constructor
  const store = new Store()
  try {
    assert.equal(store.preferences.hideFloatingHud, false)
    store.setPreferences({ hideFloatingHud: true })
    assert.equal(new Store().preferences.hideFloatingHud, true)
    await store.syncState()
    await store.startRecording()
    assert.equal(starts[0].hideFloatingHud, true)
    assert.equal(store.state.hideFloatingHud, true)
    await store.syncState()
    assert.equal(store.state.hideFloatingHud, undefined)
    await store.startRecording({ hideFloatingHud: false })
    assert.equal(starts[1].hideFloatingHud, false)
    assert.equal(store.state.hideFloatingHud, false)
    assert.equal(store.preferences.hideFloatingHud, true)
    await store.pauseRecording()
    assert.equal(store.state.hideFloatingHud, true)
  } finally {
    store.dispose()
    if (previous) Object.defineProperty(globalThis, 'localStorage', previous)
    else delete globalThis.localStorage
    if (prevWindow === undefined) delete globalThis.window
    else globalThis.window = prevWindow
  }
})

test('recorderStore stopRecording does not hang when IngestMarkers is stalled under agent activity', async t => {
  const { startTelemetry } = await server.ssrLoadModule('/src/lib/recorder/telemetry.ts')
  let stopCalls = 0
  let ingestCalls = 0
  let releaseIngest
  const stateListeners = new Set()

  const takeDetail = {
    meta: {
      schemaVersion: 1,
      takeId: 'rec_hang_test',
      title: 'Agent Test',
      createdAt: '2026-12-30T00:00:00Z',
      status: 'ready',
      durationMediaMs: 4000,
      capture: { width: 1920, height: 1080, scaleFactor: 2, fps: 60, codec: 'h264', desktopAudio: true, microphone: false },
      clock: { domain: 'macos_host_time', t0HostNs: 1000, pauseSpans: [] },
      rawBytes: 1024,
      markerCount: 3,
    },
    markers: [],
    cuts: {
      schemaVersion: 1,
      takeId: 'rec_hang_test',
      canvas: { aspectRatio: '16:9', verticalFraming: 'auto-follow', background: { kind: 'solid', colors: ['#111318'] }, paddingPct: 0.05, cornerRadiusPx: 12, shadow: 'subtle' },
      audio: { desktopVolume: 0.8, micVolume: 1, muteAboveSpeed: 2 },
      segments: [{ id: 's1', srcStartMs: 0, srcEndMs: 4000, action: 'keep', speed: 1 }],
      camera: [],
    },
    previewUrl: 'http://localhost:9999/media/rec_hang_test/raw.mov?cap=abc',
  }

  let currentState = { state: 'idle', elapsedMs: 0, desktopAudio: false, microphone: false }
  const prevWindow = globalThis.window
  globalThis.window = {
    __EDZET_RECORDER_MOCK__: {
      on: (name, cb) => {
        if (name === 'recorder:state') stateListeners.add(cb)
        return () => stateListeners.delete(cb)
      },
      GetState: async () => currentState,
      GetCapabilities: async () => ({
        supported: true,
        platform: 'darwin',
        supportsDesktopAudio: true,
        supportsMicrophone: true,
        isAdHocSigned: false,
      }),
      CheckPermissions: async () => ({
        granted: true,
        screenRecording: 'granted',
        microphone: 'granted',
        isAdHocSigned: false,
      }),
      ListTakes: async () => [takeDetail.meta],
      SyncClock: async () => 1_000_000_000,
      IngestMarkers: () => {
        ingestCalls++
        // Simulate a completely stalled IngestMarkers RPC while AI agents saturate the backend.
        return new Promise(resolve => { releaseIngest = resolve })
      },
      StartRecording: async () => {
        currentState = { state: 'recording', takeId: 'rec_hang_test', elapsedMs: 0, desktopAudio: true, microphone: false }
        return {
          takeId: 'rec_hang_test',
          title: 'Agent Test',
          createdAt: '2026-12-30T00:00:00Z',
          status: 'recording',
          durationMediaMs: 0,
          width: 1920,
          height: 1080,
          fps: 60,
          desktopAudio: true,
          microphone: false,
          rawBytes: 0,
          markerCount: 0,
        }
      },
      StopRecording: async () => {
        stopCalls++
        const sidebarStopping = render(RecorderSidebarPanel, { props: { onopenstudio: () => {} } }).body
        assert.match(sidebarStopping, /Stopping…/)
        currentState = { state: 'idle', elapsedMs: 0, desktopAudio: false, microphone: false }
        return takeDetail
      },
    },
  }

  try {
    recorderStore.dispose()
    await recorderStore.init()
    await recorderStore.startRecording()
    assert.equal(recorderStore.state.state, 'recording')

    // Emit markers through telemetry while IngestMarkers is stalled.
    const { recordViewSwitch } = await server.ssrLoadModule('/src/lib/recorder/telemetry.ts')
    recordViewSwitch('chat')
    recordViewSwitch('docs')

    const startedAt = Date.now()
    const result = await recorderStore.stopRecording()
    const elapsedMs = Date.now() - startedAt

    assert.equal(stopCalls, 1, 'StopRecording RPC must be called even when IngestMarkers is stalled')
    assert.ok(elapsedMs < 1500, `stopRecording took ${elapsedMs}ms; must not hang waiting on stalled IngestMarkers`)
    assert.equal(result?.meta.takeId, 'rec_hang_test')
    assert.equal(recorderStore.state.state, 'idle')
    assert.equal(recorderStore.stopping, false)
    assert.equal(recorderStore.controlling, false)
    assert.equal(recorderStore.activeTake?.meta.takeId, 'rec_hang_test')

    // Verify finalizing UI card and recovery poll when a WebSocket idle event is dropped.
    t.mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'] })
    const flushTimers = async ms => {
      t.mock.timers.tick(ms)
      for (let i = 0; i < 8; i++) await Promise.resolve()
    }
    currentState = { state: 'idle', elapsedMs: 0, desktopAudio: false, microphone: false }
    for (const cb of stateListeners) {
      cb({ state: 'finalizing', takeId: 'rec_hang_test', elapsedMs: 4000, desktopAudio: true, microphone: false })
    }
    assert.equal(recorderStore.state.state, 'finalizing')
    const finalizingSidebar = render(RecorderSidebarPanel, { props: { onopenstudio: () => {} } }).body
    assert.match(finalizingSidebar, /Saving recording…/)

    // Wait for finalizing fallback poll to reconcile back to idle.
    await flushTimers(1750)
    assert.equal(recorderStore.state.state, 'idle')

    // Verify startTelemetry coalesces pending markers instead of chaining concurrent requests.
    let batchCount = 0
    let resolveFirstBatch
    const stopTel = startTelemetry(
      'rec_coalesce',
      async () => 1_000_000,
      async () => {
        batchCount++
        if (batchCount === 1) {
          await new Promise(resolve => { resolveFirstBatch = resolve })
        }
      },
    )
    recordViewSwitch('first')
    await flushTimers(550)
    assert.equal(batchCount, 1)
    recordViewSwitch('second')
    recordViewSwitch('third')
    await flushTimers(600)
    assert.equal(batchCount, 1, 'telemetry must coalesce pending markers while a batch is in flight')
    const stopPromise = stopTel()
    resolveFirstBatch?.()
    await stopPromise
    assert.equal(batchCount, 2, 'final flush on stop must send coalesced markers once')
    assert.ok(ingestCalls >= 1)
    releaseIngest?.()
  } finally {
    t.mock.timers.reset()
    recorderStore.dispose()
    if (prevWindow === undefined) delete globalThis.window
    else globalThis.window = prevWindow
  }
})

test('Source preview uses the entire take, preserves manual crops and falls back to 16:10', async () => {
  const { cameraCards, evaluateCamera, previewDimensions } = await server.ssrLoadModule('/src/lib/recorder/camera.ts')
  const canvas = { aspectRatio: 'source', paddingPct: 0, cornerRadiusPx: 0, shadow: 'none' }
  const frame = evaluateCamera([], 0)
  for (const [width, height] of [[2560, 1600], [901, 1537], [2388, 1668]]) {
    const size = previewDimensions('source', width, height)
    assert.deepEqual(size, { width, height })
    assert.deepEqual(cameraCards(canvas, frame, width, height, size.width, size.height),
      [{ x: 0, y: 0, width, height, source: [0, 0, 1, 1] }])
  }
  const crop = [.1, .2, .4, .5]
  assert.deepEqual(cameraCards(canvas, frame, 2560, 1600, 2560, 1600, crop)[0].source, crop)
  const fallback = previewDimensions('source', 2560, 0)
  assert.equal(fallback.width / fallback.height, 16 / 10)
  assert.deepEqual(previewDimensions('9:16', 2560, 1600), { width: 1080, height: 1920 })
})

test('Source export matches the encoder for native, landscape, portrait and ultrawide dimensions', async () => {
  const { exportDimensions, exportRequest } = await server.ssrLoadModule('/src/lib/recorder/export.ts')
  for (const resolution of ['original', 'source']) {
    assert.deepEqual(exportDimensions('source', resolution, 2560, 1600), { width: 2560, height: 1600 })
  }
  assert.deepEqual(exportDimensions('source', '1080p', 2560, 1600), { width: 1728, height: 1080 })
  assert.deepEqual(exportDimensions('source', '720p', 2560, 1600), { width: 1152, height: 720 })
  assert.deepEqual(exportDimensions('source', '720p', 1668, 2388), { width: 502, height: 720 })
  assert.deepEqual(exportDimensions('source', '1080p', 3440, 1440), { width: 1920, height: 804 })
  assert.deepEqual(exportDimensions('source', 'original', 901, 1537), { width: 902, height: 1538 })
  assert.deepEqual(exportDimensions('source', '720p', 0, 0), { width: 1280, height: 720 })
  assert.deepEqual(exportDimensions('9:16', '720p', 1920, 1200), { width: 720, height: 1280 })
  assert.deepEqual(exportDimensions('source', '1080p', 800, 600), { width: 800, height: 600 })
  const req = exportRequest('take', 'source', { format: 'mp4', codec: 'h264', quality: 'standard', resolution: 'source' })
  assert.equal(req.aspectRatio, 'source')
  assert.equal(req.resolution, 'source')
})

test('Recorder v2 eases pane crops from the destination timestamp and switches cleanly to split frames', async () => {
  const { evaluateCamera } = await server.ssrLoadModule('/src/lib/recorder/camera.ts')
  const base = { srcTimeMs: 0, zoom: 1, cx: .5, cy: .5, easeMs: 400 }
  const a = { ...base, cropRect: [0, 0, .5, 1], pane: 'workspace' }
  const b = { ...base, srcTimeMs: 1000, cropRect: [.5, .25, .25, .5], pane: 'chat' }
  assert.deepEqual(evaluateCamera([a, b], 1000).cropRect, a.cropRect)
  assert.deepEqual(evaluateCamera([a, b], 1100).cropRect, [.03125, .015625, .484375, .96875])
  assert.deepEqual(evaluateCamera([a, b], 1400).cropRect, b.cropRect)
  assert.equal(evaluateCamera([a, b], 1100).pane, 'chat')
  const top = [0, 0, .75, 1], bottom = [.75, 0, .25, 1]
  const c = { ...base, srcTimeMs: 2000, splitTopRect: top, splitBottomRect: bottom }
  const d = { ...base, srcTimeMs: 3000, splitTopRect: bottom, splitBottomRect: top }
  assert.equal(evaluateCamera([b, c], 2100).cropRect, undefined)
  assert.deepEqual(evaluateCamera([b, c], 2100).splitBottomRect, bottom)
  const split = evaluateCamera([c, d], 3100)
  assert.deepEqual(split.splitTopRect, [.046875, 0, .71875, 1])
  assert.deepEqual(split.splitBottomRect, [.703125, 0, .28125, 1])
})

test('Recorder v2 contain-fits director crops and upper split full width while bottom-anchoring the lower split', async () => {
  const { cameraCards } = await server.ssrLoadModule('/src/lib/recorder/camera.ts')
  const canvas = { aspectRatio: '9:16', verticalFraming: 'pane-director', paddingPct: .05 }
  const chatRect = [.75, 0, .25, 1]
  const workspaceRect = [.15, 0, .60, 1]

  // Portrait chat pane fills vertical height uncropped.
  const [chatCard] = cameraCards(canvas, { cropRect: chatRect }, 1920, 1080, 1080, 1920)
  assert.deepEqual(chatCard, { x: 156, y: 96, width: 768, height: 1728, source: chatRect })

  // Wide browser/workspace pane contain-fits 100% of its width inside 9:16 with zero horizontal cropping.
  const [wsCard] = cameraCards(canvas, { cropRect: workspaceRect }, 1920, 1080, 1080, 1920)
  assert.deepEqual(wsCard, { x: 54, y: 504, width: 972, height: 911, source: workspaceRect })

  // Split Stack: top card contain-fits full workspace width centered in topSlot (matching engine_darwin.m aspectFill=NO);
  // bottom card aspect-fills and anchors to bottom composer edge (matching engine_darwin.m aspectFill=YES, anchorBottom=YES).
  const splitTopRect = [0, 0, .75, 1]
  const [top, bottom] = cameraCards(canvas, { splitTopRect, splitBottomRect: chatRect }, 1920, 1080, 1080, 1920)
  assert.deepEqual(top, { x: 54, y: 222, width: 972, height: 729, source: splitTopRect })
  assert.equal(bottom.x, 54)
  assert.equal(bottom.width, 972)
  assert.equal(bottom.height, 711)
  assert.equal(bottom.y, 1113)
  assert.ok(bottom.y - (top.y + top.height) >= 35, 'top card must sit cleanly above the split gap')
  assert.equal(bottom.source[1] + bottom.source[3], 1)
  assert.equal(bottom.source[0], .75)
  assert.deepEqual(cameraCards({ ...canvas, verticalFraming: 'fit' }, { cropRect: chatRect }, 1920, 1080, 1080, 1920)[0].source, [0, 0, 1, 1])
})

const categoryLabels = {
  typing: 'Typing', ai_thinking: 'AI Thinking', agent_browsing: 'Agent Browsing', agent_tools: 'AI Tool Actions',
  unfocused: 'Away from Edzet', idle: 'Idle & Static Screen', browsing: 'Manual Browsing', activity: 'General Activity',
}
const detected = ids => ids.map(id => ({
  id, label: categoryLabels[id], spanCount: 1, totalMs: 42000, defaultAction: 'keep', defaultSpeed: 2,
}))

test('Auto-Trim renders only this take’s categories, metadata and applicable controls', async () => {
  const Timeline = (await server.ssrLoadModule('/src/lib/recorder/TimelineTrack.svelte')).default
  function panel(categories) {
    return render(Timeline, { props: {
      detected: categories, available: true, segments: [], markers: [], duration: 120000, time: 0, outroMs: 0,
    } }).body
  }
  const ai = detected(['typing', 'ai_thinking', 'agent_browsing', 'unfocused', 'idle', 'activity'])
  Object.assign(ai[0], { hasChatScope: true, hasWorkScope: true, spanCount: 6 })
  const manual = detected(['typing', 'idle', 'activity'])
  manual[0].hasWorkScope = true
  for (const take of [ai, manual]) {
    const html = panel(take)
    const labels = [...html.matchAll(/role="group" aria-label="([^"]+)"/g)].map(m => m[1].replaceAll('&amp;', '&'))
    assert.deepEqual(labels, take.map(cat => cat.label))
    assert.equal(html.includes('Typing scope'), take === ai)
    assert.match(html, /Scan Now/)
    assert.match(html, /1 span · 42s/)
    assert.equal(html.includes('6 spans · 42s'), take === ai)
  }
  const fallback = panel(undefined)
  assert.match(fallback, /General Activity/)
  assert.match(fallback, /Scan Static/)
  assert.doesNotMatch(fallback, /Scan Now|Typing scope|AI Thinking/)
})

test('Static analysis updates the active take only and ignores a stale response', async () => {
  const prevWindow = globalThis.window
  const categories = detected(['idle', 'activity'])
  globalThis.window = { __EDZET_RECORDER_MOCK__: {
    AnalyzeTakeActivity: takeId => ({ takeId, categories, totalStaticMs: 42000, ffmpegAvailable: true }),
  } }
  try {
    recorderStore.activeTake = { meta: { takeId: 'a' } }
    const stale = recorderStore.analyzeTakeActivity('a')
    recorderStore.activeTake = { meta: { takeId: 'b' } }
    await stale
    assert.equal(recorderStore.activeTake.categories, undefined)
    assert.equal((await recorderStore.analyzeTakeActivity('b')).totalStaticMs, 42000)
    assert.deepEqual(recorderStore.activeTake.categories, categories)
  } finally {
    recorderStore.activeTake = null
    globalThis.window = prevWindow
  }
})

test('All presets send exactly the detected categories including agent and manual activity', async () => {
  const { presets, presetRules, trimOptions } = await server.ssrLoadModule('/src/lib/recorder/trim.ts')
  const all = detected(Object.keys(categoryLabels))
  const cases = [
    ['punchy', 0, 0, 3, 1500], ['balanced', 3, 5, 2.5, 2000], ['demo', 3, 6, 3, 1500, 2],
    ['tutorial', 2, 4, 2, 2500], ['tight', 6, 8, 4, 1200], ['gentle', 2.5, 4, 1.5, 4000], ['raw', 1, 1, 1, 2000],
  ]
  assert.deepEqual(presets, cases.map(([preset]) => preset))
  for (const [preset, typing, thinking, agent, pause, tools = agent] of cases) {
    const rules = presetRules(preset)
    const options = trimOptions(preset, rules, all)
    assert.equal(options.preset, preset)
    const { categories } = options
    assert.deepEqual(Object.keys(categories), all.map(cat => cat.id))
    for (const [id, rate] of Object.entries({ typing, ai_thinking: thinking, agent_browsing: agent, agent_tools: tools })) {
      assert.equal(categories[id].action, rate === 1 ? 'keep' : rate ? 'speed' : 'cut')
      assert.equal(categories[id].speed, rate > 1 ? rate : undefined)
    }
    assert.equal(categories.idle.minMs, pause)
    for (const id of ['idle', 'unfocused']) assert.equal(categories[id].action, preset === 'raw' ? 'keep' : 'cut')
    for (const id of ['browsing', 'activity']) assert.deepEqual(categories[id], { action: 'keep' })
    const manual = detected(['typing', 'idle', 'activity'])
    assert.deepEqual(Object.keys(trimOptions(preset, rules, manual).categories), ['typing', 'idle', 'activity'])
  }
})

test('Custom rules preserve hard cuts, applicable scope, static preference and timeline labels', async () => {
  const { presetRules, trimOptions, segmentLabel } = await server.ssrLoadModule('/src/lib/recorder/trim.ts')
  const rules = presetRules('punchy')
  const present = detected(['typing', 'ai_thinking', 'unfocused', 'idle'])
  assert.equal(trimOptions('punchy', rules, present).categories.typing.endBufferMs, 250)
  rules.typing.scope = 'chat'
  rules.typing.endBufferMs = 0
  rules.unfocused = { action: 'speed', speed: 1.5 }
  rules.useVisualStatic = false
  assert.equal(trimOptions('punchy', rules, present).categories.typing.scope, 'all')
  Object.assign(present[0], { hasChatScope: true, hasWorkScope: true })
  const opts = trimOptions('punchy', rules, present)
  assert.deepEqual(opts.categories.typing, { action: 'cut', scope: 'chat', endBufferMs: 0 })
  assert.deepEqual(opts.categories.ai_thinking, { action: 'cut', endBufferMs: 200 })
  assert.deepEqual(opts.categories.unfocused, { action: 'speed', speed: 1.5 })
  assert.equal(opts.preset, 'punchy')
  assert.equal(opts.useVisualStatic, false)
  for (const [reason, name] of Object.entries({ unfocused: 'away', idle: 'static', typing: 'typing' })) {
    assert.equal(segmentLabel({ action: 'cut', reason }), 'cut: ' + name)
  }
  for (const [reason, name] of Object.entries({
    agent_browsing: 'Agent Browsing', agent_tools: 'AI Tools', browsing: 'Manual Browsing', activity: 'Activity',
  })) {
    assert.equal(segmentLabel({ action: 'keep', reason }), name)
    assert.equal(segmentLabel({ action: 'speed', speed: 3, reason }), '3× ' + name)
  }
})

test('Export Studio releases the pending estimate on failure and allows saving without an estimate', () => {
  const source = read('../src/lib/recorder/ExportStudio.svelte')
  assert.match(source, /await recorderRpc\.EstimateExport\(req\)[\s\S]*?catch \(error\)[\s\S]*?finally \{\s*if \(active\) estimating = false/)
  assert.match(source, /class="export-action" disabled=\{starting \|\| estimating \|\| !valid\}/)
  assert.match(source, /starting \? 'Choosing save location…'/)
})

test('Recorder v2 export settings choose compatible codecs, rates and only active compression fields', async () => {
  const { defaultRate, fileSize, savings, exportRequest, modes } = await server.ssrLoadModule('/src/lib/recorder/export.ts')
  assert.equal(modes.find(o => o.label === 'Balanced').id, 'standard')
  assert.equal(defaultRate('gif', 'high', 60), 15)
  assert.equal(defaultRate('webm', 'standard', 60), 30)
  assert.equal(defaultRate('mp4', 'tiny', 60), 30)
  assert.equal(defaultRate('mp4', 'high', 60), 60)
  const settings = { format: 'webm', codec: 'hevc', quality: 'custom', target: 8, crf: 22, fps: 30, resolution: '720p' }
  const req = exportRequest('a', '9:16', settings)
  assert.equal(req.codec, 'vp9')
  assert.equal(req.crf, 22)
  assert.ok(!('targetSizeMb' in req))
  const sized = exportRequest('a', '9:16', { ...settings, quality: 'target_size', format: 'mp4' })
  assert.equal(sized.codec, 'hevc')
  assert.equal(sized.targetSizeMb, 8)
  assert.ok(!('crf' in sized))
  assert.equal(fileSize(4.2 * 1024 ** 2), '4.2 MB')
  assert.equal(savings(148, 4.2), '97% smaller')
  assert.equal(savings(10, 12), '20% larger')
  assert.equal(savings(0, 0), '')
})

test('Recorder v2 normalizes layout_rects against the viewport and omits collapsed and offscreen panes', async () => {
  const { normalizedRect } = await server.ssrLoadModule('/src/lib/recorder/layout.ts')
  const rect = (left, top, right, bottom) => normalizedRect({ left, top, right, bottom }, 1000, 800)
  assert.deepEqual(rect(720, 0, 1000, 800), [.72, 0, .28, 1])
  assert.deepEqual(rect(-5, 640, 240, 850), [0, .8, .24, .2])
  assert.equal(rect(0, 0, 0, 800), undefined)
  assert.equal(rect(1200, 0, 1500, 800), undefined)
})

test('Recorder v2 routes estimates and scans through the same typed recorder transport', async () => {
  const { recorderRpc } = await server.ssrLoadModule('/src/lib/recorder/rpc.ts')
  const prevWindow = globalThis.window
  const calls = []
  globalThis.window = {
    __EDZET_RECORDER_MOCK__: {
      EstimateExport: request => { calls.push(request); return { estimatedBytes: 8192 } },
      AnalyzeTakeActivity: id => { calls.push(id); return { totalStaticMs: 2300 } },
    },
  }
  try {
    const request = { takeId: 'test', format: 'webm', codec: 'vp9', fps: 30, quality: 'custom', crf: 23 }
    assert.equal((await recorderRpc.EstimateExport(request)).estimatedBytes, 8192)
    assert.equal((await recorderRpc.AnalyzeTakeActivity('test')).totalStaticMs, 2300)
    assert.deepEqual(calls, [request, 'test'])
  } finally {
    if (prevWindow === undefined) delete globalThis.window
    else globalThis.window = prevWindow
  }
})

test('floatable clamps, snaps, avoids native views and restores its pinned location', async () => {
  const { placeDock, readPosition, savePosition } = await server.ssrLoadModule('/src/lib/components/floatable.ts')
  const view = { width:1000, height:600 }, dock = { width:360, height:40 }
  assert.deepEqual(placeDock(view,dock,[],{ x:-10,y:702 }), { x:0,y:560 })
  assert.deepEqual(placeDock(view,dock,[],{ x:332,y:545 },true), { x:320,y:548 })
  assert.deepEqual(placeDock(view,dock,[],{ x:635,y:3 },true), { x:628,y:12 })
  const native = { left:0,right:1000,top:44,bottom:600 }
  assert.ok(placeDock(view,dock,[native],{ x:255,y:150 }).y + dock.height <= native.top)
  const map = new Map()
  const storage = { getItem:k=>map.get(k), setItem:(k,v)=>map.set(k,v), removeItem:k=>map.delete(k) }
  const point = { x:124, y:99 }
  savePosition(storage,point)
  assert.deepEqual(readPosition(storage),point)
  savePosition(storage)
  assert.equal(readPosition(storage),undefined)
  map.set('edzet.floatables.pos.v1','{"x":null,"y":2}')
  assert.equal(readPosition(storage),undefined)
})

test('manual crops supersede every camera mode and preserve source coordinates', async () => {
  const { cameraCards, evaluateCamera } = await server.ssrLoadModule('/src/lib/recorder/camera.ts')
  const custom = [.22,.13,.41,.55]
  const frame = { splitTopRect:[0,0,.5,1], splitBottomRect:[.5,0,.5,1], cropRect:[.3,0,.4,1] }
  for (const aspectRatio of ['16:9','9:16','1:1','4:3']) {
    const [w,h] = aspectRatio.split(':').map(n => Number(n)*120)
    for (const verticalFraming of ['fit','auto-follow','pane-director','split-stack']) {
      const cards = cameraCards({ aspectRatio,verticalFraming,paddingPct:.05 },frame,1920,1080,w,h,custom)
      assert.equal(cards.length,1)
      assert.deepEqual(cards[0].source,custom)
      assert.ok(cards[0].height <= h*.9 && cards[0].width <= w*.9)
    }
  }
  const base = { srcTimeMs:0, zoom:1, cx:.5, cy:.5, easeMs:200, focusRect:[.1,.2,.4,.5] }
  const manual = { ...base, srcTimeMs:1000, pane:'custom', cropRect:[.2,.2,.6,.6] }
  for (const time of [1100,2100]) {
    const transition = evaluateCamera([base,manual,{ ...base, srcTimeMs:2000 }],time)
    const [card] = cameraCards({ aspectRatio:'16:9', paddingPct:0 },transition,1920,1080,1920,1080)
    assert.deepEqual(card.source,[.1,.1,.8,.8])
  }
  const mid = evaluateCamera([base,{ ...base, srcTimeMs:1000, focusKind:'composer', focusRect:[.3,.2,.4,.5] }],1100)
  assert.equal(mid.focusKind,'composer')
  assert.deepEqual(mid.focusRect,[.2,.2,.4,.5])
})

test('all crop handles stay inside the source and respect the output aspect lock', async () => {
  const { handles,resizeCrop } = await server.ssrLoadModule('/src/lib/recorder/crop.ts')
  assert.equal(handles.length,8)
  for (const handle of [...handles,'move']) {
    for (const offset of [-1,-.1,.1,1]) {
      const [x,y,w,h] = resizeCrop([.3,.2,.3,.6],handle,offset,-offset,.5)
      assert.ok(x >= 0 && y >= 0 && x+w <= 1 && y+h <= 1)
      assert.ok(w >= .12 && h >= .12)
      assert.ok(Math.abs(w/h-.5) < .00001)
    }
  }
})

test('end cards normalize defaults, honor hidden subtitles and append unscaled time after cuts', async () => {
  const { normalizeOutro,outroDuration,outputTime,dissolve } = await server.ssrLoadModule('/src/lib/recorder/outro.ts')
  assert.equal(outroDuration(null),0)
  assert.equal(outroDuration({ enabled:false,durationMs:3000 }),0)
  assert.deepEqual(normalizeOutro({ enabled:true }),{
    enabled:true, variant:'emerald-bloom', durationMs:2400, title:'Made with Edzet', subtitle:'edzet.com', theme:'backdrop',
  })
  assert.equal(normalizeOutro({ enabled:true,subtitle:'' }).subtitle,'')
  assert.equal(outroDuration({ enabled:true,durationMs:999 }),1500)
  assert.equal(outroDuration({ enabled:true,durationMs:7000 }),4000)
  const segments = [
    { action:'keep',srcStartMs:0,srcEndMs:1200 },
    { action:'speed',speed:4,srcStartMs:1200,srcEndMs:5200 },
    { action:'cut',srcStartMs:5200,srcEndMs:6000 },
  ]
  assert.equal(outputTime(segments,6000,6000,2400),2200)
  assert.equal(outputTime(segments,6000,6450,2400),2650)
  assert.equal(outputTime(segments,6000,8500,2400),4600)
  assert.equal(dissolve(0),0)
  assert.equal(dissolve(140),.875)
  assert.equal(dissolve(280),1)
})
