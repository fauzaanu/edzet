<script lang="ts">
  import { FileCode, FileOutput, FileText, FileType, Printer } from '@lucide/svelte'
  import { ExportFormat } from '../api/workspace'
  import { t } from '../i18n.svelte'
  import { plugins, type ExportFormatEntry } from '../plugins/runtime.svelte'
  import { designPDFFormat, htmlDesign } from '../htmlDesign/feature.svelte'

  let { onexport, onpluginexport }: {
    onexport: (format?: ExportFormat) => void
    onpluginexport: (format: ExportFormatEntry) => void
  } = $props()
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
<hr class="popover-divider" />
<button type="button" class="ghost popover-row export-row" onclick={() => onexport()}>
  <span class="format-badge print" aria-hidden="true"><Printer size={15} strokeWidth={1.75} /></span>
  <span class="format-label"><span class="format-name">{t('print')}</span></span>
  <kbd class="shortcut">{printKey}</kbd>
</button>

<style>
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
