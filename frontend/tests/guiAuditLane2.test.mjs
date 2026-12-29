// Headless regression checks for GUI Audit Issue #167 — Implementation Lane 2.
// Covers Domain 1 #3, Domain 2 #1-#8, and Domain 6 #8 (frontend + Go-UI refresh contracts).
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const read = rel => readFileSync(new URL(rel, import.meta.url), 'utf8')

const calls = []
const byNameCalls = []
const methodHandlers = new Map()
const byNameHandlers = new Map()
const listeners = new Map()

// Map Wails ByID numbers from the generated desktop bindings so calls route by name.
const bindingIds = new Map()
for (const file of ['aiservice.ts', 'skillsservice.ts', 'chatservice.ts', 'workspaceservice.ts']) {
  const src = read(`../bindings/edzet/internal/desktop/${file}`)
  for (const [, method, id] of src.matchAll(/export function (\w+)\([^]*?\$Call\.ByID\((\d+)/g)) {
    bindingIds.set(Number(id), file.replace('.ts', '') + '.' + method)
  }
}

globalThis.__lane2TestBridge = {
  byID(id, ...args) {
    const name = bindingIds.get(id) ?? `id:${id}`
    calls.push([name, ...args])
    const handler = methodHandlers.get(name)
    if (!handler) return Promise.resolve(null)
    try {
      return Promise.resolve(handler(...args))
    } catch (cause) {
      return Promise.reject(cause)
    }
  },
  byName(methodName, ...args) {
    byNameCalls.push([methodName, ...args])
    const handler = byNameHandlers.get(methodName)
    if (!handler) return Promise.reject(new ReferenceError(`unknown method: ${methodName}`))
    try {
      return Promise.resolve(handler(...args))
    } catch (cause) {
      return Promise.reject(cause)
    }
  },
  on(eventName, cb) {
    listeners.set(eventName, cb)
    return () => listeners.delete(eventName)
  },
}

const stubWailsPlugin = {
  name: 'stub-wails-lane2',
  enforce: 'pre',
  resolveId(id) {
    if (id === '@wailsio/runtime') return '\0wails-lane2'
  },
  load(id) {
    if (id !== '\0wails-lane2') return
    return `
      const bridge = globalThis.__lane2TestBridge
      export const Call = {
        ByID: (...args) => bridge.byID(...args),
        ByName: (...args) => bridge.byName(...args),
      }
      export const Create = new Proxy({}, { get: () => () => value => value })
      export class CancellablePromise extends Promise {}
      export const Browser = { OpenURL: async () => undefined }
      export const Clipboard = { SetText: async () => undefined }
      export const Events = { On: (name, cb) => bridge.on(name, cb) }
    `
  },
}

let server
let assistantMod
let refreshMod
let providersMod
let skillsMod
let chatThreadsMod
let workspaceMod
let modeMod

before(async () => {
  const storage = new Map()
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: key => storage.get(key) ?? null,
      setItem: (key, value) => void storage.set(key, String(value)),
      removeItem: key => void storage.delete(key),
    },
  })
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-gui-audit-lane2', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    ssr: { noExternal: ['@wailsio/runtime'] },
    plugins: [stubWailsPlugin, svelte({ compilerOptions: { runes: true } })],
  })
  assistantMod = await server.ssrLoadModule('/src/lib/stores/assistant.svelte.ts')
  refreshMod = await server.ssrLoadModule('/src/lib/ai/refresh.ts')
  providersMod = await server.ssrLoadModule('/src/lib/ai/providers.ts')
  skillsMod = await server.ssrLoadModule('/src/lib/stores/skillsManager.svelte.ts')
  chatThreadsMod = await server.ssrLoadModule('/src/lib/stores/chatThreads.svelte.ts')
  workspaceMod = await server.ssrLoadModule('/src/lib/stores/workspace.svelte.ts')
  modeMod = await server.ssrLoadModule('/src/lib/stores/mode.svelte.ts')
})

