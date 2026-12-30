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
    hint: 'Allow Edzet Electron to capture your screen.',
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
          hint: 'Quit and reopen Edzet Electron for macOS Screen Recording permission to take effect.',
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
    assert.match(initialSidebar, /Allow Screen Recording/)
    assert.match(initialSidebar, /Open System Settings/)

    await recorderStore.requestPermissions({ screen: true })
    assert.deepEqual(
      calls.find(([name]) => name === 'RequestPermissions'),
      ['RequestPermissions', { screen: true, microphone: false }],
    )
    assert.equal(recorderStore.permissions?.needsRelaunch, true)

    const relaunchSidebar = render(RecorderSidebarPanel, { props: { onopenstudio: () => {} } }).body
    assert.match(relaunchSidebar, /Quit and reopen Edzet Electron/)
    assert.match(relaunchSidebar, /Open System Settings/)

    const relaunchStudio = render(RecorderStudio, { props: { onopensidebar: () => {} } }).body
    assert.match(relaunchStudio, /Quit and reopen Edzet Electron/)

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
