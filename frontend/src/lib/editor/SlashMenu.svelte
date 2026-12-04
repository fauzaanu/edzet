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
  import { t } from '../i18n.svelte'
  import { tick, type Snippet } from 'svelte'
  import { popoverPosition, showInTopLayer, type CaretAnchor } from './slash'

  let { id, items, active, anchor, viewportWidth, viewportHeight, hint, commandBar, onpick }: {
    id: string
    items: SlashItem[]
    active: number
    anchor: CaretAnchor
    viewportWidth: number
    viewportHeight: number
    hint: string
    commandBar?: Snippet
    onpick: (index: number) => void
  } = $props()

  let size = $state<readonly ResizeObserverSize[]>()
  let list = $state<HTMLDivElement>()
  let position = $derived(popoverPosition(anchor, size?.[0]?.inlineSize ?? 0,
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

<div class="slash-menu" class:with-command={!!commandBar} popover="manual" use:showInTopLayer
  bind:borderBoxSize={size} style:left={position.left + 'px'} style:top={position.top + 'px'}>
  {@render commandBar?.()}
  {#if items.length}
    <div class="options" {id} role="listbox" aria-label={t('slashCommands')} bind:this={list}>
      {#each items as item, index (item.token)}
        <button type="button" id={id + '-' + index} role="option" aria-selected={index === active}
          aria-disabled={item.disabled || undefined} tabindex="-1" title={item.title || item.token}
          onmousedown={event => event.preventDefault()} onclick={() => { if (!item.disabled) onpick(index) }}>
          <span class="tile" aria-hidden="true">{#if item.icon}<item.icon size={14} strokeWidth={1.75} />{/if}</span>
          <span class="label" dir="auto">{item.label}</span>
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
    inline-size: min(20rem, calc(100vw - 16px));
    max-block-size: min(320px, calc(100vh - 16px));
    padding: 6px;
    font-size: var(--fs-control);
  }
  .slash-menu:popover-open { display: flex; flex-direction: column; }
  .slash-menu.with-command { inline-size: min(29rem, calc(100vw - 16px)); }
  .options { position: relative; display: grid; gap: 1px; min-block-size: 0; overflow: auto; overscroll-behavior: contain; }
  button {
    display: flex;
    justify-content: start;
    inline-size: 100%;
    min-block-size: 32px;
    padding: 0 8px 0 6px;
    gap: 10px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    box-shadow: none;
    font-weight: 450;
    text-align: start;
  }
  button[aria-selected='true'], button:hover:not(:disabled) { background: var(--hover); }
  button[aria-selected='true'] .tile { background: var(--elevated); color: var(--accent); box-shadow: var(--raise-1); }
  button[aria-disabled='true'] { color: var(--quiet); cursor: default; }
  .tile {
    display: grid;
    place-items: center;
    flex: none;
    inline-size: 20px;
    block-size: 20px;
    border-radius: 6px;
    background: var(--surface);
    color: var(--muted);
  }
  .tile:empty { background: transparent; }
  .label { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; }
  code { margin-inline-start: auto; color: var(--quiet); font-size: var(--fs-11); }
  small { flex: none; color: var(--quiet); font-size: var(--fs-12); }
  p { margin: 4px 0 0; padding: 6px 8px 2px; border-block-start: 1px solid var(--line); color: var(--quiet); font-size: var(--fs-12); }
</style>
