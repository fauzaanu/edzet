<script lang="ts">
  import { t } from '../i18n.svelte'
  let { text, live = false, localized = false }: { text: string; live?: boolean; localized?: boolean } = $props()
</script>

<div class="thinking">
  <span class:live>{t('thinking', localized ? undefined : 'en')}{live ? '…' : ''}</span>
  {#if text}<p dir="auto">{text}</p>{/if}
</div>

<style>
  .thinking { min-inline-size: 0; color: var(--muted); }
  span { display: inline-block; background: var(--pill); border-radius: 6px; padding: 2px 7px; font-size: 11px; font-weight: 600; }
  span.live { color: var(--accent); }
  p { font-family: var(--writing-font); white-space: pre-wrap; overflow-wrap: anywhere; max-block-size: 10rem; overflow: auto; margin: 4px 0 0; font-size: 12px; }
</style>
