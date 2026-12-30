<script lang="ts">
  import type { Snippet } from 'svelte'

  let { message, children }: { message: string; children?: Snippet } = $props()
</script>

<div class="ui-empty">
  <p role="status" dir="auto">{message}</p>
  {@render children?.()}
</div>
