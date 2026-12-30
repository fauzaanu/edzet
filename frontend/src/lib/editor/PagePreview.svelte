<script module lang="ts">
  import type { Library, StyleID } from '../citations'
  import type { RichContext } from '../markdown'

  type LoadedCitations = {
    library: Library
    style?: StyleID | string
    locale?: string
  }

  // Module-level caches survive Reading view unmount/remount so toggling
  // Editing -> Reading -> Editing without edits skips re-parsing and srcdoc rebuild.
  const PREVIEW_CACHE_MAX = 4
  const previewSrcdocCache = new Map<string, string>()
  const previewContextCache = new Map<string, RichContext>()
  const previewCitationsCache = new Map<string, LoadedCitations | undefined>()
  let cachedInlineFontCSS: string | null = null

  function cacheSet<V>(map: Map<string, V>, key: string, value: V) {
    map.delete(key)
    map.set(key, value)
    if (map.size > PREVIEW_CACHE_MAX) {
      const oldest = map.keys().next().value
      if (oldest !== undefined) map.delete(oldest)
    }
  }
</script>

<script lang="ts">
  // The exact page layout, read only: a sandboxed frame running the paginator.
  import { onMount } from 'svelte'
  import { getDocumentCitations } from '../api/citations'
  import { richContext, richParse, type MarkdownDirection } from '../markdown'
  import { ensureMathEngine, isMathEngineLoaded, mathEngineVersion, onMathEngineReady } from '../docmodel/math'
  import { loadDocumentFontCSS } from '../documentFonts'
  import { localMarkdownMedia } from '../media'
  import { htmlDesign } from '../htmlDesign/feature.svelte'
  import { cleanStylesheet } from '../plugins/sanitize'
  import { previewDocument } from './previewPage'

  let { body, layout, title = '', direction = 'auto', htmlCss = '', baseFonts, documentId = '', documentVersion = 0, citations, citationStyle, citationLocale }: {
    body: string
    layout: unknown
    title?: string
    direction?: MarkdownDirection
    htmlCss?: string
    baseFonts?: { dhivehiFont?: string; englishFont?: string; lineHeight?: number }
    documentId?: string
    documentVersion?: number
    citations?: Library
    citationStyle?: StyleID | string
    citationLocale?: string
  } = $props()

  let mathVersion = $state(mathEngineVersion())
  let inlineFontCSS = $state(cachedInlineFontCSS ?? '')
  let fetchedCitations = $state.raw<LoadedCitations | undefined>(undefined)

  onMount(() => {
    const offMath = onMathEngineReady(() => { mathVersion = mathEngineVersion() })
    let cancelled = false
    if (cachedInlineFontCSS === null) {
      void loadDocumentFontCSS()
        .then(css => {
          cachedInlineFontCSS = css
          if (!cancelled) inlineFontCSS = css
        })
        .catch(() => {
          // Best effort: fall back to system fonts if inline font bundle fails to load.
        })
    }
    return () => {
      cancelled = true
      offMath()
    }
  })

  $effect(() => {
    if (!isMathEngineLoaded() && body.includes('$')) void ensureMathEngine()
  })

  $effect(() => {
    if (citations !== undefined) return
    const id = documentId
    const ver = documentVersion
    if (!id || (!body.includes('@') && !body.includes('bibliography'))) {
      fetchedCitations = undefined
      return
    }
    const cacheKey = `${id}\u0000${ver}`
    if (previewCitationsCache.has(cacheKey)) {
      fetchedCitations = previewCitationsCache.get(cacheKey)
    }
    let cancelled = false
    void getDocumentCitations(id)
      .then(res => {
        if (cancelled) return
        const next: LoadedCitations | undefined = res.library.items.length > 0
          ? { library: res.library, style: res.style, locale: res.locale }
          : undefined
        cacheSet(previewCitationsCache, cacheKey, next)
        if (JSON.stringify(fetchedCitations ?? null) !== JSON.stringify(next ?? null)) {
          fetchedCitations = next
        }
      })
      .catch(() => {
        if (!cancelled) fetchedCitations = undefined
      })
    return () => { cancelled = true }
  })

  // The sandbox cannot inherit app tokens. Leave its desk transparent and
  // fit only decorated pages so the paginator measures at full print size.
  const screen = `
    .preview-label { display: none; }
    @media screen {
      html { color-scheme: light dark; }
      html body { padding: 0 0 8px; background: transparent; }
      .ez-pages > .ez-page {
        color-scheme: light; cursor: default; zoom: var(--preview-scale, 1);
        box-shadow: 0 0 0 1px #10182824, 0 2px 5px #10182814, 0 8px 20px -6px #10182829;
      }
      .ez-pages > .preview-label {
        display: block; direction: ltr; inline-size: fit-content; margin: 14px auto 10px;
        padding: 2px 9px; border-radius: 6px; color: #505764; background: #f7f8fa;
        box-shadow: 0 0 0 1px #10182818; font: 500 12px/18px system-ui;
        font-variant-numeric: tabular-nums; user-select: none;
      }
    }
    @media screen and (prefers-color-scheme: dark) {
      .ez-pages > .preview-label { color: #b6bdc9; background: #262930; box-shadow: 0 0 0 1px #e8eeff1a; }
    }`
  // Observe the paginator's final page numbers, including a second pass for
  // page references. Labels sit outside the sheets and never enter the PDF.
  const decorate = `<script>
    const fit = () => {
      const width = document.documentElement.clientWidth;
      if (width <= 0) return;
      const pages = document.querySelectorAll('.ez-pages > [data-ez-page]');
      for (const page of pages) {
        if (!page.previousElementSibling?.classList.contains('preview-label')) {
          const label = document.createElement('div');
          label.className = 'preview-label';
          label.lang = 'en';
          label.textContent = 'Page ' + page.dataset.ezPage + ' of ' + pages.length;
          page.before(label);
        }
        const pageWidth = parseFloat(page.style.width) || width;
        if (pageWidth > 0) page.style.setProperty('--preview-scale', Math.min(1, Math.max(1, width - 40) / pageWidth));
      }
    };
    new MutationObserver(fit).observe(document, { subtree: true, attributeFilter: ['data-ez-page'] });
    if (typeof ResizeObserver === 'function') new ResizeObserver(fit).observe(document.documentElement);
    addEventListener('resize', fit);
  <\/script>`

  const layoutKey = $derived(JSON.stringify(layout ?? null))
  const baseFontsKey = $derived(JSON.stringify(baseFonts ?? null))
  const effectiveHtmlCss = $derived(htmlDesign.enabled && htmlCss ? htmlCss : '')
  const effectiveCitations = $derived(citations ?? fetchedCitations?.library)
  const effectiveCitationStyle = $derived(citationStyle ?? fetchedCitations?.style)
  const effectiveCitationLocale = $derived(citationLocale ?? fetchedCitations?.locale)
  const citationsKey = $derived(
    effectiveCitations
      ? `${effectiveCitationStyle ?? ''}\u0000${effectiveCitationLocale ?? ''}\u0000${JSON.stringify(effectiveCitations)}`
      : '',
  )

  const source = $derived.by(() => {
    const date = new Date().toISOString().slice(0, 10)
    const mver = mathVersion
    const fonts = inlineFontCSS
    const fontFlag = fonts ? '1' : '0'
    const cacheKey = `${date}\u0000${direction}\u0000${title}\u0000${mver}\u0000${fontFlag}\u0000${layoutKey}\u0000${baseFontsKey}\u0000${effectiveHtmlCss}\u0000${citationsKey}\u0000${body}`
    const hit = previewSrcdocCache.get(cacheKey)
    if (hit !== undefined) {
      cacheSet(previewSrcdocCache, cacheKey, hit)
      return hit
    }

    const ctxKey = `${direction}\u0000${title}\u0000${layoutKey}\u0000${baseFontsKey}`
    let ctx = previewContextCache.get(ctxKey)
    if (!ctx) {
      const parsedLayout = JSON.parse(layoutKey)
      const parsedBase = JSON.parse(baseFontsKey) ?? undefined
      ctx = richContext(parsedLayout, direction, title, parsedBase)
        ?? richContext({ dialect: 1 }, direction, title, parsedBase)!
      cacheSet(previewContextCache, ctxKey, ctx)
    }

    const parsed = richParse(body, ctx)
    const html = previewDocument(parsed, {
      title,
      date,
      css: fonts + (effectiveHtmlCss ? cleanStylesheet(effectiveHtmlCss) : '') + screen,
      image: path => {
        const media = localMarkdownMedia(path)
        return media ? new URL(media.url, window.location.href).href : path
      },
      citations: effectiveCitations,
      citationStyle: effectiveCitationStyle,
      citationLocale: effectiveCitationLocale,
    }).replace('</head>', () => decorate + '</head>')

    if (fonts && (isMathEngineLoaded() || !html.includes('ez-math-pending'))) {
      cacheSet(previewSrcdocCache, cacheKey, html)
    }
    return html
  })

</script>

<!-- Mount a fresh iframe per rendered document so rapid async srcdoc updates
     (citations, math, fonts) never abort an in-flight about:srcdoc navigation. -->
{#key source}
  <iframe class="page-preview" title="Page preview" sandbox="allow-scripts" srcdoc={source}></iframe>
{/key}

<style>
  .page-preview { display: block; inline-size: 100%; block-size: 100%; min-block-size: 0; flex: 1 1 auto; border: 0; background: var(--frame); }
</style>
