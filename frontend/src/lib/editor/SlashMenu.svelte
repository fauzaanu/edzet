<script module lang="ts">
  import {
    CheckSquare, Code, Film, Heading1, Heading2, Heading3, Highlighter, Image, ImagePlus, List, ListOrdered,
    Minus, Music, Quote, Sparkles, Table, Terminal,
  } from '@lucide/svelte'

  export const commands = [
    { token: 'ai', label: 'inlineAI', icon: Sparkles, text: '/ai ' },
    { token: 'imagine', label: 'imagine', icon: ImagePlus, text: '/imagine ' },
    { token: 'h1', label: 'heading1', icon: Heading1, text: '# ' },
    { token: 'h2', label: 'heading2', icon: Heading2, text: '## ' },
    { token: 'h3', label: 'heading3', icon: Heading3, text: '### ' },
    { token: 'bullet', label: 'bulletList', icon: List, text: '- ' },
    { token: 'numbered', label: 'numberedList', icon: ListOrdered, text: '1. ' },
    { token: 'todo', label: 'todoList', icon: CheckSquare, text: '- [ ] ' },
    { token: 'quote', label: 'blockquote', icon: Quote, text: '> ' },
    { token: 'divider', label: 'divider', icon: Minus, text: '---\n' },
    { token: 'code', label: 'codeBlock', icon: Code, text: '```\n\n```\n', from: 4 },
    { token: 'table', label: 'tableBlock', icon: Table },
    { token: 'image', label: 'mediaImage', icon: Image, media: 'image' },
    { token: 'video', label: 'mediaVideo', icon: Film, media: 'video' },
    { token: 'audio', label: 'mediaAudio', icon: Music, media: 'audio' },
    { token: 'highlight', label: 'highlight', icon: Highlighter, text: '==highlight==', from: 2, to: 11 },
  ] as const

  export type SlashItem = {
    token: string
    label: string
    icon?: typeof Sparkles | typeof Terminal
    detail?: string
    /** A longer description shown as the tooltip. */
    title?: string
    disabled?: boolean
  }
</script>

<script lang="ts">
  import { t, uiDirection, uiLanguage } from '../i18n.svelte'
  import { tick, type Snippet } from 'svelte'
  import { popoverPosition, showInTopLayer, type CaretAnchor } from './slash'

  let { id, items, active, anchor, rtl, viewportWidth, viewportHeight, hint, commandBar, ltrCommand, onpick }: {
    id: string
    items: SlashItem[]
    active: number
    anchor: CaretAnchor
    rtl: boolean
    viewportWidth: number
    viewportHeight: number
    hint: string
    commandBar?: Snippet
    ltrCommand: boolean
    onpick: (index: number) => void
  } = $props()

  let size = $state<readonly ResizeObserverSize[]>()
  let list = $state<HTMLDivElement>()
  let position = $derived(popoverPosition(anchor, rtl, size?.[0]?.inlineSize ?? 0,
    size?.[0]?.blockSize ?? 0, viewportWidth, viewportHeight))

  $effect(() => {
    const index = active
    const item = items[index]
    void tick().then(() => {
      const option = list?.children[index]
      if (!list || !item || !(option instanceof HTMLElement)) return
      const top = option.offsetTop
      if (top < list.scrollTop) list.scrollTop = top
      else if (top + option.offsetHeight > list.scrollTop + list.clientHeight) {
        list.scrollTop = top + option.offsetHeight - list.clientHeight
      }
    })
  })
</script>

<div class="slash-menu" class:with-command={!!commandBar} dir={ltrCommand ? 'ltr' : uiDirection} lang={uiLanguage} popover="manual" use:showInTopLayer
  bind:borderBoxSize={size} style:left={position.left + 'px'} style:top={position.top + 'px'}>
  {@render commandBar?.()}
  {#if items.length}
    <div class="options" {id} role="listbox" aria-label={t('slashCommands')} bind:this={list}>
      {#each items as item, index (item.token)}
        <button type="button" id={id + '-' + index} role="option" aria-selected={index === active}
          aria-disabled={item.disabled || undefined} tabindex="-1" title={item.title || item.token}
          onmousedown={event => event.preventDefault()} onclick={() => { if (!item.disabled) onpick(index) }}>
          {#if item.icon}<item.icon size={16} strokeWidth={1.75} />{/if}
          <span dir="auto">{item.label}</span>
          {#if item.token !== item.label}<code dir="ltr">{item.token}</code>{/if}
          {#if item.detail}<small>{item.detail}</small>{/if}
        </button>
      {/each}
    </div>
  {/if}
  {#if hint}<p>{hint}</p>{/if}
</div>

<style>
  .slash-menu {
    inline-size: min(21rem, calc(100vw - 16px));
    max-block-size: min(304px, calc(100vh - 16px));
    padding: 4px;
    font-size: .875rem;
  }
  .slash-menu:popover-open { display: flex; flex-direction: column; }
  .slash-menu.with-command { inline-size: min(29rem, calc(100vw - 16px)); }
  .options { position: relative; min-block-size: 0; overflow: auto; overscroll-behavior: contain; }
  button {
    display: flex;
    justify-content: start;
    inline-size: 100%;
    min-block-size: 29px;
    padding: 4px 7px;
    gap: 7px;
    border: 1px solid transparent;
    background: transparent;
    box-shadow: none;
    text-align: start;
  }
  button[aria-selected='true'], button:hover { background: var(--hover); border-color: var(--line); }
  button[aria-disabled='true'] { color: var(--muted); opacity: .7; cursor: default; }
  span { min-inline-size: 0; overflow-wrap: anywhere; }
  code { margin-inline-start: auto; }
  small { flex: none; color: var(--quiet); }
  p { margin: 0; padding: 5px 7px; color: var(--quiet); font-size: .75rem; }
</style>
