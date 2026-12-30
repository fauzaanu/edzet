<script lang="ts">
  import { Tooltip as BitsTooltip } from 'bits-ui'
  import { Copy, FileText, Plus, Star } from '@lucide/svelte'
  import { Badge, Banner, Button, Checkbox, ColorInput, DropdownMenu, EmptyState, FileInput, IconButton, Input, ListRow, Modal, PanelHeader,
    Popover, Radio, ScrollArea, SearchInput, Section, SegmentedControl, Select, Slider, Switch, Tabs, Textarea, Tooltip } from '../src/lib/ui'
  import ImportNotice from '../src/lib/components/ImportNotice.svelte'
  import SubagentToggle from '../src/lib/ai/SubagentToggle.svelte'
  import SkillsManager from '../src/lib/components/SkillsManager.svelte'
  import ChatOptionsModal from '../src/lib/components/ChatOptionsModal.svelte'
  import ControlsPanel from '../src/lib/components/ControlsPanel.svelte'
  import { plugins } from '../src/lib/plugins/runtime.svelte'
  import { layout } from '../src/lib/stores/layout.svelte'
  import { accentPalette, defaultAccent } from '../src/lib/accent'
  import { semanticCssValues } from '../src/lib/appearance/tokens'
  import type { SkillMode, SkillSelection } from '../src/lib/ai/skillsManager'

  const params = new URLSearchParams(location.search)
  const rtl = params.has('rtl')
  const dir = rtl ? 'rtl' : 'ltr'
  const title = rtl ? 'ދިވެހި ލިޔުން' : 'Island field notes'
  const accent = accentPalette(rtl ? '#00878c' : defaultAccent)
  const views = [{ id: 'draft', label: 'Draft' }, { id: 'read', label: 'Reading' }]
  layout.register('plugin:notes:panel', 'left', true)
  plugins.panels = [{ key: 'notes:panel', pluginId: 'notes', render: () => {}, dockId: 'plugin:notes:panel', title, icon: 'Notebook' }]
  plugins.contextMenuItems = [{ key: 'notes:save', pluginId: 'notes', target: 'more', label: rtl ? 'ލިޔުން' : 'Save notes', icon: 'Copy', run: () => {} }]
  const actions = [{ id: 'save', label: 'Save a copy', title: 'Duplicate file' }, { id: 'print', label: 'Print', disabled: true }, { id: 'share', label: 'Share' }]
  const sources = ['user', 'vault', 'bundled', 'plugin', 'user', 'vault']
  const names = ['island-notes', 'copy-edit', 'citations', 'layout', 'language', 'summaries']
  const descriptions = [rtl ? 'ދިވެހި ބަހުން ލިޔެފައިވާ ލިޔުން ކިޔާލާށެވެ.' : 'Review a field note.', 'Review spelling and punctuation.',
    'Check references.', 'Prepare a document for print.', 'Identify language changes.', 'Summarize a chapter.']
  const skills = names.map((name, i) => ({ name, description: descriptions[i], source: sources[i], enabled: true,
    defaultFor: i ? [] : ['note'], owner: i === 3 ? 'studio' : '' }))
  Object.assign(window, { fixtureSkills: params.has('empty') ? [] : skills })
  if (params.has('custom')) {
    for (const [key, value] of Object.entries({ 'ui-scale': 110, 'ui-density': 110, 'ui-spacing': 10, 'ui-radius': 3, 'ui-font-size': 15 })) {
      for (const [prop, css] of Object.entries(semanticCssValues(key, value))) document.documentElement.style.setProperty(prop, css)
    }
  }

  let layers = $state(false)
  let modal = $state(false)
  let notice = $state(true)
  let pinned = $state(false)
  let mode = $state<SkillMode>('manual')
  let selection = $state<SkillSelection>(['island-notes'])
  let subagents = $state(true)
  let view = $state('draft')
  let tab = $state('draft')
  let result = $state('Ready')
  let copies = $state<number | null>(2)
  let text = $state(title)
  let include = $state(false)
  let mixed = $state(true)
  let format = $state('text')
  let opacity = $state(60)
  let color = $state('#00878c')
  let files = $state<FileList>()
  let fileInput = $state<HTMLInputElement>()
  let plain = $state<HTMLButtonElement>()
  let paper = $state('a4')
  let pages = $state(1)
