<script lang="ts">
  import type { Snippet } from 'svelte'

  let { title, children }: { title: string; children?: Snippet } = $props()
</script>

<div class="pane-head">
  <h2>{title}</h2>
  {#if children}<div class="pane-actions">{@render children()}</div>{/if}
</div>

<style>
  .pane-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-block-size: 32px;
    margin-block-end: 8px;
  }
  h2 { font-size: var(--fs-17); font-weight: 600; letter-spacing: -.015em; }
  .pane-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; }
</style>
