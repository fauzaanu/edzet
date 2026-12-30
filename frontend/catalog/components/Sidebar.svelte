<script lang="ts">
  import { EmptyState, ListRow, ScrollArea, SearchInput } from '$lib/ui'
  import { Component, Monitor, Smartphone } from '@lucide/svelte'
  import { groups, native, overview, primitives, type Page } from '../catalog'

  let { page, navigate }: { page: Page; navigate: (page: Page) => void } = $props()
  let nav: HTMLElement
  $effect(() => {
    nav.querySelector('[data-page="' + page + '"]')?.scrollIntoView({ block: 'nearest' })
  })
  let search = $state('')
  const matches = $derived(Object.entries(groups).map(([name, items]) => ({
    name, items: items.filter(id => [name, name in primitives ? 'Primitives' : '', id, overview[id], native.get(id)?.label]
      .join(' ').toLowerCase().includes(search.trim().toLowerCase())),
  })).filter(group => group.items.length))
</script>

<nav bind:this={nav} aria-label="Catalog">
  <div class="brand"><Component size={21} /><strong>Edzet</strong> Design system</div>
  <div class="find">
    <SearchInput label="Search components" bind:value={search}
      onkeydown={event => { if (event.key === 'Enter' && matches.length) navigate(matches[0].items[0]) }} />
  </div>
  <ScrollArea label="Components">
    {#each matches as group, i}
      {@const primitive = group.name in primitives}
      {#if primitive && !(matches[i - 1]?.name in primitives)}<h2>Primitives</h2>{/if}
      <section>
        {#if primitive}<h3>{group.name}</h3>{:else}<h2>{group.name}</h2>{/if}
        {#each group.items as id}
          <ListRow data-page={id} aria-current={page === id ? 'page' : undefined} onclick={() => navigate(id)}>
            <span>{overview[id] ?? id}</span>
            {#if !overview[id] || native.has(id)}
              <span class="platform" title={native.has(id) ? 'Mobile + Desktop' : 'Desktop only'}>
                {#if native.has(id)}<Smartphone size={13} />{/if}<Monitor size={13} />
              </span>
            {/if}
          </ListRow>
        {/each}
      </section>
    {:else}
      <EmptyState message="No matching components" />
    {/each}
  </ScrollArea>
</nav>

<style>
  nav { display: flex; flex-direction: column; block-size: 100%; min-block-size: 0; }
  .brand {
    display: flex; align-items: center; gap: var(--ui-spacing); color: var(--muted);
    padding-inline: var(--space-section); min-block-size: var(--h-workspace-header);
    font-size: var(--fs-13); border-block-end: 1px solid var(--line);
  }
  .brand :global(svg) { color: var(--accent); }
  strong { font-size: var(--fs-16); color: var(--ink); }
  .find { padding: var(--space-section) var(--ui-spacing) var(--ui-spacing); }
  section { padding: var(--ui-spacing); }
  nav :global(.ui-scroll > div) { gap: 0; }
  nav :global(.ui-scroll > div > h2) { padding: var(--ui-spacing) var(--ui-spacing) 0; border-block-start: 1px solid var(--line); }
  h3 { margin-inline: var(--ui-spacing); font-size: var(--fs-12); color: var(--quiet); }
  h2 {
    margin: var(--space-tight) var(--ui-spacing); color: var(--muted);
    font-size: var(--fs-11); letter-spacing: .07em; text-transform: uppercase;
  }
  nav :global(.ui-row) { justify-content: space-between; flex-wrap: wrap; font-weight: 450; }
  nav :global(.ui-row[aria-current]) { background: var(--selection); color: var(--accent); font-weight: 650; }
  .platform { display: flex; gap: var(--space-tight); color: var(--quiet); }
</style>
