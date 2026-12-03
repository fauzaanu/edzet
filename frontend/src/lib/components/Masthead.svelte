<script lang="ts">
  import { onDestroy } from 'svelte'
  import { t } from '../i18n.svelte'
  import { Check, CircleAlert, CloudUpload, CodeXml, Ellipsis, FileDown, History, House, ListTree, MessageSquare, PanelRight, Type } from '@lucide/svelte'
  import { editor } from '../stores/editor.svelte'
  import { writingView } from '../editor/viewMode.svelte'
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
  import TypographyOptions from '../popovers/TypographyOptions.svelte'

  export type Panel = ToolPanel
  let { onopen, onworkspace, onhome, active, chatOpen, ontogglechat, htmlView, ontogglehtml, onexported }: {
    onopen: (panel: Panel) => void
    onworkspace: () => void
    onhome: () => void
    active: boolean
    chatOpen: boolean
    ontogglechat: () => void
    htmlView: boolean
    ontogglehtml: () => void
    onexported: (file: { path: string; filename: string }) => void
  } = $props()
  let saveLabel = $derived(editor.conflict || editor.error ? t('saveError')
    : editor.saving ? t('saving') : editor.dirty ? t('unsaved') : t('saved'))
  const SaveIcon = $derived(editor.conflict || editor.error ? CircleAlert : editor.saving || editor.dirty ? CloudUpload : Check)

  const directions = [
    { value: 'rtl', label: 'RTL', title: 'switchToRTL' },
    { value: 'ltr', label: 'LTR', title: 'switchToLTR' },
  ] as const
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
  <button class="icon ghost" type="button" onclick={onhome} aria-label={t('startScreen')} title={t('startScreen')}>
    <House size={16} strokeWidth={1.75} />
  </button>
  <button id="files-toggle" class="icon ghost" type="button" aria-label={t('files')} title={t('files')}
    aria-pressed={layout.active.some(panel => panel.id === 'files' && panel.visible)} onclick={() => layout.toggle('files')}>
    <PanelRight size={16} strokeWidth={1.75} />
  </button>
  <div class="breadcrumb">
    <button class="ghost" onclick={onworkspace} title={t('showWorkspace')} aria-label={t('showWorkspace')}>
      <bdi>{studio.folder?.name ?? t('brand')}</bdi>
    </button>
    {#if active}
      <span class="crumb-divider" aria-hidden="true">/</span>
      <bdi class="document-crumb">{studio.document?.title || t('untitled')}</bdi>
    {/if}
  </div>
  <nav class="masthead-actions" aria-label={t('studioTools')}>
    {#if active}
      <button id="outline-toggle" class="icon ghost" type="button" aria-label={t('outlinePanel')} title={t('outlinePanel')}
        aria-pressed={layout.active.some(panel => panel.id === 'outline' && panel.visible)} onclick={() => layout.toggle('outline')}>
        <ListTree size={16} strokeWidth={1.75} />
      </button>
      <span class="save-status" title={saveLabel} role="status">
        <SaveIcon size={15} strokeWidth={1.75} />
        <span class="sr-only">{saveLabel}</span>
      </span>
      <button class="ghost html-toggle" type="button" aria-pressed={htmlView}
        title={t('htmlDesignPreview')} aria-label={t('htmlDesignPreview')} disabled={studio.switching} onclick={ontogglehtml}>
        <CodeXml size={16} strokeWidth={1.75} /><span lang="en">HTML</span>
      </button>
    {/if}
    <div class="segmented" dir="ltr" role="group" aria-label={t('writingDirection')}>
      {#each directions as { value, label, title } (value)}
        <button class="ghost" type="button" title={t(title)} aria-label={t(title)}
          aria-pressed={writingView.direction === value} onclick={() => { writingView.direction = value }}>{label}</button>
      {/each}
    </div>
    {#each plugins.mastheadButtons as button (button.key)}
      <button type="button" class="ghost plugin-button" title={button.title || button.label}
        onpointerdown={event => event.preventDefault()} onclick={() => plugins.runMastheadButton(button)}>
        <span dir="auto">{button.label}</span>
      </button>
    {/each}
    <button id="chat-toggle" type="button" class="ghost" aria-label={t('chat')} aria-controls="bottom-chat" aria-expanded={chatOpen}
      aria-pressed={chatOpen} title={t('chat') + ' (⌘L / Ctrl+L)'} onclick={ontogglechat}>
      <MessageSquare size={16} strokeWidth={1.75} /><span class="action-label">{t('chat')}</span>
    </button>
    <Popover label={t('typography')} triggerClass="icon ghost" width="18rem">
      {#snippet trigger()}<Type size={16} strokeWidth={1.75} />{/snippet}
      {#snippet children()}<TypographyOptions />{/snippet}
    </Popover>
    <Popover label={t('export')} title={t('exportFormats')} disabled={!active || studio.switching} width="17rem">
      {#snippet trigger()}<FileDown size={16} strokeWidth={1.75} /><span class="action-label">{t('export')}</span>{/snippet}
      {#snippet children(close)}
        <ExportOptions onexport={format => void runExport(close, format)}
          onpluginexport={format => void runExport(close, undefined, format)} />
      {/snippet}
    </Popover>
    {#key studio.document?.id}
      <Popover label={t('history')} triggerClass="icon ghost" disabled={!active || studio.switching} width="21rem">
        {#snippet trigger()}<History size={16} strokeWidth={1.75} />{/snippet}
        {#snippet children()}<HistoryOptions />{/snippet}
      </Popover>
    {/key}
    <Popover label={t('moreTools')} triggerClass="icon ghost">
      {#snippet trigger()}<Ellipsis size={16} strokeWidth={1.75} />{/snippet}
      {#snippet children(close)}
        <MoreOptions onselect={panel => {
          close()
          onopen(panel)
        }} />
      {/snippet}
    </Popover>
  </nav>
  <div class="export-notice" class:error={exportFailed} dir="auto" role={exportFailed ? 'alert' : 'status'}>{notice}</div>
</header>

<style>
  .html-toggle { padding-inline: 7px; }
  .plugin-button { max-inline-size: 11rem; padding-inline: 8px; font-size: .8125rem; }
  .plugin-button span { overflow: hidden; text-overflow: ellipsis; }
  .segmented {
    display: inline-flex;
    gap: 1px;
    padding: 2px;
    border-radius: 999px;
    background: light-dark(rgb(55 53 47 / 8%), rgb(255 255 255 / 8%));
  }
  .segmented button {
    gap: 4px;
    border-radius: 999px;
    font-size: 12px;
    min-block-size: 24px;
    padding-inline: 6px;
  }
  .segmented button[aria-pressed="true"] {
    background: light-dark(#fff, rgb(255 255 255 / 16%));
    color: var(--ink);
    box-shadow: 0 1px 2px rgb(0 0 0 / 8%);
  }

  .export-notice {
    position: absolute;
    z-index: 1;
    inset-block-start: calc(100% + 6px);
    inset-inline-end: 8px;
    max-inline-size: min(28rem, calc(100vw - 16px));
    overflow-wrap: anywhere;
    pointer-events: none;
    font-size: .875rem;
  }
  .export-notice:not(:empty) {
    padding: 6px 10px;
    border: 1px solid var(--bezel);
    border-radius: 8px;
    background: var(--surface);
    box-shadow: 0 2px 8px #0001;
  }
</style>
