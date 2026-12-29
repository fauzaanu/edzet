<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import {
    Braces,
    Check,
    ChevronDown,
    ChevronLeft,
    ChevronRight,
    ExternalLink,
    FileSpreadsheet,
    FolderOpen,
    LoaderCircle,
    TriangleAlert,
    Upload,
  } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import {
    configureMailMerge,
    exportMailMerge,
    exportPlatform,
    inspectMailMerge,
    onMailMergeProgress,
    openExportedFile,
    pickMailMergeSource,
    previewMailMergeRecord,
    revealExportedFile,
    type FieldMappingStatus,
    type MailMergeConfig,
    type MailMergeExportResult,
    type MailMergeInspection,
    type MailMergePreview,
    type MailMergeProgress,
    type MailMergeSource,
    type PickedMailMergeFile,
  } from '../api/exports'
  import { ExportFormat } from '../api/workspace'
  import { listSpreadsheets } from '../spreadsheets/api'
  import type { SpreadsheetSummary } from '../../../bindings/edzet/internal/app/models'
  import { useModal } from '../components/Modal.svelte'
  import { extractDraftMergeFields, notifyMergeConfigChanged, previewFilenamePattern } from '../editor/mergeFields'
  import { htmlDesign } from '../htmlDesign/feature.svelte'
  import { editor } from '../stores/editor.svelte'
  import { t } from '../i18n.svelte'

  type SourceKind = 'spreadsheet' | 'external'
  type OutputMode = 'combined' | 'folder' | 'zip'
  type MissingPolicy = 'warn' | 'empty' | 'skip_row' | 'error'

  let {
    documentId,
    documentTitle,
    documentVersion,
    projectId,
    onexported,
    onconfigured,
    onclose,
  }: {
    documentId: string
    documentTitle: string
    documentVersion: number
    projectId: string
    onexported?: (result: MailMergeExportResult) => void
    onconfigured?: () => void
    onclose?: () => void
  } = $props()

  const modal = useModal()
  $effect(() => {
    if (!modal) return
    modal.size = 'xl'
    modal.flush = true
    modal.footer = footerSnippet
    return () => {
      modal.size = undefined
      modal.flush = false
      modal.closable = true
      modal.footer = undefined
    }
  })

  $effect(() => {
    if (!modal) return
    modal.closable = !exporting
  })

  let initialized = $state(false)
  let loading = $state(true)
  let inspecting = $state(false)
  let previewing = $state(false)
  let exporting = $state(false)
  let openingOutput = $state(false)

  let spreadsheets = $state.raw<SpreadsheetSummary[]>([])
  let spreadsheetsError = $state('')
  let inspection = $state.raw<MailMergeInspection | null>(null)
  let preview = $state.raw<MailMergePreview | null>(null)
  let platform = $state('')
  let currentVersion = $state(untrack(() => documentVersion))

  // 1. Data source state
  let sourceKind = $state<SourceKind>('spreadsheet')
  let selectedSpreadsheetId = $state('')
  let pickedFile = $state.raw<PickedMailMergeFile | null>(null)
  let selectedSheet = $state('')
  let headerRow = $state(1)
  let headerRowInput = $state('1')

  // 2. Column mapping overrides (field -> column header, '' = explicit unmap)
  let mapping = $state.raw<Record<string, string>>({})

  // 3. Output & advanced options
  let format = $state<ExportFormat>(ExportFormat.ExportPDF)
  let outputMode = $state<OutputMode>('combined')
  let filenamePattern = $state('')
  let advancedOpen = $state(false)
  let onMissing = $state<MissingPolicy>('warn')
  let rowStart = $state('')
  let rowEnd = $state('')
  let filterColumn = $state('')
  let filterValue = $state('')
  let rememberConfig = $state(true)

  // Preview navigation & export status
  let recordIndex = $state(0)
  let inspectError = $state('')
  let previewError = $state('')
  let exportError = $state('')
  let outputActionError = $state('')
  let exportProgress = $state.raw<MailMergeProgress | null>(null)
  let exportResult = $state.raw<MailMergeExportResult | null>(null)

  let inspectSeq = 0
  let previewSeq = 0
  let inspectTimer: ReturnType<typeof setTimeout> | undefined
  let previewTimer: ReturnType<typeof setTimeout> | undefined
  let disposed = false
  let userInteracted = false
  let versionDocId = untrack(() => documentId)

  const formatOptions = $derived([
    { id: ExportFormat.ExportPDF, label: 'PDF', ext: 'pdf' },
    ...(htmlDesign.enabled ? [{ id: ExportFormat.ExportHTMLPDF, label: 'PDF (HTML Design)', ext: 'pdf' }] : []),
    { id: ExportFormat.ExportDOCX, label: 'Word (DOCX)', ext: 'docx' },
    { id: ExportFormat.ExportHTML, label: 'HTML', ext: 'html' },
    { id: ExportFormat.ExportMarkdown, label: 'Markdown', ext: 'md' },
  ])

  const deliveryModes: readonly { id: OutputMode; label: string }[] = [
    { id: 'combined', label: 'Single combined file' },
    { id: 'folder', label: 'Separate files in folder' },
    { id: 'zip', label: 'ZIP archive' },
  ]

  const missingPolicies: readonly { id: MissingPolicy; label: string }[] = [
    { id: 'warn', label: 'Warn' },
    { id: 'empty', label: 'Empty' },
    { id: 'skip_row', label: 'Skip row' },
    { id: 'error', label: 'Stop on error' },
  ]

  $effect(() => {
    if (!htmlDesign.enabled && format === ExportFormat.ExportHTMLPDF) {
      format = ExportFormat.ExportPDF
    }
  })

  $effect(() => {
    const id = documentId
    const ver = documentVersion
    untrack(() => {
      if (id !== versionDocId) {
        versionDocId = id
        currentVersion = ver
      } else {
        currentVersion = Math.max(currentVersion, ver)
      }
    })
  })

  const fields = $derived(inspection?.fields ?? [])
  const headers = $derived(inspection?.headers ?? [])
  const sheets = $derived(inspection?.sheets ?? [])
  const recordCount = $derived(inspection?.recordCount ?? 0)
  const hasSource = $derived(sourceKind === 'spreadsheet' ? !!selectedSpreadsheetId : !!pickedFile?.dataBase64)
  const showFilenamePattern = $derived(outputMode === 'folder' || outputMode === 'zip')
  const formatExt = $derived(formatOptions.find(item => item.id === format)?.ext ?? 'pdf')

  const mappingRows = $derived.by<FieldMappingStatus[]>(() => {
    if (inspection?.mappings?.length) return inspection.mappings
    return fields.map(field => ({
      field: field.name,
      column: mapping[field.name] ?? '',
      status: mapping[field.name] ? 'mapped' : 'unmapped',
      sample: '',
    }))
  })

  const fieldMetaByName = $derived.by(() => {
    const map = new Map<string, (typeof fields)[number]>()
    for (const item of fields) map.set(item.name, item)
    return map
  })

  const sampleValuesForFilename = $derived.by<Record<string, string>>(() => {
    if (preview?.values) {
      const out: Record<string, string> = {}
      for (const [key, val] of Object.entries(preview.values)) {
        if (typeof val === 'string') out[key] = val
      }
      return out
    }
    const first = inspection?.sampleRecords?.[0]
    if (!first) return {}
    const out: Record<string, string> = {}
    for (const [key, val] of Object.entries(first)) {
      if (typeof val === 'string') out[key] = val
    }
    for (const row of mappingRows) {
      if (row.column && row.sample !== undefined && !(row.field in out)) {
        out[row.field] = row.sample
      }
    }
    return out
  })

  const liveFilenamePreview = $derived(
    previewFilenamePattern(
      filenamePattern,
      sampleValuesForFilename,
      documentTitle || 'document',
      recordIndex,
      formatExt,
    ),
  )

  const previewFilenamePill = $derived(preview?.filename || liveFilenamePreview)

  const previewWarnings = $derived.by<string[]>(() => {
    const items: string[] = []
    if (preview?.missing?.length) {
      const list = preview.missing.join(', ')
      items.push(
        preview.missing.length === 1
          ? `Missing value for field: ${list}`
          : `Missing values for fields: ${list}`,
      )
    }
    for (const warn of preview?.warnings ?? []) {
      if (warn && !items.includes(warn)) items.push(warn)
    }
    for (const warn of inspection?.warnings ?? []) {
      if (warn && !items.includes(warn)) items.push(warn)
    }
    return items
  })

  const canExport = $derived(hasSource && recordCount > 0 && !loading && !inspecting && !exporting && !inspectError)

  const revealLabel = $derived(
    platform === 'darwin' ? 'Show in Finder' : platform === 'windows' ? 'Show in Explorer' : 'Reveal',
  )

  function buildSource(): MailMergeSource | null {
    const parsedHeaderRow = Math.max(1, Number.parseInt(String(headerRow), 10) || 1)
    const parsedRowStart = rowStart.trim() ? Math.max(1, Number.parseInt(rowStart, 10) || 0) : 0
    const parsedRowEnd = rowEnd.trim() ? Math.max(1, Number.parseInt(rowEnd, 10) || 0) : 0
    const common: MailMergeSource = {
      ...(selectedSheet ? { sheet: selectedSheet } : {}),
      headerRow: parsedHeaderRow,
      ...(parsedRowStart > 0 ? { rowStart: parsedRowStart } : {}),
      ...(parsedRowEnd > 0 ? { rowEnd: parsedRowEnd } : {}),
      ...(filterColumn && filterValue.trim() ? { filterColumn, filterValue: filterValue.trim() } : {}),
    }
    if (sourceKind === 'spreadsheet') {
      if (!selectedSpreadsheetId) return null
      return { ...common, spreadsheetId: selectedSpreadsheetId }
    }
    if (!pickedFile?.dataBase64) return null
    return { ...common, filename: pickedFile.filename, dataBase64: pickedFile.dataBase64 }
  }

  function mappingPayload(): Record<string, string> | null {
    const entries = Object.entries(mapping)
    return entries.length ? Object.fromEntries(entries) : null
  }

  function applySavedConfig(cfg: MailMergeConfig, fallbackSheet?: string) {
    sourceKind = cfg.sourceKind === 'external' ? 'external' : 'spreadsheet'
    if (cfg.spreadsheetId) selectedSpreadsheetId = cfg.spreadsheetId
    selectedSheet = cfg.sheet || fallbackSheet || ''
    headerRow = cfg.headerRow && cfg.headerRow >= 1 ? cfg.headerRow : 1
    headerRowInput = String(headerRow)
    const nextMapping: Record<string, string> = {}
    if (cfg.mapping) {
      for (const [k, v] of Object.entries(cfg.mapping)) {
        if (typeof v === 'string') nextMapping[k] = v
      }
    }
    mapping = nextMapping
    filenamePattern = cfg.filenamePattern ?? ''
    if (cfg.outputMode === 'combined' || cfg.outputMode === 'folder' || cfg.outputMode === 'zip') {
      outputMode = cfg.outputMode
    }
    if (cfg.onMissing === 'warn' || cfg.onMissing === 'empty' || cfg.onMissing === 'skip_row' || cfg.onMissing === 'error') {
      onMissing = cfg.onMissing
    }
    rowStart = cfg.rowStart && cfg.rowStart > 0 ? String(cfg.rowStart) : ''
    rowEnd = cfg.rowEnd && cfg.rowEnd > 0 ? String(cfg.rowEnd) : ''
    filterColumn = cfg.filterColumn ?? ''
    filterValue = cfg.filterColumn ? (cfg.filterValue ?? '') : ''
    if (rowStart || rowEnd || filterColumn || filterValue || onMissing !== 'warn') {
      advancedOpen = true
    }
    rememberConfig = true
  }

  function cancelPending() {
    clearTimeout(inspectTimer)
    clearTimeout(previewTimer)
    inspectSeq++
    previewSeq++
    if (!disposed) {
      inspecting = false
      previewing = false
    }
  }

  function clearInspectionDataset() {
    recordIndex = 0
    preview = null
    previewError = ''
    if (inspection) {
      const unmapped: FieldMappingStatus[] = (inspection.fields ?? []).map(field => ({
        field: field.name,
        column: '',
        status: 'unmapped',
        sample: '',
      }))
      inspection = {
        ...inspection,
        sheet: '',
        sheets: [],
        headers: [],
        mappings: unmapped.length ? unmapped : null,
        unusedHeaders: [],
        recordCount: 0,
        totalRows: 0,
        truncated: false,
        sampleRecords: [],
        warnings: [],
      }
    }
  }

  async function runInspect(resetRecord = false) {
    const src = buildSource()
    if (!src) {
      previewSeq++
      previewing = false
      clearInspectionDataset()
      inspectError = ''
      return
    }
    const seq = ++inspectSeq
    inspecting = true
    inspectError = ''
    try {
      const res = await inspectMailMerge({
        documentId,
        source: src,
        mapping: mappingPayload(),
      })
      if (disposed || seq !== inspectSeq) return
      inspection = res
      if (res.sheet && !selectedSheet) {
        selectedSheet = res.sheet
      } else if (res.sheet && res.sheets?.length && !res.sheets.includes(selectedSheet)) {
        selectedSheet = res.sheet
      }
      if (resetRecord) {
        recordIndex = 0
      } else if (res.recordCount > 0 && recordIndex >= res.recordCount) {
        recordIndex = res.recordCount - 1
      } else if (res.recordCount === 0) {
        recordIndex = 0
      }
      if (res.recordCount > 0) {
        void runPreview()
      } else {
        previewSeq++
        previewing = false
        preview = null
        previewError = ''
      }
    } catch (cause) {
      if (disposed || seq !== inspectSeq) return
      inspectError = errorMessage(cause)
      previewSeq++
      previewing = false
      clearInspectionDataset()
    } finally {
      if (!disposed && seq === inspectSeq) inspecting = false
    }
  }

  function scheduleInspect(delay = 160, resetRecord = false) {
    clearTimeout(inspectTimer)
    inspectTimer = setTimeout(() => { if (!disposed) void runInspect(resetRecord) }, delay)
  }

  async function runPreview() {
    const src = buildSource()
    if (!src || recordCount <= 0) {
      previewSeq++
      previewing = false
      preview = null
      previewError = ''
      return
    }
    const seq = ++previewSeq
    previewing = true
    previewError = ''
    try {
      const res = await previewMailMergeRecord({
        documentId,
        source: src,
        mapping: mappingPayload(),
        filenamePattern: showFilenamePattern && filenamePattern.trim() ? filenamePattern.trim() : undefined,
        recordIndex,
        format,
      })
      if (disposed || seq !== previewSeq) return
      preview = res
    } catch (cause) {
      if (disposed || seq !== previewSeq) return
      previewError = errorMessage(cause)
    } finally {
      if (!disposed && seq === previewSeq) previewing = false
    }
  }

  function schedulePreview(delay = 120) {
    clearTimeout(previewTimer)
    previewTimer = setTimeout(() => { if (!disposed) void runPreview() }, delay)
  }

  onMount(() => {
    const unsubscribe = onMailMergeProgress(progress => {
      if (!disposed) exportProgress = progress
    })
    void exportPlatform().then(value => { if (!disposed) platform = value }).catch(() => undefined)
    void (async () => {
      loading = true
      inspectError = ''
      try {
        const [inspectRes, listRes] = await Promise.allSettled([
          inspectMailMerge({ documentId }),
          listSpreadsheets(projectId),
        ])
        if (disposed) return
        const list = listRes.status === 'fulfilled' ? (listRes.value ?? []) : []
        spreadsheets = list
        spreadsheetsError = listRes.status === 'rejected' ? errorMessage(listRes.reason) : ''
        if (userInteracted) return

        if (inspectRes.status === 'fulfilled') {
          const initial = inspectRes.value
          inspection = initial
          if (initial.savedConfig) {
            applySavedConfig(initial.savedConfig, initial.sheet)
            const hasLoadedDataset = initial.recordCount > 0 || (initial.headers?.length ?? 0) > 0
            if (hasLoadedDataset) {
              if (initial.sheet && (!selectedSheet || (initial.sheets?.length && !initial.sheets.includes(selectedSheet)))) {
                selectedSheet = initial.sheet
              }
              if (initial.recordCount > 0) {
                void runPreview()
              }
            } else if (initial.savedConfig.spreadsheetId) {
              const savedExists = listRes.status !== 'fulfilled'
                || list.some(item => item.id === initial.savedConfig?.spreadsheetId)
              if (!savedExists) {
                selectedSpreadsheetId = ''
              } else if (!initial.warnings?.length && initial.headers == null && initial.mappings == null) {
                await runInspect(true)
              }
            }
          }
        } else {
          inspectError = errorMessage(inspectRes.reason)
          const draftDoc = editor.draft?.document.id === documentId ? editor.draft.document : null
          if (draftDoc) {
            const fallbackFields = extractDraftMergeFields(
              draftDoc.body,
              draftDoc.layout ? JSON.stringify(draftDoc.layout) : null,
              draftDoc.direction,
            )
            inspection = {
              documentId,
              documentTitle,
              fields: fallbackFields,
              savedConfig: null,
              sheet: '',
              sheets: [],
              headers: [],
              mappings: null,
              unusedHeaders: [],
              recordCount: 0,
              totalRows: 0,
              truncated: false,
              sampleRecords: [],
              warnings: [],
            }
          }
        }
      } finally {
        if (!disposed) {
          loading = false
          initialized = true
        }
      }
    })()

    return () => {
      disposed = true
      unsubscribe()
      cancelPending()
    }
  })

  function switchSourceKind(next: SourceKind) {
    if (sourceKind === next || exporting) return
    userInteracted = true
    cancelPending()
    sourceKind = next
    selectedSheet = ''
    mapping = {}
    filterColumn = ''
    filterValue = ''
    recordIndex = 0
    preview = null
    inspectError = ''
    previewError = ''
    exportResult = null
    outputActionError = ''
    if (buildSource()) {
      void runInspect(true)
    } else {
      clearInspectionDataset()
    }
  }

  function selectSpreadsheet(id: string) {
    userInteracted = true
    cancelPending()
    selectedSpreadsheetId = id
    selectedSheet = ''
    mapping = {}
    filterColumn = ''
    filterValue = ''
    recordIndex = 0
    preview = null
    inspectError = ''
    previewError = ''
    exportResult = null
    outputActionError = ''
    if (id) {
      void runInspect(true)
    } else {
      clearInspectionDataset()
    }
  }

  async function pickExternalFile() {
    if (exporting) return
    inspectError = ''
    try {
      const picked = await pickMailMergeSource()
      if (disposed || !picked || picked.cancelled || !picked.dataBase64) return
      userInteracted = true
      cancelPending()
      pickedFile = picked
      selectedSheet = ''
      mapping = {}
      filterColumn = ''
      filterValue = ''
      recordIndex = 0
      exportResult = null
      outputActionError = ''
      await runInspect(true)
    } catch (cause) {
      if (!disposed) inspectError = errorMessage(cause)
    }
  }

  function changeSheet(nextSheet: string) {
    userInteracted = true
    cancelPending()
    selectedSheet = nextSheet
    filterColumn = ''
    filterValue = ''
    recordIndex = 0
    exportResult = null
    outputActionError = ''
    void runInspect(true)
  }

  function changeHeaderRow(raw: string) {
    userInteracted = true
    headerRowInput = raw
    exportResult = null
    outputActionError = ''
    const trimmed = raw.trim()
    if (trimmed === '') return
    const parsed = Number.parseInt(trimmed, 10)
    if (!Number.isFinite(parsed) || parsed < 1) return
    headerRow = Math.min(1000, parsed)
    if (initialized && hasSource) scheduleInspect(180, true)
  }

  function commitHeaderRow() {
    const parsed = Number.parseInt(headerRowInput.trim(), 10)
    const next = Number.isFinite(parsed) && parsed >= 1 ? Math.min(1000, parsed) : 1
    const changed = next !== headerRow
    headerRow = next
    headerRowInput = String(next)
    if (changed && initialized && hasSource) scheduleInspect(0, true)
  }

  function changeFieldMapping(fieldName: string, columnName: string) {
    userInteracted = true
    cancelPending()
    mapping = { ...mapping, [fieldName]: columnName }
    exportResult = null
    outputActionError = ''
    if (initialized && hasSource) void runInspect(false)
  }

  function changeFormat(nextFormat: ExportFormat) {
    userInteracted = true
    cancelPending()
    format = nextFormat
    exportResult = null
    outputActionError = ''
    if (initialized && hasSource && recordCount > 0) void runPreview()
  }

  function changeOutputMode(nextMode: OutputMode) {
    userInteracted = true
    outputMode = nextMode
    exportResult = null
    outputActionError = ''
    if (initialized && hasSource && recordCount > 0) schedulePreview(80)
  }

  function changeFilenamePattern(next: string) {
    userInteracted = true
    filenamePattern = next
    exportResult = null
    outputActionError = ''
    if (initialized && hasSource && recordCount > 0) schedulePreview(180)
  }

  function changeFilterOrRange() {
    userInteracted = true
    exportResult = null
    outputActionError = ''
    if (initialized && hasSource) scheduleInspect(220, true)
  }

  function stepRecord(delta: number) {
    if (recordCount <= 0) return
    const next = Math.max(0, Math.min(recordCount - 1, recordIndex + delta))
    if (next === recordIndex) return
    userInteracted = true
    cancelPending()
    recordIndex = next
    void runPreview()
  }

  function buildConfigToSave(): MailMergeConfig {
    const parsedHeaderRow = Math.max(1, Number.parseInt(String(headerRow), 10) || 1)
    const parsedRowStart = rowStart.trim() ? Math.max(1, Number.parseInt(rowStart, 10) || 0) : 0
    const parsedRowEnd = rowEnd.trim() ? Math.max(1, Number.parseInt(rowEnd, 10) || 0) : 0
    const cleanMapping: Record<string, string> = {}
    for (const [k, v] of Object.entries(mapping)) {
      if (v) cleanMapping[k] = v
    }
    return {
      sourceKind,
      ...(sourceKind === 'spreadsheet' && selectedSpreadsheetId ? { spreadsheetId: selectedSpreadsheetId } : {}),
      ...(selectedSheet ? { sheet: selectedSheet } : {}),
      headerRow: parsedHeaderRow,
      ...(Object.keys(cleanMapping).length ? { mapping: cleanMapping } : {}),
      ...(filenamePattern.trim() ? { filenamePattern: filenamePattern.trim() } : {}),
      outputMode,
      onMissing,
      ...(parsedRowStart > 0 ? { rowStart: parsedRowStart } : {}),
      ...(parsedRowEnd > 0 ? { rowEnd: parsedRowEnd } : {}),
      ...(filterColumn ? { filterColumn } : {}),
      ...(filterColumn && filterValue.trim() ? { filterValue: filterValue.trim() } : {}),
    }
  }

  async function runExport() {
    const src = buildSource()
    if (!src || !canExport) return
    exporting = true
    exportError = ''
    outputActionError = ''
    exportResult = null
    exportProgress = { done: 0, total: recordCount }
    try {
      const result = await exportMailMerge({
        documentId,
        format,
        outputMode,
        source: src,
        mapping: mappingPayload(),
        filenamePattern: showFilenamePattern && filenamePattern.trim() ? filenamePattern.trim() : undefined,
        onMissing,
      })
      if (disposed) return
      if (result.cancelled) {
        exportProgress = null
        return
      }
      exportResult = result
      onexported?.(result)
      if (rememberConfig && (sourceKind === 'external' || selectedSpreadsheetId)) {
        try {
          const updated = await configureMailMerge({
            documentId,
            version: currentVersion,
            config: buildConfigToSave(),
          })
          if (updated?.version) currentVersion = Math.max(currentVersion, updated.version)
          notifyMergeConfigChanged(documentId)
          onconfigured?.()
        } catch (saveCause) {
          if (!disposed) outputActionError = `Exported, but failed to remember settings: ${errorMessage(saveCause)}`
        }
      }
    } catch (cause) {
      if (!disposed) exportError = errorMessage(cause)
    } finally {
      if (!disposed) {
        exporting = false
        exportProgress = null
      }
    }
  }

  function outputActionPath(result: MailMergeExportResult | null): string {
    if (!result?.path) return ''
    if (result.outputMode === 'folder') {
      const first = result.files?.[0]
      if (!first) return ''
      const sep = result.path.includes('\\') ? '\\' : '/'
      const base = result.path.endsWith(sep) ? result.path.slice(0, -1) : result.path
      return base + sep + first
    }
    return result.path
  }

  const resultPath = $derived(outputActionPath(exportResult))

  async function launchOutputAction(action: (path: string) => PromiseLike<void>) {
    if (!resultPath || openingOutput) return
    openingOutput = true
    outputActionError = ''
    try {
      await action(resultPath)
    } catch (cause) {
      if (!disposed) outputActionError = errorMessage(cause)
    } finally {
      if (!disposed) openingOutput = false
    }
  }

  function statusLabel(status: string): string {
    if (status === 'matched') return 'Matched'
    if (status === 'mapped') return 'Mapped'
    return 'Unmapped'
  }
