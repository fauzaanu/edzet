<script lang="ts">
  // The exact page layout, read only: a sandboxed frame running the paginator.
  import { richContext, richDocumentBlocks, type MarkdownDirection } from '../markdown'
  import { localMarkdownMedia } from '../media'
  import { htmlDesign } from '../htmlDesign/feature.svelte'
  import { cleanStylesheet } from '../plugins/sanitize'
  import { findClicked, previewDocument } from './previewPage'

  let { body, layout, title = '', direction = 'auto', htmlCss = '', baseFonts, onpick }: {
    body: string
    layout: unknown
    title?: string
    direction?: MarkdownDirection
    htmlCss?: string
    baseFonts?: { dhivehiFont?: string; englishFont?: string; lineHeight?: number }
    /** A block was clicked: return to editing it. */
    onpick: (offset: number) => void
  } = $props()

  let frame = $state<HTMLIFrameElement>()
  const parsed = $derived(richDocumentBlocks(body, richContext(layout, direction, title, baseFonts)
    ?? richContext({ dialect: 1 }, direction, title, baseFonts)!))
  const source = $derived(previewDocument(parsed, {
    title, date: new Date().toISOString().slice(0, 10),
    css: htmlDesign.enabled && htmlCss ? cleanStylesheet(htmlCss) : '',
    image: path => {
      const media = localMarkdownMedia(path)
      return media ? new URL(media.url, window.location.href).href : path
    },
  }))

  function message(event: MessageEvent) {
    if (!frame || event.source !== frame.contentWindow) return
    const words = (event.data as { edzetPreview?: unknown } | null)?.edzetPreview
    if (typeof words !== 'string') return
    const offset = findClicked(parsed, words, title)
    if (offset !== null) onpick(offset)
  }
</script>

<svelte:window onmessage={message} />

<iframe class="page-preview" bind:this={frame} title="Page preview" sandbox="allow-scripts" srcdoc={source}></iframe>

<style>
  .page-preview { display: block; inline-size: 100%; block-size: 100%; min-block-size: 70vh; border: 0; }
</style>
