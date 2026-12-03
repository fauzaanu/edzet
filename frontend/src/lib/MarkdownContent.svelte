<script lang="ts">
  import type { Token } from 'marked'
  import { Browser } from '@wailsio/runtime'
  import { onMount } from 'svelte'
  import { renderMarkdown, safeMarkdownLink, type MarkdownDirection } from './markdown'
  import { hooks, hookState } from './plugins/core.svelte'

  let { text, direction = 'auto', vaultMedia = false, token }: {
    text: string; direction?: MarkdownDirection; vaultMedia?: boolean; token?: Token
  } = $props()
  // Plugin filters run only while a plugin has registered one. Reading the
  // revision rerenders this content when filters are added or removed.
  let html = $derived.by(() => {
    void hookState.revision
    if (!hooks.hasFilter('markdown:beforeRender') && !hooks.hasFilter('markdown:afterRender')) {
      return renderMarkdown(text, direction, vaultMedia, token)
    }
    const context = { direction, document: vaultMedia }
    const filtered: unknown = hooks.applyFiltersSync('markdown:beforeRender', text, context)
    const source = typeof filtered === 'string' ? filtered : text
    // The parsed block token only matches the original source.
    const rendered = renderMarkdown(source, direction, vaultMedia, source === text ? token : undefined)
    const output: unknown = hooks.applyFiltersSync('markdown:afterRender', rendered, { ...context, source })
    return typeof output === 'string' ? output : rendered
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
