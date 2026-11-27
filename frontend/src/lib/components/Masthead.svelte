<script lang="ts">
  import { onDestroy } from 'svelte'
  import { i18n, t } from '../i18n.svelte'
  import { Check, CircleAlert, CloudUpload, Ellipsis, FileDown, History, Languages, MessageSquare, PanelLeft, PanelRight, TextAlignStart, Type } from '@lucide/svelte'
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
  import RegisterPicker from '../popovers/RegisterPicker.svelte'
  import TypographyOptions from '../popovers/TypographyOptions.svelte'

  export type Panel = ToolPanel | 'style'
  let { onopen, onworkspace, tree, chat, ontree, onchat, active }: {
    onopen: (panel: Panel) => void
    onworkspace: () => void
    tree: boolean
    chat: boolean
    ontree: () => void
    onchat: () => void
    active: boolean
  } = $props()
  let saveLabel = $derived(editor.conflict || editor.error ? t('saveError')
    : editor.saving ? t('saving') : editor.dirty ? t('unsaved') : t('saved'))
  const SidebarIcon = $derived(i18n.direction === 'rtl' ? PanelRight : PanelLeft)
  const directionLabel = $derived(t(writingView.direction === 'rtl' ? 'switchToLTR' : 'switchToRTL'))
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
    <button class="ghost" onclick={onworkspace} title={t('switchProjectDocument')} aria-label={t('switchProjectDocument')}>
      <bdi>{studio.project?.name ?? t('brand')}</bdi>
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
    {/if}
    {#if !active}
      <RegisterPicker onmanage={() => onopen('style')} />
    {/if}
    <button class="ghost compact-toggle" type="button" aria-label={directionLabel} title={directionLabel}
      onclick={() => writingView.toggleDirection()}>
      <TextAlignStart size={15} strokeWidth={1.75} />
      <span dir="ltr">{writingView.direction === 'rtl' ? 'RTL' : 'LTR'}</span>
    </button>
    <button class="ghost compact-toggle" type="button" aria-label={t('switchLanguage')} title={t('switchLanguage')}
      onclick={() => i18n.toggle()}>
      <Languages size={15} strokeWidth={1.75} />
      <span lang={i18n.language === 'dv' ? 'en' : 'dv'}>{i18n.language === 'dv' ? 'EN' : 'ދވ'}</span>
    </button>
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
    <button class="ghost" title={t('toggleChat')} aria-label={t('chatSidebar')} onclick={onchat} aria-pressed={chat}>
      <MessageSquare size={16} strokeWidth={1.75} /><span class="action-label">{t('chat')}</span>
    </button>
  </nav>
  <div class="export-notice" class:error={exportFailed} dir="auto" role={exportFailed ? 'alert' : 'status'}>{notice}</div>
</header>

<style>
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
