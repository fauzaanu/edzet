<script lang="ts">
  import { Button } from '../ui'
  // A compact tabbed toolbar, ribbon-inspired but never a ribbon wall: one
  // slim tab strip (with always-present controls at either end) over one
  // single-row strip of the active tab's controls. The strip never wraps; a
  // narrow canvas scrolls it sideways behind soft fade edges.
  import { onMount, type Snippet } from 'svelte'
  import { loadTab, saveTab, scrollEdges, tabStep, type ToolbarTab } from './toolbarTabs'

  let { label, tabs, storageKey, class: className = '', lead, trail, children }: {
    /** Names the toolbar, for example "Spreadsheet tools". */
    label: string
    tabs: ToolbarTab[]
    /** Remembers the last tab per toolbar. */
    storageKey: string
    class?: string
    /** Always-present controls before the tabs, such as Undo and Redo. */
    lead?: Snippet
    /** Always-present controls at the end of the tab strip, such as Present and Export. */
    trail?: Snippet
    children: Snippet<[string]>
  } = $props()

  const uid = $props.id()
  const ids = $derived(tabs.map(tab => tab.id))
  let chosen = $state<string | null>(null)
  const active = $derived(chosen && ids.includes(chosen) ? chosen : loadTab(storageKey, ids))
  const current = $derived(tabs.find(tab => tab.id === active) ?? tabs[0])
  let strip = $state<HTMLDivElement>()
  let tablist = $state<HTMLDivElement>()
  let edges = $state({ start: false, end: false })

  function select(id: string) {
    chosen = id
    saveTab(storageKey, id)
  }

  function keys(event: KeyboardEvent) {
    const next = tabStep(ids, active, event.key)
    if (!next) return
    event.preventDefault()
    select(next)
    tablist?.querySelector<HTMLElement>(`[data-tab="${CSS.escape(next)}"]`)?.focus()
  }

  function measure() {
    if (strip) edges = scrollEdges(strip.scrollLeft, strip.clientWidth, strip.scrollWidth)
  }

  /** A vertical mouse wheel scrolls the strip sideways when it overflows. */
  function wheel(event: WheelEvent) {
    if (!strip || strip.scrollWidth <= strip.clientWidth || Math.abs(event.deltaX) > Math.abs(event.deltaY)) return
    strip.scrollLeft += event.deltaY
    event.preventDefault()
  }

  onMount(() => {
    const observer = new ResizeObserver(measure)
    if (strip) {
      observer.observe(strip)
      if (strip.firstElementChild) observer.observe(strip.firstElementChild)
    }
    return () => observer.disconnect()
  })
  // A tab switch swaps the strip's controls; measure them again.
  $effect(() => {
    void active
    queueMicrotask(measure)
  })
</script>

