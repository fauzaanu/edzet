<script lang="ts">
  import { Check, Search } from '@lucide/svelte'
  import { onMount, tick } from 'svelte'
  import { openSkills } from '../studioView'
  import { skillSourceLabel } from '../api/skills'
  import { allSkills, loadedSkills, noSkills, toggleSkill, type SkillMode, type SkillSelection } from '../ai/skillsManager'
  import { skillsManager } from '../stores/skillsManager.svelte'
  import Modal from './Modal.svelte'

  let {
    mode = 'manual',
    selection,
    subagentsEnabled = true,
    showSubagents = false,
    disabled = false,
    onskillschange,
    onskillmodechange,
    onsubagentschange,
    onclose,
  }: {
    mode?: SkillMode
    selection: SkillSelection | undefined
    subagentsEnabled?: boolean
    showSubagents?: boolean
    disabled?: boolean
    onskillschange: (next: SkillSelection) => void
    onskillmodechange: (next: SkillMode) => void
    onsubagentschange: (next: boolean) => void
    onclose: () => void
  } = $props()

  const modes: { id: SkillMode; label: string; title: string }[] = [
    { id: 'manual', label: 'Manual', title: 'Send only the checked skills' },
    { id: 'auto', label: 'Auto', title: 'Let the AI read enabled skills on demand' },
  ]

  const kindLabels: Record<string, string> = {
    presentation: 'presentations',
    spreadsheet: 'spreadsheets',
    note: 'documents',
    essay: 'essays',
    article: 'articles',
  }

  let query = $state('')
  let body = $state<HTMLDivElement>()

  const available = $derived(skillsManager.available)
  const auto = $derived(mode === 'auto')
  const loaded = $derived(new Set(loadedSkills(available, selection ?? [])))
  const shown = $derived.by(() => {
    const needle = query.trim().toLowerCase()
    if (!needle) return available
    return available.filter(skill => [skill.name, skill.description, skill.owner ?? '', skill.source]
      .some(text => text.toLowerCase().includes(needle)))
  })

  onMount(() => {
    skillsManager.start()
    void skillsManager.refresh()
  })

  function defaultForLabel(defaultFor?: string[] | null): string {
    if (!defaultFor?.length) return ''
    const labels = defaultFor.map(kind => kindLabels[kind] ?? kind)
    return `On by default for ${labels.join(', ')}`
  }

  function flip(name: string) {
    if (auto || disabled) return
    onskillschange(toggleSkill(selection ?? [], name, available))
  }

  function modeKey(event: KeyboardEvent, index: number) {
    let next = -1
    if (event.key === 'ArrowRight' || event.key === 'ArrowLeft') next = (index + 1) % modes.length
    else if (event.key === 'Home') next = 0
    else if (event.key === 'End') next = modes.length - 1
    if (next < 0) return
    event.preventDefault()
    event.stopPropagation()
    onskillmodechange(modes[next].id)
    void tick().then(() => body?.querySelectorAll<HTMLButtonElement>('[data-mode]')[next]?.focus())
  }

  function subagentKey(event: KeyboardEvent) {
    if (event.key !== 'ArrowRight' && event.key !== 'ArrowLeft') return
    event.preventDefault()
    event.stopPropagation()
    const next = !subagentsEnabled
    onsubagentschange(next)
    void tick().then(() => body?.querySelector<HTMLButtonElement>(`[data-subagent="${next ? 'on' : 'off'}"]`)?.focus())
  }
</script>

