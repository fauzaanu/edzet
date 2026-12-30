<script lang="ts">
  import type { Snippet } from 'svelte'

  let { open, gap = '0px', children }: { open: boolean; gap?: string; children: Snippet } = $props()
</script>

<!-- Keep controls mounted for the closing transition, out of the tab order while collapsed.
     Include the parent's row gap in the animated area so it also collapses to zero. -->
<div class="disclosure" class:open inert={!open} style:--row-gap={gap}>
  <div class="clip">
    <div class="fields">{@render children()}</div>
  </div>
</div>

<style>
  .disclosure {
    display: grid;
    grid-template-rows: 0fr;
    min-inline-size: 0;
    margin-block-start: calc(-1 * var(--row-gap));
    opacity: 0;
    transition: grid-template-rows 160ms var(--ease), opacity 160ms var(--ease);
  }
  .open { grid-template-rows: 1fr; opacity: 1; }
  .clip { min-block-size: 0; min-inline-size: 0; overflow: hidden; }
  .fields { display: flex; flex-direction: column; gap: var(--row-gap); padding-block-start: var(--row-gap); }
  @media (prefers-reduced-motion: reduce) {
    .disclosure { transition: none; }
  }
</style>
