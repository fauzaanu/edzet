<script lang="ts">
  import { Button, Input } from '../ui'
  import {
    Eye,
    EyeOff,
    Lock,
    LockOpen,
    Group,
    Ungroup,
    Trash2,
    AlignStartVertical,
    AlignCenterVertical,
    AlignEndVertical,
    AlignStartHorizontal,
    AlignCenterHorizontal,
    AlignEndHorizontal,
    AlignHorizontalDistributeCenter,
    AlignVerticalDistributeCenter,
    GripVertical,
    Copy,
  } from '@lucide/svelte'
  import type { DesignEditor } from './design.svelte'
  import type { Layer } from './types'
  import { ancestors } from './shapes'
  import { clampWidth, defaultWidth, floatBelow, keyWidth, loadWidth, minWidth, panelLimit, saveWidth } from './layersWidth'
  let { d, layers, workspaceWidth }: { d: DesignEditor; layers: Layer[]; workspaceWidth: number } = $props()
  let preferred = $state(loadWidth())
  const limit = $derived(panelLimit(workspaceWidth))
  const width = $derived(clampWidth(preferred, limit))
  let resize = $state<{ id: number; x: number; width: number }>()
  function startResize(e: PointerEvent) {
    if (e.button !== 0 || resize || dragging) return
    const handle = e.currentTarget as HTMLElement
    handle.setPointerCapture(e.pointerId)
    resize = { id: e.pointerId, x: e.clientX, width }
  }
  function moveResize(e: PointerEvent) {
    if (resize?.id === e.pointerId) preferred = clampWidth(resize.width + e.clientX - resize.x, limit)
  }
  function finishResize(e: PointerEvent) {
    if (resize?.id !== e.pointerId) return
    resize = undefined
    saveWidth(preferred)
  }
  function setWidth(value: number) {
    preferred = value
    saveWidth(value)
  }
  function resizeKey(e: KeyboardEvent) {
    const next = keyWidth(e.key, width, limit)
    if (next === undefined) return
    e.preventDefault()
    e.stopPropagation()
    setWidth(next)
  }
  let renaming = $state(''),
    dragging = $state('')
  const align = [
    ['left', AlignStartVertical],
    ['center', AlignCenterVertical],
    ['right', AlignEndVertical],
    ['top', AlignStartHorizontal],
    ['middle', AlignCenterHorizontal],
    ['bottom', AlignEndHorizontal],
  ] as const
  const ordered = $derived.by(() => {
    const rows: Layer[] = []
    function walk(id = '') {
      for (const l of [...layers].reverse())
        if ((l.parentId || '') === id) {
          rows.push(l)
          if (l.kind === 'group') walk(l.id)
        }
    }
    walk()
    return rows
  })
  function selectName(input: HTMLInputElement) {
    input.focus()
    input.select()
  }
  function drop(e: DragEvent, l: Layer) {
    e.preventDefault()
    if (!dragging || dragging === l.id || d.locked) return
    const original = layers.find((v) => v.id === dragging)
    if (!original || original.locked || ancestors(l, layers).some((v) => v.id === dragging)) return
    const id = dragging
    dragging = ''
    // Keep the group's painted children together when moving it in the stack.
    const moving = layers.filter((v) => v.id === id || ancestors(v, layers).some((p) => p.id === id))
    const ids = layers.filter((v) => !moving.includes(v)).map((v) => v.id)
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
    const pos = (e.clientY - r.top) / r.height
    const parentId = l.kind === 'group' && pos > 0.22 && pos < 0.78 ? l.id : l.parentId || ''
    if (parentId && layers.find((v) => v.id === parentId)?.locked) return
    const target = layers.filter((v) => v.id === l.id || ancestors(v, layers).some((p) => p.id === l.id))
    const indexes = target.map((v) => ids.indexOf(v.id)).filter((i) => i >= 0)
    const at = pos < 0.5 || parentId === l.id ? Math.max(...indexes) + 1 : Math.min(...indexes)
    ids.splice(at, 0, ...moving.map((v) => v.id))
    void d.run([
      { op: 'update_layer', id, patch: { parentId } },
      { op: 'reorder_layers', ids },
    ])
  }
