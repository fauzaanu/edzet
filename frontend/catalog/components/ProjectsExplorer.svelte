<script lang="ts">
  import { ChevronDown, ChevronRight, FileText, Folder, FolderOpen, Image, Plus, SlidersHorizontal } from '@lucide/svelte'
  import { EmptyState, IconButton, ListRow, PanelHeader, Popover, SearchInput, SegmentedControl } from '$lib/ui'
  import { choices } from '../catalog'
  import { dhivehi } from '../hosts.svelte'

  let { rtl }: { rtl: boolean } = $props()
  const projects = $state([
    { name: 'Coastal survey', files: ['Field notes.edzet', 'Survey schedule.edzet', 'Lagoon.jpg'],
      drafts: [dhivehi + '.edzet', 'Morning crossing.edzet', 'Reef map.png'], open: true, expanded: true },
    { name: 'Q4 Launch Deck', files: ['Brief.edzet', 'Cover.png'], drafts: ['Outline.edzet'], open: false, expanded: false },
    { name: 'Personal', files: ['Journal.edzet', 'Travel.jpg'], drafts: ['Reading list.edzet'], open: false, expanded: false },
  ])
  let active = $state(projects[0])
  let selected = $state('Field notes.edzet')
  let filter = $state('Edzet')
  let query = $state('')
  let count = $state(0)
  const matches = (name: string) => (filter === 'All' || (filter === 'Edzet') === name.endsWith('.edzet'))
    && name.toLowerCase().includes(query.trim().toLowerCase())

  function add() {
    selected = 'Untitled ' + ++count + '.edzet'
    active.files.unshift(selected)
    active.open = true
    query = ''
    filter = 'Edzet'
  }
</script>

{#snippet files(names: string[])}
  {#each names as name}
    <ListRow aria-pressed={selected === name} onclick={() => selected = name}>
      {#if name.endsWith('.edzet')}<FileText size={15} />{:else}<Image size={15} />{/if}
      <span dir="ltr">{#if rtl && name === 'Field notes.edzet'}<bdi>{dhivehi}</bdi> · {/if}<bdi>{name.slice(0, name.lastIndexOf('.'))}</bdi>{name.slice(name.lastIndexOf('.'))}</span>
    </ListRow>
  {/each}
{/snippet}

<PanelHeader title="Projects">
  <IconButton label="New document" onclick={add}><Plus size={16} /></IconButton>
  <Popover label="Files view" align="end" triggerClass="ghost icon">
    {#snippet trigger()}<SlidersHorizontal size={16} />{/snippet}
    {#snippet children(close)}
      <ListRow onclick={() => { active.open = active.expanded = true; close() }}>Expand folders</ListRow>
      <ListRow onclick={() => { active.expanded = false; close() }}>Collapse folders</ListRow>
    {/snippet}
  </Popover>
</PanelHeader>
<div class="tree">
  <SearchInput label="Search files" bind:value={query} oninput={() => { active.open = active.expanded = true }} />
  <SegmentedControl label={'Files in ' + active.name} options={choices(['Edzet', 'Assets', 'All'])}
    value={filter} onchange={id => { filter = id; active.open = true }} />
  {#each projects as project}
    {@const current = project === active}
    <ListRow class="root" aria-expanded={project.open} aria-current={current ? 'true' : undefined}
      onclick={() => {
        if (!current) { active = project; query = ''; selected = ''; project.open = true }
        else project.open = !project.open
      }}>
      {#if project.open}<ChevronDown size={14} /><FolderOpen size={16} />{:else}<ChevronRight size={14} /><Folder size={16} />{/if}
      {project.name}
    </ListRow>
    {#if project.open}
      {@const direct = current ? project.files.filter(matches) : project.files}
      {@const drafts = current ? project.drafts.filter(matches) : project.drafts}
      <div class="branch">
        {@render files(direct)}
        {#if drafts.length}
          <ListRow aria-expanded={project.expanded} onclick={() => project.expanded = !project.expanded}>
            {#if project.expanded}<ChevronDown size={14} />{:else}<ChevronRight size={14} />{/if}
            <Folder size={15} />Drafts
          </ListRow>
          {#if project.expanded}<div class="branch">{@render files(drafts)}</div>{/if}
        {:else if !direct.length}
          <EmptyState message="No matching files" />
        {/if}
      </div>
    {/if}
  {/each}
</div>

<style>
  .tree { padding: var(--ui-spacing); }
  .tree :global(.ui-choices) { inline-size: 100%; margin-block: var(--ui-spacing); }
  .tree :global(.root) { font-weight: 600; }
  .tree :global(.root[aria-current]) { color: var(--accent); }
  .tree :global(.ui-row) { white-space: normal; text-align: start; }
  .branch { margin-inline-start: var(--space-section); padding-inline-start: var(--ui-spacing); border-inline-start: 1px solid var(--bezel); }
  bdi { font-family: var(--writing-font); }
</style>
