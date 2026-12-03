<script lang="ts">
  import { X } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { plugins } from '../plugins/runtime.svelte'
</script>

{#if plugins.toasts.length}
  <div class="plugin-toasts" role="log" aria-live="polite" aria-label={t('plugins')}>
    {#each plugins.toasts as toast (toast.id)}
      <div class="plugin-toast" class:failed={toast.failed} role={toast.failed ? 'alert' : 'status'}>
        <p dir="auto"><strong>{toast.source}</strong>{toast.message}</p>
        <button class="icon ghost" type="button" title={t('dismiss')} aria-label={t('dismiss')}
          onclick={() => plugins.dismissToast(toast.id)}><X size={15} /></button>
      </div>
    {/each}
  </div>
{/if}

<style>
  .plugin-toasts {
    position: absolute;
    z-index: 3;
    inset-block-end: 12px;
    inset-inline: 12px;
    display: grid;
    justify-items: center;
    gap: 6px;
    pointer-events: none;
  }
  .plugin-toast {
    display: flex;
    align-items: start;
    gap: 6px;
    max-inline-size: min(26rem, 100%);
    padding: 7px 7px 7px 12px;
    pointer-events: auto;
    background: var(--glass);
    backdrop-filter: blur(20px) saturate(160%);
    border: 1px solid var(--bezel);
    border-radius: 12px;
    box-shadow: var(--glass-shadow);
    font-size: .875rem;
  }
  .plugin-toast.failed { border-color: color-mix(in srgb, var(--danger) 40%, var(--bezel)); }
  p { min-inline-size: 0; padding-block: 3px; overflow-wrap: anywhere; white-space: pre-wrap; }
  strong { margin-inline-end: 6px; font-weight: 650; color: var(--muted); }
  .failed strong { color: var(--danger); }
  button { flex: none; inline-size: 24px; min-block-size: 24px; }
</style>
