<script lang="ts">
  import { onDestroy, tick } from 'svelte'
  import { t, uiLanguage } from '../i18n.svelte'
  import { Check, CircleAlert, Ellipsis, FileDown, History, LoaderCircle, MessageSquare, PanelLeftOpen, Puzzle, RotateCcw } from '@lucide/svelte'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { layout } from '../stores/layout.svelte'
  import { sheetStatus } from '../stores/sheetStatus.svelte'
  import AIIndicator from '../ai/AIIndicator.svelte'
  import { errorMessage } from '../api/errors'
  import { exportDocument, exportRendered, exportStyled, printDocument } from '../api/exports'
  import { renderMarkdown } from '../markdown'
  import { resolvePluginIcon } from '../plugins/icons'
  import { sanitizePluginHTML } from '../plugins/sanitize'
  import { ExportFormat, type Revision } from '../api/workspace'
  import { writing } from '../api/writing'
  import { hooks } from '../plugins/core.svelte'
  import { exportCSS } from '../htmlDesign/feature.svelte'
  import { plugins, type ExportFormatEntry } from '../plugins/runtime.svelte'
  import Modal from './Modal.svelte'
  import ModeSwitch from './ModeSwitch.svelte'
  import type { WorkspaceMode } from '../stores/mode.svelte'
  import Popover from './Popover.svelte'
  import UpdateButton from '../updater/UpdateButton.svelte'
  import { updates } from '../updater/updates.svelte'
  import { lazy } from '../lazy.svelte'
  import ExportOptions from '../popovers/ExportOptions.svelte'
  import HistoryOptions from '../popovers/HistoryOptions.svelte'
  import MoreOptions, { type ToolPanel } from '../popovers/MoreOptions.svelte'

  export type Panel = ToolPanel
  let { onopen, onreview, active: textOpen, deck = false, sheet = false, onmode, pluginsOpen, ontoggleplugins, chatOpen, ontogglechat, onexported }: {
    onopen: (panel: Panel) => void
    onreview: () => void
    /** A text document is open: export, print and HTML design apply to it. */
    active: boolean
    /** A presentation is open: it brings its own export and present tools. */
    deck?: boolean
    /** A spreadsheet is open: the grid saves itself and reports its state here. */
    sheet?: boolean
    onmode: (mode: WorkspaceMode) => void
    pluginsOpen: boolean
    ontoggleplugins: () => void
    chatOpen: boolean
    ontogglechat: () => void
    onexported: (file: { path: string; filename: string }) => void
  } = $props()
  // Document tools step aside while the Plugins view covers the canvas.
  const active = $derived(textOpen && !pluginsOpen)
  // A deck has history and an outline too; a spreadsheet keeps its own tools.
  const documentShown = $derived((textOpen || deck) && !pluginsOpen)
  // Every open item, in every mode, names itself in the middle of the bar.
  const titleShown = $derived((textOpen || deck || sheet) && !pluginsOpen && !!studio.document)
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
  let previewRevision = $state<Revision | null>(null)
  let previewLoading = $state(false)
  let previewBusy = $state(false)
  let previewError = $state('')
  let previewRequest = 0
  const previewTitle = $derived(previewRevision
    ? previewRevision.label || t('version') + ' ' + previewRevision.version
    : t('snapshot'))
  onDestroy(() => clearTimeout(noticeTimer))

  $effect(() => {
    const id = studio.document?.id
    if (previewRevision && previewRevision.documentId !== id) {
      previewRequest++
      previewRevision = null
      previewLoading = false
      previewError = ''
    }
  })

  async function openRevision(item: Revision) {
    const request = ++previewRequest
    previewRevision = item
    previewLoading = true
    previewError = ''
    void snapshotPreview.load().catch(cause => { if (request === previewRequest) previewError = errorMessage(cause) })
    try {
      const full = await writing.GetRevision(item.id)
      if (request === previewRequest && studio.document?.id === full.documentId) {
        previewRevision = full
      }
    } catch (cause) {
      if (request === previewRequest) previewError = errorMessage(cause)
    } finally {
      if (request === previewRequest) previewLoading = false
    }
  }

  function closePreview() {
    if (previewBusy) return
    previewRequest++
    previewRevision = null
    previewLoading = false
    previewError = ''
  }

  async function restorePreview() {
    const target = previewRevision
    if (!target || previewBusy || previewLoading || editor.locked || studio.switching) return
    previewBusy = true
    previewError = ''
    try {
      if (await editor.restore(target.id)) {
        previewRevision = null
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

  type ExportBefore = { documentId: string; format: string; title: string; content: string; htmlCss: string; cancel?: boolean }
  const renderedFormats: readonly string[] = [ExportFormat.ExportHTML, ExportFormat.ExportPDF, ExportFormat.ExportHTMLPDF]

  /** Whether plugins change how Markdown renders, so exports must use the webview's rendering. */
  const pluginRendering = () => plugins.blockRenderers.length > 0 ||
    hooks.hasFilter('markdown:beforeRender') || hooks.hasFilter('markdown:afterRender')

  /** Renders Markdown through the plugin pipeline: filters, block renderers and sanitizing. */
  function renderForExport(source: string, direction: 'rtl' | 'ltr' | 'auto') {
    const context = { direction, document: true, purpose: 'export' }
    const filtered: unknown = hooks.applyFiltersSync('markdown:beforeRender', source, context)
    const text = typeof filtered === 'string' ? filtered : source
    let html = renderMarkdown(text, direction, true)
    if (plugins.blockRenderers.length && typeof DOMParser !== 'undefined') {
      const parsed = new DOMParser().parseFromString('<body>' + html + '</body>', 'text/html')
      for (const code of parsed.querySelectorAll('pre > code[class*="language-"]')) {
        const language = /language-(\S+)/.exec(code.className)?.[1]
        const block = language ? plugins.renderBlock(language, code.textContent ?? '') : null
        if (block === null) continue
        const holder = parsed.createElement('div')
        holder.className = 'plugin-block'
        holder.innerHTML = block
        code.parentElement!.replaceWith(holder)
      }
      html = parsed.body.innerHTML
    }
    const output: unknown = hooks.applyFiltersSync('markdown:afterRender', html, { ...context, source: text })
    return sanitizePluginHTML(typeof output === 'string' ? output : html)
  }

  /** Runs a built-in export after the export:before filter, which may change content and CSS or cancel. */
  async function runBuiltinExport(id: string, format: ExportFormat) {
    const document = editor.draft?.document
    if (!document) return
    const initial: ExportBefore = { documentId: id, format, title: document.title, content: document.body,
      htmlCss: document.htmlCss ?? '' }
    const prepared = await hooks.applyFilters<ExportBefore | false | null>('export:before', initial)
    if (!prepared || prepared.cancel) {
      report('Export cancelled')
      return
    }
    const content = typeof prepared.content === 'string' ? prepared.content : initial.content
    const htmlCss = typeof prepared.htmlCss === 'string' ? prepared.htmlCss : initial.htmlCss
    const css = await exportCSS(format, { id, htmlCss })
    let result
    if (renderedFormats.includes(format) && (pluginRendering() || content !== initial.content)) {
      const direction = document.direction === 'rtl' || document.direction === 'ltr' ? document.direction : 'auto'
      result = await exportRendered(id, format, css, renderForExport(content, direction))
    } else {
      result = css === null ? await exportDocument(id, format) : await exportStyled(id, format, css)
    }
    if (!result.cancelled && result.path) exported(id, format, { path: result.path, filename: result.filename })
  }

  const visibleButtons = $derived(plugins.mastheadButtons.filter(button => plugins.isVisible(button)))
  const visibleViews = $derived(active ? plugins.documentViews.filter(view => plugins.isVisible(view)) : [])

  /** ⌘P / Ctrl+P prints the open document, as the Export popover advertises. */
  function printShortcut(event: KeyboardEvent) {
    if (event.key.toLowerCase() !== 'p' || !(event.metaKey || event.ctrlKey) || event.shiftKey ||
        event.altKey || event.isComposing) return
    event.preventDefault()
    if (!event.repeat && active) void runExport(() => {})
  }
</script>

<svelte:window onkeydown={printShortcut} />

<header class="masthead">
  <!-- Three columns: the mode switch at the left edge, the file name centred, tools at the right. -->
  <div class="masthead-lead">
    <ModeSwitch onchange={onmode} />
    {#if !layout.visible('files')}
      <!-- The one reopen control; while the sidebar is open its own header holds the collapse button. -->
      <button id="files-toggle" class="icon ghost" type="button" aria-label="Show files" title="Show files (⌘\ / Ctrl+\)"
        aria-expanded="false" onclick={() => void showFiles()}>
        <PanelLeftOpen size={16} strokeWidth={1.75} />
      </button>
    {/if}
  </div>
  <div class="masthead-title" role="group" aria-label="Open file">
    {#if pluginsOpen}
      <bdi class="file-title">{t('plugins')}</bdi>
    {:else if titleShown}
      <bdi class="file-title" dir="auto" title={fileTitle}>{fileTitle}</bdi>
      {#if saveFailed}
        <button type="button" class="save-failed" title={saveProblem} aria-label={saveLabel + ' · ' + saveProblem}
          onclick={resolveSave}><CircleAlert size={13} strokeWidth={2} /><span class="save-text">{saveLabel}</span></button>
      {:else}
        <span class="save-status" class:pending={save.saving || save.dirty} class:saving={save.saving} title={saveLabel}
          role="status">{#if save.saving}<LoaderCircle size={12} strokeWidth={2} aria-hidden="true" />{:else if !save.dirty}<Check size={12} strokeWidth={2.25} aria-hidden="true" />{/if}<span class="save-text">{saveLabel}</span></span>
      {/if}
      <AIIndicator documentId={studio.document?.id} noun={sheet ? 'spreadsheet' : deck ? 'presentation' : 'document'} />
    {/if}
  </div>
  <nav class="masthead-actions" aria-label={t('studioTools')}>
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
      <button id="plugins-toggle" type="button" class="ghost labelled" aria-label={t('plugins')} aria-pressed={pluginsOpen}
        title={t('pluginsOpenTitle')} onclick={ontoggleplugins}>
        <Puzzle size={15} strokeWidth={1.75} /><span class="action-label">{t('plugins')}</span>
      </button>
      <button id="chat-toggle" type="button" class="ghost labelled" aria-label={t('chat')} aria-controls="bottom-chat" aria-expanded={chatOpen}
        aria-pressed={chatOpen} title={t('chat') + ' (⌘L / Ctrl+L)'} onclick={ontogglechat}>
        <MessageSquare size={15} strokeWidth={1.75} /><span class="action-label">{t('chat')}</span>
      </button>
    </div>
    <!-- Document tools appear only while a document is open. -->
    {#if active}
      <Popover label={t('export')} title={t('exportFormats')} triggerClass="secondary labelled export-trigger" disabled={studio.switching} width="16rem">
        {#snippet trigger()}<FileDown size={15} strokeWidth={1.75} /><span class="action-label">{t('export')}</span>{/snippet}
        {#snippet children(close)}
          <ExportOptions onexport={format => void runExport(close, format)}
            onpluginexport={format => void runExport(close, undefined, format)} />
        {/snippet}
      </Popover>
    {/if}
    <div class="masthead-group">
      {#if documentShown}
        {#key studio.document?.id}
          <Popover label={t('history')} triggerClass="icon ghost" disabled={studio.switching} width="21rem">
            {#snippet trigger()}<History size={16} strokeWidth={1.75} />{/snippet}
            {#snippet children(close)}<HistoryOptions onpreview={item => { close(); void openRevision(item) }} />{/snippet}
          </Popover>
        {/key}
      {/if}
      <Popover label={t('moreTools')} triggerClass="icon ghost" width="15rem">
        {#snippet trigger()}<Ellipsis size={16} strokeWidth={1.75} />{/snippet}
        {#snippet children(close)}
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

{#if previewRevision}
  <Modal title={previewTitle} onclose={closePreview} footer={previewFooter}>
    <p class="revision-meta">
      {t('version')} {previewRevision.version} · {new Date(previewRevision.createdAt).toLocaleString(uiLanguage)} · {previewRevision.source}
    </p>
    {#if !previewLoading && snapshotPreview.component}
      <snapshotPreview.component snapshot={previewRevision.snapshot} />
    {:else if !previewError}
      <p role="status">{t('loadingHistory')}</p>
    {/if}
    {#if previewError}<p class="error" role="alert">{previewError}</p>{/if}
  </Modal>
{/if}

{#snippet previewFooter()}
  <button type="button" disabled={previewBusy} onclick={closePreview}>{t('cancel')}</button>
  <button class="primary" type="button" disabled={previewBusy || previewLoading || !snapshotPreview.component || editor.locked || studio.switching}
    onclick={() => void restorePreview()}>
    <RotateCcw size={14} strokeWidth={1.75} /> {t('restore')}
  </button>
{/snippet}

<style>
  .revision-meta { color: var(--muted); font-size: .8125rem; }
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
