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
    const seen = new Set(base.map(item => item.id))
    const merged = [...base]
    for (const item of remote) {
      if (!item?.id || seen.has(item.id)) continue
      seen.add(item.id)
      const fallback = base[0]
      merged.push({
        id: item.id,
        name: item.name || item.id,
        title: item.name || 'Untitled presentation',
        source: mapStarterSource(item.source),
        slideCount: item.slideCount && item.slideCount > 0 ? item.slideCount : 1,
        hint: item.description || `Create a presentation from ${item.name || item.id}`,
        body: title => item.body ? item.body : fallback.body(title),
      })
    }
    return merged
  }
</script>

<script lang="ts">
  import { ArrowLeft } from '@lucide/svelte'
  import { Call } from '@wailsio/runtime'
  import { onMount, tick } from 'svelte'

  let { onselect, onback }: {
    onselect: (starter: DeckStarterChoice) => void
    onback?: () => void
  } = $props()

  let starters = $state<DeckStarterChoice[]>(coreStarterChoices())
  let active = $state(0)
  let listEl = $state<HTMLDivElement>()

  onMount(() => {
    void loadCatalog()
    void tick().then(() => focusRow(0))
  })

  async function loadCatalog() {
    try {
      const reg = await Call.ByName('edzet/internal/desktop.PresentationService.ListDeckDesigns', '') as {
        starters?: RegistryStarterItem[]
      } | null
      if (reg?.starters?.length) {
        starters = mergeStarterChoices(reg.starters)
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
      <button type="button" class="starter-back" title="Back to new item menu" aria-label="Back" onclick={onback}>
        <ArrowLeft size={14} strokeWidth={2} aria-hidden="true" />
      </button>
    {/if}
    <span class="starter-title">Presentation starter</span>
  </div>
  <div class="starter-list" bind:this={listEl} role="listbox" aria-label="Choose a starter deck">
    {#each starters as starter, index (starter.id)}
      <button
        type="button"
        class="starter-row"
        data-starter-row
        role="option"
        aria-selected={index === active}
        tabindex={index === active ? 0 : -1}
        title={starter.hint}
        onfocus={() => { active = index }}
        onclick={() => onselect(starter)}
      >
        <span class="starter-name" dir="auto">{starter.name}</span>
        <span class="starter-meta">
          <span>{starter.source}</span>
          <span>{starter.slideCount} {starter.slideCount === 1 ? 'slide' : 'slides'}</span>
        </span>
      </button>
    {/each}
  </div>
</div>

<style>
  .starter-popover {
    display: grid;
    gap: 4px;
    min-inline-size: 12rem;
  }
  .starter-head {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 2px 4px 4px;
    border-bottom: 1px solid var(--line);
  }
  .starter-back {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 22px;
    block-size: 22px;
    padding: 0;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--muted);
  }
  .starter-back:hover { background: var(--surface); color: var(--ink); }
  .starter-title {
    font-size: 12px;
    font-weight: 600;
    color: var(--ink);
  }
  .starter-list {
    display: grid;
    gap: 2px;
    max-block-size: 260px;
    overflow-y: auto;
  }
  .starter-row {
    display: grid;
    gap: 2px;
    inline-size: 100%;
    padding: 6px 8px;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    text-align: start;
  }
  .starter-row:hover,
  .starter-row:focus-visible {
    background: var(--surface);
  }
  .starter-name {
    font-size: var(--fs-13);
    font-weight: 500;
    line-height: 1.25;
  }
  .starter-meta {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 11px;
    color: var(--muted);
  }
</style>
