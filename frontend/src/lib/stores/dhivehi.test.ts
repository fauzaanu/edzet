import assert from 'node:assert/strict'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer, type ViteDevServer } from 'vite'
import type {
  CheckResult,
  ExplainWordRequest,
  ExplainWordResult,
  LookupResult,
  ReviewTextRequest,
  ReviewTextResult,
  Status,
} from '../api/dhivehi'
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
let extractSentenceAt: (text: string, offset: number, maxLength?: number) => string
let locatePhraseSpan: (text: string, hintStart: number, original: string, hintEnd?: number) => { start: number; end: number } | null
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
  extractSentenceAt = mod.extractSentenceAt
  locatePhraseSpan = mod.locatePhraseSpan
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

function makeMockApi(overrides: Partial<DhivehiApi> = {}) {
  let checkCalls = 0
  let lookupCalls = 0
  let statusCalls = 0
  let cachedAICalls = 0
  let explainAICalls = 0
  let reviewAICalls = 0
  const cancelledRunIds: string[] = []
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
    async getCachedWordAI() {
      cachedAICalls++
      return null
    },
    async explainWordAI(req: ExplainWordRequest): Promise<ExplainWordResult> {
      explainAICalls++
      return {
        word: req.word,
        phrase: req.word === 'ބްލެކް' ? 'ބްލެކް މާކެޓް' : req.word,
        root: 'މާކެޓް',
        category: 'loanword',
        meaningDv: 'ގާނޫނާ ޚިލާފަށް ހިންގާ ވިޔަފާރި',
        meaningEn: 'Black market; illicit trade',
        register: 'journalistic',
        verdict: 'optional_alternative',
        note: 'Common English loanword phrase in Dhivehi news.',
        alternatives: [
          {
            original: 'ބްލެކް މާކެޓް',
            replacement: 'ވަގު ވިޔަފާރި',
            register: 'formal',
            reason: 'Native Dhivehi equivalent for the full idiom',
          },
        ],
        cached: false,
        model: req.model || 'gemini-4-neon',
      }
    },
    async reviewTextAI(req: ReviewTextRequest): Promise<ReviewTextResult> {
      reviewAICalls++
      return {
        detectedRegister: 'Formal Dhivehi',
        summary: 'Mostly clear prose with two suggested improvements.',
        model: req.model || 'gemini-4-neon',
        suggestions: [
          {
            id: 'sug-1',
            category: 'spelling',
            severity: 'error',
            start: 0,
            end: 6,
            original: 'ބްލެކް',
            replacement: 'ވަގު',
            reason: 'Spelling correction',
          },
          {
            id: 'sug-2',
            category: 'phrasing',
            severity: 'suggestion',
            start: 0,
            end: 13,
            original: 'ބްލެކް މާކެޓް',
            replacement: 'ވަގު ވިޔަފާރި',
            reason: 'More natural Dhivehi phrasing',
          },
        ],
      }
    },
    async cancelAIRun(runId = '') {
      cancelledRunIds.push(runId)
    },
    ...overrides,
  }

  return {
    api,
    counts: () => ({
      checkCalls,
      lookupCalls,
      statusCalls,
      cachedAICalls,
      explainAICalls,
      reviewAICalls,
      cancelledRunIds: [...cancelledRunIds],
    }),
    emitProgress: (event: any) => progressListener?.(event),
  }
}

test('containsThaana detects Thaana and skips pure English', () => {
  assert.equal(containsThaana(''), false)
  assert.equal(containsThaana('Hello world 123!'), false)
  assert.equal(containsThaana('ދިވެހި'), true)
  assert.equal(containsThaana('Hello ދިވެހި world'), true)
})

