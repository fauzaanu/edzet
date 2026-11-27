<script lang="ts">
  import { onDestroy } from 'svelte'
  import { i18n, t } from '../i18n.svelte'
  import { Check, CircleAlert, CloudUpload, Columns2, Ellipsis, Eye, FileDown, History, PanelLeft, PanelRight, PenLine, Type } from '@lucide/svelte'
  import { editor } from '../stores/editor.svelte'
  import { writingView } from '../editor/viewMode.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { errorMessage } from '../api/errors'
  import { exportDocument, printDocument } from '../api/exports'
  import type { ExportFormat } from '../api/workspace'
  import Popover from './Popover.svelte'
  import ExportOptions from '../popovers/ExportOptions.svelte'
  import HistoryOptions from '../popovers/HistoryOptions.svelte'
  import MoreOptions, { type ToolPanel } from '../popovers/MoreOptions.svelte'
  import TypographyOptions from '../popovers/TypographyOptions.svelte'

  export type Panel = ToolPanel
  let { onopen, onworkspace, tree, ontree, active }: {
    onopen: (panel: Panel) => void
    onworkspace: () => void
    tree: boolean
    ontree: () => void
    active: boolean
  } = $props()
  let saveLabel = $derived(editor.conflict || editor.error ? t('saveError')
    : editor.saving ? t('saving') : editor.dirty ? t('unsaved') : t('saved'))
  const SidebarIcon = $derived(i18n.direction === 'rtl' ? PanelRight : PanelLeft)
  const SaveIcon = $derived(editor.conflict || editor.error ? CircleAlert : editor.saving || editor.dirty ? CloudUpload : Check)

  const directions = [
    { value: 'rtl', label: 'RTL', title: 'switchToRTL' },
    { value: 'ltr', label: 'LTR', title: 'switchToLTR' },
  ] as const
  const languages = [
    { value: 'en', label: 'EN', name: 'english' },
    { value: 'dv', label: 'ދވ', name: 'dhivehi' },
  ] as const
  const writingModes = $derived([
    { mode: 'edit', icon: PenLine, label: t('edit'), title: t('switchToEdit') },
    { mode: 'preview', icon: Eye, label: t('preview'), title: t('previewMarkdown') },
    { mode: 'split', icon: Columns2, label: t('split'), title: t('splitView') },
  ] as const)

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

  async function runExport(close: () => void, format?: ExportFormat) {
    const id = editor.draft?.document.id
    if (!id || exporting || studio.switching) return
    close()
    exporting = true
    report('')
    try {
      if (!await editor.flush()) {
        report(editor.error || t('resolveBeforeExport'), true)
      } else if (format) {
        const result = await exportDocument(id, format)
        if (!result.cancelled) report(result.filename + ' · ' + t('saved'))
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
  <button class="icon ghost" onclick={ontree} aria-label={t('workspaceSidebar')} title={t('workspaceSidebar')} aria-pressed={tree}>
    <SidebarIcon size={16} strokeWidth={1.75} />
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
      <span class="save-status" title={saveLabel} role="status">
        <SaveIcon size={15} strokeWidth={1.75} />
        <span class="sr-only">{saveLabel}</span>
      </span>
      <div class="segmented writing-modes" role="group" aria-label={t('writingView')}>
        {#each writingModes as { mode, icon: Icon, label, title }}
          <button class="ghost" type="button" {title} aria-label={label} aria-pressed={writingView.mode === mode}
            onclick={() => { writingView.mode = mode }}>
            <Icon size={14} strokeWidth={1.75} /><span>{label}</span>
          </button>
        {/each}
      </div>
    {/if}
    <div class="segmented" dir="ltr" role="group" aria-label={t('writingDirection')}>
      {#each directions as { value, label, title } (value)}
        <button class="ghost" type="button" title={t(title)} aria-label={t(title)}
          aria-pressed={writingView.direction === value} onclick={() => { writingView.direction = value }}>{label}</button>
      {/each}
    </div>
    <div class="segmented" dir="ltr" role="group" aria-label={t('uiLanguage')}>
      {#each languages as { value, label, name } (value)}
        <button class="ghost" type="button" lang={value} title={t(name, value)} aria-label={t(name, value)}
          aria-pressed={i18n.language === value} onclick={() => { i18n.language = value }}>{label}</button>
      {/each}
    </div>
    <Popover label={t('typography')} triggerClass="icon ghost" width="18rem">
      {#snippet trigger()}<Type size={16} strokeWidth={1.75} />{/snippet}
      {#snippet children()}<TypographyOptions />{/snippet}
    </Popover>
    <Popover label={t('export')} title={t('exportFormats')} disabled={!active || studio.switching} width="12rem">
      {#snippet trigger()}<FileDown size={16} strokeWidth={1.75} /><span class="action-label">{t('export')}</span>{/snippet}
      {#snippet children(close)}<ExportOptions onexport={format => void runExport(close, format)} />{/snippet}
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
  @media (max-width: 760px) {
    .writing-modes button span { display: none; }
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
