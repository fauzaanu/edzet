<script lang="ts">
  import { onMount } from 'svelte'
  import logoUrl from '../../../../build/icons/edzet.svg?inline'
  import { dissolve, drawOutro, normalizeOutro } from './outro'
  import type { OutroSpec, BackgroundSpec } from './types'

  let { spec, background, elapsed, miniature = false }: {
    spec:OutroSpec; background:BackgroundSpec; elapsed?:number; miniature?:boolean
  } = $props()
  let logo = $state<HTMLImageElement>()
  let node:HTMLCanvasElement
  let width = $state(0), height = $state(0)
  const normalized = $derived(normalizeOutro(spec))
  onMount(() => {
    const image = new Image()
    image.onload = () => logo = image
    image.src = logoUrl
    return () => { image.onload = null }
  })
  $effect(() => {
    if (!logo || !width || !height) return
    const density = miniature ? 2 : Math.min(2,devicePixelRatio)
    const w = Math.round(width*density), h = Math.round(height*density)
    if (node.width !== w) node.width = w
    if (node.height !== h) node.height = h
    const ctx = node.getContext('2d')
    if (ctx) drawOutro(ctx,logo,normalized,background,elapsed ?? normalized.durationMs*.51,miniature)
  })
</script>

<div class="card" style:opacity={elapsed === undefined ? 1 : dissolve(elapsed)}
  style:background={background.kind === 'solid' ? background.colors[0] : 'linear-gradient('+(background.angleDeg ?? 135)+'deg,'+background.colors.join(',')+')'}>
  <canvas bind:this={node} bind:clientWidth={width} bind:clientHeight={height} aria-label={normalized.title}></canvas>
</div>

<style>
  .card { position:absolute; inset:0; overflow:hidden; pointer-events:none }
  canvas { display:block; inline-size:100%; block-size:100% }
</style>