after(async () => {
  await server?.close()
  delete globalThis.__lane2TestBridge
})

function resetMocks() {
  calls.length = 0
  byNameCalls.length = 0
  methodHandlers.clear()
  byNameHandlers.clear()
}

// ---- Domain 1 #3: assistant.discover() must not cache [] on transient errors ----

test('Domain 1 #3: assistant.discover() leaves models unset on error and retries on next call', async () => {
  resetMocks()
  const { assistant } = assistantMod
  delete assistant.models.claude
  delete assistant.modelErrors.claude

  let attempt = 0
  methodHandlers.set('aiservice.ListModels', id => {
    attempt++
    if (attempt === 1) throw new Error('temporary CLI timeout')
    return [{ id: 'claude-sonnet-4-6', label: 'Claude Sonnet 4.6' }]
  })

  await assistant.discover('claude')
  assert.equal(assistant.models.claude, undefined, 'failed discover must not cache []')
  assert.match(assistant.modelErrors.claude ?? '', /temporary CLI timeout/)

  // A subsequent non-forced discover must retry instead of short-circuiting.
  await assistant.discover('claude')
  assert.deepEqual(assistant.models.claude, [{ id: 'claude-sonnet-4-6', label: 'Claude Sonnet 4.6' }])
  assert.equal(assistant.modelErrors.claude, undefined)
  assert.equal(attempt, 2)
})

// ---- Domain 2 #5 & Domain 6 #8: explicit Refresh bypasses backend caches ----

test('Domain 2 #5 & Domain 6 #8: assistant.detect(true), discover(id, true), and refreshUsage() call Go Refresh* methods', async () => {
  resetMocks()
  const { assistant } = assistantMod
  assistant.harnesses = null
  delete assistant.models.codex

  methodHandlers.set('aiservice.ListHarnesses', () => [{ id: 'codex', label: 'Codex', available: false }])
  byNameHandlers.set('edzet/internal/desktop.AIService.RefreshHarnesses', () => [
    { id: 'codex', label: 'Codex', available: true, image: true },
  ])
  methodHandlers.set('aiservice.ListModels', () => [{ id: 'stale-model', label: 'Stale' }])
  byNameHandlers.set('edzet/internal/desktop.AIService.RefreshModels', harness => [
    { id: `${harness}-fresh`, label: 'Fresh Model' },
  ])
  byNameHandlers.set('edzet/internal/desktop.AIService.RefreshUsage', () => [
    { harness: 'codex', label: 'Codex', available: true, plan: 'Plus', quota: [], checkedAt: '2026-12-29T00:00:00Z' },
  ])

  await assistant.detect(false)
  assert.equal(assistant.available('codex'), false)

  // Forced detect calls RefreshHarnesses and picks up the newly installed CLI.
  await assistant.detect(true)
  assert.equal(assistant.available('codex'), true)
  assert.ok(byNameCalls.some(c => c[0] === 'edzet/internal/desktop.AIService.RefreshHarnesses'))

  // Cached discover uses ListModels; forced discover bypasses Go TTL via RefreshModels.
  await assistant.discover('codex', false)
  assert.equal(assistant.models.codex?.[0]?.id, 'stale-model')

  await assistant.discover('codex', true)
  assert.equal(assistant.models.codex?.[0]?.id, 'codex-fresh')
  assert.ok(byNameCalls.some(c => c[0] === 'edzet/internal/desktop.AIService.RefreshModels' && c[1] === 'codex'))

  // refreshUsage invokes AIService.RefreshUsage.
  const usage = await refreshMod.refreshUsage()
  assert.equal(usage.length, 1)
  assert.equal(usage[0].harness, 'codex')
  assert.ok(byNameCalls.some(c => c[0] === 'edzet/internal/desktop.AIService.RefreshUsage'))

  // When RefreshUsage is absent (legacy stub), refreshUsage falls back cleanly to GetUsage.
  byNameHandlers.delete('edzet/internal/desktop.AIService.RefreshUsage')
  methodHandlers.set('aiservice.GetUsage', () => [{ harness: 'claude', label: 'Claude', available: true, plan: 'Max', quota: [], checkedAt: '' }])
  const fallbackUsage = await refreshMod.refreshUsage()
  assert.equal(fallbackUsage[0]?.harness, 'claude')
})

