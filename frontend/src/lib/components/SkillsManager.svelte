<script lang="ts">
  import { BookOpen, Check, Search } from '@lucide/svelte'
  import { onDestroy, onMount, tick } from 'svelte'
  import { skillSourceLabel } from '../api/skills'
  import { allSkills, loadedSkills, noSkills, toggleSkill, type SkillSelection } from '../ai/skillsManager'
  import { skillsManager } from '../stores/skillsManager.svelte'

  let { selection, disabled = false, onchange }: {
    selection: SkillSelection | undefined
    disabled?: boolean
    onchange: (next: SkillSelection) => void
  } = $props()

  const popoverId = `skills-manager-${Math.random().toString(36).slice(2, 9)}`
  let open = $state(false)
  let query = $state('')
  let active = $state(0)
  let trigger = $state<HTMLButtonElement>()
  let sheet = $state<HTMLDivElement>()
  let position = $state('')

  const available = $derived(skillsManager.available)
  const loaded = $derived(new Set(loadedSkills(available, selection)))
  const count = $derived(loaded.size)
  const label = $derived(available.length ? `Skills ${count}/${available.length}` : 'Skills')
  const triggerTitle = $derived(available.length
    ? `Chat skills: ${count} of ${available.length} loaded for this chat`
    : 'Chat skills: none enabled')
  const shown = $derived.by(() => {
    const needle = query.trim().toLowerCase()
    if (!needle) return available
    return available.filter(skill => [skill.name, skill.description, skill.owner ?? '', skill.source]
      .some(text => text.toLowerCase().includes(needle)))
  })

  onMount(() => skillsManager.start())
  onDestroy(() => { if (typeof window !== 'undefined') window.removeEventListener('pointerdown', outside, true) })

  function place() {
    if (!trigger) return
    const rect = trigger.getBoundingClientRect()
    const width = Math.min(360, window.innerWidth - 16)
    const left = Math.max(8, Math.min(rect.right - width, window.innerWidth - width - 8))
    position = `left:${left}px;bottom:${Math.max(8, window.innerHeight - rect.top + 6)}px;inline-size:${width}px`
  }

  async function toggle(next = !open) {
    if (next && disabled) return
    open = next
    if (open) {
      void skillsManager.refresh()
      query = ''
      active = 0
      place()
      window.addEventListener('pointerdown', outside, true)
      await tick()
      focusRow(0)
    } else {
      window.removeEventListener('pointerdown', outside, true)
    }
  }

  function close(returnFocus = true) {
    void toggle(false)
    if (returnFocus) trigger?.focus()
  }

  function outside(event: PointerEvent) {
    const target = event.target as Node
    if (sheet?.contains(target) || trigger?.contains(target)) return
    close(false)
  }

  function focusRow(index: number) {
    const rows = sheet?.querySelectorAll<HTMLButtonElement>('[data-skill-row]')
    if (!rows?.length) {
      sheet?.querySelector<HTMLElement>('input, button')?.focus()
      return
    }
    active = Math.max(0, Math.min(index, rows.length - 1))
    rows[active]?.focus()
  }

  function flip(name: string) {
    onchange(toggleSkill(selection, name, available))
  }

  function keydown(event: KeyboardEvent) {
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      close()
    } else if (event.key === 'ArrowDown') {
      event.preventDefault()
      focusRow(active + 1)
    } else if (event.key === 'ArrowUp') {
      event.preventDefault()
      focusRow(active - 1)
    }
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
  onclick={() => void toggle()}
>
  <BookOpen size={14} strokeWidth={2} aria-hidden="true" />
  <span>{label}</span>
</button>

{#if open}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div bind:this={sheet} id={popoverId} class="skills-sheet" role="dialog" aria-label="Chat skills" tabindex="-1"
    style={position} onkeydown={keydown}>
    <header>
      <h2>Chat Skills</h2>
      <div class="quick">
        <button type="button" class="ghost sm" title="Load every skill for this chat"
          disabled={!available.length} onclick={() => onchange(allSkills())}>All</button>
        <button type="button" class="ghost sm" title="Load no skills for this chat"
          disabled={!available.length} onclick={() => onchange(noSkills())}>None</button>
      </div>
    </header>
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
    {:else}
      <ul role="listbox" aria-multiselectable="true" aria-label="Skills loaded for this chat">
        {#each shown as skill, index (skill.name)}
          {@const on = loaded.has(skill.name)}
          <li>
            <button type="button" class="row" data-skill-row role="option" aria-selected={on}
              class:off={!on} tabindex={index === active ? 0 : -1}
              title={on ? `Unload ${skill.name} for this chat` : `Load ${skill.name} for this chat`}
              onfocus={() => { active = index }} onclick={() => flip(skill.name)}>
              <span class="check" aria-hidden="true">{#if on}<Check size={13} strokeWidth={2.6} />{/if}</span>
              <span class="text">
                <span class="line">
                  <span class="name" dir="auto">{skill.name}</span>
                  <span class="source">{skillSourceLabel(skill)}</span>
                </span>
                {#if skill.description}<span class="description" dir="auto">{skill.description}</span>{/if}
              </span>
            </button>
          </li>
        {/each}
      </ul>
    {/if}
  </div>
{/if}

<style>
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
    z-index: 60;
    display: grid;
    grid-template-rows: auto auto minmax(0, 1fr);
    max-inline-size: calc(100vw - 24px);
    max-block-size: min(420px, calc(100vh - 32px));
    overflow: hidden;
    color: var(--ink);
    background: var(--elevated);
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
    direction: ltr;
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 10px 10px 6px 14px;
  }
  h2 { margin: 0; font-size: var(--fs-13); font-weight: 600; }
  .quick { display: flex; gap: 2px; }
  .search {
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0 10px 6px;
    padding: 0 8px;
    border: 1px solid var(--line);
    border-radius: var(--r-chip);
    color: var(--quiet);
  }
  .search:focus-within { border-color: var(--accent); }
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
  ul { margin: 0; padding: 2px 6px 8px; list-style: none; overflow-y: auto; }
  .row {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    inline-size: 100%;
    padding: 7px 8px;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: inherit;
    text-align: start;
  }
  .row:hover, .row:focus-visible { background: color-mix(in srgb, var(--ink) 6%, transparent); }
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
  .text { display: grid; gap: 2px; min-inline-size: 0; }
  .line { display: flex; align-items: baseline; gap: 8px; min-inline-size: 0; }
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
  }
  .empty { margin: 0; padding: 8px 14px 14px; color: var(--muted); font-size: var(--fs-12); }
</style>
