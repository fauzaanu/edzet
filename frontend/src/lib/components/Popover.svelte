<script lang="ts">
  import { untrack, type Snippet } from 'svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'

  let { label, title = label, triggerClass = 'ghost', disabled = false, width = '16rem', onopen, onclose, trigger, children }: {
    label: string
    title?: string
    triggerClass?: string
    disabled?: boolean
    width?: string
    onopen?: () => void
    onclose?: () => void
    trigger: Snippet
    children: Snippet<[close: () => void]>
  } = $props()

  const id = $props.id()
  let anchor: HTMLButtonElement
  let surface = $state<HTMLDivElement>()
  let open = $state(false)
  let pointerOpen = $state(false)

  export function openPopover(fromPointer = false) {
    if (disabled || open) return
    pointerOpen = fromPointer
    open = true
    onopen?.()
  }

  function close(restoreFocus = true) {
    if (!open) return
    open = false
    surface?.hidePopover()
    onclose?.()
    if (restoreFocus) anchor.focus({ preventScroll: true })
  }

  $effect(() => {
    if (!open || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    if (!surface) return
    const panel: HTMLDivElement = surface
    panel.showPopover()

    const rtl = getComputedStyle(anchor).direction === 'rtl'
    let raf = 0

    function position() {
      // Batch all DOM reads before any style writes to avoid forced synchronous reflow.
      const rect = anchor.getBoundingClientRect()
      const edge = 12
      const gap = 6
      const bottom = document.documentElement.clientHeight - edge
      const right = document.documentElement.clientWidth - edge
      if (rect.bottom <= 0 || rect.top >= bottom + edge || rect.right <= 0 || rect.left >= right + edge) {
        close(false)
        return
      }

      const rail = anchor.closest('.masthead.docked')
      const railBounds = rail?.getBoundingClientRect()
      const panelRect = panel.getBoundingClientRect()
      const scrollHeight = panel.scrollHeight
      const width = panelRect.width

      // Open rail menus toward the canvas, with a vertical fallback on narrow windows.
      if (rail && railBounds) {
        const left = rail.classList.contains('onRight') ? railBounds.left - gap - width : railBounds.right + gap
        if (left >= edge && left + width <= right) {
          const maxH = Math.max(0, bottom - edge)
          const height = Math.min(scrollHeight || panelRect.height, maxH)
          panel.style.maxHeight = maxH + 'px'
          panel.style.left = left + 'px'
          panel.style.top = Math.max(edge, Math.min(rect.top, bottom - height)) + 'px'
          return
        }
      }
      const below = bottom - rect.bottom - gap
      const above = rect.top - gap - edge
      const needed = scrollHeight + 2
      const placeAbove = needed > below && above > below
      const maxH = Math.max(0, placeAbove ? above : below)
      const height = Math.min(scrollHeight || panelRect.height, maxH)
      const left = rtl ? rect.right - width : rect.left
      const clampedLeft = Math.max(edge, Math.min(left, right - width))
      const top = placeAbove ? rect.top - gap - height : rect.bottom + gap
      const clampedTop = Math.max(edge, Math.min(top, bottom - height))

      panel.style.setProperty('--entry-y', placeAbove ? '2px' : '-2px')
      panel.style.maxHeight = maxH + 'px'
      panel.style.left = clampedLeft + 'px'
      panel.style.top = clampedTop + 'px'
    }

    function schedulePosition() {
      if (raf) return
      raf = requestAnimationFrame(() => {
        raf = 0
        position()
      })
    }

    function onScroll(event: Event) {
      if (event.target instanceof Node && panel.contains(event.target)) return
      schedulePosition()
    }

    function outside(event: Event) {
      const path = event.composedPath()
      if (path.includes(panel) || path.includes(anchor)) return
      close(event.type === 'pointerdown')
    }

    function escape(event: KeyboardEvent) {
      if (!open || event.key !== 'Escape' || event.isComposing) return
      event.preventDefault()
      event.stopPropagation()
      close()
    }

    position()
    const first = [...panel.querySelectorAll<HTMLElement>('button, input, select, textarea, [tabindex]')]
      .find(element => element.tabIndex >= 0 && !element.matches(':disabled') && element.getClientRects().length)
    const initialFocus = first ?? panel
    initialFocus.focus({ preventScroll: true })

    const observer = new ResizeObserver(schedulePosition)
    observer.observe(anchor)
    observer.observe(panel)
    if (panel.firstElementChild) observer.observe(panel.firstElementChild)
    window.addEventListener('resize', schedulePosition)
    window.addEventListener('scroll', onScroll, true)
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    document.addEventListener('keydown', escape, true)
    return () => {
      if (raf) cancelAnimationFrame(raf)
      observer.disconnect()
      window.removeEventListener('resize', schedulePosition)
      window.removeEventListener('scroll', onScroll, true)
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
      document.removeEventListener('keydown', escape, true)
    }
  })
</script>

<button bind:this={anchor} type="button" class={triggerClass} {disabled} {title} aria-label={label}
  aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? id : undefined}
  onclick={event => { if (open) close(); else openPopover(event.detail > 0) }}>
  {@render trigger()}
</button>
{#if open}
  <div class:pointerOpen bind:this={surface} {id} popover="manual" role="dialog" aria-label={label} tabindex="-1" style:--popover-width={width}>
    <div class="popover-content">{@render children(close)}</div>
  </div>
{/if}

<style>
  [popover] {
    position: fixed;
    min-block-size: 0;
    inset: auto;
    margin: 0;
    padding: 5px;
    inline-size: min(var(--popover-width), calc(100vw - 24px));
    overflow: auto;
    overscroll-behavior: contain;
    color: var(--ink);
    background: var(--elevated);
    border: 0;
    border-radius: 10px;
    box-shadow: var(--raise-popover);
  }
  @media (prefers-reduced-motion: no-preference) {
    [popover].pointerOpen { animation: popover-in 120ms var(--ease); }
  }
  @keyframes popover-in {
    from { opacity: 0; translate: 0 var(--entry-y, -2px); }
  }
</style>
