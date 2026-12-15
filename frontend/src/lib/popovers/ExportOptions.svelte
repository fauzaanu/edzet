<script lang="ts">
  import { FileCode, FileOutput, FileSpreadsheet, FileText, FileType, Printer } from '@lucide/svelte'
  import { ExportFormat } from '../api/workspace'
  import { t } from '../i18n.svelte'
  import { plugins, type ExportFormatEntry } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { designPDFFormat, htmlDesign } from '../htmlDesign/feature.svelte'

  let { onexport, onpluginexport, onmailmerge, showMailMerge }: {
    onexport: (format?: ExportFormat) => void
    onpluginexport: (format: ExportFormatEntry) => void
    onmailmerge?: () => void
    showMailMerge?: boolean
  } = $props()
  const mailMergeShown = $derived(Boolean(onmailmerge) && (showMailMerge ?? Boolean(onmailmerge)))
  const plain = [
    { id: ExportFormat.ExportMarkdown, badge: 'markdown', name: 'markdownExport', extension: 'MD', icon: FileText },
    { id: ExportFormat.ExportDOCX, badge: 'word', name: 'wordExport', extension: 'DOCX', icon: FileType },
    { id: ExportFormat.ExportHTML, badge: 'html', name: 'htmlExport', extension: 'HTML', icon: FileCode },
  ] as const
  const markdownPDF = { id: ExportFormat.ExportPDF, badge: 'pdf', name: 'markdownPDFExport', extension: 'PDF', icon: FileText,
    detail: 'Plain Markdown layout' } as const
  // The designed PDF belongs to the HTML Design plugin.
  const formats = $derived(htmlDesign.enabled ? [...plain, designPDFFormat, markdownPDF] : [...plain, markdownPDF])
  const printKey = /mac|iphone|ipad/i.test(globalThis.navigator?.platform ?? '') ? '⌘P' : 'Ctrl+P'

  /** `PDF (HTML Design)` reads as `PDF` once the second line explains the variant. */
  function title(format: (typeof formats)[number]) {
    const label = t(format.name)
    return 'detail' in format ? label.replace(/\s*\(.*\)$/, '') : label
  }
</script>

