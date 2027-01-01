<script lang="ts">
  import { Button, FileInput, Select } from '../ui'
  import {
    ArrowDown,
    ArrowRight,
    ArrowUp,
    Circle,
    Copy,
    Diamond,
    ExternalLink,
    Eye,
    Frame,
    Grid2x2,
    Grip,
    ImagePlus,
    LayoutGrid,
    Lock,
    LockOpen,
    Ratio,
    RectangleHorizontal,
    Sparkles,
    Square,
    Trash,
    Triangle,
    Upload,
    Wand2,
  } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { listMedia } from '../api/presentations'
  import { encodeMediaPath } from '../media'
  import type { AutoFlowMode } from './autoflow'
  import { canvasRail } from './canvasRail.svelte'
  import {
    NOTE_PALETTE,
    SHAPE_PALETTE,
    type BackgroundKind,
    type NoteColor,
    type ShapeKind,
    type ShapePaletteKey,
  } from './types'

  const INK_COLORS = [
    { key: 'ink', label: 'Ink', light: '#1b1d21', dark: '#eff1f5' },
    { key: 'blue', label: 'Blue', light: '#1d4ed8', dark: '#60a5fa' },
    { key: 'coral', label: 'Coral', light: '#c2410c', dark: '#fb923c' },
    { key: 'green', label: 'Green', light: '#15803d', dark: '#4ade80' },
    { key: 'amber', label: 'Amber', light: '#b45309', dark: '#fbbf24' },
    { key: 'purple', label: 'Purple', light: '#7e22ce', dark: '#c084fc' },
  ] as const

  const STROKE_WIDTHS = [
    { label: 'Thin', value: 2 },
    { label: 'Medium', value: 3.5 },
    { label: 'Thick', value: 6 },
  ] as const

  const NOTE_KEYS: readonly NoteColor[] = ['yellow', 'blue', 'green', 'pink', 'purple', 'neutral']
  const SHAPE_PALETTE_KEYS: readonly ShapePaletteKey[] = ['blue', 'amber', 'mint', 'lavender', 'coral', 'neutral']
  const SHAPE_KINDS: readonly { kind: ShapeKind; label: string }[] = [
    { kind: 'rounded', label: 'Rounded box' },
    { kind: 'rectangle', label: 'Rectangle' },
    { kind: 'pill', label: 'Pill' },
    { kind: 'diamond', label: 'Diamond' },
    { kind: 'ellipse', label: 'Ellipse' },
    { kind: 'triangle', label: 'Triangle' },
  ]
  const BACKGROUNDS: readonly { id: BackgroundKind; label: string }[] = [
    { id: 'dots', label: 'Dots' },
    { id: 'grid', label: 'Grid' },
    { id: 'plain', label: 'Plain' },
  ]
  const AUTO_FLOW_MODES: readonly { mode: AutoFlowMode; label: string }[] = [
    { mode: 'smart', label: 'Smart flow' },
    { mode: 'flow-lr', label: 'Left to right' },
    { mode: 'flow-tb', label: 'Top to bottom' },
    { mode: 'grid', label: 'Clean grid' },
  ]

  let showImageDrawer = $state(false)
  let loadingImages = $state(false)
  let imageLoadError = $state('')
  let vaultImages = $state<{ path: string; name: string }[]>([])
  let uploadInputEl = $state<HTMLInputElement>()

  const primarySelected = $derived(
    canvasRail.selectedObjects.length === 1 ? canvasRail.selectedObjects[0] : null,
  )
  const hasSelection = $derived(canvasRail.selectedObjects.length > 0)
  const allLocked = $derived(hasSelection && canvasRail.selectedObjects.every(o => Boolean(o.locked)))
  const anyUnlocked = $derived(canvasRail.selectedObjects.some(o => !o.locked))
  const canAddRichImage = $derived(
    !canvasRail.readOnly &&
    (primarySelected?.type === 'note' || primarySelected?.type === 'text'),
  )
  const canAssignFrame = $derived(
    hasSelection &&
    canvasRail.selectedObjects.some(o => o.type !== 'frame') &&
    (canvasRail.frames.length > 0 || canvasRail.selectedObjects.some(o => Boolean(o.frameId))),
  )
  const currentFrameId = $derived.by(() => {
    const nonFrames = canvasRail.selectedObjects.filter(o => o.type !== 'frame')
    if (nonFrames.length === 0) return ''
    const first = nonFrames[0].frameId ?? ''
    return nonFrames.every(o => (o.frameId ?? '') === first) ? first : ''
  })

  const activePenColor = $derived(
    primarySelected?.type === 'stroke' ? (primarySelected.style?.strokeColor || canvasRail.penColor) : canvasRail.penColor,
  )
  const activePenWidth = $derived(
    primarySelected?.type === 'stroke' ? (primarySelected.style?.strokeWidth ?? canvasRail.penWidth) : canvasRail.penWidth,
  )
  const activeNoteColor = $derived(
    primarySelected?.type === 'note' ? ((primarySelected.style?.noteColor as NoteColor) || 'yellow') : canvasRail.noteColor,
  )
  const activeShapeKind = $derived(
    primarySelected?.type === 'shape' ? primarySelected.shape : canvasRail.shapeKind,
  )
  const activeShapePalette = $derived.by((): ShapePaletteKey | null => {
    if (primarySelected?.type !== 'shape') return canvasRail.shapePalette
    const fill = primarySelected.style?.fillColor?.toLowerCase()
    const border = primarySelected.style?.strokeColor?.toLowerCase()
    if (!fill && !border) return canvasRail.shapePalette
    for (const pk of SHAPE_PALETTE_KEYS) {
      const { light, dark: darkSwatch } = SHAPE_PALETTE[pk]
      if (
        (fill && (light.fill.toLowerCase() === fill || darkSwatch.fill.toLowerCase() === fill)) ||
        (border && (light.border.toLowerCase() === border || darkSwatch.border.toLowerCase() === border))
      ) {
        return pk
      }
    }
    return null
  })
  const activeRouting = $derived(
    primarySelected?.type === 'connector' ? (primarySelected.routing ?? 'curved') : canvasRail.connectorRouting,
  )
  const activeEndArrow = $derived(
    primarySelected?.type === 'connector' ? (primarySelected.endArrow ?? 'arrow') : canvasRail.connectorEndArrow,
  )
  const activeFontSize = $derived(
    primarySelected?.type === 'text' ? (primarySelected.style?.fontSize ?? 18) : 18,
  )
  const activeFontFamily = $derived(
    primarySelected?.type === 'text' ? (primarySelected.style?.fontFamily ?? 'sans') : 'sans',
  )

  $effect(() => {
    if (!canAddRichImage && showImageDrawer) {
      showImageDrawer = false
    }
  })

  async function toggleImageDrawer() {
    if (showImageDrawer) {
      showImageDrawer = false
      return
    }
    showImageDrawer = true
    loadingImages = true
    imageLoadError = ''
    try {
      const items = await listMedia('image')
      vaultImages = items.map(m => ({ path: m.path, name: m.name }))
    } catch (cause) {
      vaultImages = []
      imageLoadError = errorMessage(cause)
    } finally {
      loadingImages = false
    }
  }

  function thumbUrl(path: string): string {
    const base = `/edzet-media/${encodeMediaPath(path)}`
    return canvasRail.mediaVersion > 0 ? `${base}?v=${canvasRail.mediaVersion}` : base
  }

  function altFromFilename(name: string): string {
    return name.replace(/\.[^.]+$/, '').replace(/[_-]+/g, ' ').trim() || 'image'
  }

  async function handleUploadFileChange(e: Event) {
    const input = e.currentTarget as HTMLInputElement
    const file = input.files?.[0]
    input.value = ''
    if (!file) return
    showImageDrawer = false
    await canvasRail.uploadImage(file)
  }
