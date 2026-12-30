<script lang="ts">
  import { DropdownMenu, IconButton, type Choice } from '../ui'
  import { Rows2 } from '@lucide/svelte'

  let {
    label = 'Panel layout',
    options,
    onselect,
    class: classes,
  }: {
    label?: string
    options: readonly Choice<string>[]
    onselect: (id: string) => void
    class?: string
  } = $props()
</script>

{#if options.length > 0}
  <DropdownMenu {label} {options} {onselect}>
    {#snippet trigger({ props })}
      <IconButton
        {...props}
        size="sm"
        class={['panel-layout-btn', classes]}
        {label}
        title={label}
      >
        <Rows2 size={13} strokeWidth={1.75} aria-hidden="true" />
      </IconButton>
    {/snippet}
  </DropdownMenu>
{/if}
