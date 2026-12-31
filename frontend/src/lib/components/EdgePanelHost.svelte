<script lang="ts">
  import { winTitleBarHeight } from '../core/winChrome'
  import { IconButton, PanelFrame, type Choice } from '../ui'
  import { X } from '@lucide/svelte'
  import { onDestroy, type Snippet } from 'svelte'
  import type { PluginIconComponent } from '../plugins/icons'
  import {
    isFilePanelId,
    MAX_EDGE_HOST_RATIO,
    MIN_EDGE_HOST_HEIGHT,
    type EdgeHostPanelId,
    type HorizontalHostZone,
  } from '../stores/layout.svelte'
  import ColSplitter from './ColSplitter.svelte'
  import PanelLayoutMenu from './PanelLayoutMenu.svelte'

  let {
    edge,
    panels,
    ratios,
    height,
    panelTitle,
    panelIcon,
    panelHeading,
    layoutOptions,
    onlayoutaction,
    onclose,
    ondragstart,
    ondragend,
    onheightresize,
    onheightreset,
    onsplitresize,
    onsplitreset,
    renderBody,
  }: {
    edge: HorizontalHostZone
    panels: readonly EdgeHostPanelId[]
    ratios: readonly number[]
    height: number
    panelTitle: (id: EdgeHostPanelId) => string
    panelIcon?: (id: EdgeHostPanelId) => PluginIconComponent | undefined
    panelHeading?: (id: EdgeHostPanelId) => Snippet | undefined
    layoutOptions: (id: EdgeHostPanelId) => readonly Choice<string>[]
    onlayoutaction: (id: EdgeHostPanelId, action: string) => void
    onclose: (id: EdgeHostPanelId) => void
    ondragstart?: (id: EdgeHostPanelId, event: DragEvent) => void
    ondragend?: () => void
    onheightresize: (height: number, persist: boolean) => void
    onheightreset: () => void
    onsplitresize: (dividerIndex: number, firstRatio: number, persist: boolean) => void
    onsplitreset: () => void
    renderBody: Snippet<[EdgeHostPanelId]>
  } = $props()

  let draggingHeight = $state(false)
  let heightDrag: { pointerId: number; startY: number; startHeight: number; handleEl: HTMLElement } | undefined
  let heightRaf = 0
  let pendingHeight: number | undefined

  const maxAllowedHeight = $derived(
    typeof window !== 'undefined' && window.innerHeight > 0
      ? Math.max(MIN_EDGE_HOST_HEIGHT, Math.round((window.innerHeight - winTitleBarHeight) * MAX_EDGE_HOST_RATIO))
      : 550,
  )

  function flushHeight(persist: boolean) {
    if (heightRaf) {
      cancelAnimationFrame(heightRaf)
      heightRaf = 0
    }
    if (pendingHeight === undefined) return
    const next = pendingHeight
    pendingHeight = undefined
    onheightresize(next, persist)
  }

  function startHeightDrag(event: PointerEvent) {
    if (event.button !== 0 || !(event.currentTarget instanceof HTMLElement)) return
    heightDrag = {
      pointerId: event.pointerId,
      startY: event.clientY,
      startHeight: height,
      handleEl: event.currentTarget,
    }
    draggingHeight = true
    event.currentTarget.setPointerCapture?.(event.pointerId)
    event.preventDefault()
  }

  function moveHeightDrag(event: PointerEvent) {
    if (!heightDrag || event.pointerId !== heightDrag.pointerId) return
    const delta = edge === 'bottom'
      ? heightDrag.startY - event.clientY
      : event.clientY - heightDrag.startY
    pendingHeight = heightDrag.startHeight + delta
    if (!heightRaf) {
      heightRaf = requestAnimationFrame(() => {
        heightRaf = 0
        if (pendingHeight === undefined) return
        const next = pendingHeight
        pendingHeight = undefined
        onheightresize(next, false)
      })
    }
  }

  function endHeightDrag(event: PointerEvent) {
    if (!heightDrag || event.pointerId !== heightDrag.pointerId) return
    const active = heightDrag
    heightDrag = undefined
    draggingHeight = false
    if (active.handleEl.hasPointerCapture?.(active.pointerId)) {
      active.handleEl.releasePointerCapture(active.pointerId)
    }
    if (pendingHeight !== undefined) {
      flushHeight(true)
    } else {
      onheightresize(height, true)
    }
  }

  function handleHeightKeydown(event: KeyboardEvent) {
    const step = event.shiftKey ? 1 : 16
    const growKey = edge === 'bottom' ? 'ArrowUp' : 'ArrowDown'
    const shrinkKey = edge === 'bottom' ? 'ArrowDown' : 'ArrowUp'
    if (event.key === growKey) {
      event.preventDefault()
      onheightresize(height + step, true)
    } else if (event.key === shrinkKey) {
      event.preventDefault()
      onheightresize(height - step, true)
    } else if (event.key === 'Home') {
      event.preventDefault()
      onheightresize(MIN_EDGE_HOST_HEIGHT, true)
    } else if (event.key === 'End') {
      event.preventDefault()
      onheightresize(maxAllowedHeight, true)
    }
  }

  onDestroy(() => {
    if (heightRaf) cancelAnimationFrame(heightRaf)
  })
