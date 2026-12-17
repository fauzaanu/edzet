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
  import { deleteAnchor } from './deleteAnchor'
  import { ChevronRight } from '@lucide/svelte'
  import { tick, untrack } from 'svelte'
  import { contextMenu, sidebarMenuLeft } from '../stores/contextMenu.svelte'

  /** Space kept between the menu and every viewport edge. */
  const EDGE = 12
  /** The menu opens just past the pointer so the clicked label stays readable. */
  const OFFSET = 2

  let surface = $state<HTMLDivElement>()
  let left = $state(0)
  let top = $state(0)
  let openSub = $state<number | null>(null)
  let subSurface = $state<HTMLDivElement>()
  let subFlip = $state(false)
  let subShift = $state(0)

  const isSub = (entry: MenuItem): entry is SubmenuAction => entry !== 'divider' && 'submenu' in entry
  const rows = (root: HTMLElement | undefined) =>
    [...(root?.querySelectorAll<HTMLButtonElement>(':scope > button:not(:disabled)') ?? [])]

  $effect(() => {
    const menu = contextMenu.current
    const panel = surface
    if (!menu || !panel) return
    openSub = null
    panel.showPopover()
    const { width, height } = panel.getBoundingClientRect()
    const viewportWidth = document.documentElement.clientWidth
    const viewportHeight = document.documentElement.clientHeight
    // Flip to the other side of the pointer when the preferred side would clip.
    let x = menu.x + OFFSET
    if (x + width > viewportWidth - EDGE) x = menu.x - OFFSET - width
    const viewport = untrack(() => menu.viewport?.())
    if (viewport && viewport.width > 0) {
      x = sidebarMenuLeft(menu.x, width, viewport, EDGE, viewportWidth) ?? x
    }
    let y = menu.y + OFFSET
    if (y + height > viewportHeight - EDGE) y = menu.y - OFFSET - height
    left = Math.max(EDGE, Math.min(x, viewportWidth - width - EDGE))
    top = Math.max(EDGE, Math.min(y, viewportHeight - height - EDGE))
    void tick().then(() => rows(panel)[0]?.focus({ preventScroll: true }))

    const outside = (event: Event) => {
      if (!event.composedPath().includes(panel)) contextMenu.close(event.type !== 'pointerdown')
    }
    const dismiss = () => contextMenu.close(false)
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    window.addEventListener('scroll', dismiss, true)
    window.addEventListener('resize', dismiss)
    window.addEventListener('blur', dismiss)
    return () => {
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
      window.removeEventListener('scroll', dismiss, true)
      window.removeEventListener('resize', dismiss)
      window.removeEventListener('blur', dismiss)
    }
  })

  // Native views sit above the webview. Measure both painted surfaces,
  // including changes from font loading and keyboard-opened submenus.
  $effect(() => {
    const panel = surface
    if (!contextMenu.current?.viewport || !panel) return
    const sub = subSurface
    void [left, subFlip]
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

  /** Places an open submenu beside its row, flipping or shifting to stay on screen. */
  $effect(() => {
    const sub = subSurface
    if (openSub === null || !sub || !surface) return
    const rect = sub.getBoundingClientRect()
    const parent = surface.getBoundingClientRect()
    const viewport = contextMenu.current?.viewport?.()
    const fitsLeft = parent.left + 4 - rect.width >= EDGE
    const right = parent.right - 4 + rect.width
    subFlip = right > document.documentElement.clientWidth - EDGE ||
      Boolean(viewport && parent.right <= viewport.x && right > viewport.x && fitsLeft)
    subShift = Math.min(0, document.documentElement.clientHeight - EDGE - (rect.bottom - untrack(() => subShift)))
  })

  async function showSub(index: number, focus: boolean) {
    openSub = index
    if (!focus) return
    await tick()
    rows(subSurface)[0]?.focus({ preventScroll: true })
  }

  function closeSub(focusParent: boolean) {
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
      closeSub(true)
      return
    }
    const focused = document.activeElement
    if (!inSub && focused instanceof HTMLButtonElement && focused.dataset.submenu !== undefined
      && (event.key === 'ArrowRight' || event.key === 'Enter' || event.key === ' ')) {
      event.preventDefault()
      void showSub(Number(focused.dataset.index), true)
      return
    }
    if (runShortcut(event, contextMenu.current.entries as MenuItem[])) return
    const list = rows(inSub ? subSurface : surface)
    const index = list.indexOf(focused as HTMLButtonElement)
    const next = { ArrowDown: index + 1, ArrowUp: index - 1, Home: 0, End: list.length - 1 }[event.key]
    if (next === undefined || !list.length) return
    event.preventDefault()
    list[(next + list.length) % list.length].focus()
    if (!inSub) openSub = null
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

{#snippet item(entry: MenuAction, index: number, sub: boolean)}
  {@const nested = !sub && isSub(entry)}
  <button type="button" role="menuitem" class:danger={entry.danger} disabled={entry.disabled}
    data-index={sub ? undefined : index} data-submenu={nested ? '' : undefined}
    aria-haspopup={nested ? 'menu' : undefined} aria-expanded={nested ? openSub === index : undefined}
    class:open={nested && openSub === index}
    onpointerenter={() => { if (!sub) { if (nested) void showSub(index, false); else openSub = null } }}
    onclick={event => { if (nested) void showSub(index, true); else choose(entry, event) }}>
    <span class="menu-icon" aria-hidden="true">{#if entry.icon}<entry.icon size={15} strokeWidth={1.75} />{/if}</span>
    <span class="menu-label" dir="auto">{entry.label}</span>
    {#if nested}
      <ChevronRight class="menu-chevron" size={14} strokeWidth={1.75} aria-hidden="true" />
    {:else if entry.shortcut}
      <kbd>{entry.shortcut}</kbd>
    {/if}
  </button>
{/snippet}

{#if contextMenu.current}
  {@const entries = contextMenu.current.entries as MenuItem[]}
  <div class="context-menu" bind:this={surface} popover="manual" role="menu" tabindex="-1" aria-label="Context menu"
    style:left={left + 'px'} style:top={top + 'px'} onkeydown={keydown} oncontextmenu={event => event.preventDefault()}>
    {#each entries as entry, index (index)}
      {#if entry === 'divider'}
        <hr />
      {:else}
        {@render item(entry, index, false)}
        {#if isSub(entry) && openSub === index}
          <div class="submenu" class:flip={subFlip} bind:this={subSurface} role="menu" tabindex="-1" aria-label={entry.label}
            style:translate={`0 ${subShift}px`}>
            {#each entry.submenu as child, childIndex (childIndex)}
              {#if child === 'divider'}<hr />{:else}{@render item(child, childIndex, true)}{/if}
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
    --menu-padding: 5px;
    padding: var(--menu-padding);
    color: var(--ink);
    background: var(--elevated);
    border: 0;
    border-radius: 10px;
    box-shadow: var(--raise-popover);
    font-size: var(--fs-13, 13px);
  }
  .context-menu {
    position: fixed;
    inset: auto;
    margin: 0;
    overflow: visible;
  }
  .submenu {
    position: absolute;
    z-index: 1;
    inset-inline-start: calc(100% - 4px);
    /* Absolute with an auto top sits right under its row; pull it up to align. */
    margin-block-start: calc(-1 * (var(--h-compact) + var(--menu-padding)));
    inline-size: max-content;
    min-inline-size: 11rem;
  }
  .submenu.flip { inset-inline-start: auto; inset-inline-end: calc(100% - 4px); }
  button {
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
    font-size: var(--fs-13, 13px);
    font-weight: 400;
    text-align: start;
    justify-content: stretch;
  }
  button:is(:hover, :focus-visible, .open):not(:disabled) {
    outline: none;
    background: var(--hover);
  }
  button.open:enabled, button:focus-visible:enabled { background: var(--selection); color: var(--accent); }
  button:active:enabled { background: var(--pressed); }
  button:disabled { color: var(--quiet); }
  button.danger:enabled { color: var(--danger); }
  button.danger:is(:hover, :focus-visible):not(:disabled) { background: var(--danger-tint); }
  button:is(.danger, .open, :focus-visible, :disabled) .menu-icon { color: inherit; }
  .menu-icon { display: inline-flex; color: var(--muted); }
  .menu-label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  button :global(.menu-chevron) { color: var(--quiet); margin-inline-end: -2px; }
  kbd {
    margin-inline-start: 6px;
    padding-inline: 5px;
    min-inline-size: 24px;
    border: 1px solid var(--line);
    border-radius: 4px;
    background: var(--surface);
    color: var(--muted);
    font: inherit;
    font-size: var(--fs-11);
    line-height: 16px;
    font-variant-numeric: tabular-nums;
    letter-spacing: .02em;
    text-align: center;
  }
  button:disabled kbd { color: inherit; }
  hr { margin: 4px 6px; border: 0; border-block-start: 1px solid var(--line); }
</style>
