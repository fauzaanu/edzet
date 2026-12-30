<script lang="ts">
  import type { Snippet } from 'svelte'

  let { label, limit = '100%', children }: { label: string; limit?: string; children: Snippet } = $props()
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex (keyboard users need to scroll read-only regions) -->
<div class="ui-scroll" role="region" aria-label={label} tabindex="0" style:max-block-size={limit}>
  <div>{@render children()}</div>
</div>