</script>

{#if panels.length > 0}
  <section
    class="edge-host"
    class:bottom={edge === 'bottom'}
    class:top={edge === 'top'}
    class:resizing={draggingHeight}
    data-edge-host={edge}
    aria-label={edge === 'bottom' ? 'Bottom panel host' : 'Top panel host'}
    style:block-size={height + 'px'}
  >
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (WAI-ARIA Window Splitter separator.) -->
    <div
      class="edge-height-splitter"
      class:top-edge={edge === 'bottom'}
      class:bottom-edge={edge === 'top'}
      class:dragging={draggingHeight}
      role="separator"
      tabindex="0"
      aria-orientation="horizontal"
      aria-label={edge === 'bottom' ? 'Resize bottom panel host' : 'Resize top panel host'}
      aria-valuemin={MIN_EDGE_HOST_HEIGHT}
      aria-valuemax={maxAllowedHeight}
      aria-valuenow={height}
      title="Drag to resize · Double-click to reset"
      onpointerdown={startHeightDrag}
      onpointermove={moveHeightDrag}
      onpointerup={endHeightDrag}
      onpointercancel={endHeightDrag}
      onlostpointercapture={endHeightDrag}
      ondblclick={onheightreset}
      onkeydown={handleHeightKeydown}
    ></div>

    <div class="edge-host-row">
      {#each panels as id, index (id)}
        {#if index > 0}
          <ColSplitter
            label={`Resize panels in ${edge} host`}
            ratio={ratios[index - 1] ?? 0.5}
            pairSum={(ratios[index - 1] ?? 0.5) + (ratios[index] ?? 0.5)}
            onresize={(nextFirst, persist) => onsplitresize(index - 1, nextFirst, persist)}
            onreset={onsplitreset}
          />
        {/if}
        {@const selfHeader = id === 'chat' || id === 'browser' || isFilePanelId(id)}
        {@const heading = panelHeading?.(id)}
        {@const Icon = panelIcon?.(id)}
        {@const title = panelTitle(id)}
        {@const options = layoutOptions(id)}
        <div
          class="edge-host-cell"
          class:not-first={index > 0}
          class:self-header={selfHeader}
          data-edge-panel={id}
          data-edge-zone={edge}
          data-edge-index={index}
          style:flex={`${ratios[index] ?? 1} 1 0`}
        >
          <PanelFrame />
          {#if selfHeader}
            <div class="edge-panel-self">
              {@render renderBody(id)}
            </div>
          {:else}
            <!-- svelte-ignore a11y_no_static_element_interactions (Draggable brushed chrome header; keyboard users use PanelLayoutMenu.) -->
            <header
              class="edge-panel-header"
              class:has-heading={!!heading}
              class:draggable={!!ondragstart}
              draggable={!!ondragstart}
              ondragstart={event => ondragstart?.(id, event)}
              {ondragend}
            >
              {#if heading}
                {@render heading()}
              {:else}
                <div class="edge-panel-heading">
                  {#if Icon}<Icon size={14} strokeWidth={1.85} aria-hidden="true" />{/if}
                  <h2 dir="auto">{title}</h2>
                </div>
                <div class="edge-panel-actions">
                  {#if options.length > 0}
                    <PanelLayoutMenu label="Panel layout" {options} onselect={action => onlayoutaction(id, action)} />
                  {/if}
                  <IconButton size="sm" label={'Close ' + title} title={'Close ' + title} onclick={() => onclose(id)}>
                    <X size={14} strokeWidth={1.75} aria-hidden="true" />
                  </IconButton>
                </div>
              {/if}
            </header>
            <div
              class="edge-panel-body"
              class:flush={id === 'files'}
              class:tool-pad={id === 'history' || id === 'export' || id === 'appearance' || id === 'canvas-options' || id === 'plugin-menu'}
              class:appearance-bg={id === 'appearance'}
            >
              {@render renderBody(id)}
            </div>
          {/if}
        </div>
      {/each}
    </div>
  </section>
{/if}

<style>
  .edge-host {
    position: relative;
    flex: none;
    display: flex;
    flex-direction: column;
    inline-size: 100%;
    min-inline-size: 0;
    min-block-size: 180px;
    max-block-size: calc(55vh - var(--win-titlebar-h, 0px) * .55);
    background: var(--chrome);
    z-index: var(--z-dock);
  }
  .edge-host.bottom { margin-block-start: -1px; }
  .edge-host.top { margin-block-end: -1px; }

  .edge-height-splitter {
    position: absolute;
    inset-inline: 0;
    block-size: 9px;
    z-index: var(--z-rail);
    display: grid;
    place-items: center;
    cursor: row-resize;
    touch-action: none;
  }
  .edge-height-splitter.top-edge { inset-block-start: -5px; }
  .edge-height-splitter.bottom-edge { inset-block-end: -5px; }
  .edge-height-splitter:focus,
  .edge-height-splitter:focus-visible {
    outline: none;
  }
  .edge-height-splitter::after {
    content: '';
    inline-size: 100%;
    block-size: 3px;
    background: transparent;
    transition: background-color 120ms var(--ease, ease-out);
  }
  .edge-height-splitter:hover::after { background: var(--field-line); }
  .edge-height-splitter:is(:active, :focus-visible, .dragging)::after { background: var(--muted); }

  .edge-host-row {
    flex: 1 1 auto;
    display: flex;
    flex-direction: row;
    inline-size: 100%;
    block-size: 100%;
    min-inline-size: 0;
    min-block-size: 0;
    overflow: hidden;
  }

  .edge-host-cell {
    position: relative;
    display: flex;
    flex-direction: column;
    min-inline-size: 180px;
    min-block-size: 0;
    block-size: 100%;
    background: var(--chrome);
    overflow: hidden;
  }
  .edge-host-cell.not-first { margin-inline-start: -1px; }

  .edge-panel-self {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    min-block-size: 0;
    block-size: 100%;
  }

  .edge-panel-header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    block-size: var(--h-workspace-header);
    min-block-size: var(--h-workspace-header);
    padding-inline: 12px 8px;
    border-block-end: 1px solid var(--line);
    color: var(--ink);
    user-select: none;
  }
  .edge-panel-header.has-heading { padding-inline-start: 8px; }
  .edge-panel-header.draggable { cursor: grab; }
  .edge-panel-header.draggable:active { cursor: grabbing; }

  .edge-panel-heading {
    flex: 1;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 7px;
  }
  .edge-panel-heading :global(svg) { flex: none; color: var(--muted); }
  .edge-panel-heading h2 {
    margin: 0;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-14);
    font-weight: 600;
    letter-spacing: -.01em;
  }

  .edge-panel-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
  }
  .edge-panel-actions :global(button) {
    inline-size: var(--h-compact);
    min-block-size: var(--h-compact);
    padding: 0;
    border-radius: var(--r-chip);
    color: var(--muted);
  }
  .edge-panel-actions :global(button:hover) { background: var(--hover); color: var(--ink); }

  .edge-panel-body {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    overflow: auto;
    display: flex;
    flex-direction: column;
    padding: 0 6px 6px;
  }
  .edge-panel-body.flush { padding: 0; }
  .edge-panel-body.tool-pad { padding: 10px 10px 14px; }
  .edge-panel-body.appearance-bg { container: preferences / inline-size; background: var(--frame); }

  @media (prefers-reduced-motion: reduce) {
    .edge-height-splitter::after { transition: none; }
  }
  @media print {
    .edge-host { display: none; }
  }
</style>
