<script lang="ts">
  import { Button, Textarea } from '../ui'
  import { tick, untrack } from 'svelte'
  import { Minus, Plus, Scan, RotateCw } from '@lucide/svelte'
  import type { DesignEditor } from './design.svelte'
  import type { Layer, Scene } from './types'
  import { CanvasRenderer, transformed } from './canvasRenderer'
  import { localPoint, ancestors } from './shapes'
  import { editorType } from './typography'
  let { d, scene, mediaVersion = 0 }: { d: DesignEditor; scene: Scene; mediaVersion?: number } = $props()
  let width = $state(0),
    height = $state(0),
    canvas: HTMLCanvasElement,
    stage: HTMLDivElement,
    textarea = $state<HTMLTextAreaElement>()
  let temp = $state.raw<Layer[]>(),
    missing = $state(''),
    text = $state(''),
    space = $state(false)
  const renderer = new CanvasRenderer()
  const a = $derived(scene.artboard)
  const scale = $derived(Math.max(0.01, Math.min((width - 60) / a.width, (height - 96) / a.height)) * d.zoom)
  const ox = $derived((width - a.width * scale) / 2 + d.pan.x),
    oy = $derived((height - 32 - a.height * scale) / 2 + d.pan.y)
  const visible = $derived(transformed(temp ?? scene.layers))
  const editing = $derived(visible.find((v) => v.id === d.editing))
  let vx = $state<number>(),
    hy = $state<number>()
  let drag:
    | {
        id: number
        x: number
        y: number
        mode: string
        layer?: Layer
        pan: { x: number; y: number }
        start: Layer[]
      }
    | undefined
  const handles = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w']
  $effect(() => {
    const layers = temp ?? scene.layers
    const preview = d.effectPreview
    const next = { ...scene, layers: preview
      ? layers.map((l) => l.id === preview.id ? { ...l, effects: preview.effects } : l)
      : layers }
    const resolution = Math.min(
      2,
      Math.max(0.25, scale * devicePixelRatio),
      Math.sqrt(10000000 / (a.width * a.height)),
    )
    void renderer
      .render(canvas, next, { scale: resolution, zones: d.safe, editing: d.editing, revision: mediaVersion })
      .then((src) => {
        missing = src ?? ''
      })
      .catch(() => {
        missing = 'Image unavailable'
      })
  })
  function point(e: MouseEvent) {
    const r = stage.getBoundingClientRect()
    return { x: (e.clientX - r.left - ox) / scale, y: (e.clientY - r.top - oy) / scale }
  }
  function hit(e: MouseEvent) {
    const p = point(e)
    return [...visible].reverse().find((l) => {
      if (!l.visible || l.locked || l.kind === 'group') return false
      const q = localPoint(l, p.x, p.y)
      return q.x >= 0 && q.y >= 0 && q.x <= l.width && q.y <= l.height
    })
  }
  function down(e: PointerEvent, mode = 'move', layer?: Layer) {
    if (e.button > 1 || editing) return
    e.preventDefault()
    e.stopPropagation()
    stage.focus({ preventScroll: true })
    if (e.button === 1 || space || e.altKey) mode = 'pan'
    if (mode === 'move') {
      const l = hit(e)
      if (!l) {
        d.select('')
        mode = 'pan'
      } else {
        const root = ancestors(l, scene.layers).at(-1)
        const id = root && !d.selected.includes(l.id) ? root.id : l.id
        if (e.shiftKey || e.metaKey || e.ctrlKey) {
          d.select(id, true)
          return
        }
        if (!d.selected.includes(id)) d.select(id)
      }
    }
    if (mode !== 'pan' && (d.locked || !d.movable().length)) return
    stage.setPointerCapture(e.pointerId)
    drag = { id: e.pointerId, x: e.clientX, y: e.clientY, mode, layer, pan: { ...d.pan }, start: scene.layers }
  }
  function snap(lo: number, size: number, axis: 'x' | 'y') {
    const limit = axis === 'x' ? a.width : a.height
    const stops = [0, limit / 2, limit]
    for (const l of visible) {
      const skip = d.selected.includes(l.id) || ancestors(l, scene.layers).some((p) => d.selected.includes(p.id))
      if (!skip && l.visible) {
        const span = axis === 'x' ? l.width : l.height
        stops.push(l[axis], l[axis] + span / 2, l[axis] + span)
      }
    }
    let best = 5 / scale,
      guide: number | undefined,
      offset = 0
    for (const edge of [lo, lo + size / 2, lo + size])
      for (const stop of stops)
        if (Math.abs(edge - stop) < best) {
          best = Math.abs(edge - stop)
          guide = stop
          offset = stop - edge
        }
    if (axis === 'x') vx = guide
    else hy = guide
    return offset
  }
  function move(e: PointerEvent) {
    if (!drag || drag.id !== e.pointerId) return
    const { mode, pan, start } = drag
    let dx = (e.clientX - drag.x) / scale,
      dy = (e.clientY - drag.y) / scale
    if (mode === 'pan') {
      d.pan = { x: pan.x + dx * scale, y: pan.y + dy * scale }
      return
    }
    if (d.locked) return
    const items = d.movable(),
      primary = items.at(-1)
    if (!primary) return
    if (mode === 'move' && !e.ctrlKey) {
      const rp = visible.find((v) => v.id === primary.id) ?? primary
      dx += snap(rp.x + dx, rp.width, 'x')
      dy += snap(rp.y + dy, rp.height, 'y')
    }
    const updated = new Map<string, Layer>()
    for (const l of items) {
      let next = { ...l }
      const ancestorRot = ancestors(l, start).reduce((sum, p) => sum + (p.rotation || 0), 0)
      if (mode === 'move') {
        if (ancestorRot) {
          const rad = (ancestorRot * Math.PI) / 180,
            cos = Math.cos(rad),
            sin = Math.sin(rad)
          next.x += dx * cos + dy * sin
          next.y += -dx * sin + dy * cos
        } else {
          next.x += dx
          next.y += dy
        }
      } else if (mode === 'rotate') {
        const p = point(e),
          target = drag.layer ?? visible.find((v) => v.id === l.id) ?? l
        const angle =
          (Math.atan2(p.y - target.y - target.height / 2, p.x - target.x - target.width / 2) * 180) / Math.PI + 90
        next.rotation =
          (e.shiftKey ? Math.round(angle / 15) * 15 : angle) - (target.rotation || 0) + (l.rotation || 0)
      } else {
        const worldAngle = (((drag.layer?.rotation ?? ((l.rotation || 0) + ancestorRot)) || 0) * Math.PI) / 180,
          wcos = Math.cos(worldAngle),
          wsin = Math.sin(worldAngle)
        const u = dx * wcos + dy * wsin,
          v = -dx * wsin + dy * wcos
        const sx = mode.includes('e') ? 1 : mode.includes('w') ? -1 : 0,
          sy = mode.includes('s') ? 1 : mode.includes('n') ? -1 : 0
        next.width = Math.max(1, l.width + sx * u)
        next.height = Math.max(1, l.height + sy * v)
        const dw = next.width - l.width,
          dh = next.height - l.height
        const localAngle = ((l.rotation || 0) * Math.PI) / 180,
          lcos = Math.cos(localAngle),
          lsin = Math.sin(localAngle)
        next.x += (sx * dw * lcos - sy * dh * lsin - dw) / 2
        next.y += (sx * dw * lsin + sy * dh * lcos - dh) / 2
      }
      updated.set(l.id, next)
    }
    temp = start.map((l) => {
      if (updated.has(l.id)) return updated.get(l.id)!
      const parent = ancestors(l, start).find((p) => updated.has(p.id))
      if (!parent) return l
      const g = updated.get(parent.id)!,
        sx = g.width / parent.width,
        sy = g.height / parent.height
      return {
        ...l,
        x: g.x + (l.x - parent.x) * sx,
        y: g.y + (l.y - parent.y) * sy,
        width: l.width * sx,
        height: l.height * sy,
      }
    })
  }
  function cancelDrag() {
    drag = undefined
    vx = hy = undefined
    temp = undefined
    space = false
  }
  $effect(() => {
    if (!d.readOnly) return
    untrack(() => {
      if (drag) cancelDrag()
      if (d.editing && document.activeElement !== textarea) finish(true)
    })
  })
  async function end(e: PointerEvent) {
    if (!drag || drag.id !== e.pointerId) return
    drag = undefined
    vx = hy = undefined
    const pending = temp
    if (pending && e.type === 'pointerup' && !d.locked)
      await d.run(
        d.movable().map((l) => {
          const { x, y, width, height, rotation } = pending.find((v) => v.id === l.id)!
          return { op: 'update_layer', id: l.id, patch: { x, y, width, height, rotation: rotation || 0 } }
        }),
      )
    if (temp === pending) temp = undefined
  }
  async function edit(e: MouseEvent) {
    const l = hit(e)
    if (d.locked || l?.kind !== 'text') return
    d.select(l.id)
    d.editing = l.id
    text = l.content ?? ''
    await tick()
    textarea?.focus()
    textarea?.select()
  }
  function finish(save = true) {
    const id = d.editing
    d.editing = ''
    if (save && id && text !== scene.layers.find((l) => l.id === id)?.content) {
      void d.patch({ content: text }, id)
    } else {
      d.finishEditing()
    }
  }
  function zoom(factor: number) {
    d.zoom = Math.min(8, Math.max(0.2, d.zoom * factor))
  }
  function key(e: KeyboardEvent) {
    if (e.isComposing || editing || d.locked) return
    const k = e.key.toLowerCase(),
      mod = e.metaKey || e.ctrlKey,
      n = e.shiftKey ? 10 : 1
    if (k === ' ') space = true
    else if (mod && k === 'z') void d.undo(e.shiftKey)
    else if (mod && k === 'c') d.copy()
    else if (mod && k === 'd') {
      d.copy()
      void d.paste()
    } else if (mod && k === 'a') d.selected = scene.layers.filter((l) => !l.parentId && !l.locked).map((l) => l.id)
    else if (mod && k === 'g') void d.group()
    else if (k === 'escape') d.select('')
    else if (k === 'delete' || k === 'backspace') void d.delete()
    else if (k.startsWith('arrow'))
      void d.move(
        k === 'arrowleft' ? -n : k === 'arrowright' ? n : 0,
        k === 'arrowup' ? -n : k === 'arrowdown' ? n : 0,
      )
    else return
    e.stopPropagation()
    e.preventDefault()
  }
  function paste(e: ClipboardEvent) {
    if (editing || d.locked) return
    e.preventDefault()
    const file = e.clipboardData?.files[0]
    if (file) void d.upload(file)
    else void d.paste()
  }
  function box(l: Layer) {
    return (
      'left:' +
      l.x * scale +
      'px;top:' +
      l.y * scale +
      'px;width:' +
      l.width * scale +
      'px;height:' +
      l.height * scale +
      'px;transform:rotate(' +
      (l.rotation || 0) +
      'deg)'
    )
  }
