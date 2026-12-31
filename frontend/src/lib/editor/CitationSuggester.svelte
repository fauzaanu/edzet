<script module lang="ts">
  import { dateYearString, type Name, type Reference } from '../citations'

  export interface CitationTrigger {
    /** Start offset in the block text to replace when picking a citation. */
    from: number
    /** Prefix before '@' (e.g. "[", "[+", "[-", or "" inside a multi-cite after ';'). */
    prefix: string
    /** Whether inserting should append a closing ']'. */
    closeBracket: boolean
    /** Current search query typed after '@'. */
    query: string
  }

  /**
   * Detects an active Pandoc citation autocomplete trigger before caret:
   *   - `[@query`
   *   - `[+@query`
   *   - `[-@query`
   *   - `[@first; @query`
   */
  export function detectCitationTrigger(text: string, caret: number): CitationTrigger | null {
    if (caret < 2 || caret > text.length) return null
    const lineStart = text.lastIndexOf('\n', caret - 1) + 1
    const before = text.slice(lineStart, caret)
    const openIdx = before.lastIndexOf('[')
    if (openIdx < 0) return null
    // Ignore escaped \[
    if (openIdx > 0 && before[openIdx - 1] === '\\') return null
    const inside = before.slice(openIdx + 1)
    // Abort if this bracket group was already closed or is a footnote [^
    if (inside.includes(']') || inside.startsWith('^')) return null

    // Multi-citation segment after ';', e.g. "[@smith2024; @ali"
    const semiIdx = inside.lastIndexOf(';')
    if (semiIdx >= 0) {
      const seg = inside.slice(semiIdx + 1)
      const match = /^(\s*)([+-]?)@([^\]\n;]*)$/.exec(seg)
      if (!match) return null
      const leading = match[1] ?? ''
      const mod = match[2] ?? ''
      const query = match[3] ?? ''
      const from = lineStart + openIdx + 1 + semiIdx + 1 + leading.length
      return { from, prefix: mod, closeBracket: false, query }
    }

    // Standard single/initial citation: [@query, [+@query, [-@query
    const match = /^([+-]?)@([^\]\n;]*)$/.exec(inside)
    if (!match) return null
    const mod = match[1] ?? ''
    const query = match[2] ?? ''
    return {
      from: lineStart + openIdx,
      prefix: '[' + mod,
      closeBracket: true,
      query,
    }
  }

  export function formatAuthorName(name: Name): string {
    if (name.literal) return name.literal
    const particle = name['non-dropping-particle'] ? name['non-dropping-particle'] + ' ' : ''
    if (name.family) return particle + name.family
    return name.given ?? ''
  }

  export function formatReferenceShortMeta(ref: Reference): string {
    const authors = ref.author?.length ? ref.author : ref.editor ?? []
    let authorText = ''
    if (authors.length === 1) {
      authorText = formatAuthorName(authors[0]!)
    } else if (authors.length === 2) {
      authorText = `${formatAuthorName(authors[0]!)} & ${formatAuthorName(authors[1]!)}`
    } else if (authors.length > 2) {
      authorText = `${formatAuthorName(authors[0]!)} et al.`
    }
    const year = dateYearString(ref.issued)
    if (authorText && year) return `${authorText}, ${year}`
    if (authorText) return authorText
    if (year) return year
    return ref.type || 'reference'
  }

  export function filterCitationReferences(refs: readonly Reference[], query: string): Reference[] {
    const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean)
    if (!tokens.length) return [...refs]
    return refs.filter(ref => {
      const authors = [...(ref.author ?? []), ...(ref.editor ?? [])]
        .map(a => [a.literal, a['non-dropping-particle'], a.family, a.given].filter(Boolean).join(' '))
        .join(' ')
      const haystack = [
        ref.id,
        ref.title,
        ref['container-title'],
        authors,
        dateYearString(ref.issued),
        ref.DOI,
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
      return tokens.every(tok => haystack.includes(tok))
    })
  }

  export function applyCitationCompletion(
    text: string,
    trigger: CitationTrigger,
    caret: number,
    citeKey: string,
  ): { start: number; end: number; insertion: string } {
    const hasTrailingClose = trigger.closeBracket && text[caret] === ']'
    const end = hasTrailingClose ? caret + 1 : caret
    const insertion = `${trigger.prefix}@${citeKey}${trigger.closeBracket ? ']' : ''}`
    return { start: trigger.from, end, insertion }
  }
</script>

