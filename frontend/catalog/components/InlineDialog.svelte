<script lang="ts">
  import { PanelHeader, IconButton } from '$lib/ui'
  import { X } from '@lucide/svelte'
  import type { Snippet } from 'svelte'

  let { title, children, footer, onclose }: {
    title: string; children: Snippet; footer: Snippet; onclose: () => void
  } = $props()
</script>

<PanelHeader {title}>
  <IconButton label="Close" onclick={onclose}><X size={16} /></IconButton>
</PanelHeader>
<div class="body">{@render children()}</div>
<footer>{@render footer()}</footer>

<style>
  /* The comparison pane already scrolls. Show the full skills list inline. */
  .body :global(.ui-scroll) { max-block-size: none !important; }
  footer {
    display: flex;
    flex-wrap: wrap;
    justify-content: end;
    gap: var(--ui-spacing);
    padding-block-start: var(--ui-spacing);
    border-block-start: 1px solid var(--line);
  }
</style>
