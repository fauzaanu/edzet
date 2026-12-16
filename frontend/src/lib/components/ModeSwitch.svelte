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
  <div class="core-modes">
    {#each workspaceModes as mode (mode.id)}
      {@const selected = modeSelected(inactive, workspaceMode.current, mode.id)}
      <button type="button" class="ghost" role="radio" aria-checked={selected} data-mode={mode.id}
        tabindex={focusStop === mode.id ? 0 : -1} title={mode.name} aria-label={mode.name} onclick={() => onchange(mode.id)}>
        <mode.icon size={compact ? 14 : 13} strokeWidth={1.9} /><span class="mode-label">{mode.label}</span>
      </button>
    {/each}
  </div>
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
  .core-modes { display: flex; gap: 2px; }
  .mode-switch :global(button.ghost:not(.tab-menu-row)) {
    gap: 4px;
    min-block-size: var(--h-compact);
    padding: 0 7px;
    border: 0;
    border-radius: var(--r-chip);
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .mode-switch :global(button.ghost:is([aria-checked='true'], .current):enabled) {
    background: var(--paper);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }
  .mode-switch.fill {
    display: flex;
    inline-size: 100%;
    min-inline-size: 0;
    padding: 0;
    background: transparent;
  }
  .mode-switch.fill :global(button.ghost:is([aria-checked='true'], .current):enabled) {
    position: relative;
    color: var(--accent);
    background: transparent;
    box-shadow: none;
  }
  .mode-switch.fill :global(button.ghost:is([aria-checked='true'], .current):enabled)::after {
    content: '';
    position: absolute;
    inset-inline: 4px;
    inset-block-end: -8px;
    block-size: 2px;
    background: currentColor;
  }
  /* Measure only the space left for the three core modes after plugin buttons. */
  .mode-switch.fill .core-modes { flex: 1; min-inline-size: 0; container: core-modes / inline-size; }
  .mode-switch.fill .core-modes button { flex: 1 1 auto; padding-inline: 2px; }
  .mode-switch.fill :global(button:is(.plugin-tab, .more-tabs)) { flex: none; inline-size: var(--h-compact); }
  .mode-switch.fill .plugin-tab .mode-label { display: none; }
  .mode-switch.compact .mode-label { display: none; }
  @container core-modes (max-width: 190px) {
    .mode-switch.fill .mode-label { display: none; }
  }
  .plugin-tab .mode-label { max-inline-size: 9rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tab-menu { display: grid; grid-template-columns: minmax(0, 1fr); grid-auto-rows: max-content; align-content: start; gap: 2px; }
  .tab-menu .tab-menu-row { justify-content: flex-start; gap: 8px; min-inline-size: 0; min-block-size: 30px; padding-inline: 8px;
    border-radius: 6px; text-align: start; font-size: var(--fs-13); }
  .tab-menu-row span { overflow: hidden; text-overflow: ellipsis; }
  .tab-menu .tab-menu-row[aria-current='page'] { background: var(--pill); color: var(--ink); }
</style>
