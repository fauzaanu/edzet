<script lang="ts">
  import { CanvasRenderer, trackCanvasRender } from './canvasRenderer'
  import type { Scene } from './types'
  let { scene, mediaVersion = 0 }: { scene: Scene; mediaVersion?: number } = $props()
  let canvas: HTMLCanvasElement
  const renderer = new CanvasRenderer()
  $effect(() => {
    if (!canvas) return
    const task = renderer.render(canvas, scene, {
      scale: Math.min(1, 900 / Math.max(scene.artboard.width, scene.artboard.height)),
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
