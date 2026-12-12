import assert from 'node:assert/strict'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer, type ViteDevServer } from 'vite'
import type { CheckResult, LookupResult, Status } from '../api/dhivehi'
import type { DhivehiApi } from './dhivehi.svelte'

const root = fileURLToPath(new URL('../../..', import.meta.url))
const storage = new Map<string, string>()

;(globalThis as { localStorage?: Storage }).localStorage ??= {
  get length() { return storage.size },
  clear() { storage.clear() },
  getItem(key: string) { return storage.get(key) ?? null },
  key(index: number) { return [...storage.keys()][index] ?? null },
  removeItem(key: string) { storage.delete(key) },
  setItem(key: string, value: string) { storage.set(key, String(value)) },
} as Storage

let server: ViteDevServer
let createDhivehiStore: (api?: DhivehiApi) => ReturnType<typeof import('./dhivehi.svelte').createDhivehiStore>
let containsThaana: (text: string) => boolean
let DHIVEHI_PREFS_KEY: string

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../../../node_modules/.vite-dhivehi-test', import.meta.url)),
    root,
    configFile: false,
    logLevel: 'silent',
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    plugins: [svelte()],
  })
  const mod = await server.ssrLoadModule('/src/lib/stores/dhivehi.svelte.ts')
  createDhivehiStore = mod.createDhivehiStore
  containsThaana = mod.containsThaana
  DHIVEHI_PREFS_KEY = mod.DHIVEHI_PREFS_KEY
})

after(async () => {
  await server?.close()
})

beforeEach(() => {
  storage.clear()
})

function makeStatus(installed = true): Status {
  return {
    radheef: {
      id: 'radheef',
      name: 'Radheef',
      installed,
      entryCount: installed ? 29800 : 0,
      attribution: 'mismaah/dhivehi_nlp',
      sourceUrl: 'https://github.com/mismaah/dhivehi_nlp',
      license: 'MIT',
      sizeHint: '14.6 MB',
    },
    wiktionary: {
      id: 'wiktionary',
      name: 'English Glosses',
      installed: false,
      entryCount: 0,
      attribution: 'Kaikki.org',
      sourceUrl: 'https://kaikki.org',
      license: 'CC-BY-SA',
      sizeHint: '3.4 MB',
    },
    customPackCount: 0,
    totalEntries: installed ? 29800 : 0,
    personalWordCount: 0,
    vaultWordCount: 0,
  }
}

function makeMockApi() {
  let checkCalls = 0
  let lookupCalls = 0
  let statusCalls = 0
  let progressListener: ((event: any) => void) | null = null

  const api: DhivehiApi = {
    async getStatus() {
      statusCalls++
      return makeStatus(true)
    },
    async downloadRadheef() { return makeStatus(true) },
    async downloadWiktionary() { return makeStatus(true) },
    async deleteDataset() { return makeStatus(false) },
    async pickAndImportPack() { return makeStatus(true) },
    async lookupWord(word: string): Promise<LookupResult> {
      lookupCalls++
      return {
        word,
        found: true,
        entries: [{ word, normWord: word, pos: 'noun', defDv: 'މާނަ', defEn: 'meaning', source: 'radheef' }],
        inPersonalDict: false,
        inVaultGlossary: false,
        issues: [],
        suggestions: [],
        dictionaryReady: true,
      }
    },
    async searchDictionary() { return [] },
    async checkText(text: string): Promise<CheckResult> {
      checkCalls++
      return {
        issues: [
          {
            kind: 'unknown_word' as any,
            severity: 'warning' as any,
            start: 0,
            end: text.length,
            word: 'ޓެސްޓު',
            message: 'Word not found in Radheef',
            fixes: [{ label: 'ޓެސްޓް', text: 'ޓެސްޓް' }],
          },
          {
            kind: 'missing_fili' as any,
            severity: 'error' as any,
            start: 0,
            end: 2,
            word: 'ދވ',
            message: 'Consonant missing fili',
            fixes: [],
          },
        ],
        summary: {
          total: 2,
          errors: 1,
          warnings: 1,
          info: 0,
          orthographyIssues: 1,
          unknownWords: 1,
          thaanaWords: 2,
        },
        dictionaryReady: true,
      }
    },
    async listCustomWords() { return [] },
    async addCustomWord(_scope, _pid, word, definition = '', note = '') {
      return { word, definition, note, addedAt: '2026-12-12T00:00:00Z' }
    },
    async removeCustomWord() {},
    onDhivehiProgress(listener) {
      progressListener = listener
      return () => { progressListener = null }
    },
  }

  return {
    api,
    counts: () => ({ checkCalls, lookupCalls, statusCalls }),
    emitProgress: (event: any) => progressListener?.(event),
  }
}

test('containsThaana detects Thaana and skips pure English', () => {
  assert.equal(containsThaana(''), false)
  assert.equal(containsThaana('Hello world 123!'), false)
  assert.equal(containsThaana('ދިވެހި'), true)
  assert.equal(containsThaana('Hello ދިވެހި world'), true)
})

