<script lang="ts">
  import { Browser } from '@wailsio/runtime'
  import { onDestroy } from 'svelte'
  import { safeMarkdownLink } from '../markdown'
  import { isThaanaText } from './geometry'
  import { renderCanvasRichHtml } from './richText'
  import {
    LIGHT_CANVAS_THEME,
    resolveNoteSwatch,
    type CameraState,
    type CanvasTheme,
    type NoteObject,
    type TextObject,
    type ToolKind,
  } from './types'

  type RichObject = NoteObject | TextObject

  interface Props {
    objects: readonly RichObject[]
    zIndexMap?: ReadonlyMap<string, number>
    camera: CameraState
    dark?: boolean
    theme?: CanvasTheme
    selectedIds: ReadonlySet<string>
    focusedId: string | null
    editingId: string | null
    draggingIds?: ReadonlySet<string>
    dropTargetId?: string | null
    activeTool: ToolKind
    readOnly?: boolean
    mediaVersion?: number
    onobjectpointerdown: (event: PointerEvent, obj: RichObject) => void
    onobjectdblclick: (event: MouseEvent, obj: RichObject) => void
    onobjectcontextmenu: (event: MouseEvent, obj: RichObject) => void
    ontoggletask: (obj: RichObject, taskIndex: number) => void
    onopenimage: (src: string, alt: string, obj: RichObject) => void
    onmeasureheights: (measurements: Map<string, number>) => void
  }

  let {
    objects,
    zIndexMap,
    camera,
    dark = false,
    theme = LIGHT_CANVAS_THEME,
    selectedIds,
    focusedId,
    editingId,
    draggingIds,
    dropTargetId = null,
    activeTool,
    readOnly = false,
    mediaVersion = 0,
    onobjectpointerdown,
    onobjectdblclick,
    onobjectcontextmenu,
    ontoggletask,
    onopenimage,
    onmeasureheights,
  }: Props = $props()

  // Pass pointer events through to Canvas2D for drawing, erasing, panning, and creation tools.
  const passThrough = $derived(
    activeTool === 'pen' ||
    activeTool === 'eraser' ||
    activeTool === 'hand' ||
    activeTool === 'connector' ||
    activeTool === 'frame' ||
    activeTool === 'shape' ||
    activeTool === 'text' ||
    activeTool === 'note',
  )

  const pendingMeasurements = new Map<string, number>()
  const lastReportedHeights = new Map<string, number>()
  let measureRafId = 0

  function queueHeightReport(id: string, neededHeight: number) {
    if (!Number.isFinite(neededHeight) || neededHeight <= 0) return
    const rounded = Math.ceil(neededHeight)
    if (lastReportedHeights.get(id) === rounded && !pendingMeasurements.has(id)) return
    pendingMeasurements.set(id, rounded)
    if (measureRafId) return
    measureRafId = requestAnimationFrame(() => {
      measureRafId = 0
      if (pendingMeasurements.size === 0) return
      const batch = new Map(pendingMeasurements)
      pendingMeasurements.clear()
      for (const [key, val] of batch) {
        lastReportedHeights.set(key, val)
      }
      onmeasureheights(batch)
    })
  }

  onDestroy(() => {
    if (measureRafId) {
      cancelAnimationFrame(measureRafId)
      measureRafId = 0
    }
    pendingMeasurements.clear()
    lastReportedHeights.clear()
  })

  // Prune height cache for unmounted objects
  $effect(() => {
    const liveIds = new Set(objects.map(o => o.id))
    for (const key of [...lastReportedHeights.keys()]) {
      if (!liveIds.has(key)) lastReportedHeights.delete(key)
    }
  })

  interface MeasureParams {
    id: string
    kind: 'note' | 'text'
    html: string
    width: number
    fontSize: number
  }

  function measureBody(node: HTMLElement, initial: MeasureParams) {
    let params = initial
    let observedImages: HTMLImageElement[] = []

    const measureNow = () => {
      // offsetHeight is layout height in unscaled world CSS pixels (zoom-independent).
      const borderPad = params.kind === 'note' ? 2 : 0
      const h = node.offsetHeight + borderPad
      if (h > 0) queueHeightReport(params.id, h)
    }

    const onImageLoad = () => {
      measureNow()
    }

    const bindImages = () => {
      for (const img of observedImages) {
        img.removeEventListener('load', onImageLoad)
      }
      observedImages = Array.from(node.querySelectorAll('img'))
      for (const img of observedImages) {
        if (!img.complete) {
          img.addEventListener('load', onImageLoad)
        }
      }
    }

    const ro = typeof ResizeObserver !== 'undefined'
      ? new ResizeObserver(() => measureNow())
      : null
    ro?.observe(node)
    bindImages()
    measureNow()

    return {
      update(next: MeasureParams) {
        const changed =
          next.id !== params.id ||
          next.html !== params.html ||
          next.width !== params.width ||
          next.fontSize !== params.fontSize
        params = next
        if (changed) {
          bindImages()
          measureNow()
        }
      },
      destroy() {
        ro?.disconnect()
        for (const img of observedImages) {
          img.removeEventListener('load', onImageLoad)
        }
        observedImages = []
      },
    }
  }

  function resolveFontCss(obj: RichObject): string {
    const defaultFam =
      obj.type === 'text' && (obj.style?.fontSize ?? 18) >= 24 ? 'serif' : 'sans'
    const fam = obj.style?.fontFamily ?? defaultFam
    switch (fam) {
      case 'serif':
        return theme.writingFont
      case 'mono':
        return theme.monoFont
      case 'hand':
        return theme.handFont
      case 'sans':
        return theme.uiFont
      default:
        return fam
    }
  }

  function nodeTransform(obj: RichObject): string {
    const screenX = (obj.x - camera.x) * camera.zoom
    const screenY = (obj.y - camera.y) * camera.zoom
    if (obj.rotation) {
      const cx = obj.width / 2
      const cy = obj.height / 2
      return `translate3d(${screenX}px, ${screenY}px, 0) scale(${camera.zoom}) translate(${cx}px, ${cy}px) rotate(${obj.rotation}deg) translate(${-cx}px, ${-cy}px)`
    }
    return `translate3d(${screenX}px, ${screenY}px, 0) scale(${camera.zoom})`
  }

  function isInteractiveTarget(target: EventTarget | null, altKey: boolean): boolean {
    if (!(target instanceof Element)) return false
    if (target.closest('input.canvas-task-checkbox, a[href], button.canvas-img-expand')) {
      return true
    }
    if (altKey && target.closest('img')) return true
    return false
  }

  function handleNodePointerDown(event: PointerEvent, obj: RichObject) {
    if (isInteractiveTarget(event.target, event.altKey)) {
      event.stopPropagation()
      return
    }
    onobjectpointerdown(event, obj)
  }

  function handleBodyClick(event: MouseEvent, obj: RichObject) {
    const target = event.target instanceof Element ? event.target : null
    if (!target) return

    const expandBtn = target.closest<HTMLButtonElement>('button.canvas-img-expand')
    if (expandBtn) {
      event.preventDefault()
      event.stopPropagation()
      const src = expandBtn.dataset.expandSrc || ''
      const alt = expandBtn.dataset.expandAlt || ''
      if (src) onopenimage(src, alt, obj)
      return
    }

    const img = target.closest<HTMLImageElement>('img')
    if (img && event.altKey) {
      event.preventDefault()
      event.stopPropagation()
      const src = img.getAttribute('src') || ''
      if (src) onopenimage(src, img.alt || '', obj)
      return
    }

    const anchor = target.closest<HTMLAnchorElement>('a[href]')
    if (anchor) {
      event.preventDefault()
      event.stopPropagation()
      const href = anchor.getAttribute('href') || ''
      if (safeMarkdownLink(href)) {
        void Browser.OpenURL(href)
      }
      return
    }

    if (target.closest('input.canvas-task-checkbox')) {
      event.stopPropagation()
    }
  }

  function handleBodyChange(event: Event, obj: RichObject) {
    const target = event.target
    if (!(target instanceof HTMLInputElement) || !target.classList.contains('canvas-task-checkbox')) {
      return
    }
    event.stopPropagation()
    if (readOnly || obj.locked) {
      target.checked = !target.checked
      return
    }
    const rawIdx = target.dataset.taskIndex
    const taskIndex = rawIdx !== undefined ? Number.parseInt(rawIdx, 10) : -1
    if (Number.isInteger(taskIndex) && taskIndex >= 0) {
      ontoggletask(obj, taskIndex)
    }
  }

  function isDisplayHeadingText(obj: RichObject): boolean {
    if (obj.type !== 'text') return false
    const size = obj.style?.fontSize ?? 18
    return size >= 24 && !obj.text.includes('\n') && !obj.text.trimStart().startsWith('#')
  }