<p class="group-title" aria-hidden="true">Export as</p>
{#each formats as format (format.id)}
  {@const Icon = format.icon}
  <button type="button" class="ghost popover-row export-row" title={t(format.name)} onclick={() => onexport(format.id)}>
    <span class={['format-badge', format.badge]} aria-hidden="true"><Icon size={15} strokeWidth={1.75} /></span>
    <span class="format-label">
      <span class="format-name">{title(format)}</span>
      {#if 'detail' in format}<small>{format.detail}</small>{/if}
    </span>
    <span class="extension" dir="ltr">{format.extension}</span>
  </button>
{/each}
{#each plugins.exportFormats as format (format.key)}
  <button type="button" class="ghost popover-row export-row" onclick={() => onpluginexport(format)}>
    <span class="format-badge plugin" style:color={format.color || undefined} aria-hidden="true"><FileOutput size={15} strokeWidth={1.75} /></span>
    <span class="format-label"><span class="format-name" dir="auto">{format.label}</span></span>
    <span class="extension" dir="ltr">{format.ext.replace(/^\./, '').toUpperCase()}</span>
  </button>
{/each}
{#if mailMergeShown}
  <hr class="popover-divider" />
  <p class="group-title" aria-hidden="true">Batch</p>
  <button type="button" class="ghost popover-row export-row" title="Mail Merge with Sheet" onclick={() => onmailmerge?.()}>
    <span class="format-badge merge" aria-hidden="true"><FileSpreadsheet size={15} strokeWidth={1.75} /></span>
    <span class="format-label">
      <span class="format-name">Mail Merge with Sheet…</span>
      <small>Batch export from spreadsheet</small>
    </span>
  </button>
{/if}
<hr class="popover-divider" />
<button type="button" class="ghost popover-row export-row" onclick={() => onexport()}>
  <span class="format-badge print" aria-hidden="true"><Printer size={15} strokeWidth={1.75} /></span>
  <span class="format-label"><span class="format-name">{t('print')}</span></span>
  <kbd class="shortcut">{printKey}</kbd>
</button>

{#if plugins.publishers.length || plugins.activePublish}
  <hr class="popover-divider" />
  <p class="group-title" aria-hidden="true">Publish</p>
  {#each plugins.publishers as publisher (publisher.key)}
    {@const Icon = resolvePluginIcon(publisher.icon, 'Send')}
    <button type="button" class="ghost popover-row export-row" title={publisher.label}
      disabled={plugins.activePublish?.status === 'running'} onclick={() => void plugins.runPublisher(publisher).catch(() => undefined)}>
      <span class="format-badge plugin" aria-hidden="true"><Icon size={15} strokeWidth={1.75} /></span>
      <span class="format-label"><span class="format-name" dir="auto">{publisher.label}</span></span>
    </button>
  {/each}
  {#if plugins.activePublish}
    {@const job = plugins.activePublish}
    <div class="publish-progress" role="status">
      <p class="publish-line">
        <span class="format-name" dir="auto">{job.label}</span>
        <span class="publish-state">{job.status === 'running' ? 'Publishing' : job.status === 'done' ? 'Published'
          : job.status === 'failed' ? 'Failed' : 'Cancelled'}</span>
      </p>
      {#if job.message}<small dir="auto" class:failed={job.status === 'failed'}>{job.message}</small>{/if}
      {#if job.status === 'running'}
        <progress max="1" value={job.fraction ?? undefined} aria-label={'Publishing ' + job.label}></progress>
      {/if}
      {#if job.url}<small class="publish-url" dir="ltr">{job.url}</small>{/if}
      <div class="publish-actions">
        {#if job.status === 'running'}
          <button type="button" class="ghost" onclick={() => job.cancel()}>Cancel</button>
        {:else}
          <button type="button" class="ghost" onclick={() => plugins.dismissPublish()}>Dismiss</button>
        {/if}
      </div>
    </div>
  {/if}
{/if}

<style>
  .publish-progress { display: grid; gap: 4px; padding: 6px 8px; }
  .publish-line { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
  .publish-state { color: var(--muted); font-size: var(--fs-12); }
  .publish-progress small { color: var(--muted); font-size: var(--fs-12); overflow-wrap: anywhere; }
  .publish-progress small.failed { color: var(--danger); }
  .publish-progress progress { inline-size: 100%; block-size: 4px; accent-color: var(--accent); }
  .publish-actions { display: flex; justify-content: flex-end; }
  .publish-actions button { min-block-size: 24px; padding: 0 8px; font-size: var(--fs-12); }
  .group-title { padding: 4px 8px 6px; color: var(--quiet); font-size: var(--fs-12); font-weight: 500; }
  .export-row { gap: 10px; min-block-size: 32px; padding-block: 4px; }
  .format-badge {
    display: grid;
    flex: none;
    place-items: center;
    inline-size: 26px;
    block-size: 26px;
    border-radius: 7px;
    background: color-mix(in srgb, currentColor 11%, var(--elevated));
  }
  .export-row .format-badge :global(svg) { color: currentColor; }
  .format-badge.markdown { color: light-dark(#475569, #cbd5e1); }
  .format-badge.word { color: light-dark(#2b579a, #94baff); }
  .format-badge.design { color: light-dark(#7251a5, #c5a9ff); }
  .format-badge.pdf { color: light-dark(#d93025, #ff9a91); }
  .format-badge.html { color: light-dark(#c2410c, #ffae93); }
  .format-badge.plugin { color: light-dark(#0f766e, #7dd3c8); }
  .format-badge.merge { color: light-dark(#15803d, #86efac); }
  .format-badge.print { color: var(--muted); background: var(--surface); }
  .format-label { flex: 1; min-inline-size: 0; display: grid; gap: 0; }
  .format-name { color: var(--ink); font-size: var(--fs-13); font-weight: 500; line-height: 1.35; }
  .format-label small { color: var(--muted); font-size: var(--fs-12); line-height: 1.35; }
  .extension, .shortcut {
    flex: none;
    padding: 1px 6px;
    border-radius: 5px;
    background: var(--surface);
    color: var(--muted);
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: .02em;
    line-height: 16px;
  }
  .shortcut { background: transparent; color: var(--quiet); font-family: var(--ui-font); font-size: var(--fs-12); font-weight: 500; letter-spacing: 0; }
</style>
