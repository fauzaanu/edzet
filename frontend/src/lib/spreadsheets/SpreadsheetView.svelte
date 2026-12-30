<script lang="ts">
  import { Button, Checkbox, IconButton, Input } from '../ui'
  import { ChartColumn, VectorSquare, X } from '@lucide/svelte'
  import { flushSync, onDestroy, onMount, tick, untrack } from 'svelte'
  import { sendToCanvas } from '../canvas/sendToCanvas.svelte'
  import Modal from '../components/Modal.svelte'
  import { errorCode, errorMessage } from '../api/errors'
  import { exportCustom } from '../api/exports'
  import { editor } from '../stores/editor.svelte'
  import { hooks } from '../plugins/core.svelte'
  import { editorBridge } from '../plugins/editorBridge'
  import { presence, type PresenceMode } from '../stores/presence.svelte'
  import { isFocusInChat } from '../ai/chatFocus'
  import { sheetIndex } from '../ai/itemFocus'
  import { sheetStatus } from '../stores/sheetStatus.svelte'
  import {
    evaluateWorkbookScripts,
    exportChart,
    exportSpreadsheet,
    getScriptRuntimeStatus,
    getWorkbook,
    getWorkbookScriptTrust,
    saveWorkbook,
    setWorkbookScriptTrust,
  } from './api'
  import type { ScriptCellDiagnostic } from '../../../bindings/edzet/internal/app/models'
  import type { ScriptRuntimeStatus } from '../../../bindings/edzet/internal/spreadsheets/models'
  import { lazy } from '../lazy.svelte'
  import SavedChartView from './SavedChartView.svelte'
  import ChartExport from './ChartExport.svelte'
  import { chartLayers } from './chartLayers'
  import { chartSource } from './chartSource'
  import { xyChart } from './chartXY'
  import { CHART_SCHEMA } from './chartRegistry'
  import { chartSheetIndex, chartType, liveChart, revealChart } from './chart'
  import { SheetController } from './controller.svelte'
  import FindBar from './FindBar.svelte'
  import FormulaAssist from './FormulaAssist.svelte'
  import { formatValue } from './format'
  import { detectWorkbookScripts, isFormula, numberText, type ScriptLanguage } from './formula'
  import { applyAutocomplete, getFormulaContext } from './formulaCatalog'
  import Grid from './Grid.svelte'
  import Sparkline from './Sparkline.svelte'
  import { cellRef, parseRange, rangeRef, splitSheetRef } from './refs'
  import Rules from './Rules.svelte'
  import ScriptRuntimesModal from './ScriptRuntimesModal.svelte'
  import ScriptTrustBanner from './ScriptTrustBanner.svelte'
  import SheetTabs from './SheetTabs.svelte'
  import Shortcuts from './Shortcuts.svelte'
  import Summary from './Summary.svelte'
  import Toolbar from './Toolbar.svelte'
  import { clampRange, rangeValues, sheetsOf, summarize, type Chart, type Workbook } from './workbook'

  let { documentId, title, version: listedVersion, locked, standalone = false, onstatuschange, onexported }: {
    documentId: string
    title: string
    version: number
    locked: boolean
    standalone?: boolean
    onstatuschange?: (status: { dirty: boolean; saving: boolean; error: string; conflict: boolean }) => void
    onexported: (file: { path: string; filename: string }) => void
  } = $props()

  const ctl = new SheetController(() => schedule())
  let version = $state(0)
  let loaded = $state(false)
  let loadError = $state('')
  let baseline = $state.raw<Workbook>()
  let dirty = $state(false)
  let saving = $state(false)
  let saveError = $state('')
  let conflict = $state(false)
  let timer: ReturnType<typeof setTimeout> | undefined
  let pending: Promise<boolean> | null = null
  let grid = $state<ReturnType<typeof Grid>>()
  let finding = $state(false)
  let printing = $state(false)
  let dialog = $state<'shortcuts' | 'validation' | 'conditional' | 'chart' | 'summary' | 'analysis' | 'dashboard' | null>(null)
  const chartDialog = lazy(() => import('./ChartDialog.svelte'))
  const analysisDialog = lazy(() => import('./AnalysisDialog.svelte'))
  const dashboardDialog = lazy(() => import('./DashboardDialog.svelte'))
  $effect(() => {
    if (dialog === 'chart') void chartDialog.load()
    else if (dialog === 'analysis') void analysisDialog.load()
    else if (dialog === 'dashboard') void dashboardDialog.load()
  })
  let showCharts = $state(true)
  let chartPanel = $state<HTMLElement>()
  let editingChart = $state.raw<Chart>()
  let focusedChartId = $state('')
  let focusedChartTimer: ReturnType<typeof setTimeout> | undefined
  const supportedChart = (chart: Chart) => (chart.schema ?? 0) >= 0 && (chart.schema ?? 0) <= CHART_SCHEMA
  const unsupportedCharts = $derived(ctl.sheets.some(sheet => sheet.charts?.some(chart => !supportedChart(chart))))
  let nameBox = $state('')
  let notice = $state('')
  let noticeTimer: ReturnType<typeof setTimeout> | undefined

  // Script formulas (=GO, =PYTHON, =PY, =R): local trust, managed runtime status, and reactive evaluation.
  const scriptInfo = $derived.by(() => {
    void ctl.dataRevision
    return detectWorkbookScripts(ctl.wb)
  })
  let scriptTrusted = $state<boolean | null>(null)
  let scriptTrustBusy = $state(false)
  let scriptEvaluating = $state(false)
  let scriptStatus = $state<ScriptRuntimeStatus | null>(null)
  let scriptError = $state('')
  let scriptDiagnostics = $state<ScriptCellDiagnostic[]>([])
  let showRuntimesModal = $state(false)
  let runtimesInitialFocus = $state<ScriptLanguage | undefined>(undefined)
  let scriptEvalTimer: ReturnType<typeof setTimeout> | undefined
  let scriptEvalSeq = 0
  let trustLoadSeq = 0
  let loadedScriptTrustFor = ''
  let lastScheduledScriptInputRev = -1

  const missingScriptRuntimes = $derived.by<('python' | 'r')[]>(() => {
    if (!scriptStatus || !scriptInfo.hasScripts) return []
    const byId = new Map((scriptStatus.runtimes ?? []).map(r => [r.id, r]))
    const missing: ('python' | 'r')[] = []
    for (const lang of scriptInfo.languages) {
      if (lang === 'python' || lang === 'r') {
        const rt = byId.get(lang)
        if (rt && (!rt.installed || !rt.ready)) missing.push(lang)
      }
    }
    return missing
  })

  function openRuntimes(focus?: ScriptLanguage) {
    runtimesInitialFocus = focus
    showRuntimesModal = true
  }

  function jumpToScriptCell(sheetName: string, ref: string) {
    const parsed = parseRange(ref)
    if (!parsed) return
    let targetIndex = ctl.sheetIndex
    if (sheetName) {
      const found = ctl.sheets.findIndex(s => s.name.toLowerCase() === sheetName.toLowerCase())
      if (found >= 0) targetIndex = found
    }
    ctl.showSheet(targetIndex, parsed)
    void tick().then(() => grid?.focus())
  }

  const activeSheetScriptErrors = $derived.by(() => {
    void ctl.dataRevision
    const sheetName = ctl.sheet?.name ?? ''
    if (!sheetName) return new Map<string, string>()
    const sheetLower = sheetName.toLowerCase()
    const errors = new Map<string, string>()
    const cache = ctl.wb.scriptCache
    if (cache) {
      for (const [key, res] of Object.entries(cache)) {
        if (!res?.error) continue
        const bang = key.indexOf('!')
        if (bang > 0) {
          const kSheet = key.slice(0, bang)
          const kCell = key.slice(bang + 1).toUpperCase()
          if (kSheet.toLowerCase() === sheetLower && kCell) {
            errors.set(kCell, res.error)
          }
        }
      }
    }
    for (const d of scriptDiagnostics) {
      if (!d.error || !d.cell) continue
      if (!d.sheet || d.sheet.toLowerCase() === sheetLower) {
        const prefix = d.lang ? `${d.lang.toUpperCase()} error: ` : ''
        errors.set(d.cell.toUpperCase(), `${prefix}${d.error}`)
      }
    }
    return errors
  })

  async function loadScriptContext(docId: string) {
    const seq = ++trustLoadSeq
    loadedScriptTrustFor = docId
    try {
      const [trust, status] = await Promise.all([
        getWorkbookScriptTrust(docId),
        getScriptRuntimeStatus(),
      ])
      if (seq !== trustLoadSeq || docId !== documentId) return
      scriptTrusted = !!trust.trusted
      scriptStatus = status
      if (trust.trusted) {
        lastScheduledScriptInputRev = ctl.scriptInputRevision
        void runWorkbookScripts()
      }
    } catch (cause) {
      if (seq !== trustLoadSeq || docId !== documentId) return
      scriptTrusted = false
      scriptError = errorMessage(cause)
    }
  }

  async function runWorkbookScripts() {
    if (!loaded || !scriptInfo.hasScripts || scriptTrusted !== true || conflict) return
    const docId = documentId
    const seq = ++scriptEvalSeq
    scriptEvaluating = true
    scriptError = ''
    try {
      const snapshot = structuredClone(ctl.wb)
      const res = await evaluateWorkbookScripts(docId, snapshot)
      if (seq !== scriptEvalSeq || docId !== documentId) return
      scriptTrusted = !!res.trusted
      scriptDiagnostics = (res.diagnostics ?? []).filter(d => !!d.error)
      if (res.trusted && res.scriptCache) {
        ctl.applyScriptCache(res.scriptCache)
      }
    } catch (cause) {
      if (seq !== scriptEvalSeq || docId !== documentId) return
      scriptError = errorMessage(cause)
    } finally {
      if (seq === scriptEvalSeq) scriptEvaluating = false
    }
  }

  async function enableWorkbookScripts() {
    if (scriptTrustBusy) return
    const docId = documentId
    scriptTrustBusy = true
    scriptError = ''
    try {
      const res = await setWorkbookScriptTrust(docId, true)
      if (docId !== documentId) return
      scriptTrusted = !!res.trusted
      if (res.trusted) {
        lastScheduledScriptInputRev = ctl.scriptInputRevision
        await runWorkbookScripts()
      }
    } catch (cause) {
      if (docId === documentId) scriptError = errorMessage(cause)
    } finally {
      scriptTrustBusy = false
    }
  }

  async function disableWorkbookScripts() {
    if (scriptTrustBusy) return
    const docId = documentId
    clearTimeout(scriptEvalTimer)
    scriptEvalSeq++
    scriptEvaluating = false
    scriptTrustBusy = true
    scriptError = ''
    try {
      const res = await setWorkbookScriptTrust(docId, false)
      if (docId !== documentId) return
      scriptTrusted = !!res.trusted
      scriptDiagnostics = []
    } catch (cause) {
      if (docId === documentId) scriptError = errorMessage(cause)
    } finally {
      scriptTrustBusy = false
    }
  }

  export function handleRuntimeStatusChange(next: ScriptRuntimeStatus) {
    const prevMissing = new Set(missingScriptRuntimes)
    scriptStatus = next
    if (scriptTrusted === true && scriptInfo.hasScripts && prevMissing.size > 0) {
      const nowReady = (next.runtimes ?? []).some(rt => prevMissing.has(rt.id as 'python' | 'r') && rt.installed && rt.ready)
      if (nowReady) void runWorkbookScripts()
    }
  }

  $effect(() => {
    const docId = documentId
    const isLoaded = loaded
    const hasScripts = scriptInfo.hasScripts
    if (!isLoaded || !hasScripts) return
    if (loadedScriptTrustFor === docId && scriptTrusted !== null) return
    untrack(() => { void loadScriptContext(docId) })
  })

  $effect(() => {
    const inputRev = ctl.scriptInputRevision
    const trusted = scriptTrusted
    const hasScripts = scriptInfo.hasScripts
    const isLoaded = loaded
    const isConflict = conflict
    const busyAI = aiRuns.length > 0
    if (!isLoaded || !hasScripts || trusted !== true || isConflict || busyAI) return
    if (inputRev === lastScheduledScriptInputRev) return
    lastScheduledScriptInputRev = inputRev
    clearTimeout(scriptEvalTimer)
    scriptEvalTimer = setTimeout(() => {
      void runWorkbookScripts()
    }, 250)
    return () => clearTimeout(scriptEvalTimer)
  })

  $effect(() => { ctl.locked = locked || unsupportedCharts || !loaded || conflict || aiRuns.length > 0 })

  // AI presence: the grid and the touched sheet tab glow, and the view follows
  // the sheet (and range) an AI run last wrote while the run is live.
  const aiRuns = $derived(presence.locking(documentId))
  const aiGlow = $derived(presence.glow(documentId))
  const aiItems = $derived(presence.items(documentId))
  const tabGlow = $derived.by(() => {
    const names = ctl.sheets.map(sheet => sheet.name)
    const map = new Map<number, PresenceMode>()
    for (const { mode, item } of aiItems) {
      const index = sheetIndex(item, names) ?? (item.range ? ctl.sheetIndex : null)
      if (index !== null && map.get(index) !== 'write') map.set(index, mode)
    }
    return map
  })
  const gridGlow = $derived(tabGlow.get(ctl.sheetIndex) ?? (aiItems.length ? null : aiGlow.page))
  const aiFocus = $derived(presence.focus(documentId))
  let followedRange = ''
  let followedChartKey = ''
  $effect(() => {
    const focus = aiFocus
    if (!presence.followEnabled && !focus?.manual) return
    if (!focus || !loaded) return
    const names = ctl.sheets.map(sheet => sheet.name)
    let index = sheetIndex(focus.item, names)
    untrack(() => {
      if (focus.item.chartId && ctl.editing) return
      const wantChartId = focus.item.chartId?.trim() || ''
      if (wantChartId && index === null) {
        const foundSheet = ctl.sheets.findIndex(s => s?.charts?.some(c => c.id === wantChartId))
        if (foundSheet >= 0) index = foundSheet
      }
      const owner = ctl.sheets[index ?? ctl.sheetIndex]
      const matchedChart = wantChartId ? owner?.charts?.find(c => c.id === wantChartId) : undefined
      const source = matchedChart?.sourceSheet
      const external = source && source.toLowerCase() !== owner.name.toLowerCase()
      let range = !external && focus.item.range && followedRange !== focus.key ? parseRange(focus.item.range) ?? undefined : undefined
      if (matchedChart && followedChartKey !== focus.key) {
        followedChartKey = focus.key
        if (!range && !external) {
          const parsed = parseRange(matchedChart.range.split(',', 1)[0].trim())
          if (parsed) range = parsed
        }
        focusedChartId = matchedChart.id
        clearTimeout(focusedChartTimer)
        focusedChartTimer = setTimeout(() => { focusedChartId = '' }, 2600)
      }
      if (range) followedRange = focus.key
      if (index !== null || range) ctl.showSheet(index ?? ctl.sheetIndex, range)
      const chartId = focus.item.chartId
      if (chartId && (!focus.item.sheet || index !== null)) {
        showCharts = true
        void tick().then(() => {
          if (aiFocus?.key !== focus.key) return
          revealChart(chartPanel, chartId)
        })
      }
    })
  })

  function sendSelectionToCanvas() {
    const sheetName = ctl.sheet?.name || ''
    const selRange = rangeRef(ctl.range)
    sendToCanvas.open([{
      cardKind: 'spreadsheet',
      docId: documentId,
      title: title || sheetName || 'Spreadsheet',
      target: {
        mode: 'range',
        sheetName: sheetName || undefined,
        rangeRef: selRange || undefined,
      },
    }])
  }

  function sendChartToCanvas(chart: { id: string; range: string; title?: string }) {
    const sheetName = ctl.sheet?.name || ''
    sendToCanvas.open([{
      cardKind: 'spreadsheet',
      docId: documentId,
      title: chart.title || title || 'Chart',
      target: {
        mode: 'chart',
        sheetName: sheetName || undefined,
        chartId: chart.id,
        rangeRef: chart.range || undefined,
      },
    }])
  }

  let destroyed = false
  let loadSeq = 0

  async function load() {
    const seq = ++loadSeq
    try {
      const doc = await getWorkbook(documentId)
      if (destroyed || seq !== loadSeq) return
      if (!doc.workbook) throw new Error('The spreadsheet has no workbook')
      baseline = doc.workbook
      ctl.load(doc.workbook)
      version = doc.version
      editor.syncExternalVersion(documentId, doc.version)
      loaded = true
      loadError = ''
      await tick()
      if (!destroyed && seq === loadSeq && !isFocusInChat()) grid?.focus()
    } catch (cause) {
      if (destroyed || seq !== loadSeq) return
      loadError = errorMessage(cause)
    }
  }

  function schedule() {
    dirty = true
    saveError = ''
    clearTimeout(timer)
    if (!conflict) timer = setTimeout(() => void save(), 600)
  }

  /** Saves pending edits; the editor calls this before chat runs, exports and switching documents. */
  function save(): Promise<boolean> {
    clearTimeout(timer)
    if (ctl.editing) ctl.commitEdit()
    if (pending) return pending.then(ok => (ok ? (dirty ? save() : !conflict) : false))
    if (conflict) return Promise.resolve(false)
    if (!dirty || !loaded) return Promise.resolve(true)
    pending = (async () => {
      saving = true
      try {
        while (dirty) {
          dirty = false
          const snapshot = structuredClone(ctl.wb)
          const saved = await saveWorkbook(documentId, version, snapshot)
          baseline = snapshot
          version = saved.version
          editor.syncExternalVersion(documentId, saved.version)
        }
        saveError = ''
        return true
      } catch (cause) {
        dirty = true
        if (errorCode(cause) === 'conflict') conflict = true
        else saveError = errorMessage(cause)
        return false
      } finally {
        saving = false
        pending = null
      }
    })()
    return pending
  }

  // Another writer (an AI tool, another window) saved a newer version.
  $effect(() => {
    const listed = listedVersion
    if (!loaded || saving || listed <= version) return
    untrack(() => {
      if (dirty || ctl.editing) conflict = true
      else void reload()
    })
  })

  async function reload() {
    const seq = ++loadSeq
    try {
      const doc = await getWorkbook(documentId)
      if (destroyed || seq !== loadSeq || !doc.workbook) return
      if (loaded && doc.version < version) return
      baseline = doc.workbook
      ctl.replace(doc.workbook)
      version = doc.version
      editor.syncExternalVersion(documentId, doc.version)
      dirty = false
      conflict = false
      saveError = ''
    } catch (cause) {
      if (destroyed || seq !== loadSeq) return
      saveError = errorMessage(cause)
    }
  }

  /** Keeps this window's workbook: saves it over the newer version. */
  async function keepMine() {
    try {
      const doc = await getWorkbook(documentId)
      version = doc.version
      conflict = false
      dirty = true
      await save()
    } catch (cause) {
      saveError = errorMessage(cause)
    }
  }

  // The document shell mounts before its workbook is read. A remote open
  // should only be acknowledged once the grid itself has loaded.
  let initialLoad: Promise<void>
  export async function ready() {
    await initialLoad
    return loaded && !loadError && !conflict
  }

  onMount(() => {
    initialLoad = load()
    const detach = standalone ? () => {} : editor.attach(save)
    const onBeforePrint = () => {
      if (!printing) flushSync(() => { printing = true })
    }
    const onAfterPrint = () => {
      if (printing) printing = false
    }
    window.addEventListener('beforeprint', onBeforePrint)
    window.addEventListener('afterprint', onAfterPrint)
    return () => {
      destroyed = true
      clearTimeout(timer)
      window.removeEventListener('beforeprint', onBeforePrint)
      window.removeEventListener('afterprint', onAfterPrint)
      detach()
      void save()
    }
  })
  onDestroy(() => {
    destroyed = true
    clearTimeout(timer)
    clearTimeout(noticeTimer)
    clearTimeout(focusedChartTimer)
    clearTimeout(scriptEvalTimer)
  })

  // Plugins read and change the open workbook through this bridge
  // (api.sheets). It honours the controller's lock, so an AI run keeps the workbook.
  onMount(() => standalone ? () => {} : editorBridge.attachSheets(ctl.bridge(() => documentId)))

  // sheet:change and selection:change, for plugins that follow the grid.
  let announcedSheet = -1
  let selectionTimer: ReturnType<typeof setTimeout> | undefined
  $effect(() => {
    const index = ctl.sheetIndex
    const name = ctl.sheet?.name
    if (!loaded || name === undefined) return
    untrack(() => {
      if (index !== announcedSheet && hooks.hasAction('sheet:change')) {
        void hooks.doAction('sheet:change', { documentId, index, name })
      }
      announcedSheet = index
    })
  })
  $effect(() => {
    const range = rangeRef(ctl.range)
    const active = cellRef(ctl.selection.active)
    const sheet = ctl.sheetIndex
    if (!loaded) return
    // Coalesced, so a drag across cells fires once it settles.
    clearTimeout(selectionTimer)
    selectionTimer = setTimeout(() => {
      if (hooks.hasAction('selection:change')) {
        void hooks.doAction('selection:change', { documentId, mode: 'spreadsheets', selection: null, sheet, range, active })
      }
    }, 120)
    return () => clearTimeout(selectionTimer)
  })

  function report(message: string) {
    clearTimeout(noticeTimer)
    notice = message
    if (message) noticeTimer = setTimeout(() => { notice = '' }, 6000)
  }

  $effect(() => {
    if (ctl.notice) {
      const message = ctl.notice
      untrack(() => report(message))
      ctl.notice = ''
    }
  })

  async function runExport(format: 'csv' | 'tsv' | 'xlsx') {
    if (!await save()) {
      report(saveError || 'Save the spreadsheet before exporting')
      return
    }
    try {
      const file = await exportSpreadsheet(documentId, format, ctl.sheet.name)
      const result = await exportCustom(file.filename, file.dataBase64)
      if (!result.cancelled && result.path) onexported({ path: result.path, filename: result.filename })
    } catch (cause) {
      report(errorMessage(cause))
    }
  }

  async function print() {
    if (ctl.editing) ctl.commitEdit()
    printing = true
    await tick()
    try {
      window.print()
    } finally {
      printing = false
    }
  }

  // ------------------------------------------------------------ formula bar

  const active = $derived(ctl.selection.active)
  const selectionLabel = $derived(ctl.sheet ? rangeRef(clampRange(ctl.sheet, ctl.range, 0, ctl.used)) : '')
  $effect(() => { nameBox = selectionLabel })
  const barValue = $derived(ctl.editing ? ctl.editing.value : ctl.raw(active))
  let formulaInput = $state<HTMLInputElement>()
  let formulaFocused = $state(false)
  let formulaCursor = $state(0)
  let assistDismissed = $state(false)
  let activeMatchIndex = $state(0)

  const formulaContext = $derived.by(() => {
    if (!formulaFocused || ctl.locked || assistDismissed || !barValue.startsWith('=')) {
      return { autocomplete: null, signature: null }
    }
    return getFormulaContext(barValue, formulaCursor)
  })

  let lastAssistPrefix = ''
  $effect(() => {
    const matches = formulaContext.autocomplete?.matches ?? []
    const prefix = formulaContext.autocomplete?.prefix ?? ''
    if (prefix !== lastAssistPrefix) {
      lastAssistPrefix = prefix
      activeMatchIndex = 0
    } else if (matches.length > 0 && activeMatchIndex >= matches.length) {
      activeMatchIndex = 0
    }
  })

  function syncFormulaCursor(el: HTMLInputElement | null | undefined) {
    if (!el) return
    formulaCursor = el.selectionStart ?? el.value.length
  }

  function barFocus(event: FocusEvent & { currentTarget: HTMLInputElement }) {
    formulaFocused = true
    assistDismissed = false
    syncFormulaCursor(event.currentTarget)
  }

  function barBlur() {
    formulaFocused = false
  }

  function barInput(event: Event & { currentTarget: HTMLInputElement }) {
    const el = event.currentTarget
    if (!ctl.editing) ctl.startEdit(el.value, 'edit')
    else ctl.editing.value = el.value
    assistDismissed = false
    syncFormulaCursor(el)
  }

  function acceptAutocomplete(fnName: string) {
    if (ctl.locked) return
    const result = applyAutocomplete(barValue, formulaCursor, fnName)
    if (!ctl.editing) ctl.startEdit(result.value, 'edit')
    else ctl.editing.value = result.value
    formulaCursor = result.cursor
    assistDismissed = false
    activeMatchIndex = 0
    void tick().then(() => {
      if (!formulaInput) return
      formulaInput.focus()
      formulaInput.setSelectionRange(result.cursor, result.cursor)
    })
  }

  function barKey(event: KeyboardEvent) {
    if (event.isComposing) return
    const auto = formulaContext.autocomplete
    const hasAuto = !!auto && auto.matches.length > 0
    const hasAssist = hasAuto || !!formulaContext.signature

    if (hasAuto) {
      if (event.key === 'ArrowDown') {
        event.preventDefault()
        activeMatchIndex = (activeMatchIndex + 1) % auto.matches.length
        return
      }
      if (event.key === 'ArrowUp') {
        event.preventDefault()
        activeMatchIndex = (activeMatchIndex - 1 + auto.matches.length) % auto.matches.length
        return
      }
      if (event.key === 'Tab' || (event.key === 'Enter' && !event.metaKey && !event.ctrlKey)) {
        event.preventDefault()
        const picked = auto.matches[activeMatchIndex] ?? auto.matches[0]
        if (picked) acceptAutocomplete(picked.name)
        return
      }
    }

    if (event.key === 'Escape') {
      event.preventDefault()
      if (hasAssist) {
        assistDismissed = true
        return
      }
      ctl.cancelEdit()
      grid?.focus()
    } else if (event.key === 'Enter' || event.key === 'Tab') {
      event.preventDefault()
      if (ctl.commitEdit(event.key === 'Enter' && (event.metaKey || event.ctrlKey))) grid?.focus()
    }
  }

  function jump(event: SubmitEvent) {
    event.preventDefault()
    const split = splitSheetRef(nameBox)
    if (!split) return
    if (split.sheet) {
      const index = ctl.sheets.findIndex(s => s.name.toLowerCase() === split.sheet.toLowerCase())
      if (index < 0) {
        report('No sheet named ' + split.sheet)
        return
      }
      ctl.selectSheet(index)
    }
    const range = parseRange(split.rest)
    if (!range) {
      report('Enter a cell or range such as B4 or A1:C10')
      return
    }
    ctl.selection = { anchor: range.start, active: range.end }
    grid?.focus()
  }

  // ------------------------------------------------------------- status bar

  const stats = $derived.by(() => {
    void ctl.dataRevision
    if (!ctl.sheet) return null
    const r = ctl.range
    if (r.start.row === r.end.row && r.start.col === r.end.col) return null
    return summarize(rangeValues(ctl.sheet, ctl.sheetIndex, clampRange(ctl.sheet, r, 0, ctl.used), ctl.evaluator))
  })
  const statText = (n: number) => numberText(Math.round(n * 1e9) / 1e9)

  // ----------------------------------------------------------------- charts

  const charts = $derived.by(() => {
    void ctl.revision
    return (ctl.sheet?.charts ?? []).map(chart => {
      const { range } = chartSource(chart.range, xyChart(chart.type), chart.orientation === 'rows')
      const type = chartType(chart.type)
      const data = range && type && supportedChart(chart) ? liveChart(ctl, range, chart.headers, type, chart.legacy, chart) : null
      return { chart, type, data, plot: data && type ? chartLayers(data, type, chart.series, chart.stacking, chart.theme, chart.points, chart.scale) : null }
    })
  })

  function showSource(chart: Chart, ref: string) {
    const index = chartSheetIndex(ctl, chart.sourceSheet)
    const range = parseRange(ref)
    if (index === null || !range || ctl.editing || ctl.locked) return
    ctl.showSheet(index, range)
    void tick().then(() => grid?.focus())
  }

  async function saveChartFile(chart: Chart, format: 'svg' | 'png' | 'pdf') {
    const sheet = ctl.sheet.name
    if (!await save()) {
      report(saveError || 'Save the spreadsheet before exporting')
      return
    }
    try {
      const file = await exportChart(documentId, sheet, chart.id, format)
      const result = await exportCustom(file.filename, file.dataBase64)
      if (!result.cancelled && result.path) onexported({ path: result.path, filename: result.filename })
    } catch (cause) {
      report(errorMessage(cause))
    }
  }

  function removeChart(id: string) {
    ctl.changeMeta('charts', current => (current ?? []).filter(chart => chart.id !== id))
  }

  // ------------------------------------------------------------------ print

  const printRows = $derived.by(() => {
    if (!printing) return { head: [] as number[], body: [] as number[], cols: [] as number[] }
    void ctl.revision
    const sheet = ctl.sheet
    if (!sheet) return { head: [] as number[], body: [] as number[], cols: [] as number[] }
    const used = ctl.used
    const cols = Array.from({ length: Math.min(used.cols, 200) }, (_, i) => i)
    const all = Array.from({ length: Math.min(used.rows, 20000) }, (_, i) => i).filter(row => !ctl.hiddenRows.has(row))
    const repeat = Math.min(sheet.print?.repeatRows ?? 0, all.length)
    return { head: all.slice(0, repeat), body: all.slice(repeat), cols }
  })

  function setRepeatRows(count: number) {
    ctl.changeMeta('print', current => ({ ...current, repeatRows: count }))
  }

  function setFitWidth(fit: boolean) {
    ctl.changeMeta('print', current => ({ ...current, fitWidth: fit }))
  }

  // The file name and save state show in the top bar, as for documents and presentations.
  $effect(() => {
    onstatuschange?.({ dirty, saving, error: saveError, conflict })
    if (standalone) return
    sheetStatus.report(documentId, { dirty, saving, error: saveError, conflict }, () => void save())
  })
  onDestroy(() => {
    if (!standalone) sheetStatus.clear(documentId)
  })
  const dialogTitles = {
    shortcuts: 'Keyboard shortcuts', validation: 'Data validation', conditional: 'Conditional formatting',
    chart: 'Insert chart', summary: 'Summary by group', analysis: 'Analyze data', dashboard: 'Dashboards & stories',
  }

  function closeDialog() {
    dialog = null
    if (editingChart) {
      editingChart = undefined
      return
    }
    void tick().then(() => grid?.focus())
  }
