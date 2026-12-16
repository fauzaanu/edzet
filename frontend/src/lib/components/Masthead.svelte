<script lang="ts">
  import { onDestroy, tick } from 'svelte'
  import { t } from '../i18n.svelte'
  import { Check, CircleAlert, Ellipsis, FileDown, Files, FileCog, Globe, History, LoaderCircle, MessageSquare, PanelLeftOpen, PencilLine, Plug, Puzzle, Redo2, RotateCcw, Undo2 } from '@lucide/svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { editor } from '../stores/editor.svelte'
  import { historyPreview } from '../stores/historyPreview.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { layout } from '../stores/layout.svelte'
  import { sheetStatus } from '../stores/sheetStatus.svelte'
  import { presence } from '../stores/presence.svelte'
  import AIIndicator from '../ai/AIIndicator.svelte'
  import { errorMessage } from '../api/errors'
  import { printDocument } from '../api/exports'
  import { exportDocumentUnified } from '../export/pipeline'
  import { resolvePluginIcon } from '../plugins/icons'
  import { ExportFormat } from '../api/workspace'
  import { hooks } from '../plugins/core.svelte'
  import { plugins, type ExportFormatEntry } from '../plugins/runtime.svelte'
  import Modal from './Modal.svelte'
  import ModeSwitch from './ModeSwitch.svelte'
  import type { StudioViewId } from '../studioView'
  import type { WorkspaceMode } from '../stores/mode.svelte'
  import Popover from './Popover.svelte'
  import UpdateButton from '../updater/UpdateButton.svelte'
  import { updates } from '../updater/updates.svelte'
  import { lazy } from '../lazy.svelte'
  import ExportOptions from '../popovers/ExportOptions.svelte'
  import HistoryOptions from '../popovers/HistoryOptions.svelte'
  import MoreOptions, { type ToolPanel } from '../popovers/MoreOptions.svelte'

  export type Panel = ToolPanel | 'mcp'
  let { onopen, onreview, onmailmerge, active: textOpen, deck = false, sheet = false, page = '', onmode, studioView, studioViewTitle, ontoggleplugins, chatOpen, ontogglechat, ontogglebrowser, onexported }: {
    onopen: (panel: Panel) => void
    onreview: () => void
    onmailmerge?: () => void
    /** A text document is open: export, print and HTML design apply to it. */
    active: boolean
    /** A presentation is open: it brings its own export and present tools. */
    deck?: boolean
    /** A spreadsheet is open: the grid saves itself and reports its state here. */
    sheet?: boolean
    /** A plugin's workspace tab or page fills the canvas: its title stands in for the file name. */
    page?: string
    onmode: (mode: WorkspaceMode) => void
    /** The studio view (Plugins, Benchmark) filling the canvas, and the title it shows here in place of the file name. */
    studioView: StudioViewId | null
    studioViewTitle: string
    ontoggleplugins: () => void
    chatOpen: boolean
    ontogglechat: () => void
    ontogglebrowser?: () => void
    onexported: (file: { path: string; filename: string }) => void
  } = $props()
  // Document tools step aside while a studio view fills the canvas.
  const studioOpen = $derived(!!studioView)
  const active = $derived(textOpen && !studioOpen)
  // A deck has history and an outline too; a spreadsheet keeps its own tools.
  const documentShown = $derived((textOpen || deck) && !studioOpen)
  // Every open item, in every mode, names itself in the middle of the bar.
  const titleShown = $derived((textOpen || deck || sheet) && !studioOpen && !!studio.document)
  // While a run holds the open item or works in the open folder the whole top bar glows emerald beside the indicator's logo,
  // from start to done, failure, cancel, Stop or lost connection, even on a blank canvas or after following a created item.
  const browserActive = $derived(browserFeature.enabled && browserFeature.workspaceTabOpen && !!browserStore.activeFile && !studioOpen)
  const aiDocument = $derived(browserActive ? browserStore.activeFile?.id : (titleShown ? studio.document?.id : undefined))
  const aiActive = $derived(!studioOpen && presence.working(aiDocument, studio.projectId).length > 0)
  const fileTitle = $derived(studio.document?.title || (sheet ? 'Untitled spreadsheet' : t('untitled')))
  // One save state for the bar: the editor's, or the grid's own for a spreadsheet.
  const save = $derived(sheet
    ? { conflict: sheetStatus.conflict, error: sheetStatus.error, saving: sheetStatus.saving, dirty: sheetStatus.dirty }
    : { conflict: editor.conflict, error: editor.error, saving: editor.saving, dirty: editor.dirty })
  const saveFailed = $derived(save.conflict || !!save.error)
  const saveLabel = $derived(saveFailed ? t('notSaved')
    : save.saving ? t('saving') : save.dirty ? t('unsaved') : t('saved'))
  const saveProblem = $derived(save.conflict ? (sheet ? 'This spreadsheet changed elsewhere. Choose a version below.' : t('resolveConflict'))
    : save.error || t('saveError'))

  /** A failed save opens the conflict review, or retries when nothing conflicts. */
  function resolveSave() {
    if (sheet) {
      if (!sheetStatus.conflict) sheetStatus.retry?.()
    } else if (editor.conflict) onreview()
    else void editor.flush()
  }

  /** Reopens the collapsed Files sidebar and hands focus to its own collapse button. */
  async function showFiles() {
    layout.show('files', true)
    await tick()
    document.getElementById('files-collapse')?.focus({ preventScroll: true })
  }

  let exporting = false
  let notice = $state('')
  let exportFailed = $state(false)
  let noticeTimer: ReturnType<typeof setTimeout>
  // The version preview and its diff load on first use.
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
    if (!target || previewBusy || !previewReady || editor.locked || studio.switching) return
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

  /** Finishes an export: shows the saved file and tells plugins about it. */
  function exported(documentId: string, format: string, file: { path: string; filename: string }) {
    onexported(file)
    void hooks.doAction('export:after', { documentId, format, ...file })
  }

  async function runExport(close: () => void, format?: ExportFormat, custom?: ExportFormatEntry) {
    const id = editor.draft?.document.id
    if (!id || exporting || studio.switching) return
    close()
    exporting = true
    report('')
    try {
      if (!await editor.flush()) {
        report(editor.error || t('resolveBeforeExport'), true)
      } else if (custom) {
        const file = await plugins.runExportFormat(custom)
        if (file) exported(id, custom.key, file)
      } else if (format) {
        await runBuiltinExport(id, format)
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

  /** Runs a built-in export through the pipeline the Files sidebar shares. */
  async function runBuiltinExport(id: string, format: ExportFormat) {
    const outcome = await exportDocumentUnified({ id }, format)
    if (outcome.status === 'unsaved') report(editor.error || t('resolveBeforeExport'), true)
    else if (outcome.status === 'cancelled') report('Export cancelled')
    else if (outcome.status === 'saved') onexported({ path: outcome.path, filename: outcome.filename })
  }

  const visibleButtons = $derived(plugins.mastheadButtons.filter(button => plugins.isVisible(button)))
  // A view is offered for the open item, in the modes it names (Docs unless it says otherwise).
  const itemOpen = $derived((textOpen || deck || sheet) && !studioOpen)
  const itemMode = $derived(deck ? 'presentations' as const : sheet ? 'spreadsheets' as const : 'documents' as const)
  const visibleViews = $derived(itemOpen
    ? plugins.documentViews.filter(view => plugins.offeredIn(view, itemMode) && plugins.isVisible(view)) : [])

  const browserWorkspace = $derived(browserFeature.workspaceTabOpen && !studioOpen)
  const showBrowserToggle = $derived(browserFeature.enabled && !browserFeature.workspaceTabOpen)

  // On very narrow desks the three studio buttons fit in the vacant Files slot.
  const canSplit = $derived(active && layout.visible('files') && !updates.visible && !visibleViews.length && !visibleButtons.length && !showBrowserToggle)

  /** ⌘P / Ctrl+P prints the open document, as the Export popover advertises. */
  function printShortcut(event: KeyboardEvent) {
    if (event.key.toLowerCase() !== 'p' || !(event.metaKey || event.ctrlKey) || event.shiftKey ||
        event.altKey || event.isComposing) return
    event.preventDefault()
    if (!event.repeat && active) void runExport(() => {})
  }
</script>

<svelte:window onkeydown={printShortcut} />

<header class="masthead" class:ai-active={aiActive}>
  {#if aiActive}<span class="masthead-glow" aria-hidden="true"></span>{/if}
  <!-- Three columns over the centre canvas only: the Files reopen control, the file name centred, tools at the right.
       The mode switch leads the Files sidebar; while Files is collapsed a compact copy follows the reopen button. -->
  <div class="masthead-lead">
    {#if !layout.visible('files')}
      <!-- The one reopen control; while the sidebar is open its own header holds the collapse button. -->
      <button id="files-toggle" class="icon ghost" type="button" aria-label="Show files" title="Show files (⌘\ / Ctrl+\)"
        aria-expanded="false" onclick={() => void showFiles()}>
        <PanelLeftOpen size={16} strokeWidth={1.75} />
      </button>
      <ModeSwitch onchange={onmode} compact inactive={studioOpen} />
    {/if}
  </div>
  <div class="masthead-title" role="group" aria-label="Open file">
    {#if studioOpen}
      <bdi class="file-title">{studioViewTitle}</bdi>
    {:else if page}
      <bdi class="file-title" dir="auto" title={page}>{page}</bdi>
      {#if browserFeature.workspaceTabOpen && browserStore.activeFile}
        <span class="save-status" class:pending={browserStore.fileSaving} class:saving={browserStore.fileSaving}
          title={browserStore.fileSaving ? t('saving') : t('saved')} role="status">
          {#if browserStore.fileSaving}
            <LoaderCircle size={13} strokeWidth={2} aria-hidden="true" />
          {:else}
            <Check size={13} strokeWidth={2.25} aria-hidden="true" />
          {/if}
          <span class="save-text">{browserStore.fileSaving ? t('saving') : t('saved')}</span>
        </span>
      {/if}
    {:else if titleShown}
      <bdi class="file-title" dir="auto" title={fileTitle}>{fileTitle}</bdi>
      {#if saveFailed}
        <button type="button" class="save-failed" title={saveProblem} aria-label={saveLabel + ' · ' + saveProblem}
          onclick={resolveSave}><CircleAlert size={13} strokeWidth={2} /><span class="save-text">{saveLabel}</span></button>
      {:else}
        <span class="save-status" class:pending={save.saving || save.dirty} class:saving={save.saving} title={saveLabel}
          role="status">
          {#if save.saving}
            <LoaderCircle size={13} strokeWidth={2} aria-hidden="true" />
          {:else if save.dirty}
            <PencilLine size={13} strokeWidth={1.75} aria-hidden="true" />
          {:else}
            <Check size={13} strokeWidth={2.25} aria-hidden="true" />
          {/if}
          <span class="save-text">{saveLabel}</span>
        </span>
      {/if}
    {/if}
    {#if aiActive}
      <AIIndicator documentId={aiDocument} projectId={studio.projectId} noun={browserActive ? 'browser workspace' : sheet ? 'spreadsheet' : deck ? 'presentation' : 'document'} />
    {/if}
  </div>
  <nav class="masthead-actions" class:can-split={canSplit} aria-label={t('studioTools')}>
    <div class="masthead-group">
      <UpdateButton {updates} />
      {#each visibleViews as view (view.key)}
        {@const ViewIcon = resolvePluginIcon(view.icon)}
        <button type="button" class="ghost labelled plugin-button" aria-label={view.label} aria-pressed={plugins.activeDocumentViewId === view.key}
          title={view.label} disabled={studio.switching}
          onclick={() => plugins.openDocumentView(plugins.activeDocumentViewId === view.key ? null : view.key)}>
          <ViewIcon size={15} strokeWidth={1.75} /><span class="action-label" dir="auto">{view.label}</span>
        </button>
      {/each}
      {#each visibleButtons as button (button.key)}
        {@const ButtonIcon = button.icon ? resolvePluginIcon(button.icon) : null}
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
      {#if !browserWorkspace}
        <button id="plugins-toggle" type="button" class="ghost labelled" aria-label={t('plugins')} aria-pressed={studioView === 'plugins'}
          title={t('pluginsOpenTitle')} onclick={ontoggleplugins}>
          <Puzzle size={15} strokeWidth={1.75} /><span class="action-label">{t('plugins')}</span>
        </button>
        <button id="mcp-toggle" type="button" class="ghost labelled" aria-label={t('connectViaMCP')} aria-haspopup="dialog"
          title={t('connectViaMCPTitle')} onclick={() => onopen('mcp')}>
          <Plug size={15} strokeWidth={1.75} /><span class="action-label">{t('mcp')}</span>
        </button>
      {/if}
      {#if showBrowserToggle}
        <button id="browser-pane-toggle" type="button" class="ghost labelled" aria-label="Toggle Browser side pane"
          aria-pressed={browserStore.sidePaneOpen} title="Toggle Browser side pane"
          onclick={() => { if (ontogglebrowser) ontogglebrowser(); else browserStore.toggleSidePane() }}>
          <Globe size={15} strokeWidth={1.75} /><span class="action-label">Browser</span>
        </button>
      {/if}
      <button id="chat-toggle" type="button" class="ghost labelled" aria-label={t('chat')} aria-controls="bottom-chat" aria-expanded={chatOpen}
        aria-pressed={chatOpen} title={t('chat') + ' (⌘L / Ctrl+L)'} onclick={ontogglechat}>
        <MessageSquare size={15} strokeWidth={1.75} /><span class="action-label">{t('chat')}</span>
      </button>
    </div>
    <!-- Document tools appear only while a document is open. -->
    {#if active}
      <span class="masthead-sep" aria-hidden="true"></span>
      <div class="masthead-group">
        <button type="button" class="icon ghost" aria-label="Undo" title="Undo (⌘Z)"
          disabled={studio.switching || editor.locked || !editor.canUndo}
          onpointerdown={event => event.preventDefault()} onclick={() => editor.undo()}>
          <Undo2 size={15} strokeWidth={1.75} />
        </button>
        <button type="button" class="icon ghost" aria-label="Redo" title="Redo (⇧⌘Z)"
          disabled={studio.switching || editor.locked || !editor.canRedo}
          onpointerdown={event => event.preventDefault()} onclick={() => editor.redo()}>
          <Redo2 size={15} strokeWidth={1.75} />
        </button>
        <button type="button" class="ghost labelled" aria-label="Page setup" title="Page and styles" aria-haspopup="dialog"
          disabled={studio.switching || editor.locked} onclick={() => { editor.pageSetup = 'page' }}>
          <FileCog size={15} strokeWidth={1.75} /><span class="action-label">Page</span>
        </button>
        <button type="button" class="ghost labelled" aria-label="Page preview" title="Show exact printed pages" aria-pressed={editor.pagesView}
          disabled={studio.switching} onclick={() => { editor.pagesView = !editor.pagesView }}>
          <Files size={15} strokeWidth={1.75} /><span class="action-label">Pages</span>
        </button>
        <Popover label={t('export')} title={t('exportFormats')} triggerClass="ghost labelled export-trigger" disabled={studio.switching} width="16rem">
          {#snippet trigger()}<FileDown size={15} strokeWidth={1.75} /><span class="action-label">{t('export')}</span>{/snippet}
          {#snippet children(close)}
            <ExportOptions onexport={format => void runExport(close, format)}
              onpluginexport={format => void runExport(close, undefined, format)}
              showMailMerge={active && !deck && !sheet && !!onmailmerge}
              onmailmerge={onmailmerge ? () => void openMailMerge(close) : undefined} />
          {/snippet}
        </Popover>
      </div>
    {/if}
    <span class="masthead-sep" aria-hidden="true"></span>
    <div class="masthead-group">
      {#if titleShown}
        {#key studio.document?.id}
          <Popover label={t('history')} triggerClass="icon ghost" disabled={studio.switching} width="23.5rem">
            {#snippet trigger()}<History size={16} strokeWidth={1.75} />{/snippet}
            {#snippet children(close)}<HistoryOptions onclose={close} />{/snippet}
          </Popover>
        {/key}
      {/if}
      <Popover label={t('moreTools')} triggerClass="icon ghost" width="15rem">
        {#snippet trigger()}<Ellipsis size={16} strokeWidth={1.75} />{/snippet}
        {#snippet children(close)}
          {#if browserWorkspace}
            <button type="button" class="ghost popover-row" onclick={() => { close(); ontoggleplugins() }}>
              <Puzzle size={15} strokeWidth={1.75} />{t('plugins')}
            </button>
            <button type="button" class="ghost popover-row" aria-haspopup="dialog" onclick={() => { close(); onopen('mcp') }}>
              <Plug size={15} strokeWidth={1.75} />{t('connectViaMCP')}
            </button>
            <hr class="popover-divider" />
          {/if}
          <MoreOptions outline={documentShown} onclose={close} onselect={panel => {
            close()
            onopen(panel)
          }} />
        {/snippet}
      </Popover>
    </div>
  </nav>
  <div class="export-notice" class:error={exportFailed} dir="auto" role={exportFailed ? 'alert' : 'status'}>{notice}</div>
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
  <button class="primary" type="button" disabled={previewBusy || !previewReady || !snapshotPreview.component || editor.locked || studio.switching}
    onclick={() => void restorePreview()}>
    <RotateCcw size={14} strokeWidth={1.75} /> {restoreLabel}
  </button>
{/snippet}

<style>
  .plugin-button { flex: 0 1 auto; min-inline-size: 0; max-inline-size: 11rem; padding-inline: 8px; }
  .plugin-button :global(svg) { flex: none; }
  .plugin-button span { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .popover-empty { padding: 6px 8px; color: var(--muted); font-size: var(--fs-12); }

  .export-notice {
    position: absolute;
    z-index: 1;
    inset-block-start: calc(100% + 6px);
    inset-inline-end: 8px;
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
