<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'

  let { ref = $bindable(), label, value = $bindable(), class: classes, ...attrs }:
    Omit<HTMLInputAttributes, 'type' | 'value'> & {
      ref?: HTMLInputElement; label?: string; value?: string
    } = $props()
</script>

<input bind:this={ref} aria-label={attrs['aria-labelledby'] ? undefined : label} {...attrs}
  class={['ui-color', classes]} type="color" bind:value />