</script>

<svelte:window onblur={cancelDrag} />

<!-- Keyboard focus stays on the composite drawing surface for nudge, paste and grouping. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  class="stage"
  role="application"
  aria-label="Design stage"
  tabindex="0"
  bind:this={stage}
  bind:clientWidth={width}
  bind:clientHeight={height}
  onpointerdown={down}
  onpointermove={move}
  onpointerup={end}
  onpointercancel={end}
  onlostpointercapture={(e) => {
    if (drag?.id === e.pointerId) cancelDrag()
  }}
  ondblclick={edit}
  onkeydown={key}
  onkeyup={() => (space = false)}
  onblur={() => (space = false)}
  onwheel={(e) => {
    e.preventDefault()
    zoom(Math.exp(-e.deltaY * 0.002))
  }}
  onpaste={paste}
  ondragover={(e) => e.preventDefault()}
  ondrop={(e) => {
    e.preventDefault()
    e.stopPropagation()
    const file = e.dataTransfer?.files[0]
    if (file) void d.upload(file)
  }}
>
  <!-- ui-ignore logical -- the canvas transform returns a physical screen X coordinate -->
  <div
    class="artboard"
    style:left={ox + 'px'}
    style:top={oy + 'px'}
    style:width={a.width * scale + 'px'}
    style:height={a.height * scale + 'px'}
  >
    <canvas bind:this={canvas} aria-label={a.altText || 'Artboard'}></canvas>
    {#each visible.filter((l) => l.visible && d.selected.includes(l.id) && l.id !== d.editing) as l (l.id)}
      <div class="selection" class:following={d.readOnly} style={box(l)}>
        {#if !l.locked && !d.locked && d.selected.length === 1}
          {#each handles as handle}
            <Button
              variant="plain" class="handle"
              data-handle={handle}
              aria-label={'Resize ' + handle}
              style={`cursor: ${handle}-resize`}
              onpointerdown={(e) => down(e, handle, l)}
            ></Button>
          {/each}
          <Button
            variant="plain" class="handle rotate"
            aria-label="Rotate"
            title="Rotate · Shift snaps to 15°"
            onpointerdown={(e) => down(e, 'rotate', l)}
          >
            <RotateCw size={12} />
          </Button>
        {/if}
      </div>
    {/each}
    {#if vx !== undefined}
      <!-- ui-ignore logical -- snap guides use the artboard X axis -->
      <i class="vertical" style:left={vx * scale + 'px'}></i>
    {/if}
    {#if hy !== undefined}<i class="horizontal" style:top={hy * scale + 'px'}></i>{/if}
    {#if editing}
      {@const style = editorType(editing, scale)}
      <Textarea
        aria-label="Edit layer text"
        bind:ref={textarea}
        bind:value={text}
        dir={style.dir}
        {@attach (node: HTMLTextAreaElement) => {
          node.style.cssText = box(editing)
          Object.assign(node.style, {
            font: style.font,
            lineHeight: style.lineHeight,
            color: editing.color ?? '',
            textAlign: editing.align || 'start',
            letterSpacing: style.spacing,
          })
        }}
        onblur={() => finish()}
        onkeydown={(e) => {
          e.stopPropagation()
          if (e.isComposing) return
          if (e.key === 'Escape') finish(false)
          if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') finish()
        }}></Textarea>
    {/if}
  </div>
  {#if missing}<span class="warning">Image unavailable · {missing}</span>{/if}
  <div class="zoom" role="group" aria-label="Zoom controls" onpointerdown={(e) => e.stopPropagation()}>
    <Button variant="ghost" title="Zoom out" aria-label="Zoom out" onclick={() => zoom(0.8)}>
      <Minus size={14} />
    </Button>
    <Button variant="ghost" title="Fit artboard" onclick={() => d.fit()}>
      <Scan size={14} />{Math.round(scale * 100)}%
    </Button>
    <Button variant="ghost" title="Zoom in" aria-label="Zoom in" onclick={() => zoom(1.25)}>
      <Plus size={14} />
    </Button>
  </div>
</div>

<style>
  .stage {
    position: relative;
    min-inline-size: 0;
    flex: 1;
    overflow: hidden;
    touch-action: none;
    outline: none;
    background: var(--bezel);
  }
  .artboard,
  .selection,
  .stage :global(textarea) {
    position: absolute;
    box-sizing: border-box;
  }
  .artboard {
    box-shadow: var(--paper-shadow);
  }
  canvas {
    width: 100%;
    height: 100%;
    display: block;
  }
  .selection {
    pointer-events: none;
    outline: 1.5px solid var(--accent-solid);
  }
  .following {
    box-shadow: var(--ui-ai-read-shadow);
  }
  .selection :global(.handle) {
    pointer-events: auto;
    position: absolute;
    padding: 0;
    min-height: 0;
    min-width: 0;
    min-block-size: 0;
    width: 9px;
    height: 9px;
    border-radius: var(--r-mark);
    box-shadow: none;
    background: var(--paper);
    border: 1.5px solid var(--accent-solid);
    /* ui-ignore logical -- resize handles follow the physical west and east edges of the artboard */
    left: 50%;
    top: 50%;
    transform: translate(-50%, -50%);
  }
  .selection :global([data-handle*='w']) {
    /* ui-ignore logical -- resize handles follow the physical west and east edges of the artboard */
    left: 0;
  }
  .selection :global([data-handle*='e']) {
    /* ui-ignore logical -- resize handles follow the physical west and east edges of the artboard */
    left: 100%;
  }
  .selection :global([data-handle*='n']) {
    top: 0;
  }
  .selection :global([data-handle*='s']) {
    top: 100%;
  }
  .selection :global(.rotate) {
    display: grid;
    place-items: center;
    top: -23px;
    width: 20px;
    height: 20px;
    border-radius: var(--r-circle);
    color: var(--accent);
    cursor: grab;
  }
  .stage :global(textarea) {
    resize: none;
    padding: 0;
    background: transparent;
    border: 0;
    border-radius: 0;
    outline: none;
    box-shadow: none;
    overflow: auto;
  }
  .vertical,
  .horizontal {
    position: absolute;
    pointer-events: none;
    background: var(--accent-solid);
  }
  .vertical {
    top: 0;
    height: 100%;
    width: 1px;
  }
  .horizontal {
    inset-inline-start: 0;
    width: 100%;
    height: 1px;
  }
  .zoom,
  .warning {
    position: absolute;
    bottom: 10px;
    background: var(--surface);
    border: 1px solid var(--line);
    border-radius: var(--ui-popup-radius);
    padding: 2px;
    display: flex;
    inset-inline-start: 50%;
    transform: translateX(-50%);
    font-size: var(--fs-12);
  }
  .warning {
    top: 8px;
    bottom: auto;
    padding: 5px;
    overflow-wrap: anywhere;
  }
  .zoom :global(button) {
    font-size: var(--fs-12);
    gap: 5px;
    padding: 4px 7px;
    min-block-size: 25px;
  }
</style>
