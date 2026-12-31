<script lang="ts">
  import { overlayBounds } from '../ui/overlayBounds'
  import { winTitleBarHeight } from '../core/winChrome'
  import { Button, Input } from '../ui'
  import { tick, untrack } from 'svelte'
  import { Check, ChevronsUpDown } from '@lucide/svelte'
  import type { SystemFont } from '../api/workspace'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'

  interface Props {
    label: string
    /** Saved family name; `""` means Automatic. */
    value: string
    fonts: SystemFont[]
    filter: 'thaana' | 'latin' | 'all'
    automaticLabel: string
    loading?: boolean
    disabled?: boolean
    onopen?: () => void
    onchange: (value: string) => void
  }

  let { label, value, fonts, filter, automaticLabel, loading = false, disabled = false, onopen, onchange }: Props = $props()

  const EDGE = 8
  const GAP = 4
  const id = $props.id()
  let open = $state(false)
  let query = $state('')
  let active = $state(0)
  let trigger = $state<HTMLButtonElement>()
  let sheet = $state<HTMLDivElement>()
  let search = $state<HTMLInputElement>()
  let list = $state<HTMLUListElement>()
  let root = $state<HTMLDivElement>()

  interface Choice { value: string; name: string; note?: string; section?: string }

  const catalog = $derived.by(() => {
    const byFamily = new Map<string, { family: string; thaana: boolean; latin: boolean }>()
    for (const font of fonts) {
      const existing = byFamily.get(font.family)
      if (existing) {
        existing.thaana = existing.thaana || !!font.thaana
        existing.latin = existing.latin || !!font.latin
      } else {
        byFamily.set(font.family, { family: font.family, thaana: !!font.thaana, latin: !!font.latin })
      }
    }
    return [...byFamily.values()]
  })
  const installed = $derived(new Set(catalog.map(font => font.family.toLowerCase())))
  const missing = $derived(value !== '' && !loading && catalog.length > 0 && !installed.has(value.toLowerCase()))

  const choices = $derived.by(() => {
    const needle = query.trim().toLowerCase()
    const matched = catalog.filter(font => !needle || font.family.toLowerCase().includes(needle))
    const preferred: string[] = []
    const others: string[] = []
    for (const font of matched) {
      const isPreferred = filter === 'thaana' ? font.thaana : filter === 'latin' ? font.latin : false
      if (isPreferred) preferred.push(font.family)
      else others.push(font.family)
    }
    preferred.sort((a, b) => a.localeCompare(b))
    others.sort((a, b) => a.localeCompare(b))
    const names = [...preferred, ...others]
    const items: Choice[] = []
    if (!needle || automaticLabel.toLowerCase().includes(needle)) items.push({ value: '', name: automaticLabel })
    if (missing && !names.includes(value) && (!needle || value.toLowerCase().includes(needle))) {
      items.push({ value, name: value, note: '(not installed)' })
    }
    for (const name of preferred) items.push({ value: name, name })
    const showSection = !needle && preferred.length > 0 && others.length > 0
    for (let i = 0; i < others.length; i++) {
      items.push({
        value: others[i],
        name: others[i],
        section: showSection && i === 0 ? (filter === 'thaana' ? 'System fonts' : 'Other system fonts') : undefined,
      })
    }
    return items
  })

  const current = $derived(value === '' ? automaticLabel : value)

  async function show() {
    if (disabled) return
    onopen?.()
    open = true
    query = ''
    await tick()
    active = Math.max(0, choices.findIndex(choice => choice.value === value))
    search?.focus()
    scrollActive()
  }

  function close(focus = true) {
    open = false
    if (focus) trigger?.focus()
  }

  function pick(choice: Choice) {
    close()
    if (choice.value !== value) onchange(choice.value)
  }

  function scrollActive() {
    void tick().then(() => list?.querySelector('[data-active="true"]')?.scrollIntoView({ block: 'nearest' }))
  }

  function showPopoverSafe(el: HTMLElement) {
    try {
      if (!el.matches(':popover-open')) el.showPopover()
    } catch {
      // Ignore environments where Popover API is unavailable or element is detached.
    }
  }

  function hidePopoverSafe(el: HTMLElement) {
    try {
      if (el.matches(':popover-open')) el.hidePopover()
    } catch {
      // Ignore environments where Popover API is unavailable or element is already closed.
    }
  }

  $effect(() => {
    if (!open || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    if (!open || !sheet || !trigger) return
    const panel = sheet
    const btn = trigger

    function position() {
      const rect = btn.getBoundingClientRect()
      const vw = document.documentElement.clientWidth
      const vh = document.documentElement.clientHeight
      if (rect.bottom <= winTitleBarHeight || rect.top >= vh || rect.right <= 0 || rect.left >= vw) {
        close(false)
        return
      }
      const rtl = getComputedStyle(btn).direction === 'rtl'
      const width = Math.max(rect.width, 260)
      const clampedWidth = Math.min(width, Math.max(0, vw - 2 * EDGE))
      panel.style.inlineSize = clampedWidth + 'px'

      const { below, above, aboveBottom, belowTop } = overlayBounds(rect, vh, EDGE, GAP, winTitleBarHeight)
      const listHeight = Math.min(240, list?.scrollHeight ?? 0)
      const searchHeight = search?.offsetHeight ?? 0
      const needed = listHeight + searchHeight + 6 + 14
      const placeAbove = needed > below && above > below
      const maxH = Math.max(0, placeAbove ? above : below)
      panel.style.maxBlockSize = maxH + 'px'

      const preferredLeft = rtl ? rect.left : rect.right - clampedWidth
      const clampedLeft = Math.max(EDGE, Math.min(preferredLeft, vw - clampedWidth - EDGE))
      panel.style.left = clampedLeft + 'px'

      if (placeAbove) {
        panel.style.bottom = aboveBottom + 'px'
        panel.style.top = 'auto'
      } else {
        panel.style.top = belowTop + 'px'
        panel.style.bottom = 'auto'
      }
    }

    function outside(event: Event) {
      const path = event.composedPath()
      if (path.includes(panel) || path.includes(btn)) return
      close(false)
    }

    function onScroll(event: Event) {
      if (event.target instanceof Node && panel.contains(event.target)) return
      position()
    }

    function onDocumentKeydown(event: KeyboardEvent) {
      if (event.isComposing) return
      if (event.key === 'Escape') {
        if (event.defaultPrevented) return
        event.preventDefault()
        event.stopPropagation()
        close()
      } else if (event.key === 'Tab') {
        const focusable = [...panel.querySelectorAll<HTMLElement>('input, button, select, textarea, [tabindex]')]
          .filter(el => el.tabIndex >= 0 && !el.matches(':disabled'))
        const first = focusable[0]
        const last = focusable.at(-1)
        if ((event.shiftKey && event.target === first) || (!event.shiftKey && event.target === last)) {
          close(false)
        }
      }
    }

    const observer = new ResizeObserver(position)
    observer.observe(btn)
    observer.observe(panel)
    window.addEventListener('resize', position)
    window.addEventListener('scroll', onScroll, true)
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    document.addEventListener('keydown', onDocumentKeydown, true)

    showPopoverSafe(panel)
    position()

    return () => {
      observer.disconnect()
      window.removeEventListener('resize', position)
      window.removeEventListener('scroll', onScroll, true)
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
      document.removeEventListener('keydown', onDocumentKeydown, true)
      hidePopoverSafe(panel)
    }
  })

  function key(event: KeyboardEvent) {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (!choices.length) return
      active = (active + (event.key === 'ArrowDown' ? 1 : -1) + choices.length) % choices.length
      scrollActive()
    } else if (event.key === 'Enter') {
      event.preventDefault()
      const choice = choices[active]
      if (choice) pick(choice)
    }
  }

  const family = (name: string) => name ? '"' + name + '", system-ui, sans-serif' : undefined
