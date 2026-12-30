<script lang="ts">
  import type { HTMLTextareaAttributes } from 'svelte/elements'

  let { label, value = $bindable(''), ...attrs }:
    Omit<HTMLTextareaAttributes, 'value' | 'children'> & { label: string; value?: string } = $props()
</script>

<textarea dir="auto" {...attrs} aria-label={label} bind:value></textarea>
