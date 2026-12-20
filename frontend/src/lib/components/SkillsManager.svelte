<script lang="ts">
  import { BookOpen, Check, Search } from '@lucide/svelte'
  import { onMount, tick, untrack } from 'svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { openSkills } from '../studioView'
  import { skillSourceLabel } from '../api/skills'
  import { allSkills, loadedSkills, noSkills, toggleSkill, type SkillMode, type SkillSelection } from '../ai/skillsManager'
  import { skillsManager } from '../stores/skillsManager.svelte'

  let { mode = 'manual', selection, disabled = false, onchange, onmodechange }: {
    mode?: SkillMode
    selection: SkillSelection | undefined
    disabled?: boolean
    onchange: (next: SkillSelection) => void
    onmodechange: (next: SkillMode) => void
  } = $props()

  const modes: { id: SkillMode; label: string; title: string }[] = [
    { id: 'manual', label: 'Manual', title: 'Send only the checked skills' },
    { id: 'auto', label: 'Auto', title: 'Let the AI read enabled skills on demand' },
  ]

  const popoverId = `skills-manager-${Math.random().toString(36).slice(2, 9)}`
  let open = $state(false)
  let query = $state('')
  let active = $state(0)
  let trigger = $state<HTMLButtonElement>()
  let sheet = $state<HTMLDivElement>()

  const available = $derived(skillsManager.available)
  const auto = $derived(mode === 'auto')
  const loaded = $derived(new Set(loadedSkills(available, selection ?? [])))
  const count = $derived(loaded.size)
  const label = $derived(auto ? 'Skills Auto' : available.length ? `Skills ${count}/${available.length}` : 'Skills')
  const triggerTitle = $derived(auto
    ? 'Chat skills: Auto — AI reads enabled skills on demand'
    : available.length
      ? `Chat skills: ${count} of ${available.length} loaded directly (Manual mode)`
      : 'Chat skills: none enabled')
  const shown = $derived.by(() => {
    const needle = query.trim().toLowerCase()
    if (!needle) return available
    return available.filter(skill => [skill.name, skill.description, skill.owner ?? '', skill.source]
      .some(text => text.toLowerCase().includes(needle)))
  })

  onMount(() => skillsManager.start())

  function showPopoverSafe(panel: HTMLDivElement) {
    if (typeof panel.showPopover !== 'function') return
    try {
      if (!panel.matches(':popover-open')) panel.showPopover()
    } catch {
      // Ignore top-layer errors if already open or detached.
    }
  }

  function hidePopoverSafe(panel: HTMLDivElement | undefined) {
    if (!panel || typeof panel.hidePopover !== 'function') return
    try {
      if (panel.matches(':popover-open')) panel.hidePopover()
    } catch {
      // Ignore top-layer errors if already closed or detached.
    }
  }

  function toggle(next = !open) {
    if (next && disabled) return
    if (next === open) return
    if (next) {
      query = ''
      active = 0
      open = true
      void skillsManager.refresh()
    } else {
      open = false
      hidePopoverSafe(sheet)
    }
  }

  function close(returnFocus = true) {
    if (!open) return
    toggle(false)
    if (returnFocus) trigger?.focus({ preventScroll: true })
  }

  $effect(() => {
    if (!open || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    if (!open || !sheet || !trigger) return
    const panel = sheet
    const btn = trigger
    showPopoverSafe(panel)

    function setStyle(prop: 'top' | 'bottom' | 'left' | 'width' | 'maxHeight', value: string) {
      if (panel.style[prop] !== value) panel.style[prop] = value
    }

    function position() {
      const rect = btn.getBoundingClientRect()
      const edge = 8
      const gap = 6
      const vw = document.documentElement.clientWidth
      const vh = document.documentElement.clientHeight
      const bottom = vh - edge
      const right = vw - edge
      if (rect.bottom <= 0 || rect.top >= vh || rect.right <= 0 || rect.left >= vw) {
        close(false)
        return
      }

      const below = Math.max(0, bottom - Math.max(edge, rect.bottom + gap))
      const above = Math.max(0, Math.min(bottom, rect.top - gap) - edge)
      const placeAbove = above >= below
      const maxH = Math.max(0, Math.min(420, placeAbove ? above : below))
      const width = Math.max(0, Math.min(360, vw - 2 * edge))
      const left = Math.max(edge, Math.min(rect.right - width, right - width))

      setStyle('width', width + 'px')
      setStyle('maxHeight', maxH + 'px')
      setStyle('left', left + 'px')
      if (placeAbove) {
        setStyle('bottom', (vh - Math.min(bottom, rect.top - gap)) + 'px')
        setStyle('top', 'auto')
      } else {
        setStyle('top', Math.max(edge, rect.bottom + gap) + 'px')
        setStyle('bottom', 'auto')
      }
    }

    function onScroll(event: Event) {
      if (event.target instanceof Node && panel.contains(event.target)) return
      position()
    }

    function outside(event: Event) {
      const path = event.composedPath()
      if (path.includes(panel) || path.includes(btn)) return
      close(event.type === 'pointerdown')
    }

    function handleDocumentKeydown(event: KeyboardEvent) {
      if (!open) return
      if (event.key === 'Escape' && !event.isComposing) {
        event.preventDefault()
        event.stopPropagation()
        close(true)
        return
      }
      if (!panel.contains(event.target as Node)) return
      if (event.key === 'ArrowDown' && !auto) {
        event.preventDefault()
        focusRow(active + 1)
      } else if (event.key === 'ArrowUp' && !auto) {
        event.preventDefault()
        focusRow(active - 1)
      }
    }

    position()
    void tick().then(() => {
      if (!open || sheet !== panel) return
      position()
      focusRow(0)
    })

    const observer = new ResizeObserver(position)
    observer.observe(btn)
    observer.observe(panel)
    window.addEventListener('resize', position)
    window.addEventListener('scroll', onScroll, true)
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    document.addEventListener('keydown', handleDocumentKeydown, true)

    return () => {
      observer.disconnect()
      window.removeEventListener('resize', position)
      window.removeEventListener('scroll', onScroll, true)
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
      document.removeEventListener('keydown', handleDocumentKeydown, true)
      hidePopoverSafe(panel)
    }
  })

  function focusRow(index: number) {
    const rows = sheet?.querySelectorAll<HTMLButtonElement>('[data-skill-row]')
    if (auto || !rows?.length) {
      if (auto) {
        sheet?.querySelector<HTMLElement>('[data-mode][aria-checked="true"]')?.focus()
        return
      }
      sheet?.querySelector<HTMLElement>('input, button')?.focus()
      return
    }
    active = Math.max(0, Math.min(index, rows.length - 1))
    rows[active]?.focus()
  }

  const kindLabels: Record<string, string> = {
    presentation: 'presentations',
    spreadsheet: 'spreadsheets',
    note: 'documents',
    essay: 'essays',
    article: 'articles',
  }

  function defaultForLabel(defaultFor?: string[] | null): string {
    if (!defaultFor?.length) return ''
    const labels = defaultFor.map(kind => kindLabels[kind] ?? kind)
    return `On by default for ${labels.join(', ')}`
  }

  function rowTitle(skill: typeof available[number], on: boolean): string {
    const base = on ? `Unload ${skill.name} for this chat` : `Load ${skill.name} for this chat`
    const note = defaultForLabel(skill.defaultFor)
    return note ? `${base} — ${note}` : base
  }

  function staticRowTitle(skill: typeof available[number]): string {
    const note = defaultForLabel(skill.defaultFor)
    return note ? `Managed by AI from enabled skills — ${note}` : 'Managed by AI from enabled skills'
  }

  function flip(name: string) {
    if (auto) return
    onchange(toggleSkill(selection ?? [], name, available))
  }

  function modeKey(event: KeyboardEvent, index: number) {
    let next = -1
    if (event.key === 'ArrowRight' || event.key === 'ArrowLeft') next = (index + 1) % modes.length
    else if (event.key === 'Home') next = 0
    else if (event.key === 'End') next = modes.length - 1
    if (next < 0) return
    event.preventDefault()
    event.stopPropagation()
    onmodechange(modes[next].id)
    void tick().then(() => sheet?.querySelectorAll<HTMLButtonElement>('[data-mode]')[next]?.focus())
  }
</script>

<button
  bind:this={trigger}
  class="skills-trigger"
  type="button"
  {disabled}
  title={triggerTitle}
  aria-label={triggerTitle}
  aria-haspopup="dialog"
  aria-expanded={open}
  aria-controls={open ? popoverId : undefined}
  onclick={() => toggle()}
>
  <BookOpen size={14} strokeWidth={2} aria-hidden="true" />
  <span>{label}</span>
</button>

{#if open}
  <div bind:this={sheet} id={popoverId} popover="manual" class="skills-sheet" role="dialog" aria-label="Chat skills" tabindex="-1">
    <header>
      <h2>Chat Skills</h2>
      <div class="modes" role="radiogroup" aria-label="Skills mode">
        {#each modes as option, index (option.id)}
          <button type="button" class="mode" data-mode role="radio" aria-checked={mode === option.id}
            tabindex={mode === option.id ? 0 : -1} title={option.title}
            onclick={() => onmodechange(option.id)} onkeydown={event => modeKey(event, index)}>{option.label}</button>
        {/each}
      </div>
    </header>
    <div class="subhead">
      <p class="hint">{auto ? 'AI reads enabled skills on demand.' : 'Only checked skills are sent. AI cannot read other skills.'}</p>
      {#if !auto}
      <div class="quick">
        <button type="button" class="ghost sm" title="Load every skill for this chat"
          disabled={!available.length} onclick={() => onchange(allSkills())}>All</button>
        <button type="button" class="ghost sm" title="Load no skills for this chat"
          disabled={!available.length} onclick={() => onchange(noSkills())}>None</button>
      </div>
      {/if}
    </div>
    {#if available.length > 5}
      <label class="search">
        <Search size={14} strokeWidth={2} aria-hidden="true" />
        <input type="search" placeholder="Filter skills" aria-label="Filter skills" bind:value={query}
          oninput={() => { active = 0 }} />
      </label>
    {/if}
    {#if !available.length}
      <p class="empty">No skills are enabled. Turn skills on in Plugins Studio or Settings.</p>
    {:else if !shown.length}
      <p class="empty">No skills match.</p>
    {:else if auto}
      <ul class="readonly" aria-label="Enabled skills the AI can read">
        {#each shown as skill (skill.name)}
          {@const defaultNote = defaultForLabel(skill.defaultFor)}
          <li class="row static" title={staticRowTitle(skill)}>
            <span class="text">
              <span class="line">
                <span class="name" dir="auto">{skill.name}</span>
                <span class="source">{skillSourceLabel(skill)}</span>
              </span>
              {#if defaultNote}<span class="default-for">{defaultNote}</span>{/if}
              {#if skill.description}<span class="description" dir="auto">{skill.description}</span>{/if}
            </span>
          </li>
        {/each}
      </ul>
    {:else}
      <ul role="listbox" aria-multiselectable="true" aria-label="Skills loaded for this chat">
        {#each shown as skill, index (skill.name)}
          {@const on = loaded.has(skill.name)}
          {@const defaultNote = defaultForLabel(skill.defaultFor)}
          <li>
            <button type="button" class="row" data-skill-row role="option" aria-selected={on}
              class:off={!on} tabindex={index === active ? 0 : -1}
              title={rowTitle(skill, on)}
              onfocus={() => { active = index }} onclick={() => flip(skill.name)}>
              <span class="check" aria-hidden="true">{#if on}<Check size={13} strokeWidth={2.6} />{/if}</span>
              <span class="text">
                <span class="line">
                  <span class="name" dir="auto">{skill.name}</span>
                  <span class="source">{skillSourceLabel(skill)}</span>
                </span>
                {#if defaultNote}<span class="default-for">{defaultNote}</span>{/if}
                {#if skill.description}<span class="description" dir="auto">{skill.description}</span>{/if}
              </span>
            </button>
          </li>
        {/each}
      </ul>
    {/if}
    <button type="button" class="ghost manage" onclick={() => { close(false); void openSkills() }}>Manage &amp; Discover Skills</button>
  </div>
{/if}

<style>
  button.manage { flex: none; color: var(--accent); margin: 3px 6px 6px; }
  .skills-trigger {
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
    gap: 5px;
    block-size: 28px;
    padding: 0 9px;
    border: 1px solid transparent;
    border-radius: 999px;
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
    white-space: nowrap;
  }
  .skills-trigger:hover:not(:disabled) { background: color-mix(in srgb, var(--ink) 7%, var(--surface)); }
  .skills-trigger[aria-expanded="true"] { background: var(--selection); }
  .skills-trigger:disabled { color: var(--quiet); }

  .skills-sheet {
    position: fixed;
    inset: auto;
    margin: 0;
    display: flex;
    flex-direction: column;
    max-inline-size: calc(100vw - 16px);
    max-block-size: min(420px, calc(100vh - 16px));
    overflow: hidden;
    color: var(--ink);
    background: var(--elevated);
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
    direction: ltr;
    user-select: none;
    -webkit-user-select: none;
  }
  header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 10px 10px 6px 14px;
  }
  h2 { margin: 0; font-size: var(--fs-13); font-weight: 600; }
  .quick { display: flex; gap: 2px; flex: none; }
  .subhead {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 0 10px 6px 14px;
  }
  .hint { margin: 0; color: var(--muted); font-size: var(--fs-12); line-height: 1.35; }
  .modes {
    display: inline-flex;
    padding: 2px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--surface);
  }
  .mode {
    block-size: 22px;
    min-block-size: 0;
    padding: 0 10px;
    border: 0;
    border-radius: 999px;
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .mode:hover { color: var(--ink); }
  .mode[aria-checked="true"] { background: var(--selection); color: var(--ink); }
  .readonly .static { color: var(--muted); }
  .readonly .static .name { color: var(--muted); }
  .search {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0 10px 6px;
    padding: 0 8px;
    border: 1px solid var(--line);
    border-radius: var(--r-chip);
    color: var(--quiet);
  }
  .search:focus-within { border-color: color-mix(in srgb, var(--ink) 28%, transparent); }
  .search input {
    flex: 1;
    min-inline-size: 0;
    block-size: 28px;
    border: 0;
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    outline: none;
  }
  ul {
    flex: 1 1 auto;
    min-block-size: 0;
    margin: 0;
    padding: 2px 6px 8px;
    list-style: none;
    overflow-y: auto;
    overflow-x: hidden;
    overscroll-behavior: contain;
  }
  li { flex: none; }
  .row {
    display: flex;
    flex: none;
    align-items: flex-start;
    justify-content: flex-start;
    gap: 8px;
    inline-size: 100%;
    min-inline-size: 0;
    min-block-size: 0;
    padding: 7px 8px;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: inherit;
    text-align: start;
    white-space: normal;
    box-sizing: border-box;
  }
  .row:hover, .row:focus-visible { background: var(--hover); outline: none; }
  .row.off .name, .row.off .description { color: var(--muted); }
  .check {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
    inline-size: 16px;
    block-size: 16px;
    margin-block-start: 1px;
    border: 1px solid var(--line);
    border-radius: 4px;
    color: var(--accent);
  }
  .text { display: flex; flex-direction: column; flex: 1 1 auto; gap: 2px; min-inline-size: 0; }
  .line { display: flex; align-items: baseline; justify-content: flex-start; gap: 8px; min-inline-size: 0; inline-size: 100%; }
  .name { font-size: var(--fs-13); font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .source { flex: none; color: var(--quiet); font-size: var(--fs-11); }
  .description {
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.35;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .empty { flex: none; margin: 0; padding: 8px 14px 14px; color: var(--muted); font-size: var(--fs-12); }
  .default-for {
    font-size: 11px;
    color: var(--muted);
    line-height: 1.3;
    white-space: normal;
    overflow-wrap: anywhere;
  }
</style>
