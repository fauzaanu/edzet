<script lang="ts">
  import { Button, FileInput, Input } from '../ui'
  import {
    Layers,
    Sparkles,
    MousePointer2,
    Type,
    Image as Picture,
    Square,
    Circle,
    Minus,
    Shapes,
    Scan,
    Undo2,
    Redo2,
    Download,
    Scaling,
    History,
    SlidersHorizontal,
  } from '@lucide/svelte'
  import Popover from '../components/Popover.svelte'
  import { workspace, type MediaItem } from '../api/workspace'
  import { errorMessage } from '../api/errors'
  import DesignImagePicker from './DesignImagePicker.svelte'
  import type { DesignEditor } from './design.svelte'
  import type { Artboard } from './types'
  import { sizes, names } from './presets'
  import icons from './icons'
  let {
    d,
    a,
    onhistory,
    oninspect,
  }: { d: DesignEditor; a: Artboard; onhistory: () => void; oninspect: () => void } = $props()
  let media = $state.raw<MediaItem[]>([]),
    file = $state<HTMLInputElement>(),
    w = $state(0),
    h = $state(0)
  const shapes = [
    ['rect', 'Rectangle', Square],
    ['ellipse', 'Ellipse', Circle],
    ['line', 'Line', Minus],
  ] as const
  async function list() {
    try {
      media = ((await workspace.ListMedia()) ?? []).filter((m) => m.kind === 'image')
    } catch (e) {
      d.error = errorMessage(e)
    }
  }
</script>