<Modal title="Chat options" {onclose}>
  <div class="options-body" bind:this={body} lang="en" dir="ltr">
    <section class="section" aria-labelledby="chat-options-skills">
      <div class="section-head">
        <h3 id="chat-options-skills">Skills</h3>
        <div class="segmented" role="radiogroup" aria-label="Skills mode">
          {#each modes as option, index (option.id)}
            <button type="button" class="seg" data-mode role="radio" aria-checked={mode === option.id}
              tabindex={mode === option.id ? 0 : -1} title={option.title} {disabled}
              onclick={() => onskillmodechange(option.id)} onkeydown={event => modeKey(event, index)}>{option.label}</button>
          {/each}
        </div>
      </div>

      <div class="subhead">
        <p class="hint">{auto ? 'AI reads enabled skills on demand.' : 'Only checked skills are sent. AI cannot read other skills.'}</p>
        {#if !auto}
          <div class="quick">
            <button type="button" class="ghost sm" title="Load every skill for this chat"
              disabled={disabled || !available.length} onclick={() => onskillschange(allSkills())}>All</button>
            <button type="button" class="ghost sm" title="Load no skills for this chat"
              disabled={disabled || !available.length} onclick={() => onskillschange(noSkills())}>None</button>
          </div>
        {/if}
      </div>

      {#if available.length > 5}
        <label class="search">
          <Search size={14} strokeWidth={2} aria-hidden="true" />
          <input type="search" placeholder="Filter skills" aria-label="Filter skills" bind:value={query} />
        </label>
      {/if}

      {#if !available.length}
        <p class="empty">No skills are enabled. Turn skills on in Plugins Studio or Settings.</p>
      {:else if !shown.length}
        <p class="empty">No skills match.</p>
      {:else if auto}
        <ul class="skills-list readonly" aria-label="Enabled skills the AI can read">
          {#each shown as skill (skill.name)}
            {@const defaultNote = defaultForLabel(skill.defaultFor)}
            <li class="row static">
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
        <ul class="skills-list" role="listbox" aria-multiselectable="true" aria-label="Skills loaded for this chat">
          {#each shown as skill (skill.name)}
            {@const on = loaded.has(skill.name)}
            {@const defaultNote = defaultForLabel(skill.defaultFor)}
            <li>
              <button type="button" class="row" role="option" aria-selected={on}
                class:off={!on} {disabled} onclick={() => flip(skill.name)}>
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
    </section>

    {#if showSubagents}
      <section class="section subagents" aria-labelledby="chat-options-subagents">
        <div class="subagents-row">
          <div class="subagents-copy">
            <h3 id="chat-options-subagents">Sub-agents</h3>
            <p class="hint">Allow this chat to delegate image generation, research, and reviews.</p>
          </div>
          <div class="segmented" role="radiogroup" aria-label="Sub-agents">
            <button type="button" class="seg" data-subagent="on" role="radio" aria-checked={subagentsEnabled}
              tabindex={subagentsEnabled ? 0 : -1} {disabled}
              onclick={() => onsubagentschange(true)} onkeydown={subagentKey}>On</button>
            <button type="button" class="seg" data-subagent="off" role="radio" aria-checked={!subagentsEnabled}
              tabindex={!subagentsEnabled ? 0 : -1} {disabled}
              onclick={() => onsubagentschange(false)} onkeydown={subagentKey}>Off</button>
          </div>
        </div>
      </section>
    {/if}
  </div>

  {#snippet footer()}
    <button type="button" class="ghost manage" onclick={() => { onclose(); void openSkills() }}>Manage &amp; Discover Skills</button>
    <button type="button" class="primary" onclick={onclose}>Done</button>
  {/snippet}
</Modal>

<style>
  button.manage { flex: none; color: var(--accent); margin: 3px 6px 6px; }
  .options-body {
    display: flex;
    flex-direction: column;
    gap: 16px;
    user-select: none;
    -webkit-user-select: none;
  }
  .section {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-inline-size: 0;
  }
  .section.subagents {
    padding-block-start: 16px;
    border-block-start: 1px solid var(--line);
  }
  .section-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  h3 {
    margin: 0;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
  }
  .subhead {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  .hint {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .quick {
    display: flex;
    gap: 2px;
    flex: none;
  }
  .segmented {
    display: inline-flex;
    flex: none;
    padding: 2px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--surface);
  }
  .seg {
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
  .seg:hover:not(:disabled) { color: var(--ink); }
  .seg[aria-checked="true"] { background: var(--selection); color: var(--ink); }

  .search {
    display: flex;
    align-items: center;
    gap: 6px;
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
    user-select: text;
    -webkit-user-select: text;
  }

  .skills-list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin: 0;
    padding: 2px 0;
    list-style: none;
    max-block-size: 16rem;
    overflow-y: auto;
    overflow-x: hidden;
  }
  .skills-list li { flex: none; }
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
  .row:hover:not(:disabled), .row:focus-visible { background: var(--hover); outline: none; }
  .row.off .name, .row.off .description { color: var(--muted); }
  .readonly .static { color: var(--muted); }
  .readonly .static .name { color: var(--muted); }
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
  .text {
    display: flex;
    flex-direction: column;
    flex: 1 1 auto;
    gap: 2px;
    min-inline-size: 0;
  }
  .line {
    display: flex;
    align-items: baseline;
    justify-content: flex-start;
    gap: 8px;
    min-inline-size: 0;
    inline-size: 100%;
  }
  .name {
    font-size: var(--fs-13);
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .source {
    flex: none;
    color: var(--quiet);
    font-size: var(--fs-11);
  }
  .default-for {
    font-size: 11px;
    color: var(--muted);
    line-height: 1.3;
    white-space: normal;
    overflow-wrap: anywhere;
  }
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
  .empty {
    margin: 0;
    padding: 6px 0;
    color: var(--muted);
    font-size: var(--fs-12);
  }

  .subagents-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
  }
  .subagents-copy {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-inline-size: 0;
  }
</style>
