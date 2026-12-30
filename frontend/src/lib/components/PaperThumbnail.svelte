<script lang="ts" module>
  export type PreviewBlock = { kind: 'h1' | 'h2' | 'h3' | 'p' | 'li' | 'quote' | 'rule'; text: string }

  const INLINE = [
    [/!\[[^\]]*\]\([^)]*\)/g, ''],            // images
    [/\[([^\]]*)\]\([^)]*\)/g, '$1'],         // links
    [/<[^>]+>/g, ''],                          // inline HTML
    [/`([^`]*)`/g, '$1'],                      // code spans
    [/(\*{1,3}|_{2,3}|~~|==)(?=\S)|(?<=\S)(\*{1,3}|_{2,3}|~~|==)/g, ''], // emphasis marks
  ] as const

  function inline(text: string) {
    return INLINE.reduce((value, [pattern, replacement]) => value.replace(pattern, replacement), text).trim()
  }

  function same(a: string, b: string) {
    return a.trim().toLocaleLowerCase() === b.trim().toLocaleLowerCase()
  }

  /**
   * Turns Markdown into a short list of display blocks for a miniature page.
   * A leading heading that repeats `title` is dropped, so a card never shows its title twice.
   */
  export function previewBlocks(source: string, title = '', limit = 14): PreviewBlock[] {
    const blocks: PreviewBlock[] = []
    let fenced = false
    let paragraph: string[] = []
    const flush = () => {
      if (paragraph.length) blocks.push({ kind: 'p', text: inline(paragraph.join(' ')) })
      paragraph = []
    }
    for (const raw of source.replace(/^---\n[\s\S]*?\n---\n/, '').split('\n')) {
      if (blocks.length >= limit) break
      const line = raw.trim()
      if (/^(`{3,}|~{3,})/.test(line)) { flush(); fenced = !fenced; continue }
      if (!line) { flush(); continue }
      if (fenced) { paragraph.push(line); continue }
      const heading = /^(#{1,6})\s+(.*)$/.exec(line)
      const item = /^(?:[-+*]|\d+[.)])\s+(?:\[[ xX]\]\s+)?(.*)$/.exec(line)
      if (heading) {
        flush()
        const level = heading[1].length
        blocks.push({ kind: level === 1 ? 'h1' : level === 2 ? 'h2' : 'h3', text: inline(heading[2]) })
      } else if (/^(?:-{3,}|\*{3,}|_{3,})$/.test(line)) {
        flush(); blocks.push({ kind: 'rule', text: '' })
      } else if (item) {
        flush(); blocks.push({ kind: 'li', text: inline(item[1]) })
      } else if (line.startsWith('>')) {
        flush(); blocks.push({ kind: 'quote', text: inline(line.replace(/^>+\s*(?:\[![A-Za-z]+\]\s*)?/, '')) })
      } else if (line.startsWith('|')) {
        if (/^\|?[\s:|-]+\|?$/.test(line)) continue
        flush(); blocks.push({ kind: 'p', text: inline(line.split('|').map(cell => cell.trim()).filter(Boolean).join('   ')) })
      } else {
        paragraph.push(line)
      }
    }
    flush()
    const visible = blocks.filter(block => block.kind === 'rule' || block.text)
    if (title && visible[0]?.kind.startsWith('h') && same(visible[0].text, title)) visible.shift()
    return visible
  }
</script>

<script lang="ts">
  import type { Snippet } from 'svelte'

  /**
   * A miniature sheet of paper showing the first lines of a Markdown document.
   * Purely presentational: wrap it in a button or link. Lift it on hover from the
   * parent with `.paper-thumbnail { transform; box-shadow: var(--raise-popover) }`.
   */
  let {
    body = '',
    title = '',
    ratio = '4 / 3',
    fontSize = 7.5,
    lines = 14,
    children,
  }: {
    /** Markdown source to preview. Empty renders a blank sheet. */
    body?: string
    /** Card title shown elsewhere; a matching leading heading is stripped. */
    title?: string
    /** CSS aspect-ratio of the sheet, e.g. `4 / 3` or `132 / 170`. */
    ratio?: string
    /** Body text size in px; headings scale from it. */
    fontSize?: number
    /** Maximum number of blocks to lay out (overflow is clipped anyway). */
    lines?: number
    /** Optional overlay centered on the sheet (e.g. a "+" for a blank document). */
    children?: Snippet
  } = $props()

  const blocks = $derived(previewBlocks(body, title, lines))
</script>

<div class="paper-thumbnail" style:aspect-ratio={ratio} style:--fs-thumbnail="{fontSize}px" aria-hidden="true">
  {#if blocks.length}
    <div class="page">
      {#each blocks as block, index (index)}
        {#if block.kind === 'rule'}
          <hr />
        {:else}
          <p class={block.kind} dir="auto">{block.text}</p>
        {/if}
      {/each}
    </div>
  {/if}
  {#if children}<div class="overlay">{@render children()}</div>{/if}
</div>

<style>
  .paper-thumbnail {
    position: relative;
    inline-size: 100%;
    overflow: hidden;
    background: var(--paper);
    border-radius: var(--r-control);
    box-shadow: var(--paper-shadow);
    transition: transform 150ms var(--ease), box-shadow 150ms var(--ease);
  }
  .page {
    position: absolute;
    inset: 0;
    padding: calc(var(--fs-thumbnail) * 2) calc(var(--fs-thumbnail) * 2.2) 0;
    font-size: var(--fs-thumbnail);
    line-height: 1.55;
    color: color-mix(in srgb, var(--ink) 62%, var(--paper));
    font-family: var(--writing-font, var(--ui-font));
    text-align: start;
    white-space: normal;
    overflow-wrap: anywhere;
    -webkit-mask-image: linear-gradient(to bottom, #000 72%, transparent);
    mask-image: linear-gradient(to bottom, #000 72%, transparent);
    pointer-events: none;
    user-select: none;
  }
  p { margin: 0 0 .65em; }
  .h1, .h2, .h3 { color: var(--ink); font-weight: 600; line-height: 1.3; }
  .h1 { font-size: calc(var(--fs-thumbnail) * 1.75); margin-block-end: .45em; letter-spacing: -.01em; }
  .h2 { font-size: calc(var(--fs-thumbnail) * 1.3); margin-block: .9em .35em; }
  .h3 { font-size: calc(var(--fs-thumbnail) * 1.12); margin-block: .7em .3em; }
  .page > :first-child { margin-block-start: 0; }
  .li { position: relative; margin-block-end: .3em; padding-inline-start: 1.2em; }
  .li::before {
    content: '';
    position: absolute;
    inset-block-start: .7em;
    inset-inline-start: .35em;
    inline-size: .32em;
    block-size: .32em;
    border-radius: var(--r-circle);
    background: currentColor;
  }
  .quote { padding-inline-start: .9em; /* ui-ignore accent-border -- miniature markdown blockquote preview */ border-inline-start: 2px solid var(--field-line); color: var(--muted); }
  hr { margin: .9em 0; border: 0; border-block-start: 1px solid var(--line); }
  .overlay { position: absolute; inset: 0; display: grid; place-items: center; }
  @media (prefers-reduced-motion: reduce) { .paper-thumbnail { transition: none; } }
</style>
