<script lang="ts">
  import type { Token } from 'marked'
  import { Browser } from '@wailsio/runtime'
  import { onMount } from 'svelte'
  import { renderMarkdown, safeMarkdownLink, type MarkdownDirection } from './markdown'

  let { text, direction = 'auto', vaultMedia = false, token }: {
    text: string; direction?: MarkdownDirection; vaultMedia?: boolean; token?: Token
  } = $props()
  let html = $derived(renderMarkdown(text, direction, vaultMedia, token))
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
