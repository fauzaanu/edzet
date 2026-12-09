<script lang="ts">
  import { Ellipsis } from '@lucide/svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { inlinePluginTabs, workspaceMode, workspaceModes, type WorkspaceMode } from '../stores/mode.svelte'
  import Popover from './Popover.svelte'

  let { onchange }: { onchange: (mode: WorkspaceMode) => void } = $props()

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
<div class="mode-switch" role="radiogroup" aria-label="Workspace mode" tabindex="-1" onkeydown={keys}>
  {#each workspaceModes as mode (mode.id)}
    {@const selected = workspaceMode.current === mode.id}
    <button type="button" class="ghost" role="radio" aria-checked={selected} data-mode={mode.id}
      tabindex={focusStop === mode.id ? 0 : -1} title={mode.name} aria-label={mode.name} onclick={() => onchange(mode.id)}>
      <mode.icon size={14} strokeWidth={1.9} /><span class="mode-label">{mode.label}</span>
    </button>
  {/each}
  {#each shownTabs as tab (tab.id)}
    {@const selected = workspaceMode.current === tab.id}
    {@const TabIcon = resolvePluginIcon(tab.icon)}
    <button type="button" class="ghost plugin-tab" role="radio" aria-checked={selected} data-mode={tab.id}
      tabindex={focusStop === tab.id ? 0 : -1} title={tab.title} aria-label={tab.title} onclick={() => onchange(tab.id)}>
      <TabIcon size={14} strokeWidth={1.9} /><span class="mode-label" dir="auto">{tab.label}</span>
    </button>
  {/each}
  {#if moreTabs.length}
    {@const inMenu = moreTabs.some(tab => tab.id === workspaceMode.current)}
    <Popover label="More tabs" title="More plugin tabs" triggerClass={'ghost more-tabs' + (inMenu ? ' current' : '')} width="13rem">
      {#snippet trigger()}<Ellipsis size={14} strokeWidth={1.9} aria-hidden="true" />{/snippet}
      {#snippet children(close)}
        <div class="tab-menu">
          {#each moreTabs as tab (tab.id)}
            {@const TabIcon = resolvePluginIcon(tab.icon)}
            <button type="button" class="ghost tab-menu-row" aria-current={workspaceMode.current === tab.id ? 'page' : undefined}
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
