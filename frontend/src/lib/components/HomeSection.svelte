<script lang="ts">
  import type { Snippet } from 'svelte'

  /** One titled block of a Home page, with optional compact actions beside the title. */
  let { id, title, actions, children }: {
    id: string
    title: string
    /** Compact `ghost sm` buttons shown at the end of the heading row. */
    actions?: Snippet
    children: Snippet
  } = $props()
</script>

<section aria-labelledby={id}>
  <div class="section-head">
    <h2 {id}>{title}</h2>
    {#if actions}<div class="section-actions">{@render actions()}</div>{/if}
  </div>
  {@render children()}
</section>

<style>
  section { display: grid; gap: 14px; min-inline-size: 0; }
  .section-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-block-size: 28px;
  }
  h2 { margin: 0; color: var(--ink); font-size: var(--fs-15); font-weight: 600; letter-spacing: -.01em; }
  .section-actions { display: flex; align-items: center; gap: 4px; margin-inline-end: -8px; }
  .section-actions :global(button) { color: var(--muted); }
  .section-actions :global(button:hover:not(:disabled)) { color: var(--ink); }
</style>