</script>

{#snippet footerSnippet()}
  <div class="footer-start">
    {#if exporting}
      <div class="progress-wrap" role="status" aria-live="polite">
        <span class="progress-text">
          {#if exportProgress && exportProgress.total > 0}
            Exporting {exportProgress.done} of {exportProgress.total}…
          {:else}
            Exporting…
          {/if}
        </span>
        <progress
          max={exportProgress && exportProgress.total > 0 ? exportProgress.total : 1}
          value={exportProgress && exportProgress.total > 0 ? exportProgress.done : undefined}
          aria-label="Mail merge export progress"
        ></progress>
      </div>
    {:else if exportResult}
      <div class="export-success-block">
        <div class="export-success" role="status">
          <span class="success-icon" aria-hidden="true"><Check size={14} strokeWidth={2.25} /></span>
          <span class="success-summary">
            Exported {exportResult.recordCount} {exportResult.recordCount === 1 ? 'record' : 'records'}{#if exportResult.skippedCount > 0}{' '}({exportResult.skippedCount} skipped){/if}{#if exportResult.filename || exportResult.path}{' · '}<bdi dir="auto">{exportResult.filename || exportResult.path}</bdi>{/if}{#if exportResult.warnings?.length}{' · '}{exportResult.warnings.length} {exportResult.warnings.length === 1 ? 'warning' : 'warnings'}{/if}
          </span>
          {#if resultPath}
            <div class="success-actions">
              <button type="button" class="secondary sm" disabled={openingOutput} onclick={() => void launchOutputAction(openExportedFile)}>
                <ExternalLink size={13} strokeWidth={1.75} />Open
              </button>
              <button type="button" class="secondary sm" disabled={openingOutput} title={revealLabel} onclick={() => void launchOutputAction(revealExportedFile)}>
                <FolderOpen size={13} strokeWidth={1.75} />Reveal
              </button>
            </div>
          {/if}
        </div>
        {#if outputActionError}
          <p class="footer-error" role="alert" dir="auto">{outputActionError}</p>
        {/if}
      </div>
    {:else if exportError}
      <p class="footer-error" role="alert" dir="auto">{exportError}</p>
    {:else if inspectError}
      <p class="footer-error" role="alert" dir="auto">{inspectError}</p>
    {:else if hasSource && !inspecting}
      <span class="footer-hint">
        {recordCount} {recordCount === 1 ? 'record' : 'records'} ready{#if inspection?.totalRows && inspection.totalRows !== recordCount} (of {inspection.totalRows}){/if}
      </span>
    {/if}
  </div>
  <button type="button" class="ghost" disabled={exporting} onclick={() => { if (!exporting) onclose?.() }}>
    {exportResult ? t('close') : t('cancel')}
  </button>
  <button type="button" class="primary" disabled={!canExport} onclick={() => void runExport()}>
    {#if exporting}
      <LoaderCircle size={14} strokeWidth={2} class="spin" />Exporting…
    {:else if recordCount > 0}
      Export {recordCount} {recordCount === 1 ? 'record' : 'records'}
    {:else}
      Export
    {/if}
  </button>
{/snippet}

<div class="mail-merge" lang="en" dir="ltr">
  <div class="merge-body">
    <!-- Left column: Setup & Mapping -->
    <div class="setup-pane">
      <div class="setup-inner">
        <!-- 1. Data Source -->
        <section class="section" aria-labelledby="mm-source-heading">
          <div class="section-head">
            <h3 id="mm-source-heading">1. Data Source</h3>
            {#if inspecting}
              <span class="busy-badge"><LoaderCircle size={12} strokeWidth={2} class="spin" />Loading</span>
            {/if}
          </div>

          <div class="segmented" role="group" aria-label="Data source type">
            <button
              type="button"
              class="seg-btn"
              aria-pressed={sourceKind === 'spreadsheet'}
              disabled={exporting}
              onclick={() => switchSourceKind('spreadsheet')}
            >
              <FileSpreadsheet size={14} strokeWidth={1.75} />Vault Spreadsheet
            </button>
            <button
              type="button"
              class="seg-btn"
              aria-pressed={sourceKind === 'external'}
              disabled={exporting}
              onclick={() => switchSourceKind('external')}
            >
              <Upload size={14} strokeWidth={1.75} />Excel / CSV File
            </button>
          </div>

          {#if sourceKind === 'spreadsheet'}
            <div class="field-group">
              <label for="mm-spreadsheet">Spreadsheet</label>
              <select
                id="mm-spreadsheet"
                dir="auto"
                value={selectedSpreadsheetId}
                disabled={loading || exporting}
                onchange={event => selectSpreadsheet(event.currentTarget.value)}
              >
                <option value="">Select a spreadsheet…</option>
                {#each spreadsheets as sheetItem (sheetItem.id)}
                  <option value={sheetItem.id}>{sheetItem.title || 'Untitled spreadsheet'}</option>
                {/each}
              </select>
              {#if spreadsheetsError}
                <p class="footer-error" role="alert" dir="auto">Could not load spreadsheets: {spreadsheetsError}</p>
              {:else if !loading && !spreadsheets.length}
                <p class="note">No spreadsheets in this folder yet. Switch to Excel / CSV File or create one in Sheets.</p>
              {/if}
            </div>
          {:else}
            <div class="file-picker-row">
              <button type="button" class="secondary sm" disabled={exporting} onclick={() => void pickExternalFile()}>
                <Upload size={14} strokeWidth={1.75} />{pickedFile?.filename ? 'Change File…' : 'Choose File…'}
              </button>
              {#if pickedFile?.filename}
                <span class="file-pill" dir="auto" title={pickedFile.filename}>{pickedFile.filename}</span>
              {:else}
                <span class="note">Supports .xlsx, .csv, and .tsv files</span>
              {/if}
            </div>
          {/if}

          {#if hasSource}
            <div class="inline-grid">
              {#if sheets.length > 0}
                <div class="field-group">
                  <label for="mm-sheet">Sheet tab</label>
                  <select
                    id="mm-sheet"
                    dir="auto"
                    value={selectedSheet}
                    disabled={exporting}
                    onchange={event => changeSheet(event.currentTarget.value)}
                  >
                    {#each sheets as sheetName (sheetName)}
                      <option value={sheetName}>{sheetName}</option>
                    {/each}
                  </select>
                </div>
              {/if}
              <div class="field-group header-row-field">
                <label for="mm-header-row">Header row</label>
                <input
                  id="mm-header-row"
                  type="number"
                  min="1"
                  max="1000"
                  value={headerRowInput}
                  disabled={exporting}
                  oninput={event => changeHeaderRow(event.currentTarget.value)}
                  onblur={commitHeaderRow}
                />
              </div>
            </div>
          {/if}
        </section>

        <!-- 2. Merge Fields & Column Mapping -->
        <section class="section" aria-labelledby="mm-fields-heading">
          <div class="section-head">
            <h3 id="mm-fields-heading">2. Merge Fields</h3>
            {#if fields.length > 0}
              <span class="count-pill">{fields.length} {fields.length === 1 ? 'field' : 'fields'}</span>
            {/if}
          </div>

          {#if loading}
            <p class="note">Inspecting document fields…</p>
          {:else if !inspection && inspectError}
            <div class="empty-callout">
              <TriangleAlert size={16} strokeWidth={1.75} aria-hidden="true" />
              <div class="callout-copy">
                <strong>Could not load saved data source</strong>
                <p dir="auto">{inspectError}</p>
              </div>
            </div>
          {:else if fields.length === 0}
            <div class="empty-callout">
              <Braces size={16} strokeWidth={1.75} aria-hidden="true" />
              <div class="callout-copy">
                <strong>No merge fields in this document yet</strong>
                <p>
                  Type <code>{`{{name}}`}</code> anywhere in the editor, or select any static phrase and choose
                  <strong>Make Dynamic Field</strong> from inline actions.
                </p>
              </div>
            </div>
          {:else}
            <div class="mapping-list" role="list" aria-label="Field mappings">
              {#each mappingRows as row (row.field)}
                {@const meta = fieldMetaByName.get(row.field)}
                <div class="mapping-row" role="listitem">
                  <div class="mapping-meta">
                    <div class="field-title-line">
                      <code class="field-token" dir="auto">{`{{${row.field}}}`}</code>
                      {#if meta?.format}
                        <span class="format-tag" dir="ltr">{meta.format}</span>
                      {/if}
                      <span class="status-badge" data-status={row.status}>{statusLabel(row.status)}</span>
                    </div>
                    {#if row.sample}
                      <span class="sample-value" dir="auto" title={row.sample}>Row 1: {row.sample}</span>
                    {:else if hasSource && row.status !== 'unmapped'}
                      <span class="sample-value muted">Row 1: (empty)</span>
                    {/if}
                  </div>
                  <select
                    class="column-select"
                    dir="auto"
                    aria-label={'Column for ' + row.field}
                    value={row.column}
                    disabled={!hasSource || exporting || headers.length === 0}
                    onchange={event => changeFieldMapping(row.field, event.currentTarget.value)}
                  >
                    <option value="">(Unmapped)</option>
                    {#each headers as header (header)}
                      <option value={header}>{header}</option>
                    {/each}
                  </select>
                </div>
              {/each}
            </div>
          {/if}
        </section>

        <!-- 3. Output & Filters -->
        <section class="section" aria-labelledby="mm-output-heading">
          <div class="section-head">
            <h3 id="mm-output-heading">3. Output &amp; Filters</h3>
          </div>

          <div class="inline-grid">
            <div class="field-group">
              <label for="mm-format">Format</label>
              <select
                id="mm-format"
                value={format}
                disabled={exporting}
                onchange={event => changeFormat(event.currentTarget.value as ExportFormat)}
              >
                {#each formatOptions as opt (opt.id)}
                  <option value={opt.id}>{opt.label}</option>
                {/each}
              </select>
            </div>

            <div class="field-group">
              <label for="mm-delivery">Delivery mode</label>
              <select
                id="mm-delivery"
                value={outputMode}
                disabled={exporting}
                onchange={event => changeOutputMode(event.currentTarget.value as OutputMode)}
              >
                {#each deliveryModes as mode (mode.id)}
                  <option value={mode.id}>{mode.label}</option>
                {/each}
              </select>
            </div>
          </div>

          {#if showFilenamePattern}
            <div class="field-group">
              <label for="mm-filename-pattern">Filename pattern</label>
              <input
                id="mm-filename-pattern"
                type="text"
                dir="auto"
                placeholder={`{{ref_no}}_{{name}}`}
                value={filenamePattern}
                disabled={exporting}
                oninput={event => changeFilenamePattern(event.currentTarget.value)}
              />
              <p class="filename-preview">
                <span>Preview:</span>
                <code dir="auto" title={liveFilenamePreview}>{liveFilenamePreview}</code>
              </p>
            </div>
          {/if}

          <div class="advanced-block">
            <button
              type="button"
              class="ghost advanced-toggle"
              aria-expanded={advancedOpen}
              aria-controls="mm-advanced-panel"
              onclick={() => { advancedOpen = !advancedOpen }}
            >
              {#if advancedOpen}
                <ChevronDown size={14} strokeWidth={2} />
              {:else}
                <ChevronRight size={14} strokeWidth={2} />
              {/if}
              <span>Advanced options</span>
            </button>

            {#if advancedOpen}
              <div class="advanced-panel" id="mm-advanced-panel">
                <div class="field-group">
                  <label for="mm-missing">Missing values</label>
                  <select
                    id="mm-missing"
                    value={onMissing}
                    disabled={exporting}
                    onchange={event => { onMissing = event.currentTarget.value as MissingPolicy }}
                  >
                    {#each missingPolicies as policy (policy.id)}
                      <option value={policy.id}>{policy.label}</option>
                    {/each}
                  </select>
                </div>

                <div class="inline-grid">
                  <div class="field-group">
                    <label for="mm-row-start">Row start</label>
                    <input
                      id="mm-row-start"
                      type="number"
                      min="1"
                      placeholder="All"
                      value={rowStart}
                      disabled={exporting}
                      oninput={event => { rowStart = event.currentTarget.value; changeFilterOrRange() }}
                    />
                  </div>
                  <div class="field-group">
                    <label for="mm-row-end">Row end</label>
                    <input
                      id="mm-row-end"
                      type="number"
                      min="1"
                      placeholder="All"
                      value={rowEnd}
                      disabled={exporting}
                      oninput={event => { rowEnd = event.currentTarget.value; changeFilterOrRange() }}
                    />
                  </div>
                </div>

                <div class="inline-grid">
                  <div class="field-group">
                    <label for="mm-filter-col">Filter column</label>
                    <select
                      id="mm-filter-col"
                      dir="auto"
                      value={filterColumn}
                      disabled={!hasSource || exporting || headers.length === 0}
                      onchange={event => {
                        filterColumn = event.currentTarget.value
                        if (!filterColumn) filterValue = ''
                        changeFilterOrRange()
                      }}
                    >
                      <option value="">(None)</option>
                      {#each headers as header (header)}
                        <option value={header}>{header}</option>
                      {/each}
                    </select>
                  </div>
                  <div class="field-group">
                    <label for="mm-filter-val">Equals</label>
                    <input
                      id="mm-filter-val"
                      type="text"
                      dir="auto"
                      placeholder="Value"
                      value={filterValue}
                      disabled={!filterColumn || exporting}
                      oninput={event => { filterValue = event.currentTarget.value; changeFilterOrRange() }}
                    />
                  </div>
                </div>

                <label class="checkbox-row">
                  <input type="checkbox" bind:checked={rememberConfig} disabled={exporting} />
                  <span>Remember sheet &amp; mapping on this document</span>
                </label>
              </div>
            {/if}
          </div>
        </section>
      </div>
    </div>

    <!-- Right column: Live Merged Preview -->
    <div class="preview-pane">
      <div class="preview-bar">
        <div class="stepper" role="group" aria-label="Record navigation">
          <button
            type="button"
            class="ghost sm icon"
            aria-label="Previous record"
            title="Previous record"
            disabled={recordCount <= 1 || recordIndex <= 0 || previewing}
            onclick={() => stepRecord(-1)}
          >
            <ChevronLeft size={15} strokeWidth={1.9} />
          </button>
          <span class="record-counter">
            {#if recordCount > 0}
              Record {recordIndex + 1} of {recordCount}
            {:else}
              No records
            {/if}
          </span>
          <button
            type="button"
            class="ghost sm icon"
            aria-label="Next record"
            title="Next record"
            disabled={recordCount <= 1 || recordIndex >= recordCount - 1 || previewing}
            onclick={() => stepRecord(1)}
          >
            <ChevronRight size={15} strokeWidth={1.9} />
          </button>
        </div>

        {#if hasSource && recordCount > 0}
          <span class="filename-pill" dir="auto" title={previewFilenamePill}>{previewFilenamePill}</span>
        {/if}
      </div>

      {#if previewWarnings.length > 0}
        <div class="warnings-banner" role="status">
          <TriangleAlert size={14} strokeWidth={2} aria-hidden="true" />
          <div class="warnings-list">
            {#each previewWarnings as warning, index (index)}
              <span dir="auto">{warning}</span>
            {/each}
          </div>
        </div>
      {/if}

      <div class="preview-stage">
        {#if previewError || (inspectError && hasSource)}
          <div class="preview-empty">
            <TriangleAlert size={20} strokeWidth={1.75} aria-hidden="true" />
            <p class="error" role="alert" dir="auto">{previewError || inspectError}</p>
          </div>
        {:else if !hasSource}
          <div class="preview-empty">
            <FileSpreadsheet size={24} strokeWidth={1.5} aria-hidden="true" />
            <strong>Choose a data source</strong>
            <p>Select a vault spreadsheet or Excel/CSV file on the left to preview merged records.</p>
          </div>
        {:else if inspecting && !preview}
          <div class="preview-empty">
            <LoaderCircle size={20} strokeWidth={1.75} class="spin" />
            <p>Loading records…</p>
          </div>
        {:else if recordCount === 0}
          <div class="preview-empty">
            <strong>No matching records</strong>
            <p>Check the selected sheet tab, header row, or filter settings.</p>
          </div>
        {:else if preview}
          <iframe
            class="preview-frame"
            class:dimmed={previewing}
            title="Merged record preview"
            sandbox=""
            srcdoc={preview.html}
          ></iframe>
        {:else}
          <div class="preview-empty">
            <LoaderCircle size={20} strokeWidth={1.75} class="spin" />
            <p>Rendering preview…</p>
          </div>
        {/if}
      </div>
    </div>
  </div>

  {#if !modal}
    <footer class="standalone-footer">
      {@render footerSnippet()}
    </footer>
  {/if}
</div>

<style>
  .mail-merge {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    container-type: inline-size;
    container-name: merge-modal;
    background: var(--elevated);
    color: var(--ink);
  }

  .merge-body {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: grid;
    grid-template-columns: minmax(320px, 410px) minmax(0, 1fr);
  }

  .setup-pane {
    min-inline-size: 0;
    min-block-size: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    border-inline-end: 1px solid var(--line);
    background: var(--chrome);
  }

  .setup-inner {
    display: flex;
    flex-direction: column;
    gap: 18px;
    padding: 16px 18px 22px;
  }

  .section {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .section-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .section-head h3 {
    margin: 0;
    font-size: var(--fs-12);
    font-weight: 600;
    letter-spacing: 0.01em;
    color: var(--muted);
    text-transform: uppercase;
  }

  .count-pill,
  .busy-badge {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 7px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 550;
    font-variant-numeric: tabular-nums;
  }

  .segmented {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 3px;
    padding: 3px;
    border-radius: var(--r-control);
    background: var(--surface);
  }

  .seg-btn {
    min-block-size: 28px;
    padding: 3px 8px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }

  .seg-btn:hover:not(:disabled) {
    color: var(--ink);
    background: var(--hover);
  }

  .seg-btn[aria-pressed='true'] {
    background: var(--elevated);
    color: var(--ink);
    box-shadow: var(--raise-1);
    font-weight: 600;
  }

  .field-group {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-inline-size: 0;
  }

  .field-group label {
    font-size: var(--fs-12);
    font-weight: 500;
    color: var(--muted);
  }

  .field-group select,
  .field-group input {
    inline-size: 100%;
    min-inline-size: 0;
    min-block-size: var(--h-control);
    padding: 4px 9px;
    border: 1px solid var(--bezel);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--ink);
    font-size: var(--fs-13);
  }

  .field-group select:focus-visible,
  .field-group input:focus-visible {
    outline: none;
    background: var(--accent-tint);
  }

  .inline-grid {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    gap: 10px;
  }

  .header-row-field input {
    font-variant-numeric: tabular-nums;
  }

  .file-picker-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
  }

  .file-pill {
    flex: 1 1 120px;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 4px 9px;
    border-radius: var(--r-control);
    background: var(--paper);
    border: 1px solid var(--line);
    font-size: var(--fs-12);
    color: var(--ink);
  }

  .note {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
  }

  .empty-callout {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 12px;
    border-radius: var(--r-card);
    border: 1px solid var(--line);
    background: var(--paper);
    color: var(--muted);
  }

  .empty-callout :global(svg) {
    flex: none;
    margin-block-start: 2px;
    color: var(--accent);
  }

  .callout-copy {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-inline-size: 0;
  }

  .callout-copy strong {
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
  }

  .callout-copy p {
    margin: 0;
    font-size: var(--fs-12);
    line-height: 1.5;
  }

  .callout-copy code {
    padding: 1px 4px;
    border-radius: 4px;
    background: var(--surface);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    color: var(--ink);
  }

  .mapping-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .mapping-row {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 9px 10px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--paper);
  }

  .mapping-meta {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-inline-size: 0;
  }

  .field-title-line {
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
  }

  .field-token {
    flex: 0 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--mono-font);
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }

  .format-tag {
    flex: none;
    padding: 1px 5px;
    border-radius: 4px;
    background: var(--surface);
    color: var(--muted);
    font-family: var(--mono-font);
    font-size: 10.5px;
  }

  .status-badge {
    flex: none;
    margin-inline-start: auto;
    padding: 1px 7px;
    border-radius: var(--r-chip);
    font-size: var(--fs-11);
    font-weight: 600;
    background: var(--surface);
    color: var(--muted);
  }

  .status-badge[data-status='matched'] {
    background: var(--success-tint);
    color: var(--success);
  }

  .status-badge[data-status='mapped'] {
    background: var(--accent-tint);
    color: var(--accent);
  }

  .status-badge[data-status='unmapped'] {
    background: var(--warning-tint);
    color: var(--warning);
  }

  .sample-value {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-12);
    color: var(--muted);
  }

  .sample-value.muted {
    color: var(--quiet);
  }

  .column-select {
    inline-size: 100%;
    min-block-size: var(--h-compact);
    padding: 3px 8px;
    border: 1px solid var(--bezel);
    border-radius: 7px;
    background: var(--chrome);
    color: var(--ink);
    font-size: var(--fs-12);
  }

  .column-select:focus-visible {
    outline: none;
    background: var(--accent-tint);
  }

  .filename-preview {
    margin: 2px 0 0;
    display: flex;
    align-items: baseline;
    gap: 6px;
    min-inline-size: 0;
    font-size: var(--fs-12);
    color: var(--muted);
  }

  .filename-preview code {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 1px 6px;
    border-radius: 5px;
    background: var(--surface);
    color: var(--ink);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
  }

  .advanced-block {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding-block-start: 2px;
  }

  .advanced-toggle {
    align-self: flex-start;
    justify-content: flex-start;
    min-block-size: var(--h-compact);
    padding: 2px 6px;
    margin-inline-start: -6px;
    font-size: var(--fs-12);
    font-weight: 550;
    color: var(--muted);
  }

  .advanced-toggle:hover:not(:disabled) {
    color: var(--ink);
  }

  .advanced-panel {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--paper);
  }

  .checkbox-row {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: var(--fs-12);
    color: var(--ink);
    cursor: default;
  }

  .checkbox-row input {
    flex: none;
    accent-color: var(--accent-solid);
  }

  /* Right column: Live Merged Preview */
  .preview-pane {
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    background: var(--frame);
  }

  .preview-bar {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    min-block-size: 44px;
    padding: 6px 14px;
    border-block-end: 1px solid var(--line);
    background: var(--elevated);
  }

  .stepper {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex: none;
  }

  .record-counter {
    min-inline-size: 96px;
    text-align: center;
    font-size: var(--fs-12);
    font-weight: 550;
    font-variant-numeric: tabular-nums;
    color: var(--ink);
  }

  .filename-pill {
    flex: 0 1 auto;
    min-inline-size: 0;
    max-inline-size: 55%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 2px 9px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
  }

  .warnings-banner {
    flex: none;
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 8px 14px;
    border-block-end: 1px solid color-mix(in srgb, var(--warning) 24%, var(--line));
    background: var(--warning-tint);
    color: color-mix(in srgb, var(--warning) 85%, var(--ink));
    font-size: var(--fs-12);
  }

  .warnings-banner :global(svg) {
    flex: none;
    margin-block-start: 2px;
    color: var(--warning);
  }

  .warnings-list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-inline-size: 0;
  }

  .preview-stage {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    padding: 16px;
    overflow: hidden;
  }

  .preview-frame {
    flex: 1 1 auto;
    inline-size: 100%;
    block-size: 100%;
    min-block-size: 240px;
    border: 0;
    border-radius: var(--r-paper);
    background: #fff;
    box-shadow: var(--paper-shadow);
    transition: opacity 120ms var(--ease);
  }

  .preview-frame.dimmed {
    opacity: 0.65;
  }

  .preview-empty {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    padding: 24px;
    text-align: center;
    color: var(--muted);
  }

  .preview-empty strong {
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
  }

  .preview-empty p {
    margin: 0;
    max-inline-size: 320px;
    font-size: var(--fs-12);
    line-height: 1.5;
  }

  /* Footer content */
  .footer-start {
    flex: 1 1 220px;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .progress-wrap {
    display: flex;
    align-items: center;
    gap: 10px;
    min-inline-size: 0;
    inline-size: 100%;
    max-inline-size: 340px;
  }

  .progress-text {
    flex: none;
    font-size: var(--fs-12);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
    color: var(--ink);
  }

  .progress-wrap progress {
    flex: 1 1 auto;
    min-inline-size: 80px;
    block-size: 5px;
    accent-color: var(--accent-solid);
  }

  .export-success-block {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-inline-size: 0;
  }

  .export-success {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    min-inline-size: 0;
    font-size: var(--fs-12);
    color: var(--ink);
  }

  .success-icon {
    display: inline-grid;
    place-items: center;
    flex: none;
    inline-size: 20px;
    block-size: 20px;
    border-radius: var(--r-chip);
    background: var(--success-tint);
    color: var(--success);
  }

  .success-summary {
    flex: 0 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 500;
  }

  .success-actions {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
  }

  .footer-hint {
    font-size: var(--fs-12);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }

  .footer-error {
    margin: 0;
    font-size: var(--fs-12);
    color: var(--danger);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .standalone-footer {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 8px;
    min-block-size: 56px;
    padding: 12px 20px;
    border-block-start: 1px solid var(--line);
    background: color-mix(in srgb, var(--chrome) 65%, var(--elevated));
  }

  :global(.spin) {
    animation: mm-spin 0.9s linear infinite;
  }

  @keyframes mm-spin {
    to { transform: rotate(360deg); }
  }

  @media (prefers-reduced-motion: reduce) {
    :global(.spin) { animation: none; }
    .preview-frame { transition: none; }
  }

  @container merge-modal (max-width: 780px) {
    .merge-body {
      display: flex;
      flex-direction: column;
      overflow-y: auto;
    }

    .setup-pane {
      flex: none;
      overflow: visible;
      border-inline-end: 0;
      border-block-end: 1px solid var(--line);
    }

    .preview-pane {
      flex: 1 0 auto;
    }

    .preview-stage {
      min-block-size: 360px;
    }
  }
</style>
