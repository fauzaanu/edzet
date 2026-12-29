<script module lang="ts">
  export type DiffLine = { kind: 'same' | 'add' | 'del'; text: string }
  export type DiffRow = DiffLine | { kind: 'skip'; count: number }

  const maxCells = 4_000_000

  /**
   * Line diff from `base` to `target` (LCS after trimming the shared prefix and
   * suffix). Very large edits fall back to "all removed, all added".
   */
  export function lineDiff(base: string, target: string): DiffLine[] {
    const a = base.replace(/\r\n?/g, '\n').split('\n')
    const b = target.replace(/\r\n?/g, '\n').split('\n')
    let start = 0
    while (start < a.length && start < b.length && a[start] === b[start]) start++
    let endA = a.length
    let endB = b.length
    while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) { endA--; endB-- }
    const head = a.slice(0, start).map(text => ({ kind: 'same', text }) as DiffLine)
    const tail = a.slice(endA).map(text => ({ kind: 'same', text }) as DiffLine)
    const midA = a.slice(start, endA)
    const midB = b.slice(start, endB)
    const n = midA.length
    const m = midB.length
    if (!n || !m || (n + 1) * (m + 1) > maxCells) {
      return [...head, ...midA.map(text => ({ kind: 'del', text }) as DiffLine),
        ...midB.map(text => ({ kind: 'add', text }) as DiffLine), ...tail]
    }
    const width = m + 1
    const table = new Uint32Array((n + 1) * width)
    for (let i = n - 1; i >= 0; i--) {
      for (let j = m - 1; j >= 0; j--) {
        table[i * width + j] = midA[i] === midB[j]
          ? table[(i + 1) * width + j + 1] + 1
          : Math.max(table[(i + 1) * width + j], table[i * width + j + 1])
      }
    }
    const middle: DiffLine[] = []
    let i = 0
    let j = 0
    while (i < n && j < m) {
      if (midA[i] === midB[j]) { middle.push({ kind: 'same', text: midA[i] }); i++; j++ }
      else if (table[(i + 1) * width + j] >= table[i * width + j + 1]) middle.push({ kind: 'del', text: midA[i++] })
      else middle.push({ kind: 'add', text: midB[j++] })
    }
    while (i < n) middle.push({ kind: 'del', text: midA[i++] })
    while (j < m) middle.push({ kind: 'add', text: midB[j++] })
    return [...head, ...middle, ...tail]
  }

  /** Folds long unchanged runs down to `context` lines around each change. */
  export function foldDiff(lines: DiffLine[], context = 2): DiffRow[] {
    const rows: DiffRow[] = []
    let run: DiffLine[] = []
    const flush = (atStart: boolean, atEnd: boolean) => {
      const keepHead = atStart ? 0 : context
      const keepTail = atEnd ? 0 : context
      if (run.length > keepHead + keepTail + 1) {
        rows.push(...run.slice(0, keepHead), { kind: 'skip', count: run.length - keepHead - keepTail },
          ...run.slice(run.length - keepTail))
      } else rows.push(...run)
      run = []
    }
    let seenChange = false
    for (const line of lines) {
      if (line.kind === 'same') { run.push(line); continue }
      flush(!seenChange, false)
      seenChange = true
      rows.push(line)
    }
    flush(!seenChange, true)
    return seenChange ? rows : []
  }

  /** 0-based column index to spreadsheet column letters (`0 -> A`, `26 -> AA`). */
  export function columnLetters(index: number): string {
    let n = index
    let out = ''
    while (n >= 0) {
      out = String.fromCharCode(65 + (n % 26)) + out
      n = Math.floor(n / 26) - 1
    }
    return out
  }
</script>

