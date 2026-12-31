<script module lang="ts">
  import { getContext, setContext, type Snippet } from 'svelte'

  export type ModalSize = 'default' | 'wide' | 'xl'

  /** Dialog chrome that content can claim when a parent owns the `<Modal>`. */
  export interface ModalHost {
    size: ModalSize | undefined
    /** Content runs edge to edge and manages its own scrolling (two-pane layouts). */
    flush: boolean
    /** When false, Escape, backdrop click, and the header close button are blocked. */
    closable: boolean
    actions: Snippet | undefined
    footer: Snippet | undefined
  }

  const hostKey = Symbol('modal-host')

  /**
   * Content inside the shared modal can request a wide or flush layout,
   * header actions or a sticky footer. Clear claims in the effect's cleanup.
   * Returns undefined outside a modal.
   */
  export function useModal(): ModalHost | undefined {
    return getContext<ModalHost | undefined>(hostKey)
  }
</script>

<script lang="ts">
  import { winTitleBarHeight } from '../core/winChrome'
  import IconButton from '../ui/IconButton.svelte'
  import { deletePosition, repeatsInvocation, type DeleteAnchor } from './deleteAnchor'
  import { t } from '../i18n.svelte'
  import { X } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { useOverlay } from '../ui/overlay.svelte'

  let { title, deleteFrom, onclose, size, flush = false, closable = true, actions, footer, children }: {
    title: string
    deleteFrom?: DeleteAnchor
    onclose: () => void
    size?: ModalSize
    flush?: boolean
    closable?: boolean
    actions?: Snippet
    footer?: Snippet
    children: Snippet
  } = $props()

  const host = $state<ModalHost>({ size: undefined, flush: false, closable: true, actions: undefined, footer: undefined })
  setContext(hostKey, host)

  let dialog: HTMLDialogElement
  let openedAt = 0
  let backdropDown = false
  let scrolled = $state(false)
  const heading = $props.id()
  const wide = $derived((size ?? host.size) === 'wide')
  const xl = $derived((size ?? host.size) === 'xl')
  const edgeToEdge = $derived(flush || host.flush)
  const canClose = $derived(closable && host.closable)
  const headerActions = $derived(actions ?? host.actions)
  const footerContent = $derived(footer ?? host.footer)

  useOverlay(() => true)

  onMount(() => {
    const opener = deleteFrom?.restore ?? document.activeElement
    dialog.showModal()
    const anchor = deleteFrom
    function position() {
      if (!anchor) return
      dialog.classList.toggle('near-left', anchor.x < dialog.offsetWidth / 2)
      const rect = dialog.getBoundingClientRect()
      const action = dialog.querySelector<HTMLElement>('.danger, .confirm-danger')?.getBoundingClientRect()
      const { left, top } = deletePosition(anchor, rect.width, rect.height,
        document.documentElement.clientWidth, document.documentElement.clientHeight,
        action ? action.left + action.width / 2 - rect.left : rect.width / 2)
      dialog.style.left = left + 'px'
      dialog.style.top = Math.max(winTitleBarHeight, top) + 'px'
    }
    const observer = anchor && new ResizeObserver(position)
    if (anchor) {
      openedAt = performance.now()
      position()
      observer?.observe(dialog)
      window.addEventListener('resize', position)
    }
    return () => {
      observer?.disconnect()
      window.removeEventListener('resize', position)
      dialog.close()
      if (opener instanceof HTMLElement && opener.isConnected && opener !== document.body && !opener.matches(':disabled')) {
        // Quick actions hide when the modal takes focus. Reveal them through their row first.
        if (anchor && (!opener.getClientRects().length || getComputedStyle(opener).visibility === 'hidden')) {
          opener.closest('li')?.querySelector<HTMLElement>('button:enabled')?.focus({ preventScroll: true })
        }
        opener.focus({ preventScroll: true })
      } else {
        const parent = [...document.querySelectorAll('dialog[open]')].at(-1)
        const fallback = parent?.querySelector<HTMLElement>('button:enabled') ?? document.querySelector<HTMLElement>('.masthead button')
        fallback?.focus({ preventScroll: true })
        // Plugin actions can stay disabled until their confirmation promise settles.
        if (anchor && opener instanceof HTMLElement && opener.matches(':disabled')) {
          queueMicrotask(() => {
            if (document.activeElement === (fallback ?? document.body)) opener.focus({ preventScroll: true })
          })
        }
      }
    }
  })

  function isOutsideDialog(event: MouseEvent | PointerEvent) {
    const rect = dialog.getBoundingClientRect()
    return event.target === dialog && (event.clientX < rect.left || event.clientX > rect.right
      || event.clientY < rect.top || event.clientY > rect.bottom)
  }

  function trap(event: KeyboardEvent) {
    if (event.key === 'Escape' && !canClose) {
      event.preventDefault()
      return
    }
    if (event.key !== 'Tab') return
    const stops = [...dialog.querySelectorAll<HTMLElement>('button, input, select, textarea, a[href], [tabindex]')]
      .filter(item => item.tabIndex >= 0 && !item.matches(':disabled') && !item.closest('[inert]') && item.getClientRects().length)
    const first = stops[0]
    const last = stops.at(-1)
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault()
      last?.focus()
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault()
      first?.focus()
    }
  }

  function guardRepeat(event: MouseEvent) {
    if (deleteFrom && repeatsInvocation(deleteFrom, event, performance.now() - openedAt)) {
      event.preventDefault()
      event.stopImmediatePropagation()
    }
  }

  function onBackdropPointerDown(event: PointerEvent) {
    backdropDown = isOutsideDialog(event)
  }

  function backdrop(event: MouseEvent) {
    const startedOutside = backdropDown
    backdropDown = false
    if (!canClose || !startedOutside) return
    if (isOutsideDialog(event)) onclose()
  }

  // Capture scroll events from any pane in the dialog to reveal the header hairline.
  function track(event: Event) {
    const target = event.target
    if (target instanceof HTMLElement && dialog?.contains(target)) scrolled = target.scrollTop > 0
  }
