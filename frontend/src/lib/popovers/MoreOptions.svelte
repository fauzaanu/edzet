<script lang="ts">
  import { LayoutGrid, ListTree, PanelRight, Puzzle, Settings, SlidersHorizontal, Terminal } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { layout } from '../stores/layout.svelte'

  export type ToolPanel = 'settings' | 'style' | 'templates' | 'setup' | 'plugins'
  let { onselect, outline = false }: { onselect: (panel: ToolPanel) => void; outline?: boolean } = $props()
  const tools = [
    { id: 'settings', label: 'settings', icon: Settings },
    { id: 'style', label: 'stylesAndRegisters', icon: SlidersHorizontal },
    { id: 'templates', label: 'templates', icon: LayoutGrid },
    { id: 'setup', label: 'aiSetup', icon: Terminal },
    { id: 'plugins', label: 'plugins', icon: Puzzle },
  ] as const
</script>

{#each tools as tool (tool.id)}
  <button class="ghost popover-row" type="button" onclick={() => onselect(tool.id)}>
    <tool.icon size={15} strokeWidth={1.75} />{t(tool.label)}
  </button>
{/each}
{#if outline || plugins.panels.length}
  <hr class="popover-divider" />
  <div role="group" aria-label={t('panels')}>
    {#if outline}
      <button id="outline-toggle" class="ghost popover-row" type="button" aria-pressed={layout.visible('outline')}
        onclick={() => layout.toggle('outline')}>
        <ListTree size={15} strokeWidth={1.75} />{t('outlinePanel')}
      </button>
    {/if}
    {#each plugins.panels as panel (panel.key)}
      <button class="ghost popover-row" type="button" aria-pressed={layout.visible(panel.dockId)}
        onclick={() => layout.toggle(panel.dockId)}>
        <PanelRight size={15} strokeWidth={1.75} /><span dir="auto">{panel.title}</span>
      </button>
    {/each}
  </div>
{/if}
