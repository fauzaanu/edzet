<script lang="ts">
  import { Button, Input } from '../ui'
  import { Search, Upload, Image as Picture } from '@lucide/svelte'
  import type { MediaItem } from '../api/workspace'
  import { encodeMediaPath, localMarkdownMedia } from '../media'

  let {
    items,
    selected = '',
    onselect,
    onupload,
    compact = false,
  }: {
    items: MediaItem[]
    selected?: string
    onselect: (item: MediaItem) => void
    onupload?: () => void
    compact?: boolean
  } = $props()

  let query = $state('')
  const filtered = $derived.by(() => {
    const q = query.trim().toLowerCase()
    if (!q) return items
    return items.filter((m) => m.name.toLowerCase().includes(q) || m.path.toLowerCase().includes(q))
  })
  const thumb = (path: string) => localMarkdownMedia(encodeMediaPath(path))?.url || ''
</script>

<div class="picker" class:compact dir="ltr">
  <div class="picker-head">
    <div class="search-box">
      <Search size={13} />
      <Input
        type="search"
        placeholder="Search images…"
        aria-label="Search images"
        bind:value={query}
      />
    </div>
    {#if onupload}
      <Button class="upload-btn" onclick={onupload} title="Upload image">
        <Upload size={13} /><span>Upload</span>
      </Button>
    {/if}
  </div>

  {#if filtered.length}
    <div class="grid-scroll">
      <div class="thumb-grid">
        {#each filtered as item (item.path)}
          <Button
            variant="plain" class={['thumb-tile', { selected: selected === item.path }]}
            title={item.name}
            aria-label={item.name}
            onclick={() => onselect(item)}
          >
            <span class="thumb-inner">
              <span class="thumb-frame">
                <img src={thumb(item.path)} alt={item.name} loading="lazy" decoding="async" />
              </span>
              <span class="thumb-name"><bdi dir="auto">{item.name}</bdi></span>
            </span>
          </Button>
        {/each}
      </div>
    </div>
  {:else}
    <div class="empty">
      <Picture size={18} />
      <span>{items.length ? 'No matching images.' : 'No images in assets yet.'}</span>
    </div>
  {/if}
</div>

<style>
  .picker {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 4px;
    min-inline-size: 0;
  }
  .picker.compact {
    padding: 0;
  }
  .picker-head {
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
  }
  .search-box {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: 1;
    min-inline-size: 0;
    padding: 0 8px;
    border: 1px solid var(--line);
    border-radius: var(--r-small);
    background: var(--paper);
    color: var(--muted);
  }
  .search-box :global(input) {
    flex: 1;
    min-inline-size: 0;
    border: 0;
    background: transparent;
    padding: 5px 0;
    font-size: var(--fs-12);
    outline: none;
    box-shadow: none;
  }
  .picker :global(.upload-btn) {
    flex: 0 0 auto;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 5px 9px;
    min-block-size: 28px;
    font-size: var(--fs-12);
    white-space: nowrap;
  }
  .grid-scroll {
    max-height: 296px;
    overflow-y: auto;
    overflow-x: hidden;
    padding-inline-end: 2px;
  }
  .picker.compact .grid-scroll {
    max-height: 196px;
  }
  .thumb-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    align-content: start;
    grid-auto-rows: max-content;
    gap: 6px;
  }
  .picker.compact .thumb-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .picker :global(.thumb-tile) {
    display: block;
    width: 100%;
    padding: 4px;
    border-radius: var(--r-control);
    border: 1px solid transparent;
    background: transparent;
    min-inline-size: 0;
    min-block-size: 0;
    text-align: start;
  }
  .thumb-inner {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: 4px;
    min-inline-size: 0;
  }
  .picker :global(.thumb-tile:hover) {
    background: var(--hover);
    border-color: var(--line);
  }
  .picker :global(.thumb-tile.selected) {
    background: var(--selection);
    border-color: var(--accent-solid);
    color: var(--accent);
  }
  .thumb-frame {
    display: block;
    width: 100%;
    height: 76px;
    border-radius: var(--r-chip);
    overflow: hidden;
    background: var(--bezel);
    border: 1px solid var(--line);
  }
  .picker.compact .thumb-frame {
    height: 64px;
  }
  .thumb-frame img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .thumb-name {
    display: block;
    font-size: var(--fs-11);
    line-height: 1.25;
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .picker :global(.thumb-tile.selected .thumb-name) {
    color: var(--accent);
  }
  .empty {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 6px;
    padding: 20px 10px;
    font-size: var(--fs-12);
    color: var(--muted);
  }
</style>
