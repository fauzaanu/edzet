<script lang="ts">
  let { text, live = false }: { text: string; live?: boolean } = $props()
</script>

<div class="thinking">
  <span class:live>Thinking{live ? '…' : ''}</span>
  {#if text}<p dir="auto">{text}</p>{/if}
</div>

<style>
  .thinking { border-inline-start: 2px solid var(--line); padding-inline-start: 8px; color: var(--muted); }
  span { font-size: .8rem; font-weight: 600; }
  span.live { color: var(--accent); }
  p { font-family: var(--writing-font); white-space: pre-wrap; overflow-wrap: anywhere; max-height: 10rem; overflow: auto; margin: 3px 0; }
</style>
