<script lang="ts" generics="T extends string | number">
  import type { HTMLInputAttributes } from 'svelte/elements'

  let { ref = $bindable(), label, group = $bindable(), value, checked, onchange, class: classes, ...attrs }:
    Omit<HTMLInputAttributes, 'type' | 'group' | 'value'> & {
      ref?: HTMLInputElement; label?: string; group?: T; value?: T
    } = $props()
</script>

<input bind:this={ref} aria-label={attrs['aria-labelledby'] ? undefined : label} {...attrs}
  class={['ui-radio', classes]} type="radio" {value} checked={checked ?? (value !== undefined && group === value)}
  onchange={event => {
    if (checked == null && event.currentTarget.checked) group = value
    onchange?.(event)
  }} />
