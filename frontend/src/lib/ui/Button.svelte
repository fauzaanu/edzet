<script lang="ts">
  import type { HTMLButtonAttributes } from 'svelte/elements'

  let { ref = $bindable(), variant = 'secondary', size = 'md', type = 'button', class: classes, children, ...attrs }:
    HTMLButtonAttributes & {
      ref?: HTMLButtonElement
      variant?: 'secondary' | 'primary' | 'ghost' | 'danger' | 'danger solid'
      size?: 'sm' | 'md' | 'lg'
    } = $props()
</script>

<button bind:this={ref} {...attrs} {type} class={['ui-button', variant, size, classes]}>{@render children?.()}</button>
