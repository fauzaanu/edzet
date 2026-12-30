<script lang="ts">
  import { ArrowUpRight, Braces, CodeXml, FilePenLine, Smartphone } from '@lucide/svelte'
  import { Button, Modal } from '$lib/ui'
  import { blockSpec, native, type Page } from '../catalog'

  let { page }: { page: Page } = $props()
  // Lazy source snapshots work offline, including in a build hosted in a subdirectory.
  const files = import.meta.glob<string>([
    '../../src/lib/ui/*.svelte', '../../src/lib/components/{Modal,Popover,ChatOptionsModal,UsagePanel,ControlsPanel,DocumentTree,CitationsPanel,AppearanceSection,Masthead,Status}.svelte',
    '../../src/app.css', '../../../design/controls/*.elyx', '../../../design/tokens/typography.elyx',
    '../../src/lib/{ai/{BottomChat,SubagentCard},popovers/{HistoryOptions,ExportOptions},browser/BrowserToolbar}.svelte',
    '../../../design/blocks/*.elyx',
    '../../../android/app/src/{debug,main}/java/com/edzet/remote/{StudioUi,StudioType,ComposerTools}.kt',
    '../../../android/app/src/{debug,main}/java/com/edzet/remote/ui/{UsageFooterView,ProjectWorkspaceCard,SubagentViews,BrowserChromeView,ReaderChromeViews,ChatKitViews,ShellNavViews,BottomSheetViews,SegmentedControl,StudioSwitch}.kt',
  ], { query: '?raw', import: 'default' })

  const block = $derived(blockSpec(page))
  const desktop = $derived(block?.desktop.map(path => 'frontend/src/lib/' + path + '.svelte')
    ?? [page === 'Typography' ? 'frontend/src/app.css'
      : 'frontend/src/lib/' + (['Modal', 'Popover'].includes(page) ? 'components/' : 'ui/') + page + '.svelte'])
  const designs = $derived(block
    ? (block.designs ?? [page]).map(name => 'design/blocks/' + name + '.elyx')
    : [page === 'Typography' ? 'design/tokens/typography.elyx' : 'design/controls/' + page + '.elyx'])
  const references = $derived([
    ...designs.map(path => ({ label: 'Elyx', icon: FilePenLine, path })),
    { label: 'Android', icon: Smartphone, path: native.get(page)?.androidSource },
    ...desktop.map(path => ({ label: 'Desktop', icon: CodeXml, path })),
  ])
  let source = $state('')
  export function showAndroid() {
    source = native.get(page)?.androidSource ?? ''
  }
  function read(path: string) {
    const key = path.startsWith('frontend/') ? path.replace('frontend/', '../../') : '../../../' + path
    return files[key]?.() ?? Promise.reject(new Error('Source unavailable'))
  }
</script>

<section>
  <h2><Braces size={16} />Source &amp; spec</h2>
  {#each references as item}
    <div class="reference">
      <span><item.icon size={14} />{item.label}</span>
      {#if item.path}
        {@const path = item.path}
        <Button variant="plain" onclick={() => source = path}><code>{path}</code><ArrowUpRight size={13} /></Button>
      {:else}
        <span>Desktop only</span>
      {/if}
    </div>
  {/each}
</section>
{#if source}
  <Modal title={source.split('/').at(-1)!} size="wide" onclose={() => source = ''}>
    <code>{source}</code>
    {#await read(source)}
      <p>Loading source…</p>
    {:then contents}
      <pre>{contents}</pre>
    {:catch}
      <p>Unable to load this source file.</p>
    {/await}
  </Modal>
{/if}

<style>
  section { padding: var(--space-section); background: var(--chrome); border-radius: var(--r-card); box-shadow: var(--raise-edge); }
  h2, span, .reference :global(button) { display: flex; align-items: center; gap: var(--ui-spacing); }
  h2 { font-size: var(--fs-13); margin-block-end: var(--ui-spacing); }
  .reference {
    display: grid; grid-template-columns: 7rem minmax(0, 1fr); align-items: start; gap: var(--ui-spacing);
    color: var(--muted); font-size: var(--fs-13); padding-block: var(--space-tight);
  }
  .reference :global(button) { color: var(--accent); cursor: pointer; justify-self: start; max-inline-size: 100%; }
  .reference :global(button:hover) { text-decoration: underline; }
  code, pre { overflow-wrap: anywhere; min-inline-size: 0; }
  pre { white-space: pre-wrap; font-size: var(--fs-12); }
  @media (max-width: 560px) { .reference { grid-template-columns: minmax(0, 1fr); gap: var(--space-tight); } }
</style>
