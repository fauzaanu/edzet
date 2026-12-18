<script module lang="ts">
  import { hooks } from './plugins/core.svelte'
  import { plugins } from './plugins/runtime.svelte'
  import { sanitizePluginHTML } from './plugins/sanitize'
  import { registerMarkdownPlugins } from './markdown'

  // True only while a MarkdownContent renders: its fences become live blocks.
  // The HTML view and HTML/PDF export share the adapter and get static HTML.
  let live = false

  /** Where a block of Markdown sits in the open document, for live blocks and inline widgets. */
  export interface BlockPlace {
    documentId: string
    start: number
    end: number
    /** Writes a new source into the fence at this place. */
    updateSource?: (next: string) => void
  }

  // Plugin block renderers and markdown:* filters, shared with the HTML view
  // and HTML/PDF export through renderMarkdownWithPlugins.
  registerMarkdownPlugins({
    hasBlockRenderers: () => plugins.blockRenderers.length > 0,
    hasBlockRenderer: language => plugins.blockRenderers.some(item => item.language === language),
    renderBlock: (language, source) => plugins.renderBlock(language, source, { live }),
    hasFilters: () => hooks.hasFilter('markdown:beforeRender') || hooks.hasFilter('markdown:afterRender'),
    beforeRender(source, context) {
      const filtered: unknown = hooks.applyFiltersSync('markdown:beforeRender', source, context)
      return typeof filtered === 'string' ? filtered : source
    },
    afterRender(html, context) {
      const output: unknown = hooks.applyFiltersSync('markdown:afterRender', html, context)
      // Plugin output follows the same trust model as plugin block renderers.
      return typeof output === 'string' && output !== html ? sanitizePluginHTML(output) : html
    },
  })
</script>

