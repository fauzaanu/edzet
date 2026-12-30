<script lang="ts">
  import { CheckCircle } from '@lucide/svelte'
  import { Badge, ListRow, PanelHeader, Select, Tabs } from '$lib/ui'
  import { choices } from '../catalog'

  const sources = [
    { name: 'Coral reef monitoring', author: 'Ali, A.', year: 2024, section: 'Field notes' },
    { name: 'Island biodiversity', author: 'Hassan, M.', year: 2023, section: 'Summary' },
  ]
  let style = $state('APA 7')
  let tab = $state('References')
  let selected = $state('')
</script>

<PanelHeader title="Citations" />
<div class="citations">
  <Select label="Citation style" options={choices(['APA 7', 'MLA 9', 'Chicago'])} bind:value={style} />
  <Tabs label="Citations" options={choices(['References', 'Integrity'])} bind:value={tab}>
    {#snippet children(id)}
      {#if id === 'References'}
        {#each sources as source}
          <ListRow aria-expanded={selected === source.name} onclick={() => selected = selected === source.name ? '' : source.name}>
            <span>
              <strong>{source.name}</strong>
              {#if style === 'APA 7'}{source.author} ({source.year})
              {:else if style === 'MLA 9'}{source.author} “{source.name}.” {source.year}.
              {:else}{source.author} {source.year}. <em>{source.name}.</em>{/if}
            </span>
            <Badge tone="success"><CheckCircle size={12} />Verified</Badge>
          </ListRow>
          {#if selected === source.name}<p>Cited in {source.section} · Author and year match</p>{/if}
        {/each}
      {:else}
        <p><CheckCircle size={15} /> Both citations match their references.</p>
        <p>0 missing references · 0 unused entries</p>
      {/if}
    {/snippet}
  </Tabs>
</div>

<style>
  .citations { padding: var(--space-section); }
  .citations :global(select) { inline-size: 100%; margin-block-end: var(--ui-spacing); }
  .citations :global(.ui-row) { background: var(--paper); margin-block: var(--ui-spacing); padding: var(--space-section); flex-wrap: wrap; }
  span { flex: 1; color: var(--muted); font-weight: 400; }
  strong { display: block; color: var(--ink); }
  p { color: var(--muted); margin-block: var(--ui-spacing); }
</style>