</script>

{#snippet layerTriggers()}
  <div class="row clipped" {dir}>
    <DropdownMenu {dir} label="Nested menu" options={actions} onselect={id => result = id}>
      {#snippet trigger({ props })}<Button {...props}>Nested menu</Button>{/snippet}
    </DropdownMenu>
    <Tooltip label="Nested tip" text="Outside the clip">
      {#snippet trigger({ props })}<Button {...props}>Nested tip</Button>{/snippet}
    </Tooltip>
  </div>
{/snippet}

<BitsTooltip.Provider delayDuration={350}>
<div class="app" lang="en" dir="ltr" style:color-scheme={params.get('theme') ?? 'light'}
  style:--accent-light={accent.light} style:--accent-dark={accent.dark} style:--accent-fill={accent.fill}>
  <main>
    <article>
      <PanelHeader title="Edzet Design System">
        <Button onclick={() => layers = true}>Dialog layers</Button>
        <Popover label="Popover layers">
          {#snippet trigger()}Popover layers{/snippet}
          {#snippet children()}{@render layerTriggers()}{/snippet}
        </Popover>
        <Button onclick={() => modal = true}>Chat options</Button>
        <Popover label="Controls" width="20rem">
          {#snippet trigger()}Controls{/snippet}
          {#snippet children(close)}<ControlsPanel outline onselect={close} onclose={close} />{/snippet}
        </Popover>
      </PanelHeader>
      {#if params.has('skills')}
        <div class="row">
          <SkillsManager {selection} {mode} onchange={value => selection = value} onmodechange={value => mode = value} />
          <SubagentToggle enabled={subagents} onchange={value => subagents = value} />
        </div>
      {/if}
      {#if notice}<ImportNotice kind={params.get('kind') ?? 'document'} onclose={() => notice = false} />{/if}
      <div class="catalog" {dir}>
        <Section class="divided" title="Actions">
          <div class="row">
            <Button variant="primary"><Plus size={14} />New file</Button>
            <Button>Save</Button>
            <Button variant="ghost" disabled>Undo</Button>
            <Button variant="danger">Delete</Button>
          </div>
          <div class="row">
            <IconButton label="Copy"><Copy size={15} /></IconButton>
            <Tooltip label="Pin" text="Pin this document" onclick={() => pinned = !pinned}><Star size={16} /></Tooltip>
            <DropdownMenu {dir} label="File" options={actions} onselect={id => result = id} />
            <Badge tone="accent">{result}</Badge>
          </div>
        </Section>
        <Section class="divided" title="Fields">
          <label for="document-title">Document title</label>
          <Input id="document-title" bind:value={text} />
          <SearchInput label="Find a file" class="find" style="flex: 1" />
          <Select label="Default view" options={views} />
          <span id="notes-label">Notes</span>
          <Textarea aria-labelledby="notes-label" label="Fallback" rows={2} value={rtl ? descriptions[0] : 'Notes from the lagoon survey.'} />
        </Section>
        <Section class="divided" title="View">
          {#snippet actions()}<Switch id="pin-switch" label="Pinned" bind:checked={pinned} />{/snippet}
          <SegmentedControl label="Display" options={views} value={view} onchange={next => view = next} />
          <Tabs label="Preview" options={views} bind:value={tab}>
            {#snippet children(id)}
              {#if id === 'draft'}
                <ScrollArea label="Recent documents" limit="7rem">
                  {#each [title, 'ދިވެހި ބަސް', 'Working notes', 'Maps', 'Draft'] as name}
                    <ListRow><FileText size={15} /><bdi>{name}</bdi></ListRow>
                  {/each}
                </ScrollArea>
              {:else}
                <EmptyState message="No reading history" />
              {/if}
            {/snippet}
          </Tabs>
        </Section>
        <Section class="divided" title="Feedback">
          <div class="row">
            <Badge>Local</Badge><Badge tone="success">Saved</Badge>
            <Badge tone="warning">Unsaved</Badge><Badge tone="danger">Failed</Badge>
          </div>
          <Banner tone="accent"><bdi>{title}</bdi></Banner>
          <Banner tone="success">Saved on this device</Banner>
          <Banner tone="warning">Changes pending</Banner>
          <Banner tone="danger">File unavailable</Banner>
          <EmptyState message="No archived files" />
        </Section>
        <Section class="divided inputs" title="Export">
          <div class="row">
            <Checkbox id="include" bind:checked={include} bind:indeterminate={mixed} />
            <label for="include">Include notes</label>
            <Radio id="text" name="format" bind:group={format} value="text" />
            <label for="text">Text</label>
            <Radio id="html" name="format" bind:group={format} value="html" />
            <label for="html">HTML</label>
          </div>
          <div class="row">
            <ColorInput label="Paper color" bind:value={color} />
            <Slider label="Opacity" min={0} max={100} step={5} bind:value={opacity} />
            <output>{opacity}%</output>
          </div>
          <FileInput dir="ltr" label="Attachments" accept=".txt" multiple bind:files bind:ref={fileInput} />
          <div class="row">
            <Button variant="plain" bind:ref={plain} onclick={() => fileInput?.focus()}>Focus attachments</Button>
            <Button size="xs" onclick={() => plain?.focus()}>Back</Button>
          </div>
          <output data-test="export">{mixed ? 'Some notes' : include ? 'With notes' : 'Without notes'} · {format.toUpperCase()} · {color} · {files?.length ?? 0} attached</output>
        </Section>
        <Section class="divided" title="Print">
          <Input type="number" label="Copies" min={1} bind:value={copies} />
          <Input type="date" label="Print date" value="2026-12-30" />
          <Input type="datetime-local" label="Deadline" value="2026-12-30T09:00" />
          <Input type="url" label="Source" dir="auto" placeholder="Source URL" />
          <Select label="Paper" groups={[{ label: 'Standard', options: [{ id: 'a4', label: 'A4' }, { id: 'a5', label: 'A5' }] }]} bind:value={paper} />
          <Select label="Pages" dir="ltr" bind:value={pages}>
            <optgroup label="Print range">
              {#each [1, 2] as n}<option dir="auto" value={n}>{n} {n === 1 ? 'page' : 'pages'}</option>{/each}
            </optgroup>
          </Select>
          <output dir="ltr" data-test="print" data-copies={typeof copies} data-pages={typeof pages}>
            {copies == null ? 'Choose copies' : copies + ' copies'} · {paper.toUpperCase()} · {pages} {pages === 1 ? 'page' : 'pages'}
          </output>
        </Section>
      </div>
    </article>
  </main>
  {#if layers}
    <Modal title="Dialog layers" onclose={() => layers = false}>
      {@render layerTriggers()}
      <SegmentedControl label="Guarded" options={views} value="draft" onchange={() => {}} />
      <ScrollArea label="Short list">No overflow</ScrollArea>
    </Modal>
  {/if}
  {#if modal}
    <ChatOptionsModal {selection} {mode} showSubagents subagentsEnabled={subagents}
      onskillschange={value => selection = value} onskillmodechange={value => mode = value}
      onsubagentschange={value => subagents = value} onclose={() => modal = false} />
  {/if}
</div>
</BitsTooltip.Provider>

<style>
  main { overflow: auto; padding: var(--space-section); }
  article {
    max-inline-size: 60rem;
    margin-inline: auto;
    background: var(--paper);
    padding: var(--space-section);
    border-radius: var(--r-card);
    box-shadow: var(--paper-shadow);
    display: flex;
    flex-direction: column;
    gap: var(--space-section);
  }
  .catalog {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 24rem), 1fr));
    gap: var(--space-section);
    align-items: start;
  }
  .clipped { container-type: inline-size; overflow: hidden; }
  .row { display: flex; flex-wrap: wrap; gap: var(--ui-spacing); align-items: center; }
</style>
