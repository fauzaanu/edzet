<script module lang="ts">
  import type { MenuAction, MenuEntry } from '../stores/contextMenu.svelte'

  /** A menu row that opens a nested menu instead of running an action. */
  export type SubmenuAction = MenuAction & { submenu: MenuEntry[] }
  export type MenuItem = MenuEntry | SubmenuAction

  export const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent)
  /** Platform-correct label for the primary modifier shortcut, such as ⌘D or Ctrl+D. */
  export const modKey = (key: string) => (isMac ? '⌘' : 'Ctrl+') + key

  /** Matches a keydown to a shortcut label shown in the menu. */
  export function matchesShortcut(event: KeyboardEvent, shortcut: string | undefined) {
    if (!shortcut) return false
    const mod = event.metaKey || event.ctrlKey
    if (shortcut === 'F2') return event.key === 'F2' && !mod
    if (shortcut === '⌫') return (event.key === 'Backspace' || event.key === 'Delete') && !mod
    const combo = /^(?:⌘|Ctrl\+)(.)$/.exec(shortcut)
    return !!combo && mod && !event.altKey && event.key.toLowerCase() === combo[1].toLowerCase()
  }
</script>

<script lang="ts">
  import { winTitleBarHeight } from '../core/winChrome'
  import { Button } from '../ui'
  import { deleteAnchor } from './deleteAnchor'
  import { ChevronRight } from '@lucide/svelte'
  import { tick, untrack } from 'svelte'
  import { contextMenu, sidebarMenuLeft } from '../stores/contextMenu.svelte'

  /** Space kept between the menu and every viewport edge. */
  const EDGE = 12
  /** The menu opens just past the pointer so the clicked label stays readable. */
  const OFFSET = 2
  /** Grace period for diagonal pointer movement from a row into its submenu. */
  const SUB_CLOSE_DELAY = 180

  let surface = $state<HTMLDivElement>()
  let left = $state(0)
  let top = $state(0)
  let openSub = $state<number | null>(null)
  let subSurface = $state<HTMLDivElement>()
  let subFlip = $state(false)
  let subLeft = $state(0)
  let subTop = $state(0)
  let subCloseTimer: ReturnType<typeof setTimeout> | null = null

  const isSub = (entry: MenuItem): entry is SubmenuAction => entry !== 'divider' && 'submenu' in entry
  const hasIcons = (entries: MenuItem[]) => entries.some(entry => entry !== 'divider' && !!entry.icon)
  const rows = (root: HTMLElement | undefined) =>
    [...(root?.querySelectorAll<HTMLButtonElement>(':scope > button:not(:disabled)') ?? [])]

  function clearSubTimers() {
    if (subCloseTimer !== null) {
      clearTimeout(subCloseTimer)
      subCloseTimer = null
    }
  }

  function scheduleSubClose() {
    clearSubTimers()
    subCloseTimer = setTimeout(() => {
      subCloseTimer = null
      if (openSub !== null) openSub = null
    }, SUB_CLOSE_DELAY)
  }

  function showPopoverSafe(el: HTMLElement) {
    try {
      if (!el.matches(':popover-open')) el.showPopover()
    } catch {
      // Ignore environments where Popover API is unavailable or element is detached.
    }
  }

  function hidePopoverSafe(el: HTMLElement) {
    try {
      if (el.matches(':popover-open')) el.hidePopover()
    } catch {
      // Ignore environments where Popover API is unavailable or element is already closed.
    }
  }

  $effect(() => {
    const menu = contextMenu.current
    const panel = surface
    if (!menu || !panel) return
    openSub = null
    clearSubTimers()

    const outside = (event: Event) => {
      const path = event.composedPath()
      if (!path.includes(panel) && (!subSurface || !path.includes(subSurface))) {
        contextMenu.close(event.type !== 'pointerdown')
      }
    }
    const dismiss = () => contextMenu.close(false)
    const onVisibility = () => {
      if (document.hidden) contextMenu.close(false)
    }
    const onScroll = (event: Event) => {
      const target = event.target
      // Ignore scroll events originating inside the menu or its submenu.
      if (target instanceof Node && panel.contains(target)) {
        if (subSurface && subSurface.contains(target)) return
        // Close an open submenu if the parent menu scrolls so it doesn't detach from its row.
        if (openSub !== null) closeSub(false)
        return
      }
      // Dismiss on document scroll or when an ancestor of the opener/trigger scrolls.
      if (
        target === document ||
        target === document.scrollingElement ||
        target === document.documentElement ||
        target === document.body
      ) {
        contextMenu.close(false)
        return
      }
      if (target instanceof Node) {
        const anchor = menu.opener?.isConnected ? menu.opener : (menu.trigger?.isConnected ? menu.trigger : null)
        if (anchor && target.contains(anchor)) contextMenu.close(false)
      }
    }

    // Register all dismissal listeners BEFORE showPopover() or positioning math
    // so an error or rapid reassignment can never leave a menu stuck open without listeners.
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    document.addEventListener('keydown', keydown, true)
    document.addEventListener('visibilitychange', onVisibility)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', dismiss)
    window.addEventListener('blur', dismiss)

    let active = true
    showPopoverSafe(panel)
    const position = () => {
      // Measure from (0, 0) so a prior edge coordinate never shrink-wraps fit-content width.
      panel.style.left = '0px'
      panel.style.top = '0px'
      const { width, height } = panel.getBoundingClientRect()
      const viewportWidth = document.documentElement.clientWidth
      const viewportHeight = document.documentElement.clientHeight
      const dirTarget = menu.opener?.isConnected ? menu.opener : (menu.trigger?.isConnected ? menu.trigger : document.documentElement)
      const rtl = getComputedStyle(dirTarget).direction === 'rtl'
      // Flip to the other side of the pointer when the preferred side would clip.
      let x = rtl ? menu.x - OFFSET - width : menu.x + OFFSET
      if (rtl) {
        if (x < EDGE) x = menu.x + OFFSET
      } else if (x + width > viewportWidth - EDGE) {
        x = menu.x - OFFSET - width
      }
      const viewport = untrack(() => menu.viewport?.())
      if (viewport && viewport.width > 0) {
        x = sidebarMenuLeft(menu.x, width, viewport, EDGE, viewportWidth) ?? x
      }
      let y = menu.y + OFFSET
      if (y + height > viewportHeight - EDGE) y = menu.y - OFFSET - height
      left = Math.max(EDGE, Math.min(x, viewportWidth - width - EDGE))
      top = Math.max(winTitleBarHeight + EDGE, Math.min(y, viewportHeight - height - EDGE))
      panel.style.left = left + 'px'
      panel.style.top = top + 'px'
    }
    try {
      position()
    } catch {
      left = Math.max(EDGE, menu.x)
      top = Math.max(winTitleBarHeight + EDGE, menu.y)
    }
    const observer = new ResizeObserver(() => { try { position() } catch { /* ignore */ } })
    observer.observe(panel)
    void tick().then(() => {
      if (active && contextMenu.current === menu) rows(panel)[0]?.focus({ preventScroll: true })
    })

    return () => {
      active = false
      observer.disconnect()
      clearSubTimers()
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
      document.removeEventListener('keydown', keydown, true)
      document.removeEventListener('visibilitychange', onVisibility)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', dismiss)
      window.removeEventListener('blur', dismiss)
      hidePopoverSafe(panel)
    }
  })

  /** Places an open submenu beside its row as a top-layer popover clamped to both axes. */
  $effect(() => {
    const sub = subSurface
    const index = openSub
    const panel = surface
    if (index === null || !sub || !panel) return
    showPopoverSafe(sub)
    const position = () => {
      const menuPadding = 5
      sub.style.left = '0px'
      sub.style.top = '0px'
      const parent = panel.getBoundingClientRect()
      const row = panel.querySelector<HTMLElement>(`:scope > button[data-index="${index}"]`)
      const rowRect = row?.getBoundingClientRect() ?? parent
      const subRect = sub.getBoundingClientRect()
      const viewportWidth = document.documentElement.clientWidth
      const viewportHeight = document.documentElement.clientHeight
      const viewport = untrack(() => contextMenu.current?.viewport?.())
      const menuRef = untrack(() => contextMenu.current)
      const dirTarget = menuRef?.opener?.isConnected ? menuRef.opener : (menuRef?.trigger?.isConnected ? menuRef.trigger : panel)
      const rtl = getComputedStyle(dirTarget).direction === 'rtl'
      const rightX = parent.right - 4
      const leftX = parent.left + 4 - subRect.width
      const fitsLeft = leftX >= EDGE
      const fitsRight = rightX + subRect.width <= viewportWidth - EDGE
      const flip = rtl
        ? (fitsLeft || !fitsRight)
        : (!fitsRight || Boolean(viewport && parent.right <= viewport.x && rightX + subRect.width > viewport.x && fitsLeft))
      subFlip = flip
      const rawX = flip ? leftX : rightX
      subLeft = Math.max(EDGE, Math.min(rawX, viewportWidth - subRect.width - EDGE))
      const rawY = rowRect.top - menuPadding
      subTop = Math.max(winTitleBarHeight + EDGE, Math.min(rawY, viewportHeight - subRect.height - EDGE))
      sub.style.left = subLeft + 'px'
      sub.style.top = subTop + 'px'
    }
    try { position() } catch { /* keep mounted submenu safe */ }
    const observer = new ResizeObserver(() => { try { position() } catch { /* ignore */ } })
    observer.observe(sub)
    return () => {
      observer.disconnect()
      hidePopoverSafe(sub)
    }
  })

  // Native views sit above the webview. Measure both painted surfaces,
  // including changes from font loading and keyboard-opened submenus.
  $effect(() => {
    const panel = surface
    if (!contextMenu.current?.viewport || !panel) return
    const sub = subSurface
    void [left, top, subFlip, subLeft, subTop]
    const measure = () => contextMenu.measure([panel, ...(sub ? [sub] : [])].map(el => el.getBoundingClientRect()))
    // Wait for the position and flip class to reach the DOM. Measuring
    // the initial (0, 0) would briefly hide a page beside a right dock.
    let active = true
    void tick().then(() => { if (active) measure() })
    const observer = new ResizeObserver(measure)
    observer.observe(panel)
    if (sub) observer.observe(sub)
    return () => {
      active = false
      observer.disconnect()
    }
  })

  async function showSub(index: number, focus: boolean) {
    clearSubTimers()
    const menu = contextMenu.current
    openSub = index
    if (!focus) return
    await tick()
    if (contextMenu.current === menu && openSub === index) {
      rows(subSurface)[0]?.focus({ preventScroll: true })
    }
  }

  function closeSub(focusParent: boolean) {
    clearSubTimers()
    const index = openSub
    openSub = null
    if (focusParent && index !== null) surface?.querySelector<HTMLButtonElement>(`:scope > button[data-index="${index}"]`)?.focus()
  }

  function runShortcut(event: KeyboardEvent, entries: MenuItem[]) {
    for (const entry of entries) {
      if (entry === 'divider' || entry.disabled) continue
      if (isSub(entry)) {
        if (runShortcut(event, entry.submenu)) return true
      } else if (matchesShortcut(event, entry.shortcut)) {
        event.preventDefault()
        choose(entry, event)
        return true
      }
    }
    return false
  }

  function keydown(event: KeyboardEvent) {
    if (event.isComposing || !contextMenu.current) return
    const inSub = openSub !== null && !!subSurface?.contains(document.activeElement)
    if (event.key === 'Escape' && inSub) {
      event.preventDefault()
      event.stopPropagation()
      closeSub(true)
      return
    }
    if (event.key === 'Escape' || event.key === 'Tab') {
      event.preventDefault()
      event.stopPropagation()
      contextMenu.close()
      return
    }
    if (event.key === 'ArrowLeft' && inSub) {
      event.preventDefault()
      event.stopPropagation()
      closeSub(true)
      return
    }
    const focused = document.activeElement
    if (!inSub && focused instanceof HTMLButtonElement && surface?.contains(focused) && focused.dataset.submenu !== undefined
      && (event.key === 'ArrowRight' || event.key === 'Enter' || event.key === ' ')) {
      event.preventDefault()
      event.stopPropagation()
      void showSub(Number(focused.dataset.index), true)
      return
    }
    if (runShortcut(event, contextMenu.current.entries as MenuItem[])) {
      event.stopPropagation()
      return
    }
    const list = rows(inSub ? subSurface : surface)
    const index = list.indexOf(focused as HTMLButtonElement)
    const next = event.key === 'ArrowDown'
      ? (index < 0 ? 0 : index + 1)
      : event.key === 'ArrowUp'
        ? (index < 0 ? list.length - 1 : index - 1)
        : ({ Home: 0, End: list.length - 1 } as Record<string, number>)[event.key]
    if (next === undefined || !list.length) return
    event.preventDefault()
    event.stopPropagation()
    list[(next + list.length) % list.length].focus()
    if (!inSub) {
      clearSubTimers()
      openSub = null
    }
  }

  function choose(entry: MenuAction, event: MouseEvent | KeyboardEvent) {
    const trigger = event instanceof KeyboardEvent ? document.activeElement : event.currentTarget
    const menu = contextMenu.current
    let anchor
    if (entry.danger && trigger instanceof HTMLElement) {
      const source = menu?.trigger
      const button = source instanceof HTMLButtonElement ? source : source?.querySelector<HTMLElement>('button:enabled')
      anchor = deleteAnchor(event, trigger, button ?? menu?.returnFocus ?? null)
    }
    contextMenu.close()
    void entry.run(anchor)
  }
