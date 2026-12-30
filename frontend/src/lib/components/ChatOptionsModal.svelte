<script lang="ts">
  import copy from '../ui/chatOptions.json'
  import { Check } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { openSkills } from '../studioView'
  import { skillSourceLabel } from '../api/skills'
  import SkillModeActions from './SkillModeActions.svelte'
  import { loadedSkills, toggleSkill, type SkillMode, type SkillSelection } from '../ai/skillsManager'
  import { skillsManager } from '../stores/skillsManager.svelte'
  import { Badge, Button, EmptyState, ListRow, Modal, ScrollArea, SearchInput, Section, SegmentedControl } from '../ui'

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
    { id: 'manual', label: copy.manual, title: 'Send only the checked skills' },
    { id: 'auto', label: copy.auto, title: 'Let the AI read enabled skills on demand' },
  ]

  const kindLabels: Record<string, string> = {
    presentation: 'presentations',
    spreadsheet: 'spreadsheets',
    note: 'documents',
    essay: 'essays',
    article: 'articles',
  }

  let query = $state('')

  const available = $derived(skillsManager.available)
  const auto = $derived(mode === 'auto')
  const selected = $derived(selection === undefined ? [] : selection)
  const loaded = $derived(new Set(loadedSkills(available, selected)))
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
    onskillschange(toggleSkill(selected, name, available))
  }
</script>

<Modal title={copy.title} {onclose}>
  <div class="options-body" lang="en" dir="ltr">
    <Section title={copy.skills}>
      {#snippet actions()}
        <SegmentedControl label={copy.mode} options={modes} value={mode} {disabled} onchange={onskillmodechange} />
      {/snippet}

      <SkillModeActions {auto} disabled={disabled || !available.length} onchange={onskillschange} />

      {#if available.length > copy.filterThreshold}
        <SearchInput label={copy.filter} bind:value={query} />
      {/if}

      {#if !available.length}
        <EmptyState message={copy.empty} />
      {:else if !shown.length}
        <EmptyState message={copy.noMatch} />
      {:else}
        <ScrollArea label={auto ? 'Enabled skills the AI can read' : 'Skills loaded for this chat'} limit="16rem">
          <ul class="skills-list ui-row-stack">
            {#each shown as skill (skill.name)}
              {@const on = auto || loaded.has(skill.name)}
              {@const defaultNote = defaultForLabel(skill.defaultFor)}
              <li>
                <ListRow role="checkbox" aria-checked={on} disabled={auto || disabled} onclick={() => flip(skill.name)}>
                  <span class="check" aria-hidden="true">{#if on}<Check size={13} strokeWidth={2.6} />{/if}</span>
                  <span class="text">
                    <span class="line">
                      <span class="name" class:off={!on} dir="auto">{skill.name}</span>
                      <Badge class="wrap">{skillSourceLabel(skill)}</Badge>
                    </span>
                    {#if defaultNote}<span class="default-for">{defaultNote}</span>{/if}
                    {#if skill.description}<span class="description" dir="auto">{skill.description}</span>{/if}
                  </span>
                </ListRow>
              </li>
            {/each}
          </ul>
        </ScrollArea>
      {/if}
    </Section>

    {#if showSubagents}
      <Section title={copy.agents}>
        {#snippet actions()}
          <SegmentedControl label={copy.agents} options={[{ id: 'on', label: copy.on }, { id: 'off', label: copy.off }]}
            value={subagentsEnabled ? 'on' : 'off'} {disabled} onchange={value => onsubagentschange(value === 'on')} />
        {/snippet}
        <p class="hint">{copy.agentsHint}</p>
      </Section>
    {/if}
  </div>

  {#snippet footer()}
    <Button variant="ghost" onclick={() => { onclose(); void openSkills() }}>Manage &amp; Discover Skills</Button>
    <Button variant="primary" onclick={onclose}>{copy.done}</Button>
  {/snippet}
</Modal>

<style>
  .options-body { display: flex; flex-direction: column; gap: var(--space-section); }
  .hint {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .skills-list { margin: 0; padding: 0; list-style: none; }
  :global(.ui-row:disabled) .check { color: var(--muted); }
  .name.off { color: var(--muted); }
  .check {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
    inline-size: 16px;
    block-size: 16px;
    margin-block-start: 1px;
    border: 1px solid var(--line);
    border-radius: var(--r-paper);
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
    gap: var(--ui-spacing);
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
  .default-for {
    font-size: var(--fs-11);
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
</style>
