<script lang="ts">
  import { Check, ChevronDown, Languages, RefreshCw, Search, SlidersHorizontal, Star, X } from '@lucide/svelte'
  import { tick } from 'svelte'
  import {
    dhivehiFit,
    filterModelEntries,
    isMacPlatform,
    resolvePickerKeyAction,
    shortcutLabel,
    THINKING_LABELS,
    type ModelEntry,
    type PickerTab,
    type ThinkingLevel,
  } from '../ai/modelPicker'
  import { providers, type HarnessId } from '../ai/providers'
  import { assistant } from '../stores/assistant.svelte'
  import { modelPicker } from '../stores/modelPicker.svelte'
  import ProviderIcon from './ProviderIcon.svelte'

  let {
    disabled = false,
    onsetup,
  }: {
    disabled?: boolean
    onsetup: () => void
  } = $props()

  const uid = $props.id()
  const popoverId = `${uid}-popover`
  const listId = `${uid}-list`
  const mac = isMacPlatform()

  let anchor = $state<HTMLButtonElement>()
  let surface = $state<HTMLDivElement>()
  let searchInput = $state<HTMLInputElement>()
  let listContainer = $state<HTMLDivElement>()

  let open = $state(false)
  let activeTab = $state<PickerTab>('antigravity')
  let query = $state('')
  let highlightedIndex = $state(0)
  let inspectedKey = $state<string | null>(null)
  let refreshing = $state(false)
  /** Shortcut hints follow keyboard navigation and hide again on pointer movement. */
  let keyboardNav = $state(false)

  const railLabels: Record<HarnessId, string> = {
    antigravity: 'Agy',
    codex: 'Codex',
    claude: 'Claude',
    openrouter: 'OR',
  }

  const active = $derived(modelPicker.activeSelection())
  const entriesByHarness = $derived(modelPicker.entriesByHarness())
  const availableHarnesses = $derived(
    new Set<HarnessId>(providers.filter(item => assistant.available(item.id)).map(item => item.id)),
  )
  const filtered = $derived(
    filterModelEntries(entriesByHarness, {
      tab: activeTab,
      query,
      favorites: modelPicker.favorites,
      availableHarnesses,
    }),
  )
  const visibleEntries = $derived(filtered.entries)
  /** Provider glyphs only help when one list mixes providers. */
  const showRowIcons = $derived(activeTab === 'favorites' || filtered.isCrossProviderFallback)

  const inspectedEntry = $derived.by(() => {
    if (inspectedKey) {
      for (const provider of providers) {
        const match = (entriesByHarness[provider.id] ?? []).find(
          item => `${item.harness}:${item.baseId}` === inspectedKey,
        )
        if (match) return match
      }
    }
    return visibleEntries[highlightedIndex] ?? visibleEntries[0] ?? active.entry
  })

  const inspectedLevel = $derived.by((): ThinkingLevel => {
    if (!inspectedEntry) return 'low'
    return modelPicker.effectiveThinkingLevel(inspectedEntry)
  })

  const triggerTitle = $derived.by(() => {
    if (!active.provider) return `AI Setup — Choose provider and model (${mac ? '⌘/' : 'Ctrl+/'})`
    const effort = active.effortLabel ? ` (${active.effortLabel})` : ''
    return `${active.provider.label} · ${active.modelLabel}${effort} — Switch model (${mac ? '⌘/' : 'Ctrl+/'})`
  })

  const activeDescendantId = $derived(
    visibleEntries[highlightedIndex] ? `${listId}-opt-${highlightedIndex}` : undefined,
  )

  function rowKey(entry: ModelEntry): string {
    return `${entry.harness}:${entry.baseId}`
  }

  function isActiveEntry(entry: ModelEntry): boolean {
    if (!active.harness || entry.harness !== active.harness) return false
    if (active.entry) return entry.baseId === active.entry.baseId
    return entry.isDefault && !active.rawModelId
  }

  function syncHighlightToActive(list: readonly ModelEntry[]) {
    const idx = list.findIndex(isActiveEntry)
    highlightedIndex = idx >= 0 ? idx : 0
  }

  export function openPicker() {
    if (disabled || open) return
    const initialTab: PickerTab = active.harness ?? providers[0].id
    activeTab = initialTab
    query = ''
    keyboardNav = false
    inspectedKey = active.entry ? rowKey(active.entry) : `${initialTab}:`
    open = true
    for (const provider of providers) {
      if (assistant.available(provider.id) && !assistant.models[provider.id]) {
        void assistant.discover(provider.id)
      }
    }
    const list = filterModelEntries(modelPicker.entriesByHarness(), {
      tab: initialTab,
      query: '',
      favorites: modelPicker.favorites,
      availableHarnesses,
    }).entries
    syncHighlightToActive(list)
  }

  export function closePicker(restoreFocus = true) {
    if (!open) return
    open = false
    surface?.hidePopover()
    if (restoreFocus) anchor?.focus({ preventScroll: true })
  }

  export function toggle() {
    if (open) closePicker()
    else openPicker()
  }

  function selectTab(tab: PickerTab) {
    activeTab = tab
    highlightedIndex = 0
    if (tab !== 'favorites' && assistant.available(tab)) {
      void assistant.discover(tab)
    }
    const nextList = filterModelEntries(entriesByHarness, {
      tab,
      query,
      favorites: modelPicker.favorites,
      availableHarnesses,
    }).entries
    if (tab !== 'favorites') {
      const savedId = assistant.selectedModel(tab)
      const tabEntries = entriesByHarness[tab] ?? []
      const match = tabEntries.find(
        item =>
          item.rawModelId === savedId ||
          item.baseId === savedId ||
          Object.values(item.variants).some(v => v?.id === savedId),
      )
      const target = match ?? nextList[0]
      if (target) inspectedKey = rowKey(target)
      const visibleIdx = target ? nextList.findIndex(item => rowKey(item) === rowKey(target)) : -1
      highlightedIndex = visibleIdx >= 0 ? visibleIdx : 0
    } else if (nextList[0]) {
      inspectedKey = rowKey(nextList[0])
    }
    searchInput?.focus({ preventScroll: true })
  }

  function selectModel(entry: ModelEntry) {
    if (!assistant.available(entry.harness)) {
      closePicker(false)
      onsetup()
      return
    }
    modelPicker.selectEntry(entry)
    closePicker()
  }

  function selectThinking(level: ThinkingLevel) {
    if (!inspectedEntry) return
    if (!assistant.available(inspectedEntry.harness)) {
      closePicker(false)
      onsetup()
      return
    }
    modelPicker.applyThinkingLevel(inspectedEntry, level)
  }

  function toggleStar(event: MouseEvent, entry: ModelEntry) {
    event.stopPropagation()
    modelPicker.toggleFavorite(entry.harness, entry.baseId)
  }

  async function refreshModels() {
    if (refreshing || activeTab === 'favorites' || !assistant.available(activeTab)) return
    refreshing = true
    try {
      await assistant.discover(activeTab, true)
    } finally {
      refreshing = false
    }
  }

  function scrollHighlightedIntoView() {
    void tick().then(() => {
      const row = listContainer?.querySelector<HTMLElement>(`[data-index="${highlightedIndex}"]`)
      row?.scrollIntoView({ block: 'nearest' })
    })
  }

  function handlePopoverKeydown(event: KeyboardEvent) {
    if (!open) return
    const action = resolvePickerKeyAction(event, {
      highlightedIndex,
      visibleCount: visibleEntries.length,
      mac,
      inSearchOrList: event.target === searchInput || event.target === listContainer,
    })
    if (!action) return

    event.preventDefault()
    if (action.type === 'close') {
      event.stopPropagation()
      closePicker()
    } else if (action.type === 'selectIndex') {
      event.stopPropagation()
      const entry = visibleEntries[action.index]
      if (entry) selectModel(entry)
    } else if (action.type === 'moveHighlight') {
      keyboardNav = true
      highlightedIndex = action.nextIndex
      const target = visibleEntries[action.nextIndex]
      if (target) inspectedKey = rowKey(target)
      scrollHighlightedIntoView()
    } else if (action.type === 'selectHighlighted') {
      const entry = visibleEntries[highlightedIndex]
      if (entry) selectModel(entry)
    }
  }

  $effect(() => {
    if (visibleEntries.length === 0) {
      highlightedIndex = 0
    } else if (highlightedIndex >= visibleEntries.length) {
      highlightedIndex = visibleEntries.length - 1
    }
  })

  $effect(() => {
    if (!open || !surface || !anchor) return
    const panel = surface
    const trigger = anchor
    panel.showPopover()

    function position() {
      const rect = trigger.getBoundingClientRect()
      const edge = 8
      const gap = 6
      const vw = document.documentElement.clientWidth
      const vh = document.documentElement.clientHeight
      const bottom = vh - edge
      const right = vw - edge
      if (rect.bottom <= 0 || rect.top >= vh || rect.right <= 0 || rect.left >= vw) {
        closePicker(false)
        return
      }

      const below = bottom - rect.bottom - gap
      const above = rect.top - gap - edge
      const placeAbove = above >= 220 || above >= below
      const availHeight = Math.max(160, Math.min(360, placeAbove ? above : below))
      panel.style.maxHeight = availHeight + 'px'

      const { width, height } = panel.getBoundingClientRect()
      const preferredLeft = rect.right - width
      panel.style.left = Math.max(edge, Math.min(preferredLeft, right - width)) + 'px'
      const top = placeAbove ? rect.top - gap - height : rect.bottom + gap
      panel.style.top = Math.max(edge, Math.min(top, bottom - height)) + 'px'
    }

    function outside(event: Event) {
      const path = event.composedPath()
      if (path.includes(panel) || path.includes(trigger)) return
      closePicker(event.type === 'pointerdown')
    }

    position()
    void tick().then(() => {
      position()
      searchInput?.focus({ preventScroll: true })
    })

    const observer = new ResizeObserver(position)
    observer.observe(trigger)
    observer.observe(panel)
    window.addEventListener('resize', position)
    window.addEventListener('scroll', position, true)
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    document.addEventListener('keydown', handlePopoverKeydown, true)

    return () => {
      observer.disconnect()
      window.removeEventListener('resize', position)
      window.removeEventListener('scroll', position, true)
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
      document.removeEventListener('keydown', handlePopoverKeydown, true)
    }
  })

  function providerTooltip(id: HarnessId, label: string): string {
    if (!assistant.harnesses) return `${label} (Checking…)`
    if (assistant.available(id)) return `${label} (Ready)`
    return id === 'openrouter' ? `${label} (API key needed)` : `${label} (Not installed)`
  }
