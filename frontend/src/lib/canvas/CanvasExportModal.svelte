<script lang="ts">
  import {
    ArrowLeft,
    Check,
    Download,
    FileText,
    Image as ImageIcon,
    Layers,
    LayoutGrid,
    Loader,
    Moon,
    Sun,
    TriangleExclamationPoint,
  } from '@lucide/svelte'
  import Modal from '../components/Modal.svelte'
  import { errorMessage } from '../api/errors'
  import {
    exportCanvasImageFile,
    exportCanvasPDFFile,
    exportJSONCanvasFile,
    inspectJSONCanvasExport,
    type CanvasPDFPageMode,
    type DesktopCardPreview,
    type ExportResult,
    type JSONCanvasExportReport,
  } from './api'
  import {
    captureCanvasSnapshot,
    computeClampedExportScale,
    computeExportBounds,
    formatPixelSummary,
    type CanvasExportFormat,
    type CanvasExportScale,
    type CanvasExportScope,
  } from './exportSnapshot'
  import type { CanvasScene } from './types'

  interface Props {
    documentId: string
    title?: string
    scene: CanvasScene
    canvasId?: string
    vaultPath?: string
    cardPreviews?: ReadonlyMap<string, DesktopCardPreview>
    cardImages?: ReadonlyMap<string, HTMLImageElement>
    mediaVersion?: number
    selectedIds?: ReadonlySet<string>
    theme?: 'light' | 'dark'
    onclose: () => void
    onexported?: (result: ExportResult) => void
  }

  let {
    documentId,
    title = 'Canvas',
    scene,
    canvasId,
    vaultPath = '',
    cardPreviews,
    cardImages,
    mediaVersion = 0,
    selectedIds = new Set<string>(),
    theme = 'light',
    onclose,
    onexported,
  }: Props = $props()

  type ThemeChoice = 'current' | 'light' | 'dark'
  type ModalMode = 'visual' | 'jsoncanvas'

  let mode = $state<ModalMode>('visual')
  let format = $state<CanvasExportFormat>('pdf')
  let scope = $state<CanvasExportScope>('all')
  let themeChoice = $state<ThemeChoice>('current')
  let includeGrid = $state(true)
  let transparentBg = $state(false)
  let pageMode = $state<CanvasPDFPageMode>('canvas')
  let scale = $state<CanvasExportScale>(2)

  let previewUrl = $state('')
  let previewLoading = $state(false)
  let previewError = $state('')
  let previewSeq = 0

  let exporting = $state(false)
  let error = $state('')
  let exportedResult = $state<ExportResult | null>(null)
  let exportedFormatLabel = $state('')

  // Secondary JSON Canvas compatibility state
  let jcLoading = $state(false)
  let jcError = $state('')
  let jcReport = $state<JSONCanvasExportReport | null>(null)

  const effectiveCanvasId = $derived(canvasId || documentId)
  const selectionCount = $derived(selectedIds?.size ?? 0)
  const effectiveScope = $derived<CanvasExportScope>(
    scope === 'selection' && selectionCount > 0 ? 'selection' : 'all',
  )
  const resolvedTheme = $derived<'light' | 'dark'>(
    themeChoice === 'current' ? theme : themeChoice,
  )
  const sceneHasGrid = $derived((scene.meta?.background ?? 'dots') !== 'plain')
  const effectiveTransparent = $derived(format === 'png' && transparentBg)
  const effectiveScaleRequest = $derived<CanvasExportScale>(format === 'pdf' ? 2 : scale)

  const exportPlan = $derived(
    computeExportBounds(scene, effectiveScope, selectedIds),
  )

  const outputSizing = $derived(
    computeClampedExportScale(
      exportPlan.worldWidth,
      exportPlan.worldHeight,
      effectiveScaleRequest,
    ),
  )

  const pixelReadout = $derived(
    formatPixelSummary(outputSizing.widthPx, outputSizing.heightPx),
  )

  const pdfOrientationHint = $derived.by(() => {
    if (pageMode === 'canvas') return 'Matches board aspect ratio'
    const orient = outputSizing.widthPx >= outputSizing.heightPx ? 'Landscape' : 'Portrait'
    return pageMode === 'a4' ? `A4 ${orient} · 24 pt margins` : `Letter ${orient} · 24 pt margins`
  })

  const modalTitle = $derived(
    mode === 'jsoncanvas' ? `Export "${title}" as JSON Canvas` : `Export "${title}"`,
  )

  const primaryCtaLabel = $derived(
    format === 'pdf' ? 'Export PDF' : format === 'jpeg' ? 'Export JPEG' : 'Export PNG',
  )

  // Live miniature thumbnail preview (updates cleanly on option changes)
  $effect(() => {
    if (mode !== 'visual') return
    const currentScene = scene
    const currentCanvasId = effectiveCanvasId
    const currentVault = vaultPath
    const currentPreviews = cardPreviews
    const currentImages = cardImages
    const currentMediaVersion = mediaVersion
    const currentTheme = resolvedTheme
    const currentScope = effectiveScope
    const currentSelected = selectedIds
    const currentTransparent = effectiveTransparent
    const currentGrid = includeGrid && sceneHasGrid
    const seq = ++previewSeq

    previewLoading = true
    previewError = ''

    const timer = setTimeout(() => {
      void captureCanvasSnapshot({
        scene: currentScene,
        canvasId: currentCanvasId,
        vaultPath: currentVault,
        cardPreviews: currentPreviews,
        cardImages: currentImages,
        mediaVersion: currentMediaVersion,
        theme: currentTheme,
        scope: currentScope,
        selectedIds: currentSelected,
        scale: 1,
        maxDimensionPx: 720,
        includeBackground: !currentTransparent,
        includeGrid: currentGrid,
        format: currentTransparent ? 'png' : 'jpeg',
        jpegQuality: 0.86,
      })
        .then(res => {
          if (seq !== previewSeq) return
          previewUrl = res.dataUrl
          previewLoading = false
        })
        .catch(cause => {
          if (seq !== previewSeq) return
          previewError = errorMessage(cause)
          previewLoading = false
        })
    }, 40)

    return () => clearTimeout(timer)
  })

  async function loadJSONCanvasReport(id: string) {
    jcLoading = true
    jcError = ''
    jcReport = null
    try {
      const inspected = await inspectJSONCanvasExport(id)
      if (id === documentId) jcReport = inspected
    } catch (cause) {
      if (id === documentId) jcError = errorMessage(cause)
    } finally {
      if (id === documentId) jcLoading = false
    }
  }

  function openJSONCanvasMode() {
    mode = 'jsoncanvas'
    error = ''
    exportedResult = null
    if (!jcReport && !jcLoading) {
      void loadJSONCanvasReport(documentId)
    }
  }

  function backToVisualMode() {
    mode = 'visual'
    error = ''
    exportedResult = null
  }

  async function handleVisualExport() {
    if (exporting) return
    exporting = true
    error = ''
    exportedResult = null
    try {
      const snapshot = await captureCanvasSnapshot({
        scene,
        canvasId: effectiveCanvasId,
        vaultPath,
        cardPreviews,
        cardImages,
        mediaVersion,
        theme: resolvedTheme,
        scope: effectiveScope,
        selectedIds,
        scale: effectiveScaleRequest,
        includeBackground: !effectiveTransparent,
        includeGrid: includeGrid && sceneHasGrid,
        format,
        jpegQuality: 0.92,
      })

      let result: ExportResult
      if (format === 'pdf') {
        result = await exportCanvasPDFFile(
          title,
          snapshot.base64,
          snapshot.widthPx,
          snapshot.heightPx,
          pageMode,
        )
        exportedFormatLabel = 'PDF'
      } else if (format === 'jpeg') {
        result = await exportCanvasImageFile(title, 'jpeg', snapshot.base64)
        exportedFormatLabel = 'JPEG'
      } else {
        result = await exportCanvasImageFile(title, 'png', snapshot.base64)
        exportedFormatLabel = 'PNG'
      }

      if (result?.cancelled) {
        exporting = false
        return
      }
      exportedResult = result
      onexported?.(result)
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      exporting = false
    }
  }

  async function handleJSONCanvasExport() {
    if (exporting) return
    exporting = true
    jcError = ''
    try {
      const result = await exportJSONCanvasFile(documentId, true)
      if (result?.cancelled) {
        exporting = false
        return
      }
      exportedFormatLabel = 'JSON Canvas'
      exportedResult = result
      onexported?.(result)
    } catch (cause) {
      jcError = errorMessage(cause)
    } finally {
      exporting = false
    }
  }

  function actionLabel(action: string): string {
    if (action === 'dropped') return 'Dropped'
    if (action === 'downgraded') return 'Simplified'
    if (action === 'rounded') return 'Rounded'
    return action
  }
