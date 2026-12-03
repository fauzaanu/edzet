<script lang="ts">
  import { LayoutGrid, PanelRight, Puzzle, SlidersHorizontal, Terminal } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { layout } from '../stores/layout.svelte'
  import { settings } from '../stores/settings.svelte'

  export type ToolPanel = 'style' | 'templates' | 'setup' | 'plugins'
  let { onselect }: { onselect: (panel: ToolPanel) => void } = $props()
  const tools = [
    { id: 'style', label: 'stylesAndRegisters', icon: SlidersHorizontal },
    { id: 'templates', label: 'templates', icon: LayoutGrid },
    { id: 'setup', label: 'aiSetup', icon: Terminal },
    { id: 'plugins', label: 'plugins', icon: Puzzle },
  ] as const
  const themes = ['light', 'dark', 'system'] as const
</script>

<div class="theme-setting" role="group" aria-label={t('theme')}>
  <span>{t('theme')}</span>
  <div class="theme-options">
    {#each themes as theme (theme)}
      <button type="button" class="ghost" aria-pressed={settings.appearance.theme === theme} aria-disabled={settings.saving}
        onclick={() => { if (settings.appearance.theme !== theme) void settings.save({ theme }) }}>{t(theme)}</button>
    {/each}
  </div>
  {#if settings.error}<p class="error" role="alert">{settings.error}</p>{/if}
</div>
<hr class="popover-divider" />
{#each tools as tool (tool.id)}
  <button class="ghost popover-row" type="button" onclick={() => onselect(tool.id)}>
    <tool.icon size={16} strokeWidth={1.75} />{t(tool.label)}
  </button>
{/each}
{#if plugins.panels.length}
  <hr class="popover-divider" />
  <div role="group" aria-label={t('pluginPanels')}>
    {#each plugins.panels as panel (panel.key)}
      <button class="ghost popover-row" type="button" aria-pressed={layout.visible(panel.dockId)}
        onclick={() => layout.toggle(panel.dockId)}>
        <PanelRight size={16} strokeWidth={1.75} /><span dir="auto">{panel.title}</span>
      </button>
    {/each}
  </div>
{/if}

<style>
  .theme-setting { display: grid; gap: 5px; padding: 5px 6px; color: var(--muted); font-size: .875rem; }
  .theme-options { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 2px; border-radius: 7px; background: var(--pill); padding: 2px; }
  .theme-options button { padding-inline: 3px; }
  .theme-options button[aria-pressed="true"] { background: var(--paper); box-shadow: 0 1px 2px #0002; }
</style>
