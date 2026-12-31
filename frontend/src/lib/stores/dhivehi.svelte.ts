import * as defaultApi from '../api/dhivehi'
import type {
  CheckOptions,
  CheckResult,
  CheckSummary,
  CustomWord,
  DhivehiProgressEvent,
  Entry,
  ExplainWordRequest,
  ExplainWordResult,
  Issue,
  LookupResult,
  ReviewSuggestion,
  ReviewTextRequest,
  ReviewTextResult,
  Status,
} from '../api/dhivehi'
import { dhivehiFeature } from '../dhivehi/feature.svelte'
import { modelPicker } from './modelPicker.svelte'

export const DHIVEHI_PREFS_KEY = 'edzet.dhivehi.prefs.v2'

export interface DhivehiPrefs {
  lintOrthography: boolean
  highlightUnknownWords: boolean
  checkPunctuation: boolean
  hoverLookup: boolean
  checkAIOutput: boolean
}

export const defaultDhivehiPrefs: DhivehiPrefs = {
  lintOrthography: true,
  highlightUnknownWords: false,
  checkPunctuation: true,
  hoverLookup: true,
  checkAIOutput: true,
}

export type DhivehiPanelTab = 'review' | 'lookup' | 'manage'
export type ReviewFocus = 'all' | 'spelling' | 'phrasing' | 'register'

export interface ActiveAITarget {
  harness: string
  model: string
  effort: string
  label: string
  configured: boolean
}

export interface DhivehiApi {
  getStatus: (projectId?: string) => Promise<Status>
  downloadRadheef: () => Promise<Status>
  downloadWiktionary: () => Promise<Status>
  deleteDataset: (id: string) => Promise<Status>
  pickAndImportPack: () => Promise<Status>
  lookupWord: (word: string, projectId?: string) => Promise<LookupResult>
  searchDictionary: (query: string, projectId?: string, limit?: number) => Promise<Entry[]>
  checkText: (text: string, projectId: string, opts: CheckOptions) => Promise<CheckResult>
  listCustomWords: (scope: 'personal' | 'vault', projectId?: string) => Promise<CustomWord[]>
  addCustomWord: (scope: 'personal' | 'vault', projectId: string, word: string, definition?: string, note?: string) => Promise<CustomWord>
  removeCustomWord: (scope: 'personal' | 'vault', projectId: string, word: string) => Promise<void>
  onDhivehiProgress: (listener: (event: DhivehiProgressEvent) => void) => () => void
  getCachedWordAI: (word: string, sentence?: string, model?: string) => Promise<ExplainWordResult | null>
  explainWordAI: (req: ExplainWordRequest) => Promise<ExplainWordResult>
  reviewTextAI: (req: ReviewTextRequest) => Promise<ReviewTextResult>
  cancelAIRun: (runId?: string) => Promise<void>
}

const THAANA_RE = /[\u0780-\u07B1]/
const SENTENCE_END_RE = /[.!?؟۔…]/

/** Fast check for whether text contains any Thaana code point (U+0780..U+07B1). */
export function containsThaana(text: string): boolean {
  return THAANA_RE.test(text)
}

/**
 * Locates the exact UTF-16 [start, end) span of `original` in `text`.
 * Prefers the exact [hintStart, hintEnd) match when still valid, otherwise finds
 * the occurrence closest to (or containing) `hintStart` so multi-word phrases
 * are always replaced as a whole rather than half an idiom.
 */
export function locatePhraseSpan(
  text: string,
  hintStart: number,
  original: string,
  hintEnd?: number,
): { start: number; end: number } | null {
  if (!text || !original) return null
  if (
    hintEnd !== undefined &&
    Number.isInteger(hintStart) &&
    Number.isInteger(hintEnd) &&
    hintStart >= 0 &&
    hintEnd <= text.length &&
    text.slice(hintStart, hintEnd) === original
  ) {
    return { start: hintStart, end: hintEnd }
  }
  const anchor = Math.max(0, Math.min(hintStart, text.length))
  let bestIdx = -1
  let bestScore = Number.POSITIVE_INFINITY
  let from = 0
  while (from <= text.length - original.length) {
    const idx = text.indexOf(original, from)
    if (idx < 0) break
    const end = idx + original.length
    const contains = anchor >= idx && anchor <= end
    const dist = contains ? 0 : Math.min(Math.abs(idx - anchor), Math.abs(end - anchor))
    if (dist < bestScore) {
      bestScore = dist
      bestIdx = idx
      if (dist === 0) break
    }
    from = idx + 1
  }
  if (bestIdx < 0) return null
  return { start: bestIdx, end: bestIdx + original.length }
}

