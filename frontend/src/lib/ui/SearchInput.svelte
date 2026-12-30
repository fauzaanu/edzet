<script lang="ts">
  import { Search } from '@lucide/svelte'
  import type { ComponentProps } from 'svelte'
  import Input from './Input.svelte'

  let { ref = $bindable(), class: classes, style, label, placeholder = label, value = $bindable(''), ...attrs }: Omit<ComponentProps<typeof Input>, 'type' | 'value'> & { value?: string } = $props()
</script>

<span class={['ui-search', classes]} {style}>
  <Search size={15} aria-hidden="true" />
  <Input bind:ref {...attrs} {label} {placeholder} type="search" bind:value />
</span>
