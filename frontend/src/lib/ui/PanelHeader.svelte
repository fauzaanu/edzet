<script lang="ts">
  import type { HTMLAttributes } from 'svelte/elements'
  import type { Snippet } from 'svelte'

  let { title, class: classes, children, ...attrs }:
    HTMLAttributes<HTMLElement> & { title: string; children?: Snippet } = $props()
</script>

<header {...attrs} class={['ui-header', classes]}>
  <h2 dir="auto">{title}</h2>
  {@render children?.()}
</header>
