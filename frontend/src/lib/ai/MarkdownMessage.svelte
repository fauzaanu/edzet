<script module lang="ts">
  import MarkdownIt from 'markdown-it'

  const markdown = new MarkdownIt({ html: false, maxNesting: 20 })
  markdown.validateLink = url => /^(https?:\/\/|mailto:)/i.test(url)
  markdown.renderer.rules.image = (tokens, index) => markdown.utils.escapeHtml(tokens[index].content)
  const renderLink = markdown.renderer.rules.link_open ?? (
    (tokens, index, options, _env, renderer) => renderer.renderToken(tokens, index, options)
  )
  markdown.renderer.rules.link_open = (tokens, index, options, env, renderer) => {
    tokens[index].attrSet('target', '_blank')
    tokens[index].attrSet('rel', 'noopener noreferrer')
    return renderLink(tokens, index, options, env, renderer)
  }
  markdown.core.ruler.push('direction', state => {
    for (const token of state.tokens) {
      if (token.block && token.nesting === 1) token.attrSet('dir', 'auto')
    }
  })
  for (const kind of ['code_block', 'fence']) {
    markdown.renderer.rules[kind] = (tokens, index) =>
      '<pre dir="ltr"><code dir="ltr">' + markdown.utils.escapeHtml(tokens[index].content) + '</code></pre>\n'
  }
</script>

<script lang="ts">
  import { Browser } from '@wailsio/runtime'
  import { onMount } from 'svelte'

  let container: HTMLDivElement
  onMount(() => {
    function openLink(event: MouseEvent) {
      const link = event.target instanceof Element ? event.target.closest('a') : null
      if (!link) return
      event.preventDefault()
      const url = link.getAttribute('href')
      if (url && markdown.validateLink(url)) void Browser.OpenURL(url).catch(() => undefined)
    }

    container.addEventListener('click', openLink)
    return () => container.removeEventListener('click', openLink)
  })

  let { text }: { text: string } = $props()
  let html = $derived(markdown.render(text))
</script>

<div class="markdown" dir="auto" bind:this={container}>
  <!-- markdown-it escapes raw HTML, filters links and renders images as plain text. -->
  {@html html}
</div>

<style>
  .markdown { font-family: var(--writing-font); line-height: 1.6; overflow-wrap: anywhere; }
  .markdown:dir(ltr), .markdown :global([dir="auto"]:dir(ltr)) { font-family: var(--ui-font); }
  .markdown :global(p) { margin: .4em 0; }
  .markdown :global(h1), .markdown :global(h2), .markdown :global(h3) { font-size: 1.15em; }
  .markdown :global(blockquote) { border-inline-start: 2px solid var(--line); margin: .5em 0; padding-inline-start: .65em; }
  .markdown :global(ul), .markdown :global(ol) { padding-inline-start: 24px; }
  .markdown :global(pre) { overflow: auto; background: var(--chrome); padding: .5em; }
  .markdown :global(code) { font-family: monospace; }
  .markdown :global(a) { color: var(--accent); }
</style>
