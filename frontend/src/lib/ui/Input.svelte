<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'

  let { label, value = $bindable(''), type = 'text', ...attrs }:
    Omit<HTMLInputAttributes, 'value' | 'type'> & {
      label: string
      value?: string
      type?: 'text' | 'search' | 'url' | 'email' | 'password' | 'tel'
    } = $props()
</script>

<input dir="auto" {...attrs} aria-label={label} {type} bind:value />