</script>

<aside aria-label="Design layers" class:floating={workspaceWidth < floatBelow} style:width={width + 'px'}>
  <div class="scroll">
    <header><strong>Layers</strong><span>{layers.length}</span></header>
    <div class="bar">
      {#each align as [name, Icon]}<Button
          variant="ghost"
          title={'Align ' + name}
          aria-label={'Align ' + name}
          disabled={d.locked || d.movable().length < 2}
          onclick={() => void d.run([{ op: 'align_layers', ids: d.movable().map((l) => l.id), align: name }])}
        >
          <Icon size={14} />
        </Button>{/each}
    </div>
    <div class="bar lower">
      <Button
        variant="ghost"
        title="Distribute horizontally"
        aria-label="Distribute horizontally"
        disabled={d.locked || d.movable().length < 3}
        onclick={() => void d.run([{ op: 'distribute_layers', axis: 'x', ids: d.movable().map((l) => l.id) }])}
      >
        <AlignHorizontalDistributeCenter size={14} />
      </Button>
      <Button
        variant="ghost"
        title="Distribute vertically"
        aria-label="Distribute vertically"
        disabled={d.locked || d.movable().length < 3}
        onclick={() => void d.run([{ op: 'distribute_layers', axis: 'y', ids: d.movable().map((l) => l.id) }])}
      >
        <AlignVerticalDistributeCenter size={14} />
      </Button>
      <Button
        variant="ghost"
        title="Group or ungroup"
        aria-label="Group or ungroup"
        disabled={d.locked || (d.movable().length < 2 && d.current?.kind !== 'group')}
        onclick={() => void d.group()}
      >
        {#if d.current?.kind === 'group'}<Ungroup size={14} />{:else}<Group size={14} />{/if}
      </Button>
      <Button
        variant="ghost"
        title="Duplicate"
        aria-label="Duplicate"
        disabled={d.locked || !d.current}
        onclick={() => {
          d.copy()
          void d.paste()
        }}
      >
        <Copy size={14} />
      </Button>
      <Button
        variant="ghost"
        title="Delete"
        aria-label="Delete"
        disabled={d.locked || !d.movable().length}
        onclick={() => void d.delete()}
      >
        <Trash2 size={14} />
      </Button>
    </div>
    {#each ordered as l (l.id)}
      <div
        class="row"
        class:selected={d.selected.includes(l.id)}
        style:padding-inline-start={Math.min(3, ancestors(l, layers).length) * 10 + 3 + 'px'}
        role="group"
        draggable={!d.locked && !l.locked}
        ondragstart={(e) => {
          dragging = l.id
          e.dataTransfer?.setData('text/plain', l.id)
        }}
        ondragend={() => (dragging = '')}
        ondragover={(e) => e.preventDefault()}
        ondrop={(e) => drop(e, l)}
      >
        <GripVertical size={12} />
        {#if renaming === l.id}
          <Input
            aria-label="Layer name"
            dir="auto"
            value={l.name || l.kind}
            {@attach selectName}
            onblur={(e) => {
              const next = e.currentTarget.value.trim()
              if (renaming && next && next !== (l.name || l.kind)) void d.patch({
                name: next,
                ...(l.kind === 'icon' && { iconName: l.iconName || l.name }),
              }, l.id)
              renaming = ''
            }}
            onkeydown={(e) => {
              if (e.isComposing) return
              if (e.key === 'Escape') renaming = ''
              if (e.key === 'Enter') e.currentTarget.blur()
            }}
          />
        {:else}
          <Button
            variant="ghost" class="name"
            title={(l.name || l.kind) + ' · Double-click to rename'}
            onclick={(e) => d.select(l.id, e.shiftKey || e.metaKey || e.ctrlKey)}
            ondblclick={() => {
              if (!d.locked && !l.locked) renaming = l.id
            }}
          >
            {#if l.kind === 'group'}<Group size={13} />{/if}<bdi dir="auto">{l.name || l.content || l.kind}</bdi>
          </Button>
        {/if}
        <Button
          variant="ghost"
          aria-label={l.visible ? 'Hide layer' : 'Show layer'}
          disabled={d.locked}
          onclick={() => void d.patch({ visible: !l.visible }, l.id)}
        >
          {#if l.visible}<Eye size={13} />{:else}<EyeOff size={13} />{/if}
        </Button>
        <Button
          variant="ghost"
          aria-label={l.locked ? 'Unlock layer' : 'Lock layer'}
          disabled={d.locked}
          onclick={() => void d.patch({ locked: !l.locked }, l.id)}
        >
          {#if l.locked}<Lock size={13} />{:else}<LockOpen size={13} />{/if}
        </Button>
      </div>
    {:else}<p>Add text, images or shapes to start.</p>{/each}
  </div>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (Keyboard-operable separator.) -->
  <div class="resize" class:active={!!resize} role="separator" tabindex="0"
    aria-label="Resize layers panel" aria-orientation="vertical"
    aria-valuemin={minWidth} aria-valuemax={limit} aria-valuenow={width}
    title="Drag to resize · Double-click to reset"
    onkeydown={resizeKey} ondblclick={() => setWidth(defaultWidth)}
    onpointerdown={startResize} onpointermove={moveResize} onpointerup={finishResize}
    onpointercancel={finishResize} onlostpointercapture={finishResize}></div>
</aside>

<style>
  aside {
    position: relative;
    flex: none;
    box-sizing: border-box;
    min-height: 0;
    background: var(--surface);
    border-inline-end: 1px solid var(--line);
    font-size: var(--fs-12);
  }
  header,
  .row,
  .bar {
    display: flex;
    align-items: center;
    gap: 1px;
  }
  header,
  .bar {
    justify-content: space-between;
    padding: 4px;
  }
  header {
    padding: 6px 7px;
  }
  span,
  p,
  .row:not(.selected) {
    color: var(--muted);
  }
  p {
    padding: 6px;
    line-height: 1.5;
  }
  .row {
    margin-block: var(--ui-row-gap);
    border-radius: var(--r-chip);
    padding: 2px;
  }
  .row.selected {
    background: var(--selection);
    color: var(--accent);
  }
  .bar {
    padding-block: 0;
  }
  .lower {
    border-bottom: 1px solid var(--line);
    padding-bottom: 5px;
    margin-bottom: 6px;
    justify-content: flex-start;
  }
  .row :global(button),
  .bar :global(button) {
    padding: 4px;
    min-inline-size: 22px;
    min-block-size: 24px;
    font-size: var(--fs-12);
  }
  .row :global(.name),
  .row :global(input) {
    flex: 1;
    min-inline-size: 0 !important;
    text-align: start;
    justify-content: flex-start;
    gap: 4px;
  }
  bdi {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .scroll {
    block-size: 100%;
    overflow: auto;
    padding: 8px 6px;
    box-sizing: border-box;
  }
  .resize {
    position: absolute;
    z-index: var(--z-dock);
    inset-block: 0;
    inset-inline-end: -4px;
    width: 8px;
    touch-action: none;
    cursor: col-resize;
    outline: none;
  }
  .resize::after {
    content: '';
    position: absolute;
    inset: 0 3px;
    transition: background 120ms;
  }
  .resize:is(:hover, :focus-visible, .active)::after {
    background: var(--accent);
  }
  aside.floating {
    position: absolute;
    z-index: var(--z-rail);
    inset: 0 auto 0 0;
    box-shadow: var(--raise-popover);
  }
</style>
