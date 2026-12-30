<script lang="ts">
  import { Badge, ListRow, Section } from '$lib/ui'
  import { groups, native, overview, pages, type Page } from '../catalog'

  let { page, navigate }: { page: Page; navigate: (id: Page) => void } = $props()
  const colors = ['frame', 'chrome', 'paper', 'surface', 'elevated', 'pill', 'ink', 'muted', 'quiet',
    'line', 'bezel', 'accent', 'accent-solid', 'selection', 'success', 'warning', 'danger']
  const spacing = ['space-tight', 'ui-spacing', 'space-section', 'ui-choice-height', 'h-compact', 'h-control', 'h-primary', 'h-workspace-header']
  const radii = ['r-paper', 'r-chip', 'r-control', 'r-card', 'r-modal', 'r-full']
  const components = pages.filter(id => !overview[id] || native.has(id))

  function measure(el: HTMLElement) {
    const observer = new ResizeObserver(() => {
      el.dataset.value = parseFloat(getComputedStyle(el).width).toFixed(1).replace(/\.0$/, '') + ' px'
    })
    observer.observe(el)
    return { destroy: () => observer.disconnect() }
  }
</script>

<article>
  {#if page === 'Tokens'}
    <div class="ladder">
      <strong>CSS token</strong><strong>Light</strong><strong>Dark</strong>
      {#each colors as token}
        <code>--{token}</code>
        {#each ['light', 'dark'] as theme}
          <div class="surface" style:color-scheme={theme}>
            <div class="sample" style:background={'var(--' + token + ')'}></div>
          </div>
        {/each}
      {/each}
    </div>
  {:else if page === 'Matrix'}
    <Section title="Mobile-first parity matrix">
      <p>{native.size} native captures per theme · {components.length} desktop examples</p>
      {#each Object.entries(groups) as [name, items]}
        <h3>{name}</h3>
        {#each items.filter(id => components.includes(id)) as id}
          <ListRow onclick={() => navigate(id)}>
            <span>{id}</span>
            <Badge tone={native.has(id) ? 'accent' : 'neutral'}>{native.has(id) ? 'Mobile + Desktop' : 'Desktop only'}</Badge>
          </ListRow>
        {/each}
      {/each}
    </Section>
  {:else}
    {#each (page === 'Radii' ? radii : spacing) as token}
      <div class="metric">
        <code>--{token}</code>
        {#if page === 'Radii'}
          <div class="shape" style:--r-sample={'var(--' + token + ')'}></div>
        {:else}
          <div class="measure" use:measure style:width={'var(--' + token + ')'}></div>
        {/if}
      </div>
    {/each}
  {/if}
</article>

<style>
  article { background: var(--paper); border-radius: var(--r-card); box-shadow: var(--paper-shadow); padding: var(--space-section); }
  .ladder { display: grid; grid-template-columns: minmax(min(44%, 11rem), 1fr) repeat(2, minmax(0, 2fr)); gap: var(--ui-spacing); align-items: center; }
  .surface { background: var(--paper); border-radius: var(--r-control); }
  .sample { block-size: var(--h-control); border-radius: inherit; box-shadow: var(--raise-edge); }
  .metric { gap: var(--ui-spacing); display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); align-items: center; padding: var(--ui-spacing); }
  .metric + .metric { border-block-start: 1px solid var(--line); }
  .shape, .measure { block-size: var(--h-workspace-header); background: var(--accent-solid); }
  .shape { border-radius: var(--r-sample); inline-size: min(100%, 7rem); }
  .measure { block-size: var(--h-compact); position: relative; border-radius: var(--r-mark); }
  .measure::after { content: attr(data-value); position: absolute; inset-inline-start: calc(100% + var(--ui-spacing)); white-space: nowrap; }
  span { flex: 1; }
  code { overflow-wrap: anywhere; }
  strong, h3 { font-size: var(--fs-13); }
  h3 { margin-block-start: var(--ui-spacing); }
  p { color: var(--muted); }
</style>
