<script lang="ts">
  import type { HTMLAttributes } from 'svelte/elements'
  import type { Snippet } from 'svelte'

  let { message, class: classes, children, ...attrs }:
    HTMLAttributes<HTMLDivElement> & { message: string; children?: Snippet } = $props()
</script>

<div {...attrs} class={['ui-empty', classes]}>
  <p role="status" dir="auto">{message}</p>
  {@render children?.()}
</div>