</script>

{#snippet item(entry: MenuAction, index: number, sub: boolean, showIconColumn: boolean)}
  {@const nested = !sub && isSub(entry)}
  <Button variant="plain" class={{ danger: entry.danger, 'no-icon': !showIconColumn, open: nested && openSub === index }} role="menuitem" disabled={entry.disabled}
    data-index={sub ? undefined : index} data-submenu={nested ? '' : undefined}
    aria-haspopup={nested ? 'menu' : undefined} aria-expanded={nested ? openSub === index : undefined}
    onpointerenter={() => {
      if (sub) {
        clearSubTimers()
      } else if (nested) {
        void showSub(index, false)
      } else if (openSub !== null) {
        scheduleSubClose()
      }
    }}
    onpointerleave={() => { if (nested && openSub === index) scheduleSubClose() }}
    onclick={event => { if (nested) void showSub(index, true); else choose(entry, event) }}>
    {#if showIconColumn}
      <span class="menu-icon" aria-hidden="true">{#if entry.icon}<entry.icon size={15} strokeWidth={1.75} />{/if}</span>
    {/if}
    <span class="menu-label" dir="auto">{entry.label}</span>
    {#if nested}
      <ChevronRight class="menu-chevron" size={14} strokeWidth={1.75} aria-hidden="true" />
    {:else if entry.shortcut}
      <kbd>{entry.shortcut}</kbd>
    {/if}
  </Button>
{/snippet}

{#if contextMenu.current}
  {@const entries = contextMenu.current.entries as MenuItem[]}
  {@const mainIcons = hasIcons(entries)}
  <!-- ui-ignore logical -- The menu uses the pointer’s physical viewport x-coordinate. -->
  <div class="context-menu ui-row-stack" bind:this={surface} popover="manual" role="menu" tabindex="-1" aria-label="Context menu"
    style:left={left + 'px'} style:top={top + 'px'} oncontextmenu={event => event.preventDefault()}>
    {#each entries as entry, index (index)}
      {#if entry === 'divider'}
        <hr />
      {:else}
        {@render item(entry, index, false, mainIcons)}
        {#if isSub(entry) && openSub === index}
          {@const subIcons = hasIcons(entry.submenu)}
          <!-- ui-ignore logical -- The submenu is clamped to physical viewport edges using the item’s bounding rect. -->
          <div class="submenu ui-row-stack" class:flip={subFlip} bind:this={subSurface} popover="manual" role="menu" tabindex="-1" aria-label={entry.label}
            style:left={subLeft + 'px'} style:top={subTop + 'px'}
            onpointerenter={clearSubTimers}
            onpointerleave={scheduleSubClose}
            onfocusout={event => {
              const next = event.relatedTarget
              if (next instanceof Node && !subSurface?.contains(next) &&
                !(next instanceof Element && surface?.contains(next) && next.getAttribute('data-index') === String(openSub))) {
                clearSubTimers()
                openSub = null
              }
            }}>
            {#each entry.submenu as child, childIndex (childIndex)}
              {#if child === 'divider'}<hr />{:else}{@render item(child, childIndex, true, subIcons)}{/if}
            {/each}
          </div>
        {/if}
      {/if}
    {/each}
  </div>
{/if}

<style>
  .context-menu, .submenu {
    min-inline-size: 13.5rem;
    max-inline-size: min(20rem, calc(100vw - 24px));
    max-block-size: calc(100vh - var(--win-titlebar-h, 0px) - 24px);
    overflow-y: auto;
    overflow-x: hidden;
    overscroll-behavior: contain;
    --menu-padding: 5px;
    padding: var(--menu-padding);
    color: var(--ink);
    background: var(--elevated);
    border: 0;
    border-radius: var(--ui-popup-radius);
    box-shadow: var(--raise-popover);
    font-size: var(--fs-13);
  }
  .context-menu, .submenu {
    position: fixed;
    inset: auto;
    margin: 0;
  }
  .submenu {
    inline-size: max-content;
    min-inline-size: 11rem;
  }
  .context-menu :global(button) {
    display: grid;
    grid-template-columns: 16px minmax(0, 1fr) auto;
    align-items: center;
    gap: 8px;
    inline-size: 100%;
    min-block-size: var(--h-compact);
    padding: 0 8px;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 400;
    text-align: start;
    justify-content: stretch;
  }
  .context-menu :global(button.no-icon) {
    grid-template-columns: minmax(0, 1fr) auto;
    padding-inline: 10px 8px;
  }
  .context-menu :global(button:is(:hover, :focus-visible, .open):not(:disabled)) {
    outline: none;
    background: var(--hover);
  }
  .context-menu :global(button.open:enabled), .context-menu :global(button:focus-visible:enabled) { background: var(--selection); color: var(--accent); }
  .context-menu :global(button:active:enabled) { background: var(--pressed); }
  .context-menu :global(button:disabled) { color: var(--quiet); }
  .context-menu :global(button.danger:enabled) { color: var(--danger); }
  .context-menu :global(button.danger:is(:hover, :focus-visible):not(:disabled)) { background: var(--danger-tint); }
  .context-menu :global(button:is(.danger, .open, :focus-visible, :disabled) .menu-icon) { color: inherit; }
  .menu-icon { display: inline-flex; align-items: center; justify-content: center; color: var(--muted); }
  .menu-label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .context-menu :global(button .menu-chevron) { color: var(--quiet); margin-inline-end: -2px; }
  kbd {
    margin-inline-start: 6px;
    padding-inline: 5px;
    min-inline-size: 24px;
    border: 1px solid var(--line);
    border-radius: var(--r-paper);
    background: var(--surface);
    color: var(--muted);
    font: inherit;
    font-size: var(--fs-11);
    line-height: 16px;
    font-variant-numeric: tabular-nums;
    letter-spacing: .02em;
    text-align: center;
  }
  .context-menu :global(button:disabled kbd) { color: inherit; }
  hr { margin: 4px 6px; border: 0; border-block-start: 1px solid var(--line); }
</style>