</script>

<button
  bind:this={anchor}
  type="button"
  class="picker-trigger"
  {disabled}
  title={triggerTitle}
  aria-label={triggerTitle}
  aria-haspopup="dialog"
  aria-expanded={open}
  aria-controls={open ? popoverId : undefined}
  onclick={() => toggle()}
>
  {#if active.provider}
    <span class="trigger-icon">
      <ProviderIcon provider={active.provider.id} size={14} />
    </span>
    <span class="trigger-model" dir="auto">{active.modelLabel}</span>
    {#if active.effortLabel}
      <span class="trigger-effort">{active.effortLabel}</span>
    {/if}
  {:else}
    <span class="trigger-model">AI Setup</span>
  {/if}
  <span class="trigger-chevron" aria-hidden="true">
    <ChevronDown size={13} strokeWidth={2} />
  </span>
</button>

{#if open}
  <div
    bind:this={surface}
    id={popoverId}
    popover="manual"
    role="dialog"
    aria-label="Choose AI model"
    tabindex="-1"
    class="model-picker-popover"
  >
    <div class="picker-columns">
      <!-- Column 1: Vertical Provider Rail -->
      <div class="provider-rail" role="tablist" aria-orientation="vertical" aria-label="AI providers">
        <button
          type="button"
          role="tab"
          class="rail-item"
          class:active={activeTab === 'favorites'}
          aria-selected={activeTab === 'favorites'}
          aria-label="Favorites"
          title="Favorites"
          onclick={() => selectTab('favorites')}
        >
          <span class="rail-icon"><ProviderIcon provider="favorites" size={18} active={activeTab === 'favorites'} /></span>
          <span class="rail-label">Fav</span>
        </button>

        <div class="rail-divider" aria-hidden="true"></div>

        {#each providers as item (item.id)}
          {@const ready = assistant.available(item.id)}
          {@const isSelectedTab = activeTab === item.id}
          <button
            type="button"
            role="tab"
            class="rail-item"
            class:active={isSelectedTab}
            class:unavailable={!ready}
            aria-selected={isSelectedTab}
            aria-label={providerTooltip(item.id, item.label)}
            title={providerTooltip(item.id, item.label)}
            onclick={() => selectTab(item.id)}
          >
            <span class="rail-icon"><ProviderIcon provider={item.id} size={20} colored={ready || isSelectedTab} /></span>
            <span class="rail-label">{railLabels[item.id]}</span>
          </button>
        {/each}
      </div>

      <!-- Column 2: Searchable Model List -->
      <!-- svelte-ignore a11y_no_static_element_interactions (Pointer movement only hides keyboard shortcut hints.) -->
      <div class="model-column" onpointermove={() => { keyboardNav = false }}>
        <div class="search-bar">
          <Search size={14} strokeWidth={1.9} class="search-icon" aria-hidden="true" />
          <input
            bind:this={searchInput}
            bind:value={query}
            type="text"
            role="combobox"
            autocomplete="off"
            spellcheck="false"
            placeholder="Search models…"
            aria-label="Search models"
            aria-autocomplete="list"
            aria-expanded={open}
            aria-controls={listId}
            aria-activedescendant={activeDescendantId}
            oninput={() => { highlightedIndex = 0; keyboardNav = true }}
          />
          {#if query}
            <button
              type="button"
              class="clear-search"
              aria-label="Clear search"
              title="Clear search"
              onclick={() => { query = ''; highlightedIndex = 0; searchInput?.focus({ preventScroll: true }) }}
            >
              <X size={13} />
            </button>
          {/if}
        </div>

        <div class="model-list" class:keyboard={keyboardNav} bind:this={listContainer} id={listId} role="listbox"
          aria-label="Models">
          {#if filtered.isCrossProviderFallback}
            <div class="list-hint">Matches across all providers</div>
          {/if}

          {#if activeTab !== 'favorites' && !assistant.available(activeTab) && !query.trim()}
            {@const tabProvider = providers.find(item => item.id === activeTab)}
            <div class="unavailable-card">
              <p>
                {activeTab === 'openrouter'
                  ? 'Add an OpenRouter API key in AI Setup to browse and run OpenRouter models.'
                  : `${tabProvider?.label ?? activeTab} CLI is not detected on this machine.`}
              </p>
              <button
                type="button"
                class="setup-inline"
                onclick={() => { closePicker(false); onsetup() }}
              >
                Open AI Setup
              </button>
            </div>
          {/if}

          {#if visibleEntries.length === 0}
            <div class="empty-state">
              {#if activeTab === 'favorites' && !query.trim()}
                <p>No favorite models yet.</p>
                <span>Star any model to pin it here.</span>
              {:else}
                <p>No matching models found.</p>
                {#if query.trim()}
                  <button type="button" class="reset-search" onclick={() => { query = ''; searchInput?.focus({ preventScroll: true }) }}>
                    Clear filter
                  </button>
                {/if}
              {/if}
            </div>
          {:else}
            {#each visibleEntries as entry, index (rowKey(entry))}
              {@const isCurrent = isActiveEntry(entry)}
              {@const isHighlighted = index === highlightedIndex}
              {@const starred = modelPicker.isFavorite(entry.harness, entry.baseId)}
              {@const ready = assistant.available(entry.harness)}
              {@const shortcut = shortcutLabel(index, mac)}
              {@const fit = dhivehiFit(entry)}
              <div
                class="model-row"
                class:highlighted={isHighlighted}
                class:current={isCurrent}
                class:unavailable={!ready}
                data-index={index}
              >
                <button
                  type="button"
                  id={`${listId}-opt-${index}`}
                  role="option"
                  class="model-select"
                  aria-selected={isCurrent}
                  onclick={() => selectModel(entry)}
                >
                  {#if showRowIcons}
                    <span class="row-icon">
                      <ProviderIcon provider={entry.harness} size={14} colored={ready} />
                    </span>
                  {/if}
                  <span class="row-label" dir="auto">{entry.label}</span>
                  {#if fit.great}
                    {@const tip = fit.rank === 'best' ? 'Best overall for Dhivehi, at Low thinking' : fit.rank === 'cheapest' ? 'Cheapest model great at Dhivehi' : 'Great at Dhivehi'}
                    <span class="dhivehi-tag" title={tip}>
                      <Languages size={12} strokeWidth={2} aria-hidden="true" />
                      {#if fit.rank}<span aria-hidden="true">{fit.rank === 'best' ? 'Best' : 'Cheapest'}</span>{/if}
                      <span class="sr-only">{tip}</span>
                    </span>
                  {/if}
                </button>

                <div class="row-trailing">
                  <button
                    type="button"
                    class="star-toggle"
                    class:starred
                    aria-label={starred ? `Remove ${entry.label} from favorites` : `Add ${entry.label} to favorites`}
                    aria-pressed={starred}
                    title={starred ? 'Remove from favorites' : 'Pin to favorites'}
                    onclick={event => toggleStar(event, entry)}
                  >
                    <Star size={13} strokeWidth={1.85} fill={starred ? 'currentColor' : 'none'} aria-hidden="true" />
                  </button>
                  {#if !ready}
                    <span class="status-pill">Setup</span>
                  {:else if shortcut}
                    <kbd class="shortcut-hint">{shortcut}</kbd>
                  {/if}
                  <span class="check-slot">
                    {#if isCurrent}
                      <span class="active-check" aria-label="Selected">
                        <Check size={14} strokeWidth={2.4} aria-hidden="true" />
                      </span>
                    {/if}
                  </span>
                </div>
              </div>
            {/each}
          {/if}
        </div>
      </div>

      <!-- Column 3: Thinking Level Options -->
      <aside class="thinking-column" aria-label="Thinking Level">
        <div class="thinking-header">
          <span class="thinking-title">Thinking</span>
          {#if inspectedEntry}
            <span class="thinking-model" dir="auto" title={inspectedEntry.label}>{inspectedEntry.shortLabel}</span>
          {/if}
        </div>

        <div class="thinking-list" role="radiogroup" aria-label="Thinking Level">
          {#if inspectedEntry}
            {#each inspectedEntry.levels.length > 1 ? inspectedEntry.levels : [] as level (level)}
              {@const selectedLevel = inspectedLevel === level}
              <button
                type="button"
                role="radio"
                class="thinking-option"
                class:selected={selectedLevel}
                aria-checked={selectedLevel}
                onclick={() => selectThinking(level)}
              >
                <span>{THINKING_LABELS[level]}</span>
                {#if selectedLevel}
                  <Check size={14} strokeWidth={2.4} class="thinking-check" aria-hidden="true" />
                {/if}
              </button>
            {/each}
            {#if inspectedEntry.isDefault}
              <p class="thinking-note">Uses harness default</p>
            {:else if inspectedEntry.levels.length < 2}
              <p class="thinking-note">Not adjustable for this model</p>
            {/if}
          {/if}
        </div>
      </aside>
    </div>

    <!-- Compact Footer Bar -->
    <footer class="picker-footer">
      <div class="footer-status">
        {#if activeTab === 'favorites'}
          <span class="footer-label">Favorites · {modelPicker.favorites.size} pinned</span>
        {:else}
          {@const tabProvider = providers.find(item => item.id === activeTab)}
          {@const ready = assistant.available(activeTab)}
          <span class="footer-brand" class:ready><ProviderIcon provider={activeTab} size={13} colored={ready} /></span>
          <span class="footer-label">
            {tabProvider?.label ?? activeTab} · {ready ? 'Ready' : activeTab === 'openrouter' ? 'API key needed' : 'Not installed'}
          </span>
          {#if ready}
            <button
              type="button"
              class="footer-icon-btn"
              title="Refresh models"
              aria-label="Refresh models"
              disabled={refreshing}
              onclick={() => void refreshModels()}
            >
              <RefreshCw size={13} strokeWidth={1.9} class={refreshing ? 'spinning' : undefined} aria-hidden="true" />
            </button>
          {/if}
        {/if}
      </div>

      <button
        type="button"
        class="footer-setup-btn"
        title="Open AI Setup"
        onclick={() => { closePicker(false); onsetup() }}
      >
        <SlidersHorizontal size={13} strokeWidth={1.9} aria-hidden="true" />
        <span>AI Setup</span>
      </button>
    </footer>
  </div>
{/if}

<style>
  /* Trigger: 28px surface pill in the composer row. */
  .picker-trigger {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-block-size: 28px;
    block-size: 28px;
    max-inline-size: min(19rem, 52vw);
    padding: 0 8px 0 9px;
    border: 1px solid transparent;
    border-radius: 999px;
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
    line-height: 1.25;
  }
  .picker-trigger:hover:not(:disabled) {
    background: color-mix(in srgb, var(--ink) 7%, var(--surface));
  }
  .picker-trigger[aria-expanded="true"] {
    background: var(--selection);
    color: var(--ink);
  }
  .picker-trigger:disabled { color: var(--quiet); }
  .trigger-icon, .trigger-chevron {
    display: inline-flex;
    align-items: center;
    flex: none;
  }
  .trigger-chevron {
    color: var(--quiet);
    transition: transform 160ms var(--ease);
  }
  .picker-trigger[aria-expanded="true"] .trigger-chevron { transform: rotate(180deg); color: var(--accent); }
  .trigger-model {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .trigger-effort {
    flex: none;
    padding: 1px 6px;
    border-radius: var(--r-chip);
    background: color-mix(in srgb, var(--ink) 6%, transparent);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
    line-height: 1.35;
  }

  /* Popover: opaque elevated card that clearly lifts off the dock. */
  .model-picker-popover {
    position: fixed;
    inset: auto;
    margin: 0;
    padding: 0;
    inline-size: min(584px, calc(100vw - 16px));
    max-block-size: 360px;
    min-block-size: 0;
    display: grid;
    grid-template-rows: minmax(0, 1fr) auto;
    overflow: hidden;
    color: var(--ink);
    background: var(--elevated);
    border: 0;
    border-radius: var(--r-card);
    box-shadow: var(--sheen), var(--raise-popover);
  }

  .picker-columns {
    display: grid;
    grid-template-columns: 56px minmax(0, 1fr) 176px;
    min-block-size: 0;
    overflow: hidden;
  }

  /* Column 1: Provider Rail */
  .provider-rail {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 2px;
    padding: 8px 0;
    border-inline-end: 1px solid var(--line);
    overflow-y: auto;
    scrollbar-width: none;
  }
  .rail-divider {
    inline-size: 24px;
    block-size: 1px;
    margin-block: 3px;
    background: var(--line);
    flex: none;
  }
  .rail-item {
    position: relative;
    flex: none;
    display: grid;
    grid-template-rows: 20px auto;
    justify-items: center;
    align-content: center;
    gap: 2px;
    inline-size: 44px;
    block-size: 38px;
    min-block-size: 0;
    padding: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--muted);
  }
  .rail-icon { display: inline-grid; place-items: center; inline-size: 20px; block-size: 20px; }
  .rail-label {
    font-size: 10px;
    font-weight: 500;
    line-height: 12px;
    letter-spacing: .01em;
    color: var(--quiet);
  }
  .rail-item:hover:not(.active) { background: var(--hover); color: var(--ink); }
  .rail-item:hover .rail-label { color: var(--muted); }
  .rail-item.active { background: var(--selection); color: var(--accent); }
  .rail-item.active .rail-label { color: var(--accent); font-weight: 600; }
  .rail-item.active::before {
    content: '';
    position: absolute;
    inset-inline-start: -6px;
    inset-block: 10px;
    inline-size: 3px;
    border-radius: 0 3px 3px 0;
    background: var(--accent-solid);
  }
  .rail-item.unavailable .rail-icon { opacity: .4; }
  .rail-item.unavailable.active .rail-icon { opacity: .7; }

  /* Column 2: Search + Model List */
  .model-column {
    display: grid;
    grid-template-rows: auto minmax(0, 1fr);
    min-inline-size: 0;
    min-block-size: 0;
  }
  .search-bar {
    position: relative;
    display: flex;
    align-items: center;
    padding: 8px 8px 4px;
  }
  .search-bar :global(.search-icon) {
    position: absolute;
    inset-inline-start: 18px;
    color: var(--quiet);
    pointer-events: none;
  }
  .search-bar input {
    flex: 1;
    min-inline-size: 0;
    block-size: 32px;
    min-block-size: 32px;
    padding: 0 30px 0 32px;
    border: 1px solid transparent;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-13);
  }
  .search-bar input:focus-visible {
    border-color: var(--accent-solid);
    box-shadow: var(--ring);
  }
  .clear-search {
    position: absolute;
    inset-inline-end: 13px;
    inline-size: 22px;
    block-size: 22px;
    min-block-size: 22px;
    padding: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
  }
  .clear-search:hover { background: var(--hover); color: var(--ink); }

  .model-list {
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 4px 8px 8px;
    display: flex;
    flex-direction: column;
    gap: 1px;
    scrollbar-width: thin;
    scrollbar-color: var(--field-line) transparent;
  }
  .list-hint {
    padding: 4px 8px;
    color: var(--quiet);
    font-size: var(--fs-11);
    font-weight: 500;
  }

  .model-row {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
    block-size: 32px;
    padding-inline-end: 6px;
    border-radius: var(--r-control);
    transition: background-color 80ms ease-out;
  }
  .model-row:hover, .model-list.keyboard .model-row.highlighted { background: var(--hover); }
  .model-row.unavailable .model-select { color: var(--muted); }

  .model-select {
    flex: 1;
    min-inline-size: 0;
    block-size: 32px;
    min-block-size: 32px;
    justify-content: flex-start;
    gap: 8px;
    padding: 0 6px 0 10px;
    border-radius: var(--r-control);
    background: transparent;
    font-size: var(--fs-13);
    font-weight: 400;
    text-align: start;
  }
  .model-select:hover:not(:disabled) { background: transparent; }
  .model-select:focus-visible { outline-offset: -2px; }
  .row-icon {
    display: inline-flex;
    align-items: center;
    flex: none;
  }
  .dhivehi-tag {
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: 3px;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
  }
  .row-label {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .row-trailing {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex: none;
  }
  .star-toggle {
    inline-size: 24px;
    block-size: 24px;
    min-block-size: 24px;
    padding: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--quiet);
    opacity: 0;
    transition: opacity 90ms ease-out, color 90ms ease-out, background-color 90ms ease-out;
  }
  .model-row:hover .star-toggle,
  .model-list.keyboard .model-row.highlighted .star-toggle,
  .star-toggle:focus-visible,
  .star-toggle.starred {
    opacity: 1;
  }
  .star-toggle:hover { background: var(--hover); color: var(--ink); }
  .star-toggle.starred { color: var(--warning); }
  .star-toggle[aria-pressed="true"] { background: transparent; }

  .shortcut-hint {
    min-inline-size: 22px;
    font-family: var(--ui-font);
    font-size: var(--fs-11);
    font-weight: 500;
    color: var(--quiet);
    text-align: end;
    font-variant-numeric: tabular-nums;
    opacity: 0;
    transition: opacity 90ms ease-out;
  }
  .model-row:hover .shortcut-hint,
  .model-list.keyboard .model-row.highlighted .shortcut-hint { opacity: 1; }
  .check-slot {
    display: inline-grid;
    place-items: center;
    inline-size: 16px;
    flex: none;
  }
  .active-check {
    display: inline-flex;
    color: var(--accent);
  }
  .status-pill {
    display: inline-flex;
    align-items: center;
    block-size: 18px;
    padding-inline: 6px;
    border-radius: 5px;
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
  }

  .unavailable-card {
    margin: 4px 0 6px;
    padding: 10px 12px;
    border-radius: var(--r-control);
    background: var(--surface);
    display: grid;
    gap: 8px;
    font-size: var(--fs-12);
    line-height: 1.45;
    color: var(--muted);
  }
  .setup-inline {
    justify-self: start;
    min-block-size: 28px;
    padding: 0 10px;
    border-radius: 7px;
    background: var(--elevated);
    box-shadow: var(--raise-1);
    color: var(--ink);
    font-size: var(--fs-12);
  }
  .empty-state {
    padding: 20px 12px;
    text-align: center;
    display: grid;
    gap: 6px;
    place-items: center;
    color: var(--muted);
    font-size: var(--fs-13);
  }
  .empty-state span { color: var(--quiet); font-size: var(--fs-12); }
  .reset-search {
    min-block-size: 28px;
    padding: 0 10px;
    border-radius: 7px;
    font-size: var(--fs-12);
  }

  /* Column 3: Thinking Level */
  .thinking-column {
    display: grid;
    grid-template-rows: auto minmax(0, 1fr);
    align-content: start;
    min-inline-size: 0;
    min-block-size: 0;
    padding-block-start: 8px;
    border-inline-start: 1px solid var(--line);
  }
  .thinking-header {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
    block-size: 32px;
    padding: 0 14px 0 16px;
    line-height: 32px;
    min-inline-size: 0;
  }
  .thinking-title {
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 600;
    white-space: nowrap;
  }
  .thinking-model {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--quiet);
    font-size: var(--fs-12);
  }
  .thinking-list {
    padding: 4px 8px 8px;
    display: flex;
    flex-direction: column;
    gap: 1px;
    overflow-y: auto;
  }
  .thinking-option {
    flex: none;
    inline-size: 100%;
    block-size: 32px;
    min-block-size: 32px;
    justify-content: space-between;
    padding: 0 6px 0 8px;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 400;
  }
  .thinking-option:hover { background: var(--hover); color: var(--ink); }
  .thinking-option:focus-visible { outline-offset: -2px; }
  .thinking-option :global(.thinking-check) { color: var(--accent); flex: none; }
  .thinking-note {
    padding: 6px 8px 2px;
    color: var(--quiet);
    font-size: var(--fs-11);
    line-height: 1.35;
  }

  /* Footer */
  .picker-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    block-size: 36px;
    padding: 0 6px 0 12px;
    border-block-start: 1px solid var(--line);
    background: var(--surface);
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .footer-status {
    display: flex;
    align-items: center;
    gap: 7px;
    min-inline-size: 0;
  }
  .footer-brand { display: inline-grid; place-items: center; flex: none; opacity: .5; }
  .footer-brand.ready { opacity: 1; }
  .footer-label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .footer-icon-btn {
    inline-size: 24px;
    block-size: 24px;
    min-block-size: 24px;
    padding: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--quiet);
  }
  .footer-icon-btn:hover:not(:disabled) { background: var(--hover); color: var(--ink); }
  .footer-setup-btn {
    min-block-size: 28px;
    block-size: 28px;
    padding: 0 10px;
    gap: 6px;
    border-radius: 7px;
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .footer-setup-btn:hover { background: var(--hover); color: var(--ink); }
  :global(.spinning) {
    animation: model-picker-spin 0.8s linear infinite;
  }
  @keyframes model-picker-spin {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    .trigger-chevron { transition: none; }
  }

  @media (max-width: 500px) {
    .picker-columns {
      grid-template-columns: 52px minmax(0, 1fr);
      grid-template-rows: minmax(0, 1fr) auto;
    }
    .thinking-column {
      grid-column: 2;
      padding-block-start: 0;
      border-inline-start: 0;
      border-block-start: 1px solid var(--line);
    }
    .thinking-header { padding: 0 10px; }
    .thinking-list {
      flex-direction: row;
      flex-wrap: wrap;
      gap: 4px;
      padding: 4px 8px 8px;
    }
    .thinking-option {
      inline-size: auto;
      block-size: 28px;
      min-block-size: 28px;
      gap: 5px;
      padding: 0 10px;
      background: var(--surface);
      font-size: var(--fs-12);
    }
  }
</style>
