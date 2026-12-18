<script lang="ts">
  import { AlignHorizontalSpaceAround, Command, LayoutGrid, ListTree, Plug, Terminal } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { layout } from '../stores/layout.svelte'

  export type ToolPanel = 'settings' | 'templates' | 'setup'
  let { onselect, onclose, outline = false }: {
    onselect: (panel: ToolPanel | 'mcp') => void; onclose?: () => void; outline?: boolean
  } = $props()
  const tools = [
    { id: 'templates', label: 'templates', icon: LayoutGrid },
    { id: 'setup', label: 'aiSetup', icon: Terminal },
    { id: 'mcp', label: 'connectViaMCP', icon: Plug },
  ] as const
  const paletteKey = /mac|iphone|ipad/i.test(globalThis.navigator?.platform ?? '') ? '⇧⌘P' : 'Ctrl+Shift+P'
  const pluginItems = $derived(plugins.contextMenuFor('more'))

  function openPalette() {
    onclose?.()
    window.dispatchEvent(new CustomEvent('edzet:command-palette'))
  }
</script>

<button class="ghost popover-row palette" type="button" title="Search commands" onclick={openPalette}>
  <Command size={15} strokeWidth={1.75} />Command Palette<kbd class="shortcut">{paletteKey}</kbd>
</button>
<p class="group-title">Workspace</p>
{#each tools as tool (tool.id)}
  <button id={tool.id === 'mcp' ? 'mcp-toggle' : undefined} aria-haspopup="dialog" class="ghost popover-row" type="button" onclick={() => onselect(tool.id)}>
    <tool.icon size={15} strokeWidth={1.75} />{t(tool.label)}
  </button>
{/each}
{#if pluginItems.length}
  <hr class="popover-divider" />
  <div role="group" aria-label="Plugin actions">
    <p class="group-title">Plugin actions</p>
    {#each pluginItems as item (item.key)}
      {@const Icon = resolvePluginIcon(item.icon)}
      <button class="ghost popover-row" type="button" onclick={() => { onclose?.(); plugins.runContextMenuItem(item) }}>
        <Icon size={15} strokeWidth={1.75} /><span class="panel-title" dir="auto">{item.label}</span>
      </button>
    {/each}
  </div>
{/if}

<hr class="popover-divider" />
<div role="group" aria-labelledby="more-view-title">
  <p class="group-title" id="more-view-title">{t('view')}</p>
  <button class="ghost popover-row" type="button" aria-pressed={layout.comfortable} title={t('comfortableWidthTitle')}
    onclick={() => layout.toggleComfortable()}>
    <AlignHorizontalSpaceAround size={15} strokeWidth={1.75} />{t('comfortableWidth')}
  </button>
</div>
{#if outline || plugins.panels.length}
  <hr class="popover-divider" />
  <div role="group" aria-labelledby="more-panels-title">
    <p class="group-title" id="more-panels-title">{t('panels')}</p>
    {#if outline}
      <button id="outline-toggle" class="ghost popover-row" type="button" aria-pressed={layout.visible('outline')}
        onclick={() => layout.toggle('outline')}>
        <ListTree size={15} strokeWidth={1.75} />{t('outlinePanel')}
      </button>
    {/if}
    {#each plugins.panels as panel (panel.key)}
      {@const Icon = resolvePluginIcon(panel.icon, 'PanelRight')}
      <button class="ghost popover-row" type="button" aria-pressed={layout.visible(panel.dockId)}
        onclick={() => layout.toggle(panel.dockId)}>
        <Icon size={15} strokeWidth={1.75} /><span class="panel-title" dir="auto">{panel.title}</span>
      </button>
    {/each}
  </div>
{/if}

<style>
  .shortcut { margin-inline-start: auto; color: var(--quiet); font-family: var(--ui-font); font-size: var(--fs-12); }
  .popover-row { min-block-size: 33px; gap: 10px; padding-inline: 10px; }
  .popover-row :global(svg) { flex: none; }
  button.palette { background: var(--surface); box-shadow: inset 0 0 0 1px var(--line); }
  .popover-divider { margin: 5px 8px; }
  .group-title { padding: 7px 10px 3px; color: var(--quiet); font-size: var(--fs-11); font-weight: 600; }
  .panel-title { min-inline-size: 0; white-space: normal; overflow-wrap: anywhere; text-align: start; }
</style>
