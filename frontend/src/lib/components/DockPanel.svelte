<script lang="ts">
  import { ArrowLeftToLine, ArrowRightToLine, X } from '@lucide/svelte'
  import { tick, type Snippet } from 'svelte'
  import { t } from '../i18n.svelte'
  import { isPluginPanel, layout, maxPanelWidth, minPanelWidth, panelLabels, type DockSide, type PanelId } from '../stores/layout.svelte'

  let { id, side, width, label, heading, lead, ondrag, ondragend, children }: {
    id: PanelId
    side: DockSide
    width: number
    /** The title of a plugin panel. Built-in panels use their translated name. */
    label?: string
    /** Replaces the eyebrow title with a control, such as the Files vault switcher. The aside keeps the title as its name. */
    heading?: Snippet
    /** Sits above the header at the very top of the full-height dock, such as the Files sidebar's mode switch. */
    lead?: Snippet
    ondrag: (id: PanelId, event: DragEvent) => void
    ondragend: () => void
    children: Snippet
  } = $props()

  const title = $derived(label ?? (isPluginPanel(id) ? '' : t(panelLabels[id])))
  const contentId = $props.id()
  let resizing: { pointer: number; x: number; width: number } | undefined
  let leftButton: HTMLButtonElement
  let rightButton: HTMLButtonElement
  const sign = $derived(side === 'left' ? 1 : -1)

  function startResize(event: PointerEvent) {
    if (event.button !== 0 || !(event.currentTarget instanceof HTMLElement)) return
    resizing = { pointer: event.pointerId, x: event.clientX, width }
    event.currentTarget.setPointerCapture(event.pointerId)
  }

  function resize(event: PointerEvent) {
    if (resizing?.pointer !== event.pointerId) return
    layout.resize(id, resizing.width + sign * (event.clientX - resizing.x), false)
  }

  function finishResize(event: PointerEvent) {
    if (resizing?.pointer !== event.pointerId) return
    resizing = undefined
    layout.persist()
  }

  async function move(next: DockSide) {
    layout.dock(id, next)
    await tick()
    const button = (next === 'left' ? rightButton : leftButton)
    button.focus()
  }

  async function closePanel() {
    layout.show(id, false)
    await tick()
    // Files reopens from its button in the top bar; the outline and plugin panels from the More menu.
    const toggle = document.getElementById(`${id}-toggle`)
      ?? document.querySelector<HTMLElement>('.masthead-actions > .masthead-group:last-of-type > button:last-of-type')
    toggle?.focus({ preventScroll: true })
  }

  function resizeKey(event: KeyboardEvent) {
    const step = event.shiftKey ? 1 : 16
    const next = { ArrowLeft: width - sign * step, ArrowRight: width + sign * step,
      Home: minPanelWidth, End: maxPanelWidth }[event.key]
    if (next === undefined) return
    event.preventDefault()
    layout.resize(id, next)
  }
</script>

