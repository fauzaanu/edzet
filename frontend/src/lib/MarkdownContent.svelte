<script module lang="ts">
  import { hooks } from './plugins/core.svelte'
  import { plugins } from './plugins/runtime.svelte'
  import { sanitizePluginHTML } from './plugins/sanitize'
  import { registerMarkdownPlugins } from './markdown'

  // Plugin block renderers and markdown:* filters, shared with the HTML view
  // and HTML/PDF export through renderMarkdownWithPlugins.
  registerMarkdownPlugins({
    hasBlockRenderers: () => plugins.blockRenderers.length > 0,
    hasBlockRenderer: language => plugins.blockRenderers.some(item => item.language === language),
    renderBlock: (language, source) => plugins.renderBlock(language, source),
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
  import { onMount } from 'svelte'
  import { renderMarkdownWithPlugins, safeMarkdownLink, type MarkdownDirection } from './markdown'
  import { hookState } from './plugins/core.svelte'

  let { text, direction = 'auto', vaultMedia = false, token }: {
    text: string; direction?: MarkdownDirection; vaultMedia?: boolean; token?: Token
  } = $props()
  // Reading the hook revision and the block renderers rerenders this content
  // when a plugin adds or removes a filter or renderer.
  let html = $derived.by(() => {
    void hookState.revision
    void plugins.blockRenderers
    return renderMarkdownWithPlugins(text, direction, vaultMedia, token)
  })
  let container: HTMLDivElement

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

<div class="markdown-content" dir={direction} lang={direction === 'auto' ? undefined : direction === 'rtl' ? 'dv' : 'en'} bind:this={container}>
  {@html html}
</div>
