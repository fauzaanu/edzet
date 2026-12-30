<script lang="ts">
  import { onDestroy } from 'svelte'

  let {
    label,
    ratio,
    pairSum = 1,
    order,
    onresize,
    onreset,
  }: {
    label: string
    /** Current share (0..1) of the pane immediately above this splitter. */
    ratio: number
    /** Combined share of the two adjacent panes separated by this splitter (1 for a 2-pane split). */
    pairSum?: number
    /** Optional CSS flex order when panes use explicit ordering. */
    order?: number
    onresize: (nextFirstRatio: number, persist: boolean) => void
    onreset: () => void
  } = $props()

  let wrapEl: HTMLDivElement | undefined
  let dragging = $state(false)
  let drag: { pointerId: number; startY: number; startRatio: number; containerHeight: number; handleEl: HTMLElement } | undefined
  let rafId = 0
  let pendingRatio: number | undefined

  function flush(persist: boolean) {
    if (rafId) {
      cancelAnimationFrame(rafId)
      rafId = 0
    }
    if (pendingRatio === undefined) return
    const next = pendingRatio
    pendingRatio = undefined
    onresize(next, persist)
  }

  function startDrag(event: PointerEvent) {
    if (event.button !== 0 || !(event.currentTarget instanceof HTMLElement)) return
    const container = wrapEl?.parentElement
    const containerHeight = container ? container.getBoundingClientRect().height : 0
    if (containerHeight <= 0) return
    drag = {
      pointerId: event.pointerId,
      startY: event.clientY,
      startRatio: ratio,
      containerHeight,
      handleEl: event.currentTarget,
    }
    dragging = true
    event.currentTarget.setPointerCapture?.(event.pointerId)
    event.preventDefault()
  }

  function moveDrag(event: PointerEvent) {
    if (!drag || event.pointerId !== drag.pointerId) return
    const delta = (event.clientY - drag.startY) / drag.containerHeight
    pendingRatio = drag.startRatio + delta
    if (!rafId) {
      rafId = requestAnimationFrame(() => {
        rafId = 0
        if (pendingRatio === undefined) return
        const next = pendingRatio
        pendingRatio = undefined
        onresize(next, false)
      })
    }
  }

  function endDrag(event: PointerEvent) {
    if (!drag || event.pointerId !== drag.pointerId) return
    const active = drag
    drag = undefined
    dragging = false
    if (active.handleEl.hasPointerCapture?.(active.pointerId)) {
      active.handleEl.releasePointerCapture(active.pointerId)
    }
    if (pendingRatio !== undefined) {
      flush(true)
    } else {
      onresize(ratio, true)
    }
  }

  function handleKeydown(event: KeyboardEvent) {
    const step = event.shiftKey ? 0.01 : 0.05
    if (event.key === 'ArrowUp') {
      event.preventDefault()
      onresize(ratio - step, true)
    } else if (event.key === 'ArrowDown') {
      event.preventDefault()
      onresize(ratio + step, true)
    } else if (event.key === 'Home') {
      event.preventDefault()
      onresize(pairSum * 0.2, true)
    } else if (event.key === 'End') {
      event.preventDefault()
      onresize(pairSum * 0.8, true)
    }
  }

  onDestroy(() => {
    if (rafId) cancelAnimationFrame(rafId)
  })
</script>

<div class="row-splitter-wrap" bind:this={wrapEl} style:order={order}>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (WAI-ARIA Window Splitter separator.) -->
  <div
    class="row-splitter"
    class:dragging
    role="separator"
    tabindex="0"
    aria-orientation="horizontal"
    aria-label={label}
    aria-valuemin={20}
    aria-valuemax={80}
    aria-valuenow={Math.round((ratio / Math.max(pairSum, 0.01)) * 100)}
    title="Drag to resize · Double-click to reset"
    onpointerdown={startDrag}
    onpointermove={moveDrag}
    onpointerup={endDrag}
    onpointercancel={endDrag}
    onlostpointercapture={endDrag}
    ondblclick={onreset}
    onkeydown={handleKeydown}
  ></div>
</div>

<style>
  .row-splitter-wrap {
    position: relative;
    flex: none;
    inline-size: 100%;
    block-size: 0;
    z-index: var(--z-chat);
  }
  .row-splitter {
    position: absolute;
    inset-inline: 0;
    inset-block-start: -5px;
    block-size: 9px;
    display: grid;
    place-items: center;
    cursor: row-resize;
    touch-action: none;
  }
  .row-splitter:focus,
  .row-splitter:focus-visible {
    outline: none;
  }
  .row-splitter::after {
    content: '';
    inline-size: 100%;
    block-size: 3px;
    background: transparent;
    transition: background-color 120ms var(--ease, ease-out);
  }
  .row-splitter:hover::after {
    background: var(--field-line);
  }
  .row-splitter:is(:active, :focus-visible, .dragging)::after {
    background: var(--muted);
  }
  @media (prefers-reduced-motion: reduce) {
    .row-splitter::after { transition: none; }
  }
  @media print {
    .row-splitter-wrap { display: none; }
  }
</style>
