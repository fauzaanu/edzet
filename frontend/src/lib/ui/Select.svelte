<script lang="ts">
  import type { HTMLSelectAttributes } from 'svelte/elements'
  import type { Choice } from './types'

  let { label, options, value = $bindable(), ...attrs }:
    Omit<HTMLSelectAttributes, 'value' | 'multiple' | 'children'> & {
      label: string; options: readonly Choice[]; value?: string
    } = $props()
</script>

<select {...attrs} aria-label={label} bind:value>
  {#each options as option (option.id)}
    <option dir="auto" value={option.id} disabled={option.disabled}>{option.label}</option>
  {/each}
</select>
