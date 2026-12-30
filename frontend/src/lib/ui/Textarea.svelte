<script lang="ts">
  import type { HTMLTextareaAttributes } from 'svelte/elements'

  let { ref = $bindable(), label, value = $bindable(''), ...attrs }:
    Omit<HTMLTextareaAttributes, 'value' | 'children'> & { ref?: HTMLTextAreaElement; label?: string; value?: string } = $props()
</script>

<textarea dir="auto" bind:this={ref} aria-label={attrs['aria-labelledby'] ? undefined : label} {...attrs} bind:value></textarea>
