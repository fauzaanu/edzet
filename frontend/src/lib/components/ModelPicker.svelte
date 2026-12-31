<script lang="ts">
  import { dhivehiFeature } from '../dhivehi/feature.svelte'
  import { overlayBounds } from '../ui/overlayBounds'
  import { winTitleBarHeight } from '../core/winChrome'
  import { Button, Input, SegmentedControl } from '../ui'
  import { Check, ChevronDown, Coins, Gauge, Languages, Pin, RefreshCw, Search, SlidersHorizontal, Star, X } from '@lucide/svelte'
  import { tick, untrack } from 'svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import {
    dhivehiFit,
    favoriteKey,
    isMacPlatform,
    PICKER_CONCEPT_FILTERS,
    pickerSections,
    resolvePickerKeyAction,
    shortcutLabel,
    THINKING_LABELS,
    type ModelEntry,
    type PickerFilter,
    type PickerRow,
    type PickerSection,
    type ThinkingLevel,
    type WriterPick,
  } from '../ai/modelPicker'
  import { isLocalProvider, providerById, providers, type HarnessId } from '../ai/providers'
  import { refreshUsage } from '../ai/refresh'
  import { quotaSummary, quotaTone } from '../ai/quota'
  import { assistant } from '../stores/assistant.svelte'
  import { modelPicker } from '../stores/modelPicker.svelte'
  import ProviderIcon from './ProviderIcon.svelte'

  let {
    disabled = false,
    running,
    variant = 'chat',
    onsetup,
    onpick,
  }: {
    disabled?: boolean
    running?: { harness: string; model: string; effort: string }
    /** `chat` sizes its sheet to the chat sidebar; `slip` is the compact trigger in the action slip with a ~310px panel. */
    variant?: 'chat' | 'slip'
    onsetup: () => void
    /** Called after the writer picks a model or a Thinking Level. */
    onpick?: () => void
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
  let query = $state('')
  let filter = $state<PickerFilter>('all')
  let highlightedIndex = $state(0)
  let expanded = $state<Set<HarnessId>>(new Set())
  let refreshing = $state(false)
  /** Shortcut hints follow keyboard navigation and hide again on pointer movement. */
  let keyboardNav = $state(false)

  const levelHints: Record<ThinkingLevel, string> = {
    low: 'Quickest. Right for everyday writing',
    medium: 'A little slower, more careful',
    high: 'Slower. For hard passages',
    extra: 'Much slower. For the hardest passages',
    max: 'Slowest and most careful',
  }
  const pickIcons = { best: Star, cheapest: Coins, quota: Gauge }

  const active = $derived(modelPicker.activeSelection(running))
  const activeFit = $derived(dhivehiFeature.enabled && active.entry ? dhivehiFit(active.entry) : undefined)
  const activeQuota = $derived(active.harness ? modelPicker.quotaFor(active.harness) : undefined)
  const entriesByHarness = $derived(modelPicker.entriesByHarness())
  const availableHarnesses = $derived(
    new Set<HarnessId>(providers.filter(item => assistant.available(item.id)).map(item => item.id)),
  )
  const sections = $derived(open ? pickerSections(entriesByHarness, {
    query,
    filter,
    favorites: modelPicker.favorites,
    availableHarnesses,
    picks: modelPicker.picks(),
    expanded,
    activeKey: active.harness && active.entry ? favoriteKey(active.harness, active.entry.baseId) : undefined,
  }) : [])
  const rows = $derived(sections.flatMap(section => section.rows))
  const rowIndex = $derived(new Map(rows.map((row, index) => [row.key, index])))

  /** Thinking Level follows the row under the keyboard, otherwise the model in use. */
  const thinkingEntry = $derived.by(() => {
    const row = keyboardNav ? rows[highlightedIndex] : undefined
    const entry = (row?.kind === 'model' ? row.entry : row?.kind === 'pick' ? row.pick.entry : undefined) ?? active.entry
    return entry && !entry.isDefault && entry.levels.length > 1 ? entry : undefined
  })
  const thinkingLevel = $derived(thinkingEntry ? modelPicker.effectiveThinkingLevel(thinkingEntry) : 'low')

  /** Short chip names; the tooltip and accessible name carry the provider's full label. */
  const cliChips: Record<string, string> = { claude: 'Claude', codex: 'Codex', antigravity: 'Antigravity', grok: 'Grok' }
  const cliOrder = ['claude', 'codex', 'antigravity', 'grok']
  /** The CLIs first, then every other provider in list order. */
  const chipOrder = $derived([
    ...cliOrder.filter(id => providers.some(item => item.id === id)),
    ...providers.map(item => item.id).filter(id => !cliOrder.includes(id)),
  ])
  const chipLabel = (id: HarnessId) => cliChips[id] ?? providerLabel(id)

  function setFilter(next: PickerFilter) {
    filter = filter === next && next !== 'all' ? 'all' : next
    highlightedIndex = 0
    keyboardNav = false
    searchInput?.focus({ preventScroll: true })
  }

  const shortcut = mac ? '⌘/' : 'Ctrl+/'
  const triggerTitle = $derived.by(() => {
    const keys = variant === 'chat' ? ` (${shortcut})` : ''
    if (!active.provider) return `AI Setup: choose what writes for you${keys}`
    const effort = active.effortLabel ? `, ${active.effortLabel} thinking` : ''
    const fit = activeFit?.great ? '. Supports Dhivehi' : ''
    const quota = activeQuota ? `, ${activeQuota.left}% left` : ''
    return `${active.provider.label} · ${active.modelLabel}${effort}${quota}${fit}. Change model${keys}`
  })

  const activeDescendantId = $derived(rows[highlightedIndex] ? `${listId}-opt-${highlightedIndex}` : undefined)

  function providerLabel(id: HarnessId): string {
    return providers.find(item => item.id === id)?.label ?? id
  }

  function providerState(id: HarnessId): string {
    if (!assistant.harnesses) return 'Checking…'
    if (assistant.available(id)) return 'Ready'
    if (isLocalProvider(id)) return 'Not installed'
    return providerById(id)?.status || 'Set up'
  }

  function isActiveEntry(entry: ModelEntry | undefined): boolean {
    if (!entry || !active.harness || entry.harness !== active.harness) return false
    if (active.entry) return entry.baseId === active.entry.baseId
    return entry.isDefault && !active.rawModelId
  }

  function rowEntry(row: PickerRow): ModelEntry | undefined {
    return row.kind === 'model' ? row.entry : row.kind === 'pick' ? row.pick.entry : undefined
  }

  function pickNote(pick: WriterPick): string {
    if (!pick.entry) return 'Needs ' + pick.needs.map(providerLabel).join(' or ')
    const provider = providerLabel(pick.entry.harness)
    return `${provider} · ${pick.entry.label}` + (pick.level ? ` · ${THINKING_LABELS[pick.level]}` : '')
  }

  function fitTip(entry: ModelEntry): string {
    if (!dhivehiFeature.enabled) return ''
    const fit = dhivehiFit(entry)
    if (!fit.great) return ''
    const language = 'Supports Dhivehi'
    if (fit.rank === 'best') {
      const effort = entry.levels.includes('low') ? ' at Low thinking' : ''
      return `Recommended overall model${effort}. ${language}`
    }
    return fit.rank === 'cheapest' ? `Economical everyday model. ${language}` : language
  }

  export function openPicker() {
    if (disabled || open) return
    query = ''
    filter = 'all'
    keyboardNav = false
    expanded = new Set()
    open = true
    for (const provider of providers) {
      if (assistant.available(provider.id) && !assistant.models[provider.id]) void assistant.discover(provider.id)
    }
    void modelPicker.loadUsage()
    // The sheet opens on the picks; the keyboard starts from the model in use.
    highlightedIndex = Math.max(0, rows.findIndex(row => isActiveEntry(rowEntry(row))))
  }

  function showPopoverSafe(el: HTMLElement) {
    try {
      if (!el.matches(':popover-open')) el.showPopover()
    } catch { /* ignore */ }
  }

  function hidePopoverSafe(el: HTMLElement | undefined) {
    if (!el) return
    try {
      if (el.matches(':popover-open')) el.hidePopover()
    } catch { /* ignore */ }
  }

  export function closePicker(restoreFocus = true) {
    if (!open) return
    open = false
    hidePopoverSafe(surface)
    if (restoreFocus) anchor?.focus({ preventScroll: true })
  }

  export function toggle() {
    if (open) closePicker()
    else openPicker()
  }

  function openSetup() {
    closePicker(false)
    onsetup()
  }

  function selectModel(entry: ModelEntry, level?: ThinkingLevel) {
    if (!assistant.available(entry.harness)) return openSetup()
    modelPicker.selectEntry(entry, level)
    onpick?.()
    closePicker()
  }

  function activate(row: PickerRow | undefined) {
    if (!row) return
    if (row.kind === 'more') {
      expanded = new Set([...expanded, row.harness])
    } else if (row.kind === 'model') {
      selectModel(row.entry)
    } else if (row.pick.entry) {
      selectModel(row.pick.entry, row.pick.level)
    } else {
      openSetup()
    }
  }

  function selectThinking(level: ThinkingLevel) {
    if (!thinkingEntry) return
    if (!assistant.available(thinkingEntry.harness)) return openSetup()
    modelPicker.applyThinkingLevel(thinkingEntry, level)
    onpick?.()
  }

  function togglePin(event: MouseEvent, entry: ModelEntry) {
    event.stopPropagation()
    modelPicker.toggleFavorite(entry.harness, entry.baseId)
  }

  async function refresh() {
    if (refreshing) return
    refreshing = true
    try {
      await assistant.detect(true)
      await Promise.all([
        refreshUsage().catch(() => undefined).then(() => modelPicker.loadUsage(true)),
        ...providers.filter(item => assistant.available(item.id)).map(item => assistant.discover(item.id, true)),
      ])
    } finally {
      refreshing = false
    }
  }

  function clearSearch() {
    query = ''
    filter = 'all'
    highlightedIndex = 0
    searchInput?.focus({ preventScroll: true })
  }

  function scrollHighlightedIntoView() {
    void tick().then(() => {
      listContainer?.querySelector<HTMLElement>(`[data-index="${highlightedIndex}"]`)?.scrollIntoView({ block: 'nearest' })
    })
  }

  function handlePopoverKeydown(event: KeyboardEvent) {
    if (!open) return
    const action = resolvePickerKeyAction(event, {
      highlightedIndex,
      visibleCount: rows.length,
      mac,
      inSearchOrList: event.target === searchInput || event.target === listContainer,
    })
    if (!action) return

    // The picker owns its keys while open, so the chat and the action slip never act on them too.
    event.preventDefault()
    event.stopPropagation()
    if (action.type === 'close') {
      closePicker()
    } else if (action.type === 'selectIndex') {
      activate(rows[action.index])
    } else if (action.type === 'moveHighlight') {
      keyboardNav = true
      highlightedIndex = action.nextIndex
      scrollHighlightedIntoView()
    } else if (action.type === 'selectHighlighted') {
      activate(rows[highlightedIndex])
    }
  }

  $effect(() => {
    if (rows.length === 0) highlightedIndex = 0
    else if (highlightedIndex >= rows.length) highlightedIndex = rows.length - 1
  })

  $effect(() => {
    if (!open || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    if (!open || !surface || !anchor) return
    const panel = surface
    const trigger = anchor

    function setStyle(prop: 'top' | 'bottom' | 'left' | 'width' | 'maxHeight', value: string) {
      if (panel.style[prop] !== value) panel.style[prop] = value
    }

    function position() {
      // Read anchor and viewport geometry first so placement never depends on stale scrollHeight.
      const rect = trigger.getBoundingClientRect()
      const edge = 8
      const gap = 6
      const vw = document.documentElement.clientWidth
      const vh = document.documentElement.clientHeight
      const right = vw - edge
      if (rect.bottom <= winTitleBarHeight || rect.top >= vh || rect.right <= 0 || rect.left >= vw) {
        closePicker(false)
        return
      }

      // In chat the sheet takes the sidebar's own width and stays inside it; it never spills over the workspace.
      const host = variant === 'chat' ? trigger.closest<HTMLElement>('.chat-sidebar, .bottom-chat')?.getBoundingClientRect() : undefined
      const { below, above, aboveBottom, belowTop } = overlayBounds(rect, vh, edge, gap, winTitleBarHeight)
      const placeAbove = above >= 300 || above >= below
      const maxH = Math.max(0, Math.min(480, placeAbove ? above : below))

      // Apply width and maxHeight before reading the final panel width for horizontal clamping.
      const maxWidth = host && host.width > 0 ? Math.max(0, Math.min(host.width - 16, vw - 2 * edge)) : 0
      setStyle('maxHeight', maxH + 'px')
      setStyle('width', maxWidth > 0 ? maxWidth + 'px' : '')

      const width = maxWidth > 0 ? maxWidth : panel.getBoundingClientRect().width
      const minLeft = host ? Math.max(edge, host.left + 8) : edge
      const maxLeft = Math.max(minLeft, (host ? Math.min(right, host.right - 8) : right) - width)
      const left = Math.max(minLeft, Math.min(rect.right - width, maxLeft))
      setStyle('left', left + 'px')

      // Keep the sheet against the trigger when the available space changes.
      if (placeAbove) {
        setStyle('bottom', aboveBottom + 'px')
        setStyle('top', 'auto')
      } else {
        setStyle('top', belowTop + 'px')
        setStyle('bottom', 'auto')
      }
    }

    function onScroll(event: Event) {
      if (event.target instanceof Node && panel.contains(event.target)) return
      position()
    }

    function outside(event: Event) {
      const path = event.composedPath()
      if (path.includes(panel) || path.includes(trigger)) return
      closePicker(false)
    }

    window.addEventListener('resize', position)
    window.addEventListener('scroll', onScroll, true)
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    document.addEventListener('keydown', handlePopoverKeydown, true)

    showPopoverSafe(panel)
    try {
      position()
    } catch { /* keep dismissible */ }
    void tick().then(() => {
      if (!open || surface !== panel) return
      try { position() } catch { /* ignore */ }
      searchInput?.focus({ preventScroll: true })
    })

    const hostEl = variant === 'chat' ? trigger.closest<HTMLElement>('.chat-sidebar, .bottom-chat') : null
    const observer = new ResizeObserver(position)
    observer.observe(trigger)
    observer.observe(panel)
    if (hostEl) observer.observe(hostEl)

    return () => {
      observer.disconnect()
      window.removeEventListener('resize', position)
      window.removeEventListener('scroll', onScroll, true)
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
      document.removeEventListener('keydown', handlePopoverKeydown, true)
      hidePopoverSafe(panel)
    }
  })
</script>

{#snippet quotaLeft(harness: HarnessId, withPeriod: boolean)}
  {@const quota = modelPicker.quotaFor(harness)}
  {#if quota}
    <span class="quota" data-tone={quotaTone(quota.left)}
      title={`${providerLabel(harness)} quota: ${quotaSummary(quota.usage, Date.now())}`}>
      {quota.left}% left{withPeriod ? ` · ${quota.window.period}` : ''}
    </span>
  {/if}
{/snippet}

{#snippet trailing(index: number, current: boolean, ready: boolean)}
  {@const keys = shortcutLabel(index, mac)}
  {#if !ready}
    <span class="status-pill">Set up</span>
  {:else if keys}
    <kbd class="shortcut-hint">{keys}</kbd>
  {/if}
  <span class="check-slot">
    {#if current}
      <span class="active-check" aria-label="In use"><Check size={14} strokeWidth={2.4} aria-hidden="true" /></span>
    {/if}
  </span>
{/snippet}

{#snippet sectionHead(section: PickerSection)}
  {#if section.id === 'picks'}
    <span class="head-name">For your writing</span>
  {:else if section.id === 'pinned'}
    <span class="head-name">Pinned</span>
  {:else}
    {@const ready = assistant.available(section.id)}
    <span class="head-brand" class:dim={!ready}><ProviderIcon provider={section.id} size={14} colored={ready} /></span>
    <span class="head-name">{providerLabel(section.id)}</span>
    {#if ready}
      {@render quotaLeft(section.id, true)}
    {:else}
      <span class="head-state">{providerState(section.id)}</span>
      {#if assistant.harnesses}
        <Button class="head-setup" aria-label={`Set up ${providerLabel(section.id)}`} onclick={openSetup}>Set up</Button>
      {/if}
    {/if}
  {/if}
{/snippet}

<Button variant="plain" class={['picker-trigger', { slip: variant === 'slip' }]}
  bind:ref={anchor}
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
    {#if activeFit?.great}
      <span class="trigger-fit"><Languages size={12} strokeWidth={2} aria-hidden="true" /></span>
    {/if}
    {#if active.effortLabel}
      <span class="trigger-effort">{active.effortLabel}</span>
    {/if}
    {#if activeQuota && quotaTone(activeQuota.left) !== 'ok'}
      <span class="quota" data-tone={quotaTone(activeQuota.left)}>{activeQuota.left}% left</span>
    {/if}
  {:else}
    <span class="trigger-model">AI Setup</span>
  {/if}
  <span class="trigger-chevron" aria-hidden="true">
    <ChevronDown size={13} strokeWidth={2} />
  </span>
</Button>

{#if open}
  <div
    bind:this={surface}
    id={popoverId}
    popover="manual"
    role="dialog"
    aria-label="Choose what writes for you"
    tabindex="-1"
    class="model-picker-popover"
    class:slip={variant === 'slip'}
  >
    <div class="picker-shell">
      <div class="search-bar">
      <Search size={14} strokeWidth={1.9} class="search-icon" aria-hidden="true" />
      <Input
        bind:ref={searchInput}
        bind:value={query}
        type="text"
        dir="auto"
        role="combobox"
        autocomplete="off"
        spellcheck="false"
        placeholder="Search models and providers…"
        aria-label="Search models and providers"
        aria-autocomplete="list"
        aria-expanded={open}
        aria-controls={listId}
        aria-activedescendant={activeDescendantId}
        oninput={() => { highlightedIndex = 0; keyboardNav = true }}
      />
      {#if query}
        <Button variant="plain" class="clear-search" aria-label="Clear search" title="Clear search" onclick={clearSearch}>
          <X size={13} />
        </Button>
      {/if}
    </div>

    <!-- Filter chips: a concept first, then one provider at a time. -->
    <div class="filters" role="toolbar" aria-label="Filter models">
      {#each PICKER_CONCEPT_FILTERS as item (item.id)}
        <Button variant="plain" class="filter-chip" aria-pressed={filter === item.id} title={item.title}
          onclick={() => setFilter(item.id)}>{item.label}</Button>
      {/each}
      <div class="providers">
        {#each chipOrder as harness (harness)}
          {@const ready = assistant.available(harness)}
          <Button variant="plain" class="filter-chip provider" data-dim={!ready || undefined} aria-pressed={filter === harness}
            aria-label={`${providerLabel(harness)} models`} title={`${providerLabel(harness)} models${ready ? '' : ' · ' + providerState(harness)}`}
            onclick={() => setFilter(harness)}>
            <ProviderIcon provider={harness} size={13} colored={ready} /><span class="chip-name">{chipLabel(harness)}</span>
          </Button>
        {/each}
      </div>
    </div>

    <!-- svelte-ignore a11y_no_static_element_interactions (Pointer movement only hides keyboard shortcut hints.) -->
    <div class="model-list" class:keyboard={keyboardNav} bind:this={listContainer} id={listId} role="listbox"
      tabindex="-1" aria-label="Picks and models" onpointermove={() => { if (keyboardNav) keyboardNav = false }}>
      {#each sections as section (section.id)}
        <div class="section" role="group" aria-labelledby={`${listId}-head-${section.id}`}>
          <div class="section-head" id={`${listId}-head-${section.id}`}>{@render sectionHead(section)}</div>
          {#each section.rows as row (row.key)}
            {@const index = rowIndex.get(row.key) ?? 0}
            {@const entry = rowEntry(row)}
            {@const current = isActiveEntry(entry)}
            {@const ready = entry ? assistant.available(entry.harness) : false}
            <div class="model-row" class:pick={row.kind === 'pick'} class:highlighted={index === highlightedIndex}
              class:unavailable={row.kind !== 'more' && !ready} data-index={index}>
              {#if row.kind === 'pick'}
                {@const Icon = pickIcons[row.pick.id]}
                <Button variant="plain" class="model-select" id={`${listId}-opt-${index}`} role="option"
                  aria-selected={current} onclick={() => activate(row)}>
                  <span class="pick-icon"><Icon size={15} strokeWidth={1.9} aria-hidden="true" /></span>
                  <span class="pick-text">
                    <span class="pick-title">{row.pick.title}</span>
                    <span class="pick-note" dir="auto" title={pickNote(row.pick)}>{pickNote(row.pick)}</span>
                  </span>
                  {#if row.pick.entry}
                    <span class="row-icon"><ProviderIcon provider={row.pick.entry.harness} size={14} /></span>
                    {@render quotaLeft(row.pick.entry.harness, false)}
                  {/if}
                </Button>
                <div class="row-trailing">{@render trailing(index, current, ready)}</div>
              {:else if row.kind === 'model'}
                {@const pinned = modelPicker.isFavorite(row.entry.harness, row.entry.baseId)}
                {@const tip = fitTip(row.entry)}
                <Button variant="plain" class="model-select" id={`${listId}-opt-${index}`} role="option"
                  aria-selected={current} onclick={() => activate(row)}>
                  {#if section.id === 'pinned' || !ready}
                    <span class="row-icon"><ProviderIcon provider={row.entry.harness} size={14} colored={ready} /></span>
                  {/if}
                  <span class="row-label" dir="auto">{row.entry.label}</span>
                  {#if tip}
                    {@const rank = dhivehiFit(row.entry).rank}
                    <span class="dhivehi-tag" title={tip}>
                      <Languages size={12} strokeWidth={2} aria-hidden="true" />
                      {#if rank}<span aria-hidden="true">{rank === 'best' ? 'Best' : 'Cheapest'}</span>{/if}
                      <span class="sr-only">{tip}</span>
                    </span>
                  {/if}
                </Button>
                <div class="row-trailing">
                  <Button variant="plain" class={['pin-toggle', { pinned }]}
                    aria-label={pinned ? `Unpin ${row.entry.label}` : `Pin ${row.entry.label}`}
                    aria-pressed={pinned}
                    title={pinned ? 'Unpin' : 'Pin to the top'}
                    onclick={event => togglePin(event, row.entry)}
                  >
                    <Pin size={13} strokeWidth={1.85} fill={pinned ? 'currentColor' : 'none'} aria-hidden="true" />
                  </Button>
                  {@render trailing(index, current, ready)}
                </div>
              {:else}
                <Button variant="plain" class="model-select more" id={`${listId}-opt-${index}`} role="option"
                  aria-selected="false" title={`Show every ${providerLabel(row.harness)} model`} onclick={() => activate(row)}>
                  {row.hidden} more models
                </Button>
              {/if}
            </div>
          {/each}
          {#if section.rows.length === 1 && section.id !== 'picks' && section.id !== 'pinned' && !query.trim()
            && assistant.available(section.id) && !assistant.models[section.id]}
            <p class="section-note">Finding models…</p>
          {/if}
        </div>
      {/each}

      {#if rows.length === 0 && (query.trim() || filter === 'pinned' || filter === 'picks' || filter === 'dhivehi')}
        <div class="empty-state">
          {#if query.trim()}
            <p>Nothing matches “<span dir="auto">{query.trim()}</span>”.</p>
          {:else}
            <p>{filter === 'pinned' ? 'No pinned models yet. Pin one from its row.' : 'Nothing here yet. Set up an AI to see models.'}</p>
          {/if}
          <Button class="reset-search" onclick={clearSearch}>Show all</Button>
        </div>
      {/if}
    </div>

    {#if thinkingEntry}
      <div class="thinking-strip">
        <span class="thinking-title">
          Thinking <span class="thinking-model" dir="auto" title={thinkingEntry.label}>{thinkingEntry.shortLabel}</span>
        </span>
        <SegmentedControl label={`Thinking · ${thinkingEntry.shortLabel}`} value={thinkingLevel}
          options={thinkingEntry.levels.map(id => ({ id, label: THINKING_LABELS[id], title: levelHints[id] }))}
          onchange={selectThinking} />
      </div>
    {/if}

    <footer class="picker-footer">
      <Button variant="plain" class="footer-btn" title="Check models and quota again" disabled={refreshing}
        onclick={() => void refresh()}>
        <RefreshCw size={13} strokeWidth={1.9} class={refreshing ? 'spinning' : undefined} aria-hidden="true" />
        <span>Refresh</span>
      </Button>
      <Button variant="plain" class="footer-btn" title="Open AI Setup" onclick={openSetup}>
        <SlidersHorizontal size={13} strokeWidth={1.9} aria-hidden="true" />
        <span>AI Setup</span>
      </Button>
    </footer>
    </div>
  </div>
{/if}

<style>
  /* Trigger: 28px surface pill in the composer row. */
  :global(button.picker-trigger[aria-haspopup="dialog"]) {
    white-space: nowrap;
    display: inline-flex;
    flex: 0 1 auto;
    align-items: center;
    gap: 6px;
    min-block-size: 28px;
    block-size: 28px;
    min-inline-size: 0;
    max-inline-size: min(19rem, 62vw, 100%);
    padding-block: 0;
    padding-inline: 9px 8px;
    border: 1px solid var(--line);
    border-radius: var(--r-full);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
    line-height: 1.25;
  }
  @container (max-inline-size: 489px) {
    :global(button.picker-trigger[aria-haspopup="dialog"]:not(.slip)) .trigger-fit { display: none; }
  }
  @container (max-inline-size: 290px) {
    :global(button.picker-trigger[aria-haspopup="dialog"]:not(.slip)) { padding-inline: 6px; gap: 4px; }
    :global(button.picker-trigger[aria-haspopup="dialog"]:not(.slip)) :is(.trigger-effort, .quota) { display: none; }
  }
  :global(button.picker-trigger[aria-haspopup="dialog"].slip) {
    flex: 0 1 auto;
    min-block-size: 24px;
    block-size: 24px;
    max-inline-size: min(11rem, 42%);
    min-inline-size: 0;
    padding-inline: 7px 5px;
    border-color: var(--line);
    border-radius: var(--r-chip);
    background: var(--paper);
    font-size: var(--fs-12);
  }
  :global(button.picker-trigger[aria-haspopup="dialog"].slip) :is(.trigger-effort, .trigger-fit) { display: none; }
  :global(button.picker-trigger[aria-haspopup="dialog"]:hover:not(:disabled)) {
    background: color-mix(in srgb, var(--ink) 7%, var(--surface));
  }
  :global(button.picker-trigger[aria-haspopup="dialog"][aria-expanded="true"]) {
    background: var(--selection);
    color: var(--ink);
  }
  :global(button.picker-trigger[aria-haspopup="dialog"]:disabled) { color: var(--quiet); }
  .trigger-icon, .trigger-chevron, .trigger-fit {
    display: inline-flex;
    align-items: center;
    flex: none;
  }
  .trigger-fit { color: var(--muted); }
  .trigger-chevron {
    color: var(--quiet);
    transition: transform 160ms var(--ease);
  }
  :global(button.picker-trigger[aria-haspopup="dialog"][aria-expanded="true"]) .trigger-chevron { transform: rotate(180deg); color: var(--accent); }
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

  /* Quota left is always words: muted while fine, amber then red as it runs out. */
  .quota {
    flex: none;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .quota[data-tone="warning"] { color: var(--warning); }
  .quota[data-tone="danger"] { color: var(--danger); }

  /* One sheet, one column: search, filter chips, the list, Thinking Level, footer.
     In chat it takes the chat sidebar's width (set when positioned); in the slip
     it is a compact anchored panel. */
  .model-picker-popover {
    position: fixed;
    inset: auto;
    margin: 0;
    padding: 0;
    inline-size: min(360px, calc(100vw - 16px));
    /* Short result lists keep the search field and filters in place. */
    block-size: 480px;
    max-block-size: calc(100vh - 32px);
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    color: var(--ink);
    background: var(--elevated);
    border: 0;
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
  }
  .model-picker-popover.slip { inline-size: min(310px, calc(100vw - 16px)); }
  .picker-shell {
    display: flex;
    flex-direction: column;
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    max-block-size: inherit;
    overflow-y: auto;
    overflow-x: hidden;
    overscroll-behavior: contain;
    container: picker / inline-size;
  }
  .picker-shell > :not(.model-list) { flex: none; }

  .filters {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 5px 4px;
    padding: 0 10px 7px;
    border-block-end: 1px solid var(--line);
  }
  .providers {
    grid-column: 1 / -1;
    display: flex;
    min-inline-size: 0;
    gap: 4px;
    overflow-x: auto;
    overscroll-behavior-inline: contain;
    scrollbar-width: none;
  }
  .model-picker-popover :global(.filter-chip) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    white-space: nowrap;
    font-weight: 500;
    border: 1px solid transparent;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    gap: 5px;
    min-block-size: 26px;
    padding: 0 5px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1;
  }
  .model-picker-popover :global(.filter-chip.provider) { flex: 1 0 auto; padding-inline: 8px; background: transparent; border-color: var(--line); }
  .model-picker-popover :global(.filter-chip:hover:not(:disabled)) { background: var(--hover); color: var(--ink); }
  .model-picker-popover :global(.filter-chip[aria-pressed="true"]) {
    border-color: color-mix(in srgb, var(--accent) 25%, transparent);
    background: var(--accent-tint);
    color: var(--accent);
  }
  .model-picker-popover :global(.filter-chip[data-dim]:not([aria-pressed="true"])) { color: var(--quiet); }
  @container picker (max-width: 370px) {
    .chip-name { display: none; }
    .model-picker-popover :global(.filter-chip) { padding-inline: 2px; font-size: var(--fs-11); }
    .model-picker-popover :global(.filter-chip.provider) { min-inline-size: 32px; padding-inline: 2px; }
  }

  .search-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 10px 10px 7px;
    padding-inline: 9px 5px;
    block-size: var(--h-control);
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--quiet);
    transition: background-color 120ms var(--ease), border-color 120ms var(--ease);
  }
  .search-bar:focus-within {
    border-color: var(--field-line);
    background: var(--paper);
    box-shadow: var(--sheen);
    color: var(--muted);
  }
  .search-bar :global(input[type="text"]) {
    flex: 1;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
  }
  .model-picker-popover :global(.clear-search), .model-picker-popover :global(.pin-toggle) { display: grid; place-items: center; }
  .model-picker-popover :global(.clear-search) {
    flex: none;
    inline-size: 22px;
    block-size: 22px;
    min-block-size: 22px;
    padding: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
  }
  .model-picker-popover :global(.clear-search:hover) { background: var(--hover); color: var(--ink); }

  .model-list {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow-y: auto;
    overflow-x: hidden;
    overscroll-behavior: contain;
    padding: 0 8px 8px;
    scrollbar-width: thin;
    scrollbar-color: var(--field-line) transparent;
  }
  .section { display: flex; flex-direction: column; gap: var(--ui-row-gap); }
  .section + .section { margin-block-start: 4px; border-block-start: 1px solid var(--line); }
  .section-head {
    display: flex;
    align-items: center;
    gap: 7px;
    min-block-size: 28px;
    padding-block: 0;
    padding-inline: 9px 6px;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 600;
    letter-spacing: .01em;
  }
  .head-brand { display: inline-grid; place-items: center; flex: none; }
  .head-brand.dim { opacity: .45; }
  .head-name { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .head-state { flex: none; color: var(--quiet); font-weight: 500; letter-spacing: 0; }
  .model-picker-popover :global(.head-setup) {
    flex: none;
    min-block-size: 22px;
    block-size: 22px;
    padding: 0 8px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-11);
    font-weight: 500;
    letter-spacing: 0;
  }
  .section-note { padding: 2px 10px 4px; color: var(--quiet); font-size: var(--fs-12); }

  .model-row {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
    min-block-size: 32px;
    padding-inline-end: 6px;
    border-radius: var(--r-control);
  }
  .model-list:not(.keyboard) .model-row:hover { background: var(--hover); }
  .model-list.keyboard .model-row.highlighted { background: var(--selection); }
  .model-row.unavailable :global(.model-select) { color: var(--muted); }

  .model-picker-popover :global(.model-select) {
    white-space: nowrap;
    display: inline-flex;
    align-items: center;
    flex: 1;
    min-inline-size: 0;
    min-block-size: 32px;
    justify-content: flex-start;
    gap: 8px;
    padding-block: 0;
    padding-inline: 9px 6px;
    border-radius: var(--r-control);
    background: transparent;
    font-size: var(--fs-13);
    font-weight: 400;
    text-align: start;
  }
  .model-picker-popover :global(.model-select:hover:not(:disabled)) { background: transparent; }
  .model-picker-popover :global(.model-select:focus-visible) { outline-offset: -2px; }
  .model-picker-popover :global(.model-select.more) { color: var(--muted); font-size: var(--fs-12); }
  .row-icon {
    display: inline-flex;
    align-items: center;
    flex: none;
  }
  .row-label {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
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

  .dhivehi-tag:has(> span[aria-hidden]) {
    padding: 2px 5px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--ink);
  }

  /* A pick says what the writer gets first, and the model it stands for second. */
  .model-row.pick :global(.model-select) { min-block-size: 44px; gap: 10px; }
  .pick .quota { min-inline-size: 7ch; text-align: end; }
  .pick-icon {
    display: inline-grid;
    place-items: center;
    flex: none;
    inline-size: 28px;
    block-size: 28px;
    border-radius: var(--r-control);
    background: var(--accent-tint);
    color: var(--accent);
  }
  .model-row.pick.unavailable .pick-icon { background: var(--surface); color: var(--quiet); }
  .pick-text { flex: 1; min-inline-size: 0; display: grid; grid-template-columns: minmax(0, 1fr); gap: 1px; }
  .pick-title { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; font-weight: 550; line-height: 1.25; }
  .pick-note {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.3;
  }

  .row-trailing {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex: none;
  }
  .model-picker-popover :global(.pin-toggle) {
    inline-size: 24px;
    block-size: 24px;
    min-block-size: 24px;
    padding: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--quiet);
    opacity: 0;
    transition: none;
  }
  .model-list:not(.keyboard) .model-row:hover :global(.pin-toggle),
  .model-list.keyboard .model-row.highlighted :global(.pin-toggle),
  .model-picker-popover :global(.pin-toggle:focus-visible),
  .model-picker-popover :global(.pin-toggle.pinned) {
    opacity: 1;
  }
  .model-picker-popover :global(.pin-toggle:hover) { background: var(--hover); color: var(--ink); }
  .model-picker-popover :global(.pin-toggle.pinned) { color: var(--accent); }
  .model-picker-popover :global(.pin-toggle[aria-pressed="true"]) { background: transparent; }

  .shortcut-hint {
    min-inline-size: 24px;
    font-family: var(--ui-font);
    font-size: var(--fs-11);
    font-weight: 500;
    color: var(--quiet);
    text-align: end;
    font-variant-numeric: tabular-nums;
    opacity: 0;
  }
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
    border-radius: var(--r-option);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
    white-space: nowrap;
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
  .model-picker-popover :global(.reset-search) {
    min-block-size: 28px;
    padding: 0 10px;
    border-radius: var(--r-small);
    font-size: var(--fs-12);
  }

  /* Keep the levels together while the model name yields space first. */
  .thinking-strip {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding-block: 6px;
    padding-inline: 16px 10px;
    border-block-start: 1px solid var(--line);
  }
  .thinking-title {
    display: inline-flex;
    align-items: baseline;
    gap: 6px;
    min-inline-size: 0;
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 600;
    white-space: nowrap;
  }
  .thinking-model {
    max-inline-size: 9rem;
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--quiet);
    font-weight: 400;
  }
  .thinking-strip :global(.ui-choices) {
    flex-wrap: nowrap;
    flex: none;
    max-inline-size: calc(100% - 64px);
    overflow-x: auto;
    overscroll-behavior-inline: contain;
    scrollbar-width: none;
    gap: 2px;
    box-shadow: var(--ui-switch-shadow);
  }
  .thinking-strip :global(.ui-choices > button) {
    flex: none;
    padding-inline: 9px;
    font-size: var(--fs-12);
    white-space: nowrap;
  }

  @container picker (max-width: 390px) {
    .pick-note { white-space: normal; overflow-wrap: anywhere; }
    .model-row.pick :global(.model-select) { padding-block: 2px; }
    .pick .row-icon { display: none; }
    .thinking-model { display: none; }
    .thinking-strip :global(.ui-choices > button) { padding-inline: 5px; }
    .thinking-strip { padding-inline: 16px 10px; gap: 6px; }
    .thinking-strip :global(.ui-choices) { max-inline-size: calc(100% - 64px); }
  }
  @container picker (max-width: 310px) {
    .thinking-strip { padding-inline: 10px; gap: 4px; }
    .thinking-strip :global(.ui-choices) { max-inline-size: calc(100% - 56px); }
    .thinking-strip :global(.ui-choices > button) { padding-inline: 3px; font-size: var(--fs-11); }
    .model-row.pick :global(.model-select) { gap: 6px; }
    .shortcut-hint { display: none; }
  }

  .picker-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    block-size: 36px;
    padding: 0 6px;
    border-block-start: 1px solid var(--line);
    background: var(--chrome);
  }
  .model-picker-popover :global(.footer-btn) {
    display: inline-flex;
    align-items: center;
    min-block-size: 28px;
    block-size: 28px;
    padding: 0 10px;
    gap: 6px;
    border-radius: var(--r-small);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .model-picker-popover :global(.footer-btn:hover:not(:disabled)) { background: var(--hover); color: var(--ink); }
  :global(.spinning) {
    animation: model-picker-spin 0.8s linear infinite;
  }
  @keyframes model-picker-spin {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    .trigger-chevron, .search-bar { transition: none; }
    :global(.spinning) { animation: none; }
  }
</style>
