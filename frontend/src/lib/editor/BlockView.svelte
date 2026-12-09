<script lang="ts">
  // One node of a rich document. A wrapper (section, columns, callout, box,
  // grid, keep) draws its element and recurses, so each child stays its own
  // editable, glowable unit; a unit is drawn by the editor's snippet.
  import type { Snippet } from 'svelte'
  import { renderHTML } from '../docmodel/html'
  import type { RichDocument, RichNode } from '../markdown'
  import BlockView from './BlockView.svelte'

  let { node, parsed, unit, empty }: {
    node: RichNode
    parsed: RichDocument
    unit: Snippet<[number]>
    /** Shown in a wrapper with nothing in it, at its content offset. */
    empty: Snippet<[number]>
  } = $props()

  // The wrapper element is taken from the renderer, so it matches export.
  const shell = $derived.by(() => {
    if (node.type !== 'wrapper') return null
    const doc = { ...parsed.doc, blocks: [{ ...node.block, children: [] }] }
    const html = renderHTML({ ...parsed.resolved, doc }).html.replace(/^<div class="ez-doc"[^>]*>\n?/, '')
    const [, tag = 'div', source = ''] = /^<([a-z0-9]+)((?:\s+[a-z0-9-]+="[^"]*")*)>/.exec(html) ?? []
    const attrs: Record<string, string> = {}
    for (const [, name, value] of source.matchAll(/([a-z0-9-]+)="([^"]*)"/g)) {
      attrs[name!] = value!.replaceAll('&#34;', '"').replaceAll('&quot;', '"').replaceAll('&#39;', "'").replaceAll('&amp;', '&')
    }
    return { tag, attrs }
  })
</script>

{#if node.type === 'unit'}
  {@render unit(node.index)}
{:else if shell}
  <svelte:element this={shell.tag} {...shell.attrs} data-wrapper={node.block.kind}>
    {#if node.block.kind === 'callout' && typeof node.block.attrs?.title === 'string'}
      <p class="ez-callout-title" dir="auto">{node.block.attrs.title}</p>
    {/if}
    {#each node.children as child, index (index)}
      <BlockView node={child} {parsed} {unit} {empty} />
    {:else}
      {@render empty(node.block.contentStart)}
    {/each}
  </svelte:element>
{/if}