<aside class="dock-panel" class:has-lead={!!lead} aria-label={title} data-dock={id} data-side={side} style:width={width + 'px'}>
  {#if lead}<div class="dock-lead">{@render lead()}</div>{/if}
  <div class="dock-header" class:has-heading={!!heading} role="group" draggable="true" ondragstart={event => ondrag(id, event)} {ondragend}>
    {#if heading}{@render heading()}{:else}<span class="dock-title" dir="auto">{title}</span>{/if}
    <div class="dock-controls">
      <button class="ghost icon" type="button" disabled={side === 'left'} aria-label={t('dockLeft')} title={t('dockLeft')}
        bind:this={leftButton} onclick={() => void move('left')}><ArrowLeftToLine size={13} strokeWidth={1.75} /></button>
      <button class="ghost icon" type="button" disabled={side === 'right'} aria-label={t('dockRight')} title={t('dockRight')}
        bind:this={rightButton} onclick={() => void move('right')}><ArrowRightToLine size={13} strokeWidth={1.75} /></button>
      <!-- Files collapses from the always-visible button in its own heading. -->
      {#if id !== 'files'}
        <button class="ghost icon" type="button" aria-label={t('closePanel')} title={t('closePanel')}
          onclick={() => void closePanel()}><X size={14} strokeWidth={1.75} /></button>
      {/if}
    </div>
  </div>
  <div class="dock-content" id={contentId}>
    {@render children()}
  </div>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (The WAI-ARIA Window Splitter pattern uses a focusable separator.) -->
  <div class="resize" role="separator" tabindex="0" aria-orientation="vertical" aria-label={t('resizePanel') + ' · ' + title}
    aria-controls={contentId} aria-valuemin={minPanelWidth} aria-valuemax={maxPanelWidth} aria-valuenow={width}
    onkeydown={resizeKey} onpointerdown={startResize} onpointermove={resize}
    onpointerup={finishResize} onlostpointercapture={finishResize}></div>
</aside>

<style>
  /* A recessed, borderless dock: flat chrome separated from the desk by one hairline. */
  .dock-panel {
    position: relative;
    flex: none;
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    background: var(--chrome);
    border: 0;
    border-radius: 0;
    box-shadow: none;
  }
  .dock-panel[data-side="left"] { border-inline-end: 1px solid var(--line); }
  .dock-panel[data-side="right"] { border-inline-start: 1px solid var(--line); }
  /* The lead row matches the 44px top bar beside it, so both sidebars meet the window top cleanly. */
  .dock-lead {
    flex: none;
    display: flex;
    align-items: center;
    min-block-size: 44px;
    padding: 0 8px;
    border-block-end: 1px solid var(--line);
  }
  .dock-header {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
    min-block-size: 38px;
    padding-block: 5px;
    padding-inline: 14px 8px;
    color: var(--quiet);
    cursor: grab;
    user-select: none;
  }
  .dock-header:active { cursor: grabbing; }
  /* Docks without a lead row meet the window top with a 44px header, level with the top bar and chat. */
  .dock-panel:not(.has-lead) .dock-header { min-block-size: 44px; padding-block: 0; border-block-end: 1px solid var(--line); }
  /* A heading control brings its own 6px inset, so its text lines up with the rows below. */
  .dock-header.has-heading { padding-inline-start: 8px; }
  .dock-header.has-heading :global(button) { cursor: default; }
  /* The one tracked eyebrow style the design system allows, at the top of a dock. */
  .dock-title {
    flex: 1;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-11, 11px);
    font-weight: 600;
    letter-spacing: .04em;
    text-transform: uppercase;
  }
  .dock-controls button {
    inline-size: var(--h-compact);
    min-block-size: var(--h-compact);
    padding: 0;
    border-radius: var(--r-chip, 6px);
    background: transparent;
    color: var(--quiet);
  }
  .dock-controls button:hover:not(:disabled) { background: var(--hover); color: var(--ink); }
  .dock-controls { display: flex; flex: none; gap: 2px; }
  .dock-controls button:disabled { display: none; }
  @media (hover: hover) {
    .dock-controls { opacity: .55; transition: opacity 120ms var(--ease, ease-out); }
    .dock-header:is(:hover, :focus-within) .dock-controls { opacity: 1; }
  }
  .dock-content { flex: 1; min-block-size: 0; overflow: auto; padding: 0 6px 6px; display: flex; flex-direction: column; }
  /* Files owns its full-bleed rows and footer; other docks keep the 6px gutter. */
  .dock-panel[data-dock="files"] .dock-content { padding: 0; }
  .resize {
    position: absolute;
    z-index: 1;
    inset-block: 0;
    inline-size: 9px;
    display: grid;
    place-items: center;
    cursor: col-resize;
    touch-action: none;
  }
  [data-side="left"] .resize { inset-inline-end: -5px; }
  [data-side="right"] .resize { inset-inline-start: -5px; }
  /* The separator shows a slim bar, never a focus outline box. */
  .resize:focus, .resize:focus-visible { outline: none; }
  .resize::after {
    content: '';
    inline-size: 3px;
    block-size: 100%;
    background: transparent;
    transition: background-color 120ms var(--ease, ease-out);
  }
  .resize:hover::after { background: color-mix(in srgb, var(--accent-solid) 40%, var(--line)); }
  .resize:is(:active, :focus-visible)::after { background: var(--accent-solid); }
  @media (prefers-reduced-motion: reduce) {
    .resize::after, .dock-controls { transition: none; }
  }
</style>
