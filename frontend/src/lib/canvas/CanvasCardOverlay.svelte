<script lang="ts">
  import {
    AudioLines,
    ExternalLink,
    FileText,
    Film,
    Globe,
    Image as ImageIcon,
    Link2,
    Play,
    Presentation,
    RefreshCw,
    Table2,
    Trash,
    TriangleExclamationPoint,
  } from '@lucide/svelte'
  import SlideView from '../presentations/SlideView.svelte'
  import { encodeMediaPath } from '../media'
  import { studio } from '../stores/workspace.svelte'
  import {
    cardPreviewCache,
    cardPreviewCacheKey,
    resolveCardPreview,
    type DesktopCardPreview,
  } from './api'
  import { isThaanaText } from './geometry'
  import type { CameraState, CardObject, ToolKind } from './types'

  interface Props {
    canvasId: string
    vaultPath: string
    mediaVersion: number
    cards: readonly CardObject[]
    camera: CameraState
    selectedIds: ReadonlySet<string>
    focusedId: string | null
    activeTool: ToolKind
    readOnly?: boolean
    oncardpointerdown: (event: PointerEvent, card: CardObject) => void
    oncardcontextmenu: (event: MouseEvent, card: CardObject) => void
    onactivate: (card: CardObject, preview?: DesktopCardPreview) => void
    oninspect: (card: CardObject, preview?: DesktopCardPreview) => void
    onrelink: (card: CardObject) => void
    onremove: (card: CardObject) => void
    onopenparent: (card: CardObject) => void
    onpreviewschange?: (map: Map<string, DesktopCardPreview>) => void
  }

  let {
    canvasId,
    vaultPath,
    mediaVersion,
    cards,
    camera,
    selectedIds,
    focusedId,
    activeTool,
    readOnly = false,
    oncardpointerdown,
    oncardcontextmenu,
    onactivate,
    oninspect,
    onrelink,
    onremove,
    onopenparent,
    onpreviewschange,
  }: Props = $props()

  // Static waveform bars for audio card preview (matches mockup-desktop.png, never autoplays).
  const WAVE_BARS = [
    10, 22, 14, 30, 18, 36, 24, 14, 28, 40, 20, 12, 34, 26, 18, 38, 22, 16, 30, 14, 26, 36, 20,
    12, 28, 34, 18, 24, 14, 32, 20, 12,
  ]

  let previews = $state.raw<Map<string, DesktopCardPreview>>(new Map())
  const inFlight = new Set<string>()
  let lastVaultPath = ''

  const docVersions = $derived.by(() => {
    const map = new Map<string, number>()
    for (const doc of studio.documents) {
      map.set(doc.id, doc.version)
    }
    return map
  })

  // Pass pointer events straight through to Canvas2D for drawing, erasing, panning, and creation tools.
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

  function sourceVersionFor(card: CardObject): number | string {
    if (card.cardKind === 'media') return mediaVersion
    if (card.cardKind === 'url') return 0
    return card.docId ? (docVersions.get(card.docId) ?? 0) : 0
  }

  function publishPreview(cardId: string, preview: DesktopCardPreview) {
    const next = new Map(previews)
    next.set(cardId, preview)
    previews = next
    onpreviewschange?.(next)
  }

  async function fetchCardPreview(card: CardObject, cacheKey: string, force = false) {
    if (!force) {
      const cached = cardPreviewCache.get(cacheKey)
      if (cached) {
        if (previews.get(card.id) !== cached) publishPreview(card.id, cached)
        return
      }
    }
    if (inFlight.has(cacheKey)) return
    inFlight.add(cacheKey)
    try {
      const resolved = await resolveCardPreview(canvasId, card)
      cardPreviewCache.set(cacheKey, resolved)
      publishPreview(card.id, resolved)
    } catch {
      publishPreview(card.id, {
        objectId: card.id,
        status: 'unavailable',
        cardKind: card.cardKind,
        title: card.title,
        errorMessage: 'Unable to resolve preview',
      })
    } finally {
      inFlight.delete(cacheKey)
    }
  }

  $effect(() => {
    if (lastVaultPath && lastVaultPath !== vaultPath) {
      cardPreviewCache.invalidateVault(lastVaultPath)
      previews = new Map()
      onpreviewschange?.(previews)
    }
    lastVaultPath = vaultPath
  })

  $effect(() => {
    // Re-resolve visible cards when cards, vaultPath, mediaVersion, or doc versions change.
    const _v = vaultPath
    const _mv = mediaVersion
    const _dv = docVersions
    void _v
    void _mv
    void _dv
    for (const card of cards) {
      const key = cardPreviewCacheKey(vaultPath, card, sourceVersionFor(card))
      void fetchCardPreview(card, key, false)
    }
  })

  export function retryCard(card: CardObject) {
    const key = cardPreviewCacheKey(vaultPath, card, sourceVersionFor(card))
    if (card.docId) cardPreviewCache.invalidateSource(card.docId)
    if (card.asset) cardPreviewCache.invalidateSource(card.asset)
    void fetchCardPreview(card, key, true)
  }

  function badgeFor(card: CardObject, preview: DesktopCardPreview | undefined): string {
    if (card.cardKind === 'presentation') {
      if (preview?.presentation) {
        const idx = (preview.presentation.slideIndex ?? 0) + 1
        return `Slide ${idx} of ${preview.presentation.slideCount}`
      }
      return card.target?.mode === 'slide' ? (card.target.slideTitle || 'Slide') : 'Cover'
    }
    if (card.cardKind === 'document') {
      return preview?.document?.heading || card.target?.headingText || ''
    }
    if (card.cardKind === 'spreadsheet') {
      const sh = preview?.spreadsheet?.sheetName || card.target?.sheetName || ''
      const rng = preview?.spreadsheet?.rangeRef || card.target?.rangeRef || ''
      return sh && rng ? `${sh} · ${rng}` : sh || rng
    }
    if (card.cardKind === 'media') {
      const dur = preview?.media?.durationSec
      if (dur !== undefined && dur > 0) {
        const m = Math.floor(dur / 60)
        const s = Math.floor(dur % 60)
        return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
      }
      const mk = preview?.media?.mediaKind ?? card.target?.mediaKind
      return mk ? mk.charAt(0).toUpperCase() + mk.slice(1) : 'Media'
    }
    if (card.cardKind === 'url') {
      if (preview?.url?.host) return preview.url.host
      if (card.url) {
        try { return new URL(card.url).host } catch { return 'Link' }
      }
    }
    return ''
  }

  function resolvedSlideFor(card: CardObject, preview: DesktopCardPreview | undefined) {
    const deck = preview?.presentationDeck
    if (!deck || deck.slides.length === 0) return null
    const id = preview?.presentation?.resolvedSlideId || card.target?.slideId
    if (id) {
      const found = deck.slides.find(s => s.id === id)
      if (found) return found
    }
    const idx = preview?.presentation?.slideIndex ?? 0
    return deck.slides[idx] ?? deck.slides[0]
  }

  function mediaSrcFor(card: CardObject, preview: DesktopCardPreview | undefined): string {
    const base =
      preview?.media?.mediaUrl ||
      (card.asset ? `/edzet-media/${encodeMediaPath(card.asset)}` : '')
    if (!base) return ''
    return mediaVersion > 0 ? `${base}${base.includes('?') ? '&' : '?'}v=${mediaVersion}` : base
  }
