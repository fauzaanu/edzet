<script lang="ts" module>
  import { DECK_STARTERS, starterBody, type DeckStarter } from '../presentations/starters'

  export type StarterSourceLabel = 'Core' | 'Plugin' | 'Saved' | 'Vault'

  export interface DeckStarterChoice {
    id: string
    name: string
    title: string
    source: StarterSourceLabel
    slideCount: number
    hint: string
    body: (title: string) => string
    registryStarterId?: string
  }

  export interface RegistryStarterItem {
    id: string
    name: string
    source?: string
    slideCount?: number
    description?: string
    body?: string
  }

  export function mapStarterSource(source?: string): StarterSourceLabel {
    switch ((source ?? '').toLowerCase()) {
      case 'plugin': return 'Plugin'
      case 'user':
      case 'saved': return 'Saved'
      case 'vault': return 'Vault'
      default: return 'Core'
    }
  }

  export function coreStarterChoices(): DeckStarterChoice[] {
    return DECK_STARTERS.map((starter: DeckStarter) => ({
      id: starter.id,
      name: starter.name,
      title: starter.title,
      source: 'Core',
      slideCount: starter.build(starter.title).slides.length,
      hint: starter.hint,
      body: title => starterBody(starter, title),
    }))
  }

  export function mergeStarterChoices(remote: RegistryStarterItem[] | null | undefined): DeckStarterChoice[] {
    const base = coreStarterChoices()
    if (!remote?.length) return base
    const fallback = base[0]
    const seen = new Set<string>()
    const mapped: DeckStarterChoice[] = []
    for (const item of remote) {
      if (!item?.id || seen.has(item.id)) continue
      seen.add(item.id)
      mapped.push({
        id: item.id,
        name: item.name || item.id,
        title: item.name || 'Untitled presentation',
        source: mapStarterSource(item.source),
        slideCount: item.slideCount && item.slideCount > 0 ? item.slideCount : 1,
        hint: item.description || `Create a presentation from ${item.name || item.id}`,
        body: title => item.body ? item.body : fallback.body(title),
        registryStarterId: item.id,
      })
    }
    if (!mapped.length) return base
    const isBlank = (id: string) => id === 'blank' || id.endsWith(':blank')
    const blanks = mapped.filter(item => isBlank(item.id))
    const rest = mapped.filter(item => !isBlank(item.id))
    return [...blanks, ...rest]
  }
</script>

<script lang="ts">
  import { dhivehiFeature } from '../dhivehi/feature.svelte'
  import { Button, IconButton } from '../ui'
  import { ArrowLeft } from '@lucide/svelte'
  import { Call } from '../core/runtime'
  import { onMount, tick } from 'svelte'

  let { onselect, onback }: {
    onselect: (starter: DeckStarterChoice) => void
    onback?: () => void
  } = $props()

  let catalog = $state<DeckStarterChoice[]>(coreStarterChoices())
  const starters = $derived(catalog.filter(item => dhivehiFeature.enabled ||
    (item.id !== 'plugin:slide-design:bilingual' && !(item.source === 'Core' && item.id === 'bilingual'))))
  let active = $state(0)
  let listEl = $state<HTMLDivElement>()

  onMount(() => {
    void loadCatalog()
    void tick().then(() => focusRow(0))
  })

  async function loadCatalog() {
    try {
      const reg = await Call.ByName('PresentationService', 'ListDeckDesigns', '') as {
        starters?: RegistryStarterItem[]
      } | null
      if (reg?.starters?.length) {
        catalog = mergeStarterChoices(reg.starters)
      }
    } catch {
      // Offline or test environment: keep core DECK_STARTERS fallback.
    }
  }

  function focusRow(index: number) {
    const rows = listEl?.querySelectorAll<HTMLButtonElement>('[data-starter-row]')
    if (!rows?.length) return
    active = Math.max(0, Math.min(index, rows.length - 1))
    rows[active]?.focus()
  }

  function keydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && onback) {
      event.preventDefault()
      event.stopPropagation()
      onback()
    } else if (event.key === 'ArrowDown') {
      event.preventDefault()
      focusRow(active + 1)
    } else if (event.key === 'ArrowUp') {
      event.preventDefault()
      focusRow(active - 1)
    } else if (event.key === 'Home') {
      event.preventDefault()
      focusRow(0)
    } else if (event.key === 'End') {
      event.preventDefault()
      focusRow(starters.length - 1)
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="starter-popover" role="region" aria-label="Presentation starters" onkeydown={keydown}>
  <div class="starter-head">
    {#if onback}
      <IconButton class="starter-back" title="Back to new item menu" label="Back" onclick={onback}>
        <ArrowLeft size={14} strokeWidth={2} aria-hidden="true" />
      </IconButton>
    {/if}
    <span class="starter-title">Presentation starter</span>
  </div>
  <div class="starter-list" bind:this={listEl} role="listbox" aria-label="Choose a starter deck">
    {#each starters as starter, index (starter.id)}
      <Button variant="plain" class="starter-row"
        data-starter-row
        role="option"
        aria-selected={index === active}
        tabindex={index === active ? 0 : -1}
        title={starter.hint}
        onfocus={() => { active = index }}
        onclick={() => onselect(starter)}
      >
        <span class="starter-row-inner">
          <span class="starter-name" dir="auto">{starter.name}</span>
          <span class="starter-meta">
            <span>{starter.source}</span>
            <span aria-hidden="true">·</span>
            <span>{starter.slideCount} {starter.slideCount === 1 ? 'slide' : 'slides'}</span>
          </span>
        </span>
      </Button>
    {/each}
  </div>
</div>

<style>
  .starter-popover {
    display: flex;
    flex-direction: column;
    gap: 4px;
    inline-size: 100%;
    min-inline-size: 0;
    overflow: hidden;
    user-select: none;
    -webkit-user-select: none;
  }
  .starter-head {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 2px 4px 6px;
    border-bottom: 1px solid var(--line);
    min-inline-size: 0;
  }
  .starter-head :global(.starter-back) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
    inline-size: 24px;
    block-size: 24px;
    min-block-size: 0;
    padding: 0;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--muted);
  }
  .starter-head :global(.starter-back:hover) { background: var(--surface); color: var(--ink); }
  .starter-title {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
  }
  .starter-list {
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
    max-block-size: 280px;
    overflow-y: auto;
    overflow-x: hidden;
    inline-size: 100%;
    min-inline-size: 0;
    padding: 2px;
    box-sizing: border-box;
  }
  .starter-list :global(.starter-row) {
    display: block;
    flex: none;
    inline-size: 100%;
    min-inline-size: 0;
    min-block-size: 0;
    padding: 7px 9px;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    text-align: start;
    white-space: normal;
    box-sizing: border-box;
  }
  .starter-row-inner {
    display: flex;
    flex-direction: column;
    gap: 2px;
    inline-size: 100%;
  }
  .starter-list :global(.starter-row:hover),
  .starter-list :global(.starter-row:focus-visible) {
    background: var(--hover);
    outline: none;
  }
  .starter-name {
    display: block;
    inline-size: 100%;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-13);
    font-weight: 500;
    line-height: 1.3;
    color: var(--ink);
    text-align: start;
  }
  .starter-meta {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: var(--fs-11);
    color: var(--muted);
    line-height: 1.25;
  }
</style>