</script>

<Modal title={modalTitle} closable={!exporting} onclose={onclose}>
  <div class="export-body" dir="ltr">
    {#if mode === 'visual'}
      <!-- Live Thumbnail Preview -->
      <div class="preview-stage" class:checkerboard={effectiveTransparent} class:dark-stage={resolvedTheme === 'dark' && !effectiveTransparent}>
        {#if previewUrl}
          <img
            src={previewUrl}
            alt={`Preview of ${title}`}
            class="preview-img"
            class:is-refreshing={previewLoading}
          />
        {:else if previewError}
          <div class="preview-placeholder">
            <TriangleExclamationPoint size={16} strokeWidth={1.75} />
            <span>Preview unavailable</span>
          </div>
        {:else}
          <div class="preview-placeholder">
            <Loader size={16} strokeWidth={1.75} class="spin" />
            <span>Rendering preview…</span>
          </div>
        {/if}

        <div class="preview-meta">
          <span>
            {exportPlan.objects.length} {exportPlan.objects.length === 1 ? 'object' : 'objects'}
          </span>
          <span class="meta-sep" aria-hidden="true">·</span>
          <span>{pixelReadout}</span>
        </div>
      </div>

      {#if exportedResult}
        <div class="banner success">
          <Check size={16} strokeWidth={1.75} />
          <div class="banner-copy">
            <strong>Exported as {exportedFormatLabel}</strong>
            {#if exportedResult.path}
              <p class="export-path" data-selectable>{exportedResult.path}</p>
            {:else if exportedResult.filename}
              <p class="export-path" data-selectable>{exportedResult.filename}</p>
            {/if}
          </div>
        </div>
      {:else}
        <!-- Primary Format Selector -->
        <div class="format-grid" role="radiogroup" aria-label="Export format">
          <button
            type="button"
            role="radio"
            aria-checked={format === 'pdf'}
            class="format-card"
            class:active={format === 'pdf'}
            onclick={() => { format = 'pdf'; error = '' }}
          >
            <span class="format-card-inner">
              <span class="format-head">
                <FileText size={15} strokeWidth={1.85} />
                <span class="format-name">PDF</span>
              </span>
              <span class="format-desc">Shareable document</span>
            </span>
          </button>

          <button
            type="button"
            role="radio"
            aria-checked={format === 'jpeg'}
            class="format-card"
            class:active={format === 'jpeg'}
            onclick={() => { format = 'jpeg'; error = '' }}
          >
            <span class="format-card-inner">
              <span class="format-head">
                <ImageIcon size={15} strokeWidth={1.85} />
                <span class="format-name">JPEG</span>
              </span>
              <span class="format-desc">High-res, compact file</span>
            </span>
          </button>

          <button
            type="button"
            role="radio"
            aria-checked={format === 'png'}
            class="format-card"
            class:active={format === 'png'}
            onclick={() => { format = 'png'; error = '' }}
          >
            <span class="format-card-inner">
              <span class="format-head">
                <Layers size={15} strokeWidth={1.85} />
                <span class="format-name">PNG</span>
              </span>
              <span class="format-desc">Lossless, transparency</span>
            </span>
          </button>
        </div>

        <!-- Compact Options -->
        <div class="options-panel">
          <div class="option-row">
            <span class="option-label">Area</span>
            <div class="option-control">
              <div class="segmented" role="radiogroup" aria-label="Export area">
                <button
                  type="button"
                  role="radio"
                  aria-checked={effectiveScope === 'all'}
                  class="seg-btn"
                  class:active={effectiveScope === 'all'}
                  onclick={() => { scope = 'all' }}
                >
                  Whole canvas
                </button>
                <button
                  type="button"
                  role="radio"
                  aria-checked={effectiveScope === 'selection'}
                  class="seg-btn"
                  class:active={effectiveScope === 'selection'}
                  disabled={selectionCount === 0}
                  title={selectionCount === 0 ? 'Select objects on the canvas to export a selection' : `Export ${selectionCount} selected objects`}
                  onclick={() => { scope = 'selection' }}
                >
                  {selectionCount > 0 ? `Selection (${selectionCount})` : 'Selection'}
                </button>
              </div>
            </div>
          </div>

          <div class="option-row">
            <span class="option-label">Appearance</span>
            <div class="option-control option-control-split">
              <div class="segmented" role="radiogroup" aria-label="Theme appearance">
                <button
                  type="button"
                  role="radio"
                  aria-checked={themeChoice === 'current'}
                  class="seg-btn"
                  class:active={themeChoice === 'current'}
                  onclick={() => { themeChoice = 'current' }}
                >
                  Current
                </button>
                <button
                  type="button"
                  role="radio"
                  aria-checked={themeChoice === 'light'}
                  class="seg-btn"
                  class:active={themeChoice === 'light'}
                  onclick={() => { themeChoice = 'light' }}
                >
                  <Sun size={12} strokeWidth={1.85} />
                  <span>Light</span>
                </button>
                <button
                  type="button"
                  role="radio"
                  aria-checked={themeChoice === 'dark'}
                  class="seg-btn"
                  class:active={themeChoice === 'dark'}
                  onclick={() => { themeChoice = 'dark' }}
                >
                  <Moon size={12} strokeWidth={1.85} />
                  <span>Dark</span>
                </button>
              </div>

              {#if format === 'png'}
                <button
                  type="button"
                  class="toggle-chip"
                  class:active={transparentBg}
                  aria-pressed={transparentBg}
                  onclick={() => { transparentBg = !transparentBg }}
                >
                  Transparent
                </button>
              {:else if sceneHasGrid}
                <button
                  type="button"
                  class="toggle-chip"
                  class:active={includeGrid}
                  aria-pressed={includeGrid}
                  onclick={() => { includeGrid = !includeGrid }}
                >
                  <LayoutGrid size={12} strokeWidth={1.85} />
                  <span>Grid</span>
                </button>
              {/if}
            </div>
          </div>

          {#if format === 'pdf'}
            <div class="option-row">
              <span class="option-label">Page size</span>
              <div class="option-control option-control-split">
                <div class="segmented" role="radiogroup" aria-label="PDF page size">
                  <button
                    type="button"
                    role="radio"
                    aria-checked={pageMode === 'canvas'}
                    class="seg-btn"
                    class:active={pageMode === 'canvas'}
                    onclick={() => { pageMode = 'canvas' }}
                  >
                    Fit to canvas
                  </button>
                  <button
                    type="button"
                    role="radio"
                    aria-checked={pageMode === 'a4'}
                    class="seg-btn"
                    class:active={pageMode === 'a4'}
                    onclick={() => { pageMode = 'a4' }}
                  >
                    A4
                  </button>
                  <button
                    type="button"
                    role="radio"
                    aria-checked={pageMode === 'letter'}
                    class="seg-btn"
                    class:active={pageMode === 'letter'}
                    onclick={() => { pageMode = 'letter' }}
                  >
                    Letter
                  </button>
                </div>
                <span class="option-hint">{pdfOrientationHint}</span>
              </div>
            </div>
          {:else}
            <div class="option-row">
              <span class="option-label">Resolution</span>
              <div class="option-control option-control-split">
                <div class="segmented" role="radiogroup" aria-label="Export resolution">
                  {#each ([1, 2, 3] as const) as s (s)}
                    <button
                      type="button"
                      role="radio"
                      aria-checked={scale === s}
                      class="seg-btn"
                      class:active={scale === s}
                      onclick={() => { scale = s }}
                    >
                      {s}×
                    </button>
                  {/each}
                </div>
                <span class="option-hint">
                  {pixelReadout}{outputSizing.clamped ? ' (max)' : ''}
                </span>
              </div>
            </div>
          {/if}
        </div>

        {#if error}
          <div class="banner danger">
            <TriangleExclamationPoint size={16} strokeWidth={1.75} />
            <span>{error}</span>
          </div>
        {/if}
      {/if}
    {:else}
      <!-- Secondary JSON Canvas 1.0 Compatibility View -->
      <div class="jc-back-row">
        <button type="button" class="back-link" onclick={backToVisualMode}>
          <ArrowLeft size={14} strokeWidth={1.85} />
          <span>Back to PDF / Image</span>
        </button>
      </div>

      {#if jcLoading}
        <div class="state-box">
          <Loader size={18} strokeWidth={1.75} class="spin" />
          <span>Inspecting board objects for JSON Canvas 1.0 compatibility…</span>
        </div>
      {:else if jcError && !jcReport}
        <div class="banner danger">
          <TriangleExclamationPoint size={16} strokeWidth={1.75} />
          <span>{jcError}</span>
        </div>
      {:else if exportedResult}
        <div class="banner success">
          <Check size={16} strokeWidth={1.75} />
          <div class="banner-copy">
            <strong>Exported to JSON Canvas</strong>
            {#if exportedResult.path}
              <p class="export-path" data-selectable>{exportedResult.path}</p>
            {/if}
          </div>
        </div>
      {:else if jcReport}
        {#if !jcReport.lossy}
          <div class="banner success">
            <Check size={16} strokeWidth={1.75} />
            <div class="banner-copy">
              <strong>Clean JSON Canvas 1.0 export</strong>
              <p>All objects on this board translate directly to standard <code>.canvas</code> format without fidelity loss.</p>
            </div>
          </div>
        {:else}
          <div class="banner warning">
            <TriangleExclamationPoint size={16} strokeWidth={1.75} />
            <div class="banner-copy">
              <strong>Some native Edzet Canvas details will change</strong>
              <p>
                JSON Canvas 1.0 does not support every native board feature. Your original <code>.edzet</code> board will not be modified.
              </p>
              <div class="summary-chips">
                {#if jcReport.droppedCount > 0}
                  <span class="chip">{jcReport.droppedCount} dropped</span>
                {/if}
                {#if jcReport.roundedCount > 0}
                  <span class="chip">{jcReport.roundedCount} rounded</span>
                {/if}
                {#if (jcReport.items?.length ?? 0) > 0}
                  <span class="chip">{jcReport.items?.length} total notes</span>
                {/if}
              </div>
            </div>
          </div>

          {#if jcReport.warnings && jcReport.warnings.length > 0}
            <ul class="warning-summary">
              {#each jcReport.warnings as warning}
                <li>{warning}</li>
              {/each}
            </ul>
          {/if}

          {#if jcReport.items && jcReport.items.length > 0}
            <div class="items-section">
              <div class="items-heading">Itemized differences</div>
              <div class="items-scroll">
                <ul class="items-list">
                  {#each jcReport.items as item}
                    <li class="item-row">
                      <span
                        class="item-badge"
                        class:dropped={item.action === 'dropped'}
                        class:downgraded={item.action === 'downgraded'}
                      >
                        {actionLabel(item.action)}
                      </span>
                      <span class="item-type">{item.type}</span>
                      <span class="item-reason">{item.reason}</span>
                    </li>
                  {/each}
                </ul>
              </div>
            </div>
          {/if}
        {/if}

        {#if jcError}
          <div class="banner danger">
            <TriangleExclamationPoint size={16} strokeWidth={1.75} />
            <span>{jcError}</span>
          </div>
        {/if}
      {/if}
    {/if}
  </div>

  {#snippet footer()}
    {#if exportedResult}
      <button type="button" class="primary" onclick={onclose}>Done</button>
    {:else if mode === 'visual'}
      <button
        type="button"
        class="interchange-link"
        onclick={openJSONCanvasMode}
        disabled={exporting}
      >
        Need JSON Canvas (.canvas)?
      </button>
      <button type="button" class="secondary" onclick={onclose} disabled={exporting}>Cancel</button>
      <button
        type="button"
        class="primary"
        onclick={handleVisualExport}
        disabled={exporting}
      >
        {#if exporting}
          <Loader size={14} strokeWidth={1.75} class="spin" />
          <span>Exporting…</span>
        {:else}
          <Download size={14} strokeWidth={1.75} />
          <span>{primaryCtaLabel}</span>
        {/if}
      </button>
    {:else}
      <button type="button" class="secondary" onclick={onclose} disabled={exporting}>Cancel</button>
      <button
        type="button"
        class="primary"
        onclick={handleJSONCanvasExport}
        disabled={jcLoading || exporting || !jcReport}
      >
        {#if exporting}
          <Loader size={14} strokeWidth={1.75} class="spin" />
          <span>Exporting…</span>
        {:else}
          <Download size={14} strokeWidth={1.75} />
          <span>Export .canvas</span>
        {/if}
      </button>
    {/if}
  {/snippet}
</Modal>

<style>
  .export-body {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding-block-start: 6px;
  }

  /* Live Preview Stage */
  .preview-stage {
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
    block-size: 172px;
    padding: 12px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--surface);
    overflow: hidden;
  }

  .preview-stage.dark-stage {
    background: #16181d;
  }

  .preview-stage.checkerboard {
    background-color: var(--paper);
    background-image:
      linear-gradient(45deg, color-mix(in srgb, var(--line) 65%, transparent) 25%, transparent 25%),
      linear-gradient(-45deg, color-mix(in srgb, var(--line) 65%, transparent) 25%, transparent 25%),
      linear-gradient(45deg, transparent 75%, color-mix(in srgb, var(--line) 65%, transparent) 75%),
      linear-gradient(-45deg, transparent 75%, color-mix(in srgb, var(--line) 65%, transparent) 75%);
    background-size: 16px 16px;
    background-position: 0 0, 0 8px, 8px -8px, -8px 0;
  }

  .preview-img {
    max-inline-size: 100%;
    max-block-size: 100%;
    object-fit: contain;
    border-radius: 6px;
    box-shadow: 0 2px 10px rgb(0 0 0 / 12%);
    transition: opacity 120ms var(--ease);
  }

  .preview-img.is-refreshing {
    opacity: 0.65;
  }

  .preview-placeholder {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: var(--fs-13);
    color: var(--muted);
  }

  .preview-meta {
    position: absolute;
    inset-block-end: 8px;
    inset-inline-end: 8px;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 3px 8px;
    border-radius: var(--r-chip);
    border: 1px solid var(--line);
    background: color-mix(in srgb, var(--elevated) 92%, transparent);
    color: var(--muted);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
    pointer-events: none;
  }

  .meta-sep {
    opacity: 0.55;
  }

  /* Primary Format Cards (WebKit-safe: display:block button + inner flex span, no overflow:hidden) */
  .format-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 8px;
    align-content: start;
    grid-auto-rows: max-content;
  }

  .format-card {
    display: block;
    inline-size: 100%;
    min-block-size: 0;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--ink);
    text-align: start;
    white-space: normal;
    cursor: pointer;
    outline: none;
    transition: background-color 120ms var(--ease), border-color 120ms var(--ease);
  }

  .format-card:hover {
    background: var(--hover);
    border-color: var(--bezel);
  }

  .format-card.active {
    background: var(--accent-tint);
    border-color: var(--accent-solid);
  }

  .format-card:focus-visible {
    background: var(--hover);
    border-color: var(--accent-solid);
  }

  .format-card-inner {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 3px;
  }

  .format-head {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--ink);
  }

  .format-card.active .format-head {
    color: var(--accent);
  }

  .format-name {
    font-size: var(--fs-13);
    font-weight: 600;
  }

  .format-desc {
    font-size: var(--fs-11);
    color: var(--muted);
    line-height: 1.35;
  }

  /* Compact Options */
  .options-panel {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 12px 14px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: var(--surface);
  }

  .option-row {
    display: flex;
    align-items: center;
    gap: 12px;
    min-block-size: 30px;
  }

  .option-label {
    flex: none;
    inline-size: 82px;
    font-size: var(--fs-12);
    font-weight: 500;
    color: var(--muted);
  }

  .option-control {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .option-control-split {
    justify-content: space-between;
    flex-wrap: wrap;
    row-gap: 6px;
  }

  .segmented {
    display: inline-flex;
    align-items: center;
    padding: 2px;
    border-radius: var(--r-control);
    border: 1px solid var(--line);
    background: color-mix(in srgb, var(--line) 42%, var(--paper));
    gap: 2px;
  }

  .seg-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    min-block-size: 26px;
    block-size: 26px;
    padding: 0 10px;
    border: 1px solid transparent;
    border-radius: calc(var(--r-control) - 2px);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
    cursor: pointer;
    outline: none;
    transition: background-color 110ms var(--ease), color 110ms var(--ease), border-color 110ms var(--ease);
  }

  .seg-btn:hover:not(:disabled) {
    background: var(--hover);
    color: var(--ink);
  }

  .seg-btn.active {
    background: var(--elevated);
    border-color: color-mix(in srgb, var(--bezel) 80%, transparent);
    color: var(--ink);
    font-weight: 600;
    box-shadow: 0 1px 2px rgb(0 0 0 / 10%);
  }

  .seg-btn:disabled {
    opacity: 0.45;
    cursor: default;
  }

  .toggle-chip {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    min-block-size: 28px;
    block-size: 28px;
    padding: 0 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
    cursor: pointer;
    outline: none;
  }

  .toggle-chip:hover {
    background: var(--hover);
    color: var(--ink);
  }

  .toggle-chip.active {
    background: var(--accent-tint);
    border-color: var(--accent-solid);
    color: var(--accent);
  }

  .option-hint {
    font-size: var(--fs-11);
    color: var(--quiet);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  /* Quiet Secondary JSON Canvas Disclosure */
  .interchange-link {
    margin-inline-end: auto;
    min-block-size: 28px;
    padding: 0 4px;
    border: none;
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 400;
    cursor: pointer;
    outline: none;
  }

  .interchange-link:hover:not(:disabled) {
    color: var(--ink);
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .jc-back-row {
    display: flex;
    align-items: center;
  }

  .back-link {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-block-size: 26px;
    padding: 0 6px 0 2px;
    border: none;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    cursor: pointer;
    outline: none;
  }

  .back-link:hover {
    background: var(--hover);
    color: var(--ink);
  }

  /* Banners & Compatibility List */
  .state-box {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 20px 14px;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-13);
  }

  .banner {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 12px 14px;
    border-radius: var(--r-control);
    font-size: var(--fs-13);
    border: 1px solid var(--line);
  }

  .banner.success {
    background: var(--success-tint);
    color: var(--ink);
    border-color: color-mix(in srgb, var(--success) 30%, transparent);
  }

  .banner.success :global(svg) {
    color: var(--success);
    margin-block-start: 2px;
    flex: none;
  }

  .banner.warning {
    background: var(--warning-tint);
    color: var(--ink);
    border-color: color-mix(in srgb, var(--warning) 30%, transparent);
  }

  .banner.warning :global(svg) {
    color: var(--warning);
    margin-block-start: 2px;
    flex: none;
  }

  .banner.danger {
    background: var(--danger-tint);
    color: var(--ink);
    border-color: color-mix(in srgb, var(--danger) 30%, transparent);
  }

  .banner.danger :global(svg) {
    color: var(--danger);
    margin-block-start: 2px;
    flex: none;
  }

  .banner-copy {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-inline-size: 0;
  }

  .banner-copy strong {
    font-weight: 600;
    color: var(--ink);
  }

  .banner-copy p {
    margin: 0;
    color: var(--muted);
    line-height: 1.45;
  }

  .export-path {
    font-family: var(--mono-font);
    font-size: var(--fs-12);
    word-break: break-all;
  }

  .summary-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-block-start: 4px;
  }

  .chip {
    display: inline-flex;
    align-items: center;
    padding: 2px 8px;
    border-radius: var(--r-chip);
    background: var(--elevated);
    border: 1px solid var(--line);
    font-size: var(--fs-11);
    font-weight: 500;
    color: var(--ink);
  }

  .warning-summary {
    margin: 0;
    padding-inline-start: 18px;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--fs-13);
    color: var(--muted);
  }

  .items-section {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .items-heading {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--muted);
  }

  .items-scroll {
    max-block-size: 220px;
    overflow-y: auto;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
  }

  .items-list {
    list-style: none;
    margin: 0;
    padding: 4px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .item-row {
    flex: none;
    display: flex;
    align-items: baseline;
    gap: 8px;
    padding: 7px 10px;
    border-radius: var(--r-chip);
    font-size: var(--fs-12);
  }

  .item-row:nth-child(even) {
    background: color-mix(in srgb, var(--surface) 45%, transparent);
  }

  .item-badge {
    flex: none;
    padding: 1px 6px;
    border-radius: var(--r-chip);
    font-size: var(--fs-11);
    font-weight: 600;
    background: var(--surface);
    color: var(--muted);
  }

  .item-badge.dropped {
    background: var(--danger-tint);
    color: var(--danger);
  }

  .item-badge.downgraded {
    background: var(--warning-tint);
    color: var(--warning);
  }

  .item-type {
    flex: none;
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    color: var(--quiet);
  }

  .item-reason {
    flex: 1 1 auto;
    min-inline-size: 0;
    color: var(--ink);
    line-height: 1.4;
  }

  :global(.spin) {
    animation: canvas-spin 1s linear infinite;
  }

  @keyframes canvas-spin {
    to { transform: rotate(360deg); }
  }
</style>