function cleanMarkdownSnippet(raw: string): string {
  return raw
    .replace(/^\s{0,3}(?:#{1,6}\s+|(?:>\s*)+|(?:[-*+]|\d+[.)])\s+)/, '')
    .replace(/\{[^}\n]{1,120}\}/g, '')
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .replace(/[*_~`]+/g, '')
    .replace(/\s+/g, ' ')
    .trim()
}

/**
 * Extracts the containing sentence/line around a UTF-16 offset (bounded ~400 chars,
 * skipping markdown markers cleanly) so hover AI explanations have exact sentence context.
 */
export function extractSentenceAt(text: string, offset: number, maxLength = 400): string {
  if (!text) return ''
  const clamped = Math.max(0, Math.min(offset, text.length))

  let lineStart = text.lastIndexOf('\n', Math.max(0, clamped - 1))
  lineStart = lineStart < 0 ? 0 : lineStart + 1
  let lineEnd = text.indexOf('\n', clamped)
  if (lineEnd < 0) lineEnd = text.length

  const line = text.slice(lineStart, lineEnd)
  const local = clamped - lineStart

  let sentStart = 0
  for (let i = Math.min(local - 1, line.length - 1); i >= 0; i--) {
    if (SENTENCE_END_RE.test(line[i]) && (i + 1 >= line.length || /\s/.test(line[i + 1]))) {
      sentStart = i + 1
      break
    }
  }

  let sentEnd = line.length
  for (let i = Math.max(0, local); i < line.length; i++) {
    if (SENTENCE_END_RE.test(line[i])) {
      sentEnd = i + 1
      break
    }
  }

  const rawSlice = line.slice(sentStart, sentEnd)
  const cleaned = cleanMarkdownSnippet(rawSlice)
  if (cleaned.length <= maxLength) return cleaned

  const ratio = rawSlice.length > 0 ? Math.max(0, Math.min(1, (local - sentStart) / rawSlice.length)) : 0.5
  const center = Math.round(ratio * cleaned.length)
  let start = Math.max(0, center - Math.floor(maxLength / 2))
  let end = Math.min(cleaned.length, start + maxLength)
  if (end - start < maxLength) start = Math.max(0, end - maxLength)

  if (start > 0) {
    const nextSpace = cleaned.indexOf(' ', start)
    if (nextSpace > start && nextSpace - start < 40) start = nextSpace + 1
  }
  if (end < cleaned.length) {
    const prevSpace = cleaned.lastIndexOf(' ', end)
    if (prevSpace > start && end - prevSpace < 40) end = prevSpace
  }
  return cleaned.slice(start, end).trim()
}

/** Reads the user's currently selected harness/model/effort from Edzet's shared ModelPicker store. */
export function resolveActiveAITarget(): ActiveAITarget {
  try {
    const sel = modelPicker.activeSelection()
    if (!sel.harness || !sel.provider) {
      return { harness: '', model: '', effort: '', label: '', configured: false }
    }
    const effort = modelPicker.effortFor(sel.harness, sel.rawModelId)
    const label = sel.modelLabel && sel.modelLabel !== 'Default'
      ? sel.modelLabel
      : sel.provider.label
    return {
      harness: sel.harness,
      model: sel.rawModelId,
      effort,
      label,
      configured: true,
    }
  } catch {
    return { harness: '', model: '', effort: '', label: '', configured: false }
  }
}

function nextRunId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return `dv-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}

function loadPrefs(): DhivehiPrefs {
  try {
    const raw = typeof localStorage !== 'undefined' ? localStorage.getItem(DHIVEHI_PREFS_KEY) : null
    if (!raw) return { ...defaultDhivehiPrefs }
    const parsed = JSON.parse(raw) as Partial<DhivehiPrefs>
    return {
      lintOrthography: typeof parsed.lintOrthography === 'boolean' ? parsed.lintOrthography : defaultDhivehiPrefs.lintOrthography,
      highlightUnknownWords: typeof parsed.highlightUnknownWords === 'boolean' ? parsed.highlightUnknownWords : defaultDhivehiPrefs.highlightUnknownWords,
      checkPunctuation: typeof parsed.checkPunctuation === 'boolean' ? parsed.checkPunctuation : defaultDhivehiPrefs.checkPunctuation,
      hoverLookup: typeof parsed.hoverLookup === 'boolean' ? parsed.hoverLookup : defaultDhivehiPrefs.hoverLookup,
      checkAIOutput: typeof parsed.checkAIOutput === 'boolean' ? parsed.checkAIOutput : defaultDhivehiPrefs.checkAIOutput,
    }
  } catch {
    return { ...defaultDhivehiPrefs }
  }
}

function savePrefs(prefs: DhivehiPrefs): void {
  try {
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(DHIVEHI_PREFS_KEY, JSON.stringify(prefs))
    }
  } catch {
    // Ignore storage quota or SSR errors.
  }
}

function emptySummary(): CheckSummary {
  return {
    total: 0,
    errors: 0,
    warnings: 0,
    info: 0,
    orthographyIssues: 0,
    unknownWords: 0,
    thaanaWords: 0,
  }
}

function summarizeIssues(issues: Issue[], baseSummary?: CheckSummary): CheckSummary {
  let errors = 0
  let warnings = 0
  let info = 0
  let orthographyIssues = 0
  let unknownWords = 0
  for (const issue of issues) {
    if (issue.severity === 'error') errors++
    else if (issue.severity === 'warning') warnings++
    else info++
    if (issue.kind === 'unknown_word') unknownWords++
    else if (issue.kind !== 'ascii_punctuation' && issue.kind !== 'invisible_bidi') orthographyIssues++
  }
  return {
    total: issues.length,
    errors,
    warnings,
    info,
    orthographyIssues,
    unknownWords,
    thaanaWords: baseSummary?.thaanaWords ?? 0,
  }
}

export function createDhivehiStore(api: DhivehiApi = defaultApi, enabled = () => true) {
  let prefs = $state<DhivehiPrefs>(loadPrefs())
  let status = $state.raw<Status | null>(null)
  let progress = $state.raw<DhivehiProgressEvent | null>(null)
  let issues = $state.raw<Issue[]>([])
  let summary = $state.raw<CheckSummary | null>(null)
  let ignoredWords = $state.raw<Set<string>>(new Set())
  let revision = $state(0)
  let activeTab = $state<DhivehiPanelTab>('review')
  let searchQuery = $state('')
  let busy = $state(false)
  let error = $state('')

  // Explicit on-demand AI Language Review state (ZERO auto-runs).
  let reviewRunning = $state(false)
  let reviewRunId = $state('')
  let reviewFocus = $state<ReviewFocus>('all')
  let reviewError = $state('')
  let reviewResult = $state.raw<ReviewTextResult | null>(null)
  let reviewDocId = $state('')
  let activeDocId = $state('')
  let dismissedSuggestionIds = $state.raw<Set<string>>(new Set())

  const activeReviewSuggestions = $derived.by<ReviewSuggestion[]>(() => {
    if (!reviewResult?.suggestions?.length) return []
    if (activeDocId && reviewDocId && reviewDocId !== activeDocId) return []
    return reviewResult.suggestions.filter(item => !dismissedSuggestionIds.has(item.id))
  })

  // Explicit on-demand AI Lookup state (ZERO auto-runs).
  let lookupAIRunning = $state(false)
  let lookupAIRunId = $state('')
  let lookupAIResult = $state.raw<ExplainWordResult | null>(null)
  let lookupAIError = $state('')

  const lookupCache = new Map<string, LookupResult>()
  const MAX_CACHE = 200
  let activeProjectId = ''

  function bumpRevision() {
    lookupCache.clear()
    revision += 1
  }

  function filterIgnored(rawIssues: Issue[] | null | undefined): Issue[] {
    if (!rawIssues?.length) return []
    if (!ignoredWords.size) return rawIssues
    return rawIssues.filter(issue => !(issue.word && ignoredWords.has(issue.word)))
  }

  const unsubProgress = api.onDhivehiProgress(event => {
    if (!enabled()) return
    progress = event
    if (event.stage === 'completed') {
      error = ''
      bumpRevision()
      void refreshStatus(activeProjectId)
    } else if (event.stage === 'failed') {
      error = event.error || 'Download failed.'
    }
  })

  function setPref<K extends keyof DhivehiPrefs>(key: K, value: DhivehiPrefs[K]): void {
    prefs = { ...prefs, [key]: value }
    savePrefs(prefs)
    bumpRevision()
  }

  function updatePrefs(patch: Partial<DhivehiPrefs>): void {
    prefs = { ...prefs, ...patch }
    savePrefs(prefs)
    bumpRevision()
  }

  async function refreshStatus(projectId = activeProjectId): Promise<Status | null> {
    activeProjectId = projectId
    try {
      const next = await api.getStatus(projectId)
      status = next
      return next
    } catch {
      return status
    }
  }

  function checkOptions(optsOverride?: Partial<CheckOptions>): CheckOptions {
    return {
      checkOrthography: optsOverride?.checkOrthography ?? prefs.lintOrthography,
      checkUnknownWords: optsOverride?.checkUnknownWords ?? prefs.highlightUnknownWords,
      checkPunctuation: optsOverride?.checkPunctuation ?? prefs.checkPunctuation,
      maxIssues: optsOverride?.maxIssues,
    }
  }

  /** Checks arbitrary text (e.g., InlineSlip proposed output) without mutating document issues. */
  async function checkText(
    text: string,
    projectId = activeProjectId,
    optsOverride?: Partial<CheckOptions>,
  ): Promise<CheckResult> {
    if (!enabled() || !containsThaana(text)) {
      return { issues: [], summary: emptySummary(), dictionaryReady: Boolean(status?.radheef?.installed) }
    }
    const opts = checkOptions(optsOverride)
    if (!opts.checkOrthography && !opts.checkUnknownWords && !opts.checkPunctuation) {
      return { issues: [], summary: emptySummary(), dictionaryReady: Boolean(status?.radheef?.installed) }
    }
    try {
      const result = await api.checkText(text, projectId, opts)
      const filtered = filterIgnored(result.issues)
      return {
        ...result,
        issues: filtered,
        summary: summarizeIssues(filtered, result.summary),
      }
    } catch {
      return { issues: [], summary: emptySummary(), dictionaryReady: Boolean(status?.radheef?.installed) }
    }
  }

  /** Checks the active document and updates `issues` and `summary`. */
  async function checkDocument(
    text: string,
    projectId = activeProjectId,
    optsOverride?: Partial<CheckOptions>,
  ): Promise<CheckResult> {
    activeProjectId = projectId
    const result = await checkText(text, projectId, optsOverride)
    if (!enabled()) return result
    issues = result.issues ?? []
    summary = result.summary
    return result
  }

  function clearDocumentIssues(): void {
    issues = []
    summary = null
  }

  /** Keeps review state aligned with the currently open document; clears stale findings on switch. */
  function setActiveDocument(docId: string): void {
    if (activeDocId === docId) return
    activeDocId = docId
    clearDocumentIssues()
    if (reviewDocId && reviewDocId !== docId) {
      if (reviewRunning && reviewRunId) {
        const prev = reviewRunId
        reviewRunning = false
        reviewRunId = ''
        void api.cancelAIRun(prev).catch(() => {})
      }
      reviewResult = null
      reviewError = ''
      reviewDocId = ''
      dismissedSuggestionIds = new Set()
    }
  }

  async function lookupWord(word: string, projectId = activeProjectId): Promise<LookupResult | null> {
    const trimmed = word.trim()
    if (!trimmed || !containsThaana(trimmed)) return null
    const cacheKey = `${projectId}\0${trimmed}`
    const cached = lookupCache.get(cacheKey)
    if (cached) return cached
    try {
      const res = await api.lookupWord(trimmed, projectId)
      if (lookupCache.size >= MAX_CACHE) {
        const firstKey = lookupCache.keys().next().value
        if (firstKey !== undefined) lookupCache.delete(firstKey)
      }
      lookupCache.set(cacheKey, res)
      return res
    } catch {
      return null
    }
  }

  async function search(query: string, projectId = activeProjectId, limit = 25): Promise<Entry[]> {
    const trimmed = query.trim()
    if (!trimmed) return []
    try {
      return await api.searchDictionary(trimmed, projectId, limit)
    } catch {
      return []
    }
  }

  async function listCustomWords(scope: 'personal' | 'vault', projectId = activeProjectId): Promise<CustomWord[]> {
    try {
      return await api.listCustomWords(scope, projectId)
    } catch {
      return []
    }
  }

  async function addCustomWord(
    scope: 'personal' | 'vault',
    projectId: string,
    word: string,
    def = '',
    note = '',
  ): Promise<CustomWord | null> {
    const trimmed = word.trim()
    if (!trimmed) return null
    error = ''
    try {
      const created = await api.addCustomWord(scope, projectId, trimmed, def, note)
      bumpRevision()
      void refreshStatus(projectId)
      return created
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
      return null
    }
  }

  async function removeCustomWord(scope: 'personal' | 'vault', projectId: string, word: string): Promise<boolean> {
    error = ''
    try {
      await api.removeCustomWord(scope, projectId, word)
      bumpRevision()
      void refreshStatus(projectId)
      return true
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
      return false
    }
  }

  function ignoreWord(word: string): void {
    const trimmed = word.trim()
    if (!trimmed) return
    const next = new Set(ignoredWords)
    next.add(trimmed)
    ignoredWords = next
    issues = filterIgnored(issues)
    if (summary) summary = summarizeIssues(issues, summary)
    revision += 1
  }

  async function downloadRadheef(): Promise<Status | null> {
    busy = true
    error = ''
    try {
      const next = await api.downloadRadheef()
      status = next
      bumpRevision()
      return next
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
      return null
    } finally {
      busy = false
    }
  }

  async function downloadWiktionary(): Promise<Status | null> {
    busy = true
    error = ''
    try {
      const next = await api.downloadWiktionary()
      status = next
      bumpRevision()
      return next
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
      return null
    } finally {
      busy = false
    }
  }

  async function deleteDataset(id: string): Promise<Status | null> {
    busy = true
    error = ''
    try {
      const next = await api.deleteDataset(id)
      status = next
      progress = null
      bumpRevision()
      return next
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
      return null
    } finally {
      busy = false
    }
  }

  async function pickAndImportPack(): Promise<Status | null> {
    busy = true
    error = ''
    try {
      const next = await api.pickAndImportPack()
      status = next
      bumpRevision()
      return next
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
      return null
    } finally {
      busy = false
    }
  }

  /** Pure local cache check for a previously requested AI word explanation (zero AI call). */
  async function getCachedWord(word: string, sentence = '', model = ''): Promise<ExplainWordResult | null> {
    const trimmed = word.trim()
    if (!trimmed || !containsThaana(trimmed)) return null
    try {
      return await api.getCachedWordAI(trimmed, sentence, model)
    } catch {
      return null
    }
  }

  /** Explicit on-demand AI word explanation (called only on user click). */
  async function explainWord(req: ExplainWordRequest): Promise<ExplainWordResult> {
    return api.explainWordAI(req)
  }

  /** Explicit on-demand AI Language Review of the active document (called only on user click). */
  async function runReview(
    text: string,
    docId: string,
    projectId = activeProjectId,
    target?: Partial<ActiveAITarget>,
    register?: string,
  ): Promise<ReviewTextResult | null> {
    if (!text.trim() || !containsThaana(text)) {
      reviewError = 'Open a document with Dhivehi text to run an AI review.'
      return null
    }
    if (reviewRunning && reviewRunId) {
      const previous = reviewRunId
      void api.cancelAIRun(previous).catch(() => {})
    }
    const runId = nextRunId()
    const resolved = target ?? resolveActiveAITarget()
    activeDocId = docId
    reviewDocId = docId
    reviewRunning = true
    reviewRunId = runId
    reviewError = ''

    const req: ReviewTextRequest = {
      text,
      projectId,
      register,
      focus: reviewFocus,
      harness: resolved.harness || undefined,
      model: resolved.model || undefined,
      effort: resolved.effort || undefined,
      runId,
    }
    try {
      const res = await api.reviewTextAI(req)
      if (reviewRunId !== runId) return null
      reviewResult = res
      dismissedSuggestionIds = new Set()
      reviewRunning = false
      reviewRunId = ''
      return res
    } catch (err) {
      if (reviewRunId !== runId) return null
      reviewError = err instanceof Error ? err.message : String(err)
      reviewRunning = false
      reviewRunId = ''
      return null
    }
  }

  async function cancelReview(): Promise<void> {
    const id = reviewRunId
    reviewRunning = false
    reviewRunId = ''
    if (id) {
      try {
        await api.cancelAIRun(id)
      } catch {
        // Ignore cancellation errors.
      }
    }
  }

  function dismissSuggestion(id: string): void {
    if (!id || dismissedSuggestionIds.has(id)) return
    const next = new Set(dismissedSuggestionIds)
    next.add(id)
    dismissedSuggestionIds = next
  }

  function clearReview(): void {
    if (reviewRunning && reviewRunId) {
      const id = reviewRunId
      reviewRunning = false
      reviewRunId = ''
      void api.cancelAIRun(id).catch(() => {})
    }
    reviewResult = null
    reviewError = ''
    reviewDocId = ''
    dismissedSuggestionIds = new Set()
  }

  /** Explicit on-demand AI Lookup from the Lookup tab (called only on user click). */
  async function askLookupAI(
    word: string,
    projectId = activeProjectId,
    target?: Partial<ActiveAITarget>,
  ): Promise<ExplainWordResult | null> {
    const trimmed = word.trim()
    if (!trimmed) return null
    if (lookupAIRunning && lookupAIRunId) {
      const previous = lookupAIRunId
      void api.cancelAIRun(previous).catch(() => {})
    }
    const runId = nextRunId()
    const resolved = target ?? resolveActiveAITarget()
    lookupAIRunning = true
    lookupAIRunId = runId
    lookupAIError = ''
    lookupAIResult = null

    try {
      const res = await api.explainWordAI({
        word: trimmed,
        projectId,
        harness: resolved.harness || undefined,
        model: resolved.model || undefined,
        effort: resolved.effort || undefined,
        runId,
      })
      if (lookupAIRunId !== runId) return null
      lookupAIResult = res
      lookupAIRunning = false
      lookupAIRunId = ''
      return res
    } catch (err) {
      if (lookupAIRunId !== runId) return null
      lookupAIError = err instanceof Error ? err.message : String(err)
      lookupAIRunning = false
      lookupAIRunId = ''
      return null
    }
  }

  async function cancelLookupAI(): Promise<void> {
    const id = lookupAIRunId
    lookupAIRunning = false
    lookupAIRunId = ''
    if (id) {
      try {
        await api.cancelAIRun(id)
      } catch {
        // Ignore cancellation errors.
      }
    }
  }

  function clearLookupAI(): void {
    if (lookupAIRunning && lookupAIRunId) {
      const id = lookupAIRunId
      lookupAIRunning = false
      lookupAIRunId = ''
      void api.cancelAIRun(id).catch(() => {})
    }
    lookupAIResult = null
    lookupAIError = ''
  }

  async function cancelAIRun(runId = ''): Promise<void> {
    try {
      await api.cancelAIRun(runId)
    } catch {
      // Ignore cancellation errors.
    }
  }

  function openLookup(word: string): void {
    searchQuery = word.trim()
    lookupAIResult = null
    lookupAIError = ''
    activeTab = 'lookup'
  }

  function openTab(tab: DhivehiPanelTab): void {
    activeTab = tab
  }

  return {
    get prefs() { return prefs },
    get status() { return status },
    get progress() { return progress },
    get issues() { return issues },
    get summary() { return summary },
    get ignoredWords() { return ignoredWords },
    get revision() { return revision },
    get activeTab() { return activeTab },
    set activeTab(value: DhivehiPanelTab) { activeTab = value },
    get searchQuery() { return searchQuery },
    set searchQuery(value: string) { searchQuery = value },
    get busy() { return busy },
    get error() { return error },
    get dictionaryReady() { return Boolean(status?.radheef?.installed) },
    // AI Review state
    get reviewRunning() { return reviewRunning },
    get reviewRunId() { return reviewRunId },
    get reviewFocus() { return reviewFocus },
    set reviewFocus(value: ReviewFocus) { reviewFocus = value },
    get reviewError() { return reviewError },
    get reviewResult() { return reviewResult },
    get reviewDocId() { return reviewDocId },
    get dismissedSuggestionIds() { return dismissedSuggestionIds },
    get activeReviewSuggestions() { return activeReviewSuggestions },
    // AI Lookup state
    get lookupAIRunning() { return lookupAIRunning },
    get lookupAIRunId() { return lookupAIRunId },
    get lookupAIResult() { return lookupAIResult },
    get lookupAIError() { return lookupAIError },
    containsThaana,
    extractSentenceAt,
    resolveActiveAITarget,
    setPref,
    updatePrefs,
    refreshStatus,
    checkText,
    checkDocument,
    clearDocumentIssues,
    setActiveDocument,
    lookupWord,
    search,
    listCustomWords,
    addCustomWord,
    removeCustomWord,
    ignoreWord,
    downloadRadheef,
    downloadWiktionary,
    deleteDataset,
    pickAndImportPack,
    getCachedWord,
    explainWord,
    runReview,
    cancelReview,
    dismissSuggestion,
    clearReview,
    askLookupAI,
    cancelLookupAI,
    clearLookupAI,
    cancelAIRun,
    openLookup,
    openTab,
    destroy: unsubProgress,
  }
}

export const dhivehi = createDhivehiStore(defaultApi, () => dhivehiFeature.enabled)