<script lang="ts">
  import type { Token } from 'marked'
  import { Browser } from '@wailsio/runtime'
  import { onMount, tick, untrack } from 'svelte'
  import { renderMarkdownWithPlugins, renderRichDocument, richContext, safeMarkdownLink, withRichPlugins, type MarkdownDirection } from './markdown'
  import { renderStreamingBlock, splitStreamingMarkdown } from './ai/streamingMarkdown'
  import RichStyle from './editor/RichStyle.svelte'
  import { hookState } from './plugins/core.svelte'
  import type { BlockMountParams, InlineWidgetEntry } from './plugins/runtime.svelte'

  let { text, direction = 'auto', vaultMedia = false, token, place, layout, rendered, title = '', streaming = false }: {
    text: string; direction?: MarkdownDirection; vaultMedia?: boolean; token?: Token
    /** A stored edzet_layout: the whole text renders through docmodel. */
    layout?: unknown
    /** docmodel HTML already rendered for this block by the editor. */
    rendered?: string
    title?: string
    /** Set for a block of the open document. */
    place?: BlockPlace
    /** True while a live AI reply is streaming: splits settled blocks and bypasses the global LRU cache. */
    streaming?: boolean
  } = $props()
  const context = $derived(rendered === undefined ? richContext(layout, direction, title) : null)
  const useStreaming = $derived(streaming && !context && rendered === undefined)

  // Memoizes rendered HTML of completed blocks within this streaming component
  // so settled paragraphs/fences parse once and keep stable DOM nodes.
  let settledCacheKey = ''
  const settledCache = new Map<string, string>()

  const streamed = $derived.by(() => {
    if (!useStreaming) return null
    const rev = hookState.markdownRevision
    const renderers = plugins.blockRenderers
    const cacheKey = `${direction}:${vaultMedia ? 1 : 0}:${rev}:${renderers.length}`
    if (cacheKey !== settledCacheKey) {
      settledCacheKey = cacheKey
      settledCache.clear()
    }
    const { settled, active } = splitStreamingMarkdown(text)
    live = true
    try {
      const settledHtml = settled.map(block => {
        let out = settledCache.get(block)
        if (out === undefined) {
          out = renderStreamingBlock(block, direction, vaultMedia)
          settledCache.set(block, out)
        }
        return out
      })
      const activeHtml = active ? renderStreamingBlock(active, direction, vaultMedia) : ''
      return { settledHtml, activeHtml }
    } finally {
      live = false
    }
  })

  // Reading the markdown hook revision and the block renderers rerenders this
  // content when a plugin adds or removes a markdown:* filter or renderer.
  let html = $derived.by(() => {
    if (useStreaming) return ''
    void hookState.markdownRevision
    void plugins.blockRenderers
    live = true
    try {
      if (rendered !== undefined) return withRichPlugins(rendered, direction, text)
      if (context) return withRichPlugins(renderRichDocument(text, context), direction, text)
      return renderMarkdownWithPlugins(text, direction, vaultMedia, token)
    } finally {
      live = false
    }
  })
  let container: HTMLDivElement

  // Live plugin blocks. Each placeholder in the rendered HTML gets the
  // plugin's DOM, and every mount is undone when the HTML changes, the place
  // moves, the plugin stops or this content leaves the page.
  // While streaming, only re-scan when a new settled block completes (not on
  // every active token frame) so live blocks never thrash at 60 fps.
  const placeDocument = $derived(place?.documentId)
  const mountTrigger = $derived(useStreaming
    ? `s:${streamed?.settledHtml.length ?? 0}:${hookState.markdownRevision}:${plugins.blockRenderers.length}`
    : html)
  $effect(() => {
    void mountTrigger
    const documentId = placeDocument
    const mounts: { destroy(): void }[] = []
    let cancelled = false
    void tick().then(() => {
      if (cancelled || !container) return
      for (const node of container.querySelectorAll<HTMLElement>('.plugin-block-live[data-block-language]')) {
        mounts.push(untrack(() => mountBlockProcessor(node, {
          language: node.dataset.blockLanguage ?? '', source: node.dataset.blockSource ?? '', direction, documentId,
          get blockStart() { return place?.start },
          get blockEnd() { return place?.end },
          updateSource: documentId ? next => place?.updateSource?.(next) : undefined,
        })))
      }
    })
    return () => {
      cancelled = true
      for (const mount of mounts) mount.destroy()
    }
  })

  /** The Svelte action that mounts a plugin's live block: the plugin's cleanup runs on unmount, a source change and plugin disable. */
  function mountBlockProcessor(node: HTMLElement, params: BlockMountParams) {
    return plugins.mountBlockProcessor(node, params)
  }

  // Inline widgets, in blocks of the open document only. The matched text is
  // swapped for the widget and put back when the widget goes away, so the
  // rendered Markdown is whole again whatever happens to the plugin.
  $effect(() => {
    void html
    const documentId = placeDocument
    const widgets = plugins.inlineWidgets
    if (!documentId || !widgets.length) return
    const undo: (() => void)[] = []
    let cancelled = false
    void tick().then(() => {
      if (cancelled || !container) return
      untrack(() => {
        for (const entry of widgets) placeWidgets(entry, documentId, undo)
      })
    })
    return () => {
      cancelled = true
      for (const step of undo.reverse()) step()
    }
  })

  const maxWidgetsPerBlock = 200

  function placeWidgets(entry: InlineWidgetEntry, documentId: string, undo: (() => void)[]) {
    const walker = document.createTreeWalker(container, NodeFilter.SHOW_TEXT, {
      acceptNode: node => node.parentElement?.closest('code, pre, .plugin-block, .plugin-inline-widget')
        ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT,
    })
    const nodes: Text[] = []
    for (let node = walker.nextNode(); node; node = walker.nextNode()) nodes.push(node as Text)
    let placed = 0
    for (const first of nodes) {
      let node = first
      entry.match.lastIndex = 0
      for (let found = entry.match.exec(node.data); found && placed < maxWidgetsPerBlock; found = entry.match.exec(node.data)) {
        if (!found[0]) break
        // Split the text around the match and stand the widget in for it.
        const matched = node.splitText(found.index)
        const rest = matched.splitText(found[0].length)
        const widget = document.createElement('span')
        widget.className = 'plugin-inline-widget'
        widget.contentEditable = 'false'
        widget.dir = 'auto'
        const original = matched.data
        matched.replaceWith(widget)
        const end = plugins.renderInlineWidget(entry, { text: original, groups: found.slice(1).map(group => group ?? '') }, widget,
          { documentId, get blockStart() { return place?.start ?? 0 }, get blockEnd() { return place?.end ?? 0 } })
        undo.push(() => {
          end()
          // The plugin's own cleanup may already have removed the widget.
          if (widget.isConnected) widget.replaceWith(document.createTextNode(original))
          else if (rest.isConnected) rest.before(document.createTextNode(original))
        })
        placed++
        node = rest
        entry.match.lastIndex = 0
      }
    }
  }

  onMount(() => {
    function openLink(event: MouseEvent) {
      const link = event.target instanceof Element ? event.target.closest('a') : null
      if (!link) return
      event.preventDefault()
      const url = link.getAttribute('href')
      if (url && safeMarkdownLink(url)) void Browser.OpenURL(url).catch(() => undefined)
    }

    container.addEventListener('click', openLink)
    return () => container.removeEventListener('click', openLink)
  })
</script>

{#if context}<RichStyle {context} />{/if}
<div class="markdown-content" class:ez-rich={rendered !== undefined || !!context} dir={direction} lang={direction === 'auto' ? undefined : direction === 'rtl' ? 'dv' : 'en'} bind:this={container}>
  {#if streamed}
    {#each streamed.settledHtml as blockHtml, index (index)}{@html blockHtml}{/each}{#if streamed.activeHtml}{@html streamed.activeHtml}{/if}
  {:else}
    {@html html}
  {/if}
</div>