<div class="tools" role="toolbar" aria-label="Design tools">
  <Button
    variant="ghost"
    title="Layers"
    aria-label="Layers"
    aria-pressed={d.layers}
    onclick={() => (d.layers = !d.layers)}
  >
    <Layers size={16} />
  </Button>
  <Button variant="ghost" title="Select" aria-label="Select" onclick={() => d.select('')}>
    <MousePointer2 size={16} />
  </Button>
  <Button variant="ghost" title="Text" aria-label="Text" disabled={d.locked} onclick={() => void d.add('text')}>
    <Type size={16} />
  </Button>
  <Popover label="Image" width="22rem" onopen={() => void list()} disabled={d.locked} triggerClass="ghost design-icon">
    {#snippet trigger()}<Picture size={16} />{/snippet}
    {#snippet children(close)}
      <DesignImagePicker
        items={media}
        onupload={() => {
          close()
          file?.click()
        }}
        onselect={(m) => {
          close()
          void d.add('image', { src: m.path, name: m.name })
        }}
      />
    {/snippet}
  </Popover>
  <FileInput
    hidden
    accept="image/*"
    bind:ref={file}
    onchange={({ currentTarget: file }) => {
      if (file.files?.[0]) void d.upload(file.files[0])
      file.value = ''
    }}
  />
  {#each shapes as [kind, desc, Icon]}<Button
      variant="ghost"
      title={desc}
      aria-label={desc}
      disabled={d.locked}
      onclick={() => void d.add(kind)}
    >
      <Icon size={16} />
    </Button>{/each}
  <Popover label="Icon" disabled={d.locked} triggerClass="ghost design-icon">
    {#snippet trigger()}<Shapes size={16} />{/snippet}
    {#snippet children(close)}
      <div class="icon-choices">
        {#each Object.entries(icons) as [name, path]}
          <Button
            variant="ghost"
            title={name}
            aria-label={name}
            onclick={() => {
              close()
              void d.add('icon', { iconName: name, name })
            }}
          >
            <svg
              viewBox="0 0 24 24"
              width="18"
              height="18"
              fill="none"
              stroke="currentColor"
              stroke-width="1.75"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d={path} />
            </svg>
          </Button>
        {/each}
      </div>
    {/snippet}
  </Popover>
  <Popover
    label="Artboard size"
    triggerClass="ghost design-icon"
    disabled={d.locked}
    width="18rem"
    onopen={() => {
      w = a.width
      h = a.height
    }}
  >
    {#snippet trigger()}<Scaling size={16} /><span>{a.width} × {a.height}</span>{/snippet}
    {#snippet children(close)}
      {#each Object.entries(sizes) as [id, size]}
        <Button
          variant="ghost" class="popover-row"
          aria-pressed={a.presetId === id}
          onclick={() => {
            close()
            void d.resize(id)
          }}
        >
          {names[id as keyof typeof names]}<small>{size.width} × {size.height}</small>
        </Button>
      {/each}
      <div class="custom">
        <Input type="number" aria-label="Width" min="1" max="8192" bind:value={w} />×<Input
          type="number"
          aria-label="Height"
          min="1"
          max="8192"
          bind:value={h}
        /><Button
          disabled={!w || !h}
          onclick={() => {
            close()
            void d.resize('custom', w, h)
          }}
        >
          Resize
        </Button>
      </div>
    {/snippet}
  </Popover>
  <Button
    variant="ghost"
    title="Safe zones"
    aria-label="Safe zones"
    aria-pressed={d.safe}
    onclick={() => {
      d.safe = !d.safe
      if (d.safe && (!a.safeZonePreset || a.safeZonePreset === 'none')) oninspect()
    }}
  >
    <Scan size={16} />
  </Button>
  <Button
    variant="ghost"
    title="Undo"
    aria-label="Undo"
    disabled={!d.history.length || d.busy || d.locked}
    onclick={() => void d.undo()}
  >
    <Undo2 size={15} />
  </Button>
  <Button
    variant="ghost"
    title="Redo"
    aria-label="Redo"
    disabled={!d.future.length || d.busy || d.locked}
    onclick={() => void d.undo(true)}
  >
    <Redo2 size={15} />
  </Button>
  <Button variant="ghost" title="History" aria-label="History" onclick={onhistory}><History size={15} /></Button>
  <Button variant="ghost" title="Inspector" aria-label="Inspector" onclick={oninspect}>
    <SlidersHorizontal size={16} />
  </Button>
  {#if d.selected.length === 1 && d.current?.kind === 'image'}
    <Button
      class="split"
      title="Split this image into editable layers with Google: Nano Banana 3"
      aria-label="Split Layers"
      disabled={d.locked || d.busy || !d.movable().length}
      onclick={() => {
        d.splitLayer = d.selected[0]
        oninspect()
      }}
    >
      <Sparkles size={14} /><span>Split Layers</span>
    </Button>
  {/if}
  <Button class="export" title="Export" aria-label="Export" disabled={d.busy} onclick={() => (d.exporting = true)}>
    <Download size={14} /><span>Export</span>
  </Button>
</div>

<style>
  .tools {
    flex: none;
    min-inline-size: 0;
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    gap: 2px;
    padding: 7px 10px;
    overflow-x: auto;
    scrollbar-width: none;
    border-block-end: 1px solid var(--line);
    background: var(--surface);
    container-type: inline-size;
  }
  .tools::-webkit-scrollbar {
    display: none;
  }
  .tools > :global(button),
  .tools :global(.design-icon) {
    flex: none;
    min-block-size: 29px;
    padding: 5px 7px;
    gap: 5px;
    font-size: var(--fs-12);
  }
  .tools :global(button[aria-pressed='true']) {
    background: var(--selection);
    color: var(--accent);
  }
  .tools :global(.export) {
    margin-inline-start: auto;
  }
  .tools :global(.split) {
    background: var(--selection);
    color: var(--accent);
    font-weight: 600;
  }
  .icon-choices {
    display: grid;
    grid-template-columns: repeat(6, minmax(0, 1fr));
    align-content: start;
    grid-auto-rows: max-content;
    gap: 3px;
  }
  .icon-choices :global(button) {
    padding: 6px;
  }
  .custom {
    display: flex;
    align-items: center;
    gap: 5px;
    margin: 8px 3px;
  }
  .custom :global(input) {
    width: 0;
    flex: 1;
    min-inline-size: 0;
  }
  small {
    margin-inline-start: auto;
    color: var(--muted);
  }
  @container (max-width:620px) {
    .tools > :global(.ghost),
    .tools :global(.design-icon) {
      padding-inline: 4px;
    }
    .tools :global(.design-icon span) {
      display: none;
    }
  }
  @container (max-width:540px) {
    .tools {
      padding-inline: 6px;
      gap: 1px;
    }
    .tools > :global(button),
    .tools :global(.design-icon) {
      padding-inline: 4px;
    }
    .tools :global(.split span),
    .tools :global(.export span) {
      display: none;
    }
  }
</style>
