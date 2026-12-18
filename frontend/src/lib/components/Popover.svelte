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

    function position() {
      const rect = anchor.getBoundingClientRect()
      // Keep a 12px cushion from every viewport edge so a popover never
      // hugs the window frame.
      const edge = 12
      const gap = 6
      const bottom = document.documentElement.clientHeight - edge
      const right = document.documentElement.clientWidth - edge
      if (rect.bottom <= 0 || rect.top >= bottom + edge || rect.right <= 0 || rect.left >= right + edge) {
        close(false)
        return
      }

      // Open rail menus toward the canvas, with a vertical fallback on narrow windows.
      const rail = anchor.closest('.masthead.docked')
      if (rail) {
        const bounds = rail.getBoundingClientRect()
        const width = panel.getBoundingClientRect().width
        const left = rail.classList.contains('onRight') ? bounds.left - gap - width : bounds.right + gap
        if (left >= edge && left + width <= right) {
          panel.style.maxHeight = Math.max(0, bottom - edge) + 'px'
          panel.style.left = left + 'px'
          panel.style.top = Math.max(edge, Math.min(rect.top, bottom - panel.getBoundingClientRect().height)) + 'px'
          return
        }
      }
      const below = bottom - rect.bottom - gap
      const above = rect.top - gap - edge
      const needed = panel.scrollHeight + 2
      const placeAbove = needed > below && above > below
      panel.style.setProperty('--entry-y', placeAbove ? '2px' : '-2px')
      panel.style.maxHeight = Math.max(0, placeAbove ? above : below) + 'px'
      const { width, height } = panel.getBoundingClientRect()
      const rtl = getComputedStyle(anchor).direction === 'rtl'
      const left = rtl ? rect.right - width : rect.left
      panel.style.left = Math.max(edge, Math.min(left, right - width)) + 'px'
      const top = placeAbove ? rect.top - gap - height : rect.bottom + gap
      panel.style.top = Math.max(edge, Math.min(top, bottom - height)) + 'px'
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

    const observer = new ResizeObserver(position)
    observer.observe(anchor)
    observer.observe(panel)
    if (panel.firstElementChild) observer.observe(panel.firstElementChild)
    window.addEventListener('resize', position)
    window.addEventListener('scroll', position, true)
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    document.addEventListener('keydown', escape, true)
    return () => {
      observer.disconnect()
      window.removeEventListener('resize', position)
      window.removeEventListener('scroll', position, true)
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
