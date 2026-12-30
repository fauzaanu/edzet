<script lang="ts">
  import type { HTMLButtonAttributes } from 'svelte/elements'

  let { variant = 'secondary', size = 'md', type = 'button', class: classes, children, ...attrs }:
    HTMLButtonAttributes & {
      variant?: 'secondary' | 'primary' | 'ghost' | 'danger' | 'danger solid'
      size?: 'sm' | 'md' | 'lg'
    } = $props()
</script>

<button {...attrs} {type} class={['ui-button', variant, size, classes]}>{@render children?.()}</button>
