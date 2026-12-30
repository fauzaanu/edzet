<script lang="ts">
  import { DropdownMenu as Menu } from 'bits-ui'
  import { ChevronDown } from '@lucide/svelte'
  import type { Choice } from './types'
  import { useOverlay } from './overlay.svelte'

  let { label, options, onselect, dir = 'ltr' }: {
    label: string; options: readonly Choice[]; onselect: (id: string) => void; dir?: 'ltr' | 'rtl'
  } = $props()
  let open = $state(false)
  useOverlay(() => open)
</script>

<Menu.Root bind:open {dir}>
  <Menu.Trigger type="button" class="ui-button secondary">{label}<ChevronDown size={14} aria-hidden="true" /></Menu.Trigger>
  <Menu.Content class="ui-menu" {dir} aria-label={label} sideOffset={6} collisionPadding={12} loop>
    {#each options as item (item.id)}
      <Menu.Item disabled={item.disabled} onSelect={() => onselect(item.id)}><bdi>{item.label}</bdi></Menu.Item>
    {/each}
  </Menu.Content>
</Menu.Root>
