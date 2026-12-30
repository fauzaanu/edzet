<script lang="ts">
  import { Button, IconButton, PanelFrame, type Choice } from '../ui'
  import { onDestroy, tick, untrack, type Snippet } from 'svelte'
  import { t } from '../i18n.svelte'
  import { ChevronsLeft, ChevronsRight, Ellipsis, FileDown, FileCog, Globe, History, Palette, Gauge, LayoutTemplate, Settings, Smartphone, SmartphoneNfc, WifiOff, PanelLeftOpen, PanelRightOpen, Puzzle, Redo2, RotateCcw, Undo2 } from '@lucide/svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { canvasStatus } from '../canvas/canvasStatus.svelte'
  import { editor } from '../stores/editor.svelte'
  import { historyPreview } from '../stores/historyPreview.svelte'
  import { phone } from '../stores/phone.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { layout, type LeftSlotId, type PanelId, type WorkspaceTool } from '../stores/layout.svelte'
  import { settings } from '../stores/settings.svelte'
  import DockPanel from './DockPanel.svelte'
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
  let { shell, toolsExpanded = $bindable(false), toolWidth, toolsOpen = false, onopen, onphone, onreview, onmailmerge, active: textOpen, deck = false, sheet = false, canvas = false, design = false, page = '', studioView, studioViewTitle, ontoggleplugins, ontogglesettings, ontogglebenchmark, ontogglebrowser, onexported, canvasExport, oncanvasundo, oncanvasredo, toolLayoutOptions, ontoollayout, ontooldrag, ontooldragend }: {
    /** Keep one owner for dialogs and tool state while the shell moves the rail. */
    shell?: Snippet<[Snippet, Snippet<[boolean?, (PanelId | 'tools')?]>, Snippet]>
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
    ontogglebrowser?: () => void
    onexported: (file: { path: string; filename: string }) => void
    canvasExport?: Snippet<[() => void]>
    oncanvasundo?: () => void
    oncanvasredo?: () => void
    toolLayoutOptions?: readonly Choice<string>[]
    ontoollayout?: (action: string) => void
    ontooldrag?: (id: LeftSlotId, event: DragEvent) => void
    ontooldragend?: () => void
  } = $props()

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
  // The tool panels and version preview load on first use.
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

  /** ⌘P / Ctrl+P prints the open document, as the Export panel advertises. */
  function printShortcut(event: KeyboardEvent) {
    if (event.key.toLowerCase() !== 'p' || !(event.metaKey || event.ctrlKey) || event.shiftKey ||
        event.altKey || event.isComposing) return
    event.preventDefault()
    if (!event.repeat && active) void runExport(() => {})
  }
  // Export stays in the status bar independently of the expandable document strip.
  export function documentExport() { return exportMenu }
  export function documentControls() { return documentStrip }

  const preferences = lazy(() => import('./AppearanceSection.svelte'))
  let preferenceError = $state('')
  function loadPreferences() {
    preferenceError = ''
    void preferences.load().catch(cause => { preferenceError = errorMessage(cause) })
  }
  let preferencePanel = $state<ReturnType<typeof import('./AppearanceSection.svelte').default>>()
  let trigger: HTMLElement | null = null

  export function showCanvasExport() {
    if (canvasOpen) void selectTool('export', document.activeElement instanceof HTMLElement ? document.activeElement : null, false)
  }

  async function selectTool(tool: WorkspaceTool, button: HTMLElement | null, toggle = true) {
    trigger = button
    if (toggle || layout.tool !== tool) layout.selectTool(tool)
    await tick()
    if (layout.tool === tool) document.querySelector<HTMLElement>('#workspace-tool header button')?.focus()
  }

  async function closeTool() {
    const tool = layout.tool
    layout.selectTool(null)
    await tick()
    if (layout.tool || document.querySelector('dialog[open]')) return
    const button = trigger?.isConnected ? trigger : document.querySelector<HTMLElement>('[data-tool="' + tool + '"]')
    button?.focus()
  }

  function dismissTool(event: KeyboardEvent) {
    if (!layout.tool || event.defaultPrevented || event.isComposing || event.keyCode === 229 || event.key !== 'Escape') return
    if (!(event.target instanceof Element) || !event.target.closest('#workspace-tool') ||
        event.target.closest('dialog, :popover-open') || document.querySelector(':popover-open')) return
    event.preventDefault()
    if (!preferencePanel?.dismiss()) closeTool()
  }

  export async function revealAppearance(control: string) {
    if (layout.tool !== 'appearance') {
      trigger = null
      layout.selectTool('appearance')
    }
    await preferences.load()
    await tick()
    if (control) await preferencePanel?.reveal(control)
  }

  $effect(() => {
    if (layout.tool === 'history') {
      if (titleShown) loadHistoryOptions()
      else layout.selectTool(null)
    } else if (layout.tool === 'export') {
      if (active) loadExportOptions()
      else if (!canvasOpen) layout.selectTool(null)
    } else if (layout.tool === 'appearance') {
      loadPreferences()
      untrack(() => void settings.loadSystemFonts())
    }
  })
