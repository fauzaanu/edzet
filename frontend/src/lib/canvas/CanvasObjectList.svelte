<script lang="ts">
  import { Button, Input } from '../ui'
  import {
    ArrowUpRight,
    AudioLines,
    FileText,
    Film,
    Frame,
    Globe,
    Image as ImageIcon,
    Layers,
    Lock,
    LockOpen,
    PenTool,
    Pencil,
    Presentation,
    Search,
    Shapes,
    StickyNote,
    Table2,
    Type,
    X,
  } from '@lucide/svelte'
  import { stripMarkdownForLod } from './richText'
  import { isThaanaText } from './geometry'
  import type { CanvasObject } from './types'

  interface Props {
    objects: readonly CanvasObject[]
    selectedIds: ReadonlySet<string>
    focusedId: string | null
    readOnly?: boolean
    onselect: (objectId: string, panTo: boolean) => void
    ontogglelock?: (objectId: string) => void
    onclose: () => void
  }

  let {
    objects,
    selectedIds,
    focusedId,
    readOnly = false,
    onselect,
    ontogglelock,
    onclose,
  }: Props = $props()

  let panelEl = $state<HTMLElement | null>(null)
  let query = $state('')

  function objectLabel(obj: CanvasObject): string {
    switch (obj.type) {
      case 'text':
      case 'note': {
        const { title, body } = stripMarkdownForLod(obj.text)
        return title || body || (obj.type === 'note' ? 'Sticky note' : 'Text')
      }
      case 'shape':
        return obj.label?.trim() || `${obj.shape.charAt(0).toUpperCase()}${obj.shape.slice(1)}`
      case 'frame':
        return obj.title.trim() || 'Untitled frame'
      case 'connector':
        return obj.label?.trim() || 'Connector'
      case 'card':
        return obj.title.trim() || obj.asset || obj.url || 'Linked card'
      case 'stroke':
        return `Ink stroke (${obj.points.length} pts)`
      case 'unknown':
        return `Unknown (${obj.unknownType})`
    }
  }

  function objectTypeLabel(obj: CanvasObject): string {
    if (obj.type === 'card') {
      if (obj.cardKind === 'design') return 'Design'
      if (obj.cardKind === 'presentation') return 'Slides'
      if (obj.cardKind === 'spreadsheet') {
        return obj.target?.mode === 'chart' || obj.target?.chartId ? 'Chart' : 'Sheet'
      }
      if (obj.cardKind === 'media') return 'Media'
      if (obj.cardKind === 'browser') return 'Web'
      if (obj.cardKind === 'url') return 'Link'
      return 'Doc'
    }
    if (obj.type === 'stroke') return 'Ink'
    if (obj.type === 'note') return 'Note'
    if (obj.type === 'connector') return 'Line'
    return obj.type.charAt(0).toUpperCase() + obj.type.slice(1)
  }

  function objectSearchHaystack(obj: CanvasObject): string {
    const parts: string[] = [objectLabel(obj), objectTypeLabel(obj), obj.type]
    switch (obj.type) {
      case 'note':
      case 'text':
        if (obj.text) parts.push(obj.text)
        break
      case 'shape':
      case 'connector':
        if (obj.label) parts.push(obj.label)
        break
      case 'frame':
        if (obj.title) parts.push(obj.title)
        break
      case 'card':
        if (obj.title) parts.push(obj.title)
        if (obj.description) parts.push(obj.description)
        if (obj.url) parts.push(obj.url)
        if (obj.asset) parts.push(obj.asset)
        if (obj.target?.excerpt) parts.push(obj.target.excerpt)
        if (obj.target?.sheetName) parts.push(obj.target.sheetName)
        if (obj.target?.slideTitle) parts.push(obj.target.slideTitle)
        break
    }
    return parts.join(' ').normalize('NFKC').toLocaleLowerCase()
  }

  const orderedObjects = $derived.by(() => {
    const q = query.trim().normalize('NFKC').toLocaleLowerCase()
    const list: CanvasObject[] = []
    // Front-to-back order (topmost layer first)
    for (let i = objects.length - 1; i >= 0; i--) {
      const obj = objects[i]
      if (!q) {
        list.push(obj)
        continue
      }
      if (objectSearchHaystack(obj).includes(q)) {
        list.push(obj)
      }
    }
    return list
  })

  function handleWindowKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented || event.isComposing || event.keyCode === 229) return
    if (event.key === 'Escape' && panelEl && event.target instanceof Node && panelEl.contains(event.target)) {
      event.preventDefault()
      event.stopPropagation()
      onclose()
    }
  }
