<script lang="ts">
  import { onDestroy } from 'svelte'

  let {
    label,
    ratio,
    pairSum = 1,
    onresize,
    onreset,
  }: {
    label: string
    /** Current share (0..1) of the pane immediately before this splitter. */
    ratio: number
    /** Combined share of the two adjacent panes separated by this splitter. */
    pairSum?: number
    onresize: (nextFirstRatio: number, persist: boolean) => void
    onreset: () => void
  } = $props()

  let wrapEl: HTMLDivElement | undefined
  let dragging = $state(false)
  let drag: { pointerId: number; startX: number; startRatio: number; containerWidth: number; handleEl: HTMLElement } | undefined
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
    const containerWidth = container ? container.getBoundingClientRect().width : 0
    if (containerWidth <= 0) return
    drag = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startRatio: ratio,
      containerWidth,
      handleEl: event.currentTarget,
    }
    dragging = true
    event.currentTarget.setPointerCapture?.(event.pointerId)
    event.preventDefault()
  }

  function moveDrag(event: PointerEvent) {
    if (!drag || event.pointerId !== drag.pointerId) return
    const delta = (event.clientX - drag.startX) / drag.containerWidth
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
    if (event.key === 'ArrowLeft') {
      event.preventDefault()
      onresize(ratio - step, true)
    } else if (event.key === 'ArrowRight') {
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

<div class="col-splitter-wrap" bind:this={wrapEl}>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (WAI-ARIA Window Splitter separator.) -->
  <div
    class="col-splitter"
    class:dragging
    role="separator"
    tabindex="0"
    aria-orientation="vertical"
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
  .col-splitter-wrap {
    position: relative;
    flex: none;
    inline-size: 0;
    block-size: 100%;
    z-index: var(--z-chat);
  }
  .col-splitter {
    position: absolute;
    inset-block: 0;
    inset-inline-start: -5px;
    inline-size: 9px;
    display: grid;
    place-items: center;
    cursor: col-resize;
    touch-action: none;
  }
  .col-splitter:focus,
  .col-splitter:focus-visible {
    outline: none;
  }
  .col-splitter::after {
    content: '';
    inline-size: 3px;
    block-size: 100%;
    background: transparent;
    transition: background-color 120ms var(--ease, ease-out);
  }
  .col-splitter:hover::after {
    background: var(--field-line);
  }
  .col-splitter:is(:active, :focus-visible, .dragging)::after {
    background: var(--muted);
  }
  @media (prefers-reduced-motion: reduce) {
    .col-splitter::after { transition: none; }
  }
  @media print {
    .col-splitter-wrap { display: none; }
  }
</style>