</script>

<section class="spreadsheet" aria-label={'Spreadsheet ' + title} lang="en" dir="ltr">
  {#if notice}
    <div class="notice-row">
      <span class="notice" role="alert" dir="auto">{notice}<IconButton label="Dismiss" title="Dismiss" onclick={() => { notice = '' }}><X size={12} strokeWidth={1.75} /></IconButton></span>
    </div>
  {/if}

  {#if unsupportedCharts}
    <div class="conflict" role="alert">This workbook uses an unsupported chart version. It is read-only until you upgrade Edzet.</div>
  {/if}

  {#if conflict}
    <div class="conflict" role="alert">
      <p>This spreadsheet changed elsewhere, for example through chat, while it had unsaved edits here.</p>
      <Button onclick={() => void reload()}>Load the newer version</Button>
      <Button variant="primary" onclick={() => void keepMine()}>Keep my edits</Button>
    </div>
  {/if}

  {#if loadError}
    <div class="conflict" role="alert"><p>{loadError}</p><Button onclick={() => void load()}>Retry</Button></div>
  {:else if loaded}
    <Toolbar {ctl} onfind={() => { finding = true }} onshortcuts={() => { dialog = 'shortcuts' }} onprint={() => void print()}
      onexport={format => void runExport(format)} onrules={kind => { dialog = kind }} onchart={() => { dialog = 'chart' }} onsummary={() => { dialog = 'summary' }}
      onanalysis={() => { if (ctl.commitEdit()) dialog = 'analysis' }} ondashboard={() => { if (ctl.commitEdit()) dialog = 'dashboard' }}
      onruntimes={() => openRuntimes()}
      onsendtocanvas={sendSelectionToCanvas} />

    {#if scriptInfo.hasScripts && scriptTrusted !== null}
      <ScriptTrustBanner
        languages={scriptInfo.languages}
        trusted={scriptTrusted}
        evaluating={scriptEvaluating}
        busy={scriptTrustBusy}
        missingRuntimes={missingScriptRuntimes}
        error={scriptError}
        diagnosticsCount={scriptDiagnostics.length}
        diagnostics={scriptDiagnostics}
        onenable={() => void enableWorkbookScripts()}
        ondisable={() => void disableWorkbookScripts()}
        onrun={() => void runWorkbookScripts()}
        onruntimes={focus => openRuntimes(focus)}
        onjump={(sheetName, ref) => jumpToScriptCell(sheetName, ref)}
        ondismisserror={() => { scriptError = '' }}
      />
    {/if}

    <div class="formula-row">
      <form class="name-box" onsubmit={jump}>
        <Input dir="ltr" aria-label="Cell reference; type one and press Enter to go there" title="Go to a cell or range" bind:value={nameBox} />
      </form>
      <span class="fx" aria-hidden="true">fx</span>
      <div class="formula-field">
        <Input
          bind:ref={formulaInput}
          class="formula"
          dir={barValue.startsWith('=') ? 'ltr' : 'auto'}
          spellcheck="false"
          autocomplete="off"
          aria-label={'Contents of ' + cellRef(active)}
          aria-autocomplete="list"
          aria-expanded={!!formulaContext.autocomplete?.matches.length}
          readonly={ctl.locked}
          value={barValue}
          onfocus={barFocus}
          onblur={barBlur}
          oninput={barInput}
          onkeydown={barKey}
          onkeyup={event => syncFormulaCursor(event.currentTarget)}
          onclick={event => syncFormulaCursor(event.currentTarget)}
          onselect={event => syncFormulaCursor(event.currentTarget)}
          title={isFormula(barValue) ? 'Formula' : 'Cell input'}
        />
        <FormulaAssist
          autocomplete={formulaContext.autocomplete}
          signature={formulaContext.signature}
          activeIndex={activeMatchIndex}
          onselect={acceptAutocomplete}
          onhover={idx => { activeMatchIndex = idx }}
        />
      </div>
    </div>

    <div class="body" class:ai-frame={aiRuns.length > 0 || !!gridGlow} data-ai={gridGlow ?? 'work'} aria-busy={aiRuns.length > 0}>
      {#if finding}<FindBar {ctl} onclose={() => { finding = false; grid?.focus() }} />{/if}
      <Grid bind:this={grid} {ctl} cellErrors={activeSheetScriptErrors} onfind={() => { finding = true }} onshortcuts={() => { dialog = 'shortcuts' }} onprint={() => void print()} />
      {#if charts.length}
        <aside bind:this={chartPanel} class="charts" class:collapsed={!showCharts} aria-label="Charts">
          <div class="charts-head">
            <span>Charts</span>
            <IconButton label="Hide charts" title="Hide charts" onclick={() => { showCharts = false }}><X size={14} strokeWidth={1.75} /></IconButton>
          </div>
          {#each charts as item (item.chart.id)}
            <div class="chart-card" class:chart-focused={focusedChartId === item.chart.id} data-chart-id={item.chart.id}>
              {#if item.data && item.type && item.plot}
                <SavedChartView
                  {documentId}
                  {version}
                  sheetName={ctl.sheet.name}
                  chart={item.chart}
                  data={item.data}
                  type={item.type}
                  plot={item.plot}
                  baseline={dirty || saving ? baseline : undefined}
                  currentWorkbook={ctl.wb}
                  dirty={dirty || saving}
                  {conflict}
                  active={showCharts || printing}
                  dataRevision={ctl.dataRevision}
                  ondrill={ctl.locked || ctl.editing ? undefined : ref => showSource(item.chart, ref)}
                />
              {:else}
                <p class="chart-problem" role="alert">
                  {#if !supportedChart(item.chart) || !item.type}Unsupported chart.
                  {:else if item.chart.sourceSheet}Source unavailable on <bdi>{item.chart.sourceSheet}</bdi>. Edit the sheet or range to reconnect this chart.
                  {:else}Source unavailable. Edit the range to reconnect this chart.{/if}
                </p>
              {/if}
              <div class="chart-meta">
                <span dir="ltr">{item.chart.extend ? 'Starting range · ' : ''}{item.chart.range}</span>
                <div class="chart-actions">
                  <Button variant="ghost" size="sm" disabled={ctl.locked} onclick={() => { editingChart = item.chart; dialog = 'chart' }}>Edit</Button>
                  <ChartExport disabled={!item.data || !!item.data.problem || !!item.plot?.invalid || conflict} save={format => saveChartFile(item.chart, format)} />
                  <Button variant="ghost" size="sm" title="Place this chart on a Canvas board" onclick={() => sendChartToCanvas(item.chart)}>
                    <VectorSquare size={12} strokeWidth={1.75} />
                    <span>Add to canvas</span>
                  </Button>
                  <Button variant="ghost" size="sm" disabled={ctl.locked} onclick={() => removeChart(item.chart.id)}>Remove</Button>
                </div>
              </div>
            </div>
          {/each}
        </aside>
      {/if}
    </div>

    <div class="status-row">
      <SheetTabs {ctl} {documentId} documentTitle={title} glow={tabGlow} onselect={() => grid?.focus()} />
      <div class="stats" role="status" aria-live="polite">
        {#if stats}
          {#if stats.numbers}<span>Sum <b dir="ltr">{statText(stats.sum)}</b></span>
            <span>Average <b dir="ltr">{stats.average === null ? '' : statText(stats.average)}</b></span>{/if}
          <span>Count <b dir="ltr">{stats.count}</b></span>
        {:else if ctl.raw(active)}
          <span class="readout">{cellRef(active)}<bdi>{formatValue(ctl.value(active), ctl.sheet?.styles?.[cellRef(active)])}</bdi></span>
        {/if}
        {#if charts.length && !showCharts}
          <Button variant="ghost" size="sm" onclick={() => { showCharts = true }}><ChartColumn size={12} strokeWidth={1.75} /> Charts</Button>
        {/if}
      </div>
    </div>

    {#snippet printValue(row: number, col: number, value: ReturnType<typeof ctl.value>)}
      {#if value.kind === 'text' && value.sparkline}
        <Sparkline data={value.sparkline} summary={value.text} />
      {:else}
        <span dir="auto">{value.kind === 'empty' ? '' : formatValue(value, ctl.sheet?.styles?.[cellRef({ row, col })])}</span>
      {/if}
    {/snippet}

    <!-- Printed instead of the grid: mounted only while printing so normal editing stays fully virtualized. -->
    {#if printing}
      <table class="print-sheet" class:fit={ctl.sheet?.print?.fitWidth} dir={ctl.rtl ? 'rtl' : 'ltr'} aria-hidden="true">
        {#if printRows.head.length}
          <thead>
            {#each printRows.head as row (row)}
              <tr>
                {#each printRows.cols as col (col)}
                  {@const val = ctl.value({ row, col })}
                  <th style:text-align={val.kind === 'number' ? 'end' : 'start'}>{@render printValue(row, col, val)}</th>
                {/each}
              </tr>
            {/each}
          </thead>
        {/if}
        <tbody>
          {#each printRows.body as row (row)}
            <tr>
              {#each printRows.cols as col (col)}
                {@const val = ctl.value({ row, col })}
                <td style:text-align={val.kind === 'number' ? 'end' : 'start'}>{@render printValue(row, col, val)}</td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  {:else}
    <p class="loading" role="status">Opening the spreadsheet</p>
  {/if}
</section>

{#if dialog}
  <Modal title={editingChart ? 'Edit chart' : dialogTitles[dialog]} onclose={closeDialog} size={dialog === 'analysis' || dialog === 'dashboard' ? 'xl' : dialog === 'chart' ? 'wide' : undefined}>
    {#if dialog === 'shortcuts'}
      <Shortcuts />
      <section class="print-options">
        <h3>Printing</h3>
        <label><Checkbox checked={ctl.sheet.print?.fitWidth} disabled={ctl.locked} onchange={event => setFitWidth(event.currentTarget.checked)} /> Fit columns to the page width</label>
        <label>Repeat the first <Input type="number" min="0" max="20" value={ctl.sheet.print?.repeatRows ?? 0} disabled={ctl.locked}
          onchange={event => setRepeatRows(Math.max(0, Math.min(20, Number(event.currentTarget.value) || 0)))} /> rows on every page</label>
      </section>
    {:else if dialog === 'validation' || dialog === 'conditional'}
      <Rules {ctl} kind={dialog} ondone={closeDialog} />
    {:else if dialog === 'chart'}
      {#if chartDialog.component}
        {@const ChartDialog = chartDialog.component}
        <ChartDialog {ctl} {documentId} {version} baseline={dirty || saving ? baseline : undefined} {conflict} chart={editingChart} ondone={saved => { if (saved) showCharts = true; closeDialog() }} />
      {:else}
        <p class="loading" role="status">Loading chart editor…</p>
      {/if}
    {:else if dialog === 'analysis'}
      {#if analysisDialog.component}
        {@const AnalysisDialog = analysisDialog.component}
        <AnalysisDialog {ctl} {documentId} {version} {save} {saveError} {conflict} ondone={closeDialog} />
      {:else}
        <p class="loading" role="status">Loading analysis studio…</p>
      {/if}
    {:else if dialog === 'dashboard'}
      {#if dashboardDialog.component}
        {@const DashboardDialog = dashboardDialog.component}
        <DashboardDialog {ctl} {documentId} {version} {save} {saveError} {conflict} {onexported} ondone={closeDialog} />
      {:else}
        <p class="loading" role="status">Loading dashboards…</p>
      {/if}
    {:else if dialog === 'summary'}
      <Summary {ctl} />
    {/if}
  </Modal>
{/if}

{#if showRuntimesModal}
  <ScriptRuntimesModal
    initialRuntime={runtimesInitialFocus}
    initialStatus={scriptStatus}
    onstatuschange={handleRuntimeStatusChange}
    onclose={() => {
      showRuntimesModal = false
      runtimesInitialFocus = undefined
      void tick().then(() => grid?.focus())
    }}
  />
{/if}

<style>
  .spreadsheet { display: flex; flex-direction: column; block-size: 100%; min-block-size: 0; min-inline-size: 0; container-type: inline-size; container-name: sheet; background: var(--frame); }
  .notice-row { display: flex; align-items: center; padding: 4px 12px; }
  .notice { display: inline-flex; align-items: center; gap: 6px; margin-inline-start: auto; padding-block: 2px; padding-inline: 10px 4px; border-radius: var(--r-control); background: var(--warning-tint); font-size: var(--fs-12); }
  .notice :global(button) { min-block-size: 20px; inline-size: 20px; }
  .conflict { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin: 0 12px 6px; padding: 8px 12px; border-radius: var(--r-card); background: var(--warning-tint); font-size: var(--fs-13); }
  .conflict p { margin: 0; flex: 1; }
  .formula-row {
    position: relative;
    z-index: var(--ui-popup-layer);
    flex: none;
    display: flex;
    align-items: center;
    min-inline-size: 0;
    block-size: 33px;
    background: var(--paper);
    border-block-end: 1px solid var(--line);
  }
  .formula-row :global(input) {
    block-size: 100%;
    min-block-size: 0;
    padding: 0 12px;
    border: 0;
    border-radius: 0;
    background: transparent;
    font: var(--fs-13) var(--mono-font);
    font-variant-numeric: tabular-nums;
  }
  .formula-row :global(input:focus) { background: var(--selection); }
  .name-box { flex: none; display: flex; align-items: center; block-size: 100%; }
  .name-box :global(input) { inline-size: 8rem; padding-inline: 6px; text-align: center; font-size: var(--fs-12); font-weight: 600; }
  .fx {
    flex: none;
    padding-inline: 12px;
    border-inline: 1px solid var(--bezel);
    color: var(--muted);
    font: italic 600 var(--fs-14)/18px Georgia, serif;
  }
  .formula-field {
    position: relative;
    flex: 1;
    min-inline-size: 0;
    block-size: 100%;
    display: flex;
  }
  .formula-field :global(.formula) { flex: 1; min-inline-size: 0; inline-size: 100%; }
  .body { position: relative; flex: 1; min-block-size: 0; min-inline-size: 0; display: flex; }

  .body.ai-frame::after { z-index: var(--z-workspace); }
  .charts { flex: none; inline-size: min(26rem, 40%); min-inline-size: 0; min-block-size: 0; overflow: auto; border-inline-start: 1px solid var(--line); background: var(--frame); padding: 8px; display: flex; flex-direction: column; gap: 10px; }
  .charts-head { display: flex; align-items: center; justify-content: space-between; font-size: var(--fs-12); color: var(--muted); }
  .chart-card { flex: none; padding: 10px; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); transition: box-shadow 0.2s ease; }
  .chart-card.chart-focused { padding: 8px; border: 2px solid var(--accent-solid); box-shadow: var(--raise-2); }
  .charts.collapsed { display: none; }
  .chart-problem { font-size: var(--fs-12); color: var(--warning); }
  .chart-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 3px; margin-block-start: 8px; padding-block-start: 5px; border-block-start: 1px solid var(--line); color: var(--muted); font-size: var(--fs-12); }
  .chart-meta span { margin-inline-end: auto; font-family: var(--mono-font); overflow-wrap: anywhere; }
  .chart-actions { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 3px; font-family: var(--ui-font); }
  .chart-meta :global(button:focus-visible) { text-decoration: underline; }
  /* One quiet strip, matching Status.svelte: 28px, 12px muted text, hairline above. */
  .status-row {
    flex: none;
    display: flex;
    min-inline-size: 0;
    block-size: 28px;
    border-block-start: 1px solid var(--line);
    background: var(--chrome);
    color: var(--muted);
    font-size: var(--fs-12);
    font-variant-numeric: tabular-nums;
  }
  .stats {
    margin-inline-start: auto;
    display: flex;
    align-items: center;
    min-inline-size: 0;
    overflow-x: auto;
    scrollbar-width: none;
    white-space: nowrap;
  }
  .stats > span { flex: none; padding-inline: 12px; line-height: 14px; }
  .stats > span + span, .readout bdi:dir(ltr) { border-inline-start: 1px solid var(--bezel); }
  .stats b, .readout bdi { color: var(--ink); font-weight: 600; }
  .stats .readout { flex: 0 1 auto; display: flex; min-inline-size: 0; align-items: center; gap: 9px; }
  .readout bdi { padding-inline: 9px 0; overflow: hidden; text-overflow: ellipsis; }
  .readout bdi:dir(rtl) { border-inline-end: 1px solid var(--bezel); padding-inline: 0 9px; }
  .status-row :global {
    .stats button { flex: none; min-block-size: 22px; padding: 0 8px; border-radius: var(--r-chip); color: var(--muted); font-size: var(--fs-12); }
    .stats button:hover { background: var(--pill); color: var(--ink); }
  }
  .loading { padding: 24px; color: var(--muted); }
  .print-options { display: grid; gap: 8px; margin-block-start: 16px; font-size: var(--fs-13); }
  .print-options h3 { margin: 0; font-size: var(--fs-13); color: var(--muted); }
  .print-options label { display: flex; align-items: center; gap: 6px; }
  .print-options :global(input[type="number"]) { inline-size: 4rem; }
  .print-sheet { display: none; }

  /* A narrow sheet (Files and Chat open beside it): charts move under the grid. */
  @container sheet (max-width: 680px) {
    .body { flex-direction: column; }
    .charts { inline-size: 100%; max-block-size: 42%; border-inline-start: 0; border-block-start: 1px solid var(--line); }
    .name-box :global(input) { inline-size: 5.5rem; }
  }

  @container sheet (max-width: 510px) {
    .stats > span { padding-inline: 6px; }
    .stats { font-size: var(--fs-11); }
  }

  @media print {
    :global(.masthead), :global(.dock-slot), :global(.chat-sidebar), :global(.status) { display: none !important; }
    .notice-row, .formula-row, .status-row, .conflict, .charts-head, .chart-meta { display: none; }
    .spreadsheet { color-scheme: light; block-size: auto; background: none; }
    .body { display: block; flex: none; }
    .body > :global(:not(.charts)) { display: none; }
    .charts, .charts.collapsed { display: block; inline-size: 100%; max-block-size: none; overflow: visible; border: 0; padding: 0; background: none; }
    .chart-card { max-inline-size: 150mm; margin: 0 auto 8mm; break-inside: avoid; box-shadow: none; background: var(--paper); }
    .print-sheet { display: table; color-scheme: light; color: var(--ink); background: var(--paper); border-collapse: collapse; font-size: var(--fs-control); font-family: var(--writing-font, var(--ui-font)); }
    .print-sheet.fit { inline-size: 100%; table-layout: fixed; }
    .print-sheet th, .print-sheet td { padding: 2pt 4pt; border: 0.5pt solid color-mix(in srgb, var(--ink) 45%, var(--paper)); overflow-wrap: anywhere; vertical-align: top; }
    .print-sheet thead { display: table-header-group; }
    .print-sheet thead th { background: var(--surface); font-weight: 700; }
    .print-sheet tr { break-inside: avoid; }
  }
</style>
