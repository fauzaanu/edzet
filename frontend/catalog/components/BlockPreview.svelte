<script lang="ts">
  import { PanelFrame, SegmentedControl } from '$lib/ui'
  import type { Page } from '../catalog'
  import { usageStates, type Props } from '../props'
  import UsagePanel from './UsagePanel.svelte'
  import ProjectsExplorer from './ProjectsExplorer.svelte'
  import AiChatPanel from './AiChatPanel.svelte'
  import SubagentsPanel from './SubagentsPanel.svelte'
  import BrowserPanel from './BrowserPanel.svelte'
  import CitationsPanel from './CitationsPanel.svelte'
  import WorkspaceChrome from './WorkspaceChrome.svelte'

  let { page, rtl, navigate, values = $bindable() }: {
    page: Page; rtl: boolean; navigate: (page: Page) => void; values: Props
  } = $props()
  const states = usageStates.map(id => ({ id, label: id }))
</script>

<div class="block">
  <div class="dock" class:wide={page === 'WorkspaceChrome'} class:tools={page === 'ExportAndAppearance'}>
    <PanelFrame />
    {#if page === 'UsagePanel'}
      <UsagePanel bind:usage={values.usage} />
    {:else if page === 'ProjectsExplorer'}
      <ProjectsExplorer {rtl} />
    {:else if page === 'AiChatPanel'}
      <AiChatPanel {rtl} />
    {:else if page === 'SubagentsPanel'}
      <SubagentsPanel />
    {:else if page === 'BrowserPanel'}
      <BrowserPanel />
    {:else if page === 'RevisionHistory'}
      {#await import('./RevisionHistory.svelte') then history}
        <history.default />
      {/await}
    {:else if page === 'CitationsPanel'}
      <CitationsPanel />
    {:else if page === 'ExportAndAppearance'}
      {#await import('./ExportAndAppearance.svelte') then tools}
        <tools.default />
      {/await}
    {:else if page === 'WorkspaceChrome'}
      <WorkspaceChrome {rtl} {navigate} />
    {/if}
  </div>
  {#if page === 'UsagePanel'}
    <SegmentedControl label="Usage state" options={states} value={values.usage} onchange={value => values.usage = value} />
  {/if}
</div>

<style>
  .block {
    display: flex; align-items: center; justify-content: center; flex-direction: column;
    padding: var(--space-section); gap: var(--space-section); flex: 1; min-inline-size: 0;
  }
  .dock {
    position: relative; inline-size: min(100%, 26rem); container: dock / inline-size;
    background: var(--chrome); font-size: var(--fs-13); overflow-wrap: anywhere;
  }
  .tools { inline-size: min(100%, 34rem); }
  .wide { inline-size: 100%; }
  .dock > :global(.ui-header) {
    min-block-size: var(--h-workspace-header); border-block-end: 1px solid var(--line);
    padding-inline: var(--space-section) var(--ui-spacing);
  }
  .dock > :global(.ui-header h2) { font-size: var(--fs-14); }
  .block > :global(.ui-choices) { max-inline-size: 100%; }
  .block > :global(.ui-choices button) { font-size: var(--fs-12); padding-inline: var(--ui-spacing); }
</style>
