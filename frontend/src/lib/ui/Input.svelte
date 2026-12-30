<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'

  let { ref = $bindable(), label, value = $bindable(''), type = 'text', ...attrs }:
    Omit<HTMLInputAttributes, 'value' | 'type'> & {
      ref?: HTMLInputElement; label?: string
      value?: string
      type?: 'text' | 'search' | 'url' | 'email' | 'password' | 'tel'
    } = $props()
</script>

<input dir="auto" bind:this={ref} aria-label={attrs['aria-labelledby'] ? undefined : label} {...attrs} {type} bind:value />