<div class={'tabbed-toolbar ' + className}>
  <div class="tt-bar">
    {#if lead}<div class="tt-lead">{@render lead()}</div>{/if}
    <!-- svelte-ignore a11y_interactive_supports_focus (The tabs inside carry focus; the list handles their arrow keys.) -->
    <div class="tt-tabs" role="tablist" aria-label={label} bind:this={tablist} onkeydown={keys}>
      {#each tabs as tab (tab.id)}
        <Button variant="plain" class="tt-tab" role="tab" id={uid + '-tab-' + tab.id} data-tab={tab.id}
          aria-selected={tab.id === active} aria-controls={uid + '-panel'} tabindex={tab.id === active ? 0 : -1}
          title={tab.title ?? tab.label} onclick={() => select(tab.id)}>{tab.label}</Button>
      {/each}
    </div>
    {#if trail}<div class="tt-trail">{@render trail()}</div>{/if}
  </div>
  <div class="tt-panel" role="tabpanel" id={uid + '-panel'} aria-labelledby={uid + '-tab-' + active}>
    <div class="tt-strip" class:fade-start={edges.start} class:fade-end={edges.end} bind:this={strip}
      onscroll={measure} onwheel={wheel}>
      <div class="tt-row" role="toolbar" aria-label={(current?.label ?? '') + ' · ' + label}>
        {@render children(active)}
      </div>
    </div>
  </div>
</div>

<style>
  .tabbed-toolbar {
    flex: none;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    container-type: inline-size;
    container-name: tooltabs;
    border-block-end: 1px solid var(--line);
    background: var(--chrome);
  }
  /* Keep the tab list intact. If the window is exceptionally narrow the
     action group moves as a unit, leaving the active tab in view. */
  .tt-bar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 2px 6px;
    min-inline-size: 0;
    min-block-size: 36px;
    padding: 0 8px;
  }
  .tt-lead, .tt-trail { flex: none; display: flex; align-items: center; gap: 2px; }
  .tt-trail { margin-inline-start: auto; padding-block: 4px; }
  .tt-tabs { display: flex; flex: none; max-inline-size: 100%; align-items: stretch; align-self: stretch; gap: 2px; min-inline-size: 0; overflow-x: auto; scrollbar-width: none; }
  .tt-tabs::-webkit-scrollbar { display: none; }
  .tabbed-toolbar :global(.tt-tab) {
    position: relative;
    text-align: center;
    white-space: nowrap;
    flex: none;
    min-block-size: 34px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-chip) var(--r-chip) 0 0;
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-13);
    font-weight: 500;
  }
  .tabbed-toolbar :global(.tt-tab:hover) { background: var(--hover); color: var(--ink); }
  .tabbed-toolbar :global(.tt-tab[aria-selected='true']) { color: var(--ink); font-weight: 600; background: transparent; }
  .tabbed-toolbar :global(.tt-tab[aria-selected='true'])::after {
    content: '';
    position: absolute;
    inset-inline: 7px;
    inset-block-end: 0;
    block-size: 2px;
    border-radius: var(--r-mark) var(--r-mark) 0 0;
    background: var(--accent-solid);
  }
  .tabbed-toolbar :global(.tt-tab:active) { background: var(--pressed); }
  .tabbed-toolbar :global(.tt-tab:focus-visible) { background: var(--hover); outline-offset: -3px; }
  /* The active tab's controls: one row that never wraps. */
  .tt-panel { min-inline-size: 0; border-block-start: 1px solid var(--line); background: var(--paper); }
  .tt-strip {
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: none;
    overscroll-behavior-x: contain;
  }
  .tt-strip::-webkit-scrollbar { display: none; }
  .tt-strip.fade-end { mask-image: linear-gradient(to right, #000 calc(100% - 28px), transparent); }
  .tt-strip.fade-start { mask-image: linear-gradient(to right, transparent, #000 28px); }
  .tt-strip.fade-start.fade-end { mask-image: linear-gradient(to right, transparent, #000 28px, #000 calc(100% - 28px), transparent); }
  .tt-row {
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    gap: 2px;
    inline-size: max-content;
    min-inline-size: 100%;
    min-block-size: 36px;
    padding: 4px 8px;
    box-sizing: border-box;
  }
  /* One control grammar for every tab: compact 28px controls, muted until hovered or pressed.
     Popover contents keep their own menu styling. */
  .tabbed-toolbar :global(:is(.tt-row, .tt-lead, .tt-trail) button:not([popover] *)) {
    flex: none;
    min-block-size: var(--h-compact);
    padding: 2px 8px;
    border-radius: var(--r-control);
    font-size: var(--fs-13);
  }
  .tabbed-toolbar :global(:is(.tt-row, .tt-lead, .tt-trail) button.ghost:not([popover] *, .danger)) { color: var(--muted); }
  .tabbed-toolbar :global(:is(.tt-row, .tt-lead, .tt-trail) button.icon:not([popover] *)) { inline-size: var(--h-compact); padding: 0; }
  .tabbed-toolbar :global(:is(.tt-row, .tt-lead, .tt-trail) button.ghost:not([popover] *, :disabled):hover) { background: var(--pill); color: var(--ink); }
  .tabbed-toolbar :global(:is(.tt-row, .tt-lead, .tt-trail) button.ghost:not([popover] *):is([aria-pressed='true'], [aria-expanded='true'])) { background: var(--tree-active); color: var(--ink); }
  .tabbed-toolbar :global(:is(.tt-row, .tt-lead, .tt-trail) button.ghost:not([popover] *):disabled) { color: var(--quiet); }
  .tabbed-toolbar :global(:is(.tt-row, .tt-lead, .tt-trail) button.labelled:not([popover] *)) { display: inline-flex; align-items: center; gap: 6px; padding-inline: 8px 10px; }
  .tabbed-toolbar :global(:is(.tt-row, .tt-lead, .tt-trail) button.ghost:not([popover] *, :disabled):active) { background: var(--pressed); }
  .tabbed-toolbar :global(.tt-sep) { flex: none; inline-size: 1px; block-size: 18px; margin-inline: 5px; background: var(--bezel); }
  @container tooltabs (max-width: 760px) {
    .tt-bar { padding-inline: 6px; column-gap: 4px; }
    .tabbed-toolbar :global(.tt-tab) { padding-inline: 7px; }
    .tabbed-toolbar :global(.tt-sep) { margin-inline: 4px; }
    .tabbed-toolbar :global(:is(.tt-row, .tt-trail) button.labelled:not([popover] *)) { gap: 4px; padding-inline: 5px; }
  }
  /* Narrow canvases keep the icons; every control keeps its name in aria-label and title. */
  @container tooltabs (max-width: 675px) {
    .tt-trail :global(.secondary .tt-label) { display: none; }
  }
  @container tooltabs (max-width: 625px) {
    .tt-trail :global(.tt-label) { display: none; }
  }
  @container tooltabs (max-width: 515px) {
    .tt-row :global(.tt-label) { display: none; }
    .tt-bar { column-gap: 2px; padding-inline: 4px; }
    .tabbed-toolbar :global(.tt-tab) { padding-inline: 5px; font-size: var(--fs-12); }
    .tabbed-toolbar :global(.tt-sep) { margin-inline: 2px; }
  }
  @container tooltabs (max-width: 449px) {
    .tt-trail { max-inline-size: 100%; justify-content: center; flex-wrap: wrap; }
  }
  @media print { .tabbed-toolbar { display: none; } }
</style>
