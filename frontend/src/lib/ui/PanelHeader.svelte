<script lang="ts">
  import type { Snippet } from 'svelte'

  let { title, children }: { title: string; children?: Snippet } = $props()
</script>

<header class="ui-header">
  <h2 dir="auto">{title}</h2>
  {@render children?.()}
</header>
