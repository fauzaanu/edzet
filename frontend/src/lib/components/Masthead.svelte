<script lang="ts">
  import { onDestroy, tick, untrack } from 'svelte'
  import { t } from '../i18n.svelte'
  import { ChevronsLeft, ChevronsRight, Ellipsis, FileDown, FileCog, Globe, History, Gauge, LayoutTemplate, Settings, Smartphone, SmartphoneNfc, WifiOff, PanelLeftOpen, PanelRightOpen, Puzzle, Redo2, RotateCcw, Undo2 } from '@lucide/svelte'
  import { recorderFeature, RECORDER_COMMAND_EVENT } from '../recorder/feature.svelte'
  import { recorderStore } from '../recorder/store.svelte'
  import RecordPopover from '../recorder/RecordPopover.svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { canvasStatus } from '../canvas/canvasStatus.svelte'
  import { editor } from '../stores/editor.svelte'
  import { historyPreview } from '../stores/historyPreview.svelte'
  import { phone } from '../stores/phone.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { layout } from '../stores/layout.svelte'
  import FileSaveStatus from './FileSaveStatus.svelte'
  import { presence } from '../stores/presence.svelte'
  import AIIndicator from '../ai/AIIndicator.svelte'
  import { errorMessage } from '../api/errors'
  import { printDocument } from '../api/exports'
  import { exportDocumentUnified } from '../export/pipeline'
  import { resolvePluginIcon } from '../plugins/icons'
  import { ExportFormat } from '../api/workspace'
  import { plugins, type ExportFormatEntry } from '../plugins/runtime.svelte'
  import SaveAsSkillModal from './SaveAsSkillModal.svelte'
  import type { DocumentInput } from '../api/skills'
  import Modal from './Modal.svelte'
  import type { StudioViewId } from '../studioView'
  import Popover from './Popover.svelte'
  import UpdateButton from '../updater/UpdateButton.svelte'
  import { updates } from '../updater/updates.svelte'
  import { lazy } from '../lazy.svelte'
  import type { ToolPanel } from '../popovers/MoreOptions.svelte'

  export type Panel = ToolPanel | 'mcp' | 'templates'
  let { toolsExpanded = $bindable(false), toolWidth, toolsOpen = false, onopen, onphone, onreview, onmailmerge, active: textOpen, deck = false, sheet = false, canvas = false, design = false, page = '', studioView, studioViewTitle, ontoggleplugins, ontogglesettings, ontogglebenchmark, ontogglebrowser, onopenrecorder, onexported, oncanvasexport, oncanvasundo, oncanvasredo }: {
    toolsExpanded?: boolean
    toolWidth: number
    toolsOpen?: boolean
    onopen: (panel: Panel) => void
    onphone: () => void
    onreview: () => void
    onmailmerge?: () => void
    /** A text document is open: export, print and HTML design apply to it. */
    active: boolean
    /** A presentation is open: it brings its own export and present tools. */
    deck?: boolean
    /** A spreadsheet is open: the grid saves itself and reports its state here. */
    sheet?: boolean
    /** A canvas board is open: it manages its own save state, undo/redo, and export. */
    canvas?: boolean
    design?: boolean
    /** A plugin's workspace tab or page fills the canvas: its title stands in for the file name. */
    page?: string
    /** The studio view (Plugins, Benchmark) filling the canvas, and the title it shows here in place of the file name. */
    studioView: StudioViewId | null
    studioViewTitle: string
    ontoggleplugins: () => void
    ontogglesettings: () => void
    ontogglebenchmark: () => void
    onopenrecorder?: () => void
    ontogglebrowser?: () => void
    onexported: (file: { path: string; filename: string }) => void
    oncanvasexport?: () => void
    oncanvasundo?: () => void
    oncanvasredo?: () => void
  } = $props()
  $effect(() => {
    if (recorderFeature.enabled) untrack(() => void recorderStore.init())
    else untrack(() => recorderStore.dispose())
  })

  function openRecorder() {
    if (onopenrecorder) onopenrecorder()
    else window.dispatchEvent(new CustomEvent(RECORDER_COMMAND_EVENT, { detail: { action: 'open-studio' } }))
  }

  // Document tools step aside while a studio view fills the canvas.
  const studioOpen = $derived(!!studioView)
  const active = $derived(textOpen && !studioOpen)
  const canvasOpen = $derived(canvas && !studioOpen)
  // Outline applies to text documents; presentations/sheets/designs/canvases have their own structure.
  const outlineShown = $derived(active)
  // History is available for the file in the editor.
  const titleShown = $derived((textOpen || deck || sheet || canvas || design) && !studioOpen && !!studio.document)
  const browserActive = $derived(browserFeature.enabled && browserFeature.workspaceTabOpen && !!browserStore.activeFile && !studioOpen)
  const docked = $derived(layout.visible('files'))
  const onRight = $derived(layout.isRight('files'))
  const toggleLabel = $derived(toolsExpanded ? 'Collapse workspace tools' : 'Expand workspace tools')
  const aiDocument = $derived(browserActive ? browserStore.activeFile?.id : (titleShown ? studio.document?.id : undefined))
  const working = $derived(!docked && aiDocument ? presence.workingFiles(studio.projectId).get(aiDocument) : undefined)
  const aiLocked = $derived(titleShown && presence.locking(editor.draft?.document.id).length > 0)
  const editDisabled = $derived(editor.pagesView || studio.switching || editor.locked || aiLocked)
  const restoreDisabled = $derived(studio.switching || editor.locked || aiLocked)
  const fileTitle = $derived(studio.document?.title || (sheet ? 'Untitled spreadsheet' : design ? 'Untitled design' : canvas ? 'Untitled canvas' : t('untitled')))

  /** Reopens the collapsed Files sidebar and hands focus to its own collapse button. */
  async function showFiles() {
    layout.show('files', true)
    await tick()
    document.getElementById('files-collapse')?.focus({ preventScroll: true })
  }

  let skillDocument = $state<DocumentInput>()
  function saveAsSkill(close: () => void) {
    const doc = editor.draft?.document
    if (!doc) return
    close()
    skillDocument = { documentId: doc.id, title: doc.title, content: doc.body }
  }

  let exporting = false
  let notice = $state('')
  let exportFailed = $state(false)
  let exportError = $state('')
  let historyError = $state('')
  let moreError = $state('')
  let noticeTimer: ReturnType<typeof setTimeout>
  let recordingError = $state('')

  function reportRecordingError(message: string) {
    recordingError = message
    report(message, true)
  }

  $effect(() => {
    if (recordingError && (recorderStore.starting || recorderStore.state.state !== 'idle' || !recorderFeature.enabled)) {
      if (notice === recordingError) report('')
      recordingError = ''
    }
  })

  function loadExportOptions() {
    exportError = ''
    void exportOptions.load().catch(cause => {
      exportError = errorMessage(cause) || 'Could not load export options.'
    })
  }

  function loadHistoryOptions() {
    historyError = ''
    void historyOptions.load().catch(cause => {
      historyError = errorMessage(cause) || 'Could not load history.'
    })
  }

  function loadMoreOptions() {
    moreError = ''
    void moreOptions.load().catch(cause => {
      moreError = errorMessage(cause) || 'Could not load more options.'
    })
  }
  let headerEl = $state<HTMLElement>()
  let noticeEl = $state<HTMLDivElement>()

  function positionNotice() {
    if (!noticeEl || !headerEl) return
    const rect = headerEl.getBoundingClientRect()
    const vw = window.innerWidth
    const vh = window.innerHeight
    const w = noticeEl.offsetWidth || 0
    const h = noticeEl.offsetHeight || 0
    let top = docked ? rect.top + 8 : rect.bottom + 6
    top = Math.max(8, Math.min(top, Math.max(8, vh - h - 8)))
    if (docked && !onRight) {
      const left = Math.max(8, Math.min(rect.right + 6, Math.max(8, vw - w - 8)))
      noticeEl.style.left = `${left}px`
      noticeEl.style.right = 'auto'
    } else if (docked && onRight) {
      const left = Math.max(8, Math.min(rect.left - w - 6, Math.max(8, vw - w - 8)))
      noticeEl.style.left = `${left}px`
      noticeEl.style.right = 'auto'
    } else {
      const right = Math.max(8, Math.min(vw - rect.right + 8, Math.max(8, vw - w - 8)))
      noticeEl.style.right = `${right}px`
      noticeEl.style.left = 'auto'
    }
    noticeEl.style.top = `${top}px`
  }

  $effect(() => {
    const message = notice
    const el = noticeEl
    void [docked, onRight, toolWidth]
    if (!el || typeof el.showPopover !== 'function') return
    if (!message) {
      try { if (el.matches(':popover-open')) el.hidePopover() } catch { /* Already closed. */ }
      return
    }
    try { if (!el.matches(':popover-open')) el.showPopover() } catch { /* Detached or unsupported. */ }
    positionNotice()
    if (browserFeature.enabled) untrack(() => browserStore.requestBoundsSync())
    const onMove = () => {
      positionNotice()
      if (browserFeature.enabled) untrack(() => browserStore.requestBoundsSync())
    }
    window.addEventListener('resize', onMove)
    window.addEventListener('scroll', onMove, true)
    return () => {
      window.removeEventListener('resize', onMove)
      window.removeEventListener('scroll', onMove, true)
      if (browserFeature.enabled) untrack(() => browserStore.requestBoundsSync())
    }
  })
  // The popovers and version preview load on first use.
  const exportOptions = lazy(() => import('../popovers/ExportOptions.svelte'))
  const historyOptions = lazy(() => import('../popovers/HistoryOptions.svelte'))
  const moreOptions = lazy(() => import('../popovers/MoreOptions.svelte'))
  const snapshotPreview = lazy(() => import('./SnapshotPreview.svelte'))
  let previewBusy = $state(false)
  let previewError = $state('')
  let previewReady = $state(false)
  const previewTarget = $derived(historyPreview.target)
  const previewTitle = $derived(previewTarget?.title || t('snapshot'))
  const restoreLabel = $derived(previewTarget?.turn ? 'Revert to before this turn' : 'Restore this version')
  onDestroy(() => clearTimeout(noticeTimer))

  $effect(() => {
    const id = studio.document?.id
    if (previewTarget && previewTarget.documentId !== id) {
      historyPreview.close()
      previewError = ''
      previewReady = false
    }
  })

  $effect(() => {
    if (!previewTarget) {
      previewError = ''
      previewReady = false
      return
    }
    previewError = ''
    previewReady = false
    void snapshotPreview.load().catch(cause => { previewError = errorMessage(cause) })
  })

  function closePreview() {
    if (previewBusy) return
    historyPreview.close()
    previewError = ''
    previewReady = false
  }

  async function restorePreview() {
    const target = previewTarget
    if (!target || previewBusy || !previewReady || restoreDisabled) return
    previewBusy = true
    previewError = ''
    try {
      if (await editor.restore(target.fromRevisionId)) {
        historyPreview.close()
        report(t('revisionRestored'))
      } else {
        previewError = editor.error || t('resolveFirst')
      }
    } catch (cause) {
      previewError = errorMessage(cause)
    } finally {
      previewBusy = false
    }
  }

  function report(message: string, failed = false) {
    clearTimeout(noticeTimer)
    notice = message
    exportFailed = failed
    if (message) noticeTimer = setTimeout(() => { notice = '' }, failed ? 9000 : 5000)
  }

  async function runExport(close: () => void, format?: ExportFormat | ExportFormatEntry) {
    const id = editor.draft?.document.id
    if (!id || exporting || studio.switching) return
    close()
    exporting = true
    report('')
    try {
      if (format) {
        await exportFile(id, format)
      } else if (!await editor.flush()) {
        report(editor.error || t('resolveBeforeExport'), true)
      } else if (await printDocument(id)) {
        report(t('printed'))
      }
    } catch (cause) {
      report(errorMessage(cause), true)
    } finally {
      exporting = false
    }
  }

  async function openMailMerge(close: () => void) {
    const id = editor.draft?.document.id
    if (!id || exporting || studio.switching) return
    close()
    report('')
    if (!await editor.flush()) {
      report(editor.error || t('resolveBeforeExport'), true)
      return
    }
    onmailmerge?.()
  }

  /** Runs a file export through the pipeline the Files sidebar shares. */
  async function exportFile(id: string, format: ExportFormat | ExportFormatEntry) {
    const outcome = await exportDocumentUnified({ id }, format)
    if (outcome.status === 'unsaved') report(editor.error || t('resolveBeforeExport'), true)
    else if (outcome.status === 'cancelled') report('Export cancelled')
    else if (outcome.status === 'saved') onexported({ path: outcome.path, filename: outcome.filename })
  }

  const visibleButtons = $derived(plugins.mastheadButtons.filter(button => plugins.isVisible(button)))
  // A view is offered for the open item, in the modes it names (Docs unless it says otherwise).
  const itemOpen = $derived((textOpen || deck || sheet || canvas || design) && !studioOpen)
  const itemMode = $derived(deck ? 'presentations' as const : sheet ? 'spreadsheets' as const : design ? 'designs' as const : canvas ? 'canvases' as const : 'documents' as const)
  const visibleViews = $derived(itemOpen
    ? plugins.documentViews.filter(view => plugins.offeredIn(view, itemMode) && plugins.isVisible(view)) : [])

  const showBrowserToggle = $derived(browserFeature.enabled && !browserFeature.workspaceTabOpen)

  /** ⌘P / Ctrl+P prints the open document, as the Export popover advertises. */
  function printShortcut(event: KeyboardEvent) {
    if (event.key.toLowerCase() !== 'p' || !(event.metaKey || event.ctrlKey) || event.shiftKey ||
        event.altKey || event.isComposing) return
    event.preventDefault()
    if (!event.repeat && active) void runExport(() => {})
  }
  // Export stays in the status bar independently of the expandable document strip.
  export function documentExport() { return exportMenu }
  export function documentControls() { return documentStrip }
