<script lang="ts">
  import { ArrowLeftToLine, ArrowRightToLine, GripHorizontal, X } from '@lucide/svelte'
  import { tick, type Snippet } from 'svelte'
  import { t, uiDirection } from '../i18n.svelte'
  import { isPluginPanel, layout, maxPanelWidth, minPanelWidth, panelLabels, type DockSide, type PanelId } from '../stores/layout.svelte'

  let { id, side, width, label, ondrag, ondragend, headerAction, children }: {
    id: PanelId
    side: DockSide
    width: number
    /** The title of a plugin panel. Built-in panels use their translated name. */
    label?: string
    ondrag: (id: PanelId, event: DragEvent) => void
    ondragend: () => void
    headerAction?: Snippet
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
    // Plugin panels have no masthead toggle. They reopen from the More menu.
    const toggle = document.getElementById(`${id}-toggle`) ?? document.querySelector<HTMLElement>('.masthead-actions > button:last-child')
    toggle?.focus()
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

<aside class="dock-panel" aria-label={title} data-dock={id} data-side={side} style:width={width + 'px'}
  dir={uiDirection}>
  <div class="dock-header" role="group" draggable="true" ondragstart={event => ondrag(id, event)} {ondragend}>
    <GripHorizontal size={15} aria-hidden="true" />
    <span dir="auto">{title}</span>
    {@render headerAction?.()}
    <button class="ghost icon" type="button" disabled={side === 'left'} aria-label={t('dockLeft')} title={t('dockLeft')}
      bind:this={leftButton} onclick={() => void move('left')}><ArrowLeftToLine size={14} /></button>
    <button class="ghost icon" type="button" disabled={side === 'right'} aria-label={t('dockRight')} title={t('dockRight')}
      bind:this={rightButton} onclick={() => void move('right')}><ArrowRightToLine size={14} /></button>
    <button class="ghost icon" type="button" aria-label={t('closePanel')} title={t('closePanel')}
      onclick={() => void closePanel()}><X size={15} /></button>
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
  .dock-panel {
    position: relative;
    flex: none;
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    background: var(--glass);
    border: 1px solid var(--bezel);
    border-radius: 8px;
    box-shadow: var(--sheen);
  }
  .dock-header {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px 6px;
    border-block-end: 1px solid var(--bezel);
    color: var(--muted);
    font-size: .875rem;
    cursor: grab;
    user-select: none;
  }
  .dock-header:active { cursor: grabbing; }
  .dock-header span { flex: 1; font-weight: 650; }
  .dock-header button { inline-size: 24px; min-block-size: 24px; }
  .dock-content { flex: 1; min-block-size: 0; overflow: auto; padding: 8px; }
  .resize {
    position: absolute;
    z-index: 1;
    inset-block: 4px;
    inline-size: 9px;
    display: grid;
    place-items: center;
    cursor: col-resize;
    touch-action: none;
  }
  [data-side="left"] .resize { right: -5px; }
  [data-side="right"] .resize { left: -5px; }
  .resize::after { content: ''; inline-size: 1px; block-size: 100%; background: var(--field-line); }
  .resize:is(:hover, :active, :focus-visible)::after { background: var(--accent); }
</style>
