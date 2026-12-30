<script lang="ts">
  import { IconButton, PanelFrame, PanelHeader, type Choice } from '../ui'
  import { ArrowLeftToLine, ArrowRightToLine, X } from '@lucide/svelte'
  import { onDestroy, tick, type Snippet } from 'svelte'
  import { t } from '../i18n.svelte'
  import { isFilePanelId, isPluginPanel, layout, maxPanelWidth, minPanelWidth, minToolWidth, panelLabels, type DockSide, type LeftSlotId, type PanelId } from '../stores/layout.svelte'
  import PanelLayoutMenu from './PanelLayoutMenu.svelte'

  let { id, side, width, label, heading, stacked = false, selfHeader = false, resizeId, layoutOptions, onlayoutaction, onclose, ondrag, ondragend, children }: {
    id: PanelId | 'tools'
    side: DockSide
    width: number
    /** The title of a plugin panel. Built-in panels use their translated name. */
    label?: string
    /** Replaces the eyebrow title with a control, such as the Files vault switcher. The aside keeps the title as its name. */
    heading?: Snippet
    /** When true, fills its vertical cell inside a stacked left column. */
    stacked?: boolean
    /** When true, the child component renders its own 44px chrome header and body. */
    selfHeader?: boolean
    /** Which dock id receives horizontal column width drags (defaults to id). */
    resizeId?: PanelId | 'tools'
    /** Accessible 2D layout menu options for this panel header. */
    layoutOptions?: readonly Choice<string>[]
    onlayoutaction?: (action: string) => void
    onclose?: () => void
    ondrag?: (id: LeftSlotId, event: DragEvent) => void
    ondragend?: () => void
    children: Snippet
  } = $props()

  const title = $derived(label ?? (id === 'tools' || isPluginPanel(id) || isFilePanelId(id) ? '' : t(panelLabels[id])))
  const activeResizeId = $derived(resizeId ?? id)
  const minimum = $derived(activeResizeId === 'tools' ? minToolWidth : minPanelWidth)
  const contentId = $props.id()
  let dockEl = $state<HTMLElement>()
  let resizing: { pointer: number; x: number; width: number } | undefined
  let resizeRaf = 0
  let pendingWidth: number | undefined
  let leftButton = $state<HTMLButtonElement>()
  let rightButton = $state<HTMLButtonElement>()
  const sign = $derived(side === 'left' ? 1 : -1)

  $effect(() => {
    if (id !== 'tools' || !dockEl || !ondrag) return
    const header = dockEl.querySelector<HTMLElement>(':scope > .tool-header')
    if (!header) return
    header.draggable = true
    const handleStart = (event: DragEvent) => ondrag('tools', event)
    const handleEnd = () => ondragend?.()
    header.addEventListener('dragstart', handleStart)
    header.addEventListener('dragend', handleEnd)
    return () => {
      header.draggable = false
      header.removeEventListener('dragstart', handleStart)
      header.removeEventListener('dragend', handleEnd)
    }
  })

  function flushResize() {
    resizeRaf = 0
    if (pendingWidth === undefined) return
    const next = pendingWidth
    pendingWidth = undefined
    layout.resize(activeResizeId, next, false)
  }

  function startResize(event: PointerEvent) {
    if (event.button !== 0 || !(event.currentTarget instanceof HTMLElement)) return
    resizing = { pointer: event.pointerId, x: event.clientX, width }
    event.currentTarget.setPointerCapture(event.pointerId)
  }

  function resize(event: PointerEvent) {
    if (resizing?.pointer !== event.pointerId) return
    pendingWidth = resizing.width + sign * (event.clientX - resizing.x)
    if (!resizeRaf) resizeRaf = requestAnimationFrame(flushResize)
  }

  function finishResize(event: PointerEvent) {
    if (resizing?.pointer !== event.pointerId) return
    if (resizeRaf) {
      cancelAnimationFrame(resizeRaf)
      flushResize()
    }
    resizing = undefined
    layout.persist()
  }

  onDestroy(() => {
    if (resizeRaf) cancelAnimationFrame(resizeRaf)
  })

  async function move(next: DockSide) {
    if (id === 'tools') return
    layout.dock(id, next)
    await tick()
    const button = (next === 'left' ? rightButton : leftButton)
    button?.focus()
  }

  async function closePanel() {
    if (id === 'tools') return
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
      Home: minimum, End: maxPanelWidth }[event.key]
    if (next === undefined) return
    event.preventDefault()
    layout.resize(activeResizeId, next)
  }
</script>