<script lang="ts">
  import {
    ArrowRight, FileSpreadsheet, Info, Layers, LayoutGrid, Presentation, Sparkles, StickyNote, Wrench,
  } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import { t, uiLanguage } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import {
    DocumentKind,
    type CanvasPreview,
    type DesignPreview,
    type DocumentSnapshot,
    type RevisionDiff,
    type RevisionPreview,
    type RevisionSummary,
  } from '../api/workspace'
  import { writing } from '../api/writing'
  import type { HarnessId } from '../ai/providers'
  import { mathEngineVersion, onMathEngineReady } from '../docmodel/math'
  import MarkdownContent from '../MarkdownContent.svelte'
  import ProviderIcon from './ProviderIcon.svelte'
  import SlideView from '../presentations/SlideView.svelte'
  import { parse as parseDeck, slideTitle as deckSlideTitle, type Deck } from '../presentations/deck'
  import { buildStaticCanvasPreview, buildStaticDesignPreview, buildStaticWorkbookPreview } from '../history/staticPreview'
  import { compactModelName, revisionBadge } from '../history/timeline'
  import { editor } from '../stores/editor.svelte'
  import type { HistoryPreviewTurn } from '../stores/historyPreview.svelte'
  import { previewing, revisionDate, revisionSource } from '../popovers/HistoryOptions.svelte'

  let {
    snapshot,
    documentId,
    fromRevisionId,
    toRevisionId = '',
    initialTab = 'preview',
    revision,
    turn,
    current,
    compare = true,
    snapshotLabel = 'Snapshot',
    currentLabel = 'Current',
    preloadedPreview,
    preloadedDiff,
    preloadedDeckBody,
    onready,
    onerror,
  }: {
    /** Static snapshot mode (used by Conflict review). */
    snapshot?: Pick<DocumentSnapshot, 'title' | 'body'> & Partial<Pick<DocumentSnapshot, 'kind' | 'direction' | 'layout'>>
    /** Mode-aware revision mode: document id + revision ids to preview & diff. */
    documentId?: string
    fromRevisionId?: string
    /** Empty string compares against the live document; non-empty compares two revisions (e.g. AI turn). */
    toRevisionId?: string
    initialTab?: 'preview' | 'changes'
    /** Revision metadata for the meta line. */
    revision?: Partial<RevisionSummary> & Pick<RevisionSummary, 'version' | 'createdAt' | 'source' | 'documentId'>
    /** AI turn metadata when inspecting an AI turn (`ai_before` -> `ai_after`). */
    turn?: HistoryPreviewTurn
    /** Text to compare with in static snapshot mode. Defaults to the open document's body. */
    current?: string
    /** Show the Preview / Changes switch. */
    compare?: boolean
    snapshotLabel?: string
    currentLabel?: string
    /** Preloaded data for headless verification and tests. */
    preloadedPreview?: RevisionPreview
    preloadedDiff?: RevisionDiff
    preloadedDeckBody?: string
    onready?: (ready: boolean) => void
    onerror?: (message: string) => void
  } = $props()

  const id = $props.id()
  let view = $state<'preview' | 'changes'>(untrack(() => initialTab))
  let loading = $state(false)
  let loadError = $state('')
  let previewData = $state.raw<RevisionPreview | null>(untrack(() => preloadedPreview ?? null))
  let diffData = $state.raw<RevisionDiff | null>(untrack(() => preloadedDiff ?? null))
  let parsedDeck = $state.raw<Deck | null>(null)
  let selectedSlide = $state(0)
  let selectedSheet = $state(0)
  let slideStageWidth = $state(640)
  let mathVersion = $state(mathEngineVersion())
  let requestSeq = 0

  $effect(() => {
    mathVersion = mathEngineVersion()
    return onMathEngineReady(() => {
      mathVersion = mathEngineVersion()
    })
  })

  const isRevisionMode = $derived(Boolean(fromRevisionId || preloadedPreview || preloadedDiff))

  function tryParseDeck(body: string | undefined): Deck | null {
    if (!body?.trim()) return null
    try {
      const deck = parseDeck(body)
      return deck.slides.length ? deck : null
    } catch {
      return null
    }
  }

  $effect(() => {
    const revId = fromRevisionId
    const docId = documentId
    const toId = toRevisionId
    const prePreview = preloadedPreview
    const preDiff = preloadedDiff
    const preBody = preloadedDeckBody

    if (prePreview || preDiff) {
      previewData = prePreview ?? null
      diffData = preDiff ?? null
      parsedDeck = tryParseDeck(preBody ?? prePreview?.body)
      selectedSlide = 0
      selectedSheet = 0
      loading = false
      loadError = ''
      onready?.(true)
      return
    }

    if (!revId) {
      onready?.(true)
      return
    }

    const seq = ++requestSeq
    loading = true
    loadError = ''
    previewData = null
    diffData = null
    parsedDeck = null
    selectedSlide = 0
    selectedSheet = 0
    onready?.(false)

    void (async () => {
      try {
        const [prev, diff] = await Promise.all([
          writing.PreviewRevision(revId),
          compare && docId ? writing.CompareRevisions(docId, revId, toId) : Promise.resolve(null),
        ])
        if (seq !== requestSeq) return
        previewData = prev
        diffData = diff

        if (prev.kind === DocumentKind.DocumentPresentation) {
          if (prev.body) {
            parsedDeck = tryParseDeck(prev.body)
          } else {
            try {
              const full = await writing.GetRevision(revId)
              if (seq !== requestSeq) return
              parsedDeck = tryParseDeck(full.snapshot?.body)
            } catch {
              // Fall back cleanly to structured `preview.deck.slides`.
              parsedDeck = null
            }
          }
        }
        loading = false
        onready?.(true)
      } catch (cause) {
        if (seq !== requestSeq) return
        const msg = errorMessage(cause)
        loadError = msg
        loading = false
        onerror?.(msg)
      }
    })()
  })

  // Metadata line for single-revision mode.
  const meta = $derived(
    previewData?.revision
    ?? revision
    ?? (compare && current === undefined && !isRevisionMode && previewing.revision
      && previewing.revision.documentId === editor.draft?.document.id ? previewing.revision : undefined)
  )
  const metaBadge = $derived(meta ? revisionBadge({ kind: meta.kind ?? ('' as any), source: meta.source }) : null)

  // Resolved document kind (supports both revision mode and static Conflict snapshots).
  const docKind = $derived<DocumentKind | string>(
    previewData?.kind ?? diffData?.kind ?? snapshot?.kind ?? DocumentKind.DocumentNote
  )
  const isSlides = $derived(docKind === DocumentKind.DocumentPresentation)
  const isSheets = $derived(docKind === DocumentKind.DocumentSpreadsheet)
  const isCanvas = $derived(docKind === DocumentKind.DocumentCanvas)
  const isDesign = $derived(docKind === DocumentKind.DocumentDesign)

  // Docs preview content (supports both revision mode and static snapshot mode).
  const docTitle = $derived(previewData?.title ?? snapshot?.title ?? '')
  const docBody = $derived(previewData?.body ?? snapshot?.body ?? '')
  const docLayout = $derived(previewData?.layout ?? snapshot?.layout ?? null)
  const rawDir = $derived(previewData?.direction ?? snapshot?.direction)
  const docDirection = $derived<'rtl' | 'ltr' | 'auto'>(rawDir === 'rtl' || rawDir === 'ltr' ? rawDir : 'auto')

  // Docs diff rows.
  const docDiffFrom = $derived(isRevisionMode ? (diffData?.doc?.fromBody ?? '') : (current ?? editor.draft?.document.body ?? ''))
  const docDiffTo = $derived(isRevisionMode ? (diffData?.doc?.toBody ?? '') : (snapshot?.body ?? ''))
  const docRows = $derived(
    compare && view === 'changes' && !isSlides && !isSheets && !isCanvas && !isDesign
      ? foldDiff(lineDiff(docDiffFrom, docDiffTo))
      : [],
  )
  const docCounts = $derived.by(() => {
    if (isRevisionMode && diffData?.doc) {
      return { added: diffData.doc.addedLines, removed: diffData.doc.removedLines }
    }
    let added = 0
    let removed = 0
    for (const row of docRows) {
      if (row.kind === 'add') added++
      else if (row.kind === 'del') removed++
    }
    return { added, removed }
  })

  const metaChanges = $derived.by(() => {
    if (!diffData) return []
    const items: string[] = []
    if (diffData.titleChanged) items.push(`Title: “${diffData.fromTitle || t('untitled')}” → “${diffData.toTitle || t('untitled')}”`)
    if (diffData.layoutChanged) items.push('Page layout changed')
    if (diffData.cssChanged) items.push('Design CSS changed')
    if (diffData.directionChanged) items.push('Text direction changed')
    return items
  })

  // Slides preview state (supports both revision mode and static snapshot mode).
  const activeDeck = $derived(parsedDeck ?? (isSlides && !isRevisionMode ? tryParseDeck(snapshot?.body) : null))
  const activeSlide = $derived(activeDeck?.slides[Math.min(selectedSlide, Math.max(0, (activeDeck?.slides.length ?? 1) - 1))])
  const slideCards = $derived(previewData?.deck?.slides ?? [])
  const slideWidth = $derived(Math.max(240, Math.min(500, slideStageWidth - 2)))

  // Slides diff helpers.
  const slideDiff = $derived(diffData?.slides ?? null)
  const changedSlides = $derived((slideDiff?.slides ?? []).filter(s => s.status !== 'unchanged'))
  const unchangedSlideCount = $derived(slideDiff?.unchangedCount ?? 0)

  // Sheets preview state (supports both revision mode and static snapshot mode).
  const staticWorkbook = $derived(isSheets && !isRevisionMode ? buildStaticWorkbookPreview(snapshot?.body) : null)
  const previewSheets = $derived(previewData?.workbook?.sheets ?? staticWorkbook?.sheets ?? [])
  const activePreviewSheet = $derived(previewSheets[Math.min(selectedSheet, Math.max(0, previewSheets.length - 1))])
  const previewSheetColCount = $derived.by(() => {
    const rows = activePreviewSheet?.previewRows ?? []
    let max = 0
    for (const row of rows) if (row && row.length > max) max = row.length
    return Math.max(max, Math.min(activePreviewSheet?.colCount ?? 0, 26))
  })

  // Sheets diff helpers.
  const sheetDiff = $derived(diffData?.spreadsheet ?? null)
  const changedSheets = $derived((sheetDiff?.sheets ?? []).filter(s => s.status !== 'unchanged'))

  // Design preview state (supports both revision mode and static snapshot mode).
  const designPreview = $derived<DesignPreview | null>(
    previewData?.design ?? (isDesign && !isRevisionMode ? buildStaticDesignPreview(snapshot?.body) : null),
  )

  // Canvas preview & diff state (supports both revision mode and static snapshot mode).
  const canvasPreview = $derived<CanvasPreview | null>(
    previewData?.canvas ?? (isCanvas && !isRevisionMode ? buildStaticCanvasPreview(snapshot?.body) : null),
  )
  const canvasTypeEntries = $derived.by(() => {
    const counts = canvasPreview?.countsByType
    if (!counts) return [] as Array<[string, number]>
    return Object.entries(counts)
      .filter((entry): entry is [string, number] => typeof entry[1] === 'number' && entry[1] > 0)
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
  })
  const canvasDiff = $derived(diffData?.canvas ?? null)
  const canvasDiffItems = $derived(canvasDiff?.items ?? [])

  function slideStatusLabel(status: string): string {
    switch (status) {
      case 'added': return 'Added'
      case 'removed': return 'Removed'
      case 'modified': return 'Modified'
      case 'reordered': return 'Reordered'
      case 'renamed': return 'Renamed'
      default: return 'Unchanged'
    }
  }

  function cellKindLabel(kind: string): string {
    switch (kind) {
      case 'formula': return 'Formula'
      case 'cleared': return 'Cleared'
      default: return 'Value'
    }
  }

  const addLegendLabel = $derived(
    turn ? 'added' : isRevisionMode ? (toRevisionId ? 'added' : 'added since snapshot') : snapshotLabel + ' only'
  )
  const delLegendLabel = $derived(
    turn ? 'removed' : isRevisionMode ? (toRevisionId ? 'removed' : 'removed since snapshot') : currentLabel + ' only'
  )
