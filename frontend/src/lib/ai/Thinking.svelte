<script lang="ts">
  let { text, live = false }: { text: string; live?: boolean } = $props()
</script>

<div class="thinking">
  <span class:live>ވިސްނަނީ{live ? '…' : ''}</span>
  {#if text}<p dir="auto">{text}</p>{/if}
</div>

<style>
  .thinking { background: var(--paper); border: 1px solid var(--line); border-radius: 8px; padding: 7px 9px; color: var(--muted); }
  span { font-size: .8rem; font-weight: 600; }
  span.live { color: var(--accent); }
  p { font-family: var(--writing-font); white-space: pre-wrap; overflow-wrap: anywhere; max-block-size: 10rem; overflow: auto; margin: 3px 0; }
</style>
