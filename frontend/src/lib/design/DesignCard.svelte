<script lang="ts">
  import { CanvasRenderer, trackCanvasRender } from './canvasRenderer'
  import type { Scene } from './types'
  let { scene, mediaVersion = 0, displayWidth, displayHeight }: {
    scene: Scene
    mediaVersion?: number
    displayWidth?: number
    displayHeight?: number
  } = $props()
  let canvas: HTMLCanvasElement
  const renderer = new CanvasRenderer()
  const scale = $derived.by(() => {
    const { width, height } = scene.artboard
    const requested = Math.min((displayWidth ?? width) / width, (displayHeight ?? height) / height)
    // Bucket zoom changes and bound the backing store to 16 megapixels.
    return Math.min(Math.ceil(requested * 4) / 4, 8192 / Math.max(width, height), Math.sqrt(16_000_000 / (width * height)))
  })
  $effect(() => {
    if (!canvas) return
    const task = renderer.render(canvas, scene, {
      scale,
      revision: mediaVersion,
    })
    trackCanvasRender(canvas, task)
  })
</script>

<div class="design-card">
  <canvas bind:this={canvas} data-design-card-canvas aria-label={scene.artboard.altText || 'Design preview'}></canvas>
</div>

<style>
  .design-card {
    display: block;
    background: var(--bezel);
    width: 100%;
    height: 100%;
    min-height: 0;
  }
  canvas {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: contain;
    pointer-events: none;
  }
</style>
