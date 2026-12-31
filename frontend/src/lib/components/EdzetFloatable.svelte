<script lang="ts">
  import { winTitleBarHeight } from '../core/winChrome'
  import { onMount, type Snippet } from 'svelte'
  import { GripVertical } from '@lucide/svelte'
  import Button from '../ui/Button.svelte'
  import { placeDock, readPosition, savePosition, type Point } from './floatable'

  let { children }: { children: Snippet } = $props()
  let dock: HTMLDivElement
  let position = $state<Point>()
  let pinned: Point | undefined
  let drag: (Point & { id:number }) | undefined
  let views: Element[] = []

  function place(target = pinned, snap = false) {
    const obstacles = views.filter(v => v.checkVisibility({ visibilityProperty:true }))
      .map(v => v.getBoundingClientRect()).filter(r => r.width && r.height)
    const next = placeDock({ width:innerWidth, height:innerHeight, top:winTitleBarHeight }, dock.getBoundingClientRect(), obstacles, target, snap)
    if (position?.x !== next.x || position.y !== next.y) position = next
  }
  function pin(point?: Point) {
    pinned = point
    savePosition(localStorage, point)
    place()
  }
  function move(e: PointerEvent) {
    if (drag?.id === e.pointerId) place({ x:e.clientX - drag.x, y:e.clientY - drag.y })
  }
  function release(e: PointerEvent) {
    if (drag?.id !== e.pointerId) return
    drag = undefined
    if (e.type === 'pointercancel') return place()
    place(position, true)
    pin(position)
  }

  onMount(() => {
    pinned = readPosition(localStorage)
    const refresh = () => place()
    const resize = new ResizeObserver(refresh)
    resize.observe(dock)
    function scan() {
      const next = [...document.querySelectorAll('.browser-viewport')]
      for (const v of views) if (!next.includes(v)) resize.unobserve(v)
      for (const v of next) if (!views.includes(v)) resize.observe(v)
      views = next
      refresh()
    }
    scan()
    const mutation = new MutationObserver(records => {
      if (records.some(r => r.type === 'attributes' || [...r.addedNodes, ...r.removedNodes].some(n =>
        n instanceof Element && (n.matches('.browser-viewport') || n.querySelector('.browser-viewport'))))) scan()
    })
    mutation.observe(document.body, { subtree:true, childList:true, attributes:true, attributeFilter:['hidden','inert'] })
    window.addEventListener('resize', refresh)
    window.addEventListener('edzet:browser-bounds', refresh)
    return () => {
      resize.disconnect()
      mutation.disconnect()
      window.removeEventListener('resize', refresh)
      window.removeEventListener('edzet:browser-bounds', refresh)
    }
  })

  $effect(() => {
    if (position) window.dispatchEvent(new Event('edzet:floatable-move'))
  })
</script>

<div class="floatable" dir="ltr" bind:this={dock} style:visibility={position ? 'visible' : 'hidden'}
  style:inset-inline-start={(position?.x ?? 0) + 'px'} style:inset-block-start={(position?.y ?? 0) + 'px'}>
  <Button variant="plain" class="grip" aria-label="Move status controls" title="Drag to move · Double-click to reset"
    onpointerdown={e => {
      if (!position || e.button !== 0 || !e.isPrimary) return
      e.preventDefault()
      drag = { id:e.pointerId, x:e.clientX - position.x, y:e.clientY - position.y }
      e.currentTarget.setPointerCapture(e.pointerId)
    }}
    onpointermove={move} onpointerup={release} onpointercancel={release} ondblclick={() => pin()}
    onkeydown={e => {
      if (!position) return
      if (e.key === 'Home') return pin()
      if (!e.key.startsWith('Arrow')) return
      e.preventDefault()
      const { x,y } = position
      place({ x:x + (e.key === 'ArrowRight' ? 10 : e.key === 'ArrowLeft' ? -10 : 0),
        y:y + (e.key === 'ArrowDown' ? 10 : e.key === 'ArrowUp' ? -10 : 0) })
      pin(position)
    }}>
    <GripVertical size={16}/>
  </Button>
  {@render children()}
</div>

<style>
  .floatable {
    position:fixed; inline-size:max-content; display:flex; align-items:center; z-index:var(--z-rail); max-inline-size:calc(100vw - 12px);
    max-block-size:calc(100vh - var(--win-titlebar-h, 0px)); padding:3px 4px; border:1px solid var(--line); border-radius:var(--r-full);
    background:color-mix(in srgb,var(--elevated) 85%,transparent); backdrop-filter:blur(14px);
    box-shadow:var(--raise-popover); -webkit-app-region:no-drag;
  }
  .floatable :global(.grip) { flex:none; cursor:grab; touch-action:none; padding:2px; min-inline-size:22px; min-block-size:28px; color:var(--muted); border-radius:var(--r-full) }
  .floatable :global(.grip:is(:hover,:focus-visible)) { color:var(--ink); background:var(--pill) }
  .floatable :global(.grip:active) { cursor:grabbing }
  @media print { .floatable { display:none } }
</style>
