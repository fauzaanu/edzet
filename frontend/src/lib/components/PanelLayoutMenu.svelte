<script lang="ts">
  import { DropdownMenu, IconButton, type Choice } from '../ui'
  import {
    ArrowDown,
    ArrowLeft,
    ArrowRight,
    ArrowUp,
    Columns2,
    Maximize2,
    Minimize2,
    PanelBottom,
    PanelLeft,
    PanelRight,
    PanelTop,
    PictureInPicture2,
    Rows2,
    X,
  } from '@lucide/svelte'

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

  function resolveIcon(id: string): Choice['icon'] {
    if (id === 'dock:left' || id === 'move-left' || id.startsWith('stack-left:')) return PanelLeft
    if (id === 'dock:right' || id === 'stack-right' || id === 'stack-right-chat') return PanelRight
    if (id === 'dock:bottom') return PanelBottom
    if (id === 'dock:top') return PanelTop
    if (id === 'center-split') return Columns2
    if (id === 'pop-out') return PictureInPicture2
    if (id === 'dock-back') return Minimize2
    if (id === 'move-up') return ArrowUp
    if (id === 'move-down') return ArrowDown
    if (id === 'move-edge-left') return ArrowLeft
    if (id === 'move-edge-right') return ArrowRight
    if (id === 'solo' || id === 'expand-main') return Maximize2
    if (id === 'close-panel') return X
    return undefined
  }

  const enrichedOptions = $derived(
    options.map(item => (item.icon ? item : { ...item, icon: resolveIcon(item.id) })),
  )
</script>

{#if enrichedOptions.length > 0}
  <DropdownMenu {label} options={enrichedOptions} {onselect}>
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
