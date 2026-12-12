import * as defaultApi from '../api/dhivehi'
import type {
  CheckOptions,
  CheckResult,
  CheckSummary,
  CustomWord,
  DhivehiProgressEvent,
  Entry,
  Issue,
  LookupResult,
  Status,
} from '../api/dhivehi'

export const DHIVEHI_PREFS_KEY = 'edzet.dhivehi.prefs.v1'

export interface DhivehiPrefs {
  lintOrthography: boolean
  highlightUnknownWords: boolean
  checkPunctuation: boolean
  hoverLookup: boolean
  checkAIOutput: boolean
}

export const defaultDhivehiPrefs: DhivehiPrefs = {
  lintOrthography: true,
  highlightUnknownWords: true,
  checkPunctuation: true,
  hoverLookup: true,
  checkAIOutput: true,
}

export type DhivehiPanelTab = 'lookup' | 'issues' | 'manage'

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
}

const THAANA_RE = /[\u0780-\u07B1]/

/** Fast check for whether text contains any Thaana code point (U+0780..U+07B1). */
export function containsThaana(text: string): boolean {
  return THAANA_RE.test(text)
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

export function createDhivehiStore(api: DhivehiApi = defaultApi) {
  let prefs = $state<DhivehiPrefs>(loadPrefs())
  let status = $state.raw<Status | null>(null)
  let progress = $state.raw<DhivehiProgressEvent | null>(null)
  let issues = $state.raw<Issue[]>([])
  let summary = $state.raw<CheckSummary | null>(null)
  let ignoredWords = $state.raw<Set<string>>(new Set())
  let revision = $state(0)
  let activeTab = $state<DhivehiPanelTab>('lookup')
  let searchQuery = $state('')
  let busy = $state(false)
  let error = $state('')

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
    if (!containsThaana(text)) {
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
    issues = result.issues ?? []
    summary = result.summary
    return result
  }

  function clearDocumentIssues(): void {
    issues = []
    summary = null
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
    const created = await api.addCustomWord(scope, projectId, trimmed, def, note)
    bumpRevision()
    void refreshStatus(projectId)
    return created
  }

  async function removeCustomWord(scope: 'personal' | 'vault', projectId: string, word: string): Promise<void> {
    await api.removeCustomWord(scope, projectId, word)
    bumpRevision()
    void refreshStatus(projectId)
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

  function openLookup(word: string): void {
    searchQuery = word.trim()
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
    containsThaana,
    setPref,
    updatePrefs,
    refreshStatus,
    checkText,
    checkDocument,
    clearDocumentIssues,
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
    openLookup,
    openTab,
    destroy: unsubProgress,
  }
}

export const dhivehi = createDhivehiStore()