</script>

<div class="canvas-options" data-canvas-options-panel>
  {#if !canvasRail.active}
    <p class="empty-note">Open a canvas board to adjust tool and board options.</p>
  {:else}
    <section class="opt-section">
      <h3 class="opt-title">Board</h3>
      <div class="opt-row" role="group" aria-label="Board background">
        {#each BACKGROUNDS as bg (bg.id)}
          <Button
            variant="ghost"
            size="sm"
            class="opt-chip"
            disabled={canvasRail.readOnly}
            aria-pressed={canvasRail.background === bg.id}
            onclick={() => canvasRail.setBackground(bg.id)}
          >
            {#if bg.id === 'grid'}<Grid2x2 size={13} strokeWidth={1.75} />
            {:else if bg.id === 'plain'}<Square size={12} strokeWidth={1.75} />
            {:else}<Grip size={13} strokeWidth={1.75} />{/if}
            <span>{bg.label}</span>
          </Button>
        {/each}
      </div>

      <div class="opt-row">
        <Button
          variant="ghost"
          size="sm"
          class="opt-chip full"
          disabled={canvasRail.readOnly}
          aria-pressed={canvasRail.animateConnectors}
          onclick={() => canvasRail.toggleAnimateConnectors()}
        >
          <Sparkles size={13} strokeWidth={1.75} />
          <span>Animate arrows</span>
          <span class="toggle-value">{canvasRail.animateConnectors ? 'On' : 'Off'}</span>
        </Button>
      </div>

      {#if !canvasRail.readOnly && canvasRail.canAutoFlow}
        <div class="opt-subsection">
          <span class="opt-sublabel">
            <LayoutGrid size={12} strokeWidth={1.75} aria-hidden="true" />
            {canvasRail.autoFlowSelection ? 'Auto-flow selection' : 'Auto-flow board'}
          </span>
          <div class="opt-grid">
            {#each AUTO_FLOW_MODES as item (item.mode)}
              <Button
                variant="ghost"
                size="sm"
                class="opt-chip"
                onclick={() => canvasRail.autoFlow(item.mode)}
              >
                {#if item.mode === 'smart'}<Wand2 size={12} strokeWidth={1.75} />{/if}
                <span>{item.label}</span>
              </Button>
            {/each}
          </div>
        </div>
      {/if}
    </section>

    {#if !canvasRail.readOnly}
      <section class="opt-section">
        <h3 class="opt-title">Pen</h3>
        <div class="swatch-row" role="group" aria-label="Pen color">
          {#each INK_COLORS as c (c.key)}
            {@const hex = canvasRail.dark ? c.dark : c.light}
            <Button
              variant="plain"
              class="swatch-btn"
              aria-pressed={(c.key === 'ink' && activePenColor === 'auto') || activePenColor.toLowerCase() === hex.toLowerCase()}
              aria-label={`Ink ${c.label}`}
              title={c.label}
              onclick={() => canvasRail.setPenColor(c.key === 'ink' ? 'auto' : hex)}
            >
              <span class="swatch-chip" style:background={hex}></span>
            </Button>
          {/each}
        </div>
        <div class="opt-row" role="group" aria-label="Pen stroke width">
          {#each STROKE_WIDTHS as sw (sw.value)}
            <Button
              variant="ghost"
              size="sm"
              class="opt-chip"
              aria-pressed={Math.abs(activePenWidth - sw.value) < 0.6}
              onclick={() => canvasRail.setPenWidth(sw.value)}
            >
              <span class="stroke-sample" aria-hidden="true" style:block-size={sw.value + 'px'}></span>
              {sw.label}
            </Button>
          {/each}
        </div>
      </section>

      <section class="opt-section">
        <h3 class="opt-title">Sticky Note</h3>
        <div class="swatch-row" role="group" aria-label="Sticky note color">
          {#each NOTE_KEYS as key (key)}
            {@const swatch = canvasRail.dark ? NOTE_PALETTE[key].dark : NOTE_PALETTE[key].light}
            <Button
              variant="plain"
              class="swatch-btn"
              aria-pressed={activeNoteColor === key}
              aria-label={`Note color ${key}`}
              title={key.charAt(0).toUpperCase() + key.slice(1)}
              onclick={() => canvasRail.setNoteColor(key)}
            >
              <span
                class="swatch-chip"
                style:background={swatch.fill}
                style:border-color={swatch.border}
              ></span>
            </Button>
          {/each}
        </div>
      </section>

      <section class="opt-section">
        <h3 class="opt-title">Shape</h3>
        <div class="opt-row" role="group" aria-label="Shape kind">
          {#each SHAPE_KINDS as sk (sk.kind)}
            <Button
              variant="ghost"
              size="sm"
              class="opt-icon-chip"
              aria-pressed={activeShapeKind === sk.kind}
              aria-label={sk.label}
              title={sk.label}
              onclick={() => canvasRail.setShapeKind(sk.kind)}
            >
              {#if sk.kind === 'rectangle'}<Square size={14} strokeWidth={1.75} />
              {:else if sk.kind === 'rounded'}<RectangleHorizontal size={14} strokeWidth={1.75} />
              {:else if sk.kind === 'pill'}<span class="pill-glyph" aria-hidden="true"></span>
              {:else if sk.kind === 'diamond'}<Diamond size={14} strokeWidth={1.75} />
              {:else if sk.kind === 'ellipse'}<Circle size={14} strokeWidth={1.75} />
              {:else}<Triangle size={14} strokeWidth={1.75} />{/if}
            </Button>
          {/each}
        </div>
        <div class="swatch-row" role="group" aria-label="Shape palette">
          {#each SHAPE_PALETTE_KEYS as pk (pk)}
            {@const swatch = canvasRail.dark ? SHAPE_PALETTE[pk].dark : SHAPE_PALETTE[pk].light}
            <Button
              variant="plain"
              class="swatch-btn"
              aria-pressed={activeShapePalette === pk}
              aria-label={`Shape style ${pk}`}
              title={pk.charAt(0).toUpperCase() + pk.slice(1)}
              onclick={() => canvasRail.setShapePalette(pk)}
            >
              <span
                class="swatch-chip"
                style:background={swatch.fill}
                style:border-color={swatch.border}
              ></span>
            </Button>
          {/each}
        </div>
      </section>

      <section class="opt-section">
        <h3 class="opt-title">Connector</h3>
        <div class="opt-row" role="group" aria-label="Connector routing">
          {#each (['curved', 'straight', 'elbow'] as const) as r (r)}
            <Button
              variant="ghost"
              size="sm"
              class="opt-chip"
              aria-pressed={activeRouting === r}
              onclick={() => canvasRail.setConnectorRouting(r)}
            >
              {r.charAt(0).toUpperCase() + r.slice(1)}
            </Button>
          {/each}
        </div>
        <div class="opt-row" role="group" aria-label="Connector end arrow">
          {#each (['arrow', 'dot', 'none'] as const) as a (a)}
            <Button
              variant="ghost"
              size="sm"
              class="opt-chip"
              aria-pressed={activeEndArrow === a}
              onclick={() => canvasRail.setConnectorEndArrow(a)}
            >
              {a === 'none' ? 'Plain' : a.charAt(0).toUpperCase() + a.slice(1)}
            </Button>
          {/each}
        </div>
      </section>
    {/if}

    {#if primarySelected?.type === 'text' && !canvasRail.readOnly}
      <section class="opt-section">
        <h3 class="opt-title">Text</h3>
        <div class="opt-row" role="group" aria-label="Text size">
          {#each [{ label: 'S', size: 14 }, { label: 'M', size: 18 }, { label: 'L', size: 28 }] as fs (fs.size)}
            <Button
              variant="ghost"
              size="sm"
              class="opt-chip"
              aria-pressed={Math.abs(activeFontSize - fs.size) <= 3}
              onclick={() => canvasRail.setTextStyle({ fontSize: fs.size })}
            >
              {fs.label}
            </Button>
          {/each}
        </div>
        <div class="opt-row" role="group" aria-label="Font family">
          {#each (['sans', 'serif', 'mono'] as const) as ff (ff)}
            <Button
              variant="ghost"
              size="sm"
              class="opt-chip"
              aria-pressed={activeFontFamily === ff}
              onclick={() => canvasRail.setTextStyle({ fontFamily: ff })}
            >
              {ff.charAt(0).toUpperCase() + ff.slice(1)}
            </Button>
          {/each}
        </div>
      </section>
    {/if}

    {#if canAddRichImage}
      <section class="opt-section">
        <h3 class="opt-title">Inline Image</h3>
        <div class="opt-row">
          <Button
            variant="ghost"
            size="sm"
            class="opt-chip full"
            disabled={!anyUnlocked}
            aria-expanded={showImageDrawer}
            onclick={() => void toggleImageDrawer()}
          >
            <ImagePlus size={13} strokeWidth={1.75} />
            <span>{showImageDrawer ? 'Hide vault images' : 'Insert image'}</span>
          </Button>
        </div>
        {#if showImageDrawer}
          <div class="image-drawer">
            <FileInput
              bind:ref={uploadInputEl}
              class="hidden-file-input"
              label="Upload image file"
              accept="image/*"
              onchange={handleUploadFileChange}
            />
            <Button variant="secondary" size="sm" onclick={() => uploadInputEl?.click()}>
              <Upload size={13} strokeWidth={1.75} />
              <span>Upload image</span>
            </Button>
            {#if loadingImages}
              <p class="empty-note">Loading images…</p>
            {:else if imageLoadError}
              <p class="error-note" role="alert">{imageLoadError}</p>
            {:else if vaultImages.length === 0}
              <p class="empty-note">No images in vault yet.</p>
            {:else}
              <div class="image-grid">
                {#each vaultImages as img (img.path)}
                  <Button
                    variant="plain"
                    class="image-thumb-btn"
                    title={img.name}
                    onclick={() => {
                      canvasRail.insertImage(img.path, altFromFilename(img.name))
                      showImageDrawer = false
                    }}
                  >
                    <span class="thumb-wrap">
                      <img src={thumbUrl(img.path)} alt={altFromFilename(img.name)} loading="lazy" />
                    </span>
                  </Button>
                {/each}
              </div>
            {/if}
          </div>
        {/if}
      </section>
    {/if}

    {#if hasSelection}
      <section class="opt-section">
        <h3 class="opt-title">Selection ({canvasRail.selectedCount})</h3>
        {#if primarySelected?.type === 'card'}
          <div class="opt-row">
            <Button variant="ghost" size="sm" class="opt-chip" onclick={() => canvasRail.inspectCard()}>
              <Eye size={13} strokeWidth={1.75} />
              <span>Inspect</span>
            </Button>
            <Button variant="ghost" size="sm" class="opt-chip" onclick={() => canvasRail.openCard()}>
              <ExternalLink size={13} strokeWidth={1.75} />
              <span>{primarySelected.cardKind === 'url' || primarySelected.cardKind === 'browser' ? 'Browser' : 'Open'}</span>
            </Button>
            {#if canvasRail.canFixImageRatio}
              <Button
                variant="ghost"
                size="sm"
                class="opt-chip"
                aria-pressed={canvasRail.imageRatioLocked}
                disabled={Boolean(primarySelected.locked)}
                onclick={() => canvasRail.toggleImageRatio()}
              >
                <Ratio size={13} strokeWidth={1.75} />
                <span>{canvasRail.imageRatioLocked ? 'Fixed' : 'Ratio'}</span>
              </Button>
            {/if}
          </div>
        {/if}

        {#if !canvasRail.readOnly}
          <div class="opt-grid">
            <Button variant="ghost" size="sm" class="opt-chip" aria-pressed={allLocked} onclick={() => canvasRail.toggleLock()}>
              {#if allLocked}<LockOpen size={13} strokeWidth={1.75} /><span>Unlock</span>
              {:else}<Lock size={13} strokeWidth={1.75} /><span>Lock</span>{/if}
            </Button>
            <Button variant="ghost" size="sm" class="opt-chip" disabled={!anyUnlocked} onclick={() => canvasRail.duplicate()}>
              <Copy size={13} strokeWidth={1.75} />
              <span>Duplicate</span>
            </Button>
            <Button variant="ghost" size="sm" class="opt-chip" disabled={!anyUnlocked} onclick={() => canvasRail.reorder('front')} title="Bring to front">
              <ArrowUp size={13} strokeWidth={1.75} />
              <span>Front</span>
            </Button>
            <Button variant="ghost" size="sm" class="opt-chip" disabled={!anyUnlocked} onclick={() => canvasRail.reorder('back')} title="Send to back">
              <ArrowDown size={13} strokeWidth={1.75} />
              <span>Back</span>
            </Button>
          </div>

          {#if canAssignFrame}
            <div class="opt-row">
              <Select
                aria-label="Assign frame"
                disabled={!anyUnlocked}
                value={currentFrameId}
                onchange={e => canvasRail.attachFrame(e.currentTarget.value || null)}
              >
                <option value="">No frame</option>
                {#each canvasRail.frames as frame (frame.id)}
                  <option value={frame.id}>{frame.title || 'Untitled frame'}</option>
                {/each}
              </Select>
              <Button variant="ghost" size="sm" class="opt-chip" disabled={!anyUnlocked} onclick={() => canvasRail.groupFrame()}>
                <Frame size={13} strokeWidth={1.75} />
                <span>Frame</span>
              </Button>
            </div>
          {/if}

          <div class="opt-row">
            <Button variant="danger" size="sm" disabled={!anyUnlocked} onclick={() => canvasRail.deleteSelection()}>
              <Trash size={13} strokeWidth={1.75} />
              <span>Delete</span>
            </Button>
            <Button variant="ghost" size="sm" class="opt-chip" onclick={() => canvasRail.openExport()}>
              <ArrowRight size={13} strokeWidth={1.75} />
              <span>Export</span>
            </Button>
          </div>
        {/if}
      </section>
    {/if}
  {/if}
</div>

<style>
  .canvas-options {
    /* Let the dock scroll the entire panel, including its trailing inset. */
    flex: none;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .opt-section {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-inline-size: 0;
  }
  .opt-section + .opt-section {
    padding-block-start: 10px;
    border-block-start: 1px solid var(--line);
  }

  .opt-title {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
  }

  .opt-subsection {
    display: flex;
    flex-direction: column;
    gap: 5px;
    margin-block-start: 4px;
  }
  .opt-sublabel {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
  }

  .opt-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--ui-row-gap);
  }

  .opt-grid, .opt-row[role="group"], .swatch-row {
    display: grid;
    gap: var(--ui-row-gap) 4px;
  }
  .opt-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .opt-row[role="group"], .swatch-row {
    grid-auto-flow: column;
    grid-auto-columns: minmax(0, 1fr);
  }

  .canvas-options :global(.opt-chip),
  .canvas-options :global(.opt-icon-chip) {
    flex: 1 1 auto;
    min-inline-size: 0;
    padding-inline: 3px;
    gap: 4px;
    font-size: var(--fs-12);
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--muted);
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .canvas-options :global(.opt-chip.full) {
    inline-size: 100%;
    padding-inline: 8px;
    gap: 6px;
    justify-content: flex-start;
  }
  .toggle-value { margin-inline-start: auto; }
  .stroke-sample {
    flex: none;
    inline-size: 12px;
    border-radius: var(--r-full);
    background: currentColor;
  }
  .canvas-options :global(button:is(:hover, :focus-visible):enabled) {
    background: var(--hover);
    color: var(--ink);
  }
  .canvas-options :global(.opt-chip[aria-pressed='true']:enabled),
  .canvas-options :global(.opt-icon-chip[aria-pressed='true']:enabled),
  .canvas-options :global(.swatch-btn[aria-pressed='true']:enabled) {
    background: var(--selection);
    border-color: var(--accent-solid);
    color: var(--accent);
  }
  .canvas-options :global(button[aria-pressed="true"]:is(:hover, :focus-visible):enabled) {
    background: color-mix(in srgb, var(--accent-solid) 20%, transparent);
  }

  .canvas-options :global(button.danger:is(:hover, :focus-visible):enabled) {
    background: var(--danger-tint);
    color: var(--danger);
  }

  .pill-glyph {
    display: inline-block;
    inline-size: 14px;
    block-size: 8px;
    border: 1.5px solid currentColor;
    border-radius: var(--r-full);
  }

  .canvas-options :global(.swatch-btn) {
    display: inline-grid;
    place-items: center;
    justify-self: center;
    inline-size: min(100%, var(--h-compact));
    block-size: var(--h-compact);
    padding: 0;
    border-radius: var(--r-full);
    border: 1px solid transparent;
    background: transparent;
  }
  .swatch-chip {
    display: block;
    inline-size: 18px;
    block-size: 18px;
    border-radius: var(--r-full);
    border: 1px solid var(--line);
  }

  .image-drawer {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 8px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .canvas-options :global(.hidden-file-input) {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .image-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 6px;
  }
  .canvas-options :global(.image-thumb-btn) {
    display: block;
    padding: 0;
    border-radius: var(--r-chip);
    border: 1px solid var(--line);
    background: var(--paper);
  }
  .thumb-wrap {
    display: flex;
    align-items: center;
    justify-content: center;
    block-size: 48px;
    overflow: hidden;
    border-radius: var(--r-chip);
  }
  .thumb-wrap img {
    inline-size: 100%;
    block-size: 100%;
    object-fit: cover;
    display: block;
  }

  .empty-note {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .error-note {
    margin: 0;
    color: var(--danger);
    font-size: var(--fs-12);
  }
</style>