</script>

<div class="snapshot-preview" lang="en" dir="ltr">
  {#if turn}
    <div class="turn-banner">
      <div class="turn-banner-head">
        <span class="turn-banner-actor">
          {#if turn.harness}
            <ProviderIcon provider={turn.harness as HarnessId} size={15} />
          {:else}
            <Sparkles size={14} strokeWidth={1.85} aria-hidden="true" />
          {/if}
          <strong>{compactModelName(turn.model, turn.harness)}</strong>
        </span>
        {#if turn.createdAt}
          <span class="turn-banner-time">{revisionDate(turn.createdAt, uiLanguage)}</span>
        {/if}
        {#if turn.subagentCount && turn.subagentCount > 0}
          <span class="meta-pill accent">+{turn.subagentCount} sub-agent{turn.subagentCount === 1 ? '' : 's'}</span>
        {/if}
      </div>
      {#if turn.summary}
        <p class="turn-banner-summary" dir="auto">{turn.summary}</p>
      {/if}
      {#if turn.tools?.length}
        <div class="turn-banner-tools">
          <Wrench size={11} strokeWidth={1.9} aria-hidden="true" />
          {#each turn.tools as tool (tool)}
            <code class="tool-tag">{tool}</code>
          {/each}
        </div>
      {/if}
    </div>
  {/if}

  {#if meta || compare}
    <div class="preview-bar">
      {#if meta && !turn}
        <p class="snapshot-meta">
          <span>{t('version')} {meta.version}</span>
          <span aria-hidden="true">·</span>
          <span>{revisionDate(meta.createdAt, uiLanguage)}</span>
          {#if metaBadge}
            <span class={['meta-pill', metaBadge.tone]}>{metaBadge.label}</span>
          {:else}
            <span>· {revisionSource(meta.source).label}</span>
          {/if}
        </p>
      {:else if turn}
        <p class="snapshot-meta">
          {view === 'changes' ? 'Before turn → After turn' : 'State before this AI turn'}
        </p>
      {/if}
      {#if compare}
        <div class="segmented" role="tablist" aria-label="Snapshot view">
          <button type="button" role="tab" id={id + '-preview'} aria-selected={view === 'preview'} aria-controls={id + '-panel'}
            onclick={() => { view = 'preview' }}>Preview</button>
          <button type="button" role="tab" id={id + '-changes'} aria-selected={view === 'changes'} aria-controls={id + '-panel'}
            title={turn ? 'Compare before and after this AI turn' : 'Compare with ' + currentLabel.toLowerCase()}
            onclick={() => { view = 'changes' }}>Changes</button>
        </div>
      {/if}
    </div>
  {/if}

  {#if loading}
    <div class="snapshot-sheet loading-box" role="status">
      <p class="empty">{t('loadingHistory')}</p>
    </div>
  {:else if loadError}
    <div class="snapshot-sheet loading-box" role="alert">
      <p class="error">{loadError}</p>
    </div>
  {:else}
    <div
      class="snapshot-sheet"
      class:mode-slides={isSlides}
      class:mode-sheets={isSheets}
      class:mode-canvas={isCanvas}
      id={id + '-panel'}
      role={compare ? 'tabpanel' : undefined}
      aria-labelledby={compare ? id + (view === 'preview' ? '-preview' : '-changes') : undefined}
    >
      {#if view === 'preview' || !compare}
        <!-- ======================== PREVIEW TAB ======================== -->
        {#if designPreview}
          {@const art = designPreview}
          <h3 class="sheet-title" dir="auto">{docTitle || t('untitled')}</h3>
          <p>{art.corrupt ? 'Unreadable design' : art.width+' × '+art.height+' · '+art.layerCount+' layers'}</p>
          {#if art.text}<p dir="auto" style="white-space:pre-wrap">{art.text}</p>{/if}
        {:else if isCanvas}
          {#if canvasPreview}
            <div class="canvas-preview-head">
              <span class="deck-meta-chip">
                <LayoutGrid size={13} strokeWidth={1.8} aria-hidden="true" />
                Canvas
              </span>
              {#if canvasPreview.readOnly}
                <span class="meta-pill warning">Read-only</span>
              {/if}
              <span class="deck-meta-count">
                {canvasPreview.objectCount} {canvasPreview.objectCount === 1 ? 'object' : 'objects'}
              </span>
            </div>
            {#if canvasPreview.corrupt}
              <p class="truncation-note" role="alert">
                <Info size={13} strokeWidth={1.8} aria-hidden="true" />
                Unreadable canvas data in this revision.
              </p>
            {:else if canvasPreview.readOnly && canvasPreview.readOnlyReason}
              <p class="truncation-note">
                <Info size={13} strokeWidth={1.8} aria-hidden="true" />
                {canvasPreview.readOnlyReason}
              </p>
            {/if}
            {#if canvasTypeEntries.length}
              <div class="canvas-type-chips" aria-label="Canvas objects by type">
                {#each canvasTypeEntries as [kind, count] (kind)}
                  <span class="meta-pill neutral">{count} {kind}</span>
                {/each}
              </div>
            {/if}
            {#if canvasPreview.samples?.length}
              <ul class="canvas-sample-list" aria-label="Canvas items">
                {#each canvasPreview.samples as sampleText, idx (idx)}
                  <li class="canvas-sample-item" dir="auto">{sampleText}</li>
                {/each}
              </ul>
            {:else if canvasPreview.objectCount === 0 && !canvasPreview.corrupt}
              <p class="empty">Empty canvas.</p>
            {/if}
          {:else}
            <p class="empty">Empty canvas.</p>
          {/if}
        {:else if isSlides}
          {#if activeDeck && activeSlide}
            <div class="deck-preview-head">
              <span class="deck-meta-chip">
                <Presentation size={13} strokeWidth={1.8} aria-hidden="true" />
                {previewData?.deck?.themeName || activeDeck.settings.theme.name || 'Presentation'}
              </span>
              <span class="deck-meta-chip">{activeDeck.settings.size || '16:9'}</span>
              <span class="deck-meta-count">Slide {selectedSlide + 1} of {activeDeck.slides.length}</span>
            </div>
            <div class="slide-stage" bind:clientWidth={slideStageWidth}>
              <div class="slide-frame">
                <SlideView
                  deck={activeDeck}
                  slide={activeSlide}
                  width={slideWidth}
                  label={'Slide ' + (selectedSlide + 1) + ': ' + (deckSlideTitle(activeSlide) || 'Untitled')}
                />
              </div>
            </div>
            {#if activeDeck.slides.length > 1}
              <div class="slide-strip" role="listbox" aria-label="Slides">
                {#each activeDeck.slides as slide, idx (slide.id || idx)}
                  {@const label = deckSlideTitle(slide) || `Slide ${idx + 1}`}
                  <button type="button" class="slide-tab" role="option" aria-selected={selectedSlide === idx}
                    onclick={() => { selectedSlide = idx }}>
                    <span class="slide-tab-num">{idx + 1}</span>
                    <span class="slide-tab-title" dir="auto">{label}</span>
                  </button>
                {/each}
              </div>
            {/if}
            {#if activeSlide.notes?.trim()}
              <div class="slide-notes">
                <span class="notes-label"><StickyNote size={12} strokeWidth={1.8} aria-hidden="true" />Speaker notes</span>
                <p dir="auto">{activeSlide.notes}</p>
              </div>
            {/if}
          {:else if slideCards.length}
            <div class="deck-preview-head">
              <span class="deck-meta-chip">
                <Presentation size={13} strokeWidth={1.8} aria-hidden="true" />
                {previewData?.deck?.themeName || 'Presentation'}
              </span>
              <span class="deck-meta-count">{slideCards.length} {slideCards.length === 1 ? 'slide' : 'slides'}</span>
            </div>
            <div class="slide-fallback-list">
              {#each slideCards as slide (slide.index)}
                <article class="slide-fallback-card">
                  <header class="slide-fallback-head">
                    <span class="slide-tab-num">{slide.index + 1}</span>
                    <strong dir="auto">{slide.title || `Slide ${slide.index + 1}`}</strong>
                    {#if slide.layout}<span class="meta-pill neutral">{slide.layout}</span>{/if}
                  </header>
                  {#if slide.text}<p class="slide-fallback-text" dir="auto">{slide.text}</p>{/if}
                  {#if slide.notes}<p class="slide-fallback-notes" dir="auto">Notes: {slide.notes}</p>{/if}
                </article>
              {/each}
            </div>
          {:else}
            <p class="empty">Empty presentation.</p>
          {/if}

        {:else if isSheets}
          {#if previewSheets.length && activePreviewSheet}
            <div class="sheet-preview-bar">
              <div class="sheet-tabs" role="tablist" aria-label="Sheets">
                {#each previewSheets as sheet, idx (sheet.name + idx)}
                  <button type="button" role="tab" class="sheet-tab" aria-selected={selectedSheet === idx}
                    onclick={() => { selectedSheet = idx }}>
                    <FileSpreadsheet size={12} strokeWidth={1.8} aria-hidden="true" />
                    <span dir="auto">{sheet.name}</span>
                  </button>
                {/each}
              </div>
              <span class="sheet-dims">{activePreviewSheet.rowCount} × {activePreviewSheet.colCount}</span>
            </div>
            {#if activePreviewSheet.truncated}
              <p class="truncation-note">
                <Info size={13} strokeWidth={1.8} aria-hidden="true" />
                Showing first {activePreviewSheet.previewRows?.length ?? 0} rows × {previewSheetColCount} columns of {activePreviewSheet.rowCount} × {activePreviewSheet.colCount}.
              </p>
            {/if}
            {#if activePreviewSheet.previewRows?.length}
              <div class="sheet-table-scroll">
                <table class="sheet-preview-table" dir={activePreviewSheet.rtl ? 'rtl' : 'ltr'}>
                  <thead>
                    <tr>
                      <th class="row-num" aria-label="Row"></th>
                      {#each Array.from({ length: previewSheetColCount }, (_, c) => c) as col (col)}
                        <th scope="col">{columnLetters(col)}</th>
                      {/each}
                    </tr>
                  </thead>
                  <tbody>
                    {#each activePreviewSheet.previewRows as row, rIdx (rIdx)}
                      <tr>
                        <th class="row-num" scope="row">{rIdx + 1}</th>
                        {#each Array.from({ length: previewSheetColCount }, (_, c) => c) as col (col)}
                          <td dir="auto">{row?.[col] ?? ''}</td>
                        {/each}
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            {:else}
              <p class="empty">This sheet is empty.</p>
            {/if}
          {:else}
            <p class="empty">Empty workbook.</p>
          {/if}

        {:else}
          <h3 class="sheet-title" dir="auto">{docTitle || t('untitled')}</h3>
          {#if docBody?.trim()}
            <div class="sheet-body">
              {#key mathVersion}
                <MarkdownContent text={docBody} direction={docDirection} layout={docLayout} title={docTitle} />
              {/key}
            </div>
          {:else}
            <p class="empty">{t('emptyDocument')}</p>
          {/if}
        {/if}

      {:else}
        <!-- ======================== CHANGES TAB ======================== -->
        {#if metaChanges.length}
          <div class="meta-changes">
            {#each metaChanges as item (item)}
              <span class="meta-pill accent">{item}</span>
            {/each}
          </div>
        {/if}

        {#if diffData?.design}
          {#if diffData.design.artboardChanged}<p>Artboard changed</p>{/if}
          {#if diffData.design.contextChanged}<p>Context documents changed</p>{/if}
          {#each diffData.design.items ?? [] as layer}
            <p><bdi dir="auto">{layer.summary || layer.id}</bdi> · {layer.type} {layer.status}</p>
          {/each}
        {:else if isCanvas && canvasDiff}
          <div class="diff-legend wrap">
            {#if canvasDiff.addedCount > 0}<span class="legend add">+{canvasDiff.addedCount} added</span>{/if}
            {#if canvasDiff.modifiedCount > 0}<span class="legend accent">~{canvasDiff.modifiedCount} modified</span>{/if}
            {#if canvasDiff.removedCount > 0}<span class="legend del">−{canvasDiff.removedCount} removed</span>{/if}
            <span class="legend neutral">{canvasDiff.fromObjectCount} → {canvasDiff.toObjectCount} objects</span>
          </div>
          {#if canvasDiff.truncated}
            <p class="truncation-note">
              <Info size={13} strokeWidth={1.8} aria-hidden="true" />
              Showing first {canvasDiffItems.length} changed objects.
            </p>
          {/if}
          {#if !canvasDiffItems.length && !metaChanges.length}
            <p class="empty">No canvas changes.</p>
          {:else}
            <ul class="canvas-diff-list" aria-label="Canvas changes">
              {#each canvasDiffItems as item, idx ((item.id || '') + ':' + item.status + ':' + idx)}
                <li class="canvas-diff-row">
                  <span class={['status-pill', item.status]}>{slideStatusLabel(item.status)}</span>
                  <span class="meta-pill neutral">{item.type}</span>
                  <span class="canvas-diff-summary" dir="auto">{item.summary || item.id}</span>
                </li>
              {/each}
            </ul>
            {#if canvasDiff.unchangedCount > 0}
              <p class="unchanged-note">{canvasDiff.unchangedCount} unchanged {canvasDiff.unchangedCount === 1 ? 'object' : 'objects'}</p>
            {/if}
          {/if}
        {:else if isSlides && slideDiff}
          <div class="diff-legend wrap">
            {#if slideDiff.themeChanged}
              <span class="legend neutral">
                <Layers size={11} strokeWidth={1.9} aria-hidden="true" />
                Theme: {slideDiff.fromTheme || 'Default'} <ArrowRight size={10} /> {slideDiff.toTheme || 'Default'}
              </span>
            {/if}
            {#if slideDiff.addedCount > 0}<span class="legend add">+{slideDiff.addedCount} added</span>{/if}
            {#if slideDiff.modifiedCount > 0}<span class="legend accent">~{slideDiff.modifiedCount} modified</span>{/if}
            {#if slideDiff.removedCount > 0}<span class="legend del">−{slideDiff.removedCount} removed</span>{/if}
            {#if slideDiff.reorderedCount > 0}<span class="legend warn">↕{slideDiff.reorderedCount} reordered</span>{/if}
            <span class="legend neutral">{slideDiff.fromSlideCount} → {slideDiff.toSlideCount} slides</span>
          </div>

          {#if !changedSlides.length && !slideDiff.themeChanged && !metaChanges.length}
            <p class="empty">No slide changes.</p>
          {:else}
            <div class="slide-diff-list">
              {#each changedSlides as item, idx ((item.slideId || '') + ':' + item.status + ':' + idx)}
                {@const textDiffRows = item.status === 'modified' ? foldDiff(lineDiff(item.fromText ?? '', item.toText ?? ''), 1) : []}
                {@const notesDiffRows = item.notesChanged ? foldDiff(lineDiff(item.fromNotes ?? '', item.toNotes ?? ''), 1) : []}
                <article class={['slide-diff-card', item.status]}>
                  <header class="slide-diff-head">
                    <span class={['status-pill', item.status]}>{slideStatusLabel(item.status)}</span>
                    <span class="slide-diff-index">
                      {#if item.status === 'added'}
                        Slide {item.toIndex + 1}
                      {:else if item.status === 'removed'}
                        Slide {item.fromIndex + 1}
                      {:else if item.fromIndex !== item.toIndex}
                        Slide {item.fromIndex + 1} → {item.toIndex + 1}
                      {:else}
                        Slide {item.toIndex + 1}
                      {/if}
                    </span>
                    <strong class="slide-diff-title" dir="auto">{item.title || 'Untitled slide'}</strong>
                    {#if item.fromLayout && item.toLayout && item.fromLayout !== item.toLayout}
                      <span class="meta-pill neutral">{item.fromLayout} → {item.toLayout}</span>
                    {/if}
                  </header>

                  {#if item.status === 'added' && item.toText}
                    <div class="diff compact">
                      {#each item.toText.split('\n') as line, lIdx (lIdx)}
                        <div class="diff-line add" dir="auto"><span class="diff-mark">+</span><ins>{line || ' '}</ins></div>
                      {/each}
                    </div>
                  {:else if item.status === 'removed' && item.fromText}
                    <div class="diff compact">
                      {#each item.fromText.split('\n') as line, lIdx (lIdx)}
                        <div class="diff-line del" dir="auto"><span class="diff-mark">−</span><del>{line || ' '}</del></div>
                      {/each}
                    </div>
                  {:else if textDiffRows.length}
                    <div class="diff compact">
                      {#each textDiffRows as row, rIdx (rIdx)}
                        {#if row.kind === 'skip'}
                          <div class="diff-skip">{row.count} unchanged {row.count === 1 ? 'line' : 'lines'}</div>
                        {:else}
                          <div class={['diff-line', row.kind]} dir="auto">
                            <span class="diff-mark">{row.kind === 'add' ? '+' : row.kind === 'del' ? '−' : ''}</span>
                            {#if row.kind === 'del'}<del>{row.text || ' '}</del>{:else if row.kind === 'add'}<ins>{row.text || ' '}</ins>{:else}<span>{row.text || ' '}</span>{/if}
                          </div>
                        {/if}
                      {/each}
                    </div>
                  {/if}

                  {#if item.notesChanged}
                    <div class="notes-diff">
                      <span class="notes-label"><StickyNote size={11} strokeWidth={1.8} aria-hidden="true" />Speaker notes changed</span>
                      {#if notesDiffRows.length}
                        <div class="diff compact">
                          {#each notesDiffRows as row, nIdx (nIdx)}
                            {#if row.kind === 'skip'}
                              <div class="diff-skip">{row.count} unchanged</div>
                            {:else}
                              <div class={['diff-line', row.kind]} dir="auto">
                                <span class="diff-mark">{row.kind === 'add' ? '+' : row.kind === 'del' ? '−' : ''}</span>
                                {#if row.kind === 'del'}<del>{row.text || ' '}</del>{:else if row.kind === 'add'}<ins>{row.text || ' '}</ins>{:else}<span>{row.text || ' '}</span>{/if}
                              </div>
                            {/if}
                          {/each}
                        </div>
                      {/if}
                    </div>
                  {/if}
                </article>
              {/each}
            </div>
            {#if unchangedSlideCount > 0}
              <p class="unchanged-note">{unchangedSlideCount} unchanged {unchangedSlideCount === 1 ? 'slide' : 'slides'}</p>
            {/if}
          {/if}

        {:else if isSheets && sheetDiff}
          <div class="diff-legend wrap">
            {#if sheetDiff.totalChangedCharts}
              <span class="legend accent">{sheetDiff.totalChangedCharts} changed {sheetDiff.totalChangedCharts === 1 ? 'chart' : 'charts'}</span>
            {/if}
            {#if sheetDiff.totalChangedAnalyses}
              <span class="legend accent">{sheetDiff.totalChangedAnalyses} changed {sheetDiff.totalChangedAnalyses === 1 ? 'analysis' : 'analyses'}</span>
            {/if}
            {#if sheetDiff.totalChangedCells || (!sheetDiff.totalChangedCharts && !sheetDiff.totalChangedAnalyses)}
            <span class="legend accent">{sheetDiff.totalChangedCells} changed {sheetDiff.totalChangedCells === 1 ? 'cell' : 'cells'}</span>
            {/if}
            {#each sheetDiff.sheetsAdded ?? [] as name (name)}
              <span class="legend add">+ Sheet: {name}</span>
            {/each}
            {#each sheetDiff.sheetsRemoved ?? [] as name (name)}
              <span class="legend del">− Sheet: {name}</span>
            {/each}
            {#each sheetDiff.sheetsRenamed ?? [] as rename (rename.from + rename.to)}
              <span class="legend warn">Renamed: {rename.from} → {rename.to}</span>
            {/each}
          </div>

          {#if !changedSheets.length && !metaChanges.length}
            <p class="empty">No spreadsheet changes.</p>
          {:else}
            <div class="sheet-diff-sections">
              {#each changedSheets as sheet (sheet.name + sheet.status)}
                <section class="sheet-diff-section">
                  <header class="sheet-diff-head">
                    <span class="sheet-diff-name">
                      <FileSpreadsheet size={13} strokeWidth={1.8} aria-hidden="true" />
                      <strong dir="auto">{sheet.name}</strong>
                      {#if sheet.previousName && sheet.previousName !== sheet.name}
                        <span class="renamed-from">(was {sheet.previousName})</span>
                      {/if}
                    </span>
                    <span class={['status-pill', sheet.status]}>{slideStatusLabel(sheet.status)}</span>
                    <span class="sheet-diff-count">
                      {#if sheet.changedAnalyses}
                        {sheet.changedAnalyses} {sheet.changedAnalyses === 1 ? 'analysis' : 'analyses'}{sheet.changedCharts || sheet.changedCells ? ' · ' : ''}
                      {/if}
                      {#if sheet.changedCharts}
                        {sheet.changedCharts} {sheet.changedCharts === 1 ? 'chart' : 'charts'}{sheet.changedCells ? ' · ' : ''}
                      {/if}
                      {#if sheet.changedCells || (!sheet.changedCharts && !sheet.changedAnalyses)}
                        {sheet.changedCells} {sheet.changedCells === 1 ? 'cell' : 'cells'}
                      {/if}
                    </span>
                  </header>
                  {#if sheet.truncated && sheet.changedCells > (sheet.cells?.length ?? 0)}
                    <p class="truncation-note">
                      <Info size={13} strokeWidth={1.8} aria-hidden="true" />
                      Showing first {sheet.cells?.length ?? 0} of {sheet.changedCells} changed cells.
                    </p>
                  {/if}
                  {#if sheet.cells?.length}
                    <div class="cell-diff-scroll">
                      <table class="cell-diff-table">
                        <thead>
                          <tr>
                            <th scope="col" class="col-ref">Cell</th>
                            <th scope="col">Before</th>
                            <th scope="col">After</th>
                            <th scope="col" class="col-kind">Kind</th>
                          </tr>
                        </thead>
                        <tbody>
                          {#each sheet.cells as cell (cell.cellRef)}
                            <tr>
                              <td class="cell-ref">{cell.cellRef}</td>
                              <td class="cell-before" dir="auto">{cell.before || '—'}</td>
                              <td class="cell-after" dir="auto">{cell.after || '—'}</td>
                              <td class="col-kind"><span class={['kind-pill', cell.kind]}>{cellKindLabel(cell.kind)}</span></td>
                            </tr>
                          {/each}
                        </tbody>
                      </table>
                    </div>
                  {/if}
                </section>
              {/each}
            </div>
          {/if}

        {:else if !docRows.length && !metaChanges.length}
          <p class="empty">No differences from the {turn ? 'previous' : currentLabel.toLowerCase()} text.</p>
        {:else if docRows.length}
          <div class="diff-legend">
            <span class="legend add">+{docCounts.added} {addLegendLabel}</span>
            <span class="legend del">−{docCounts.removed} {delLegendLabel}</span>
          </div>
          <div class="diff" role="list" aria-label="Line changes">
            {#each docRows as row, index (index)}
              {#if row.kind === 'skip'}
                <div class="diff-skip" role="listitem">{row.count} unchanged {row.count === 1 ? 'line' : 'lines'}</div>
              {:else}
                <div class={['diff-line', row.kind]} role="listitem" dir="auto">
                  <span class="diff-mark" aria-label={row.kind === 'add' ? 'Added' : row.kind === 'del' ? 'Removed' : undefined}>
                    {row.kind === 'add' ? '+' : row.kind === 'del' ? '−' : ''}
                  </span>
                  {#if row.kind === 'del'}<del>{row.text || ' '}</del>{:else if row.kind === 'add'}<ins>{row.text || ' '}</ins>{:else}<span>{row.text || ' '}</span>{/if}
                </div>
              {/if}
            {/each}
          </div>
        {/if}
      {/if}
    </div>
  {/if}
</div>

<style>
  .snapshot-preview { display: grid; gap: 10px; min-inline-size: 0; }
  :global(.dialog-content:has(.snapshot-meta) > .revision-meta) { display: none; }

  .turn-banner {
    display: grid;
    gap: 6px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    background: var(--surface);
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .turn-banner-head { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; font-size: var(--fs-12); }
  .turn-banner-actor { display: inline-flex; align-items: center; gap: 6px; color: var(--ink); }
  .turn-banner-time { color: var(--muted); font-variant-numeric: tabular-nums; }
  .turn-banner-summary { margin: 0; color: var(--ink); font-size: var(--fs-13); line-height: 1.45; overflow-wrap: anywhere; }
  .turn-banner-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 5px; color: var(--muted); }
  .tool-tag {
    padding: 1px 6px;
    border-radius: 5px;
    background: var(--elevated);
    box-shadow: inset 0 0 0 1px var(--line);
    color: var(--muted);
    font-family: var(--mono-font);
    font-size: 11px;
  }

  .preview-bar { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px 12px; min-block-size: 32px; }
  .snapshot-meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-13);
    font-variant-numeric: tabular-nums;
  }

  .meta-pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 7px;
    border-radius: var(--r-chip);
    background: var(--pill);
    color: var(--muted);
    font-size: 11px;
    font-weight: 500;
    line-height: 1.2;
  }
  .meta-pill.accent { background: var(--accent-tint); color: var(--accent); }
  .meta-pill.quiet { background: var(--surface); color: var(--quiet); }
  .meta-pill.warning { background: var(--warning-tint); color: var(--warning); }
  .meta-pill.mcp {
    background: light-dark(rgb(114 81 165 / 11%), rgb(197 169 255 / 14%));
    color: light-dark(#6741a8, #c5a9ff);
  }
  .meta-changes { display: flex; flex-wrap: wrap; gap: 6px; margin-block-end: 10px; }

  .segmented {
    display: inline-grid;
    grid-auto-flow: column;
    gap: 2px;
    margin-inline-start: auto;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .segmented button {
    min-block-size: 26px;
    padding: 0 12px;
    border-radius: 6px;
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-13);
  }
  .segmented button:hover:not([aria-selected="true"]) { color: var(--ink); background: var(--hover); }
  .segmented button[aria-selected="true"] { background: var(--elevated); color: var(--ink); box-shadow: var(--raise-1); }
  .segmented button:focus-visible { outline-offset: -2px; }

  /* Sheet of paper / viewport on the elevated dialog surface. */
  .snapshot-sheet {
    min-inline-size: 0;
    max-block-size: min(54vh, 440px);
    overflow: auto;
    overscroll-behavior: contain;
    padding: 20px 24px 24px;
    border-radius: var(--r-paper);
    background: var(--paper);
    box-shadow: var(--paper-shadow), 0 0 0 1px var(--line);
  }
  .snapshot-sheet.mode-slides,
  .snapshot-sheet.mode-sheets,
  .snapshot-sheet.mode-canvas {
    padding: 14px 16px 16px;
    background: var(--surface);
  }
  .loading-box { display: grid; place-items: center; min-block-size: 160px; }
  .sheet-title {
    margin: 0 0 10px;
    color: var(--ink);
    font-family: var(--writing-font);
    font-size: 1.25rem;
    font-weight: 600;
    letter-spacing: -.01em;
  }
  .sheet-body {
    color: var(--ink);
    font-family: var(--writing-font);
    font-size: 15px;
    line-height: 1.65;
  }
  .sheet-body :global(.markdown-content > :first-child) { margin-block-start: 0; }
  .sheet-body :global(h1) { font-size: 1.5em; }
  .sheet-body :global(h2) { font-size: 1.25em; }
  .sheet-body :global(h3) { font-size: 1.1em; }
  .sheet-body :global(table) { font-size: .875em; }
  .empty { margin: 0; color: var(--quiet); font-size: var(--fs-13); }

  /* ---------- Line diffs ---------- */
  .diff-legend { display: flex; align-items: center; gap: 6px; margin-block-end: 10px; }
  .diff-legend.wrap { flex-wrap: wrap; }
  .legend {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 8px;
    border-radius: var(--r-chip);
    font-size: var(--fs-12);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
  }
  .legend.add { background: var(--success-tint); color: var(--success); }
  .legend.del { background: var(--danger-tint); color: var(--danger); }
  .legend.accent { background: var(--accent-tint); color: var(--accent); }
  .legend.warn { background: var(--warning-tint); color: var(--warning); }
  .legend.neutral { background: var(--pill); color: var(--muted); }

  .diff { display: grid; margin-inline: -10px; font-family: var(--writing-font); font-size: 13.5px; line-height: 1.6; }
  .diff.compact { margin-inline: 0; font-size: 12.5px; line-height: 1.5; }
  .diff-line {
    display: grid;
    grid-template-columns: 18px minmax(0, 1fr);
    padding: 1px 10px 1px 0;
    border-radius: 4px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    unicode-bidi: plaintext;
  }
  .diff-line.same { color: var(--muted); }
  .diff-line.add { background: var(--success-tint); }
  .diff-line.del { background: var(--danger-tint); }
  .diff-line ins { color: var(--ink); text-decoration: none; }
  .diff-line del { color: var(--muted); text-decoration: line-through; text-decoration-color: color-mix(in srgb, var(--danger) 60%, transparent); }
  .diff-mark { color: var(--quiet); text-align: center; font-family: var(--mono-font); font-size: 12px; user-select: none; }
  .diff-line.add .diff-mark { color: var(--success); }
  .diff-line.del .diff-mark { color: var(--danger); }
  .diff-skip {
    margin: 4px 10px;
    padding: 2px 0;
    border-block: 1px dashed var(--line);
    color: var(--quiet);
    font-family: var(--ui-font);
    font-size: var(--fs-12);
    text-align: center;
  }

  /* ---------- Slides Preview & Diff ---------- */
  .deck-preview-head {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-block-end: 10px;
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .deck-meta-chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 2px 8px;
    border-radius: var(--r-chip);
    background: var(--elevated);
    box-shadow: inset 0 0 0 1px var(--line);
    color: var(--ink);
    font-weight: 500;
  }
  .deck-meta-count { margin-inline-start: auto; font-variant-numeric: tabular-nums; }
  .slide-stage { display: flex; justify-content: center; inline-size: 100%; min-inline-size: 0; }
  .slide-frame {
    border-radius: 6px;
    overflow: hidden;
    background: #fff;
    box-shadow: var(--paper-shadow), 0 0 0 1px var(--bezel);
  }
  .slide-notes {
    margin-block-start: 10px;
    padding: 8px 10px;
    border-radius: var(--r-control);
    background: var(--paper);
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .slide-notes p { margin: 4px 0 0; font-size: var(--fs-12); color: var(--muted); white-space: pre-wrap; }
  .notes-label { display: inline-flex; align-items: center; gap: 5px; font-size: 11px; font-weight: 600; color: var(--muted); }

  .slide-strip {
    display: flex;
    gap: 6px;
    margin-block-start: 10px;
    padding-block: 2px;
    overflow-x: auto;
  }
  .slide-tab {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: flex-start;
    gap: 6px;
    max-inline-size: 11rem;
    min-block-size: 28px;
    padding: 0 9px;
    border-radius: var(--r-chip);
    background: var(--paper);
    box-shadow: inset 0 0 0 1px var(--line);
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .slide-tab[aria-selected="true"] {
    background: var(--selection);
    color: var(--accent);
  }
  .slide-tab-num {
    flex: none;
    font-family: var(--mono-font);
    font-size: 11px;
    font-weight: 600;
    color: var(--quiet);
  }
  .slide-tab[aria-selected="true"] .slide-tab-num { color: var(--accent); }
  .slide-tab-title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

  .slide-fallback-list, .slide-diff-list { display: grid; align-content: start; grid-auto-rows: max-content; gap: 8px; }
  .slide-fallback-card, .slide-diff-card {
    display: grid;
    gap: 6px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    background: var(--paper);
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .slide-fallback-head, .slide-diff-head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 7px;
    font-size: var(--fs-13);
  }
  .slide-fallback-text { margin: 0; font-size: var(--fs-13); color: var(--ink); white-space: pre-wrap; line-height: 1.5; }
  .slide-fallback-notes { margin: 0; font-size: var(--fs-12); color: var(--muted); }
  .slide-diff-index { font-family: var(--mono-font); font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .slide-diff-title { font-size: var(--fs-13); color: var(--ink); font-weight: 600; }
  .notes-diff {
    display: grid;
    gap: 4px;
    padding-block-start: 6px;
    border-block-start: 1px dashed var(--line);
  }
  .unchanged-note { margin: 10px 0 0; color: var(--quiet); font-size: var(--fs-12); text-align: center; }

  .status-pill {
    display: inline-flex;
    align-items: center;
    padding: 1px 7px;
    border-radius: var(--r-chip);
    font-size: 11px;
    font-weight: 600;
    line-height: 1.3;
  }
  .status-pill.added { background: var(--success-tint); color: var(--success); }
  .status-pill.removed { background: var(--danger-tint); color: var(--danger); }
  .status-pill.modified { background: var(--accent-tint); color: var(--accent); }
  .status-pill.reordered, .status-pill.renamed { background: var(--warning-tint); color: var(--warning); }
  .status-pill.unchanged { background: var(--pill); color: var(--muted); }

  /* ---------- Sheets Preview & Diff ---------- */
  .sheet-preview-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    margin-block-end: 8px;
  }
  .sheet-tabs { display: flex; gap: 4px; overflow-x: auto; min-inline-size: 0; }
  .sheet-tab {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-block-size: 26px;
    padding: 0 9px;
    border-radius: var(--r-chip);
    background: var(--paper);
    box-shadow: inset 0 0 0 1px var(--line);
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .sheet-tab[aria-selected="true"] {
    background: var(--selection);
    color: var(--accent);
  }
  .sheet-dims { flex: none; color: var(--quiet); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }

  .truncation-note {
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0 0 8px;
    padding: 6px 9px;
    border-radius: var(--r-chip);
    background: var(--warning-tint);
    color: var(--warning);
    font-size: var(--fs-12);
  }
  .sheet-table-scroll, .cell-diff-scroll {
    overflow: auto;
    max-block-size: 300px;
    border-radius: var(--r-chip);
    background: var(--paper);
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .sheet-preview-table {
    border-collapse: collapse;
    min-inline-size: 100%;
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }
  .sheet-preview-table th, .sheet-preview-table td {
    padding: 4px 8px;
    border: 1px solid var(--line);
    white-space: nowrap;
    max-inline-size: 16rem;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sheet-preview-table thead th {
    position: sticky;
    inset-block-start: 0;
    z-index: 1;
    background: var(--chrome);
    color: var(--muted);
    font-weight: 600;
    text-align: center;
  }
  .sheet-preview-table .row-num {
    background: var(--chrome);
    color: var(--quiet);
    font-family: var(--mono-font);
    font-size: 11px;
    font-weight: 500;
    text-align: end;
    inline-size: 36px;
  }

  .sheet-diff-sections { display: grid; align-content: start; grid-auto-rows: max-content; gap: 10px; }
  .sheet-diff-section { display: grid; gap: 6px; }
  .sheet-diff-head { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; font-size: var(--fs-13); }
  .sheet-diff-name { display: inline-flex; align-items: center; gap: 5px; color: var(--ink); }
  .renamed-from { color: var(--muted); font-size: var(--fs-12); font-weight: 400; }
  .sheet-diff-count { margin-inline-start: auto; color: var(--quiet); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }

  .cell-diff-table {
    border-collapse: collapse;
    inline-size: 100%;
    font-size: 12.5px;
    font-variant-numeric: tabular-nums;
  }
  .cell-diff-table th, .cell-diff-table td {
    padding: 6px 10px;
    border-block-end: 1px solid var(--line);
    text-align: start;
    vertical-align: top;
  }
  .cell-diff-table thead th {
    background: var(--chrome);
    color: var(--muted);
    font-size: 11.5px;
    font-weight: 600;
  }
  .cell-diff-table tbody tr:last-child td { border-block-end: 0; }
  .col-ref { inline-size: 64px; }
  .cell-diff-table th.col-kind, .cell-diff-table td.col-kind { inline-size: 84px; text-align: end; }
  .cell-ref { font-family: var(--mono-font); font-weight: 600; color: var(--ink); white-space: nowrap; }
  .cell-before { color: var(--muted); background: color-mix(in srgb, var(--danger-tint) 45%, transparent); overflow-wrap: anywhere; }
  .cell-after { color: var(--ink); background: color-mix(in srgb, var(--success-tint) 45%, transparent); overflow-wrap: anywhere; }
  .kind-pill {
    display: inline-flex;
    align-items: center;
    padding: 1px 6px;
    border-radius: 5px;
    background: var(--pill);
    color: var(--muted);
    font-size: 11px;
    font-weight: 500;
  }
  .kind-pill.formula { background: var(--accent-tint); color: var(--accent); }
  .kind-pill.cleared { background: var(--danger-tint); color: var(--danger); }

  /* ---------- Canvas Preview & Diff ---------- */
  .canvas-preview-head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    margin-block-end: 10px;
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .canvas-type-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-block-end: 10px;
  }
  .canvas-sample-list,
  .canvas-diff-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .canvas-sample-item {
    flex: none;
    padding: 7px 10px;
    border-radius: var(--r-control);
    background: var(--paper);
    box-shadow: inset 0 0 0 1px var(--line);
    color: var(--ink);
    font-size: var(--fs-13);
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  .canvas-diff-row {
    flex: none;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 7px;
    padding: 7px 10px;
    border-radius: var(--r-control);
    background: var(--paper);
    box-shadow: inset 0 0 0 1px var(--line);
    font-size: var(--fs-13);
  }
  .canvas-diff-summary {
    flex: 1 1 10rem;
    min-inline-size: 0;
    color: var(--ink);
    overflow-wrap: anywhere;
  }
</style>
