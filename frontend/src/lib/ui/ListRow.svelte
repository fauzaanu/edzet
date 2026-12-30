<script lang="ts">
  import type { HTMLButtonAttributes } from 'svelte/elements'

  let { ref = $bindable(), density = 'default', class: classes, children, ...attrs }:
    HTMLButtonAttributes & { ref?: HTMLButtonElement; density?: 'default' | 'compact' } = $props()
</script>

<button bind:this={ref} {...attrs} class={['ui-row', 'ghost', density === 'compact' && 'popover-row', classes]} type="button">{@render children?.()}</button>
