<script lang="ts">
  import Modal from '../components/Modal.svelte'
  import { onMount } from 'svelte'
  import { errorMessage } from '../api/errors'
  import type { BrushStroke, Point } from '../../../bindings/edzet/internal/design/masking/models'

  let {
    imageSource,
    maskSource,
    inverted = false,
    onclose,
    onRefineMask,
  }: {
    imageSource: string
    maskSource: string
    inverted?: boolean
    onclose: () => void
    onRefineMask: (strokes: BrushStroke[]) => void | Promise<void>
  } = $props()

  let canvas: HTMLCanvasElement
  let mode = $state<'reveal' | 'erase'>('reveal')
  let size = $state(40)
  let maxSize = $state(100)
  let hardness = $state(75)
  let ready = $state(false)
  let busy = $state(false)
  let painting = $state(false)
  let error = $state('')
  let count = $state(0)
  const strokes: BrushStroke[] = []
  let pointerId: number | undefined
  let active: (BrushStroke & { points: Point[] }) | undefined
  let image: HTMLImageElement
  let matte: HTMLCanvasElement
  let preview: CanvasRenderingContext2D
  let overlay: CanvasRenderingContext2D
  let pixels: ImageData
  let base: Uint8ClampedArray
  let coverage: Uint8ClampedArray
  let sourceWidth = 1
  let sourceHeight = 1

  const overlayAlpha = (value: number) => (inverted ? value : 255 - value) * 0.55

  async function loadImage(source: string) {
    const img = new Image()
    img.src = source
    await img.decode()
    return img
  }

  function redraw() {
    overlay.putImageData(pixels, 0, 0)
    preview.clearRect(0, 0, canvas.width, canvas.height)
    preview.drawImage(image, 0, 0, canvas.width, canvas.height)
    preview.drawImage(matte, 0, 0)
  }

  onMount(() => {
    let disposed = false
    void Promise.all([loadImage(imageSource), loadImage(maskSource)])
      .then(([source, mask]) => {
        if (disposed) return
        image = source
        sourceWidth = mask.naturalWidth
        sourceHeight = mask.naturalHeight
        const scale = Math.min(1, 800 / Math.max(sourceWidth, sourceHeight))
        maxSize = Math.max(1, Math.round(Math.max(sourceWidth, sourceHeight) / 2))
        size = Math.min(size, maxSize)
        matte = document.createElement('canvas')
        canvas.width = matte.width = Math.max(1, Math.round(sourceWidth * scale))
        canvas.height = matte.height = Math.max(1, Math.round(sourceHeight * scale))
        const ctx = canvas.getContext('2d')
        const maskCtx = matte.getContext('2d', { willReadFrequently: true })
        if (!ctx || !maskCtx) throw new Error('The mask preview is unavailable')
        preview = ctx
        overlay = maskCtx
        overlay.drawImage(mask, 0, 0, canvas.width, canvas.height)
        pixels = overlay.getImageData(0, 0, canvas.width, canvas.height)
        base = new Uint8ClampedArray(canvas.width * canvas.height)
        coverage = new Uint8ClampedArray(base.length)
        for (let i = 0; i < base.length; i++) {
          const index = i * 4
          base[i] = (pixels.data[index] * pixels.data[index + 3]) / 255
          pixels.data[index] = 255
          pixels.data[index + 1] = 48
          pixels.data[index + 2] = 100
          pixels.data[index + 3] = overlayAlpha(base[i])
        }
        redraw()
        ready = true
      })
      .catch((cause) => {
        if (!disposed) error = errorMessage(cause)
      })
    return () => {
      disposed = true
    }
  })

  function pointAt(event: PointerEvent): Point {
    const rect = canvas.getBoundingClientRect()
    return {
      x: ((event.clientX - rect.left) * sourceWidth) / rect.width,
      y: ((event.clientY - rect.top) * sourceHeight) / rect.height,
    }
  }

  // Accumulate the maximum coverage per stroke, matching the mask service.
  function paintSegment(start: Point, end: Point, stroke: BrushStroke) {
    const { width, height } = canvas
    const sx = width / sourceWidth
    const sy = height / sourceHeight
    const { radius, hardness } = stroke
    const left = Math.max(0, Math.floor((Math.min(start.x, end.x) - radius) * sx))
    const right = Math.min(width, Math.ceil((Math.max(start.x, end.x) + radius) * sx))
    const top = Math.max(0, Math.floor((Math.min(start.y, end.y) - radius) * sy))
    const bottom = Math.min(height, Math.ceil((Math.max(start.y, end.y) + radius) * sy))
    const dx = end.x - start.x
    const dy = end.y - start.y
    const lengthSquared = dx * dx + dy * dy
    const inner = radius * hardness
    const target = stroke.mode === 'reveal' ? 255 : 0
    for (let y = top; y < bottom; y++) {
      const py = (y + 0.5) / sy - start.y
      for (let x = left; x < right; x++) {
        const px = (x + 0.5) / sx - start.x
        const along = Math.min(1, Math.max(0, (px * dx + py * dy) / (lengthSquared || 1)))
        const distance = Math.hypot(px - along * dx, py - along * dy)
        if (distance > radius) continue
        const amount = distance <= inner ? 255 : Math.round((255 * (radius - distance)) / (radius - inner))
        const i = y * width + x
        if (amount <= coverage[i]) continue
        coverage[i] = amount
        const value = Math.round((base[i] * (255 - amount) + target * amount) / 255)
        pixels.data[i * 4 + 3] = overlayAlpha(value)
      }
    }
  }

  function startStroke(event: PointerEvent) {
    if (!ready || busy || painting || event.button !== 0) return
    if (count >= 512) {
      error = 'Apply these strokes before adding more.'
      return
    }
    canvas.setPointerCapture(event.pointerId)
    pointerId = event.pointerId
    painting = true
    const point = pointAt(event)
    const matteMode = inverted ? (mode === 'reveal' ? 'erase' : 'reveal') : mode
    active = { mode: matteMode, radius: size / 2, hardness: hardness / 100, points: [point] }
    paintSegment(point, point, active)
    redraw()
  }

  function moveStroke(event: PointerEvent) {
    if (!active || pointerId !== event.pointerId) return
    const point = pointAt(event)
    const previous = active.points[active.points.length - 1]
    if (point.x === previous.x && point.y === previous.y) return
    active.points.push(point)
    paintSegment(previous, point, active)
    redraw()
  }

  function finishStroke(event: PointerEvent) {
    if (!active || pointerId !== event.pointerId) return
    if (event.type === 'pointerup') moveStroke(event)
    const target = active.mode === 'reveal' ? 255 : 0
    for (let i = 0; i < coverage.length; i++) {
      if (coverage[i]) base[i] = Math.round((base[i] * (255 - coverage[i]) + target * coverage[i]) / 255)
    }
    coverage.fill(0)
    strokes.push(active)
    count = strokes.length
    active = undefined
    pointerId = undefined
    painting = false
  }

  async function apply() {
    if (!count || busy || painting) return
    busy = true
    error = ''
    try {
      await onRefineMask(strokes)
      onclose()
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

<Modal title="Brush Refine" size="wide" {onclose} closable={!busy}>
  <div class="body">
    <fieldset aria-label="Brush" disabled={!ready || busy || painting}>
      <div class="modes" role="group" aria-label="Brush mode">
        <button
          type="button"
          class="quiet"
          aria-pressed={mode === 'reveal'}
          onclick={() => {
            mode = 'reveal'
          }}
        >
          Keep
        </button>
        <button
          type="button"
          class="quiet"
          aria-pressed={mode === 'erase'}
          onclick={() => {
            mode = 'erase'
          }}
        >
          Erase
        </button>
      </div>
      <label>
        Brush size <output>{size} px</output>
        <input type="range" min="1" max={maxSize} bind:value={size} />
      </label>
      <label>
        Hardness <output>{hardness}%</output>
        <input type="range" min="0" max="100" bind:value={hardness} />
      </label>
    </fieldset>
    {#if !ready && !error}<p role="status">Loading mask…</p>{/if}
    <p>Paint over the full image. Pink marks hidden areas.</p>
    <div class="viewport" hidden={!ready}>
      <canvas
        bind:this={canvas}
        aria-label="Mask preview. Pink marks the masked area."
        onpointerdown={startStroke}
        onpointermove={moveStroke}
        onpointerup={finishStroke}
        onpointercancel={finishStroke}
        onlostpointercapture={finishStroke}
      ></canvas>
    </div>
    {#if error}<p class="error" role="alert">{error}</p>{/if}
  </div>
  {#snippet footer()}
    <button type="button" class="ghost" disabled={busy} onclick={onclose}>Cancel</button>
    <button onclick={apply} class="primary" disabled={!count || busy || painting}>
      {busy ? 'Applying…' : 'Apply'}
    </button>
  {/snippet}
</Modal>

<style>
  .body {
    display: flex;
    flex-direction: column;
    gap: 12px;
    font-size: 13px;
  }
  p {
    margin: 0;
    color: var(--muted);
  }
  fieldset {
    margin: 0;
    padding: 0;
    border: 0;
    min-width: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px 16px;
  }
  .modes {
    display: flex;
    gap: 6px;
  }
  .modes button[aria-pressed='true'] {
    color: var(--accent);
    border-color: var(--accent);
    background: var(--pill);
  }
  label {
    flex: 1 1 120px;
    display: grid;
    grid-template-columns: 1fr auto;
  }
  label input {
    grid-column: 1 / -1;
    inline-size: 100%;
  }
  output {
    font-variant-numeric: tabular-nums;
    color: var(--ink);
  }
  .viewport {
    text-align: center;
    padding: 4px;
    background: var(--surface);
    border-radius: 6px;
  }
  canvas {
    max-inline-size: 100%;
    max-block-size: min(40vh, 305px);
    object-fit: contain;
    vertical-align: middle;
    touch-action: none;
    cursor: crosshair;
  }
  .error {
    color: var(--danger);
  }
</style>