<script lang="ts">
  import { winTitleBarHeight } from '../core/winChrome'
  import { untrack } from 'svelte'
  import { BookMarked } from '@lucide/svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { refDir } from '../citations'
  import { browserStore } from '../stores/browser.svelte'
  import { showInTopLayer, type CaretAnchor } from './slash'

  let {
    id,
    items,
    active,
    anchor,
    query = '',
    rtl = false,
    inline = false,
    onpick,
    onactive,
  }: {
    id: string
    items: readonly Reference[]
    active: number
    anchor: CaretAnchor
    query?: string
    rtl?: boolean
    /** Renders in normal document flow instead of top-layer popover (useful for tests/previews). */
    inline?: boolean
    onpick: (index: number) => void
    onactive: (index: number) => void
  } = $props()

  let list = $state<HTMLDivElement>()
  let width = $state(0)
  let height = $state(0)
  let viewportWidth = $state(typeof window !== 'undefined' ? window.innerWidth : 1280)
  let viewportHeight = $state(typeof window !== 'undefined' ? window.innerHeight : 800)

  const left = $derived(Math.max(8, Math.min(rtl ? anchor.x - width : anchor.x, viewportWidth - width - 8)))
  const top = $derived(
    anchor.bottom + height + 14 <= viewportHeight || anchor.top < winTitleBarHeight + height + 14
      ? Math.min(anchor.bottom + 6, Math.max(winTitleBarHeight + 8, viewportHeight - height - 8))
      : anchor.top - height - 6,
  )

  $effect(() => {
    if (inline || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    list?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' })
    void active
  })

  function mountLayer(node: HTMLElement) {
    if (inline) return
    return showInTopLayer(node)
  }
</script>

<svelte:window bind:innerWidth={viewportWidth} bind:innerHeight={viewportHeight} />

<div
  class="citation-suggester"
  class:inline
  {id}
  role="listbox"
  aria-label="Insert citation"
  dir="ltr"
  lang="en"
  popover={inline ? undefined : 'manual'}
  use:mountLayer
  bind:this={list}
  bind:offsetWidth={width}
  bind:offsetHeight={height}
  style:inset-inline-start={inline ? undefined : left + 'px'}
  style:top={inline ? undefined : top + 'px'}
>
  <div class="suggester-head">
    <span class="head-label">
      <BookMarked size={13} strokeWidth={1.75} aria-hidden="true" />
      <span>Cite reference</span>
      {#if query.trim()}
        <span class="query-chip">@{query.trim()}</span>
      {/if}
    </span>
    <span class="head-hint">↑↓ · Enter · Esc</span>
  </div>

  {#if items.length === 0}
    <div class="empty-state">No matching references</div>
  {:else}
    <div class="options-scroll">
      {#each items as item, index (item.id)}
        {@const itemDir = refDir(item)}
        <div
          class="option"
          id={id + '-' + index}
          role="option"
          tabindex="-1"
          aria-selected={index === active}
          onpointerdown={event => event.preventDefault()}
          onpointermove={() => { if (index !== active) onactive(index) }}
          onclick={() => onpick(index)}
          onkeydown={event => { if (event.key === 'Enter' && !event.isComposing) onpick(index) }}
        >
          <div class="option-top">
            <span class="citekey">@{item.id}</span>
            <span class="meta"><bdi dir="auto">{formatReferenceShortMeta(item)}</bdi></span>
          </div>
          <div class="title" dir={itemDir}>{item.title || 'Untitled reference'}</div>
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .citation-suggester {
    position: fixed;
    inset: auto;
    margin: 0;
    inline-size: min(360px, calc(100vw - 16px));
    max-inline-size: calc(100vw - 16px);
    padding: 0;
    overflow: hidden;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    color: var(--ink);
    font-family: var(--ui-font, inherit);
    font-size: var(--fs-13);
    line-height: 1.4;
  }
  .citation-suggester:popover-open { display: flex; flex-direction: column; }
  .citation-suggester.inline {
    position: relative;
    display: flex;
    flex-direction: column;
  }

  .suggester-head {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 7px 10px;
    border-block-end: 1px solid var(--line);
    background: var(--chrome);
    color: var(--muted);
    font-size: var(--fs-11);
  }
  .head-label {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-inline-size: 0;
    font-weight: 500;
  }
  .head-label :global(svg) { flex: none; color: var(--accent); }
  .query-chip {
    max-inline-size: 120px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 1px 5px;
    border-radius: var(--r-paper);
    background: var(--pill);
    color: var(--ink);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
  }
  .head-hint { flex: none; color: var(--quiet); font-variant-numeric: tabular-nums; }

  .options-scroll {
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
    max-block-size: min(260px, calc(100vh - var(--win-titlebar-h, 0px) - 80px));
    padding: 4px;
    overflow-y: auto;
    overscroll-behavior: contain;
  }
  .option {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 6px 8px;
    border-radius: var(--r-control);
    cursor: pointer;
  }
  .option:is(:focus, :focus-visible) { outline: none; }
  .option[aria-selected='true'] {
    background: var(--selection);
  }
  .option-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-inline-size: 0;
  }
  .citekey {
    flex: none;
    padding: 1px 6px;
    border-radius: var(--r-option);
    background: var(--pill);
    color: var(--accent);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    font-weight: 500;
  }
  .meta {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-align: end;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--ink);
    font-size: var(--fs-13);
    text-align: start;
  }
  .empty-state {
    padding: 16px 12px;
    text-align: center;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  @media print { .citation-suggester { display: none; } }
</style>
