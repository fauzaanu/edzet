<script lang="ts">
  import { Search } from '@lucide/svelte'
  import type { ComponentProps } from 'svelte'
  import Input from './Input.svelte'

  let { label, placeholder = label, value = $bindable(''), ...attrs }: Omit<ComponentProps<typeof Input>, 'type'> = $props()
</script>

<span class="ui-search">
  <Search size={15} aria-hidden="true" />
  <Input {...attrs} {label} {placeholder} type="search" bind:value />
</span>
