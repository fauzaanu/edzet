<script lang="ts">
  import type { HTMLButtonAttributes } from 'svelte/elements'

  let { ref = $bindable(), variant = 'secondary', size = 'md', type = 'button', class: classes, children, ...attrs }:
    HTMLButtonAttributes & {
      ref?: HTMLButtonElement
      variant?: 'secondary' | 'primary' | 'ghost' | 'danger' | 'danger solid' | 'plain'
      size?: 'xs' | 'sm' | 'md' | 'lg'
    } = $props()
</script>

<button bind:this={ref} {...attrs} {type} class={['ui-button', variant, variant !== 'plain' && size, classes]}>{@render children?.()}</button>
