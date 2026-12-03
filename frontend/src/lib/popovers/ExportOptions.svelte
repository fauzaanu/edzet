<script lang="ts">
  import { FileCode, FileOutput, FileText, FileType, Printer } from '@lucide/svelte'
  import { ExportFormat } from '../api/workspace'
  import { t } from '../i18n.svelte'
  import { plugins, type ExportFormatEntry } from '../plugins/runtime.svelte'

  let { onexport, onpluginexport }: {
    onexport: (format?: ExportFormat) => void
    onpluginexport: (format: ExportFormatEntry) => void
  } = $props()
  const formats = [
    { id: ExportFormat.ExportMarkdown, badge: 'markdown', name: 'markdownExport', extension: '.md', icon: FileText },
    { id: ExportFormat.ExportDOCX, badge: 'word', name: 'wordExport', extension: '.docx', icon: FileType },
    { id: ExportFormat.ExportHTMLPDF, badge: 'design', name: 'designPDFExport', extension: '.pdf', icon: FileCode },
    { id: ExportFormat.ExportPDF, badge: 'pdf', name: 'markdownPDFExport', extension: '.pdf', icon: FileText },
    { id: ExportFormat.ExportHTML, badge: 'html', name: 'htmlExport', extension: '.html', icon: FileCode },
  ] as const
</script>

{#each formats as format (format.id)}
  {@const Icon = format.icon}
  <button type="button" class="ghost popover-row" onclick={() => onexport(format.id)}>
    <span class={['format-badge', format.badge]} aria-hidden="true"><Icon size={17} strokeWidth={1.75} /></span>
    <span class="format-label"><strong>{t(format.name)}</strong> <small dir="ltr">{format.extension}</small></span>
  </button>
{/each}
{#each plugins.exportFormats as format (format.key)}
  <button type="button" class="ghost popover-row" onclick={() => onpluginexport(format)}>
    <span class="format-badge plugin" style:color={format.color || undefined} aria-hidden="true"><FileOutput size={17} strokeWidth={1.75} /></span>
    <span class="format-label"><strong dir="auto">{format.label}</strong> <small dir="ltr">{format.ext}</small></span>
  </button>
{/each}
<hr class="popover-divider" />
<button type="button" class="ghost popover-row" onclick={() => onexport()}>
  <span class="print-mark"><Printer size={16} strokeWidth={1.75} /></span>
  {t('print')}
</button>

<style>
  .format-badge, .print-mark { display: grid; flex: none; place-items: center; inline-size: 24px; block-size: 24px; }
  .format-badge { border-radius: 6px; background: color-mix(in srgb, currentColor 11%, var(--surface)); }
  .format-badge.markdown { color: light-dark(#475569, #cbd5e1); }
  .format-badge.word { color: light-dark(#2b579a, #94baff); }
  .format-badge.design { color: light-dark(#7251a5, #c5a9ff); }
  .format-badge.pdf { color: light-dark(#d93025, #ff9a91); }
  .format-badge.html { color: light-dark(#e34f26, #ffae93); }
  .format-badge.plugin { color: light-dark(#0f766e, #7dd3c8); }
  .format-label { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; }
  strong { font-weight: 550; }
  small, .print-mark { color: var(--muted); }
</style>
