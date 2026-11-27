<script lang="ts">
  import { Printer } from '@lucide/svelte'
  import { ExportFormat } from '../api/workspace'
  import { t } from '../i18n.svelte'

  let { onexport }: { onexport: (format?: ExportFormat) => void } = $props()
  const formats = [
    { id: ExportFormat.ExportMarkdown, badge: 'markdown', name: 'Markdown', extension: '.md' },
    { id: ExportFormat.ExportDOCX, badge: 'word', name: 'Word', extension: '.docx' },
    { id: ExportFormat.ExportPDF, badge: 'pdf', name: 'PDF', extension: '.pdf' },
    { id: ExportFormat.ExportHTML, badge: 'html', name: 'HTML', extension: '.html' },
  ] as const
</script>

{#each formats as format (format.id)}
  <button type="button" class="ghost popover-row" onclick={() => onexport(format.id)}>
    <span class={['format-badge', format.badge]} aria-hidden="true">
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor"
        stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">
        {#if format.badge === 'markdown'}
          <rect x="2" y="5" width="20" height="14" rx="2" />
          <path d="M5 15V9l3 3 3-3v6m6-6v6m-2.5-2.5L17 15l2.5-2.5" />
        {:else if format.badge === 'word'}
          <path d="M6 3h8l4 4v14H6zM14 3v5h4M8.5 11.5l1.25 5 2.25-3.5 2.25 3.5 1.25-5" />
        {:else if format.badge === 'pdf'}
          <path d="M6 3h8l4 4v14H6zM14 3v5h4" />
          <path d="M8.6 16.8c1.1-.8 2.7-3.3 3.1-5.1.3 2.3 1.7 4.1 3.6 4.3-2.6-.7-5.4-.1-6.7.8Z" stroke-width="1.2" />
        {:else}
          <path d="m7.5 7-5 5 5 5m9-10 5 5-5 5M14 5l-4 14" />
        {/if}
      </svg>
    </span>
    <span class="format-label" lang="en" dir="ltr"><strong>{format.name}</strong> <small>{format.extension}</small></span>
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
  .format-badge.pdf { color: light-dark(#d93025, #ff9a91); }
  .format-badge.html { color: light-dark(#e34f26, #ffae93); }
  .format-label { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; }
  strong { font-weight: 550; }
  small, .print-mark { color: var(--muted); }
</style>