</script>

<dialog bind:this={dialog} class:anchored={!!deleteFrom} class:wide class:xl class:flush={edgeToEdge} aria-labelledby={heading}
  onmousedowncapture={guardRepeat} onclickcapture={guardRepeat}
  onpointerdown={onBackdropPointerDown}
  oncancel={event => { event.preventDefault(); if (canClose) onclose() }}
  onclick={backdrop} onkeydown={trap} onscrollcapture={track}>
  <header class="dialog-heading" class:scrolled>
    <h2 id={heading} dir="auto">{title}</h2>
    <div class="heading-actions">
      {@render headerActions?.()}
      <IconButton class="close" disabled={!canClose} onclick={() => { if (canClose) onclose() }} label={t('close')}
        title={t('close')}><X size={16} strokeWidth={1.75} /></IconButton>
    </div>
  </header>
  <div class="dialog-content">
    {@render children()}
  </div>
  {#if footerContent}
    <footer class="dialog-footer">{@render footerContent()}</footer>
  {/if}
</dialog>

<style>
  dialog {
    inline-size: min(620px, calc(100vw - 32px));
    max-inline-size: calc(100vw - 32px);
    max-block-size: min(760px, calc(100vh - var(--win-titlebar-h, 0px) - 48px));
    overflow: hidden;
    box-shadow: var(--raise-dialog);
  }
  dialog[open] {
    inset-block-start: var(--win-titlebar-h, 0px);
    display: flex;
    flex-direction: column;
    animation: modal-rise 140ms var(--ease);
  }
  dialog[open]::backdrop {
    inset-block-start: var(--win-titlebar-h, 0px);
    background: var(--overlay);
    backdrop-filter: none;
    animation: modal-fade 140ms var(--ease) both;
  }
  dialog.anchored[open] {
    position: fixed;
    inset: auto;
    margin: 0;
    inline-size: min(380px, calc(100vw - 32px));
    overflow-wrap: anywhere;
    animation: none;
  }
  dialog.anchored:global(.near-left) .dialog-content > :global(.toolbar:last-child),
  dialog.anchored:global(.near-left) .dialog-footer { justify-content: flex-start; }
  dialog.anchored[open]::backdrop { animation: none; }
  dialog.wide {
    inline-size: min(800px, calc(100vw - 32px));
    block-size: min(560px, calc(100vh - var(--win-titlebar-h, 0px) - 48px));
  }
  dialog.xl {
    inline-size: min(1080px, calc(100vw - 32px));
    block-size: min(740px, calc(100vh - var(--win-titlebar-h, 0px) - 48px));
  }

  .dialog-heading {
    position: relative;
    flex: none;
    min-inline-size: 0;
    gap: 12px;
    min-block-size: 52px;
    padding-block: 6px;
    padding-inline: 20px 12px;
    background: var(--elevated);
    border-block-end: 1px solid transparent;
    transition: border-color 120ms var(--ease);
  }
  dialog.flush > .dialog-heading { border-block-end-color: var(--bezel); }
  .dialog-heading.scrolled { border-block-end-color: var(--field-line); }
  .dialog-heading h2 {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-15);
    font-weight: 600;
    letter-spacing: -.01em;
  }
  .dialog-heading h2:dir(rtl) { letter-spacing: 0; }
  .heading-actions { display: flex; flex: none; align-items: center; gap: 6px; }
  .heading-actions :global(button.close) { inline-size: var(--h-compact); min-block-size: var(--h-compact); border-radius: var(--r-chip); color: var(--muted); }
  .heading-actions :global(.close:hover:not(:disabled)) { color: var(--ink); }

  .dialog-content {
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    overflow: auto;
    overscroll-behavior: contain;
    padding: 4px 20px 22px;
    gap: 20px;
  }
  dialog.flush > .dialog-content { display: flex; min-inline-size: 0; padding: 0; overflow: hidden; }

  /* A toolbar placed last in the content (as older callers do) becomes the
     same right-aligned sticky footer as the footer snippet. */
  .dialog-content:has(> :global(.toolbar:last-child)) { padding-block-end: 0; }
  .dialog-content > :global(.toolbar:last-child) {
    position: sticky;
    inset-block-end: 0;
    inset-inline-start: -20px;
    z-index: var(--z-sticky);
    margin-inline: -20px;
  }

  .dialog-content > :global(.toolbar:last-child),
  .dialog-footer {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 8px;
    min-block-size: 56px;
    padding: 12px 20px;
    border-block-start: 1px solid var(--line);
    background: color-mix(in srgb, var(--chrome) 65%, var(--elevated));
  }
  .dialog-footer :global(.footer-start) { margin-inline-end: auto; }

  @keyframes modal-rise {
    from { opacity: 0; translate: 0 4px; }
    to { opacity: 1; translate: 0 0; }
  }
  @keyframes modal-fade {
    from { opacity: 0; }
    to { opacity: 1; }
  }
  @media (prefers-reduced-motion: reduce) {
    dialog[open], dialog[open]::backdrop { animation: none; }
    .dialog-heading { transition: none; }
  }
  @media (max-width: 640px) {
    dialog.wide, dialog.xl { block-size: calc(100vh - var(--win-titlebar-h, 0px) - 32px); max-block-size: calc(100vh - var(--win-titlebar-h, 0px) - 32px); }
  }
</style>
