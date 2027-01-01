<script lang="ts">
  import { Button, FileInput, Select } from '../ui'
  import {
    ArrowDown,
    ArrowRight,
    ArrowUp,
    ArrowUpRight,
    Circle,
    Copy,
    Diamond,
    Eraser,
    ExternalLink,
    Eye,
    Frame,
    Grid2x2,
    Grip,
    Hand,
    ImagePlus,
    LayoutGrid,
    Lock,
    LockOpen,
    MousePointer2,
    Pencil,
    Plus,
    Ratio,
    RectangleHorizontal,
    Redo2,
    Shapes,
    Sparkles,
    Square,
    StickyNote,
    Trash,
    Triangle,
    Type,
    Undo2,
    Upload,
    Wand2,
  } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { listMedia } from '../api/presentations'
  import { browserFeature } from '../browser/feature.svelte'
  import { encodeMediaPath } from '../media'
  import { browserStore } from '../stores/browser.svelte'
  import type { AutoFlowMode } from './autoflow'
  import {
    NOTE_PALETTE,
    SHAPE_PALETTE,
    type ArrowHead,
    type BackgroundKind,
    type CanvasObject,
    type ConnectorRouting,
    type FrameObject,
    type NoteColor,
    type ShapeKind,
    type ShapePaletteKey,
    type ToolKind,
  } from './types'

  interface Props {
    activeTool: ToolKind
    readOnly?: boolean
    dark?: boolean
    canUndo?: boolean
    canRedo?: boolean
    background?: BackgroundKind
    penColor: string
    penWidth: number
    noteColor: NoteColor
    shapeKind: ShapeKind
    shapePalette: ShapePaletteKey
    connectorRouting: ConnectorRouting
    connectorEndArrow: ArrowHead
    selectedObjects: readonly CanvasObject[]
    frames: readonly FrameObject[]
    onselecttool: (tool: ToolKind) => void
    onopeninsert: () => void
    onundo?: () => void
    onredo?: () => void
    onbackground?: (bg: BackgroundKind) => void
    onpencolor: (color: string) => void
    onpenwidth: (width: number) => void
    onnotecolor: (color: NoteColor) => void
    onshapekind: (kind: ShapeKind) => void
    onshapepalette: (palette: ShapePaletteKey) => void
    onconnectorrouting: (routing: ConnectorRouting) => void
    onconnectorarrow: (arrow: ArrowHead) => void
    ontextstyle: (patch: { fontSize?: number; fontFamily?: string }) => void
    ontogglelock: () => void
    onduplicate: () => void
    onreorder: (action: 'front' | 'back' | 'forward' | 'backward') => void
    onattachframe: (frameId: string | null) => void
    ongroupframe?: () => void
    ondelete: () => void
    oninspectcard?: () => void
    onopencard?: () => void
    canFixImageRatio?: boolean
    imageRatioLocked?: boolean
    ontoggleimageratio?: () => void
    animateConnectors?: boolean
    ontoggleanimateconnectors?: () => void
    canAutoFlow?: boolean
    autoFlowSelection?: boolean
    onautoflow?: (mode: AutoFlowMode) => void
    mediaVersion?: number
    oninsertimage?: (assetPath: string, alt: string) => void
    onuploadimage?: (file: File) => void | Promise<void>
    onheightchange?: (height: number) => void
  }

  let {
    activeTool,
    readOnly = false,
    dark = false,
    canUndo = false,
    canRedo = false,
    background = 'dots',
    penColor,
    penWidth,
    noteColor,
    shapeKind,
    shapePalette,
    connectorRouting,
    connectorEndArrow,
    selectedObjects,
    frames,
    onselecttool,
    onopeninsert,
    onundo,
    onredo,
    onbackground,
    onpencolor,
    onpenwidth,
    onnotecolor,
    onshapekind,
    onshapepalette,
    onconnectorrouting,
    onconnectorarrow,
    ontextstyle,
    ontogglelock,
    onduplicate,
    onreorder,
    onattachframe,
    ongroupframe,
    ondelete,
    oninspectcard,
    onopencard,
    canFixImageRatio = false,
    imageRatioLocked = false,
    ontoggleimageratio,
    animateConnectors = true,
    ontoggleanimateconnectors,
    canAutoFlow = false,
    autoFlowSelection = false,
    onautoflow,
    mediaVersion = 0,
    oninsertimage,
    onuploadimage,
    onheightchange,
  }: Props = $props()

  let toolbarEl = $state<HTMLDivElement | null>(null)
  let showImagePopover = $state(false)
  let showAutoFlowPopover = $state(false)
  let loadingImages = $state(false)
  let imageLoadError = $state('')
  let vaultImages = $state<{ path: string; name: string }[]>([])
  let uploadInputEl = $state<HTMLInputElement>()

  $effect(() => {
    if ((!showAutoFlowPopover && !showImagePopover) || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    if (!showAutoFlowPopover) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        showAutoFlowPopover = false
        e.preventDefault()
        e.stopPropagation()
      }
    }
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target as HTMLElement | null
      if (target?.closest('.autoflow-popover, .autoflow-trigger')) return
      showAutoFlowPopover = false
    }
    window.addEventListener('keydown', onKeyDown, true)
    window.addEventListener('pointerdown', onPointerDown, true)
    return () => {
      window.removeEventListener('keydown', onKeyDown, true)
      window.removeEventListener('pointerdown', onPointerDown, true)
    }
  })

  $effect(() => {
    if ((readOnly || !canAutoFlow) && showAutoFlowPopover) {
      showAutoFlowPopover = false
    }
  })

  function toggleAutoFlowPopover() {
    if (readOnly || !canAutoFlow) return
    showImagePopover = false
    showAutoFlowPopover = !showAutoFlowPopover
  }

  function triggerAutoFlow(mode: AutoFlowMode) {
    showAutoFlowPopover = false
    onautoflow?.(mode)
  }

  $effect(() => {
    if (!showImagePopover) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        showImagePopover = false
        e.preventDefault()
        e.stopPropagation()
      }
    }
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target as HTMLElement | null
      if (target?.closest('.image-picker-popover, .add-image-trigger')) return
      showImagePopover = false
    }
    window.addEventListener('keydown', onKeyDown, true)
    window.addEventListener('pointerdown', onPointerDown, true)
    return () => {
      window.removeEventListener('keydown', onKeyDown, true)
      window.removeEventListener('pointerdown', onPointerDown, true)
    }
  })

  async function toggleImagePopover() {
    if (showImagePopover) {
      showImagePopover = false
      return
    }
    showAutoFlowPopover = false
    showImagePopover = true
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
    return mediaVersion > 0 ? `${base}?v=${mediaVersion}` : base
  }

  function altFromFilename(name: string): string {
    return name.replace(/\.[^.]+$/, '').replace(/[_-]+/g, ' ').trim() || 'image'
  }

  async function handleUploadFileChange(e: Event) {
    const input = e.currentTarget as HTMLInputElement
    const file = input.files?.[0]
    input.value = ''
    if (!file || !onuploadimage) return
    showImagePopover = false
    await onuploadimage(file)
  }

  $effect(() => {
    if (!toolbarEl || !onheightchange || typeof ResizeObserver === 'undefined') return
    const report = () => {
      if (!toolbarEl) return
      onheightchange(Math.round(toolbarEl.getBoundingClientRect().height))
    }
    report()
    const ro = new ResizeObserver(report)
    ro.observe(toolbarEl)
    return () => ro.disconnect()
  })

  const BG_CYCLE: readonly BackgroundKind[] = ['dots', 'grid', 'plain']
  function cycleBackground() {
    if (!onbackground) return
    const idx = BG_CYCLE.indexOf(background)
    onbackground(BG_CYCLE[(idx + 1) % BG_CYCLE.length])
  }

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

  const primarySelected = $derived(selectedObjects.length === 1 ? selectedObjects[0] : null)
  const canAddRichImage = $derived(
    !readOnly &&
    activeTool === 'select' &&
    Boolean(oninsertimage || onuploadimage) &&
    (primarySelected?.type === 'note' || primarySelected?.type === 'text'),
  )
  $effect(() => {
    if (!canAddRichImage && showImagePopover) {
      showImagePopover = false
    }
  })
  const hasSelection = $derived(selectedObjects.length > 0)
  const allLocked = $derived(hasSelection && selectedObjects.every(o => Boolean(o.locked)))
  const anyUnlocked = $derived(selectedObjects.some(o => !o.locked))
  const canAssignFrame = $derived(
    hasSelection &&
    selectedObjects.some(o => o.type !== 'frame') &&
    (frames.length > 0 || selectedObjects.some(o => Boolean(o.frameId))),
  )
  const currentFrameId = $derived.by(() => {
    const nonFrames = selectedObjects.filter(o => o.type !== 'frame')
    if (nonFrames.length === 0) return ''
    const first = nonFrames[0].frameId ?? ''
    return nonFrames.every(o => (o.frameId ?? '') === first) ? first : ''
  })

  const showPenProps = $derived(
    !readOnly && (activeTool === 'pen' || (activeTool === 'select' && primarySelected?.type === 'stroke')),
  )
  const showNoteProps = $derived(
    !readOnly && (activeTool === 'note' || (activeTool === 'select' && primarySelected?.type === 'note')),
  )
  const showShapeProps = $derived(
    !readOnly && (activeTool === 'shape' || (activeTool === 'select' && primarySelected?.type === 'shape')),
  )
  const showConnectorProps = $derived(
    !readOnly && (activeTool === 'connector' || (activeTool === 'select' && primarySelected?.type === 'connector')),
  )
  const showTextProps = $derived(
    !readOnly && activeTool === 'select' && primarySelected?.type === 'text',
  )
  const showCardActions = $derived(
    activeTool === 'select' && primarySelected?.type === 'card',
  )
  const showContextBar = $derived(
    showPenProps ||
    showNoteProps ||
    showShapeProps ||
    showConnectorProps ||
    showTextProps ||
    showCardActions ||
    (!readOnly && hasSelection),
  )

  const activePenColor = $derived(
    primarySelected?.type === 'stroke' ? (primarySelected.style?.strokeColor || penColor) : penColor,
  )
  const activePenWidth = $derived(
    primarySelected?.type === 'stroke' ? (primarySelected.style?.strokeWidth ?? penWidth) : penWidth,
  )
  const activeNoteColor = $derived(
    primarySelected?.type === 'note' ? ((primarySelected.style?.noteColor as NoteColor) || 'yellow') : noteColor,
  )
  const activeShapeKind = $derived(
    primarySelected?.type === 'shape' ? primarySelected.shape : shapeKind,
  )
  const activeShapePalette = $derived.by((): ShapePaletteKey | null => {
    if (primarySelected?.type !== 'shape') return shapePalette
    const fill = primarySelected.style?.fillColor?.toLowerCase()
    const border = primarySelected.style?.strokeColor?.toLowerCase()
    if (!fill && !border) return shapePalette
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
    primarySelected?.type === 'connector' ? (primarySelected.routing ?? 'curved') : connectorRouting,
  )
  const activeEndArrow = $derived(
    primarySelected?.type === 'connector' ? (primarySelected.endArrow ?? 'arrow') : connectorEndArrow,
  )
  const activeFontSize = $derived(
    primarySelected?.type === 'text' ? (primarySelected.style?.fontSize ?? 18) : 18,
  )
  const activeFontFamily = $derived(
    primarySelected?.type === 'text' ? (primarySelected.style?.fontFamily ?? 'sans') : 'sans',
  )
</script>

<div bind:this={toolbarEl} class="toolbar-stack" dir="ltr">
  <div class="tool-pill" role="toolbar" aria-label="Canvas tools">
    <Button
      variant="plain" class="tool-btn"
      aria-pressed={activeTool === 'select'}
      aria-label="Select tool"
      title="Select (V)"
      onclick={() => onselecttool('select')}
    >
      <MousePointer2 size={17} strokeWidth={1.75} />
    </Button>
    <Button
      variant="plain" class="tool-btn"
      aria-pressed={activeTool === 'hand'}
      aria-label="Hand pan tool"
      title="Hand pan (H or Space)"
      onclick={() => onselecttool('hand')}
    >
      <Hand size={17} strokeWidth={1.75} />
    </Button>

    <span class="pill-sep" aria-hidden="true"></span>

    <Button
      variant="plain" class="tool-btn"
      disabled={readOnly}
      aria-pressed={activeTool === 'pen'}
      aria-label="Pen tool"
      title="Pen (P)"
      onclick={() => onselecttool('pen')}
    >
      <Pencil size={17} strokeWidth={1.75} />
    </Button>
    <Button
      variant="plain" class="tool-btn"
      disabled={readOnly}
      aria-pressed={activeTool === 'eraser'}
      aria-label="Eraser tool"
      title="Eraser (E)"
      onclick={() => onselecttool('eraser')}
    >
      <Eraser size={17} strokeWidth={1.75} />
    </Button>

    <span class="pill-sep" aria-hidden="true"></span>

    <Button
      variant="plain" class="tool-btn"
      disabled={readOnly}
      aria-pressed={activeTool === 'text'}
      aria-label="Text tool"
      title="Text (T)"
      onclick={() => onselecttool('text')}
    >
      <Type size={17} strokeWidth={1.75} />
    </Button>
    <Button
      variant="plain" class="tool-btn"
      disabled={readOnly}
      aria-pressed={activeTool === 'note'}
      aria-label="Sticky note tool"
      title="Sticky note (N)"
      onclick={() => onselecttool('note')}
    >
      <StickyNote size={17} strokeWidth={1.75} />
    </Button>
    <Button
      variant="plain" class="tool-btn"
      disabled={readOnly}
      aria-pressed={activeTool === 'shape'}
      aria-label="Shape tool"
      title="Shape (S)"
      onclick={() => onselecttool('shape')}
    >
      <Shapes size={17} strokeWidth={1.75} />
    </Button>
    <Button
      variant="plain" class="tool-btn"
      disabled={readOnly}
      aria-pressed={activeTool === 'connector'}
      aria-label="Connector tool"
      title="Connector (A)"
      onclick={() => onselecttool('connector')}
    >
      <ArrowUpRight size={17} strokeWidth={1.75} />
    </Button>
    <Button
      variant="plain" class="tool-btn"
      disabled={readOnly}
      aria-pressed={activeTool === 'frame'}
      aria-label="Frame tool"
      title="Frame (F)"
      onclick={() => onselecttool('frame')}
    >
      <Frame size={17} strokeWidth={1.75} />
    </Button>

    <span class="pill-sep" aria-hidden="true"></span>

    <Button
      variant="plain" class="tool-btn"
      disabled={readOnly}
      aria-label="Insert card or import canvas"
      title="Insert vault card, web link, or import .canvas"
      onclick={onopeninsert}
    >
      <Plus size={18} strokeWidth={1.85} />
    </Button>

    {#if onundo || onredo || onbackground || ontoggleanimateconnectors || onautoflow}
      <span class="pill-sep" aria-hidden="true"></span>
    {/if}

    {#if onundo}
      <Button
        variant="plain" class="tool-btn"
        disabled={readOnly || !canUndo}
        aria-label="Undo"
        title="Undo (Cmd/Ctrl+Z)"
        onclick={onundo}
      >
        <Undo2 size={16} strokeWidth={1.75} />
      </Button>
    {/if}
    {#if onredo}
      <Button
        variant="plain" class="tool-btn"
        disabled={readOnly || !canRedo}
        aria-label="Redo"
        title="Redo (Cmd/Ctrl+Shift+Z)"
        onclick={onredo}
      >
        <Redo2 size={16} strokeWidth={1.75} />
      </Button>
    {/if}
    {#if onbackground}
      <Button
        variant="plain" class="tool-btn"
        disabled={readOnly}
        aria-label={`Board background: ${background}`}
        title={`Background: ${background} (click to switch dots / grid / plain)`}
        onclick={cycleBackground}
      >
        {#if background === 'grid'}
          <Grid2x2 size={16} strokeWidth={1.75} />
        {:else if background === 'plain'}
          <Square size={15} strokeWidth={1.75} />
        {:else}
          <Grip size={16} strokeWidth={1.75} />
        {/if}
      </Button>
    {/if}
    {#if ontoggleanimateconnectors}
      <Button
        variant="plain" class="tool-btn"
        disabled={readOnly}
        aria-pressed={animateConnectors}
        aria-label={animateConnectors ? 'Animate arrows: on' : 'Animate arrows: off'}
        title={animateConnectors ? 'Animate arrows: On (click to turn off)' : 'Animate arrows: Off (click to turn on)'}
        onclick={ontoggleanimateconnectors}
      >
        <Sparkles size={15} strokeWidth={1.75} />
      </Button>
    {/if}
    {#if onautoflow}
      <Button
        variant="plain" class="tool-btn autoflow-trigger"
        disabled={readOnly || !canAutoFlow}
        aria-expanded={showAutoFlowPopover}
        aria-pressed={showAutoFlowPopover}
        aria-haspopup="menu"
        aria-label={autoFlowSelection ? 'Auto-flow selection' : 'Auto-flow layout'}
        title={autoFlowSelection ? 'Auto-flow selection (⌘⇧L)' : 'Auto-flow layout (⌘⇧L)'}
        onclick={toggleAutoFlowPopover}
      >
        <LayoutGrid size={16} strokeWidth={1.75} />
      </Button>
    {/if}
  </div>

  {#if showContextBar}
    <div class="context-bar" role="toolbar" aria-label="Tool and selection properties">
      {#if showPenProps}
        <div class="ctx-group">
          {#each INK_COLORS as c (c.key)}
            {@const hex = dark ? c.dark : c.light}
            <Button
              variant="plain" class="swatch-btn"
              aria-pressed={(c.key === 'ink' && activePenColor === 'auto') || activePenColor.toLowerCase() === hex.toLowerCase()}
              aria-label={`Ink ${c.label}`}
              title={c.label}
              onclick={() => onpencolor(c.key === 'ink' ? 'auto' : hex)}
            >
              <span class="swatch-chip" style:background={hex}></span>
            </Button>
          {/each}
        </div>
        <span class="ctx-sep" aria-hidden="true"></span>
        <div class="ctx-group">
          {#each STROKE_WIDTHS as sw (sw.value)}
            <Button
              variant="plain" class="ctx-text-btn"
              aria-pressed={Math.abs(activePenWidth - sw.value) < 0.6}
              title={`${sw.label} stroke`}
              onclick={() => onpenwidth(sw.value)}
            >
              {sw.label}
            </Button>
          {/each}
        </div>
      {/if}

      {#if showNoteProps}
        <div class="ctx-group">
          {#each NOTE_KEYS as key (key)}
            {@const swatch = dark ? NOTE_PALETTE[key].dark : NOTE_PALETTE[key].light}
            <Button
              variant="plain" class="swatch-btn"
              aria-pressed={activeNoteColor === key}
              aria-label={`Note color ${key}`}
              title={key.charAt(0).toUpperCase() + key.slice(1)}
              onclick={() => onnotecolor(key)}
            >
              <span
                class="swatch-chip"
                style:background={swatch.fill}
                style:border-color={swatch.border}
              ></span>
            </Button>
          {/each}
        </div>
        {#if canAddRichImage}
          <span class="ctx-sep" aria-hidden="true"></span>
          <div class="ctx-group">
            <Button
              variant="plain" class="ctx-text-btn add-image-trigger"
              aria-expanded={showImagePopover}
              aria-pressed={showImagePopover}
              disabled={!anyUnlocked}
              title="Add image inside sticky note"
              onclick={() => void toggleImagePopover()}
            >
              <ImagePlus size={13} strokeWidth={1.75} />
              <span>Image</span>
            </Button>
          </div>
        {/if}
      {/if}

      {#if showShapeProps}
        <div class="ctx-group">
          {#each SHAPE_KINDS as sk (sk.kind)}
            <Button
              variant="plain" class="ctx-icon-btn"
              aria-pressed={activeShapeKind === sk.kind}
              aria-label={sk.label}
              title={sk.label}
              onclick={() => onshapekind(sk.kind)}
            >
              {#if sk.kind === 'rectangle'}
                <Square size={14} strokeWidth={1.75} />
              {:else if sk.kind === 'rounded'}
                <RectangleHorizontal size={14} strokeWidth={1.75} />
              {:else if sk.kind === 'pill'}
                <span class="pill-glyph" aria-hidden="true"></span>
              {:else if sk.kind === 'diamond'}
                <Diamond size={14} strokeWidth={1.75} />
              {:else if sk.kind === 'ellipse'}
                <Circle size={14} strokeWidth={1.75} />
              {:else}
                <Triangle size={14} strokeWidth={1.75} />
              {/if}
            </Button>
          {/each}
        </div>
        <span class="ctx-sep" aria-hidden="true"></span>
        <div class="ctx-group">
          {#each SHAPE_PALETTE_KEYS as pk (pk)}
            {@const swatch = dark ? SHAPE_PALETTE[pk].dark : SHAPE_PALETTE[pk].light}
            <Button
              variant="plain" class="swatch-btn"
              aria-pressed={activeShapePalette === pk}
              aria-label={`Shape style ${pk}`}
              title={pk.charAt(0).toUpperCase() + pk.slice(1)}
              onclick={() => onshapepalette(pk)}
            >
              <span
                class="swatch-chip"
                style:background={swatch.fill}
                style:border-color={swatch.border}
              ></span>
            </Button>
          {/each}
        </div>
      {/if}

      {#if showConnectorProps}
        <div class="ctx-group">
          {#each (['curved', 'straight', 'elbow'] as const) as r (r)}
            <Button
              variant="plain" class="ctx-text-btn"
              aria-pressed={activeRouting === r}
              onclick={() => onconnectorrouting(r)}
            >
              {r.charAt(0).toUpperCase() + r.slice(1)}
            </Button>
          {/each}
        </div>
        <span class="ctx-sep" aria-hidden="true"></span>
        <div class="ctx-group">
          {#each (['arrow', 'dot', 'none'] as const) as a (a)}
            <Button
              variant="plain" class="ctx-text-btn"
              aria-pressed={activeEndArrow === a}
              onclick={() => onconnectorarrow(a)}
            >
              {a === 'none' ? 'Plain' : a.charAt(0).toUpperCase() + a.slice(1)}
            </Button>
          {/each}
        </div>
      {/if}

      {#if showTextProps}
        <div class="ctx-group">
          {#each [{ label: 'S', size: 14 }, { label: 'M', size: 18 }, { label: 'L', size: 28 }] as fs (fs.size)}
            <Button
              variant="plain" class="ctx-text-btn"
              aria-pressed={Math.abs(activeFontSize - fs.size) <= 3}
              title={`Font size ${fs.size}px`}
              onclick={() => ontextstyle({ fontSize: fs.size })}
            >
              {fs.label}
            </Button>
          {/each}
        </div>
        <span class="ctx-sep" aria-hidden="true"></span>
        <div class="ctx-group">
          {#each (['sans', 'serif', 'mono'] as const) as ff (ff)}
            <Button
              variant="plain" class="ctx-text-btn"
              aria-pressed={activeFontFamily === ff}
              onclick={() => ontextstyle({ fontFamily: ff })}
            >
              {ff.charAt(0).toUpperCase() + ff.slice(1)}
            </Button>
          {/each}
        </div>
        {#if canAddRichImage}
          <span class="ctx-sep" aria-hidden="true"></span>
          <div class="ctx-group">
            <Button
              variant="plain" class="ctx-text-btn add-image-trigger"
              aria-expanded={showImagePopover}
              aria-pressed={showImagePopover}
              disabled={!anyUnlocked}
              title="Add image inside text block"
              onclick={() => void toggleImagePopover()}
            >
              <ImagePlus size={13} strokeWidth={1.75} />
              <span>Image</span>
            </Button>
          </div>
        {/if}
      {/if}

      {#if showCardActions}
        <div class="ctx-group">
          <Button
            variant="plain" class="ctx-text-btn"
            title="Inspect card (I)"
            onclick={() => oninspectcard?.()}
          >
            <Eye size={13} strokeWidth={1.75} />
            <span>Inspect</span>
          </Button>
          {#if primarySelected?.type === 'card'}
            <Button
              variant="plain" class="ctx-text-btn"
              title={primarySelected.cardKind === 'url' || primarySelected.cardKind === 'browser' ? 'Open in Browser' : 'Open linked source (Enter)'}
              onclick={() => onopencard?.()}
            >
              <ExternalLink size={13} strokeWidth={1.75} />
              <span>{primarySelected.cardKind === 'url' || primarySelected.cardKind === 'browser' ? 'Browser' : 'Open'}</span>
            </Button>
          {/if}
          {#if !readOnly && canFixImageRatio && ontoggleimageratio}
            <Button
              variant="plain" class="ctx-text-btn"
              aria-pressed={imageRatioLocked}
              disabled={!anyUnlocked}
              title={imageRatioLocked ? 'Fixed to image ratio — click to unlock free resize' : 'Fit card to image aspect ratio and lock ratio'}
              onclick={ontoggleimageratio}
            >
              <Ratio size={13} strokeWidth={1.75} />
              <span>Fix ratio</span>
            </Button>
          {/if}
        </div>
      {/if}

      {#if !readOnly && hasSelection}
        {#if showPenProps || showNoteProps || showShapeProps || showConnectorProps || showTextProps || showCardActions}
          <span class="ctx-sep" aria-hidden="true"></span>
        {/if}
        <div class="ctx-group">
          <Button
            variant="plain" class="ctx-icon-btn"
            aria-pressed={allLocked}
            aria-label={allLocked ? 'Unlock selection' : 'Lock selection'}
            title={allLocked ? 'Unlock' : 'Lock'}
            onclick={ontogglelock}
          >
            {#if allLocked}
              <Lock size={14} strokeWidth={1.75} />
            {:else}
              <LockOpen size={14} strokeWidth={1.75} />
            {/if}
          </Button>
          <Button
            variant="plain" class="ctx-icon-btn"
            disabled={!anyUnlocked}
            aria-label="Duplicate selection"
            title="Duplicate (Cmd/Ctrl+D)"
            onclick={onduplicate}
          >
            <Copy size={14} strokeWidth={1.75} />
          </Button>
          <Button
            variant="plain" class="ctx-icon-btn"
            disabled={!anyUnlocked}
            aria-label="Bring forward"
            title="Bring forward (])"
            onclick={() => onreorder('forward')}
          >
            <ArrowUp size={14} strokeWidth={1.75} />
          </Button>
          <Button
            variant="plain" class="ctx-icon-btn"
            disabled={!anyUnlocked}
            aria-label="Send backward"
            title="Send backward ([)"
            onclick={() => onreorder('backward')}
          >
            <ArrowDown size={14} strokeWidth={1.75} />
          </Button>

          {#if ongroupframe && selectedObjects.some(o => o.type !== 'frame')}
            <Button
              variant="plain" class="ctx-text-btn"
              disabled={!anyUnlocked}
              title="Group selected items into a new frame"
              onclick={ongroupframe}
            >
              <Frame size={13} strokeWidth={1.75} />
              <span>Group</span>
            </Button>
          {/if}

          {#if canAssignFrame}
            <Select
              class="frame-select"
              aria-label="Frame membership"
              title="Attach to or detach from a frame"
              value={currentFrameId}
              disabled={!anyUnlocked}
              onchange={(e) => onattachframe(e.currentTarget.value || null)}
            >
              <option value="">No frame</option>
              {#each frames as fr (fr.id)}
                <option value={fr.id}>{fr.title || 'Untitled frame'}</option>
              {/each}
            </Select>
          {/if}

          <Button
            variant="plain" class="ctx-icon-btn danger-btn"
            disabled={!anyUnlocked}
            aria-label="Delete selection"
            title="Delete (Backspace)"
            onclick={ondelete}
          >
            <Trash size={14} strokeWidth={1.75} />
          </Button>
        </div>
      {/if}
    </div>
  {/if}

  {#if showAutoFlowPopover && !readOnly && canAutoFlow && onautoflow}
    <div
      class="autoflow-popover"
      role="menu"
      tabindex="-1"
      aria-label={autoFlowSelection ? 'Auto-flow selection options' : 'Auto-flow layout options'}
      onpointerdown={(e) => e.stopPropagation()}
    >
      <div class="af-header">
        <span class="af-title">{autoFlowSelection ? 'Auto-flow selection' : 'Auto-flow layout'}</span>
        {#if autoFlowSelection}
          <span class="af-scope">Selection</span>
        {/if}
      </div>
      <div class="af-list">
        <Button
          variant="plain" class="af-option af-primary"
          role="menuitem"
          onclick={() => triggerAutoFlow('smart')}
        >
          <span class="af-icon"><Wand2 size={15} strokeWidth={1.8} /></span>
          <span class="af-copy">
            <span class="af-label-row">
              <span class="af-label">{autoFlowSelection ? 'Auto-flow selection' : 'Smart Auto-flow'}</span>
              <span class="af-kbd">⌘⇧L</span>
            </span>
            <span class="af-desc">Groups frames &amp; arrows, fits in one view</span>
          </span>
        </Button>
        <Button
          variant="plain" class="af-option"
          role="menuitem"
          onclick={() => triggerAutoFlow('flow-lr')}
        >
          <span class="af-icon"><ArrowRight size={15} strokeWidth={1.8} /></span>
          <span class="af-copy">
            <span class="af-label">Flow Left → Right</span>
            <span class="af-desc">Connected graph left to right</span>
          </span>
        </Button>
        <Button
          variant="plain" class="af-option"
          role="menuitem"
          onclick={() => triggerAutoFlow('flow-tb')}
        >
          <span class="af-icon"><ArrowDown size={15} strokeWidth={1.8} /></span>
          <span class="af-copy">
            <span class="af-label">Flow Top → Bottom</span>
            <span class="af-desc">Connected graph top to bottom</span>
          </span>
        </Button>
        <Button
          variant="plain" class="af-option"
          role="menuitem"
          onclick={() => triggerAutoFlow('grid')}
        >
          <span class="af-icon"><LayoutGrid size={15} strokeWidth={1.8} /></span>
          <span class="af-copy">
            <span class="af-label">Compact Grid</span>
            <span class="af-desc">Pack all items into one view</span>
          </span>
        </Button>
      </div>
    </div>
  {/if}

  {#if showImagePopover && canAddRichImage}
    <div
      class="image-picker-popover"
      role="dialog"
      tabindex="-1"
      aria-label="Insert image into selection"
      onpointerdown={(e) => e.stopPropagation()}
    >
      <div class="img-pop-header">
        <span class="img-pop-title">Vault images</span>
        {#if onuploadimage}
          <Button
            variant="plain" class="img-upload-btn"
            onclick={() => uploadInputEl?.click()}
          >
            <Upload size={12} strokeWidth={1.85} />
            <span>Upload image…</span>
          </Button>
          <FileInput
            bind:ref={uploadInputEl}
            accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml"
            hidden
            onchange={(e) => void handleUploadFileChange(e)}
          />
        {/if}
      </div>

      {#if loadingImages}
        <div class="img-pop-empty">Loading vault images…</div>
      {:else if imageLoadError}
        <div class="img-pop-empty img-pop-error" role="alert">{imageLoadError}</div>
      {:else if vaultImages.length === 0}
        <div class="img-pop-empty">No vault images yet. Upload or drop an image onto the note.</div>
      {:else}
        <div class="img-pop-scroll">
          <div class="img-pop-grid">
            {#each vaultImages as item (item.path)}
              <Button
                variant="plain" class="img-thumb-btn"
                title={item.name}
                onclick={() => {
                  showImagePopover = false
                  oninsertimage?.(item.path, altFromFilename(item.name))
                }}
              >
                <span class="img-thumb-inner">
                  <img
                    class="img-thumb-pic"
                    src={thumbUrl(item.path)}
                    alt={item.name}
                    loading="lazy"
                    draggable="false"
                  />
                  <span class="img-thumb-label">{item.name}</span>
                </span>
              </Button>
            {/each}
          </div>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .toolbar-stack {
    position: absolute;
    inset-block-start: 14px;
    inset-inline-start: 50%;
    transform: translateX(-50%);
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    z-index: var(--z-canvas-tools);
    pointer-events: none;
    max-inline-size: calc(100% - 28px);
  }

  .tool-pill,
  .context-bar {
    pointer-events: auto;
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 4px 6px;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    max-inline-size: 100%;
    overflow-x: auto;
  }

  .context-bar {
    padding: 4px 8px;
    border-radius: var(--r-control);
    gap: 6px;
  }

  .toolbar-stack :global(.tool-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 34px;
    block-size: 32px;
    min-block-size: 32px;
    padding: 0;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    white-space: nowrap;
  }

  .toolbar-stack :global(.tool-btn:hover:not(:disabled)) {
    background: var(--hover);
  }

  .toolbar-stack :global(.tool-btn[aria-pressed="true"]) {
    background: var(--selection);
    color: var(--accent);
  }

  .pill-sep {
    flex: none;
    inline-size: 1px;
    block-size: 20px;
    margin-inline: 4px;
    background: var(--line);
  }

  .ctx-sep {
    flex: none;
    inline-size: 1px;
    block-size: 18px;
    background: var(--line);
  }

  .ctx-group {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    flex: none;
  }

  .toolbar-stack :global(.swatch-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 24px;
    block-size: 24px;
    min-block-size: 24px;
    padding: 0;
    border: 1.5px solid transparent;
    border-radius: var(--r-full);
    background: transparent;
    white-space: nowrap;
  }

  .toolbar-stack :global(.swatch-btn:hover:enabled) {
    background: var(--hover);
  }

  .toolbar-stack :global(.swatch-btn[aria-pressed="true"]) {
    border-color: var(--accent-solid);
    background: var(--accent-tint);
  }

  .swatch-chip {
    display: block;
    inline-size: 14px;
    block-size: 14px;
    border-radius: var(--r-full);
    border: 1px solid var(--bezel);
  }

  .toolbar-stack :global(.ctx-icon-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 26px;
    block-size: 26px;
    min-block-size: 26px;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--ink);
    white-space: nowrap;
  }

  .toolbar-stack :global(.ctx-icon-btn:hover:not(:disabled)) {
    background: var(--hover);
  }

  .toolbar-stack :global(.ctx-icon-btn[aria-pressed="true"]) {
    background: var(--selection);
    color: var(--accent);
  }

  .toolbar-stack :global(.ctx-icon-btn.danger-btn:hover:not(:disabled)) {
    background: var(--danger-tint);
    color: var(--danger);
  }

  .toolbar-stack :global(.ctx-text-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    min-block-size: 26px;
    block-size: 26px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
  }

  .toolbar-stack :global(.ctx-text-btn:hover:not(:disabled)) {
    background: var(--hover);
  }

  .toolbar-stack :global(.ctx-text-btn[aria-pressed="true"]) {
    background: var(--selection);
    color: var(--accent);
  }

  .pill-glyph {
    display: inline-block;
    inline-size: 14px;
    block-size: 9px;
    border: 1.5px solid currentColor;
    border-radius: var(--r-full);
  }

  .toolbar-stack :global(.frame-select) {
    flex: none;
    max-inline-size: 140px;
    min-block-size: 26px;
    block-size: 26px;
    padding-block: 0;
    padding-inline: 8px 28px;
    border: 1px solid var(--line);
    border-radius: var(--r-chip);
    background-color: var(--surface);
    color: var(--ink);
    font-size: var(--fs-12);
    text-overflow: ellipsis;
  }

  .image-picker-popover {
    pointer-events: auto;
    inline-size: min(320px, calc(100vw - 32px));
    padding: 10px;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .img-pop-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .img-pop-title {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--muted);
  }

  .image-picker-popover :global(.img-upload-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    min-block-size: 26px;
    block-size: 26px;
    padding: 0 9px;
    border: 1px solid var(--bezel);
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
  }

  .image-picker-popover :global(.img-upload-btn:hover:enabled) {
    background: var(--hover);
  }

  .img-pop-empty {
    padding: 14px 8px;
    text-align: center;
    font-size: var(--fs-12);
    color: var(--quiet);
  }

  /* WebKit-safe scroll wrapper around grid */
  .img-pop-scroll {
    max-block-size: 210px;
    overflow-y: auto;
  }

  .img-pop-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    align-content: start;
    grid-auto-rows: max-content;
    gap: 6px;
  }

  .image-picker-popover :global(.img-thumb-btn) {
    display: block;
    inline-size: 100%;
    min-block-size: 0;
    padding: 4px;
    border: 1px solid var(--line);
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--ink);
    text-align: start;
  }

  .image-picker-popover :global(.img-thumb-btn:hover:enabled) {
    border-color: var(--accent-solid);
    background: var(--hover);
  }

  .img-thumb-inner {
    display: flex;
    flex-direction: column;
    gap: 4px;
    inline-size: 100%;
  }

  .img-thumb-pic {
    display: block;
    inline-size: 100%;
    block-size: 54px;
    object-fit: cover;
    border-radius: var(--r-paper);
    background: var(--paper);
  }

  .img-thumb-label {
    display: block;
    font-size: var(--fs-11);
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .autoflow-popover {
    pointer-events: auto;
    inline-size: min(296px, calc(100vw - 32px));
    padding: 8px;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .af-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 2px 6px;
  }

  .af-title {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--muted);
  }

  .af-scope {
    font-size: var(--fs-11);
    font-weight: 500;
    color: var(--accent);
    background: var(--accent-tint);
    padding: 1px 6px;
    border-radius: var(--r-chip);
  }

  .af-list {
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
  }

  .af-list :global(.af-option) {
    flex: none;
    display: flex;
    align-items: flex-start;
    justify-content: flex-start;
    gap: 10px;
    inline-size: 100%;
    min-block-size: 44px;
    padding: 7px 8px;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    text-align: start;
    white-space: normal;
  }

  .af-list :global(.af-option:hover:enabled) {
    background: var(--hover);
  }

  .af-list :global(.af-option:focus-visible) {
    outline: none;
    box-shadow: none;
    background: var(--hover);
  }

  .af-list :global(.af-option.af-primary) {
    background: var(--surface);
  }

  .af-list :global(.af-option.af-primary:hover:enabled),
  .af-list :global(.af-option.af-primary:focus-visible) {
    background: var(--selection);
  }

  .af-icon {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 26px;
    block-size: 26px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    margin-block-start: 1px;
  }

  .af-list :global(.af-option.af-primary .af-icon) {
    background: var(--accent-tint);
    color: var(--accent);
  }

  .af-copy {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .af-label-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .af-label {
    font-size: var(--fs-13);
    font-weight: 500;
    color: var(--ink);
    line-height: 1.25;
  }

  .af-kbd {
    flex: none;
    font-size: var(--fs-11);
    color: var(--quiet);
    font-family: var(--ui-font);
  }

  .af-desc {
    font-size: var(--fs-11);
    color: var(--muted);
    line-height: 1.3;
  }

  .img-pop-error {
    color: var(--danger);
  }
</style>
