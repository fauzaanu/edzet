<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { HTMLSelectAttributes } from 'svelte/elements'
  import type { Choice } from './types'

  let { ref = $bindable(), label, options, groups, children, value = $bindable(), ...attrs }:
    Omit<HTMLSelectAttributes, 'value' | 'multiple' | 'children'> & {
      ref?: HTMLSelectElement; label?: string; value?: string | number
      options?: readonly Choice[]
      groups?: readonly { label: string; options: readonly Choice[] }[]
      children?: Snippet
    } = $props()
</script>

{#snippet choices(items: readonly Choice[])}
  {#each items as option (option.id)}
    <option dir="auto" value={option.id} title={option.title} disabled={option.disabled}>{option.label}</option>
  {/each}
{/snippet}

<select bind:this={ref} aria-label={attrs['aria-labelledby'] ? undefined : label} {...attrs} bind:value>
  {#if options}{@render choices(options)}{/if}
  {#each groups ?? [] as group}
    <optgroup label={group.label}>{@render choices(group.options)}</optgroup>
  {/each}
  {#if !options}{@render children?.()}{/if}
</select>