</script>

<svelte:window onkeydown={handleWindowKeydown} />

<aside
  bind:this={panelEl}
  class="object-list-panel"
  dir="ltr"
  aria-label="Canvas object list"
>
  <header class="panel-header">
    <div class="panel-title">
      <Layers size={15} strokeWidth={1.75} />
      <span>Objects</span>
      <span class="count-pill">{objects.length}</span>
    </div>
    <Button
      variant="plain" class="panel-icon-btn"
      aria-label="Close object list"
      title="Close (O)"
      onclick={onclose}
    >
      <X size={15} strokeWidth={1.75} />
    </Button>
  </header>

  <div class="search-wrap">
    <Search size={14} strokeWidth={1.75} class="search-icon" />
    <Input
      type="search"
      class="search-input"
      placeholder="Filter objects…"
      aria-label="Filter canvas objects"
      bind:value={query}
    />
  </div>

  <div class="list-scroll">
    {#if orderedObjects.length === 0}
      <div class="empty-state">
        {objects.length === 0 ? 'No objects on this board yet.' : 'No matching objects.'}
      </div>
    {:else}
      <ul class="obj-list" role="listbox" aria-label="Board objects">
        {#each orderedObjects as obj (obj.id)}
          {@const label = objectLabel(obj)}
          {@const selected = selectedIds.has(obj.id)}
          {@const focused = focusedId === obj.id}
          <li class="obj-item" role="option" aria-selected={selected}>
            <Button
              variant="plain" class={['obj-row-btn', { selected, focused: focused && !selected }]}
              onclick={() => onselect(obj.id, true)}
              title={`${objectTypeLabel(obj)}: ${label}`}
            >
              <span class="obj-icon" aria-hidden="true">
                {#if obj.type === 'stroke'}
                  <Pencil size={14} strokeWidth={1.75} />
                {:else if obj.type === 'text'}
                  <Type size={14} strokeWidth={1.75} />
                {:else if obj.type === 'note'}
                  <StickyNote size={14} strokeWidth={1.75} />
                {:else if obj.type === 'shape'}
                  <Shapes size={14} strokeWidth={1.75} />
                {:else if obj.type === 'frame'}
                  <Frame size={14} strokeWidth={1.75} />
                {:else if obj.type === 'connector'}
                  <ArrowUpRight size={14} strokeWidth={1.75} />
                {:else if obj.type === 'card'}
                  {#if obj.cardKind === 'design'}
                    <PenTool size={14} strokeWidth={1.75} />
                  {:else if obj.cardKind === 'presentation'}
                    <Presentation size={14} strokeWidth={1.75} />
                  {:else if obj.cardKind === 'spreadsheet'}
                    <Table2 size={14} strokeWidth={1.75} />
                  {:else if obj.cardKind === 'media'}
                    {#if obj.target?.mediaKind === 'audio'}
                      <AudioLines size={14} strokeWidth={1.75} />
                    {:else if obj.target?.mediaKind === 'video'}
                      <Film size={14} strokeWidth={1.75} />
                    {:else}
                      <ImageIcon size={14} strokeWidth={1.75} />
                    {/if}
                  {:else if obj.cardKind === 'url' || obj.cardKind === 'browser'}
                    <Globe size={14} strokeWidth={1.75} />
                  {:else}
                    <FileText size={14} strokeWidth={1.75} />
                  {/if}
                {:else}
                  <Layers size={14} strokeWidth={1.75} />
                {/if}
              </span>
              <span
                class="obj-label"
                dir="auto"
                lang={isThaanaText(label) ? 'dv' : undefined}
              >
                {label}
              </span>
              <span class="obj-kind">{objectTypeLabel(obj)}</span>
            </Button>
            {#if ontogglelock && !readOnly}
              <Button
                variant="plain" class={['lock-btn', { locked: Boolean(obj.locked) }]}
                aria-label={obj.locked ? `Unlock ${label}` : `Lock ${label}`}
                title={obj.locked ? 'Unlock' : 'Lock'}
                onclick={(e) => {
                  e.stopPropagation()
                  ontogglelock(obj.id)
                }}
              >
                {#if obj.locked}
                  <Lock size={13} strokeWidth={1.75} />
                {:else}
                  <LockOpen size={13} strokeWidth={1.75} />
                {/if}
              </Button>
            {:else if obj.locked}
              <span class="lock-indicator" title="Locked" aria-label="Locked">
                <Lock size={13} strokeWidth={1.75} />
              </span>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </div>
</aside>

<style>
  .object-list-panel {
    position: absolute;
    inset-block-start: var(--canvas-panel-top, 14px);
    inset-block-end: 14px;
    inset-inline-start: 14px;
    inline-size: 268px;
    max-inline-size: calc(100% - 28px);
    display: flex;
    flex-direction: column;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    z-index: var(--z-canvas-list);
    overflow: hidden;
  }

  .panel-header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding-block: 10px 8px;
    padding-inline: 14px 10px;
    border-block-end: 1px solid var(--line);
  }

  .panel-title {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
  }

  .count-pill {
    padding: 1px 6px;
    border-radius: var(--r-chip);
    background: var(--surface);
    font-size: var(--fs-11);
    font-weight: 500;
    color: var(--muted);
  }

  .object-list-panel :global(.panel-icon-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 26px;
    block-size: 26px;
    min-block-size: 26px;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
    white-space: nowrap;
  }

  .object-list-panel :global(.panel-icon-btn:hover:enabled) {
    background: var(--hover);
    color: var(--ink);
  }

  .search-wrap {
    flex: none;
    position: relative;
    display: flex;
    align-items: center;
    padding: 8px 10px;
    border-block-end: 1px solid var(--line);
  }

  .search-wrap :global(.search-icon) {
    position: absolute;
    inset-inline-start: 18px;
    color: var(--quiet);
    pointer-events: none;
  }

  .object-list-panel :global(.search-input) {
    inline-size: 100%;
    padding-block: 5px;
    padding-inline: 28px 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-12);
    min-block-size: 28px;
  }

  .list-scroll {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow-y: auto;
    padding: 6px;
  }

  .empty-state {
    padding: 24px 12px;
    text-align: center;
    font-size: var(--fs-12);
    color: var(--quiet);
  }

  .obj-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
  }

  .obj-item {
    flex: none;
    display: flex;
    align-items: center;
    gap: 4px;
  }

  .object-list-panel :global(.obj-row-btn) {
    flex: 1 1 auto;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 8px;
    min-block-size: 32px;
    padding: 5px 8px;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-12);
    text-align: start;
    white-space: nowrap;
  }

  .object-list-panel :global(.obj-row-btn:hover:enabled) {
    background: var(--hover);
  }

  .object-list-panel :global(.obj-row-btn.selected) {
    background: var(--selection);
    color: var(--accent);
  }

  .object-list-panel :global(.obj-row-btn.focused) {
    background: var(--accent-tint);
  }

  .obj-icon {
    flex: none;
    display: inline-flex;
    align-items: center;
    color: var(--muted);
  }

  .object-list-panel :global(.obj-row-btn.selected .obj-icon) {
    color: var(--accent);
  }

  .obj-label {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .obj-kind {
    flex: none;
    font-size: var(--fs-11);
    color: var(--quiet);
  }

  .object-list-panel :global(.lock-btn),
  .lock-indicator {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 26px;
    block-size: 26px;
    min-block-size: 26px;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--quiet);
    white-space: nowrap;
  }

  .object-list-panel :global(.lock-btn:hover:enabled) {
    background: var(--hover);
    color: var(--ink);
  }

  .object-list-panel :global(.lock-btn.locked),
  .lock-indicator {
    background: var(--surface);
    color: var(--ink);
  }
</style>
