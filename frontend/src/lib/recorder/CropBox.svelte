<script lang="ts">
  import { Button } from '../ui'
  import { handles, resizeCrop, type Handle } from './crop'
  import type { Rect } from './types'

  let { rect = $bindable(), ratio, width, height, cancel, apply }: {
    rect:Rect; ratio:number; width:number; height:number; cancel:()=>void; apply:()=>void
  } = $props()
  let surface: HTMLDivElement
  let drag: { id:number; x:number; y:number; start:Rect; handle:Handle } | undefined
  function start(e: PointerEvent & { currentTarget:HTMLButtonElement }, handle:Handle) {
    if (e.button || !e.isPrimary) return
    e.preventDefault()
    e.currentTarget.focus({ preventScroll:true })
    e.currentTarget.setPointerCapture(e.pointerId)
    drag = { id:e.pointerId, x:e.clientX, y:e.clientY, start:rect, handle }
  }
  function move(e: PointerEvent) {
    if (drag?.id !== e.pointerId) return
    const bounds = surface.getBoundingClientRect()
    rect = resizeCrop(drag.start, drag.handle, (e.clientX - drag.x)/bounds.width, (e.clientY - drag.y)/bounds.height, ratio)
  }
  function key(e: KeyboardEvent, handle:Handle) {
    if (e.key === 'Escape') return cancel()
    if (e.key === 'Enter') { e.preventDefault(); return apply() }
    if (!e.key.startsWith('Arrow')) return
    e.preventDefault()
    e.stopPropagation()
    const step = e.shiftKey ? 10 : 1
    rect = resizeCrop(rect, handle, (e.key === 'ArrowLeft' ? -step : e.key === 'ArrowRight' ? step : 0) / width,
      (e.key === 'ArrowUp' ? -step : e.key === 'ArrowDown' ? step : 0) / height, ratio)
  }
</script>

<div class="crop-surface" bind:this={surface} role="group" aria-label="Crop selection"
  onpointermove={move} onpointerup={() => drag = undefined} onpointercancel={() => drag = undefined}>
  <div class="crop" style:inset-inline-start={rect[0]*100+'%'} style:inset-block-start={rect[1]*100+'%'}
    style:inline-size={rect[2]*100+'%'} style:block-size={rect[3]*100+'%'}>
    <Button variant="plain" class="move" aria-label="Move crop" title="Drag or use arrow keys · Shift for 10 px"
      onpointerdown={e => start(e,'move')} onkeydown={e => key(e,'move')}/>
    {#each handles as handle}
      <Button variant="plain" class="handle" aria-label={'Resize crop ' + handle.toUpperCase()}
        style="cursor:{handle}-resize; inset-inline-start:{handle.includes('w') ? 0 : handle.includes('e') ? 100 : 50}%; inset-block-start:{handle.includes('n') ? 0 : handle.includes('s') ? 100 : 50}%"
        onpointerdown={e => start(e,handle)} onkeydown={e => key(e,handle)}/>
    {/each}
  </div>
</div>

<style>
  .crop-surface { position:absolute; inset:0; overflow:hidden; touch-action:none }
  .crop {
    position:absolute; color:var(--control-white); border:1px solid currentColor;
    --ui-crop-shadow:0 0 0 100vmax color-mix(in srgb,var(--shade) 58%,transparent); box-shadow:var(--ui-crop-shadow);
  }
  .crop :global(button) { position:absolute; padding:0; min-inline-size:0; min-block-size:0; touch-action:none }
  .crop :global(.move) {
    inset:0; cursor:move; inline-size:100%; block-size:100%; border:0;
    background:linear-gradient(to right,transparent calc(100% - 1px),color-mix(in srgb,var(--control-white) 32%,transparent) 0) 0 0 / 33.333% 100%,
      linear-gradient(to bottom,transparent calc(100% - 1px),color-mix(in srgb,var(--control-white) 32%,transparent) 0) 0 0 / 100% 33.333%;
  }
  .crop :global(.handle) { transform:translate(-50%,-50%); inline-size:20px; block-size:20px; display:grid; place-items:center }
  .crop :global(.handle)::after { content:''; inline-size:9px; block-size:9px; border-radius:var(--r-mark); background:var(--control-white); box-shadow:var(--raise-1) }
  .crop :global(.handle:is(:hover,:focus-visible))::after { background:var(--accent-solid) }
  .crop:focus-within { border-color:var(--accent-solid) }
</style>
