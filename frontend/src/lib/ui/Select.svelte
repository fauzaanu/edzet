<script lang="ts">
  import type { HTMLSelectAttributes } from 'svelte/elements'
  import type { Choice } from './types'

  let { ref = $bindable(), label, options, value = $bindable(), ...attrs }:
    Omit<HTMLSelectAttributes, 'value' | 'multiple' | 'children'> & {
      ref?: HTMLSelectElement; label?: string; options: readonly Choice[]; value?: string
    } = $props()
</script>

<select bind:this={ref} aria-label={attrs['aria-labelledby'] ? undefined : label} {...attrs} bind:value>
  {#each options as option (option.id)}
    <option dir="auto" value={option.id} disabled={option.disabled}>{option.label}</option>
  {/each}
</select>
