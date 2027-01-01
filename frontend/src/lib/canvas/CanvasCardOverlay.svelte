<script lang="ts">
  import { Button, Tooltip } from '../ui'
  import DesignCard from '../design/DesignCard.svelte'
  import { PenTool } from '@lucide/svelte'
  import {
    AudioLines,
    Camera,
    ChartColumn,
    ChevronLeft,
    ChevronRight,
    ExternalLink,
    FileText,
    Film,
    Globe,
    Hash,
    Image as ImageIcon,
    Link2,
    MapPin,
    Play,
    Presentation,
    RefreshCw,
    Table2,
    Trash,
    TriangleExclamationPoint,
  } from '@lucide/svelte'
  import { onDestroy, untrack } from 'svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { renderMarkdown } from '../markdown'
  import { encodeMediaPath } from '../media'
  import { dimensions } from '../presentations/deck'
  import SlideView from '../presentations/SlideView.svelte'
  import ChartView from '../spreadsheets/ChartView.svelte'
  import { canvasChartPreview } from './chartPreview'
  import { browserStore } from '../stores/browser.svelte'
  import { studio } from '../stores/workspace.svelte'
  import {
    cardPreviewCache,
    cardPreviewCacheKey,
    resolveCardPreview,
    type DesktopCardPreview,
  } from './api'
  import {
    CARD_DEFAULT_CHROME_HEIGHT,
    CARD_IMAGE_CHROME_HEIGHT,
    isPureImageMediaCard,
    isThaanaText,
  } from './geometry'
  import type { CameraState, CardObject, CardTarget, ToolKind } from './types'

  export interface CardImageMetrics {
    naturalWidth: number
    naturalHeight: number
    chromeHeight: number
  }

  interface Props {
    canvasId: string
    vaultPath: string
    mediaVersion: number
    cards: readonly CardObject[]
    zIndexMap?: ReadonlyMap<string, number>
    camera: CameraState
    selectedIds: ReadonlySet<string>
    focusedId: string | null
    activeTool: ToolKind
    readOnly?: boolean
    locks?: ReadonlySet<string>
    oncardpointerdown: (event: PointerEvent, card: CardObject) => void
    oncardcontextmenu: (event: MouseEvent, card: CardObject) => void
    onactivate: (card: CardObject, preview?: DesktopCardPreview) => void
    oninspect: (card: CardObject, preview?: DesktopCardPreview) => void
    onrelink: (card: CardObject) => void
    onremove: (card: CardObject) => void
    onopenparent: (card: CardObject) => void
    onupdatetarget?: (cardId: string, nextTarget: CardTarget) => void
    onopenbrowser?: (card: CardObject, preview?: DesktopCardPreview) => void
    onrefreshsnapshot?: (card: CardObject, tabId: string) => void | Promise<void>
    onpreviewschange?: (map: Map<string, DesktopCardPreview>) => void
    onimagemetrics?: (cardId: string, metrics: CardImageMetrics) => void
    /** Optional pre-resolved previews (used by offscreen whole-canvas export so cards render immediately). */
    previewsOverride?: ReadonlyMap<string, DesktopCardPreview>
    /** When true, suppresses live IPC resolution and interactive chrome for static snapshot export. */
    staticExport?: boolean
    pixelRatio?: number
  }

  let {
    canvasId,
    vaultPath,
    mediaVersion,
    cards,
    zIndexMap,
    camera,
    selectedIds,
    focusedId,
    activeTool,
    readOnly = false,
    locks,
    oncardpointerdown,
    oncardcontextmenu,
    onactivate,
    oninspect,
    onrelink,
    onremove,
    onopenparent,
    onupdatetarget,
    onopenbrowser,
    onrefreshsnapshot,
    onpreviewschange,
    onimagemetrics,
    previewsOverride,
    staticExport = false,
    pixelRatio = 1,
  }: Props = $props()

  // Static waveform bars for audio card preview (never autoplays).
  const WAVE_BARS = [
    10, 22, 14, 30, 18, 36, 24, 14, 28, 40, 20, 12, 34, 26, 18, 38, 22, 16, 30, 14, 26, 36, 20,
    12, 28, 34, 18, 24, 14, 32, 20, 12,
  ]

  let previews = $state.raw<Map<string, DesktopCardPreview>>(new Map())
  const inFlight = new Set<string>()
  const lastKeyByCardId = new Map<string, string>()
  let lastVaultPath = ''
  let vaultEpoch = 0
  let disposed = false

  // Per-card open popover state ('slide' | 'sheet' | 'heading')
  let openPopover = $state<{ cardId: string; kind: 'slide' | 'sheet' | 'heading' } | null>(null)
  let brokenFavicons = $state.raw<Set<string>>(new Set())
  let brokenImages = $state.raw<Set<string>>(new Set())
  let refreshingCardId = $state<string | null>(null)
  let lastMediaVersion = 0

  onDestroy(() => {
    disposed = true
    inFlight.clear()
    lastKeyByCardId.clear()
  })

  $effect(() => {
    if (!openPopover || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    if (!openPopover) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        openPopover = null
        event.preventDefault()
        event.stopPropagation()
      }
    }
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as HTMLElement | null
      if (target?.closest('.card-popover, .card-badge-btn, .card-hdr-pill, .card-pop-trigger')) return
      openPopover = null
    }
    window.addEventListener('keydown', onKeyDown, true)
    window.addEventListener('pointerdown', onPointerDown, true)
    return () => {
      window.removeEventListener('keydown', onKeyDown, true)
      window.removeEventListener('pointerdown', onPointerDown, true)
    }
  })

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
    if (card.cardKind === 'url') {
      return card.target?.snapshotAsset ? `snap:${mediaVersion}` : 0
    }
    if (card.cardKind === 'browser') {
      const docVer = card.docId ? (docVersions.get(card.docId) ?? 0) : 0
      return `${docVer}:${card.target?.snapshotAsset ? mediaVersion : 0}`
    }
    return card.docId ? (docVersions.get(card.docId) ?? 0) : 0
  }

  function isCardStillMounted(cardId: string): boolean {
    return !disposed && cards.some(c => c.id === cardId)
  }

  function publishPreview(cardId: string, preview: DesktopCardPreview) {
    if (!isCardStillMounted(cardId)) return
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
    const reqVaultPath = vaultPath
    const reqEpoch = vaultEpoch
    inFlight.add(cacheKey)
    try {
      const resolved = await resolveCardPreview(canvasId, card)
      if (disposed || vaultEpoch !== reqEpoch || vaultPath !== reqVaultPath) return
      cardPreviewCache.set(cacheKey, resolved)
      // Guard against stale async completion if card target/source changed or card unmounted.
      if (lastKeyByCardId.get(card.id) === cacheKey && isCardStillMounted(card.id)) {
        publishPreview(card.id, resolved)
      }
    } catch {
      if (disposed || vaultEpoch !== reqEpoch || vaultPath !== reqVaultPath) return
      if (lastKeyByCardId.get(card.id) === cacheKey && isCardStillMounted(card.id)) {
        publishPreview(card.id, {
          objectId: card.id,
          status: 'unavailable',
          cardKind: card.cardKind,
          title: card.title,
          errorMessage: 'Unable to resolve preview',
        })
      }
    } finally {
      if (vaultEpoch === reqEpoch) inFlight.delete(cacheKey)
    }
  }

  $effect(() => {
    if (lastVaultPath && lastVaultPath !== vaultPath) {
      vaultEpoch++
      inFlight.clear()
      cardPreviewCache.invalidateVault(lastVaultPath)
      lastKeyByCardId.clear()
      brokenFavicons = new Set()
      brokenImages = new Set()
      previews = new Map()
      onpreviewschange?.(previews)
    }
    lastVaultPath = vaultPath
  })

  $effect(() => {
    if (mediaVersion !== lastMediaVersion) {
      lastMediaVersion = mediaVersion
      if (brokenImages.size > 0) brokenImages = new Set()
    }
  })

  $effect(() => {
    if (staticExport) return
    // Only re-resolve cards whose specific computed cache key changed (avoiding docVersions churn).
    const activeIds = new Set<string>()
    for (const card of cards) {
      activeIds.add(card.id)
      if (previewsOverride?.has(card.id)) continue
      const key = cardPreviewCacheKey(vaultPath, card, sourceVersionFor(card))
      if (lastKeyByCardId.get(card.id) === key && previews.has(card.id)) continue
      lastKeyByCardId.set(card.id, key)
      void fetchCardPreview(card, key, false)
    }
    // Prune state for unmounted / deleted cards
    let removed = false
    for (const id of [...lastKeyByCardId.keys()]) {
      if (!activeIds.has(id)) {
        lastKeyByCardId.delete(id)
        removed = true
      }
    }
    if (removed) {
      const next = new Map(previews)
      let mutated = false
      for (const id of [...next.keys()]) {
        if (!activeIds.has(id)) {
          next.delete(id)
          mutated = true
        }
      }
      if (mutated) {
        previews = next
        onpreviewschange?.(next)
      }
    }
    if (openPopover && !activeIds.has(openPopover.cardId)) {
      openPopover = null
    }
  })

  export function retryCard(card: CardObject) {
    const key = cardPreviewCacheKey(vaultPath, card, sourceVersionFor(card))
    if (card.docId) cardPreviewCache.invalidateSource(card.docId)
    if (card.asset) cardPreviewCache.invalidateSource(card.asset)
    lastKeyByCardId.set(card.id, key)
    void fetchCardPreview(card, key, true)
  }

  function badgeFor(card: CardObject, preview: DesktopCardPreview | undefined): string {
    if (card.cardKind === 'design') return 'Design'
    if (card.cardKind === 'presentation') {
      if (preview?.presentation && preview.presentation.slideCount > 0) {
        const idx = (preview.presentation.slideIndex ?? 0) + 1
        return `${idx} / ${preview.presentation.slideCount}`
      }
      return card.target?.mode === 'slide' ? (card.target.slideTitle || 'Slide') : 'Cover'
    }
    if (card.cardKind === 'document') {
      return preview?.document?.heading || card.target?.headingText || ''
    }
    if (card.cardKind === 'spreadsheet') {
      if (preview?.spreadsheet?.chart) {
        return preview.spreadsheet.chart.sheetName || preview.spreadsheet.sheetName || 'Chart'
      }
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
    if (card.cardKind === 'url' || card.cardKind === 'browser') {
      if (preview?.browser?.host) return preview.browser.host
      if (preview?.url?.host) return preview.url.host
      const rawUrl = preview?.browser?.url || preview?.url?.url || card.url
      if (rawUrl) {
        try { return new URL(rawUrl).host } catch { return 'Web' }
      }
      if (card.cardKind === 'browser') return 'Browser'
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

  function slideFitWidth(card: CardObject, preview: DesktopCardPreview | undefined): number {
    const size = dimensions(preview?.presentationDeck?.settings.size ?? '16:9')
    const availH = Math.max(40, card.height - 34)
    return Math.max(80, Math.floor(Math.min(card.width, (availH * size[0]) / size[1])))
  }

  function isLocked(card: CardObject) {
    return Boolean(card.locked || locks?.has(card.id))
  }

  function stepSlide(card: CardObject, preview: DesktopCardPreview | undefined, delta: -1 | 1) {
    if (readOnly || isLocked(card) || !onupdatetarget) return
    const slides = preview?.presentation?.slides
    if (!slides || slides.length === 0) return
    const curIdx = preview?.presentation?.slideIndex ?? 0
    const nextIdx = (curIdx + delta + slides.length) % slides.length
    const targetSlide = slides[nextIdx]
    if (!targetSlide) return
    onupdatetarget(card.id, {
      ...(card.target ?? {}),
      mode: 'slide',
      slideId: targetSlide.id,
      slideTitle: targetSlide.title || undefined,
    })
  }

  function pickSlide(card: CardObject, slide: { id: string; title: string }) {
    if (readOnly || isLocked(card) || !onupdatetarget) return
    openPopover = null
    onupdatetarget(card.id, {
      ...(card.target ?? {}),
      mode: 'slide',
      slideId: slide.id,
      slideTitle: slide.title || undefined,
    })
  }

  function pickSheet(card: CardObject, sheetName: string) {
    if (readOnly || isLocked(card) || !onupdatetarget) return
    openPopover = null
    onupdatetarget(card.id, {
      mode: 'range',
      sheetName,
    })
  }

  function pickChart(card: CardObject, chart: { id: string; sheetName: string; range: string }) {
    if (readOnly || isLocked(card) || !onupdatetarget) return
    openPopover = null
    onupdatetarget(card.id, {
      mode: 'chart',
      sheetName: chart.sheetName,
      chartId: chart.id,
      rangeRef: chart.range || undefined,
    })
  }

  function toggleSpreadsheetMode(card: CardObject, preview: DesktopCardPreview | undefined) {
    if (readOnly || isLocked(card) || !onupdatetarget) return
    const sp = preview?.spreadsheet
    if (!sp) return
    if (sp.chart) {
      onupdatetarget(card.id, {
        mode: 'range',
        sheetName: sp.chart.sheetName || sp.sheetName || undefined,
        rangeRef: sp.chart.rangeRef || undefined,
      })
      return
    }
    const firstChart =
      sp.charts?.find(c => c.sheetName === sp.sheetName) ?? sp.charts?.[0]
    if (firstChart) {
      pickChart(card, firstChart)
    }
  }

  function pickHeading(card: CardObject, heading: { slug: string; text: string } | null) {
    if (readOnly || isLocked(card) || !onupdatetarget) return
    openPopover = null
    if (!heading) {
      onupdatetarget(card.id, { mode: 'start' })
      return
    }
    onupdatetarget(card.id, {
      mode: 'heading',
      headingSlug: heading.slug,
      headingText: heading.text,
    })
  }

  const RASTER_FAVICON_DATA_RE = /^data:image\/(?:png|jpeg|jpg|gif|webp|x-icon|vnd\.microsoft\.icon);base64,/i

  function safeLocalOrLiveFavicon(
    persisted: string | undefined,
    liveFavicon: string | undefined,
  ): string {
    // Respect inert-link guarantee: never auto-fetch persisted remote http(s) favicons.
    // Only render locally cached /edzet-media/ assets, safe raster data:image/ URIs,
    // or the in-memory favicon of an already-live browser tab.
    const checkLocal = (raw: string | undefined): string => {
      const s = (raw ?? '').trim()
      if (!s) return ''
      if (s.startsWith('/edzet-media/') || RASTER_FAVICON_DATA_RE.test(s)) return s
      return ''
    }
    const local = checkLocal(persisted)
    if (local) return local

    const live = (liveFavicon ?? '').trim()
    if (!live) return ''
    if (checkLocal(live)) return live
    try {
      const parsed = new URL(live)
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return ''
      const host = parsed.hostname.toLowerCase().replace(/\.$/, '').replace(/^\[|\]$/g, '')
      if (
        !host ||
        host === 'localhost' ||
        host.endsWith('.localhost') ||
        host === '::1' ||
        host === '::' ||
        host.startsWith('127.') ||
        host.startsWith('0.') ||
        host.startsWith('::ffff:127.') ||
        host.startsWith('::ffff:7f')
      ) {
        return ''
      }
      return parsed.toString()
    } catch {
      return ''
    }
  }

  function mediaSrcFor(card: CardObject, preview: DesktopCardPreview | undefined): string {
    const blocked = preview?.status === 'unavailable' || preview?.status === 'missing_source'
    const base =
      preview?.media?.mediaUrl ||
      (!blocked && card.asset ? `/edzet-media/${encodeMediaPath(card.asset)}` : '')
    if (!base) return ''
    return mediaVersion > 0 ? `${base}${base.includes('?') ? '&' : '?'}v=${mediaVersion}` : base
  }

  function posterSrcFor(preview: DesktopCardPreview | undefined): string {
    const base = preview?.media?.posterUrl || ''
    if (!base) return ''
    return mediaVersion > 0 ? `${base}${base.includes('?') ? '&' : '?'}v=${mediaVersion}` : base
  }

  function snapshotSrcFor(card: CardObject, preview: DesktopCardPreview | undefined): string {
    const blocked = preview?.status === 'unavailable' || preview?.status === 'missing_source'
    const base =
      preview?.browser?.snapshotUrl ||
      preview?.url?.snapshotUrl ||
      (!blocked && card.target?.snapshotAsset ? `/edzet-media/${encodeMediaPath(card.target.snapshotAsset)}` : '')
    if (!base) return ''
    return mediaVersion > 0 ? `${base}${base.includes('?') ? '&' : '?'}v=${mediaVersion}` : base
  }

  function matchingLiveTab(card: CardObject, preview: DesktopCardPreview | undefined) {
    const rawUrl = (preview?.browser?.url || preview?.url?.url || card.url || '').trim()
    const bDocId = (card.docId || card.target?.browserDocId || preview?.browser?.browserDocId || preview?.url?.browserDocId || '').trim()
    for (const tab of browserStore.tabs) {
      if (rawUrl && tab.url === rawUrl) return tab
      if (bDocId && tab.documentId === bDocId) return tab
    }
    return null
  }

  function anchorColorCss(color?: string): string {
    switch ((color || '').toLowerCase()) {
      case 'blue': return 'var(--accent-solid)'
      case 'green': return 'var(--success)'
      case 'rose': return 'var(--danger)'
      case 'violet': return '#7c3aed'
      default: return 'var(--warning)'
    }
  }

  async function triggerRefreshSnapshot(card: CardObject, tabId: string) {
    if (!onrefreshsnapshot || refreshingCardId === card.id) return
    refreshingCardId = card.id
    try {
      await onrefreshsnapshot(card, tabId)
    } finally {
      if (refreshingCardId === card.id) refreshingCardId = null
    }
  }

  function togglePopover(cardId: string, kind: 'slide' | 'sheet' | 'heading') {
    if (openPopover?.cardId === cardId && openPopover.kind === kind) {
      openPopover = null
    } else {
      openPopover = { cardId, kind }
    }
  }

  function reportImageElement(cardId: string, img: HTMLImageElement, chromeless = false) {
    if (!onimagemetrics) return
    const naturalWidth = img.naturalWidth
    const naturalHeight = img.naturalHeight
    if (!naturalWidth || !naturalHeight) return
    if (chromeless) {
      onimagemetrics(cardId, {
        naturalWidth,
        naturalHeight,
        chromeHeight: CARD_IMAGE_CHROME_HEIGHT,
      })
      return
    }
    const cardEl = img.closest('.canvas-card') as HTMLElement | null
    const frameEl = img.parentElement as HTMLElement | null
    let chromeHeight = CARD_DEFAULT_CHROME_HEIGHT
    if (cardEl && frameEl && cardEl.offsetHeight > 0 && frameEl.offsetHeight > 0) {
      const measured = cardEl.offsetHeight - frameEl.offsetHeight
      if (measured >= 0 && measured < cardEl.offsetHeight) {
        chromeHeight = measured
      }
    }
    onimagemetrics(cardId, { naturalWidth, naturalHeight, chromeHeight })
  }

  function observeImage(
    node: HTMLImageElement,
    params: { cardId: string; chromeless?: boolean },
  ) {
    let current = params
    const handleLoad = () => reportImageElement(current.cardId, node, Boolean(current.chromeless))
    node.addEventListener('load', handleLoad)
    if (node.complete && node.naturalWidth > 0) {
      reportImageElement(current.cardId, node, Boolean(current.chromeless))
    }
    return {
      update(next: { cardId: string; chromeless?: boolean }) {
        current = next
        if (node.complete && node.naturalWidth > 0) {
          reportImageElement(current.cardId, node, Boolean(current.chromeless))
        }
      },
      destroy() {
        node.removeEventListener('load', handleLoad)
      },
    }
  }
</script>

<div class="card-overlay-layer" class:shared-stack={Boolean(zIndexMap)} class:pass-through={passThrough} dir="ltr">
  {#each cards as card (card.id)}
    {@const preview = previewsOverride?.get(card.id) ?? previews.get(card.id)}
    {@const status = preview?.status ?? 'loading'}
    {@const selected = selectedIds.has(card.id)}
    {@const editable = !readOnly && !isLocked(card)}
    {@const focused = focusedId === card.id && !selected}
    {@const screenX = (card.x - camera.x) * camera.zoom + card.width * (camera.zoom - 1) / 2}
    {@const screenY = (card.y - camera.y) * camera.zoom + card.height * (camera.zoom - 1) / 2}
    {@const badge = badgeFor(card, preview)}
    {@const title = preview?.title || card.title || 'Untitled'}
    {@const isPureImage = isPureImageMediaCard(card, preview?.media?.mediaKind)}
    {@const isPopoverOpen = openPopover?.cardId === card.id}
    {@const liveTab = (card.cardKind === 'url' || card.cardKind === 'browser') ? matchingLiveTab(card, preview) : null}
    {@const favicon = (card.cardKind === 'url' || card.cardKind === 'browser')
      ? safeLocalOrLiveFavicon(
          card.target?.faviconUrl || preview?.browser?.faviconUrl || preview?.url?.faviconUrl,
          liveTab?.faviconUrl,
        )
      : ''}
    {@const cardLayer = isPopoverOpen && zIndexMap ? zIndexMap.size + 1 : zIndexMap?.get(card.id)}
    <div
      class="canvas-card"
      class:card-image-only={isPureImage}
      class:selected
      class:focused
      class:popover-open={isPopoverOpen}
      class:locked={isLocked(card)}
      data-object-id={card.id}
      style:width={`${card.width}px`}
      style:height={`${card.height}px`}
      style:z-index={cardLayer}
      style:--r-canvas-card={`${card.style?.cornerRadius ?? 12}px`}
      style:transform={`translate(${screenX}px, ${screenY}px) scale(${camera.zoom})${card.rotation ? ` rotate(${card.rotation}deg)` : ''}`}
      role="group"
      aria-label={`${card.cardKind} card: ${title}`}
      onpointerdown={(e) => oncardpointerdown(e, card)}
      ondblclick={(e) => {
        e.stopPropagation()
        if (card.cardKind === 'url' || card.cardKind === 'browser') {
          if (onopenbrowser) onopenbrowser(card, preview)
          else onactivate(card, preview)
        } else {
          onactivate(card, preview)
        }
      }}
      oncontextmenu={(e) => oncardcontextmenu(e, card)}
    >
      {#if !isPureImage}
      <div class="card-header">
        <span class="card-kind-icon" aria-hidden="true">
          {#if card.cardKind === 'design'}<PenTool size={14}/>
          {:else if card.cardKind === 'presentation'}
            <Presentation size={14} strokeWidth={1.75} />
          {:else if card.cardKind === 'spreadsheet'}
            {#if preview?.spreadsheet?.chart || card.target?.mode === 'chart' || card.target?.chartId}
              <ChartColumn size={14} strokeWidth={1.75} />
            {:else}
              <Table2 size={14} strokeWidth={1.75} />
            {/if}
          {:else if card.cardKind === 'media'}
            {#if (preview?.media?.mediaKind ?? card.target?.mediaKind) === 'audio'}
              <AudioLines size={14} strokeWidth={1.75} />
            {:else if (preview?.media?.mediaKind ?? card.target?.mediaKind) === 'video'}
              <Film size={14} strokeWidth={1.75} />
            {:else}
              <ImageIcon size={14} strokeWidth={1.75} />
            {/if}
          {:else if card.cardKind === 'url' || card.cardKind === 'browser'}
            {#if favicon && !brokenFavicons.has(favicon)}
              <img
                class="card-favicon"
                src={favicon}
                alt=""
                width="14"
                height="14"
                draggable="false"
                onerror={() => { brokenFavicons = new Set(brokenFavicons).add(favicon) }}
              />
            {:else}
              <Globe size={14} strokeWidth={1.75} />
            {/if}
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

        {#if card.cardKind === 'presentation' && preview?.presentation?.slides && preview.presentation.slides.length > 0 && editable && onupdatetarget}
          <div class="card-slide-nav" class:always-show={selected || isPopoverOpen}>
            <Button
              variant="plain" class="card-hdr-btn"
              aria-label="Previous slide"
              title="Previous slide"
              onpointerdown={(e) => e.stopPropagation()}
              onclick={(e) => { e.stopPropagation(); stepSlide(card, preview, -1) }}
            >
              <ChevronLeft size={13} strokeWidth={2} />
            </Button>
            <Button
              variant="plain" class="card-badge-btn card-pop-trigger"
              aria-expanded={openPopover?.cardId === card.id && openPopover.kind === 'slide'}
              title="Choose slide"
              onpointerdown={(e) => e.stopPropagation()}
              onclick={(e) => { e.stopPropagation(); togglePopover(card.id, 'slide') }}
            >
              {badge || `${(preview.presentation.slideIndex ?? 0) + 1} / ${preview.presentation.slideCount}`}
            </Button>
            <Button
              variant="plain" class="card-hdr-btn"
              aria-label="Next slide"
              title="Next slide"
              onpointerdown={(e) => e.stopPropagation()}
              onclick={(e) => { e.stopPropagation(); stepSlide(card, preview, 1) }}
            >
              <ChevronRight size={13} strokeWidth={2} />
            </Button>
          </div>
        {:else if card.cardKind === 'spreadsheet' && preview?.spreadsheet && ((preview.spreadsheet.sheetNames?.length ?? 0) > 1 || (preview.spreadsheet.charts?.length ?? 0) > 0) && editable && onupdatetarget}
          <div class="card-quick-controls" class:always-show={selected || isPopoverOpen}>
            {#if (preview.spreadsheet.charts?.length ?? 0) > 0}
              <Button
                variant="plain" class="card-hdr-pill"
                title={preview.spreadsheet.chart ? 'Switch to table view' : 'Switch to chart view'}
                onpointerdown={(e) => e.stopPropagation()}
                onclick={(e) => { e.stopPropagation(); toggleSpreadsheetMode(card, preview) }}
              >
                {#if preview.spreadsheet.chart}
                  <Table2 size={11} strokeWidth={1.85} />
                  <span>Table</span>
                {:else}
                  <ChartColumn size={11} strokeWidth={1.85} />
                  <span>Chart</span>
                {/if}
              </Button>
            {/if}
            <Button
              variant="plain" class="card-badge-btn card-pop-trigger"
              aria-expanded={openPopover?.cardId === card.id && openPopover.kind === 'sheet'}
              title="Switch sheet or chart"
              onpointerdown={(e) => e.stopPropagation()}
              onclick={(e) => { e.stopPropagation(); togglePopover(card.id, 'sheet') }}
            >
              {preview.spreadsheet.sheetName || 'Sheet'}
            </Button>
          </div>
        {:else if card.cardKind === 'document' && (preview?.document?.headings?.length ?? 0) > 0 && editable && onupdatetarget}
          <Button
            variant="plain" class="card-badge-btn card-pop-trigger"
            aria-expanded={openPopover?.cardId === card.id && openPopover.kind === 'heading'}
            title="Switch document section"
            onpointerdown={(e) => e.stopPropagation()}
            onclick={(e) => { e.stopPropagation(); togglePopover(card.id, 'heading') }}
          >
            <Hash size={11} strokeWidth={1.85} />
            <span>{badge || 'Start'}</span>
          </Button>
        {:else if (card.cardKind === 'url' || card.cardKind === 'browser')}
          <div class="card-web-meta">
            {#if liveTab}
              <span class="live-tab-tag" title="Open in Browser">Live</span>
            {/if}
            {#if badge}
              <span class="card-badge" dir="auto">{badge}</span>
            {/if}
          </div>
        {:else if badge}
          <span class="card-badge" dir="auto">{badge}</span>
        {/if}
      </div>
      {/if}

      {#if openPopover?.cardId === card.id && openPopover.kind === 'slide' && preview?.presentation?.slides}
        <div
          class="card-popover"
          role="listbox"
          tabindex="-1"
          aria-label="Choose slide"
          onpointerdown={(e) => e.stopPropagation()}
        >
          {#each preview.presentation.slides as slide (slide.id)}
            {@const isCurrent = (preview.presentation.resolvedSlideId || card.target?.slideId) === slide.id}
            <Button
              variant="plain" class={['card-pop-item', { active: isCurrent }]}
              onclick={(e) => { e.stopPropagation(); pickSlide(card, slide) }}
            >
              <span class="pop-num">{slide.index + 1}.</span>
              <span class="pop-label" dir="auto" lang={isThaanaText(slide.title) ? 'dv' : undefined}>
                {slide.title || `Slide ${slide.index + 1}`}
              </span>
            </Button>
          {/each}
        </div>
      {:else if openPopover?.cardId === card.id && openPopover.kind === 'sheet' && preview?.spreadsheet}
        <div
          class="card-popover"
          role="listbox"
          tabindex="-1"
          aria-label="Choose sheet or chart"
          onpointerdown={(e) => e.stopPropagation()}
        >
          {#if preview.spreadsheet.sheetNames && preview.spreadsheet.sheetNames.length > 0}
            <div class="pop-group-label">Sheets</div>
            {#each preview.spreadsheet.sheetNames as sName (sName)}
              <Button
                variant="plain" class={['card-pop-item', { active: !preview.spreadsheet.chart && preview.spreadsheet.sheetName === sName }]}
                onclick={(e) => { e.stopPropagation(); pickSheet(card, sName) }}
              >
                <Table2 size={12} strokeWidth={1.75} />
                <span class="pop-label" dir="auto">{sName}</span>
              </Button>
            {/each}
          {/if}
          {#if preview.spreadsheet.charts && preview.spreadsheet.charts.length > 0}
            <div class="pop-group-label">Charts</div>
            {#each preview.spreadsheet.charts as ch (ch.id)}
              <Button
                variant="plain" class={['card-pop-item', { active: preview.spreadsheet.chart?.chartId === ch.id }]}
                onclick={(e) => { e.stopPropagation(); pickChart(card, ch) }}
              >
                <ChartColumn size={12} strokeWidth={1.75} />
                <span class="pop-label" dir="auto">
                  {ch.title || `${ch.type.toUpperCase()} (${ch.range})`}
                </span>
                <span class="pop-sub">{ch.sheetName}</span>
              </Button>
            {/each}
          {/if}
        </div>
      {:else if openPopover?.cardId === card.id && openPopover.kind === 'heading' && preview?.document?.headings}
        <div
          class="card-popover"
          role="listbox"
          tabindex="-1"
          aria-label="Choose heading"
          onpointerdown={(e) => e.stopPropagation()}
        >
          <Button
            variant="plain" class={['card-pop-item', { active: !card.target?.headingSlug }]}
            onclick={(e) => { e.stopPropagation(); pickHeading(card, null) }}
          >
            <span class="pop-label">Document start</span>
          </Button>
          {#each preview.document.headings as h (h.slug + ':' + h.line)}
            <Button
              variant="plain" class={['card-pop-item', { active: card.target?.headingSlug === h.slug }]}
              style={`padding-inline-start: ${8 + Math.min(3, Math.max(0, h.level - 1)) * 10}px`}
              onclick={(e) => { e.stopPropagation(); pickHeading(card, h) }}
            >
              <span class="pop-label" dir="auto" lang={isThaanaText(h.text) ? 'dv' : undefined}>
                {h.text}
              </span>
            </Button>
          {/each}
        </div>
      {/if}

      <div class="card-body">
        {#if status === 'missing_source'}
          <div class="broken-state">
            <div class="broken-head">
              <TriangleExclamationPoint size={15} strokeWidth={1.75} />
              <span>Linked source not found</span>
            </div>
            <div class="broken-actions">
              <Button
                variant="plain" class="card-action-btn"
                onpointerdown={(e) => e.stopPropagation()}
                onclick={(e) => { e.stopPropagation(); retryCard(card) }}
              >
                <RefreshCw size={12} strokeWidth={1.75} />
                <span>Retry</span>
              </Button>
              {#if editable}
                <Button
                  variant="plain" class="card-action-btn"
                  onpointerdown={(e) => e.stopPropagation()}
                  onclick={(e) => { e.stopPropagation(); onrelink(card) }}
                >
                  <Link2 size={12} strokeWidth={1.75} />
                  <span>Relink</span>
                </Button>
                <Button
                  variant="plain" class="card-action-btn danger"
                  onpointerdown={(e) => e.stopPropagation()}
                  onclick={(e) => { e.stopPropagation(); onremove(card) }}
                >
                  <Trash size={12} strokeWidth={1.75} />
                  <span>Remove</span>
                </Button>
              {/if}
            </div>
          </div>
        {:else if status === 'missing_target'}
          <div class="broken-state">
            <div class="broken-head">
              <TriangleExclamationPoint size={15} strokeWidth={1.75} />
              <span>{preview?.errorMessage || 'Linked target not found'}</span>
            </div>
            <div class="broken-actions">
              <Button
                variant="plain" class="card-action-btn"
                onpointerdown={(e) => e.stopPropagation()}
                onclick={(e) => { e.stopPropagation(); onopenparent(card) }}
              >
                <ExternalLink size={12} strokeWidth={1.75} />
                <span>Open parent</span>
              </Button>
              {#if editable}
                {#if card.cardKind === 'presentation' && (preview?.presentation?.slides?.length ?? 0) > 0 && onupdatetarget}
                  <Button
                    variant="plain" class="card-action-btn card-pop-trigger"
                    onpointerdown={(e) => e.stopPropagation()}
                    onclick={(e) => { e.stopPropagation(); togglePopover(card.id, 'slide') }}
                  >
                    <span>Pick slide</span>
                  </Button>
                {:else if card.cardKind === 'spreadsheet' && ((preview?.spreadsheet?.charts?.length ?? 0) > 0 || (preview?.spreadsheet?.sheetNames?.length ?? 0) > 0) && onupdatetarget}
                  <Button
                    variant="plain" class="card-action-btn card-pop-trigger"
                    onpointerdown={(e) => e.stopPropagation()}
                    onclick={(e) => { e.stopPropagation(); togglePopover(card.id, 'sheet') }}
                  >
                    <span>Pick target</span>
                  </Button>
                {:else}
                  <Button
                    variant="plain" class="card-action-btn"
                    onpointerdown={(e) => e.stopPropagation()}
                    onclick={(e) => { e.stopPropagation(); oninspect(card, preview) }}
                  >
                    <span>Choose target</span>
                  </Button>
                {/if}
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
        {:else if card.cardKind === 'design' && preview?.design}
          <DesignCard
            scene={preview.design}
            {mediaVersion}
            displayWidth={card.width * camera.zoom * pixelRatio}
            displayHeight={card.height * camera.zoom * pixelRatio}
          />
        {:else if card.cardKind === 'presentation'}
          {@const slide = resolvedSlideFor(card, preview)}
          {#if preview?.presentationDeck && slide}
            <div class="presentation-body">
              <SlideView
                deck={preview.presentationDeck}
                {slide}
                width={slideFitWidth(card, preview)}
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
            {#if heading && !excerpt.trimStart().startsWith('#')}
              <div
                class="doc-card-heading"
                dir="auto"
                lang={isThaanaText(heading) ? 'dv' : undefined}
              >
                {heading}
              </div>
            {/if}
            {#if excerpt}
              <div
                class="doc-card-markdown"
                dir={preview?.document?.direction ?? 'auto'}
                lang={isThaanaText(excerpt) ? 'dv' : undefined}
              >
                {@html renderMarkdown(excerpt, 'auto', true)}
              </div>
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
          {#if preview?.spreadsheet?.chart}
            {@const ch = preview.spreadsheet.chart}
            {@const chartViewData = canvasChartPreview(ch)}
            <div class="chart-card-body">
              <ChartView
                data={chartViewData.data}
                type={chartViewData.type}
                plot={chartViewData.plot}
                title={ch.title || ''}
              />
            </div>
          {:else if preview?.spreadsheet}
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
                        <td dir="auto" class:numeric={cell.numeric} class:formula={cell.formula}>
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
          {@const mk = isPureImage ? 'image' : (preview?.media?.mediaKind ?? (card.target?.mediaKind as 'image' | 'audio' | 'video' | undefined) ?? 'image')}
          {#if mk === 'image'}
            {@const imgSrc = mediaSrcFor(card, preview)}
            <div class="media-img-body">
              {#if imgSrc && !brokenImages.has(imgSrc)}
                <img
                  src={imgSrc}
                  alt={title}
                  draggable="false"
                  use:observeImage={{ cardId: card.id, chromeless: true }}
                  onerror={() => { brokenImages = new Set(brokenImages).add(imgSrc) }}
                />
              {:else}
                <div class="media-img-placeholder" class:broken={Boolean(imgSrc && brokenImages.has(imgSrc))}>
                  <ImageIcon size={24} strokeWidth={1.5} aria-hidden="true" />
                </div>
              {/if}
            </div>
          {:else if mk === 'audio'}
            <div class="audio-card-body">
              <Button
                variant="plain" class="audio-play-btn"
                aria-label={`Open audio viewer for ${title}`}
                onpointerdown={(e) => e.stopPropagation()}
                onclick={(e) => { e.stopPropagation(); onactivate(card, preview) }}
              >
                <Play size={16} strokeWidth={1.75} />
              </Button>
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
                  src={posterSrcFor(preview)}
                  alt={title}
                  draggable="false"
                />
              {/if}
              <Button
                variant="plain" class="video-play-pill"
                aria-label={`Open video viewer for ${title}`}
                onpointerdown={(e) => e.stopPropagation()}
                onclick={(e) => { e.stopPropagation(); onactivate(card, preview) }}
              >
                <Play size={18} strokeWidth={1.75} />
              </Button>
            </div>
          {/if}
        {:else if card.cardKind === 'url' || card.cardKind === 'browser'}
          {@const snapSrc = snapshotSrcFor(card, preview)}
          {@const excerpt = preview?.browser?.excerpt || preview?.url?.excerpt || card.target?.excerpt || card.description || ''}
          {@const anchorColor = preview?.browser?.anchorColor || preview?.url?.anchorColor || card.target?.anchorColor || ''}
          {@const annotationId = preview?.browser?.annotationId || preview?.url?.annotationId || card.target?.annotationId || ''}
          {@const displayHref = preview?.browser?.url || preview?.url?.url || card.url || ''}
          {@const displayHost = preview?.browser?.host || preview?.url?.host || badge || 'Web link'}
          <div class="web-card-body" class:has-snapshot={Boolean(snapSrc)}>
            {#if snapSrc}
              <div class="web-snapshot-frame" class:element-clip={Boolean(card.target?.selector)}>
                <img src={snapSrc} alt={title} draggable="false" use:observeImage={{ cardId: card.id, chromeless: false }} />
              </div>
              {#if excerpt}
                <div
                  class="web-excerpt compact"
                  style:--anchor-accent={anchorColor ? anchorColorCss(anchorColor) : undefined}
                  class:has-anchor={Boolean(anchorColor)}
                  dir="auto"
                  lang={isThaanaText(excerpt) ? 'dv' : undefined}
                  data-selectable
                >
                  {excerpt}
                </div>
              {/if}
            {:else}
              <div class="web-text-pane" data-selectable>
                {#if excerpt}
                  <blockquote
                    class="web-excerpt"
                    style:--anchor-accent={anchorColor ? anchorColorCss(anchorColor) : 'var(--accent-solid)'}
                    class:has-anchor={true}
                    dir="auto"
                    lang={isThaanaText(excerpt) ? 'dv' : undefined}
                  >
                    {excerpt}
                  </blockquote>
                {/if}
                <div class="url-card-host">{displayHost}</div>
                {#if displayHref}
                  <div class="url-card-href">{displayHref}</div>
                {/if}
                {#if preview?.browser?.nodeCount}
                  <div class="web-trail-meta">
                    {preview.browser.nodeCount} {preview.browser.nodeCount === 1 ? 'page' : 'pages'}
                    {#if preview.browser.annotationCount}
                      · {preview.browser.annotationCount} {preview.browser.annotationCount === 1 ? 'note' : 'notes'}
                    {/if}
                  </div>
                {/if}
              </div>
            {/if}

            <div class="web-card-actions" class:always-show={selected}>
              {#if onopenbrowser}
                <Tooltip label={annotationId ? 'Focus Note' : 'Open'} text={annotationId ? 'Focus note in Browser' : 'Open in Browser'}>
                  {#snippet trigger({ props })}
                    <Button {...props} variant="plain" class="card-action-btn"
                      onpointerdown={(e) => e.stopPropagation()}
                      onclick={(e) => { e.stopPropagation(); onopenbrowser?.(card, preview) }}>
                      <ExternalLink size={12} strokeWidth={1.85} />
                      <span>{annotationId ? 'Focus Note' : 'Open'}</span>
                    </Button>
                  {/snippet}
                </Tooltip>
              {/if}
              {#if liveTab && onrefreshsnapshot && editable}
                <Tooltip label="Snapshot" text="Refresh snapshot from Browser">
                  {#snippet trigger({ props })}
                    <Button {...props} variant="plain" class="card-action-btn snapshot-action"
                      disabled={refreshingCardId === card.id}
                      onpointerdown={(e) => e.stopPropagation()}
                      onclick={(e) => { e.stopPropagation(); void triggerRefreshSnapshot(card, liveTab.id) }}>
                      <Camera size={12} strokeWidth={1.85} />
                      <span>{refreshingCardId === card.id ? 'Saving…' : 'Snapshot'}</span>
                    </Button>
                  {/snippet}
                </Tooltip>
              {/if}
              {#if annotationId && !onopenbrowser}
                <span class="annotation-pill">
                  <MapPin size={11} strokeWidth={1.85} />
                  <span>Note</span>
                </span>
              {/if}
            </div>
          </div>
        {:else}
          <div class="broken-state">
            <div class="broken-head">
              <FileText size={15} strokeWidth={1.75} />
              <span>{card.title || card.cardKind}</span>
            </div>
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
    z-index: var(--z-dock);
  }

  .card-overlay-layer.shared-stack {
    z-index: auto;
    overflow: visible;
  }

  .canvas-card {
    position: absolute;
    inset-block-start: 0;
    inset-inline-start: 0;
    transform-origin: center center;
    pointer-events: auto;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    border: 1px solid var(--bezel);
    border-radius: var(--r-canvas-card);
    box-shadow: var(--paper-shadow);
    overflow: hidden;
    user-select: none;
    cursor: default;
  }

  .canvas-card.popover-open {
    overflow: visible;
    z-index: var(--ui-popup-layer);
  }

  .card-overlay-layer.pass-through .canvas-card {
    pointer-events: none;
  }

  .canvas-card.selected {
    border-color: var(--accent-solid);
    outline: 2px solid var(--accent-solid);
  }

  .canvas-card.focused {
    border-color: var(--accent);
    outline: 2px solid var(--accent-tint);
  }

  .canvas-card.card-image-only {
    border: 0;
    background: var(--surface);
  }

  .canvas-card.card-image-only.focused {
    outline-color: var(--accent);
  }

  .canvas-card.card-image-only .card-body {
    border-radius: inherit;
  }

  .card-header {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    block-size: 34px;
    padding: 0 10px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
    border-start-start-radius: inherit;
    border-start-end-radius: inherit;
  }

  .card-kind-icon {
    flex: none;
    display: inline-flex;
    align-items: center;
    color: var(--muted);
  }

  .card-favicon {
    inline-size: 14px;
    block-size: 14px;
    border-radius: var(--r-link);
    object-fit: contain;
  }

  .card-title {
    flex: 1 1 auto;
    min-inline-size: 0;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .card-badge {
    flex: none;
    max-inline-size: 46%;
    font-size: var(--fs-11-5);
    color: var(--quiet);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .card-web-meta {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    max-inline-size: 52%;
  }

  .card-web-meta .card-badge { flex: 1 1 auto; max-inline-size: none; }

  .live-tab-tag {
    flex: none;
    padding: 1px 5px;
    border-radius: var(--r-chip);
    background: var(--accent-tint);
    color: var(--accent);
    font-size: var(--fs-10);
    font-weight: 600;
    line-height: 1.3;
    letter-spacing: 0.01em;
  }

  .card-slide-nav,
  .card-quick-controls {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }

  .card-slide-nav :global(.card-hdr-btn) {
    opacity: 0;
    transition: opacity 0.12s ease;
  }

  .canvas-card:is(:hover, :focus-within) .card-slide-nav :global(.card-hdr-btn),
  .card-slide-nav.always-show :global(.card-hdr-btn) {
    opacity: 1;
  }

  .canvas-card :global(.card-hdr-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 20px;
    block-size: 20px;
    min-block-size: 20px;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
    white-space: nowrap;
  }

  .canvas-card :global(.card-hdr-btn:hover:enabled) {
    background: var(--hover);
    color: var(--ink);
  }

  .canvas-card :global(.card-hdr-pill),
  .canvas-card :global(.card-badge-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 3px;
    block-size: 21px;
    min-block-size: 21px;
    max-inline-size: 120px;
    padding: 0 6px;
    border: 1px solid transparent;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .canvas-card :global(.card-hdr-pill) {
    border-color: var(--line);
    background: var(--surface);
    color: var(--ink);
  }

  .canvas-card :global(.card-hdr-pill:hover),
  .canvas-card :global(.card-badge-btn:hover:enabled),
  .canvas-card :global(.card-badge-btn[aria-expanded='true']) {
    background: var(--hover);
    color: var(--ink);
    border-color: var(--bezel);
  }

  .card-popover {
    position: absolute;
    inset-block-start: 36px;
    inset-inline-end: 8px;
    min-inline-size: 170px;
    max-inline-size: min(260px, calc(100% - 16px));
    max-block-size: 196px;
    overflow-y: auto;
    padding: 4px;
    border: 1px solid var(--bezel);
    border-radius: var(--r-control);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    z-index: var(--ui-popup-layer);
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
  }

  .pop-group-label {
    flex: none;
    padding: 4px 8px 2px;
    font-size: var(--fs-10);
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--quiet);
  }

  .canvas-card :global(.card-pop-item) {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 6px;
    inline-size: 100%;
    min-block-size: 26px;
    padding: 4px 8px;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-12);
    text-align: start;
    white-space: nowrap;
  }

  .canvas-card :global(.card-pop-item:hover) {
    background: var(--hover);
  }

  .canvas-card :global(.card-pop-item.active) {
    background: var(--selection);
    color: var(--accent);
  }

  .pop-num {
    flex: none;
    color: var(--quiet);
    font-variant-numeric: tabular-nums;
  }

  .pop-label {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .pop-sub {
    flex: none;
    font-size: var(--fs-badge);
    color: var(--quiet);
  }

  .card-body {
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    border-end-start-radius: inherit;
    border-end-end-radius: inherit;
  }

  .card-body [data-selectable] {
    cursor: text;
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
    min-block-size: 0;
    padding: 12px 14px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    overflow-y: auto;
  }

  .doc-card-heading {
    font-family: var(--writing-font, Georgia, serif);
    font-size: var(--fs-16);
    font-weight: 700;
    line-height: 1.3;
    color: var(--ink);
  }

  .doc-card-markdown {
    font-family: var(--writing-font, Georgia, serif);
    font-size: var(--fs-13);
    line-height: 1.55;
    color: var(--ink);
  }

  .doc-card-markdown :global(h1),
  .doc-card-markdown :global(h2),
  .doc-card-markdown :global(h3) {
    margin: 0 0 6px;
    font-size: calc(var(--fs-14) + .5px);
    font-weight: 700;
    line-height: 1.3;
    color: var(--ink);
  }

  .doc-card-markdown :global(p) {
    margin: 0 0 6px;
    color: var(--muted);
  }

  .doc-card-markdown :global(ul),
  .doc-card-markdown :global(ol) {
    margin: 0 0 6px;
    padding-inline-start: 18px;
    color: var(--muted);
  }

  .doc-card-markdown :global(li) {
    margin-block: 2px;
  }

  .doc-card-markdown :global(blockquote) {
    margin: 4px 0 6px;
    padding-inline-start: 10px;
    border-inline-start: 2.5px solid var(--accent-solid);
    color: var(--muted);
  }

  .doc-card-markdown :global(code) {
    font-family: var(--mono-font);
    font-size: var(--fs-11-5);
    padding: 1px 4px;
    border-radius: var(--r-paper);
    background: var(--surface);
    color: var(--ink);
  }

  .doc-card-markdown :global(pre) {
    margin: 4px 0 6px;
    padding: 7px 9px;
    border-radius: var(--r-chip);
    background: var(--surface);
    overflow-x: auto;
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    direction: ltr;
  }

  .doc-card-markdown :global(table) {
    border-collapse: collapse;
    inline-size: 100%;
    font-size: var(--fs-11-5);
    margin-block: 4px;
  }

  .doc-card-markdown :global(th),
  .doc-card-markdown :global(td) {
    border: 1px solid var(--line);
    padding: 3px 6px;
  }

  .doc-card-empty {
    margin: 0;
    font-size: var(--fs-12-5);
    color: var(--quiet);
  }

  .chart-card-body {
    flex: 1 1 auto;
    min-block-size: 0;
    padding: 8px 10px 6px;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    overflow: hidden;
  }

  .chart-card-body :global(.chart) {
    flex: 1 1 auto;
    min-block-size: 0;
    block-size: 100%;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .chart-card-body :global(figcaption) {
    flex: none;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .chart-card-body :global(svg) {
    flex: 1 1 auto;
    min-block-size: 0;
    inline-size: 100%;
    block-size: 100%;
  }

  .chart-card-body :global(.key) {
    flex: none;
  }

  .sheet-body {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow: auto;
    background: var(--paper);
  }

  .card-sheet {
    border-collapse: collapse;
    inline-size: 100%;
    font-size: var(--fs-12);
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
    font-size: var(--fs-11);
    text-align: center;
  }

  .card-sheet .sheet-corner,
  .card-sheet .sheet-row-num {
    inline-size: 28px;
    color: var(--quiet);
    font-variant-numeric: tabular-nums;
  }

  .card-sheet td {
    unicode-bidi: isolate;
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
    display: block;
    inline-size: 100%;
    block-size: 100%;
    object-fit: cover;
    object-position: center;
  }

  .media-img-placeholder {
    display: flex;
    align-items: center;
    justify-content: center;
    inline-size: 100%;
    block-size: 100%;
    color: var(--quiet);
    background: var(--surface);
  }

  .media-img-placeholder.broken {
    color: var(--muted);
  }

  .audio-card-body {
    flex: 1 1 auto;
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 10px 16px;
    background: var(--paper);
  }

  .canvas-card :global(.audio-play-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 32px;
    block-size: 32px;
    min-block-size: 32px;
    padding: 0;
    border: 1px solid var(--bezel);
    border-radius: var(--r-full);
    background: var(--surface);
    color: var(--ink);
    white-space: nowrap;
  }

  .canvas-card :global(.audio-play-btn:hover:enabled) {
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

  .canvas-card :global(.video-play-pill) {
    position: relative;
    z-index: var(--z-sticky);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 42px;
    block-size: 42px;
    min-block-size: 42px;
    padding: 0;
    border: 1px solid var(--bezel);
    border-radius: var(--r-full);
    background: var(--elevated);
    color: var(--ink);
    box-shadow: var(--raise-2);
    white-space: nowrap;
  }

  .web-card-body {
    position: relative;
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
    background: var(--paper);
    overflow: hidden;
  }

  .web-snapshot-frame {
    flex: 1 1 auto;
    min-block-size: 0;
    background: var(--surface);
    overflow: hidden;
  }

  .web-snapshot-frame img {
    display: block;
    inline-size: 100%;
    block-size: 100%;
    object-fit: cover;
    object-position: top center;
  }

  .web-snapshot-frame.element-clip img {
    object-fit: cover;
    object-position: center;
  }

  .web-text-pane {
    flex: 1 1 auto;
    min-block-size: 0;
    padding: 12px 14px;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 5px;
    overflow-y: auto;
  }

  .web-excerpt {
    margin: 0;
    font-size: var(--fs-12-5);
    line-height: 1.45;
    color: var(--ink);
    overflow: hidden;
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
  }

  .web-excerpt.has-anchor {
    padding: 6px 9px;
    border-radius: var(--r-chip);
    background: color-mix(in srgb, var(--anchor-accent, var(--warning)) 9%, var(--paper));
  }

  .web-excerpt.compact {
    flex: none;
    padding: 6px 10px;
    background: var(--chrome);
    border-block-start: 1px solid var(--line);
    -webkit-line-clamp: 2;
    line-clamp: 2;
  }

  .url-card-host {
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .url-card-href {
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    color: var(--quiet);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .web-trail-meta {
    font-size: var(--fs-11);
    color: var(--quiet);
  }

  .web-card-actions {
    position: absolute;
    inset-block-end: 8px;
    inset-inline-end: 8px;
    max-inline-size: calc(100% - 16px);
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    align-items: center;
    gap: var(--ui-row-gap) 6px;
    opacity: 0;
    transition: opacity 0.12s ease;
  }

  .canvas-card:is(:hover, :focus-within) .web-card-actions,
  .web-card-actions.always-show {
    opacity: 1;
  }

  .annotation-pill {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    padding: 2px 6px;
    border-radius: var(--r-chip);
    background: var(--elevated);
    border: 1px solid var(--bezel);
    font-size: var(--fs-11);
    color: var(--muted);
  }

  .broken-state {
    flex: 1 1 auto;
    padding: 12px;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 10px;
    background: var(--surface);
  }

  .broken-head {
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: var(--fs-12-5);
    font-weight: 500;
    color: var(--ink);
  }

  .broken-head :global(svg) {
    flex: none;
    color: var(--warning);
  }

  .broken-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .canvas-card :global(.card-action-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    min-block-size: 26px;
    block-size: 26px;
    padding: 0 9px;
    border: 1px solid var(--field-line);
    border-radius: var(--r-full);
    background: var(--elevated);
    color: var(--ink);
    font-size: var(--fs-11);
    font-weight: 500;
    white-space: nowrap;
    box-shadow: var(--raise-1);
  }

  .canvas-card :global(.snapshot-action) { min-inline-size: 90px; }

  .canvas-card :global(:is(.card-action-btn, .video-play-pill):enabled:is(:hover, :focus-visible)) {
    background: var(--ink);
    color: var(--paper);
    border-color: var(--paper);
    box-shadow: var(--raise-2);
  }

  .canvas-card :global(.card-action-btn:disabled) {
    background: var(--surface);
    color: var(--muted);
    opacity: 1;
  }

  .canvas-card :global(.card-action-btn.danger) {
    color: var(--danger);
  }

  .canvas-card :global(.card-action-btn.danger:hover:not(:disabled)) {
    background: var(--danger-solid);
    color: var(--control-white);
    border-color: var(--paper);
  }

  .skeleton-lines {
    flex: 1 1 auto;
    padding: 14px 16px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .skel {
    display: block;
    block-size: 9px;
    border-radius: var(--r-option);
    background: var(--line);
  }
</style>
