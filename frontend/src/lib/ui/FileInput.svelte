<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'

  let { ref = $bindable(), label, files = $bindable(), class: classes, ...attrs }:
    Omit<HTMLInputAttributes, 'type' | 'value' | 'files'> & {
      ref?: HTMLInputElement; label?: string; files?: FileList
    } = $props()
</script>

<input bind:this={ref} aria-label={attrs['aria-labelledby'] ? undefined : label} {...attrs}
  class={['ui-file', classes]} type="file" bind:files />
