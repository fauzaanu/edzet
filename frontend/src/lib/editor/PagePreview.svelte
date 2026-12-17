<script lang="ts">
  // The exact page layout, read only: a sandboxed frame running the paginator.
  import { richContext, richDocumentBlocks, type MarkdownDirection } from '../markdown'
  import { documentFontCSS } from '../documentFonts'
  import { localMarkdownMedia } from '../media'
  import { htmlDesign } from '../htmlDesign/feature.svelte'
  import { cleanStylesheet } from '../plugins/sanitize'
  import { previewDocument } from './previewPage'

  let { body, layout, title = '', direction = 'auto', htmlCss = '', baseFonts }: {
    body: string
    layout: unknown
    title?: string
    direction?: MarkdownDirection
    htmlCss?: string
    baseFonts?: { dhivehiFont?: string; englishFont?: string; lineHeight?: number }
  } = $props()

  const parsed = $derived(richDocumentBlocks(body, richContext(layout, direction, title, baseFonts)
    ?? richContext({ dialect: 1 }, direction, title, baseFonts)!))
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
      const pages = document.querySelectorAll('.ez-pages > [data-ez-page]');
      const width = document.documentElement.clientWidth;
      for (const page of pages) {
        if (!page.previousElementSibling?.classList.contains('preview-label')) {
          const label = document.createElement('div');
          label.className = 'preview-label';
          label.lang = 'en';
          label.textContent = 'Page ' + page.dataset.ezPage + ' of ' + pages.length;
          page.before(label);
        }
        page.style.setProperty('--preview-scale', Math.min(1, Math.max(1, width - 40) / parseFloat(page.style.width)));
      }
    };
    new MutationObserver(fit).observe(document, { subtree: true, attributeFilter: ['data-ez-page'] });
    addEventListener('resize', fit);
  <\/script>`
  const source = $derived(previewDocument(parsed, {
    title, date: new Date().toISOString().slice(0, 10),
    css: documentFontCSS + (htmlDesign.enabled && htmlCss ? cleanStylesheet(htmlCss) : '') + screen,
    image: path => {
      const media = localMarkdownMedia(path)
      return media ? new URL(media.url, window.location.href).href : path
    },
  }).replace('</head>', decorate + '</head>'))

</script>

<iframe class="page-preview" title="Page preview" sandbox="allow-scripts" srcdoc={source}></iframe>

<style>
  .page-preview { display: block; inline-size: 100%; block-size: 100%; min-block-size: 0; flex: 1 1 auto; border: 0; background: var(--frame); }
</style>
