<script lang="ts">
  import { Command, ListTree, Plug, Terminal } from '@lucide/svelte'
  import ListRow from '../ui/ListRow.svelte'
  import { t } from '../i18n.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { layout } from '../stores/layout.svelte'

  export type ToolPanel = 'setup'
  let { onselect, onclose, outline = false }: {
    onselect: (panel: ToolPanel | 'mcp') => void; onclose?: () => void; outline?: boolean
  } = $props()
  const tools = [
    { id: 'setup', label: 'aiSetup', icon: Terminal },
    { id: 'mcp', label: 'connectViaMCP', icon: Plug },
  ] as const
  const paletteKey = /mac|iphone|ipad/i.test(globalThis.navigator?.platform ?? '') ? '⇧⌘P' : 'Ctrl+Shift+P'
  const pluginItems = $derived(plugins.contextMenuFor('more'))
  const leftPluginPanels = $derived(plugins.panels.filter(panel => !layout.isRight(panel.dockId)))

  function openPalette() {
    onclose?.()
    window.dispatchEvent(new CustomEvent('edzet:command-palette'))
  }
</script>

<ListRow density="compact" title="Search commands" onclick={openPalette}>
  <Command size={15} strokeWidth={1.75} />Command Palette<kbd class="shortcut">{paletteKey}</kbd>
</ListRow>
<p class="group-title">Workspace</p>
{#each tools as tool (tool.id)}
  <ListRow id={tool.id === 'mcp' ? 'mcp-toggle' : undefined} aria-haspopup="dialog" density="compact" onclick={() => onselect(tool.id)}>
    <tool.icon size={15} strokeWidth={1.75} />{t(tool.label)}
  </ListRow>
{/each}
{#if pluginItems.length}
  <hr class="popover-divider" />
  <div class="ui-row-stack" role="group" aria-label="Plugin actions">
    <p class="group-title">Plugin actions</p>
    {#each pluginItems as item (item.key)}
      {@const Icon = resolvePluginIcon(item.icon)}
      <ListRow density="compact" onclick={() => { onclose?.(); plugins.runContextMenuItem(item) }}>
        <Icon size={15} strokeWidth={1.75} /><span class="panel-title" dir="auto">{item.label}</span>
      </ListRow>
    {/each}
  </div>
{/if}
{#if outline || leftPluginPanels.length}
  <hr class="popover-divider" />
  <div class="ui-row-stack" role="group" aria-labelledby="more-panels-title">
    <p class="group-title" id="more-panels-title">{t('panels')}</p>
    {#if outline}
      <ListRow id="outline-toggle" density="compact" aria-pressed={layout.visible('outline')}
        onclick={() => layout.toggle('outline')}>
        <ListTree size={15} strokeWidth={1.75} />{t('outlinePanel')}
      </ListRow>
    {/if}
    {#each leftPluginPanels as panel (panel.key)}
      {@const Icon = resolvePluginIcon(panel.icon, 'PanelRight')}
      <ListRow density="compact" aria-pressed={layout.visible(panel.dockId)}
        onclick={() => layout.toggle(panel.dockId)}>
        <Icon size={15} strokeWidth={1.75} /><span class="panel-title" dir="auto">{panel.title}</span>
      </ListRow>
    {/each}
  </div>
{/if}

<style>
  .shortcut { margin-inline-start: auto; color: var(--quiet); font-family: var(--ui-font); font-size: var(--fs-12); }

  .popover-divider { margin: 5px 8px; }
  .group-title { padding: 7px 10px 3px; color: var(--quiet); font-size: var(--fs-11); font-weight: 600; }
  .panel-title { min-inline-size: 0; white-space: normal; overflow-wrap: anywhere; text-align: start; }
</style>
