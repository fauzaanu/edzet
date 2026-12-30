<script lang="ts">
  import { BookOpen, Download, FileText, Folder, History, MessageSquare, PanelTop, SlidersHorizontal } from '@lucide/svelte'
  import { Button, IconButton, PanelHeader, SegmentedControl, Select } from '$lib/ui'
  import { choices, type Page } from '../catalog'
  import { dhivehi } from '../hosts.svelte'

  let { rtl, navigate }: { rtl: boolean; navigate: (page: Page) => void } = $props()
  let direction = $state('Auto')
  let mode = $state('Editing')
  let pages = $state(true)
  let left = $state('Projects')
  let right = $state('Chat')
  let tools = $state(false)
  const rails = [
    [{ label: 'Projects', icon: Folder }, { label: 'History', icon: History }],
    [{ label: 'Chat', icon: MessageSquare }, { label: 'Citations', icon: BookOpen }],
  ]
</script>

{#snippet rail(index: number)}
  <div class="rail">
    {#each rails[index] as item}
      {@const active = (index ? right : left) === item.label}
      <IconButton label={item.label} aria-pressed={active} onclick={() => {
        const next = active ? '' : item.label
        if (index) right = next
        else left = next
      }}><item.icon size={17} /></IconButton>
    {/each}
  </div>
{/snippet}
<PanelHeader title="Field notes"><FileText size={16} /></PanelHeader>
<div class="workspace">
  {@render rail(0)}
  <div class="sheet" class:pages dir={direction === 'RTL' ? 'rtl' : direction === 'LTR' ? 'ltr' : 'auto'}>
    <h3>{mode === 'Source' ? '## ' : ''}The morning crossing</h3>
    <p>We left before the first ferry, just as the tide began to turn.</p>
    {#if rtl}<p lang="dv">{dhivehi}</p>{/if}
  </div>
  {@render rail(1)}
</div>
{#if tools}
  <div class="tools">
    <Button size="sm" onclick={() => navigate('RevisionHistory')}>History</Button>
    <Button size="sm" onclick={() => navigate('CitationsPanel')}>Citations</Button>
  </div>
{/if}
<footer>
  <Select label="View" options={choices(['Editing', 'Reading', 'Source'])} bind:value={mode} />
  <Button size="sm" variant="ghost" aria-pressed={pages} onclick={() => pages = !pages}><PanelTop size={14} />Page mode</Button>
  <Button size="sm" variant="ghost" aria-expanded={tools} onclick={() => tools = !tools}><SlidersHorizontal size={14} />Document tools</Button>
  <Button size="sm" variant="ghost" onclick={() => navigate('ExportAndAppearance')}><Download size={14} />Export</Button>
  <span>122 words</span>
  <SegmentedControl label="Document direction" options={choices(['Auto', 'RTL', 'LTR'])} value={direction} onchange={id => direction = id} />
</footer>

<style>
  .workspace { display: flex; background: var(--frame); }
  .rail { display: flex; flex-direction: column; background: var(--chrome); }
  .rail :global(button.icon) { inline-size: var(--h-workspace-header); block-size: var(--h-workspace-header); border-radius: 0; }
  .rail :global(button[aria-pressed="true"]) { color: var(--rail-active-ink); background: var(--rail-active-bg); }
  .sheet { flex: 1; min-block-size: 13rem; background: var(--paper); padding: var(--space-section); }
  .pages { margin: var(--ui-spacing); box-shadow: var(--paper-shadow); }
  h3 { font-size: var(--fs-16); }
  p { margin-block: var(--ui-spacing); }
  .tools, footer { display: flex; align-items: center; gap: var(--space-tight); flex-wrap: wrap; padding: var(--ui-spacing); border-block-start: 1px solid var(--line); }
  footer :global(select) { inline-size: auto; }
  span { margin-inline: auto var(--ui-spacing); color: var(--muted); }
</style>
