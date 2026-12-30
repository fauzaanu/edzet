<script lang="ts">
  import { Button, ListRow } from '../ui'
  import { BookOpen, FileOutput, FileSpreadsheet, Printer } from '@lucide/svelte'
  import { ExportFormat } from '../api/workspace'
  import { t } from '../i18n.svelte'
  import { plugins, type ExportFormatEntry } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { documentFormats } from '../export/formats'

  let { onexport, onpluginexport, onmailmerge, onsaveasskill, showMailMerge }: {
    onexport: (format?: ExportFormat) => void
    onpluginexport: (format: ExportFormatEntry) => void
    onsaveasskill?: () => void
    onmailmerge?: () => void
    showMailMerge?: boolean
  } = $props()
  const mailMergeShown = $derived(Boolean(onmailmerge) && (showMailMerge ?? Boolean(onmailmerge)))
  const formats = $derived(documentFormats())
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
  <ListRow density="compact" class="export-row" title={t(format.name)} onclick={() => onexport(format.id)}>
    <span class={['format-badge', format.badge]} aria-hidden="true"><Icon size={15} strokeWidth={1.75} /></span>
    <span class="format-label">
      <span class="format-name">{title(format)}</span>
      {#if 'detail' in format}<small>{format.detail}</small>{/if}
    </span>
    <span class="extension" dir="ltr">{format.extension}</span>
  </ListRow>
{/each}
{#each plugins.exportFormats as format (format.key)}
  <ListRow density="compact" class="export-row" onclick={() => onpluginexport(format)}>
    <span class="format-badge plugin" style:color={format.color || undefined} aria-hidden="true"><FileOutput size={15} strokeWidth={1.75} /></span>
    <span class="format-label"><span class="format-name" dir="auto">{format.label}</span></span>
    <span class="extension" dir="ltr">{format.ext.replace(/^\./, '').toUpperCase()}</span>
  </ListRow>
{/each}
{#if onsaveasskill}
  <ListRow density="compact" class="export-row" onclick={onsaveasskill}>
    <span class="format-badge plugin" aria-hidden="true"><BookOpen size={15} strokeWidth={1.75} /></span>
    <span class="format-label"><span class="format-name">Save as Skill</span><small>Use in Chat across projects</small></span>
  </ListRow>
{/if}
{#if mailMergeShown}
  <hr class="popover-divider" />
  <p class="group-title" aria-hidden="true">Batch</p>
  <ListRow density="compact" class="export-row" title="Mail Merge with Sheet" onclick={() => onmailmerge?.()}>
    <span class="format-badge merge" aria-hidden="true"><FileSpreadsheet size={15} strokeWidth={1.75} /></span>
    <span class="format-label">
      <span class="format-name">Mail Merge with Sheet…</span>
      <small>Batch export from spreadsheet</small>
    </span>
  </ListRow>
{/if}
<hr class="popover-divider" />
<ListRow density="compact" class="export-row" onclick={() => onexport()}>
  <span class="format-badge print" aria-hidden="true"><Printer size={15} strokeWidth={1.75} /></span>
  <span class="format-label"><span class="format-name">{t('print')}</span></span>
  <kbd class="shortcut">{printKey}</kbd>
</ListRow>

{#if plugins.publishers.length || plugins.activePublish}
  <hr class="popover-divider" />
  <p class="group-title" aria-hidden="true">Publish</p>
  {#each plugins.publishers as publisher (publisher.key)}
    {@const Icon = resolvePluginIcon(publisher.icon, 'Send')}
    <ListRow density="compact" class="export-row" title={publisher.label}
      disabled={plugins.activePublish?.status === 'running'} onclick={() => void plugins.runPublisher(publisher).catch(() => undefined)}>
      <span class="format-badge plugin" aria-hidden="true"><Icon size={15} strokeWidth={1.75} /></span>
      <span class="format-label"><span class="format-name" dir="auto">{publisher.label}</span></span>
    </ListRow>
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
          <Button variant="ghost" onclick={() => job.cancel()}>Cancel</Button>
        {:else}
          <Button variant="ghost" onclick={() => plugins.dismissPublish()}>Dismiss</Button>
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
  .publish-actions :global(button) { min-block-size: 24px; padding: 0 8px; font-size: var(--fs-12); }
  .group-title { padding: 4px 8px 6px; color: var(--quiet); font-size: var(--fs-12); font-weight: 500; }
  :global(button.ui-row.export-row) { gap: 10px; min-block-size: 32px; padding-block: 4px; }
  :global(.export-row + .export-row) { margin-block-start: var(--ui-row-gap); }
  .format-badge {
    display: grid;
    flex: none;
    place-items: center;
    inline-size: 26px;
    block-size: 26px;
    border-radius: var(--r-small);
    background: color-mix(in srgb, currentColor 11%, var(--elevated));
  }
  .format-badge :global(svg) { color: currentColor; }
  .format-badge.markdown { color: var(--muted); }
  .format-badge.word { color: var(--accent); }
  .format-badge.design { color: var(--accent); }
  .format-badge.pdf { color: var(--danger); }
  .format-badge.html { color: var(--warning); }
  .format-badge.plugin { color: var(--ai-teal); }
  .format-badge.merge { color: var(--success); }
  .format-badge.print { color: var(--muted); background: var(--surface); }
  .format-label { flex: 1; min-inline-size: 0; display: grid; gap: 0; }
  .format-name { color: var(--ink); font-size: var(--fs-13); font-weight: 500; line-height: 1.35; }
  .format-label small { color: var(--muted); font-size: var(--fs-12); line-height: 1.35; }
  .extension, .shortcut {
    flex: none;
    padding: 1px 6px;
    border-radius: var(--r-option);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-badge);
    font-weight: 600;
    letter-spacing: .02em;
    line-height: 16px;
  }
  .shortcut { background: transparent; color: var(--quiet); font-family: var(--ui-font); font-size: var(--fs-12); font-weight: 500; letter-spacing: 0; }
</style>