</script>

{#if skillDocument}
  <SaveAsSkillModal input={skillDocument} onclose={() => { skillDocument = undefined }} />
{/if}

{#snippet exportMenu(compact = false)}
  {#if active || (canvasOpen && canvasExport)}
    <Button variant={compact ? 'ghost' : 'secondary'} class={compact ? 'icon quick-export' : 'export-trigger'}
      aria-label={t('export')} title={t('exportFormats')} disabled={studio.switching} data-tool="export"
      aria-expanded={layout.tool === 'export'} aria-controls={layout.tool === 'export' ? 'workspace-tool' : undefined}
      onclick={event => void selectTool('export', event.currentTarget)}>
      <FileDown size={compact ? 16 : 14} strokeWidth={1.75} />{#if !compact}{t('export')}{:else if docked}<span class="action-label">{t('export')}</span>{/if}
    </Button>
  {/if}
{/snippet}

{#snippet historyMenu(inRail = false)}
  {#if titleShown}
    <IconButton label={t('history')} class="quick-history" disabled={studio.switching || aiLocked} data-tool="history"
      aria-expanded={layout.tool === 'history'} aria-controls={layout.tool === 'history' ? 'workspace-tool' : undefined}
      onclick={event => void selectTool('history', event.currentTarget)}>
      <History size={16} strokeWidth={1.75} />{#if inRail}<span class="action-label">History</span>{/if}
    </IconButton>
  {/if}
{/snippet}

{#snippet toolDock(stacked = false, resizeId?: PanelId | 'tools')}
  {#if layout.tool && layout.toolStacked === stacked}
    {@const tool = layout.tool}
    <DockPanel id="tools" side="left" width={layout.toolWidth} {stacked} {resizeId}
      label={tool === 'appearance' ? 'Appearance' : t(tool)}
      layoutOptions={toolLayoutOptions} onlayoutaction={ontoollayout}
      ondrag={ontooldrag} ondragend={ontooldragend}
      onclose={closeTool}>
      {#if tool === 'appearance'}
        {#if preferences.component}
          <preferences.component bind:this={preferencePanel}
            onscrolltop={() => document.querySelector('#workspace-tool .dock-content')?.scrollTo(0, 0)} />
        {:else if preferenceError}
          <div class="more-load-error" role="alert">
            <span>{preferenceError}</span>
            <Button variant="ghost" size="sm" onclick={loadPreferences}>Retry</Button>
          </div>
        {:else}
          <p role="status">Loading…</p>
        {/if}
      {:else if tool === 'history'}
        {#key studio.document?.id}
          {#if historyOptions.component}
            <historyOptions.component onclose={closeTool} />
          {:else if historyError}
            <div class="more-load-error" role="alert">
              <span>{historyError}</span>
              <Button variant="ghost" size="sm" onclick={loadHistoryOptions}>Retry</Button>
            </div>
          {:else}
            <p class="popover-empty" role="status">{t('loadingHistory')}</p>
          {/if}
        {/key}
      {:else if canvasOpen}
        {@render canvasExport?.(closeTool)}
      {:else if exportOptions.component}
        <exportOptions.component onexport={format => void runExport(closeTool, format)}
          onpluginexport={format => void runExport(closeTool, format)}
          onsaveasskill={() => saveAsSkill(closeTool)}
          showMailMerge={active && !deck && !sheet && !!onmailmerge}
          onmailmerge={onmailmerge ? () => void openMailMerge(closeTool) : undefined} />
      {:else if exportError}
        <div class="more-load-error" role="alert">
          <span>{exportError}</span>
          <Button variant="ghost" size="sm" onclick={loadExportOptions}>Retry</Button>
        </div>
      {:else}
        <p class="popover-empty" role="status">Loading…</p>
      {/if}
    </DockPanel>
  {/if}
{/snippet}

{#snippet editingCommands(close: () => void, inline: boolean)}
  {@const buttonClass = inline ? 'icon' : 'popover-row'}
  <Button variant="ghost" class={buttonClass} aria-label="Undo" title="Undo" disabled={editDisabled || !editor.canUndo}
    onpointerdown={event => { if (inline) event.preventDefault() }} onclick={() => { close(); editor.undo() }}><Undo2 size={15} />{#if !inline}Undo{/if}</Button>
  <Button variant="ghost" class={buttonClass} aria-label="Redo" title="Redo" disabled={editDisabled || !editor.canRedo}
    onpointerdown={event => { if (inline) event.preventDefault() }} onclick={() => { close(); editor.redo() }}><Redo2 size={15} />{#if !inline}Redo{/if}</Button>
  <Button variant="ghost" class={buttonClass} aria-label="Page setup" title="Page setup" disabled={editDisabled}
    onclick={() => { close(); editor.pageSetup = 'page' }}><FileCog size={15} />{#if !inline}Page setup{/if}</Button>
{/snippet}

{#snippet documentStrip()}
  {@render editingCommands(() => {}, true)}
  <IconButton label={t('templates')} title={t('templates')} disabled={studio.switching}
    onclick={() => onopen('templates')}><LayoutTemplate size={15} /></IconButton>
  {@render historyMenu()}
{/snippet}

<svelte:window onkeydown={event => { printShortcut(event); dismissTool(event) }} />

{#snippet toolbar()}
<header class="masthead" class:docked class:expanded={docked && toolsExpanded} class:onRight
  bind:this={headerEl} style:inline-size={docked ? toolWidth + 'px' : undefined}>
  {#if !docked}
    <div class="masthead-lead">
      <IconButton id="files-toggle" label="Show files" title="Show files (⌘\ / Ctrl+\)"
        aria-expanded="false" onclick={() => void showFiles()}>
        {#if onRight}
          <PanelRightOpen size={16} strokeWidth={1.75} />
        {:else}
          <PanelLeftOpen size={16} strokeWidth={1.75} />
        {/if}
      </IconButton>
    </div>
    {@render fileHeading()}
  {/if}
  {#if docked}
    <PanelFrame />
    <div class="rail-header">
      <IconButton class="rail-toggle" label={toggleLabel} title={toggleLabel}
        aria-expanded={toolsExpanded} onclick={() => toolsExpanded = !toolsExpanded}>
        {#if toolsExpanded !== onRight}<ChevronsLeft size={16} strokeWidth={1.75} />{:else}<ChevronsRight size={16} strokeWidth={1.75} />{/if}
      </IconButton>
    </div>
  {/if}
  <nav class="masthead-actions" aria-label={t('studioTools')}>
    <div class="masthead-group">
      {@render exportMenu(true)}
      {#each visibleViews as view (view.key)}
        {@const ViewIcon = resolvePluginIcon(view.icon)}
        <Button variant="ghost" class="labelled plugin-button" aria-label={view.label} aria-pressed={plugins.activeDocumentViewId === view.key}
          title={view.label} disabled={studio.switching}
          onclick={() => plugins.openDocumentView(plugins.activeDocumentViewId === view.key ? null : view.key)}>
          <ViewIcon size={15} strokeWidth={1.75} /><span class="action-label" dir="auto">{view.label}</span>
        </Button>
      {/each}
      {#each visibleButtons as button (button.key)}
        {@const ButtonIcon = button.icon || docked ? resolvePluginIcon(button.icon || 'Puzzle') : null}
        {#if button.popover}
          <Popover label={button.label} title={button.title || button.label} triggerClass="ghost labelled plugin-button" width="14rem">
            {#snippet trigger()}{#if ButtonIcon}<ButtonIcon size={15} strokeWidth={1.75} />{/if}<span class="action-label" dir="auto">{button.label}</span>{/snippet}
            {#snippet children(close)}
              {#each plugins.popoverItems(button) as item, index (index)}
                {@const ItemIcon = item.icon ? resolvePluginIcon(item.icon) : null}
                <Button variant="ghost" class="popover-row" onclick={() => { close(); plugins.runPopoverItem(button, item) }}>
                  {#if ItemIcon}<ItemIcon size={15} strokeWidth={1.75} />{/if}<span dir="auto">{item.label}</span>
                </Button>
              {:else}
                <p class="popover-empty">No actions</p>
              {/each}
            {/snippet}
          </Popover>
        {:else}
          <Button variant="ghost" class="labelled plugin-button" title={button.title || button.label}
            aria-label={button.title || button.label} aria-pressed={button.active ? plugins.isActive(button) : undefined}
            onpointerdown={event => event.preventDefault()} onclick={() => plugins.runMastheadButton(button)}>
            {#if ButtonIcon}<ButtonIcon size={15} strokeWidth={1.75} />{/if}<span class="action-label" dir="auto">{button.label}</span>
          </Button>
        {/if}
      {/each}
      {#if showBrowserToggle}
        <Button variant="ghost" class="labelled" id="browser-pane-toggle" aria-label="Toggle Browser side pane"
          aria-pressed={browserStore.sidePaneOpen} title="Toggle Browser side pane"
          onclick={() => { if (ontogglebrowser) ontogglebrowser(); else browserStore.toggleSidePane() }}>
          <Globe size={15} strokeWidth={1.75} /><span class="action-label">Browser</span>
        </Button>
      {/if}
      {#if !toolsOpen}{@render historyMenu(docked)}{/if}
      <UpdateButton {updates} />
    </div>
    <div class="masthead-group workspace-shortcuts">
      <IconButton label="Appearance" data-tool="appearance" aria-expanded={layout.tool === 'appearance'}
        aria-controls={layout.tool === 'appearance' ? 'workspace-tool' : undefined}
        onclick={event => void selectTool('appearance', event.currentTarget)}>
        <Palette size={16} strokeWidth={1.75} />{#if docked}<span class="action-label">Appearance</span>{/if}
      </IconButton>
      <IconButton id="settings-toggle" aria-pressed={studioView === 'settings'}
        title={t('settings')} label={t('settings')} onclick={ontogglesettings}>
        <Settings size={16} strokeWidth={1.75} />{#if docked}<span class="action-label">{t('settings')}</span>{/if}
      </IconButton>
      <IconButton title={phone.label} label={phone.label} aria-pressed={phone.active}
        disabled={phone.state === 'checking' || (studio.switching && !phone.active)} onclick={onphone}>
        {#if phone.state === 'connected'}<SmartphoneNfc size={16} strokeWidth={1.75} />
        {:else if phone.state === 'disconnected'}<WifiOff size={16} strokeWidth={1.75} />
        {:else}<Smartphone size={16} strokeWidth={1.75} />{/if}
        {#if docked}<span class="action-label">Phone</span>{/if}
      </IconButton>
      <IconButton id="plugins-toggle" label={t('plugins')} aria-pressed={studioView === 'plugins'}
        title={t('pluginsOpenTitle')} onclick={ontoggleplugins}>
        <Puzzle size={16} strokeWidth={1.75} />{#if docked}<span class="action-label">{t('plugins')}</span>{/if}
      </IconButton>
      <IconButton id="benchmark-toggle" label={t('benchmark')} aria-pressed={studioView === 'benchmark'}
        title={t('benchmarkOpenTitle')} onclick={ontogglebenchmark}>
        <Gauge size={16} strokeWidth={1.75} />{#if docked}<span class="action-label">{t('benchmark')}</span>{/if}
      </IconButton>
      <Popover label={t('moreTools')} triggerClass="icon ghost workspace-more" width="19rem"
        onopen={loadMoreOptions}>
        {#snippet trigger()}<Ellipsis size={16} strokeWidth={1.75} />{#if docked}<span class="action-label">More</span>{/if}{/snippet}
        {#snippet children(close)}
          {#if active && !toolsOpen}
            <div class="edit-tools">{@render editingCommands(close, false)}</div>
            <hr class="popover-divider" />
          {:else if canvasOpen && (oncanvasundo || oncanvasredo)}
            <div class="edit-tools">
              <Button variant="ghost" class="popover-row" aria-label="Undo" title="Undo" disabled={studio.switching || !canvasStatus.canUndo}
                onclick={() => { close(); oncanvasundo?.() }}><Undo2 size={15} />Undo</Button>
              <Button variant="ghost" class="popover-row" aria-label="Redo" title="Redo" disabled={studio.switching || !canvasStatus.canRedo}
                onclick={() => { close(); oncanvasredo?.() }}><Redo2 size={15} />Redo</Button>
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
              <Button variant="ghost" size="sm" onclick={loadMoreOptions}>Retry</Button>
            </div>
          {/if}
        {/snippet}
      </Popover>
    </div>
  </nav>
  <div class="export-notice" class:error={exportFailed} bind:this={noticeEl} data-browser-cutout={notice ? '8' : undefined} popover="manual" dir="auto" role={exportFailed ? 'alert' : 'status'}>{notice}</div>
</header>
{/snippet}

{#snippet fileHeading()}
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
{/snippet}

{#if shell}
  {@render shell(toolbar, toolDock, fileHeading)}
{:else}
  {@render toolbar()}
  {@render toolDock()}
{/if}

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
  <Button disabled={previewBusy} onclick={closePreview}>{t('cancel')}</Button>
  <Button variant="primary" disabled={previewBusy || !previewReady || !snapshotPreview.component || restoreDisabled}
    onclick={() => void restorePreview()}>
    <RotateCcw size={14} strokeWidth={1.75} /> {restoreLabel}
  </Button>
{/snippet}

<style>
  .edit-tools { display: flex; flex-wrap: wrap; gap: 2px; }
  .edit-tools :global(button) { flex: 1 0 auto; inline-size: auto; justify-content: center; padding-inline: 4px; }
  .masthead:not(.docked) .masthead-actions { min-inline-size: 0; }
  /* Keep every docked vertical rail button (including Browser and plugin buttons) identically aligned
     despite the horizontal masthead container query in app.css. */
  .masthead.docked .masthead-group > :global(button.labelled:has(svg)),
  .masthead.docked .masthead-group > :global(button.plugin-button) {
    inline-size: 100%;
    min-inline-size: 0;
    max-inline-size: none;
    padding: 0;
    justify-content: center;
    gap: 9px;
  }
  .masthead.docked.expanded .masthead-group > :global(button.labelled:has(svg)),
  .masthead.docked.expanded .masthead-group > :global(button.plugin-button) {
    padding-inline: 8px;
    justify-content: flex-start;
  }
  .masthead :global(.plugin-button) { flex: 0 1 auto; min-inline-size: 0; max-inline-size: 11rem; padding-inline: 8px; }
  .masthead :global(.plugin-button svg) { flex: none; }
  .masthead :global(.plugin-button span) { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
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
    z-index: var(--ui-popup-layer);
    margin: 0;
    border: 0;
    padding: 0;
    background: transparent;
    color: inherit;
    inline-size: max-content;
    max-inline-size: min(28rem, calc(100vw - 16px));
    overflow-wrap: anywhere;
    pointer-events: none;
    font-size: var(--fs-cli);
  }
  .export-notice:not(:empty) {
    padding: 8px 12px;
    border-radius: var(--r-control);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
  }
  .export-notice.error:not(:empty) { color: var(--danger); }
</style>
