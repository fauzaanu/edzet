<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'

  let { ref = $bindable(), label, value = $bindable(), type = 'text', ...attrs }:
    Omit<HTMLInputAttributes, 'value' | 'type'> & {
      ref?: HTMLInputElement; label?: string
      value?: string | number | null
      type?: 'text' | 'search' | 'url' | 'email' | 'password' | 'tel' | 'number' | 'date' | 'datetime-local'
    } = $props()
  const direction = $derived(['number', 'url', 'email', 'date', 'datetime-local'].includes(type) ? 'ltr' : 'auto')
</script>

<input dir={direction} bind:this={ref} aria-label={attrs['aria-labelledby'] ? undefined : label} {...attrs} {type} bind:value />