test('extractSentenceAt extracts clean bounded sentence context on mixed and Thaana paragraphs', () => {
  const doc = '# ސުރުޚީ\n\nމިއަދު **ބްލެކް މާކެޓް** ގައި ޑޮލަރުގެ އަގު މަތިވެއްޖެއެވެ. ދެވަނަ ޖުމްލަ މިތާނގައި ވެއެވެ.'
  const offset = doc.indexOf('ބްލެކް')
  const sentence = extractSentenceAt(doc, offset)
  assert.equal(sentence, 'މިއަދު ބްލެކް މާކެޓް ގައި ޑޮލަރުގެ އަގު މަތިވެއްޖެއެވެ.')

  // Long paragraph is bounded cleanly around the offset.
  const longText = `${'ދިވެހި '.repeat(60)}ބްލެކް މާކެޓް ${'ބަސް '.repeat(60)}`
  const longOffset = longText.indexOf('ބްލެކް')
  const bounded = extractSentenceAt(longText, longOffset, 120)
  assert.ok(bounded.length <= 120)
  assert.ok(bounded.includes('ބްލެކް'))
})

test('locatePhraseSpan prefers exact UTF-16 span and safely falls back when edited', () => {
  const text = 'މިއަދު ބްލެކް މާކެޓް ގައި ވިޔަފާރި ކުރެވެއެވެ.'
  const phrase = 'ބްލެކް މާކެޓް'
  const exactStart = text.indexOf(phrase)
  assert.deepEqual(
    locatePhraseSpan(text, exactStart, phrase, exactStart + phrase.length),
    { start: exactStart, end: exactStart + phrase.length },
  )

  // Offset shifted by an edit earlier in the paragraph.
  const shifted = 'އިތުރު ' + text
  const found = locatePhraseSpan(shifted, exactStart, phrase, exactStart + phrase.length)
  assert.deepEqual(found, { start: shifted.indexOf(phrase), end: shifted.indexOf(phrase) + phrase.length })
})

test('highlightUnknownWords defaults to false on prefs v2 and persists updates', () => {
  const { api } = makeMockApi()
  const store = createDhivehiStore(api)

  assert.equal(DHIVEHI_PREFS_KEY, 'edzet.dhivehi.prefs.v2')
  assert.equal(store.prefs.lintOrthography, true)
  assert.equal(store.prefs.highlightUnknownWords, false)
  assert.equal(store.prefs.checkPunctuation, true)
  assert.equal(store.prefs.hoverLookup, true)
  assert.equal(store.prefs.checkAIOutput, true)
  assert.equal(store.activeTab, 'review')

  const initialRev = store.revision
  store.setPref('highlightUnknownWords', true)
  assert.equal(store.prefs.highlightUnknownWords, true)
  assert.equal(store.revision, initialRev + 1)

  const saved = JSON.parse(storage.get(DHIVEHI_PREFS_KEY)!)
  assert.equal(saved.highlightUnknownWords, true)

  const reloaded = createDhivehiStore(api)
  assert.equal(reloaded.prefs.highlightUnknownWords, true)

  store.destroy()
  reloaded.destroy()
})

test('checkDocument and lookupWord incur ZERO automatic AI calls', async () => {
  const { api, counts } = makeMockApi()
  const store = createDhivehiStore(api)

  await store.checkDocument('ދިވެހި ބްލެކް މާކެޓް', 'proj-1')
  await store.lookupWord('ބްލެކް', 'proj-1')
  await store.checkText('ދިވެހި ޓެސްޓު', 'proj-1')

  const c = counts()
  assert.equal(c.explainAICalls, 0)
  assert.equal(c.reviewAICalls, 0)
  assert.equal(c.checkCalls, 2)
  assert.equal(c.lookupCalls, 1)

  store.destroy()
})

test('pure English documents incur zero checkText or lookupWord IPC calls', async () => {
  const { api, counts } = makeMockApi()
  const store = createDhivehiStore(api)

  const checkRes = await store.checkDocument('Pure English paragraph with markdown **bold**.', 'proj-1')
  assert.equal(checkRes.issues?.length, 0)
  assert.equal(store.issues.length, 0)

  const lookupRes = await store.lookupWord('English', 'proj-1')
  assert.equal(lookupRes, null)
  assert.equal(counts().checkCalls, 0)
  assert.equal(counts().lookupCalls, 0)
  assert.equal(counts().explainAICalls, 0)
  assert.equal(counts().reviewAICalls, 0)

  store.destroy()
})