</script>

{#if skillDocument}
  <SaveAsSkillModal input={skillDocument} onclose={() => { skillDocument = undefined }} />
{/if}

{#snippet exportMenu(compact = false)}
  {#if active}
    <Popover label={t('export')} title={t('exportFormats')} triggerClass={compact ? 'icon ghost quick-export' : 'export-trigger'} disabled={studio.switching} width="16rem"
      onopen={loadExportOptions}>
      {#snippet trigger()}<FileDown size={compact ? 16 : 14} strokeWidth={1.75} />{#if !compact}{t('export')}{:else if docked}<span class="action-label">{t('export')}</span>{/if}{/snippet}
      {#snippet children(close)}
        {#if exportOptions.component}
          <exportOptions.component onexport={format => void runExport(close, format)}
            onpluginexport={format => void runExport(close, format)}
            onsaveasskill={() => saveAsSkill(close)}
            showMailMerge={active && !deck && !sheet && !!onmailmerge}
            onmailmerge={onmailmerge ? () => void openMailMerge(close) : undefined} />
        {:else if exportError}
          <div class="more-load-error" role="alert">
            <span>{exportError}</span>
            <button type="button" class="ghost sm" onclick={loadExportOptions}>Retry</button>
          </div>
        {:else}
          <p class="popover-empty" role="status">Loading…</p>
        {/if}
      {/snippet}
    </Popover>
  {:else if canvasOpen && oncanvasexport}
    <button type="button" class={compact ? 'icon ghost quick-export' : 'export-trigger'} aria-label={t('export')} title="Export JSON Canvas (.canvas)"
      disabled={studio.switching} onclick={() => oncanvasexport()}>
      <FileDown size={compact ? 16 : 14} strokeWidth={1.75} />{#if !compact}{t('export')}{:else if docked}<span class="action-label">{t('export')}</span>{/if}
    </button>
  {/if}
{/snippet}

{#snippet historyMenu(inRail = false)}
  {#if titleShown}
    {#key studio.document?.id}
      <Popover label={t('history')} triggerClass="icon ghost quick-history" disabled={studio.switching || aiLocked} width="23.5rem"
        onopen={loadHistoryOptions}>
        {#snippet trigger()}<History size={16} strokeWidth={1.75} />{#if inRail}<span class="action-label">History</span>{/if}{/snippet}
        {#snippet children(close)}
          {#if historyOptions.component}
            <historyOptions.component onclose={close} />
          {:else if historyError}
            <div class="more-load-error" role="alert">
              <span>{historyError}</span>
              <button type="button" class="ghost sm" onclick={loadHistoryOptions}>Retry</button>
            </div>
          {:else}
            <p class="popover-empty" role="status">{t('loadingHistory')}</p>
          {/if}
        {/snippet}
      </Popover>
    {/key}
  {/if}
{/snippet}

{#snippet editingCommands(close: () => void, inline: boolean)}
  {@const buttonClass = inline ? 'icon ghost' : 'ghost popover-row'}
  <button type="button" class={buttonClass} aria-label="Undo" title="Undo" disabled={editDisabled || !editor.canUndo}
    onpointerdown={event => { if (inline) event.preventDefault() }} onclick={() => { close(); editor.undo() }}><Undo2 size={15} />{#if !inline}Undo{/if}</button>
  <button type="button" class={buttonClass} aria-label="Redo" title="Redo" disabled={editDisabled || !editor.canRedo}
    onpointerdown={event => { if (inline) event.preventDefault() }} onclick={() => { close(); editor.redo() }}><Redo2 size={15} />{#if !inline}Redo{/if}</button>
  <button type="button" class={buttonClass} aria-label="Page setup" title="Page setup" disabled={editDisabled}
    onclick={() => { close(); editor.pageSetup = 'page' }}><FileCog size={15} />{#if !inline}Page setup{/if}</button>
{/snippet}

{#snippet documentStrip()}
  {@render editingCommands(() => {}, true)}
  <button type="button" class="icon ghost" aria-label={t('templates')} title={t('templates')} disabled={studio.switching}
    onclick={() => onopen('templates')}><LayoutTemplate size={15} /></button>
  {@render historyMenu()}
{/snippet}

<svelte:window onkeydown={printShortcut} />

<header class="masthead" class:docked class:expanded={docked && toolsExpanded} class:onRight
  bind:this={headerEl} style:inline-size={docked ? toolWidth + 'px' : undefined}>
  {#if !docked}
    <div class="masthead-lead">
      <button id="files-toggle" class="icon ghost" type="button" aria-label="Show files" title="Show files (⌘\ / Ctrl+\)"
        aria-expanded="false" onclick={() => void showFiles()}>
        {#if onRight}
          <PanelRightOpen size={16} strokeWidth={1.75} />
        {:else}
          <PanelLeftOpen size={16} strokeWidth={1.75} />
        {/if}
      </button>
    </div>
    <div class="masthead-title" class:live={!!working} role="group" aria-label="Open file">
      {#if studioOpen}
        {#if studioView !== 'settings'}<bdi class="file-title">{studioViewTitle}</bdi>{/if}
      {:else if page}
        <bdi class="file-title" dir="auto" title={page}>{page}</bdi>
      {:else if titleShown}
        <bdi class="file-title" dir="auto" title={fileTitle}>{fileTitle}</bdi>
      {/if}
      {#if browserActive || titleShown}
        <FileSaveStatus browser={browserActive} {sheet} {canvas} {onreview} />
      {/if}
      {#if working && aiDocument}
        <AIIndicator documentId={aiDocument} run={working} noun={browserActive ? 'browser workspace' : sheet ? 'spreadsheet' : deck ? 'presentation' : design ? 'design' : canvas ? 'canvas' : 'document'} />
      {/if}
    </div>
  {/if}
  {#if docked}
    <button type="button" class="ghost rail-toggle" title={toggleLabel} aria-label={toggleLabel}
      aria-expanded={toolsExpanded} onclick={() => toolsExpanded = !toolsExpanded}>
      {#if toolsExpanded !== onRight}<ChevronsLeft size={16} />{:else}<ChevronsRight size={16} />{/if}
      {#if toolsExpanded}<span>Collapse</span>{/if}
    </button>
  {/if}
  <nav class="masthead-actions" aria-label={t('studioTools')}>
    <div class="masthead-group">
      {@render exportMenu(true)}
      {#each visibleViews as view (view.key)}
        {@const ViewIcon = resolvePluginIcon(view.icon)}
        <button type="button" class="ghost labelled plugin-button" aria-label={view.label} aria-pressed={plugins.activeDocumentViewId === view.key}
          title={view.label} disabled={studio.switching}
          onclick={() => plugins.openDocumentView(plugins.activeDocumentViewId === view.key ? null : view.key)}>
          <ViewIcon size={15} strokeWidth={1.75} /><span class="action-label" dir="auto">{view.label}</span>
        </button>
      {/each}
      {#each visibleButtons as button (button.key)}
        {@const ButtonIcon = button.icon || docked ? resolvePluginIcon(button.icon || 'Puzzle') : null}
        {#if button.popover}
          <Popover label={button.label} title={button.title || button.label} triggerClass="ghost labelled plugin-button" width="14rem">
            {#snippet trigger()}{#if ButtonIcon}<ButtonIcon size={15} strokeWidth={1.75} />{/if}<span class="action-label" dir="auto">{button.label}</span>{/snippet}
            {#snippet children(close)}
              {#each plugins.popoverItems(button) as item, index (index)}
                {@const ItemIcon = item.icon ? resolvePluginIcon(item.icon) : null}
                <button type="button" class="ghost popover-row" onclick={() => { close(); plugins.runPopoverItem(button, item) }}>
                  {#if ItemIcon}<ItemIcon size={15} strokeWidth={1.75} />{/if}<span dir="auto">{item.label}</span>
                </button>
              {:else}
                <p class="popover-empty">No actions</p>
              {/each}
            {/snippet}
          </Popover>
        {:else}
          <button type="button" class="ghost labelled plugin-button" title={button.title || button.label}
            aria-label={button.title || button.label} aria-pressed={button.active ? plugins.isActive(button) : undefined}
            onpointerdown={event => event.preventDefault()} onclick={() => plugins.runMastheadButton(button)}>
            {#if ButtonIcon}<ButtonIcon size={15} strokeWidth={1.75} />{/if}<span class="action-label" dir="auto">{button.label}</span>
          </button>
        {/if}
      {/each}
      {#if showBrowserToggle}
        <button id="browser-pane-toggle" type="button" class="ghost labelled" aria-label="Toggle Browser side pane"
          aria-pressed={browserStore.sidePaneOpen} title="Toggle Browser side pane"
          onclick={() => { if (ontogglebrowser) ontogglebrowser(); else browserStore.toggleSidePane() }}>
          <Globe size={15} strokeWidth={1.75} /><span class="action-label">Browser</span>
        </button>
      {/if}
      {#if !toolsOpen}{@render historyMenu(docked)}{/if}
      {#if recorderFeature.enabled && recorderStore.state.state === 'idle' && !recorderStore.starting}
        <RecordPopover onopenstudio={openRecorder} onerror={reportRecordingError} {docked} />
      {/if}
      <UpdateButton {updates} />
    </div>
    <div class="masthead-group workspace-shortcuts">
      <button id="settings-toggle" type="button" class="icon ghost" aria-pressed={studioView === 'settings'}
        title={t('settings')} aria-label={t('settings')} onclick={ontogglesettings}>
        <Settings size={16} strokeWidth={1.75} />{#if docked}<span class="action-label">{t('settings')}</span>{/if}
      </button>
      <button type="button" class="icon ghost" title={phone.label} aria-label={phone.label} aria-pressed={phone.active}
        disabled={phone.state === 'checking' || (studio.switching && !phone.active)} onclick={onphone}>
        {#if phone.state === 'connected'}<SmartphoneNfc size={16} strokeWidth={1.75} />
        {:else if phone.state === 'disconnected'}<WifiOff size={16} strokeWidth={1.75} />
        {:else}<Smartphone size={16} strokeWidth={1.75} />{/if}
        {#if docked}<span class="action-label">Phone</span>{/if}
      </button>
      <button id="plugins-toggle" type="button" class="icon ghost" aria-label={t('plugins')} aria-pressed={studioView === 'plugins'}
        title={t('pluginsOpenTitle')} onclick={ontoggleplugins}>
        <Puzzle size={16} strokeWidth={1.75} />{#if docked}<span class="action-label">{t('plugins')}</span>{/if}
      </button>
      <button id="benchmark-toggle" type="button" class="icon ghost" aria-label={t('benchmark')} aria-pressed={studioView === 'benchmark'}
        title={t('benchmarkOpenTitle')} onclick={ontogglebenchmark}>
        <Gauge size={16} strokeWidth={1.75} />{#if docked}<span class="action-label">{t('benchmark')}</span>{/if}
      </button>
      <Popover label={t('moreTools')} triggerClass="icon ghost workspace-more" width="19rem"
        onopen={loadMoreOptions}>
        {#snippet trigger()}<Ellipsis size={16} strokeWidth={1.75} />{#if docked}<span class="action-label">More</span>{/if}{/snippet}
        {#snippet children(close)}
          {#if active && !toolsOpen}
            <div class="edit-tools">{@render editingCommands(close, false)}</div>
            <hr class="popover-divider" />
          {:else if canvasOpen && (oncanvasundo || oncanvasredo)}
            <div class="edit-tools">
              <button type="button" class="ghost popover-row" aria-label="Undo" title="Undo" disabled={studio.switching || !canvasStatus.canUndo}
                onclick={() => { close(); oncanvasundo?.() }}><Undo2 size={15} />Undo</button>
              <button type="button" class="ghost popover-row" aria-label="Redo" title="Redo" disabled={studio.switching || !canvasStatus.canRedo}
                onclick={() => { close(); oncanvasredo?.() }}><Redo2 size={15} />Redo</button>
            </div>
            <hr class="popover-divider" />
          {/if}
          {#if moreOptions.component}
            <moreOptions.component outline={outlineShown} onclose={close} onselect={panel => {
              close()
              onopen(panel)
            }} />
          {:else if moreError}
            <div class="more-load-error" role="alert">
              <span>{moreError}</span>
              <button type="button" class="ghost sm" onclick={loadMoreOptions}>Retry</button>
            </div>
          {/if}
        {/snippet}
      </Popover>
    </div>
  </nav>
  <div class="export-notice" class:error={exportFailed} bind:this={noticeEl} data-browser-cutout={notice ? '8' : undefined} popover="manual" dir="auto" role={exportFailed ? 'alert' : 'status'}>{notice}</div>
</header>

{#if previewTarget}
  <Modal title={previewTitle} size="wide" onclose={closePreview} footer={previewFooter}>
    {#if snapshotPreview.component}
      {#key previewTarget.fromRevisionId + ':' + previewTarget.toRevisionId}
        <snapshotPreview.component
          documentId={previewTarget.documentId}
          fromRevisionId={previewTarget.fromRevisionId}
          toRevisionId={previewTarget.toRevisionId}
          initialTab={previewTarget.initialTab}
          revision={previewTarget.revision}
          turn={previewTarget.turn}
          onready={ready => { previewReady = ready }}
          onerror={message => { previewError = message }}
        />
      {/key}
    {:else if !previewError}
      <p role="status">{t('loadingHistory')}</p>
    {/if}
    {#if previewError}<p class="error" role="alert">{previewError}</p>{/if}
  </Modal>
{/if}

{#snippet previewFooter()}
  <button type="button" disabled={previewBusy} onclick={closePreview}>{t('cancel')}</button>
  <button class="primary" type="button" disabled={previewBusy || !previewReady || !snapshotPreview.component || restoreDisabled}
    onclick={() => void restorePreview()}>
    <RotateCcw size={14} strokeWidth={1.75} /> {restoreLabel}
  </button>
{/snippet}

<style>
  .edit-tools { display: flex; flex-wrap: wrap; gap: 2px; }
  .edit-tools button { flex: 1 0 auto; inline-size: auto; justify-content: center; padding-inline: 4px; }
  .plugin-button { flex: 0 1 auto; min-inline-size: 0; max-inline-size: 11rem; padding-inline: 8px; }
  .plugin-button :global(svg) { flex: none; }
  .plugin-button span { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .popover-empty { padding: 6px 8px; color: var(--muted); font-size: var(--fs-12); }
  .more-load-error {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 8px;
    color: var(--danger);
    font-size: var(--fs-12);
  }

  .export-notice {
    position: fixed;
    inset: auto;
    z-index: 20;
    margin: 0;
    border: 0;
    padding: 0;
    background: transparent;
    color: inherit;
    inline-size: max-content;
    max-inline-size: min(28rem, calc(100vw - 16px));
    overflow-wrap: anywhere;
    pointer-events: none;
    font-size: .8125rem;
  }
  .export-notice:not(:empty) {
    padding: 8px 12px;
    border-radius: var(--r-control);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
  }
  .export-notice.error:not(:empty) { color: var(--danger); }
</style>