</script>

<div class="font-picker" bind:this={root}>
  <Button variant="plain" class="trigger" bind:ref={trigger} id={id + '-trigger'}
    aria-haspopup="listbox" aria-expanded={open} aria-label={label + ': ' + current + (missing ? ' (not installed)' : '')}
    aria-disabled={disabled} title={label}
    onclick={() => open ? close() : void show()}>
    <span class="value" dir="auto" style:font-family={family(value)}>{current}</span>
    {#if missing}<span class="note">(not installed)</span>{/if}
    <ChevronsUpDown size={13} strokeWidth={1.75} aria-hidden="true" />
  </Button>
  {#if open}
    <div class="sheet" popover="manual" bind:this={sheet}>
      <Input bind:ref={search} bind:value={query} type="text" role="combobox" dir="auto"
        placeholder={'Search fonts'} aria-label={'Search ' + label}
        aria-expanded="true" aria-controls={id + '-list'} aria-autocomplete="list"
        aria-activedescendant={choices[active] ? id + '-opt-' + active : undefined}
        oninput={() => { active = 0 }} onkeydown={key} />
      <ul class="options ui-row-stack" role="listbox" id={id + '-list'} aria-label={label} bind:this={list}>
        {#each choices as choice, index (choice.value + '\u0000' + (choice.note ?? ''))}
          {#if choice.section}
            <li class="group-label" role="presentation">{choice.section}</li>
          {/if}
          <!-- Keyboard selection runs through the combobox input (aria-activedescendant). -->
          <!-- svelte-ignore a11y_click_events_have_key_events -->
          <li role="option" id={id + '-opt-' + index} aria-selected={choice.value === value}
            data-active={index === active} class:active={index === active}
            onpointermove={() => { active = index }}
            onpointerdown={event => event.preventDefault()}
            onclick={() => pick(choice)}>
            <span class="name" dir="auto" style:font-family={family(choice.value)}>{choice.name}</span>
            {#if choice.note}<span class="note">{choice.note}</span>{/if}
            <Check size={13} strokeWidth={2} aria-hidden="true" />
          </li>
        {:else}
          <li class="empty" role="presentation">{loading ? 'Loading fonts…' : 'No matching fonts'}</li>
        {/each}
        {#if loading && catalog.length === 0 && !query.trim()}
          <li class="empty" role="presentation">Loading fonts…</li>
        {/if}
      </ul>
    </div>
  {/if}
</div>

<style>
  .font-picker { position: relative; min-inline-size: 0; inline-size: min(100%, 240px); }
  .font-picker :global(.trigger) {
    min-block-size: var(--h-control);
    font-weight: 500;
    display: flex; align-items: center; gap: 6px; inline-size: 100%; justify-content: space-between;
    padding: 5px 8px; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--paper); color: var(--ink);
    font-size: var(--fs-13); text-align: start;
  }
  .font-picker :global(.trigger[aria-disabled='true']) { opacity: .6; cursor: default; }
  .value { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .note { color: var(--muted); font-size: var(--fs-11); white-space: nowrap; }
  .sheet {
    position: fixed;
    inset: auto;
    margin: 0;
    inline-size: 260px;
    max-inline-size: calc(100vw - 16px);
    max-block-size: calc(100vh - 16px);
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 6px;
    overflow: hidden;
    border: 1px solid var(--line);
    border-radius: var(--ui-popup-radius);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    color: var(--ink);
    font-family: var(--ui-font);
    user-select: none;
  }
  .sheet:popover-open { display: flex; }
  .sheet :global(input[type='text']) { flex: none; inline-size: 100%; }
  .options {
    flex: 1 1 auto;
    min-block-size: 0;
    list-style: none;
    margin: 0;
    padding: 0;
    max-block-size: 240px;
    overflow-y: auto;
    overscroll-behavior: contain;
  }
  .options li {
    flex: none;
    display: flex; align-items: center; gap: 8px; padding: 6px 8px; border-radius: var(--r-chip); cursor: pointer;
    color: var(--ink); font-size: var(--fs-14);
  }
  .options li[aria-selected='false'] :global(svg) { visibility: hidden; }
  .options li.active { background: var(--hover); }
  .options li[aria-selected='true'] { color: var(--accent); }
  .options .name { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .options .group-label {
    margin-block-start: 4px;
    padding: 6px 8px 3px;
    border-block-start: 1px solid var(--line);
    border-radius: 0;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
    cursor: default;
  }
  .options .empty { color: var(--muted); cursor: default; font-size: var(--fs-13); }
</style>
