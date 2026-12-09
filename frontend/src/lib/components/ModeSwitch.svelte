<script lang="ts">
  import { Ellipsis } from '@lucide/svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { inlinePluginTabs, workspaceMode, workspaceModes, type WorkspaceMode } from '../stores/mode.svelte'
  import { modeSelected } from '../studioView'
  import Popover from './Popover.svelte'

  let { onchange, fill = false, compact = false, inactive = false }: {
    onchange: (mode: WorkspaceMode) => void
    /** Stretches across the top of the Files sidebar, tabs sharing its width. */
    fill?: boolean
    /** Icons only: the top bar's minimal switch while the Files sidebar is collapsed. */
    compact?: boolean
    /** A studio view (Plugins, Benchmark) fills the canvas: no tab is selected, and any tab leaves it. */
    inactive?: boolean
  } = $props()

  // Docs, Slides and Sheets always lead. Plugin tabs follow; past three, the rest wait in one menu.
  const pluginTabs = $derived(workspaceMode.tabs)
  const shownTabs = $derived(pluginTabs.length > inlinePluginTabs ? pluginTabs.slice(0, inlinePluginTabs - 1) : pluginTabs)
  const moreTabs = $derived(pluginTabs.slice(shownTabs.length))
  const order = $derived<WorkspaceMode[]>([...workspaceModes.map(mode => mode.id), ...shownTabs.map(tab => tab.id)])
  // A tab in the menu, or a page with no tab, leaves the focus stop on the core mode beneath it.
  const focusStop = $derived(order.includes(workspaceMode.current) ? workspaceMode.current : workspaceMode.core)

  function keys(event: KeyboardEvent) {
    if (!(event.target instanceof HTMLElement) || event.target.getAttribute('role') !== 'radio') return
    const index = order.indexOf(focusStop)
    const step = event.key === 'ArrowRight' ? 1 : event.key === 'ArrowLeft' ? -1 : 0
    if (!step) return
    event.preventDefault()
    const next = order[(index + step + order.length) % order.length]
    onchange(next)
    ;(event.currentTarget as HTMLElement).querySelector<HTMLElement>(`[data-mode="${CSS.escape(next)}"]`)?.focus()
  }
</script>

<!-- One segmented control. Edzet's modes come from stores/mode.svelte.ts; plugins add tabs with api.ui.registerWorkspaceTab. -->
<div class="mode-switch" class:fill class:compact role="radiogroup" aria-label="Workspace mode" tabindex="-1" onkeydown={keys}>
  {#each workspaceModes as mode (mode.id)}
    {@const selected = modeSelected(inactive, workspaceMode.current, mode.id)}
    <button type="button" class="ghost" role="radio" aria-checked={selected} data-mode={mode.id}
      tabindex={focusStop === mode.id ? 0 : -1} title={mode.name} aria-label={mode.name} onclick={() => onchange(mode.id)}>
      <mode.icon size={14} strokeWidth={1.9} /><span class="mode-label">{mode.label}</span>
    </button>
  {/each}
  {#each shownTabs as tab (tab.id)}
    {@const selected = modeSelected(inactive, workspaceMode.current, tab.id)}
    {@const TabIcon = resolvePluginIcon(tab.icon)}
    <button type="button" class="ghost plugin-tab" role="radio" aria-checked={selected} data-mode={tab.id}
      tabindex={focusStop === tab.id ? 0 : -1} title={tab.title} aria-label={tab.title} onclick={() => onchange(tab.id)}>
      <TabIcon size={14} strokeWidth={1.9} /><span class="mode-label" dir="auto">{tab.label}</span>
    </button>
  {/each}
  {#if moreTabs.length}
    {@const inMenu = moreTabs.some(tab => modeSelected(inactive, workspaceMode.current, tab.id))}
    <Popover label="More tabs" title="More plugin tabs" triggerClass={'ghost more-tabs' + (inMenu ? ' current' : '')} width="13rem">
      {#snippet trigger()}<Ellipsis size={14} strokeWidth={1.9} aria-hidden="true" />{/snippet}
      {#snippet children(close)}
        <div class="tab-menu">
          {#each moreTabs as tab (tab.id)}
            {@const TabIcon = resolvePluginIcon(tab.icon)}
            <button type="button" class="ghost tab-menu-row" aria-current={modeSelected(inactive, workspaceMode.current, tab.id) ? 'page' : undefined}
              title={tab.title} onclick={() => { close(); onchange(tab.id) }}>
              <TabIcon size={15} strokeWidth={1.75} /><span dir="auto">{tab.label}</span>
            </button>
          {/each}
        </div>
      {/snippet}
    </Popover>
  {/if}
</div>

<style>
  .mode-switch {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--pill);
  }
  .mode-switch :global(button) {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-block-size: 26px;
    padding-inline: 9px;
    border-radius: 6px;
    color: var(--muted);
    font-size: var(--fs-13);
  }
  .mode-switch :global(button:is([aria-checked='true'], .current)) {
    background: var(--paper);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }
  /* At the top of the Files sidebar: the tabs share the sidebar width and never clip. */
  .mode-switch.fill { display: flex; inline-size: 100%; min-inline-size: 0; }
  .mode-switch.fill :global(button) { flex: 1 1 0; justify-content: center; min-inline-size: 0; padding-inline: 6px; }
  .mode-switch.fill :global(button.plugin-tab), .mode-switch.fill :global(.more-tabs) { flex: 0 0 auto; padding-inline: 7px; }
  .mode-switch.fill .mode-label { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  /* Plugin tabs show their icon in the sidebar; the name stays in aria-label and title. */
  .mode-switch.fill .plugin-tab .mode-label { display: none; }
  .mode-switch.compact .mode-label { display: none; }
  .mode-switch.compact :global(button) { padding-inline: 7px; }
  @container dock-lead (max-width: 220px) {
    .mode-switch.fill .mode-label { display: none; }
  }
  .plugin-tab .mode-label { max-inline-size: 9rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tab-menu { display: grid; gap: 2px; }
  .tab-menu .tab-menu-row { display: flex; align-items: center; gap: 8px; inline-size: 100%; min-block-size: 30px; padding-inline: 8px;
    border-radius: 6px; text-align: start; font-size: var(--fs-13); }
  .tab-menu .tab-menu-row[aria-current='page'] { background: var(--pill); color: var(--ink); }
  /* Compact widths keep the icons; each tab still carries its name as aria-label and title. */
  @container masthead (max-width: 860px) {
    .mode-label { display: none; }
    .mode-switch :global(button) { padding-inline: 7px; }
  }
  @media (max-width: 860px) {
    .mode-label { display: none; }
    .mode-switch :global(button) { padding-inline: 7px; }
  }
</style>
