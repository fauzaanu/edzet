<script lang="ts">
  import { overlayBounds } from '../ui/overlayBounds'
  import { winTitleBarHeight } from '../core/winChrome'
  import Button from '../ui/Button.svelte'
  import type { Snippet } from 'svelte'
  import { useOverlay } from '../ui/overlay.svelte'

  let { label, title = label, triggerClass = 'ghost', disabled = false, width = '16rem', align = 'start', fitTo, onopen, onclose, trigger, children }: {
    label: string
    title?: string
    triggerClass?: string
    disabled?: boolean
    width?: string
    align?: 'start' | 'end'
    /** Match the width and horizontal position of this ancestor of the trigger. */
    fitTo?: string
    onopen?: () => void
    onclose?: () => void
    trigger: Snippet
    children: Snippet<[close: () => void]>
  } = $props()

  const triggerVariant = $derived(triggerClass.split(/\s+/).find(
    name => name === 'primary' || name === 'secondary' || name === 'ghost' || name === 'danger' || name === 'plain',
  ) ?? 'secondary')
  const id = $props.id()
  let triggerButton = $state<HTMLButtonElement>()
  let surface = $state<HTMLDivElement>()
  let open = $state(false)
  let pointerOpen = $state(false)

  export function openPopover(fromPointer = false) {
    if (disabled || open) return
    pointerOpen = fromPointer
    open = true
    onopen?.()
  }

  function showPopoverSafe(el: HTMLElement) {
    try {
      if (!el.matches(':popover-open')) el.showPopover()
    } catch {
      // Ignore environments where Popover API is unavailable or element is detached.
    }
  }

  function hidePopoverSafe(el: HTMLElement | undefined) {
    if (!el) return
    try {
      if (el.matches(':popover-open')) el.hidePopover()
    } catch {
      // Ignore environments where Popover API is unavailable or element is already closed.
    }
  }

  function close(restoreFocus = true) {
    if (!open) return
    open = false
    hidePopoverSafe(surface)
    onclose?.()
    if (restoreFocus) triggerButton?.focus({ preventScroll: true })
  }

  useOverlay(() => open)

  $effect(() => {
    if (!surface || !triggerButton) return
    const anchor = triggerButton
    const panel: HTMLDivElement = surface

    const host = fitTo ? anchor.closest(fitTo) : null
    const rtl = getComputedStyle(anchor).direction === 'rtl'
    let awaitingInitialFocus = false
    let mutationObserver: MutationObserver | undefined

    function setStyle(prop: 'top' | 'bottom' | 'left' | 'maxHeight', value: string) {
      if (panel.style[prop] !== value) panel.style[prop] = value
    }

    function setVar(name: string, value: string) {
      if (panel.style.getPropertyValue(name) !== value) panel.style.setProperty(name, value)
    }

    function firstFocusable(): HTMLElement | undefined {
      return [...panel.querySelectorAll<HTMLElement>('button, input, select, textarea, a[href], [tabindex]')]
        .find(element => element !== panel && element.tabIndex >= 0 && !element.matches(':disabled') && !element.closest('[inert]') && element.getClientRects().length > 0)
    }

    function stopAwaitingInitialFocus() {
      awaitingInitialFocus = false
      mutationObserver?.disconnect()
      mutationObserver = undefined
    }

    function tryTransferInitialFocus() {
      if (!awaitingInitialFocus) return
      if (document.activeElement !== panel) {
        stopAwaitingInitialFocus()
        return
      }
      const next = firstFocusable()
      if (next) {
        stopAwaitingInitialFocus()
        next.focus({ preventScroll: true })
      }
    }

    function position() {
      const rect = anchor.getBoundingClientRect()
      const edge = 12
      const gap = 6
      const vh = document.documentElement.clientHeight
      const vw = document.documentElement.clientWidth
      const bottom = vh - edge
      const right = vw - edge
      if (rect.bottom <= winTitleBarHeight || rect.top >= vh || rect.right <= 0 || rect.left >= vw) {
        close(false)
        return
      }

      const bounds = host?.getBoundingClientRect()
      if (bounds) setVar('--popover-width', bounds.width + 'px')
      const rail = anchor.closest('.masthead.docked')
      const railBounds = rail?.getBoundingClientRect()
      const width = panel.getBoundingClientRect().width

      // Open rail menus toward the canvas, with a vertical fallback on narrow windows.
      if (rail && railBounds) {
        const left = rail.classList.contains('onRight') ? railBounds.left - gap - width : railBounds.right + gap
        if (left >= edge && left + width <= right) {
          const maxH = Math.max(0, bottom - winTitleBarHeight - edge)
          setVar('--popover-max-height', maxH + 'px')
          setStyle('maxHeight', maxH + 'px')
          const height = Math.min(panel.getBoundingClientRect().height, maxH)
          setStyle('left', left + 'px')
          // Anchor to the viewport bottom when content would extend below it so lazy growth shifts upward.
          if (rect.top + height > bottom) {
            setVar('--entry-y', '2px')
            setStyle('bottom', edge + 'px')
            setStyle('top', 'auto')
          } else {
            setVar('--entry-y', '-2px')
            setStyle('top', Math.max(winTitleBarHeight + edge, rect.top) + 'px')
            setStyle('bottom', 'auto')
          }
          return
        }
      }

      const { below, above, aboveBottom, belowTop } = overlayBounds(rect, vh, edge, gap, winTitleBarHeight)
      // Measure the inner content wrapper so a previous maxHeight never skews placement.
      const contentHeight = (panel.firstElementChild?.getBoundingClientRect().height ?? 0) + 10
      const needed = Math.max(contentHeight, panel.scrollHeight) + 2
      const placeAbove = needed > below && above > below
      const maxH = Math.max(0, placeAbove ? above : below)

      setVar('--entry-y', placeAbove ? '2px' : '-2px')
      setVar('--popover-max-height', maxH + 'px')
      setStyle('maxHeight', maxH + 'px')

      const finalWidth = panel.getBoundingClientRect().width
      const alignRight = align === 'end' ? !rtl : rtl
      const left = bounds?.left ?? (alignRight ? rect.right - finalWidth : rect.left)
      const clampedLeft = Math.max(edge, Math.min(left, right - finalWidth))
      setStyle('left', clampedLeft + 'px')

      if (placeAbove) {
        setStyle('bottom', aboveBottom + 'px')
        setStyle('top', 'auto')
      } else {
        setStyle('top', belowTop + 'px')
        setStyle('bottom', 'auto')
      }
    }

    function onResize() {
      position()
      tryTransferInitialFocus()
    }

    function onScroll(event: Event) {
      if (event.target instanceof Node && panel.contains(event.target)) return
      position()
    }

    function outside(event: Event) {
      const path = event.composedPath()
      if (path.includes(panel) || path.includes(anchor)) return
      close(false)
    }

    function escape(event: KeyboardEvent) {
      if (!open || event.key !== 'Escape' || event.isComposing || event.defaultPrevented) return
      // Bits UI registers its document listener after the enclosing popover.
      if (panel.querySelector('.ui-menu, .ui-tooltip')) return
      event.preventDefault()
      event.stopPropagation()
      close()
    }

    // Register dismissal listeners BEFORE showPopover() or positioning so an error
    // or rapid remount can never leave the popover stuck open without listeners.
    // Listen for Escape in bubble phase so inner sub-views (e.g. StarterDeckPopover)
    // can handle back-navigation first and preventDefault/stopPropagation.
    window.addEventListener('resize', position)
    window.addEventListener('scroll', onScroll, true)
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    document.addEventListener('keydown', escape)

    showPopoverSafe(panel)
    try {
      position()
    } catch { /* keep popover dismissible even if geometry fails */ }
    const first = firstFocusable()
    if (first) {
      first.focus({ preventScroll: true })
    } else {
      awaitingInitialFocus = true
      panel.focus({ preventScroll: true })
      mutationObserver = new MutationObserver(() => {
        position()
        tryTransferInitialFocus()
      })
      mutationObserver.observe(panel, {
        childList: true,
        subtree: true,
        attributes: true,
        attributeFilter: ['disabled', 'hidden', 'style', 'class', 'tabindex'],
      })
    }

    const observer = new ResizeObserver(onResize)
    observer.observe(anchor)
    if (host) observer.observe(host)
    observer.observe(panel)
    if (panel.firstElementChild) observer.observe(panel.firstElementChild)
    return () => {
      stopAwaitingInitialFocus()
      observer.disconnect()
      window.removeEventListener('resize', position)
      window.removeEventListener('scroll', onScroll, true)
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
      document.removeEventListener('keydown', escape)
      hidePopoverSafe(panel)
    }
  })
