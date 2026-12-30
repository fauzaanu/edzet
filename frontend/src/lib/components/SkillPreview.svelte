<script lang="ts">
  import { renderMarkdown } from '../markdown'
  let { text, raw = false }: { text: string; raw?: boolean } = $props()
</script>

{#if raw}
  <pre dir="auto" data-selectable>{text}</pre>
{:else}
  <article dir="auto" data-selectable class="markdown-content">{@html renderMarkdown(text, 'auto')}</article>
{/if}

<style>
  article, pre { min-inline-size: 0; margin: 0; padding: 16px; border-radius: var(--r-control); background: var(--paper); overflow: auto; overflow-wrap: anywhere; }
  article { font-size: var(--fs-16); }
  pre { white-space: pre-wrap; line-height: 1.6; font-size: var(--fs-13); }
</style>
