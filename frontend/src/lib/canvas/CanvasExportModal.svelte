<script lang="ts">
  import { Badge, Button, Radio, SegmentedControl } from '../ui'
  import {
    ArrowLeft,
    Check,
    Copy,
    ExternalLink,
    FolderOpen,
    Download,
    FileText,
    Image as ImageIcon,
    Layers,
    LayoutGrid,
    Loader,
    TriangleExclamationPoint,
  } from '@lucide/svelte'
  import { Clipboard } from '../core/runtime'
  import { captureCanvasSVG } from './exportSvg'
  import Modal from '../components/Modal.svelte'
  import { exportPlatform, openExportedFile, revealExportedFile } from '../api/exports'
  import { t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import {
    exportCanvasImageFile,
    exportCanvasPDFFile,
    exportCanvasSVGFile,
    exportJSONCanvasFile,
    inspectJSONCanvasExport,
    type CanvasPDFPageMode,
    type DesktopCardPreview,
    type ExportResult,
    type JSONCanvasExportReport,
  } from './api'
  import {
    captureCanvasSnapshot,
    cardReadiness,
    type CardExportReadiness,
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
    docked?: boolean
    prepare?: () => Promise<boolean>
    oncopypng?: () => Promise<void>
    copying?: boolean
    copyNotice?: string
    onclose: () => void
    onexported?: (file: { path: string; filename: string }) => void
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
    docked = false,
    prepare,
    oncopypng,
    copying = false,
    copyNotice = '',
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
  let copyingSvg = $state(false)
  let svgNotice = $state('')
  let readiness = $state.raw(new Map<string, CardExportReadiness>())
  const warnings = $derived.by(() => exportPlan.objects.flatMap(obj => {
    if (obj.type !== 'card') return []
    const status = readiness.get(obj.id) ?? cardReadiness(obj, cardPreviews?.get(obj.id))
    return status === 'ready' ? [] : [(obj.title || obj.cardKind) + (status === 'loading' ? ' (loading)' : ' (limited preview)')]
  }))
  const busy = $derived(exporting || copying || copyingSvg)
  let platform = $state('')
  let launchError = $state('')
  let launching = $state(false)
  const revealTitle = $derived(t(platform === 'darwin' ? 'showInFinder' : platform === 'windows' ? 'showInExplorer' : 'showInFiles'))

  $effect(() => {
    if (exportedResult?.path) void exportPlatform().then(value => { platform = value }).catch(() => undefined)
  })

  async function launch(action: (path: string) => PromiseLike<void>) {
    if (!exportedResult?.path || launching) return
    launching = true
    launchError = ''
    try {
      await action(exportedResult.path)
    } catch {
      launchError = t('exportActionFailed')
    } finally {
      launching = false
    }
  }

  const resolvedTheme = $derived<'light' | 'dark'>(
    themeChoice === 'current' ? theme : themeChoice,
  )
  const sceneHasGrid = $derived((scene.meta?.background ?? 'dots') !== 'plain')
  const effectiveTransparent = $derived(format === 'png' && transparentBg)
  const effectiveScaleRequest = $derived<CanvasExportScale>(format === 'pdf' ? 2 : scale)

  const exportPlan = $derived(
    computeExportBounds(scene, scope, selectedIds),
  )

  const missingSelection = $derived(scope === 'selection' && exportPlan.empty)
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
    'Export ' + format.toUpperCase(),
  )

  // Live miniature thumbnail preview (updates cleanly on option changes)
  $effect(() => {
    const seq = ++previewSeq
    readiness = new Map()
    svgNotice = ''
    const vector = format === 'svg'
    if (mode !== 'visual' || missingSelection) {
      previewUrl = ''
      previewLoading = false
      return
    }
    const currentScene = scene
    const currentCanvasId = effectiveCanvasId
    const currentVault = vaultPath
    const currentPreviews = cardPreviews
    const currentImages = cardImages
    const currentMediaVersion = mediaVersion
    const currentTheme = resolvedTheme
    const currentScope = scope
    const currentSelected = selectedIds
    const currentTransparent = effectiveTransparent
    const currentGrid = includeGrid && sceneHasGrid
    previewLoading = true
    previewError = ''

    const timer = setTimeout(() => {
      const options = {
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
      }
      const thumbnail = vector
        ? captureCanvasSVG(options).then(({ svg, readiness }) => ({
            dataUrl: 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg), readiness,
          }))
        : captureCanvasSnapshot({ ...options, format: currentTransparent ? 'png' : 'jpeg', jpegQuality: 0.86 })
      void thumbnail
        .then(res => {
          if (seq !== previewSeq) return
          readiness = res.readiness
          previewUrl = res.dataUrl
          previewLoading = false
        })
        .catch(cause => {
          if (seq !== previewSeq) return
          previewUrl = ''
          previewError = errorMessage(cause)
          previewLoading = false
        })
    }, 40)

    return () => clearTimeout(timer)
  })

  async function savePendingChanges() {
    if (prepare && !await prepare()) throw new Error('Save the board before exporting.')
  }

  async function loadJSONCanvasReport(id: string) {
    jcLoading = true
    jcError = ''
    jcReport = null
    try {
      await savePendingChanges()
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
    if ((docked || !jcReport) && !jcLoading) {
      void loadJSONCanvasReport(documentId)
    }
  }

  function backToVisualMode() {
    mode = 'visual'
    error = ''
    exportedResult = null
  }

  async function vectorContent() {
    const result = await captureCanvasSVG({
      scene, canvasId: effectiveCanvasId, cardPreviews, cardImages, mediaVersion,
      theme: resolvedTheme, scope, selectedIds, includeGrid: includeGrid && sceneHasGrid,
    })
    readiness = result.readiness
    return result.svg
  }

  async function copySVG() {
    if (busy || missingSelection) return
    copyingSvg = true
    error = svgNotice = ''
    try {
      await savePendingChanges()
      if (!await Clipboard.SetText(await vectorContent())) throw new Error('Could not copy SVG.')
      svgNotice = 'Copied SVG'
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      copyingSvg = false
    }
  }

  async function handleVisualExport() {
    if (busy || missingSelection) return
    exporting = true
    error = ''
    exportedResult = null
    try {
      await savePendingChanges()
      if (missingSelection) throw new Error('Select objects to export.')
      const captureFormat = format
      let result: ExportResult
      if (captureFormat === 'svg') {
        result = await exportCanvasSVGFile(effectiveCanvasId, await vectorContent(), title)
        exportedFormatLabel = 'SVG'
      } else {
        const snapshot = await captureCanvasSnapshot({
          scene,
          canvasId: effectiveCanvasId,
          vaultPath,
          cardPreviews,
          cardImages,
          mediaVersion,
          theme: resolvedTheme,
          scope,
          selectedIds,
          scale: effectiveScaleRequest,
          includeBackground: !effectiveTransparent,
          includeGrid: includeGrid && sceneHasGrid,
          format: captureFormat,
          jpegQuality: 0.92,
        })

        readiness = snapshot.readiness
        if (captureFormat === 'pdf') {
          result = await exportCanvasPDFFile(
            title,
            snapshot.base64,
            snapshot.widthPx,
            snapshot.heightPx,
            pageMode,
          )
          exportedFormatLabel = 'PDF'
        } else if (captureFormat === 'jpeg') {
          result = await exportCanvasImageFile(title, 'jpeg', snapshot.base64)
          exportedFormatLabel = 'JPEG'
        } else {
          result = await exportCanvasImageFile(title, 'png', snapshot.base64)
          exportedFormatLabel = 'PNG'
        }
      }

      if (result?.cancelled) {
        exporting = false
        return
      }
      exportedResult = result
      onexported?.({ path: result.path ?? '', filename: result.filename })
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      exporting = false
    }
  }

  async function handleJSONCanvasExport() {
    if (busy || !jcReport) return
    exporting = true
    jcError = ''
    try {
      await savePendingChanges()
      const result = await exportJSONCanvasFile(documentId, Boolean(jcReport.lossy))
      if (result?.cancelled) {
        exporting = false
        return
      }
      exportedFormatLabel = 'JSON Canvas'
      exportedResult = result
      onexported?.({ path: result.path ?? '', filename: result.filename })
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

{#snippet success()}
  {#if exportedResult}
    <div class="banner success">
      <Check size={16} strokeWidth={1.75} />
      <div class="banner-copy">
        <strong>Exported as {exportedFormatLabel}</strong>
        <p class="export-path" data-selectable>{exportedResult.path || exportedResult.filename}</p>
        {#if exportedResult.path}
          <div class="summary-chips">
            <Button size="sm" disabled={launching} onclick={() => void launch(openExportedFile)}>
              <ExternalLink size={14} />{t('openExport')}
            </Button>
            <Button size="sm" disabled={launching} onclick={() => void launch(revealExportedFile)}>
              <FolderOpen size={14} />{revealTitle}
            </Button>
          </div>
          {#if launchError}<p role="alert">{launchError}</p>{/if}
        {/if}
      </div>
    </div>
  {/if}
{/snippet}

{#snippet content()}
  <div class="export-body" dir="ltr">
    {#if mode === 'visual'}
      <!-- Live Thumbnail Preview -->
      <div class="preview-stage" class:checkerboard={effectiveTransparent} class:dark-stage={resolvedTheme === 'dark' && !effectiveTransparent}>
        {#if missingSelection}
          <span class="preview-placeholder" role="status">Select objects or choose Whole canvas to export.</span>
        {:else if previewUrl}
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

        <div class="preview-meta" hidden={missingSelection}>
          <span>
            {exportPlan.objects.length} {exportPlan.objects.length === 1 ? 'object' : 'objects'}
          </span>
          <span class="meta-sep" aria-hidden="true">·</span>
          <span>{format === 'svg' ? 'Vector' : pixelReadout}</span>
        </div>
      </div>

      {#if warnings.length}
        <div role="status" class="clipboard-row">
          <Badge tone="warning" title={warnings.join(', ')}>
            {warnings.length} {warnings.length === 1 ? 'card preview' : 'card previews'} incomplete
          </Badge>
          <span>Export will use available content.</span>
        </div>
      {/if}

      {#if oncopypng || format === 'svg'}
        <div class="clipboard-row">
          <Button size="sm" disabled={busy || missingSelection} onclick={format === 'svg' ? copySVG : oncopypng}>
            <Copy size={14} />{format === 'svg' ? 'Copy as SVG' : 'Copy as PNG'}
          </Button>
          <span role="status">{(format === 'svg' ? svgNotice : copyNotice) || (missingSelection ? 'No selection' : selectionCount ? `${selectionCount} selected` : 'Whole board')}</span>
        </div>
      {/if}

      {#if exportedResult}
        {@render success()}
      {:else}
        <!-- Primary Format Selector -->
        <div class="format-grid" role="radiogroup" aria-label="Export format">
          <label class="format-card" class:active={format === 'pdf'}>
            <Radio disabled={busy} name="export-format" checked={format === 'pdf'} onchange={() => { format = 'pdf'; error = '' }} />
            <span class="format-card-inner">
              <span class="format-head">
                <FileText size={15} strokeWidth={1.85} />
                <span class="format-name">PDF</span>
              </span>
              <span class="format-desc">Shareable document</span>
            </span>
          </label>

          <label class="format-card" class:active={format === 'jpeg'}>
            <Radio disabled={busy} name="export-format" checked={format === 'jpeg'} onchange={() => { format = 'jpeg'; error = '' }} />
            <span class="format-card-inner">
              <span class="format-head">
                <ImageIcon size={15} strokeWidth={1.85} />
                <span class="format-name">JPEG</span>
              </span>
              <span class="format-desc">High-res, compact file</span>
            </span>
          </label>

          <label class="format-card" class:active={format === 'png'}>
            <Radio disabled={busy} name="export-format" checked={format === 'png'} onchange={() => { format = 'png'; error = '' }} />
            <span class="format-card-inner">
              <span class="format-head">
                <Layers size={15} strokeWidth={1.85} />
                <span class="format-name">PNG</span>
              </span>
              <span class="format-desc">Lossless, transparency</span>
            </span>
          </label>
          <label class="format-card" class:active={format === 'svg'}>
            <Radio disabled={busy} name="export-format" checked={format === 'svg'} onchange={() => { format = 'svg'; error = '' }} />
            <span class="format-card-inner">
              <span class="format-head">
                <LayoutGrid size={15} strokeWidth={1.85} />
                <span class="format-name">SVG</span>
              </span>
              <span class="format-desc">Scalable vector</span>
            </span>
          </label>
        </div>

        <!-- Compact Options -->
        <div class="options-panel">
          <div class="option-row">
            <span class="option-label">Area</span>
            <div class="option-control">
              <SegmentedControl disabled={busy}
                label="Export area"
                value={scope}
                options={[
                  { id: 'all', label: 'Whole canvas' },
                  {
                    id: 'selection',
                    label: selectionCount > 0 ? `Selection (${selectionCount})` : 'Selection',
                    disabled: selectionCount === 0,
                    title: selectionCount === 0 ? 'Select objects on the canvas to export a selection' : `Export ${selectionCount} selected objects`,
                  },
                ] as const}
                onchange={(next) => { scope = next }}
              />
            </div>
          </div>

          <div class="option-row">
            <span class="option-label">Appearance</span>
            <div class="option-control option-control-split">
              <SegmentedControl disabled={busy}
                label="Theme appearance"
                value={themeChoice}
                options={[
                  { id: 'current', label: 'Current' },
                  { id: 'light', label: 'Light' },
                  { id: 'dark', label: 'Dark' },
                ] as const}
                onchange={(next) => { themeChoice = next }}
              />

              {#if format === 'png'}
                <Button
                  disabled={busy} variant="plain" class={['toggle-chip', { active: transparentBg }]}
                  aria-pressed={transparentBg}
                  onclick={() => { transparentBg = !transparentBg }}
                >
                  Transparent
                </Button>
              {:else if sceneHasGrid}
                <Button
                  disabled={busy} variant="plain" class={['toggle-chip', { active: includeGrid }]}
                  aria-pressed={includeGrid}
                  onclick={() => { includeGrid = !includeGrid }}
                >
                  <LayoutGrid size={12} strokeWidth={1.85} />
                  <span>Grid</span>
                </Button>
              {/if}
            </div>
          </div>

          {#if format === 'pdf'}
            <div class="option-row">
              <span class="option-label">Page size</span>
              <div class="option-control option-control-split">
                <SegmentedControl disabled={busy}
                  label="PDF page size"
                  value={pageMode}
                  options={[
                    { id: 'canvas', label: 'Fit to canvas' },
                    { id: 'a4', label: 'A4' },
                    { id: 'letter', label: 'Letter' },
                  ] as const}
                  onchange={(next) => { pageMode = next }}
                />
                <span class="option-hint">{pdfOrientationHint}</span>
              </div>
            </div>
          {:else if format === 'svg'}
            <div class="option-row">
              <span class="option-label">Size</span>
              <span class="option-hint">{exportPlan.worldWidth} × {exportPlan.worldHeight} · Scalable</span>
            </div>
          {:else}
            <div class="option-row">
              <span class="option-label">Resolution</span>
              <div class="option-control option-control-split">
                <SegmentedControl disabled={busy}
                  label="Export resolution"
                  value={String(scale)}
                  options={[
                    { id: '1', label: '1×' },
                    { id: '2', label: '2×' },
                    { id: '3', label: '3×' },
                  ] as const}
                  onchange={(next) => { scale = Number(next) as CanvasExportScale }}
                />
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
        <Button variant="plain" class="back-link" disabled={busy} onclick={backToVisualMode}>
          <ArrowLeft size={14} strokeWidth={1.85} />
          <span>Back to PDF / Image</span>
        </Button>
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
        {@render success()}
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

{/snippet}

{#snippet actions()}
  {#if exportedResult}
    <Button variant="primary" onclick={onclose}>Done</Button>
  {:else if mode === 'visual'}
    <span class="interchange-link">
      <Button variant="plain" onclick={openJSONCanvasMode} disabled={busy}>
        Need JSON Canvas (.canvas)?
      </Button>
    </span>
    <Button onclick={onclose} disabled={busy}>Cancel</Button>
    <Button
      variant="primary"
      onclick={handleVisualExport}
      disabled={busy || missingSelection}
    >
      {#if exporting}
        <Loader size={14} strokeWidth={1.75} class="spin" />
        <span>Exporting…</span>
      {:else}
        <Download size={14} strokeWidth={1.75} />
        <span>{primaryCtaLabel}</span>
      {/if}
    </Button>
  {:else}
    <Button onclick={onclose} disabled={busy}>Cancel</Button>
    <Button
      variant="primary"
      onclick={handleJSONCanvasExport}
      disabled={jcLoading || busy || !jcReport}
    >
      {#if exporting}
        <Loader size={14} strokeWidth={1.75} class="spin" />
        <span>Exporting…</span>
      {:else}
        <Download size={14} strokeWidth={1.75} />
        <span>Export .canvas</span>
      {/if}
    </Button>
  {/if}
{/snippet}

{#if docked}
  <div class="docked-export" aria-busy={exporting}>
    {@render content()}
    <div class="export-actions">{@render actions()}</div>
  </div>
{:else}
  <Modal title={modalTitle} closable={!exporting} onclose={onclose}>
    {@render content()}
    {#snippet footer()}{@render actions()}{/snippet}
  </Modal>
{/if}

<style>
  @media (max-width: 520px) {
    .options-panel .option-row { flex-direction: column; align-items: stretch; gap: 4px; }
    .option-control { flex-wrap: wrap; }
    .interchange-link { inline-size: 100%; }
  }

  @media (max-width: 520px) {
    .export-body .preview-stage { block-size: 122px; }
    .export-body .format-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  }
  .docked-export .format-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .docked-export .format-card { padding: 6px; }
  .docked-export .format-desc { display: none; }
  .docked-export .option-row { flex-direction: column; align-items: stretch; gap: 4px; }
  .docked-export .option-control { flex-wrap: wrap; }
  .export-actions { display: flex; flex-wrap: wrap; justify-content: end; gap: 6px; margin-block-start: 10px; }
  .export-actions .interchange-link { inline-size: 100%; }

  .clipboard-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
  .clipboard-row span {
    font-size: var(--fs-11);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .preview-meta[hidden] { display: none; }

  .export-body {
    display: flex;
    flex-direction: column;
    gap: 12px;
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
    background: color-mix(in srgb, var(--shade) 90%, var(--control-white));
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
    border-radius: var(--r-chip);
    box-shadow: var(--paper-shadow);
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

  /* Primary Format Cards (WebKit-safe: display:block label + inner flex span, no overflow:hidden) */
  .format-grid {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 8px;
    align-content: start;
    grid-auto-rows: max-content;
  }

  .format-card :global(.ui-radio) {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    clip-path: inset(50%);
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

  .format-card:has(:global(input:focus-visible)) {
    text-decoration: none;
    background-color: color-mix(in srgb, var(--accent-solid) 22%, var(--paper));
    color: var(--ink);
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

  .option-control :global(.ui-choices) {
    --ui-choice-bg: color-mix(in srgb, var(--line) 42%, var(--paper));
    gap: 2px;
    border: 1px solid var(--line);
  }

  .option-control :global(.ui-choices > button) {
    font-size: var(--fs-12);
    min-block-size: 26px;
  }

  .export-body :global(.toggle-chip) {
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

  .export-body :global(.toggle-chip:hover:enabled) {
    background: var(--hover);
    color: var(--ink);
  }

  .export-body :global(.toggle-chip.active) {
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
  }

  .interchange-link :global(button) {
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

  .interchange-link :global(button:hover:not(:disabled)) {
    color: var(--ink);
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .jc-back-row {
    display: flex;
    align-items: center;
  }

  .export-body :global(.back-link) {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-block-size: 26px;
    padding-block: 0;
    padding-inline: 2px 6px;
    border: none;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    cursor: pointer;
    outline: none;
  }

  .export-body :global(.back-link:hover:enabled) {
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
    gap: var(--ui-row-gap);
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
