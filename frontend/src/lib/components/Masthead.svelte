<script lang="ts">
  import { onDestroy } from 'svelte'
  import { t } from '../i18n.svelte'
  import { Check, CircleAlert, CloudUpload, CodeXml, Ellipsis, FileDown, History, House, MessageSquare, PanelLeft, Puzzle } from '@lucide/svelte'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { layout } from '../stores/layout.svelte'
  import { errorMessage } from '../api/errors'
  import { exportDocument, exportStyled, printDocument } from '../api/exports'
  import { ExportFormat } from '../api/workspace'
  import { filterPublicationCSS, hooks } from '../plugins/core.svelte'
  import { plugins, type ExportFormatEntry } from '../plugins/runtime.svelte'
  import Popover from './Popover.svelte'
  import ExportOptions from '../popovers/ExportOptions.svelte'
  import HistoryOptions from '../popovers/HistoryOptions.svelte'
  import MoreOptions, { type ToolPanel } from '../popovers/MoreOptions.svelte'

  export type Panel = ToolPanel
  let { onopen, onworkspace, onhome, active: documentOpen, pluginsOpen, ontoggleplugins, chatOpen, ontogglechat, htmlView, ontogglehtml, onexported }: {
    onopen: (panel: Panel) => void
    onworkspace: () => void
    onhome: () => void
    active: boolean
    pluginsOpen: boolean
    ontoggleplugins: () => void
    chatOpen: boolean
    ontogglechat: () => void
    htmlView: boolean
    ontogglehtml: () => void
    onexported: (file: { path: string; filename: string }) => void
  } = $props()
  // Document tools step aside while the Plugins view covers the canvas.
  const active = $derived(documentOpen && !pluginsOpen)
  let saveLabel = $derived(editor.conflict || editor.error ? t('saveError')
    : editor.saving ? t('saving') : editor.dirty ? t('unsaved') : t('saved'))
  const SaveIcon = $derived(editor.conflict || editor.error ? CircleAlert : editor.saving || editor.dirty ? CloudUpload : Check)

  let exporting = false
  let notice = $state('')
  let exportFailed = $state(false)
  let noticeTimer: ReturnType<typeof setTimeout>
  onDestroy(() => clearTimeout(noticeTimer))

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
        // Only the designed formats use publication CSS, which plugins may extend.
        const css = format === ExportFormat.ExportHTML || format === ExportFormat.ExportHTMLPDF
          ? await filterPublicationCSS(editor.draft?.document.htmlCss ?? '', { documentId: id, purpose: 'export', format })
          : null
        const result = css === null ? await exportDocument(id, format) : await exportStyled(id, format, css)
        if (!result.cancelled && result.path) exported(id, format, { path: result.path, filename: result.filename })
      } else if (await printDocument(id)) {
        report(t('printed'))
      }
    } catch (cause) {
      report(errorMessage(cause), true)
    } finally {
      exporting = false
    }
  }
</script>

<header class="masthead">
  <div class="masthead-lead">
    <button class="icon ghost" type="button" onclick={onhome} aria-label={t('startScreen')} title={t('startScreen')}>
      <House size={16} strokeWidth={1.75} />
    </button>
    <button id="files-toggle" class="icon ghost" type="button" aria-label={t('files')} title={t('files')}
      aria-pressed={layout.visible('files')} onclick={() => layout.toggle('files')}>
      <PanelLeft size={16} strokeWidth={1.75} />
    </button>
  </div>
  <nav class="breadcrumb" aria-label="Location">
    <button class="ghost crumb" onclick={onworkspace} title={t('showWorkspace')} aria-label={t('showWorkspace')}>
      <bdi>{studio.folder?.name ?? t('brand')}</bdi>
    </button>
    {#if pluginsOpen}
      <span class="crumb-divider" aria-hidden="true">/</span>
      <bdi class="document-crumb">{t('plugins')}</bdi>
    {:else if active}
      <span class="crumb-divider" aria-hidden="true">/</span>
      <bdi class="document-crumb" title={studio.document?.title || t('untitled')}>{studio.document?.title || t('untitled')}</bdi>
      <span class="save-status" class:pending={editor.saving || editor.dirty} class:failed={editor.conflict || !!editor.error}
        title={saveLabel} role="status">
        <SaveIcon size={13} strokeWidth={2} />
        <span class="sr-only">{saveLabel}</span>
      </span>
    {/if}
  </nav>
  <nav class="masthead-actions" aria-label={t('studioTools')}>
    {#if active}
      <button class="ghost labelled" type="button" aria-pressed={htmlView}
        title={t('htmlDesignPreview')} aria-label={t('htmlDesignPreview')} disabled={studio.switching} onclick={ontogglehtml}>
        <CodeXml size={15} strokeWidth={1.75} /><span class="action-label">HTML</span>
      </button>
    {/if}
    {#each plugins.mastheadButtons as button (button.key)}
      <button type="button" class="ghost plugin-button" title={button.title || button.label}
        onpointerdown={event => event.preventDefault()} onclick={() => plugins.runMastheadButton(button)}>
        <span dir="auto">{button.label}</span>
      </button>
    {/each}
    <button id="plugins-toggle" type="button" class="ghost labelled" aria-pressed={pluginsOpen}
      title={t('pluginsOpenTitle')} onclick={ontoggleplugins}>
      <Puzzle size={15} strokeWidth={1.75} /><span class="action-label">{t('plugins')}</span>
    </button>
    <button id="chat-toggle" type="button" class="ghost labelled" aria-label={t('chat')} aria-controls="bottom-chat" aria-expanded={chatOpen}
      aria-pressed={chatOpen} title={t('chat') + ' (⌘L / Ctrl+L)'} onclick={ontogglechat}>
      <MessageSquare size={15} strokeWidth={1.75} /><span class="action-label">{t('chat')}</span>
    </button>
    <Popover label={t('export')} title={t('exportFormats')} triggerClass="ghost labelled" disabled={!active || studio.switching} width="16rem">
      {#snippet trigger()}<FileDown size={15} strokeWidth={1.75} /><span class="action-label">{t('export')}</span>{/snippet}
      {#snippet children(close)}
        <ExportOptions onexport={format => void runExport(close, format)}
          onpluginexport={format => void runExport(close, undefined, format)} />
      {/snippet}
    </Popover>
    <span class="masthead-divider" aria-hidden="true"></span>
    {#key studio.document?.id}
      <Popover label={t('history')} triggerClass="icon ghost" disabled={!active || studio.switching} width="21rem">
        {#snippet trigger()}<History size={16} strokeWidth={1.75} />{/snippet}
        {#snippet children()}<HistoryOptions />{/snippet}
      </Popover>
    {/key}
    <Popover label={t('moreTools')} triggerClass="icon ghost" width="15rem">
      {#snippet trigger()}<Ellipsis size={16} strokeWidth={1.75} />{/snippet}
      {#snippet children(close)}
        <MoreOptions outline={active} onselect={panel => {
          close()
          onopen(panel)
        }} />
      {/snippet}
    </Popover>
  </nav>
  <div class="export-notice" class:error={exportFailed} dir="auto" role={exportFailed ? 'alert' : 'status'}>{notice}</div>
</header>

<style>
  .plugin-button { max-inline-size: 11rem; padding-inline: 8px; font-size: .8125rem; }
  .plugin-button span { overflow: hidden; text-overflow: ellipsis; }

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
    padding: 7px 11px;
    border: 1px solid var(--bezel);
    border-radius: 8px;
    background: var(--elevated);
    box-shadow: var(--raise-2);
  }
</style>
