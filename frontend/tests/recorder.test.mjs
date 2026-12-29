import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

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
    plugins: [svelte()],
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
