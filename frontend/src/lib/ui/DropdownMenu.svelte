<script lang="ts" generics="T extends string">
  import { DropdownMenu as Menu } from 'bits-ui'
  import { ChevronDown } from '@lucide/svelte'
  import type { Choice } from './types'
  import { portalTarget, useOverlay } from './overlay.svelte'

  let { label, options, onselect, trigger, dir = 'ltr' }: {
    label: string
    options: readonly Choice<T>[]
    onselect: (id: T) => void
    trigger?: Menu.TriggerProps['child']
    dir?: 'ltr' | 'rtl'
  } = $props()
  let anchor = $state<HTMLElement | null>(null)
  let open = $state(false)
  useOverlay(() => open)
</script>

<Menu.Root bind:open {dir}>
  <Menu.Trigger bind:ref={anchor} child={trigger} type="button" aria-label={label} class={trigger ? undefined : 'ui-button secondary'}>
    {label}<ChevronDown size={14} aria-hidden="true" />
  </Menu.Trigger>
  <Menu.Portal to={portalTarget(anchor)}>
    <Menu.Content class="ui-menu" {dir} aria-label={label} sideOffset={6} collisionPadding={12}
      strategy="fixed" preventScroll={false} loop>
      {#each options as item (item.id)}
        {#if item.separatorBefore}
          <Menu.Separator class="ui-menu-separator" />
        {/if}
        <Menu.Item title={item.title} disabled={item.disabled} onSelect={() => onselect(item.id)}>
          {#if item.icon}
            {@const ItemIcon = item.icon}
            <ItemIcon size={14} strokeWidth={1.75} aria-hidden="true" />
          {/if}
          <bdi>{item.label}</bdi>
        </Menu.Item>
      {/each}
    </Menu.Content>
  </Menu.Portal>
</Menu.Root>