</script>

<div class="card-overlay-layer" class:pass-through={passThrough} dir="ltr">
  {#each cards as card (card.id)}
    {@const preview = previews.get(card.id)}
    {@const status = preview?.status ?? 'loading'}
    {@const selected = selectedIds.has(card.id)}
    {@const focused = focusedId === card.id && !selected}
    {@const screenX = (card.x - camera.x) * camera.zoom}
    {@const screenY = (card.y - camera.y) * camera.zoom}
    {@const badge = badgeFor(card, preview)}
    {@const title = preview?.title || card.title || 'Untitled'}
    <div
      class="canvas-card"
      class:selected
      class:focused
      class:locked={Boolean(card.locked)}
      style:width={`${card.width}px`}
      style:height={`${card.height}px`}
      style:border-radius={`${card.style?.cornerRadius ?? 12}px`}
      style:transform={`translate(${screenX}px, ${screenY}px) scale(${camera.zoom})${card.rotation ? ` rotate(${card.rotation}deg)` : ''}`}
      role="group"
      aria-label={`${card.cardKind} card: ${title}`}
      onpointerdown={(e) => oncardpointerdown(e, card)}
      ondblclick={(e) => {
        e.stopPropagation()
        onactivate(card, preview)
      }}
      oncontextmenu={(e) => oncardcontextmenu(e, card)}
    >
      <div class="card-header">
        <span class="card-kind-icon" aria-hidden="true">
          {#if card.cardKind === 'presentation'}
            <Presentation size={14} strokeWidth={1.75} />
          {:else if card.cardKind === 'spreadsheet'}
            <Table2 size={14} strokeWidth={1.75} />
          {:else if card.cardKind === 'media'}
            {#if (preview?.media?.mediaKind ?? card.target?.mediaKind) === 'audio'}
              <AudioLines size={14} strokeWidth={1.75} />
            {:else if (preview?.media?.mediaKind ?? card.target?.mediaKind) === 'video'}
              <Film size={14} strokeWidth={1.75} />
            {:else}
              <ImageIcon size={14} strokeWidth={1.75} />
            {/if}
          {:else if card.cardKind === 'url'}
            <Globe size={14} strokeWidth={1.75} />
          {:else}
            <FileText size={14} strokeWidth={1.75} />
          {/if}
        </span>
        <span
          class="card-title"
          dir="auto"
          lang={isThaanaText(title) ? 'dv' : undefined}
        >
          {title}
        </span>
        {#if badge}
          <span class="card-badge" dir="auto">{badge}</span>
        {/if}
      </div>

      <div class="card-body">
        {#if status === 'missing_source'}
          <div class="broken-state">
            <div class="broken-head">
              <TriangleExclamationPoint size={15} strokeWidth={1.75} />
              <span>Linked source not found</span>
            </div>
            <div class="broken-actions">
              <button
                type="button"
                class="card-action-btn"
                onpointerdown={(e) => e.stopPropagation()}
                onclick={(e) => { e.stopPropagation(); retryCard(card) }}
              >
                <RefreshCw size={12} strokeWidth={1.75} />
                <span>Retry</span>
              </button>
              {#if !readOnly}
                <button
                  type="button"
                  class="card-action-btn"
                  onpointerdown={(e) => e.stopPropagation()}
                  onclick={(e) => { e.stopPropagation(); onrelink(card) }}
                >
                  <Link2 size={12} strokeWidth={1.75} />
                  <span>Relink</span>
                </button>
                <button
                  type="button"
                  class="card-action-btn danger"
                  onpointerdown={(e) => e.stopPropagation()}
                  onclick={(e) => { e.stopPropagation(); onremove(card) }}
                >
                  <Trash size={12} strokeWidth={1.75} />
                  <span>Remove</span>
                </button>
              {/if}
            </div>
          </div>
        {:else if status === 'missing_target'}
          <div class="broken-state">
            <div class="broken-head">
              <TriangleExclamationPoint size={15} strokeWidth={1.75} />
              <span>Linked target not found</span>
            </div>
            <div class="broken-actions">
              <button
                type="button"
                class="card-action-btn"
                onpointerdown={(e) => e.stopPropagation()}
                onclick={(e) => { e.stopPropagation(); onopenparent(card) }}
              >
                <ExternalLink size={12} strokeWidth={1.75} />
                <span>Open parent</span>
              </button>
              {#if !readOnly}
                <button
                  type="button"
                  class="card-action-btn"
                  onpointerdown={(e) => e.stopPropagation()}
                  onclick={(e) => { e.stopPropagation(); oninspect(card, preview) }}
                >
                  <span>Choose target</span>
                </button>
              {/if}
            </div>
          </div>
        {:else if status === 'unavailable'}
          <div class="broken-state">
            <div class="broken-head">
              <TriangleExclamationPoint size={15} strokeWidth={1.75} />
              <span>{preview?.errorMessage || 'Preview unavailable'}</span>
            </div>
          </div>
        {:else if card.cardKind === 'presentation'}
          {@const slide = resolvedSlideFor(card, preview)}
          {#if preview?.presentationDeck && slide}
            <div class="presentation-body">
              <SlideView
                deck={preview.presentationDeck}
                {slide}
                width={Math.max(120, card.width)}
                media="static"
                {mediaVersion}
              />
            </div>
          {:else}
            <div class="skeleton-lines">
              <span class="skel" style:width="72%"></span>
              <span class="skel" style:width="54%"></span>
            </div>
          {/if}
        {:else if card.cardKind === 'document'}
          {@const heading = preview?.document?.heading || card.target?.headingText || ''}
          {@const excerpt = preview?.document?.excerpt || card.description || ''}
          <div class="doc-body" data-selectable>
            {#if heading}
              <div
                class="doc-card-heading"
                dir="auto"
                lang={isThaanaText(heading) ? 'dv' : undefined}
              >
                {heading}
              </div>
            {/if}
            {#if excerpt}
              {#each excerpt.split(/\n+/) as para}
                <p
                  class="doc-card-excerpt"
                  dir="auto"
                  lang={isThaanaText(para) ? 'dv' : undefined}
                >
                  {para}
                </p>
              {/each}
            {:else if status === 'loading'}
              <div class="skeleton-lines">
                <span class="skel" style:width="82%"></span>
                <span class="skel" style:width="90%"></span>
                <span class="skel" style:width="64%"></span>
              </div>
            {:else}
              <p class="doc-card-empty">Empty document</p>
            {/if}
          </div>
        {:else if card.cardKind === 'spreadsheet'}
          {#if preview?.spreadsheet}
            {@const sp = preview.spreadsheet}
            <div class="sheet-body">
              <table class="card-sheet" dir={sp.rtl ? 'rtl' : 'ltr'}>
                <thead>
                  <tr>
                    <th class="sheet-corner"></th>
                    {#each sp.colLabels as col}
                      <th>{col}</th>
                    {/each}
                  </tr>
                </thead>
                <tbody>
                  {#each sp.cells as row, rIdx}
                    <tr>
                      <th class="sheet-row-num">{sp.rowLabels[rIdx] ?? rIdx + 1}</th>
                      {#each row as cell}
                        <td class:numeric={cell.numeric} class:formula={cell.formula}>
                          {cell.display}
                        </td>
                      {/each}
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {:else}
            <div class="skeleton-lines">
              <span class="skel" style:width="88%"></span>
              <span class="skel" style:width="76%"></span>
              <span class="skel" style:width="84%"></span>
            </div>
          {/if}
        {:else if card.cardKind === 'media'}
          {@const mk = preview?.media?.mediaKind ?? (card.target?.mediaKind as 'image' | 'audio' | 'video' | undefined) ?? 'image'}
          {#if mk === 'image'}
            {@const imgSrc = mediaSrcFor(card, preview)}
            <div class="media-img-body">
              {#if imgSrc}
                <img src={imgSrc} alt={title} draggable="false" />
              {/if}
            </div>
          {:else if mk === 'audio'}
            <div class="audio-card-body">
              <button
                type="button"
                class="audio-play-btn"
                aria-label={`Open audio viewer for ${title}`}
                onpointerdown={(e) => e.stopPropagation()}
                onclick={(e) => { e.stopPropagation(); onactivate(card, preview) }}
              >
                <Play size={16} strokeWidth={1.75} />
              </button>
              <svg class="waveform-svg" viewBox="0 0 256 44" aria-hidden="true">
                {#each WAVE_BARS as h, idx}
                  <rect
                    x={idx * 8 + 2}
                    y={(44 - h) / 2}
                    width="3"
                    height={h}
                    rx="1.5"
                  />
                {/each}
              </svg>
            </div>
          {:else}
            <div class="video-card-body">
              {#if preview?.media?.posterUrl}
                <img
                  class="video-poster"
                  src={preview.media.posterUrl}
                  alt={title}
                  draggable="false"
                />
              {/if}
              <button
                type="button"
                class="video-play-pill"
                aria-label={`Open video viewer for ${title}`}
                onpointerdown={(e) => e.stopPropagation()}
                onclick={(e) => { e.stopPropagation(); onactivate(card, preview) }}
              >
                <Play size={18} strokeWidth={1.75} />
              </button>
            </div>
          {/if}
        {:else if card.cardKind === 'url'}
          <div class="url-card-body" data-selectable>
            <div class="url-card-host">{preview?.url?.host || badge || 'Web link'}</div>
            <div class="url-card-href">{preview?.url?.url || card.url || ''}</div>
          </div>
        {/if}
      </div>
    </div>
  {/each}
</div>

<style>
  .card-overlay-layer {
    position: absolute;
    inset: 0;
    overflow: hidden;
    pointer-events: none;
    z-index: 2;
  }

  .canvas-card {
    position: absolute;
    inset-block-start: 0;
    inset-inline-start: 0;
    transform-origin: 0 0;
    pointer-events: auto;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    border: 1px solid var(--bezel);
    box-shadow: 0 4px 14px light-dark(rgb(16 24 40 / 8%), rgb(0 0 0 / 32%));
    overflow: hidden;
    user-select: none;
    cursor: default;
  }

  .card-overlay-layer.pass-through .canvas-card {
    pointer-events: none;
  }

  .canvas-card.selected {
    border-color: var(--accent-solid);
    box-shadow:
      0 0 0 2px var(--accent-solid),
      0 0 0 5px var(--accent-tint),
      0 4px 14px light-dark(rgb(16 24 40 / 10%), rgb(0 0 0 / 36%));
  }

  .canvas-card.focused {
    border-color: var(--accent);
    box-shadow: 0 0 0 2px var(--accent-tint);
  }

  .card-header {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    block-size: 34px;
    padding: 0 12px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }

  .card-kind-icon {
    flex: none;
    display: inline-flex;
    align-items: center;
    color: var(--muted);
  }

  .card-title {
    flex: 1 1 auto;
    min-inline-size: 0;
    font-size: 13px;
    font-weight: 600;
    color: var(--ink);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .card-badge {
    flex: none;
    max-inline-size: 46%;
    font-size: 11.5px;
    color: var(--quiet);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .card-body {
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .presentation-body {
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    background: var(--surface);
    overflow: hidden;
  }

  .doc-body {
    flex: 1 1 auto;
    padding: 14px 16px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    overflow: hidden;
  }

  .doc-card-heading {
    font-family: var(--writing-font, Georgia, serif);
    font-size: 17px;
    font-weight: 700;
    line-height: 1.3;
    color: var(--ink);
  }

  .doc-card-excerpt {
    margin: 0;
    font-family: var(--writing-font, Georgia, serif);
    font-size: 13.5px;
    line-height: 1.55;
    color: var(--muted);
    white-space: pre-wrap;
    overflow: hidden;
  }

  .doc-card-empty {
    margin: 0;
    font-size: 12.5px;
    color: var(--quiet);
  }

  .sheet-body {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow: hidden;
    background: var(--paper);
  }

  .card-sheet {
    border-collapse: collapse;
    inline-size: 100%;
    font-size: 12px;
    line-height: 1.35;
  }

  .card-sheet th,
  .card-sheet td {
    border-block-end: 1px solid var(--line);
    border-inline-end: 1px solid var(--line);
    padding: 5px 9px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-inline-size: 120px;
  }

  .card-sheet th {
    background: var(--chrome);
    color: var(--quiet);
    font-weight: 500;
    font-size: 11px;
    text-align: center;
  }

  .card-sheet .sheet-corner,
  .card-sheet .sheet-row-num {
    inline-size: 28px;
    color: var(--quiet);
    font-variant-numeric: tabular-nums;
  }

  .card-sheet td {
    color: var(--ink);
  }

  .card-sheet td.numeric {
    text-align: end;
    font-variant-numeric: tabular-nums;
  }

  .card-sheet td.formula {
    background: color-mix(in srgb, var(--accent-solid) 6%, transparent);
  }

  .media-img-body {
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    background: var(--surface);
    overflow: hidden;
  }

  .media-img-body img {
    inline-size: 100%;
    block-size: 100%;
    object-fit: cover;
  }

  .audio-card-body {
    flex: 1 1 auto;
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 10px 16px;
    background: var(--paper);
  }

  .audio-play-btn {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 32px;
    block-size: 32px;
    min-block-size: 32px;
    padding: 0;
    border: 1px solid var(--bezel);
    border-radius: 999px;
    background: var(--surface);
    color: var(--ink);
    white-space: nowrap;
  }

  .audio-play-btn:hover {
    background: var(--selection);
    color: var(--accent);
    border-color: var(--accent-solid);
  }

  .waveform-svg {
    flex: 1 1 auto;
    min-inline-size: 0;
    block-size: 38px;
    fill: color-mix(in srgb, var(--muted) 72%, transparent);
  }

  .video-card-body {
    position: relative;
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    background: color-mix(in srgb, var(--ink) 8%, var(--surface));
    overflow: hidden;
  }

  .video-poster {
    position: absolute;
    inset: 0;
    inline-size: 100%;
    block-size: 100%;
    object-fit: cover;
  }

  .video-play-pill {
    position: relative;
    z-index: 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 42px;
    block-size: 42px;
    min-block-size: 42px;
    padding: 0;
    border: 1px solid var(--bezel);
    border-radius: 999px;
    background: var(--elevated);
    color: var(--ink);
    box-shadow: var(--raise-2);
    white-space: nowrap;
  }

  .url-card-body {
    flex: 1 1 auto;
    padding: 12px 14px;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 4px;
  }

  .url-card-host {
    font-size: 13px;
    font-weight: 600;
    color: var(--ink);
  }

  .url-card-href {
    font-family: var(--mono-font);
    font-size: 11.5px;
    color: var(--muted);
    word-break: break-all;
    overflow: hidden;
  }

  .broken-state {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 10px;
    padding: 14px;
    text-align: center;
    background: color-mix(in srgb, var(--surface) 55%, var(--paper));
  }

  .broken-head {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
    font-weight: 500;
    color: var(--muted);
  }

  .broken-head :global(svg) {
    color: var(--warning);
  }

  .broken-actions {
    display: flex;
    align-items: center;
    justify-content: center;
    flex-wrap: wrap;
    gap: 6px;
  }

  .card-action-btn {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    min-block-size: 26px;
    block-size: 26px;
    padding: 0 9px;
    border: 1px solid var(--line);
    border-radius: var(--r-chip);
    background: var(--elevated);
    color: var(--ink);
    font-size: 11.5px;
    font-weight: 500;
    white-space: nowrap;
  }

  .card-action-btn:hover {
    background: var(--hover);
  }

  .card-action-btn.danger {
    color: var(--danger);
  }

  .card-action-btn.danger:hover {
    background: var(--danger-tint);
  }

  .skeleton-lines {
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .skel {
    display: block;
    block-size: 9px;
    border-radius: 4px;
    background: var(--surface);
  }
</style>