</script>

<div class="rich-overlay-layer" class:pass-through={passThrough} class:select-mode={activeTool === 'select'} dir="ltr">
  {#each objects as obj (obj.id)}
    {@const isNote = obj.type === 'note'}
    {@const isEditing = editingId === obj.id}
    {@const selected = selectedIds.has(obj.id)}
    {@const focused = focusedId === obj.id && !selected}
    {@const dragging = Boolean(draggingIds?.has(obj.id))}
    {@const isDropTarget = dropTargetId === obj.id}
    {@const zIndex = zIndexMap?.get(obj.id)}
    {@const swatch = isNote ? resolveNoteSwatch(obj.style?.noteColor, dark, obj.style?.fillColor, obj.style?.textColor) : null}
    {@const fontSize = obj.style?.fontSize ?? (isNote ? 15 : 18)}
    {@const fontCss = resolveFontCss(obj)}
    {@const html = isEditing ? '' : renderCanvasRichHtml(obj.text, { kind: obj.type, dir: obj.dir ?? 'auto', mediaVersion })}
    {@const thaana = isThaanaText(obj.text)}
    {@const radius = isNote ? (obj.style?.cornerRadius ?? 8) : 6}
    <div
      class="canvas-rich-node"
      class:kind-note={isNote}
      class:kind-text={!isNote}
      class:selected
      class:focused
      class:editing={isEditing}
      class:dragging
      class:drop-target={isDropTarget}
      class:locked={Boolean(obj.locked)}
      class:read-only={readOnly || Boolean(obj.locked)}
      class:dark-theme={dark}
      data-object-id={obj.id}
      data-object-type={obj.type}
      style:width={`${obj.width}px`}
      style:height={`${obj.height}px`}
      style:z-index={zIndex}
      style:opacity={obj.style?.opacity !== undefined && obj.style.opacity < 1 ? obj.style.opacity : undefined}
      style:border-radius={`${radius}px`}
      style:transform={nodeTransform(obj)}
      style:--note-bg={swatch?.fill}
      style:--note-border={swatch?.border}
      style:--note-ink={swatch?.text}
      style:--rich-ink={isNote ? swatch?.text : (obj.style?.textColor || theme.ink)}
      style:--rich-font={fontCss}
      style:--rich-fs={`${fontSize}px`}
      style:text-align={obj.style?.textAlign ?? 'start'}
      role="group"
      aria-label={isNote ? 'Sticky note' : 'Text block'}
      onpointerdown={(e) => handleNodePointerDown(e, obj)}
      ondblclick={(e) => {
        if (isInteractiveTarget(e.target, e.altKey)) {
          e.stopPropagation()
          return
        }
        e.stopPropagation()
        onobjectdblclick(e, obj)
      }}
      oncontextmenu={(e) => {
        e.stopPropagation()
        onobjectcontextmenu(e, obj)
      }}
    >
      <div class="canvas-rich-surface" style:border-radius={`${radius}px`}>
        {#if !isEditing}
          <!-- svelte-ignore a11y_click_events_have_key_events -->
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div
            class="canvas-rich-body"
            class:is-thaana={thaana}
            class:display-heading={isDisplayHeadingText(obj)}
            class:empty-note={isNote && !obj.text.trim()}
            dir={obj.dir ?? 'auto'}
            lang={thaana ? 'dv' : undefined}
            use:measureBody={{ id: obj.id, kind: obj.type, html, width: obj.width, fontSize }}
            onclick={(e) => handleBodyClick(e, obj)}
            onchange={(e) => handleBodyChange(e, obj)}
          >
            {#if html}
              {@html html}
            {:else if isNote}
              <span class="empty-placeholder">Double-click to write…</span>
            {/if}
          </div>
        {/if}

        {#if isDropTarget}
          <div class="drop-target-badge" aria-hidden="true">Drop image</div>
        {/if}
      </div>
    </div>
  {/each}
</div>

<style>
  .rich-overlay-layer {
    position: absolute;
    inset: 0;
    pointer-events: none;
  }

  .canvas-rich-node {
    position: absolute;
    inset-block-start: 0;
    inset-inline-start: 0;
    transform-origin: 0 0;
    pointer-events: auto;
    user-select: none;
    -webkit-user-select: none;
    cursor: default;
  }

  .rich-overlay-layer.pass-through .canvas-rich-node {
    pointer-events: none;
  }

  .canvas-rich-surface {
    position: relative;
    inline-size: 100%;
    block-size: 100%;
    overflow: hidden;
    animation: rich-node-enter 160ms var(--ease, cubic-bezier(0.2, 0, 0, 1)) both;
    transition: box-shadow 140ms ease, border-color 140ms ease, background-color 140ms ease;
  }

  @keyframes rich-node-enter {
    from {
      opacity: 0;
      transform: scale(0.975);
    }
    to {
      opacity: 1;
      transform: scale(1);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .canvas-rich-surface {
      animation: none;
      transition: none;
    }
  }

  /* =========================================================================
     Tactile Sticky Note Surface
     ========================================================================= */
  .kind-note .canvas-rich-surface {
    background: linear-gradient(
      174deg,
      color-mix(in srgb, #ffffff 34%, var(--note-bg)) 0%,
      var(--note-bg) 44%,
      color-mix(in srgb, #000000 3.5%, var(--note-bg)) 100%
    );
    border: 1px solid color-mix(in srgb, var(--note-border) 74%, transparent);
    box-shadow:
      0 1px 2px rgb(16 24 40 / 7%),
      0 6px 16px -4px rgb(16 24 40 / 12%),
      inset 0 1px 0 rgb(255 255 255 / 58%);
  }

  .kind-note.dark-theme .canvas-rich-surface {
    background: linear-gradient(
      174deg,
      color-mix(in srgb, #ffffff 7%, var(--note-bg)) 0%,
      var(--note-bg) 46%,
      color-mix(in srgb, #000000 11%, var(--note-bg)) 100%
    );
    border-color: color-mix(in srgb, var(--note-border) 78%, transparent);
    box-shadow:
      0 1px 3px rgb(0 0 0 / 32%),
      0 8px 20px -4px rgb(0 0 0 / 44%),
      inset 0 1px 0 rgb(255 255 255 / 9%);
  }

  .select-mode .kind-note:not(.dragging):not(.editing):hover .canvas-rich-surface {
    box-shadow:
      0 2px 4px rgb(16 24 40 / 9%),
      0 10px 24px -5px rgb(16 24 40 / 16%),
      inset 0 1px 0 rgb(255 255 255 / 66%);
  }

  .select-mode .kind-note.dark-theme:not(.dragging):not(.editing):hover .canvas-rich-surface {
    box-shadow:
      0 2px 5px rgb(0 0 0 / 38%),
      0 12px 26px -5px rgb(0 0 0 / 54%),
      inset 0 1px 0 rgb(255 255 255 / 13%);
  }

  .kind-note.dragging .canvas-rich-surface {
    box-shadow:
      0 4px 10px rgb(16 24 40 / 12%),
      0 16px 34px -6px rgb(16 24 40 / 22%),
      inset 0 1px 0 rgb(255 255 255 / 65%);
  }

  .kind-note.dark-theme.dragging .canvas-rich-surface {
    box-shadow:
      0 4px 12px rgb(0 0 0 / 46%),
      0 18px 36px -6px rgb(0 0 0 / 62%),
      inset 0 1px 0 rgb(255 255 255 / 14%);
  }

  /* =========================================================================
     Refined Text Block Surface
     ========================================================================= */
  .kind-text .canvas-rich-surface {
    background: transparent;
    border: 1px solid transparent;
    overflow: visible;
  }

  .select-mode .kind-text:not(.editing):not(.selected):hover .canvas-rich-surface {
    border-color: var(--bezel);
    background: color-mix(in srgb, var(--paper) 34%, transparent);
  }

  /* Drop target highlight when dragging OS image files over a note/text */
  .canvas-rich-node.drop-target .canvas-rich-surface {
    border-color: var(--accent-solid);
    box-shadow:
      0 0 0 2px var(--accent-solid),
      0 0 0 6px var(--accent-tint);
  }

  .drop-target-badge {
    position: absolute;
    inset-block-end: 8px;
    inset-inline-end: 8px;
    padding: 2px 8px;
    border-radius: 999px;
    background: var(--accent-solid);
    color: var(--on-accent);
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.01em;
    pointer-events: none;
    box-shadow: 0 2px 6px rgb(0 0 0 / 22%);
  }

  /* =========================================================================
     Natural-Height Rich Body (measured by ResizeObserver in world CSS px)
     ========================================================================= */
  .canvas-rich-body {
    inline-size: 100%;
    block-size: auto;
    color: var(--rich-ink);
    font-family: var(--rich-font);
    font-size: var(--rich-fs);
    line-height: 1.48;
    overflow-wrap: break-word;
    word-break: break-word;
  }

  .kind-note .canvas-rich-body {
    padding: 14px 16px;
  }

  .kind-text .canvas-rich-body {
    padding: 2px 4px;
  }

  .canvas-rich-body.is-thaana {
    line-height: 1.68;
  }

  .canvas-rich-body.display-heading :global(p) {
    font-weight: 700;
    letter-spacing: -0.015em;
    line-height: 1.24;
  }

  .empty-placeholder {
    opacity: 0.42;
    font-size: 0.9em;
    font-style: italic;
  }

  /* =========================================================================
     Markdown Typography inside Notes & Text Blocks
     ========================================================================= */
  .canvas-rich-body :global(> :first-child) {
    margin-block-start: 0;
  }

  .canvas-rich-body :global(> :last-child) {
    margin-block-end: 0;
  }

  .canvas-rich-body :global(h1),
  .canvas-rich-body :global(h2),
  .canvas-rich-body :global(h3),
  .canvas-rich-body :global(h4) {
    margin: 0.65em 0 0.32em;
    font-weight: 700;
    line-height: 1.28;
    letter-spacing: -0.012em;
    color: inherit;
  }

  .canvas-rich-body :global(h1) { font-size: 1.38em; }
  .canvas-rich-body :global(h2) { font-size: 1.2em; }
  .canvas-rich-body :global(h3) { font-size: 1.06em; }
  .canvas-rich-body :global(h4) { font-size: 0.96em; }

  .kind-note .canvas-rich-body :global(h1:first-child),
  .kind-note .canvas-rich-body :global(h2:first-child),
  .kind-note .canvas-rich-body :global(h3:first-child) {
    margin-block-start: 0;
    padding-block-end: 0.34em;
    margin-block-end: 0.46em;
    border-block-end: 1px solid color-mix(in srgb, currentColor 13%, transparent);
  }

  .canvas-rich-body :global(p) {
    margin: 0 0 0.45em;
  }

  .canvas-rich-body :global(strong) {
    font-weight: 650;
  }

  .canvas-rich-body :global(em) {
    font-style: italic;
  }

  .canvas-rich-body :global(mark) {
    background: color-mix(in srgb, var(--accent-solid) 20%, transparent);
    color: inherit;
    padding: 0 3px;
    border-radius: 3px;
  }

  .canvas-rich-body :global(a) {
    color: var(--accent);
    text-decoration: underline;
    text-decoration-thickness: 1px;
    text-underline-offset: 2px;
    cursor: pointer;
  }

  .kind-note .canvas-rich-body :global(a) {
    color: inherit;
    font-weight: 500;
    text-decoration-color: color-mix(in srgb, currentColor 55%, transparent);
  }

  .canvas-rich-body :global(ul),
  .canvas-rich-body :global(ol) {
    margin: 0 0 0.48em;
    padding-inline-start: 1.25em;
  }

  .canvas-rich-body :global(li) {
    margin: 0.16em 0;
  }

  .canvas-rich-body :global(li > p) {
    margin: 0;
  }

  .canvas-rich-body :global(li.task-list-item) {
    position: relative;
    list-style: none;
    margin-inline-start: -1.25em;
    padding-inline-start: 1.38em;
  }

  .canvas-rich-body :global(input.canvas-task-checkbox) {
    position: absolute;
    inset-inline-start: 0;
    inset-block-start: 0.24em;
    inline-size: 14px;
    block-size: 14px;
    margin: 0;
    accent-color: var(--accent-solid);
    cursor: pointer;
  }

  .canvas-rich-node.read-only .canvas-rich-body :global(input.canvas-task-checkbox) {
    cursor: default;
    pointer-events: none;
  }

  .canvas-rich-body :global(li.task-list-item:has(input.canvas-task-checkbox:checked)) {
    opacity: 0.64;
    text-decoration: line-through;
    text-decoration-thickness: 1px;
  }

  /* Subtle metadata bracket pills */
  .canvas-rich-body :global(.canvas-meta-pill) {
    display: inline-flex;
    align-items: center;
    padding: 1px 7px;
    margin-inline-end: 4px;
    margin-block: 1px;
    border-radius: 999px;
    font-size: 0.75em;
    font-weight: 600;
    letter-spacing: 0.01em;
    line-height: 1.45;
    vertical-align: 0.04em;
    background: color-mix(in srgb, currentColor 10%, transparent);
    border: 1px solid color-mix(in srgb, currentColor 17%, transparent);
  }

  .canvas-rich-body :global(code) {
    font-family: var(--mono-font);
    font-size: 0.85em;
    padding: 1px 4px;
    border-radius: 4px;
    background: color-mix(in srgb, currentColor 9%, transparent);
  }

  .canvas-rich-body :global(pre) {
    margin: 0.48em 0;
    padding: 8px 10px;
    border-radius: 6px;
    background: color-mix(in srgb, currentColor 7%, transparent);
    border: 1px solid color-mix(in srgb, currentColor 12%, transparent);
    overflow-x: auto;
    font-family: var(--mono-font);
    font-size: 0.82em;
    line-height: 1.45;
  }

  .canvas-rich-body :global(pre code) {
    padding: 0;
    background: transparent;
    border-radius: 0;
    font-size: inherit;
  }

  .canvas-rich-body :global(blockquote) {
    margin: 0.48em 0;
    padding: 2px 0 2px 10px;
    border-inline-start: 2.5px solid color-mix(in srgb, currentColor 32%, transparent);
    opacity: 0.86;
  }

  .canvas-rich-body :global(hr) {
    border: 0;
    border-block-start: 1px solid color-mix(in srgb, currentColor 18%, transparent);
    margin: 0.58em 0;
  }

  .canvas-rich-body :global(.markdown-table) {
    margin: 0.48em 0;
    overflow-x: auto;
  }

  .canvas-rich-body :global(table) {
    border-collapse: collapse;
    inline-size: 100%;
    font-size: 0.86em;
  }

  .canvas-rich-body :global(th),
  .canvas-rich-body :global(td) {
    padding: 4px 7px;
    border: 1px solid color-mix(in srgb, currentColor 16%, transparent);
    text-align: start;
  }

  .canvas-rich-body :global(th) {
    font-weight: 600;
    background: color-mix(in srgb, currentColor 7%, transparent);
  }

  /* Embedded vault images with hover expand affordance */
  .canvas-rich-body :global(figure.markdown-media) {
    position: relative;
    margin: 0.52em 0;
    border-radius: 6px;
    overflow: hidden;
    background: color-mix(in srgb, currentColor 6%, transparent);
    border: 1px solid color-mix(in srgb, currentColor 12%, transparent);
  }

  .canvas-rich-body :global(figure.markdown-media img),
  .canvas-rich-body :global(p > img) {
    display: block;
    max-inline-size: 100%;
    inline-size: 100%;
    block-size: auto;
    max-block-size: 260px;
    object-fit: cover;
    border-radius: 5px;
  }

  .canvas-rich-body :global(button.canvas-img-expand) {
    position: absolute;
    inset-block-start: 6px;
    inset-inline-end: 6px;
    inline-size: 26px;
    block-size: 26px;
    min-block-size: 26px;
    padding: 0;
    border: 1px solid rgb(255 255 255 / 22%);
    border-radius: 6px;
    background: rgb(16 24 40 / 62%);
    color: #ffffff;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    opacity: 0;
    cursor: pointer;
    transition: opacity 140ms ease, background-color 140ms ease;
  }

  .canvas-rich-body :global(figure.markdown-media:hover button.canvas-img-expand),
  .canvas-rich-body :global(button.canvas-img-expand:focus-visible) {
    opacity: 1;
  }

  .canvas-rich-body :global(button.canvas-img-expand:hover) {
    background: rgb(16 24 40 / 82%);
  }
</style>