<aside bind:this={dockEl} class="dock-panel" class:stacked class:self-header={selfHeader} aria-label={title} id={id === 'tools' ? 'workspace-tool' : undefined}
  data-dock={id === 'tools' ? layout.tool : id} data-left-slot={id} data-side={id === 'tools' ? undefined : side} class:tools={id === 'tools'} style:width={stacked ? undefined : width + 'px'}>
  {#if selfHeader}
    <div class="dock-self" id={contentId}>
      {@render children()}
    </div>
  {:else}
  <PanelFrame />
  {#if id === 'tools'}
    <PanelHeader {title} class="tool-header">
      <IconButton label={'Close ' + title} onclick={onclose}><X size={15} /></IconButton>
      {#if layoutOptions?.length && onlayoutaction}
        <PanelLayoutMenu label="Tool panel layout" options={layoutOptions} onselect={onlayoutaction} class="tool-layout-btn" />
      {/if}
    </PanelHeader>
  {:else}
    <div class="dock-header" class:has-heading={!!heading} role="group" draggable="true" ondragstart={event => ondrag?.(id, event)} {ondragend}>
      {#if heading}{@render heading()}{:else}<span class="dock-title" dir="auto">{title}</span>{/if}
      {#if id !== 'files'}
        <div class="dock-controls">
          {#if layoutOptions?.length && onlayoutaction}
            <PanelLayoutMenu label="Panel layout" options={layoutOptions} onselect={onlayoutaction} />
          {/if}
          <IconButton disabled={side === 'left'} label={t('dockLeft')} title={t('dockLeft')}
            bind:ref={leftButton} onclick={() => void move('left')}><ArrowLeftToLine size={13} strokeWidth={1.75} /></IconButton>
          <IconButton disabled={side === 'right'} label={t('dockRight')} title={t('dockRight')}
            bind:ref={rightButton} onclick={() => void move('right')}><ArrowRightToLine size={13} strokeWidth={1.75} /></IconButton>
          <IconButton label={t('closePanel')} title={t('closePanel')}
            onclick={() => void closePanel()}><X size={14} strokeWidth={1.75} /></IconButton>
        </div>
      {/if}
    </div>
  {/if}
  <div class="dock-content" id={contentId}>
    {@render children()}
  </div>
  {/if}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (The WAI-ARIA Window Splitter pattern uses a focusable separator.) -->
  <div class="resize" role="separator" tabindex="0" aria-orientation="vertical" aria-label={t('resizePanel') + ' · ' + title}
    aria-controls={contentId} aria-valuemin={minimum} aria-valuemax={maxPanelWidth} aria-valuenow={width}
    onkeydown={resizeKey} onpointerdown={startResize} onpointermove={resize}
    onpointerup={finishResize} onpointercancel={finishResize} onlostpointercapture={finishResize}></div>
</aside>

<style>
  .dock-panel {
    position: relative;
    flex: none;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    min-block-size: 0;
    background: var(--chrome);
    border: 0;
    border-radius: 0;
    box-shadow: none;
  }
  .dock-panel.stacked {
    flex: 1 1 auto;
    inline-size: 100%;
    block-size: 100%;
  }
  .tools :global(.tool-header) {
    flex: none;
    flex-wrap: nowrap;
    block-size: var(--h-workspace-header);
    border-block-end: 1px solid var(--line);
    padding-inline: 14px 8px;
    gap: 2px;
    cursor: grab;
    user-select: none;
  }
  .tools :global(.tool-header:active) { cursor: grabbing; }
  .tools :global(.tool-header h2) { order: 0; font-size: var(--fs-14); }
  .tools :global(.tool-header .tool-layout-btn) {
    order: 1;
    inline-size: var(--h-compact);
    min-block-size: var(--h-compact);
    padding: 0;
    border-radius: var(--r-chip);
    color: var(--quiet);
  }
  .tools :global(.tool-header .tool-layout-btn:hover) { background: var(--hover); color: var(--ink); }
  .tools :global(.tool-header > button:not(.tool-layout-btn)) { order: 2; }
  .tools .dock-content { padding: 10px 10px 14px; }
  .tools[data-dock="appearance"] .dock-content { container: preferences / inline-size; background: var(--frame); }
  .tools[data-dock="export"] .dock-content > :global(*) { flex: none; }
  .dock-header {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
    min-inline-size: 0;
    min-block-size: var(--h-workspace-header);
    block-size: var(--h-workspace-header);
    border-block-end: 1px solid var(--line);
    padding-inline: 14px 8px;
    color: var(--quiet);
    cursor: grab;
    user-select: none;
  }
  .dock-header:active { cursor: grabbing; }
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
    font-size: var(--fs-11);
    font-weight: 600;
    letter-spacing: .04em;
    text-transform: uppercase;
  }
  .dock-controls :global(button) {
    inline-size: var(--h-compact);
    min-block-size: var(--h-compact);
    padding: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--quiet);
  }
  .dock-controls :global(button:hover:not(:disabled)) { background: var(--hover); color: var(--ink); }
  .dock-controls { display: flex; flex: none; gap: 2px; }
  .dock-controls :global(button:disabled) { display: none; }
  @media (hover: hover) {
    .dock-controls { opacity: .55; transition: opacity 120ms var(--ease, ease-out); }
    .dock-header:is(:hover, :focus-within) .dock-controls { opacity: 1; }
  }
  .dock-content { flex: 1; min-inline-size: 0; min-block-size: 0; overflow: auto; padding: 0 6px 6px; display: flex; flex-direction: column; }
  .dock-self { flex: 1 1 auto; min-inline-size: 0; min-block-size: 0; block-size: 100%; display: flex; flex-direction: column; }
  /* Files owns its full-bleed rows and footer; other docks keep the 6px gutter. */
  .dock-panel[data-dock="files"] .dock-content { padding: 0; }
  .resize {
    position: absolute;
    z-index: var(--z-sticky);
    inset-block: 0;
    inline-size: 9px;
    display: grid;
    place-items: center;
    cursor: col-resize;
    touch-action: none;
  }
  [data-dock="files"] .resize { z-index: var(--z-chat); }
  .tools .resize, [data-side="left"] .resize { inset-inline-end: -5px; }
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
  .resize:hover::after { background: var(--field-line); }
  .resize:is(:active, :focus-visible)::after { background: var(--muted); }
  @media (prefers-reduced-motion: reduce) {
    .resize::after, .dock-controls { transition: none; }
  }
</style>
