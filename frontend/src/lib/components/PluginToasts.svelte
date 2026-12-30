<script lang="ts">
  import { IconButton } from '../ui'
  import { X } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { plugins } from '../plugins/runtime.svelte'
</script>

{#if plugins.toasts.length}
  <div class="plugin-toasts" role="log" aria-live="polite" aria-label={t('plugins')}>
    {#each plugins.toasts as toast (toast.id)}
      <div class="plugin-toast" class:failed={toast.failed} role={toast.failed ? 'alert' : 'status'}>
        <p dir="auto"><strong>{toast.source}</strong>{toast.message}</p>
        <IconButton label={t('dismiss')}
          onclick={() => plugins.dismissToast(toast.id)}><X size={14} strokeWidth={1.75} /></IconButton>
      </div>
    {/each}
  </div>
{/if}

<style>
  .plugin-toasts {
    position: relative;
    flex: none;
    inline-size: 100%;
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
    padding: 6px;
    padding-inline-start: 12px;
    pointer-events: auto;
    background: var(--elevated);
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
    font-size: var(--fs-13);
  }
  .plugin-toast.failed { border-inline-start: 3px solid var(--danger); padding-inline-start: 9px; }
  p { min-inline-size: 0; padding-block: 4px; overflow-wrap: anywhere; white-space: pre-wrap; }
  strong { margin-inline-end: 6px; font-weight: 600; color: var(--muted); }
  .failed strong { color: var(--danger); }
  .plugin-toast :global(button) { flex: none; inline-size: 24px; min-block-size: 24px; border-radius: var(--r-chip); color: var(--quiet); }
</style>
