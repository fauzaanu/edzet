<script lang="ts">
  import { Tooltip as BitsTooltip } from 'bits-ui'
  import { Copy, FileText, Plus, Star } from '@lucide/svelte'
  import { Badge, Banner, Button, DropdownMenu, EmptyState, IconButton, Input, ListRow, Modal, PanelHeader,
    Popover, ScrollArea, SearchInput, Section, SegmentedControl, Select, Switch, Tabs, Textarea, Tooltip } from '../src/lib/ui'
  import ImportNotice from '../src/lib/components/ImportNotice.svelte'
  import ChatOptionsModal from '../src/lib/components/ChatOptionsModal.svelte'
  import MoreOptions from '../src/lib/popovers/MoreOptions.svelte'
  import { plugins } from '../src/lib/plugins/runtime.svelte'
  import { layout } from '../src/lib/stores/layout.svelte'
  import { accentPalette } from '../src/lib/accent'
  import { semanticCssValues } from '../src/lib/appearance/tokens'
  import type { SkillMode, SkillSelection } from '../src/lib/ai/skillsManager'

  const params = new URLSearchParams(location.search)
  const rtl = params.has('rtl')
  const dir = rtl ? 'rtl' : 'ltr'
  const title = rtl ? 'ދިވެހި ލިޔުން' : 'Island field notes'
  const accent = accentPalette(rtl ? '#00878c' : '#1a73e8')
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
        <Popover label="More tools" width="20rem">
          {#snippet trigger()}More tools{/snippet}
          {#snippet children(close)}<MoreOptions outline onselect={close} onclose={close} />{/snippet}
        </Popover>
      </PanelHeader>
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
          <Input id="document-title" value={title} />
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