test('Domain 2 #5 & Domain 6 #8: ModelPicker and Setup wire Refresh to detect(true), refreshUsage(), and discover(..., true)', () => {
  const pickerSrc = read('../src/lib/components/ModelPicker.svelte')
  assert.match(pickerSrc, /await assistant\.detect\(true\)/)
  assert.match(pickerSrc, /refreshUsage\(\)/)
  assert.match(pickerSrc, /assistant\.discover\(item\.id, true\)/)

  const setupSrc = read('../src/lib/modals/Setup.svelte')
  assert.match(setupSrc, /assistant\.detect\(refreshModels\)/)
  assert.match(setupSrc, /loadUsage\(refreshModels\)/)
  assert.match(setupSrc, /force \? await refreshUsage\(\)/)
  assert.match(setupSrc, /assistant\.discover\(target, true\)/)
})

// ---- Domain 2 #1: skillsManager starts in default Chat layout and default skills are preserved ----

test('Domain 2 #1: skillsManager retries after error and newChat() does not freeze empty default skills before load', async () => {
  resetMocks()
  const { skillsManager } = skillsMod
  const { chatThreads } = chatThreadsMod
  const { studio } = workspaceMod
  const { workspaceMode } = modeMod

  skillsManager.stop()
  skillsManager.available = []
  skillsManager.loaded = false
  skillsManager.error = ''
  chatThreads.scopes = {}
  chatThreads.threads = {}
  workspaceMode.current = 'presentations'
  studio.documents = [{ id: 'deck-1', kind: 'presentation' }]

  // Clicking New chat before skillsManager has loaded must NOT freeze draft.skills to [].
  const scope = { projectId: 'proj-1', documentId: 'deck-1' }
  chatThreads.newChat(scope)
  assert.equal(chatThreads.scopes[chatThreadsMod.scopeKey(scope)]?.draft.skills, undefined)

  // First ListSkills fails transiently: loaded must remain false so dispatch() retries.
  let skillCalls = 0
  methodHandlers.set('skillsservice.ListSkills', () => {
    skillCalls++
    if (skillCalls === 1) throw new Error('skills store busy')
    return [
      { name: 'presentation-designer', description: 'Slides', source: 'bundled', enabled: true, defaultFor: ['presentation'] },
      { name: 'disabled-skill', description: 'Off', source: 'bundled', enabled: false, defaultFor: ['presentation'] },
    ]
  })

  await skillsManager.refresh()
  assert.equal(skillsManager.loaded, false)
  assert.match(skillsManager.error, /skills store busy/)

  // Retry succeeds and default skills immediately apply to the draft.
  await skillsManager.refresh()
  assert.equal(skillsManager.loaded, true)
  assert.equal(skillsManager.available.length, 1)
  assert.deepEqual(chatThreads.settings(scope).skills, ['presentation-designer'])

  // BottomChat starts skillsManager on mount and waits for refresh() before computing default skills in dispatch().
  const bottomChatSrc = read('../src/lib/ai/BottomChat.svelte')
  assert.match(bottomChatSrc, /onMount\(\(\) => \{\s*skillsManager\.start\(\)/)
  const waitIdx = bottomChatSrc.indexOf('if (!skillsManager.loaded) await skillsManager.refresh()')
  const settingsIdx = bottomChatSrc.indexOf('const chosen = chatThreads.settings(target)')
  assert.ok(waitIdx > 0 && settingsIdx > waitIdx, 'dispatch() must await skillsManager.refresh() before chatThreads.settings(target)')
})

// ---- Domain 2 #2: PluginsView must not swallow GitHub install errors ----

test('Domain 2 #2: PluginsView ignores outside pointerdown during trust modal and falls back to page alert if install popover closed', () => {
  const src = read('../src/lib/components/PluginsView.svelte')
  assert.match(src, /const outside = \(event: PointerEvent\) => \{\s*if \(trust\) return/)
  assert.match(src, /function popoverKey\(event: KeyboardEvent\) \{\s*if \(trust\) return/)
  assert.match(src, /\{#if \(error && !\(installOpen && failed === 'install'\)\) \|\| plugins\.listError\}/)
})

// ---- Domain 2 #3: SidebarUsage refreshes plugin quotas on startup & API key changes ----

test('Domain 2 #3: SidebarUsage force-refreshes usage on onProvidersSynced after harnesses settle without duplicate ListHarnesses', async () => {
  resetMocks()
  const { assistant } = assistantMod
  let detectCalls = 0
  let resolveDetect
  methodHandlers.set('aiservice.ListHarnesses', () => {
    detectCalls++
    return new Promise(resolve => { resolveDetect = resolve })
  })

  providersMod.notifyProvidersSynced()
  const waiter = assistant.whenHarnessesReady()
  await Promise.resolve()
  resolveDetect([{ id: 'openrouter', label: 'OpenRouter', source: 'plugin', available: true }])
  await waiter
  assert.equal(detectCalls, 1, 'whenHarnessesReady must share the active detection without issuing a duplicate call')

  const sidebarSrc = read('../src/lib/components/SidebarUsage.svelte')
  assert.doesNotMatch(sidebarSrc, /providerSignature/, 'must not suppress usage refresh via ID-only providerSignature')
  assert.match(sidebarSrc, /onProvidersSynced\(\(\) => \{\s*void assistant\.whenHarnessesReady\(\)\.finally/)
  assert.match(sidebarSrc, /void refresh\(true\)/)
  assert.match(sidebarSrc, /await refreshUsage\(\)/)
})

// ---- Domain 2 #4, #6, #7: BenchmarkView & SetupPanel & Arena fixes ----

test('Domain 2 #4, #6, #7: BenchmarkView refreshes background finished runs, keys Arena by summary.id, and handles empty/error states', () => {
  const benchSrc = read('../src/lib/components/BenchmarkView.svelte')
  // #4: background finished events still refreshRuns() even when viewing another run
  assert.match(benchSrc, /if \(event\.phase === 'finished'\)/)
  assert.match(benchSrc, /if \(event\.runId === summary\?\.id\)[\s\S]*?else \{\s*void refreshRuns\(\)/)
  // #4: open(id) syncs runs entry with fresh detail.summary
  assert.match(benchSrc, /const idx = runs\.findIndex\(run => run\.id === fresh\.id\)/)
  // #6: catalog loading state with Retry action
  assert.match(benchSrc, /let catalogLoading = \$state\(true\)/)
  assert.match(benchSrc, /onclick=\{\(\) => void loadCatalog\(\)\}[\s\S]*?Retry/)
  // #7: Arena keyed by summary.id
  assert.match(benchSrc, /\{#key summary\.id\}<Arena /)

  const setupPanelSrc = read('../src/lib/components/benchmark/SetupPanel.svelte')
  // #6: per-harness loading state distinguishes loading from resolved empty models
  assert.match(setupPanelSrc, /let modelLoading = \$state<Record<string, boolean>>\(\{\}\)/)
  assert.match(setupPanelSrc, /\{:else if !rows\.length\}<span class="note">No models available<\/span>/)
})

// ---- Domain 2 #8: SkillsManager outside click does not steal focus back to trigger ----

test('Domain 2 #8: SkillsManager outside handler calls close(false) instead of returning focus to trigger', () => {
  const src = read('../src/lib/components/SkillsManager.svelte')
  assert.match(src, /function outside\(event: Event\) \{\s*const path = event\.composedPath\(\)\s*if \(path\.includes\(panel\) \|\| path\.includes\(btn\)\) return\s*close\(false\)\s*\}/)
})
