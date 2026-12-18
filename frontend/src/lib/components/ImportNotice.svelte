<script lang="ts">
  import { Info, X } from '@lucide/svelte'
  import { t } from '../i18n.svelte'

  let { kind, onclose }: { kind: string; onclose: () => void } = $props()
</script>

<div class="import-notice">
  <Info size={15} aria-hidden="true" />
  <p role="status">
    {#if kind === 'presentation'}
      Check slide positions, fonts and charts against the original. Animations are omitted.
    {:else if kind === 'spreadsheet'}
      Check formulas, merged cells, charts and print settings against the original.
    {:else}
      Check images, tables and page breaks against the original. PDF imports keep selectable text only.
    {/if}
  </p>
  <button type="button" class="ghost icon" aria-label={t('close')} onclick={onclose}><X size={14} /></button>
</div>

<style>
  .import-notice {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 10px 6px 14px;
    background: var(--surface);
    border-block-end: 1px solid var(--line);
    font-size: var(--fs-13);
  }
  p { flex: 1; margin: 0; }
</style>
