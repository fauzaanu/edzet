<script lang="ts">
  import { AlignHorizontalSpaceAround, LayoutGrid, ListTree, PanelRight, Settings, SlidersHorizontal, Terminal } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { layout } from '../stores/layout.svelte'

  export type ToolPanel = 'settings' | 'style' | 'templates' | 'setup'
  let { onselect, outline = false }: { onselect: (panel: ToolPanel) => void; outline?: boolean } = $props()
  const tools = [
    { id: 'settings', label: 'settings', icon: Settings },
    { id: 'style', label: 'stylesAndRegisters', icon: SlidersHorizontal },
    { id: 'templates', label: 'templates', icon: LayoutGrid },
    { id: 'setup', label: 'aiSetup', icon: Terminal },
  ] as const
</script>

{#each tools as tool (tool.id)}
  <button class="ghost popover-row" type="button" onclick={() => onselect(tool.id)}>
    <tool.icon size={15} strokeWidth={1.75} />{t(tool.label)}
  </button>
{/each}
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
      <button class="ghost popover-row" type="button" aria-pressed={layout.visible(panel.dockId)}
        onclick={() => layout.toggle(panel.dockId)}>
        <PanelRight size={15} strokeWidth={1.75} /><span class="panel-title" dir="auto">{panel.title}</span>
      </button>
    {/each}
  </div>
{/if}

<style>
  .popover-row { gap: 10px; }
  .group-title { padding: 4px 8px 4px; color: var(--quiet); font-size: var(--fs-12); font-weight: 500; }
  .panel-title { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
