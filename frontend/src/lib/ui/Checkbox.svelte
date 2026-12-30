<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'

  let { ref = $bindable(), label, checked = $bindable(false), indeterminate = $bindable(false), class: classes, ...attrs }:
    Omit<HTMLInputAttributes, 'type' | 'checked' | 'indeterminate'> & {
      ref?: HTMLInputElement; label?: string; checked?: boolean; indeterminate?: boolean
    } = $props()
</script>

<input bind:this={ref} aria-label={attrs['aria-labelledby'] ? undefined : label} {...attrs}
  class={['ui-checkbox', classes]} type="checkbox" bind:checked bind:indeterminate />
