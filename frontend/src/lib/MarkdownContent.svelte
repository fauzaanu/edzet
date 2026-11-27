<script lang="ts">
  import { Browser } from '@wailsio/runtime'
  import { onMount } from 'svelte'
  import { renderMarkdown, safeMarkdownLink, type MarkdownDirection } from './markdown'

  let { text, direction = 'auto' }: { text: string; direction?: MarkdownDirection } = $props()
  let html = $derived(renderMarkdown(text, direction))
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

<div class="markdown" dir={direction} lang={direction === 'rtl' ? 'dv' : undefined} bind:this={container}>
  {@html html}
</div>