test('explicit runReview, dismissSuggestion, clearReview, and document switch lifecycle', async () => {
  const { api, counts } = makeMockApi()
  const store = createDhivehiStore(api)

  const res = await store.runReview('ބްލެކް މާކެޓް ގައި ވިޔަފާރި', 'doc-1', 'proj-1', {
    harness: 'antigravity',
    model: 'gemini-4-neon',
    effort: 'low',
  })
  assert.ok(res)
  assert.equal(counts().reviewAICalls, 1)
  assert.equal(store.reviewRunning, false)
  assert.equal(store.reviewDocId, 'doc-1')
  assert.equal(store.activeReviewSuggestions.length, 2)

  store.dismissSuggestion('sug-1')
  assert.equal(store.activeReviewSuggestions.length, 1)
  assert.equal(store.activeReviewSuggestions[0].id, 'sug-2')

  // Switching documents clears stale review state cleanly.
  store.setActiveDocument('doc-2')
  assert.equal(store.reviewResult, null)
  assert.equal(store.activeReviewSuggestions.length, 0)
  assert.equal(store.reviewDocId, '')

  // Re-run and explicitly clear.
  await store.runReview('ބްލެކް މާކެޓް ގައި ވިޔަފާރި', 'doc-2', 'proj-1')
  assert.equal(store.activeReviewSuggestions.length, 2)
  store.clearReview()
  assert.equal(store.reviewResult, null)
  assert.equal(store.activeReviewSuggestions.length, 0)

  store.destroy()
})

test('explicit runReview and askLookupAI cancellation transitions state cleanly', async () => {
  let resolveReview!: (val: ReviewTextResult) => void
  let resolveLookup!: (val: ExplainWordResult) => void
  const { api, counts } = makeMockApi({
    reviewTextAI() {
      return new Promise<ReviewTextResult>(r => { resolveReview = r })
    },
    explainWordAI() {
      return new Promise<ExplainWordResult>(r => { resolveLookup = r })
    },
  })
  const store = createDhivehiStore(api)

  const reviewPromise = store.runReview('ދިވެހި ލިޔުން', 'doc-1', 'proj-1')
  assert.equal(store.reviewRunning, true)
  const reviewId = store.reviewRunId
  assert.ok(reviewId)

  await store.cancelReview()
  assert.equal(store.reviewRunning, false)
  assert.equal(store.reviewRunId, '')
  assert.ok(counts().cancelledRunIds.includes(reviewId))

  // Late resolution after cancel must be ignored.
  resolveReview({ summary: 'Late', suggestions: [] })
  assert.equal(await reviewPromise, null)
  assert.equal(store.reviewResult, null)

  const lookupPromise = store.askLookupAI('ބްލެކް', 'proj-1')
  assert.equal(store.lookupAIRunning, true)
  const lookupId = store.lookupAIRunId
  assert.ok(lookupId)

  await store.cancelLookupAI()
  assert.equal(store.lookupAIRunning, false)
  assert.equal(store.lookupAIRunId, '')
  assert.ok(counts().cancelledRunIds.includes(lookupId))

  resolveLookup({
    word: 'ބްލެކް',
    phrase: 'ބްލެކް',
    category: 'loanword',
    meaningDv: '',
    meaningEn: 'black',
    verdict: 'keep',
    alternatives: [],
    cached: false,
  })
  assert.equal(await lookupPromise, null)
  assert.equal(store.lookupAIResult, null)

  store.destroy()
})

test('explicit explainWord and askLookupAI populate results on demand', async () => {
  const { api, counts } = makeMockApi()
  const store = createDhivehiStore(api)

  const direct = await store.explainWord({ word: 'ބްލެކް', sentence: 'ބްލެކް މާކެޓް' })
  assert.equal(direct.phrase, 'ބްލެކް މާކެޓް')
  assert.equal(direct.alternatives?.length, 1)

  const lookupAI = await store.askLookupAI('ބްލެކް', 'proj-1', { harness: 'antigravity', model: 'gemini-4-neon' })
  assert.equal(lookupAI?.category, 'loanword')
  assert.equal(store.lookupAIResult?.phrase, 'ބްލެކް މާކެޓް')
  assert.equal(store.lookupAIRunning, false)
  assert.equal(counts().explainAICalls, 2)

  store.destroy()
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