test('pure English documents incur zero checkText or lookupWord IPC calls', async () => {
  const { api, counts } = makeMockApi()
  const store = createDhivehiStore(api)

  const checkRes = await store.checkDocument('Pure English paragraph with markdown **bold**.', 'proj-1')
  assert.equal(checkRes.issues?.length, 0)
  assert.equal(store.issues.length, 0)

  const lookupRes = await store.lookupWord('English', 'proj-1')
  assert.equal(lookupRes, null)
  assert.deepEqual(counts(), { checkCalls: 0, lookupCalls: 0, statusCalls: 0 })

  store.destroy()
})

test('persists preferences to localStorage and bumps revision', () => {
  const { api } = makeMockApi()
  const store = createDhivehiStore(api)

  assert.equal(store.prefs.lintOrthography, true)
  assert.equal(store.prefs.highlightUnknownWords, true)
  assert.equal(store.prefs.checkPunctuation, true)
  assert.equal(store.prefs.hoverLookup, true)
  assert.equal(store.prefs.checkAIOutput, true)

  const initialRev = store.revision
  store.setPref('highlightUnknownWords', false)
  assert.equal(store.prefs.highlightUnknownWords, false)
  assert.equal(store.revision, initialRev + 1)

  const saved = JSON.parse(storage.get(DHIVEHI_PREFS_KEY)!)
  assert.equal(saved.highlightUnknownWords, false)

  // Reloading a new store reads the persisted preference.
  const reloaded = createDhivehiStore(api)
  assert.equal(reloaded.prefs.highlightUnknownWords, false)

  store.destroy()
  reloaded.destroy()
})

test('checkDocument filters ignoredWords and ignoreWord clears matching issues immediately', async () => {
  const { api } = makeMockApi()
  const store = createDhivehiStore(api)

  await store.checkDocument('ދިވެހި ޓެސްޓު', 'proj-1')
  assert.equal(store.issues.length, 2)
  assert.equal(store.summary?.total, 2)

  const revBefore = store.revision
  store.ignoreWord('ޓެސްޓު')
  assert.equal(store.revision, revBefore + 1)
  assert.equal(store.issues.length, 1)
  assert.equal(store.issues[0].word, 'ދވ')
  assert.equal(store.summary?.total, 1)
  assert.equal(store.summary?.unknownWords, 0)

  store.destroy()
})

test('lookupWord caches repeat lookups and clears cache on custom word or progress completion', async () => {
  const { api, counts, emitProgress } = makeMockApi()
  const store = createDhivehiStore(api)

  const first = await store.lookupWord('ދިވެހި', 'proj-1')
  const second = await store.lookupWord('ދިވެހި', 'proj-1')
  assert.equal(first?.found, true)
  assert.equal(second?.found, true)
  assert.equal(counts().lookupCalls, 1)

  await store.addCustomWord('personal', 'proj-1', 'އެޑްޒެޓް', 'Edzet')
  await store.lookupWord('ދިވެހި', 'proj-1')
  assert.equal(counts().lookupCalls, 2)

  emitProgress({
    packId: 'radheef',
    stage: 'downloading',
    downloadedBytes: 50,
    totalBytes: 100,
    percent: 50,
    entryCount: 0,
  })
  assert.equal(store.progress?.percent, 50)

  emitProgress({
    packId: 'radheef',
    stage: 'completed',
    downloadedBytes: 100,
    totalBytes: 100,
    percent: 100,
    entryCount: 29800,
  })
  await store.lookupWord('ދިވެހި', 'proj-1')
  assert.equal(counts().lookupCalls, 3)

  emitProgress({
    packId: 'wiktionary',
    stage: 'failed',
    downloadedBytes: 10,
    totalBytes: 100,
    percent: 10,
    entryCount: 0,
    error: 'Network error',
  })
  assert.equal(store.error, 'Network error')

  store.destroy()
})

test('checkText skips IPC when all checks are disabled and manages dataset lifecycle', async () => {
  const { api, counts } = makeMockApi()
  const store = createDhivehiStore(api)

  store.updatePrefs({ lintOrthography: false, highlightUnknownWords: false, checkPunctuation: false })
  const res = await store.checkText('ދިވެހި', 'proj-1')
  assert.equal(res.issues?.length, 0)
  assert.equal(counts().checkCalls, 0)

  const revBefore = store.revision
  const installed = await store.downloadRadheef()
  assert.equal(installed?.radheef?.installed, true)
  assert.equal(store.dictionaryReady, true)
  assert.equal(store.revision, revBefore + 1)

  const deleted = await store.deleteDataset('radheef')
  assert.equal(deleted?.radheef?.installed, false)
  assert.equal(store.dictionaryReady, false)
  assert.equal(store.progress, null)

  store.openLookup('  ދިވެހި  ')
  assert.equal(store.activeTab, 'lookup')
  assert.equal(store.searchQuery, 'ދިވެހި')

  store.openTab('manage')
  assert.equal(store.activeTab, 'manage')

  store.destroy()
})
