<script lang="ts">
  import { tick } from 'svelte'
  import { contextMenu, type MenuAction } from '../stores/contextMenu.svelte'

  let surface = $state<HTMLDivElement>()
  let left = $state(0)
  let top = $state(0)

  const items = () => [...(surface?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])]

  $effect(() => {
    const menu = contextMenu.current
    const panel = surface
    if (!menu || !panel) return
    panel.showPopover()
    const edge = 8
    const { width, height } = panel.getBoundingClientRect()
    const viewportWidth = document.documentElement.clientWidth
    const viewportHeight = document.documentElement.clientHeight
    left = Math.max(edge, Math.min(menu.x, viewportWidth - width - edge))
    top = Math.max(edge, menu.y + height > viewportHeight - edge ? menu.y - height : menu.y)
    void tick().then(() => items()[0]?.focus({ preventScroll: true }))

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

  function keydown(event: KeyboardEvent) {
    if (event.isComposing) return
    if (event.key === 'Escape' || event.key === 'Tab') {
      event.preventDefault()
      event.stopPropagation()
      contextMenu.close()
      return
    }
    const list = items()
    const index = list.indexOf(document.activeElement as HTMLButtonElement)
    const next = { ArrowDown: index + 1, ArrowUp: index - 1, Home: 0, End: list.length - 1 }[event.key]
    if (next === undefined || !list.length) return
    event.preventDefault()
    list[(next + list.length) % list.length].focus()
  }

  function choose(entry: MenuAction) {
    contextMenu.close()
    void entry.run()
  }
</script>

{#if contextMenu.current}
  <div class="context-menu" bind:this={surface} popover="manual" role="menu" tabindex="-1" aria-label="Context menu"
    style:left={left + 'px'} style:top={top + 'px'} onkeydown={keydown} oncontextmenu={event => event.preventDefault()}>
    {#each contextMenu.current.entries as entry, index (index)}
      {#if entry === 'divider'}
        <hr />
      {:else}
        <button type="button" role="menuitem" class:danger={entry.danger} disabled={entry.disabled}
          onclick={() => choose(entry)}>
          <span class="menu-icon" aria-hidden="true">{#if entry.icon}<entry.icon size={14} strokeWidth={1.75} />{/if}</span>
          <span class="menu-label">{entry.label}</span>
          {#if entry.shortcut}<kbd>{entry.shortcut}</kbd>{/if}
        </button>
      {/if}
    {/each}
  </div>
{/if}

<style>
  .context-menu {
    position: fixed;
    inset: auto;
    margin: 0;
    min-inline-size: 13.5rem;
    max-inline-size: min(20rem, calc(100vw - 16px));
    padding: 4px;
    color: var(--ink);
    background: var(--glass);
    backdrop-filter: blur(24px) saturate(170%);
    border: 1px solid var(--bezel);
    border-radius: 10px;
    box-shadow: var(--raise-3);
    font-size: .8125rem;
  }
  button {
    display: grid;
    grid-template-columns: 18px minmax(0, 1fr) auto;
    gap: 8px;
    inline-size: 100%;
    min-block-size: 28px;
    padding: 3px 8px 3px 6px;
    border-radius: 6px;
    background: transparent;
    text-align: start;
    justify-content: stretch;
  }
  button:is(:hover, :focus-visible):not(:disabled) { outline: none; background: var(--accent-solid); color: var(--on-accent); }
  button:is(:hover, :focus-visible):not(:disabled) :is(.menu-icon, kbd) { color: inherit; }
  button.danger { color: var(--danger); }
  button.danger:is(:hover, :focus-visible):not(:disabled) { background: var(--danger-solid); color: #fff; }
  .menu-icon { display: inline-flex; color: var(--muted); }
  .menu-label { overflow: hidden; text-overflow: ellipsis; }
  kbd { color: var(--quiet); font: inherit; font-size: .75rem; letter-spacing: .02em; }
  hr { margin: 4px 6px; border: 0; border-block-start: 1px solid var(--line); }
</style>