</script>

<Button variant={triggerVariant} bind:ref={triggerButton} class={triggerClass} {disabled} {title} aria-label={label}
  aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? id : undefined}
  onclick={event => { if (open) close(); else openPopover(event.detail > 0) }}>
  {@render trigger()}
</Button>
{#if open}
  <div class:pointerOpen bind:this={surface} {id} popover="manual" role="dialog" aria-label={label} tabindex="-1" style:--popover-width={width}>
    <div class="popover-content">{@render children(close)}</div>
  </div>
{/if}

<style>
  [popover] {
    position: fixed;
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    inset: auto;
    margin: 0;
    padding: 5px;
    inline-size: min(var(--popover-width), calc(100vw - 24px));
    max-block-size: var(--popover-max-height, calc(100vh - 24px));
    overflow: auto;
    overscroll-behavior: contain;
    color: var(--ink);
    background: var(--elevated);
    border: 0;
    border-radius: var(--ui-popup-radius);
    box-shadow: var(--raise-popover);
  }
  .popover-content:has(> :global(.popover-row)) {
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
  }
  .popover-content {
    flex: 1 0 auto;
    min-block-size: 0;
  }
  @media (prefers-reduced-motion: no-preference) {
    [popover].pointerOpen { animation: popover-in 120ms var(--ease); }
  }
  @keyframes popover-in {
    from { opacity: 0; translate: 0 var(--entry-y, -2px); }
  }
</style>
