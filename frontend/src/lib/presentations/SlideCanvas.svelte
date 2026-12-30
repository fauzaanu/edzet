<script lang="ts">
  import { Input, Textarea } from '../ui'
  import { tick } from 'svelte'
  import { dimensions, resolved, type Deck, type Slide } from './deck'
  import type { DeckEditor } from './editor.svelte'
  import { elementBoxGeometry, ensureSlideCSS, renderElementParts, renderSlideFrame } from './render'

  let { editor, width, disabled = false, ontextarea, mediaVersion = 0 }: {
    editor: DeckEditor
    /** Changes when vault media changes so images reload. */
    mediaVersion?: number
    width: number
    disabled?: boolean
    /** Reports the text field of the element being typed in, for the format bar. */
    ontextarea?: (field: HTMLTextAreaElement | null) => void
  } = $props()

  ensureSlideCSS()
  type Handle = 'n' | 's' | 'e' | 'w' | 'ne' | 'nw' | 'se' | 'sw'
  const handles: Handle[] = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w']

  let editing = $state<string | null>(null)
  let field = $state<HTMLTextAreaElement>()
  let stage = $state<HTMLDivElement>()

  // While a master is edited, its own elements are drawn on an empty slide of that layout.
  const view = $derived.by((): { deck: Deck; slide: Slide } | null => {
    const deck = editor.deck
    if (editor.master) {
      const master = deck.settings.masters[editor.master]
      if (!master) return null
      return {
        deck: { ...deck, settings: { ...deck.settings, masters: { ...deck.settings.masters, [editor.master]: { ...master, elements: [] } } } },
        slide: { id: 'master', layout: editor.master, notes: '', elements: master.elements.map(el => ({ ...el,
          text: el.text || (el.placeholder ? placeholderLabel(el.placeholder) : el.text) })) },
      }
    }
    const slide = editor.slide
    return slide ? { deck, slide } : null
  })
  const size = $derived(dimensions(editor.deck.settings.size))
  const scale = $derived(Math.max(0.05, width / size[0]))
  // Resolved against the view's deck, so master editing sees the master's own geometry,
  // and v2 declarative slides resolve their slots and layout regions cleanly.
  const elements = $derived(view ? (editor.master ? resolved(view.deck, view.slide) : editor.resolve(view.slide)) : [])
  const renderOpts = $derived({ media: 'live' as const, ids: true, mediaVersion })
  const slideFrame = $derived(view ? renderSlideFrame(view.deck, view.slide, renderOpts) : null)
  const selected = $derived(elements.find(el => el.id === editor.selected && !el.master))
  const editingElement = $derived(elements.find(el => el.id === editing))

  function placeholderLabel(name: string) {
    return { title: 'Title', subtitle: 'Subtitle', body: '- Body text', left: '- Left column', right: '- Right column' }[name] ?? name
  }

  $effect(() => {
    // Leaving the slide or the element ends typing.
    if (editing && !elements.some(el => el.id === editing)) stopEditing()
  })

  $effect(() => { ontextarea?.(editing ? field ?? null : null) })

  // Locking (an AI run, a switch) ends typing; every keystroke is already saved.
  $effect(() => { if (disabled && editing) stopEditing() })

  // Leaving the stage + format bar pair ends inline editing even when focus
  // moved from the textarea into a format bar input or select first.
  $effect(() => {
    if (!editing) return
    const onFocusOut = (event: FocusEvent) => {
      const formatBar = stage?.closest('.deck-workspace')?.querySelector<HTMLElement>('.format-bar') ?? null
      const target = event.target as HTMLElement | null
      const next = event.relatedTarget as HTMLElement | null
      if (!target || (!stage?.contains(target) && !formatBar?.contains(target))) return
      if (next && (stage?.contains(next) || formatBar?.contains(next))) return
      stopEditing()
    }
    document.addEventListener('focusout', onFocusOut)
    return () => document.removeEventListener('focusout', onFocusOut)
  })

  function stopEditing() {
    editing = null
  }

  /** Ends typing in place; the text is already committed. */
  export function finish() {
    if (editing) stopEditing()
  }

  export async function edit(id: string) {
    const el = elements.find(item => item.id === id)
    if (!el || disabled || !['text', 'shape', 'table'].includes(el.type)) return
    editor.selected = id
    editing = id
    await tick()
    if (el.type !== 'table') {
      field?.focus()
      field?.setSelectionRange(field.value.length, field.value.length)
    } else stage?.querySelector<HTMLInputElement>('.cell-grid input')?.focus()
  }

  type Drag = { pointerId: number; id: string; handle: Handle | 'move'; startX: number; startY: number; box: { x: number; y: number; w: number; h: number }; moved: boolean }
  let drag: Drag | null = null
  let dragPreview = $state<{ id: string; x: number; y: number; w: number; h: number } | null>(null)

  function cancelDrag() {
    drag = null
    dragPreview = null
  }

  const displayBox = (el: { id: string; x: number; y: number; w: number; h: number }) =>
    dragPreview && dragPreview.id === el.id ? dragPreview : el

  function pointerDown(event: PointerEvent) {
    if (disabled || event.button !== 0 || drag) return
    const target = event.target as HTMLElement
    if (target.closest('textarea, input, button, audio, video, .cell-grid')) return
    const handle = target.closest<HTMLElement>('[data-handle]')?.dataset.handle as Handle | undefined
    const hit = target.closest<HTMLElement>('[data-element]')
    const id = handle ? editor.selected : hit && !hit.dataset.master ? hit.dataset.element ?? null : null
    if (!id) {
      editor.selected = null
      stopEditing()
      return
    }
    if (editing && editing !== id) stopEditing()
    editor.selected = id
    const el = elements.find(item => item.id === id)
    if (!el || editing === id) return
    drag = { pointerId: event.pointerId, id, handle: handle ?? 'move', startX: event.clientX, startY: event.clientY, box: { x: el.x, y: el.y, w: el.w, h: el.h }, moved: false }
    dragPreview = null
    ;(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId)
    stage?.focus({ preventScroll: true })
    event.preventDefault()
  }

  function pointerMove(event: PointerEvent) {
    if (!drag || drag.pointerId !== event.pointerId) return
    const dx = (event.clientX - drag.startX) / scale
    const dy = (event.clientY - drag.startY) / scale
    if (!drag.moved && Math.hypot(dx, dy) < 2 / scale) return
    drag.moved = true
    let { x, y, w, h } = drag.box
    const min = 12
    if (drag.handle === 'move') {
      x = Math.round(Math.max(-w + min, Math.min(size[0] - min, x + dx)))
      y = Math.round(Math.max(-h + min, Math.min(size[1] - min, y + dy)))
    } else {
      if (drag.handle.includes('e')) w = Math.max(min, w + dx)
      if (drag.handle.includes('s')) h = Math.max(min, h + dy)
      if (drag.handle.includes('w')) { const nw = Math.max(min, w - dx); x += w - nw; w = nw }
      if (drag.handle.includes('n')) { const nh = Math.max(min, h - dy); y += h - nh; h = nh }
      ;[x, y, w, h] = [x, y, w, h].map(Math.round)
    }
    dragPreview = { id: drag.id, x, y, w, h }
  }

  function pointerUp(event: PointerEvent) {
    if (!drag || drag.pointerId !== event.pointerId) return
    const activeDrag = drag
    const preview = dragPreview
    cancelDrag()
    if (activeDrag.moved && preview && event.type === 'pointerup') {
      editor.updateElement(activeDrag.id, { x: preview.x, y: preview.y, w: preview.w, h: preview.h }, 'geometry')
    }
  }

  function doubleClick(event: MouseEvent) {
    const hit = (event.target as HTMLElement).closest<HTMLElement>('[data-element]')
    if (hit && !hit.dataset.master && hit.dataset.element) void edit(hit.dataset.element)
  }

  function cellInput(row: number, column: number, value: string) {
    const el = editingElement
    if (!el?.table) return
    const table = el.table.map(cells => [...cells])
    while (table[row].length <= column) table[row].push('')
    table[row][column] = value
    editor.updateElement(el.id, { table }, `cell-${row}-${column}`)
  }

  function editKeys(event: KeyboardEvent) {
    if (event.isComposing || event.keyCode === 229) return
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      stopEditing()
      stage?.focus({ preventScroll: true })
    }
  }

  const px = (value: number) => value * scale + 'px'
</script>

<svelte:window onblur={cancelDrag} />

<!-- The canvas: the rendered slide with a selection layer drawn over it. -->
<div class="canvas-frame" style:inline-size={width + 'px'} style:block-size={size[1] * scale + 'px'}>
  <div class="stage" bind:this={stage} tabindex="-1" role="application" aria-label="Slide canvas" aria-roledescription="slide editor"
    onpointerdown={pointerDown} onpointermove={pointerMove} onpointerup={pointerUp} onpointercancel={pointerUp}
    onlostpointercapture={event => { if (drag?.pointerId === event.pointerId) cancelDrag() }} ondblclick={doubleClick}>
    <div class="slide-scale" style:transform={`scale(${scale})`}>
      {#if view && slideFrame}
        <div class="ez-slide" style={slideFrame.style}>
          {#if slideFrame.bgLayer}{@html slideFrame.bgLayer}{/if}
          {#each elements as el (el.id)}
            {@const box = displayBox(el)}
            {@const part = renderElementParts(view.deck, el, slideFrame.roles, slideFrame.rt, renderOpts)}
            <div class={part.className} data-element={el.id} data-master={el.master ? '1' : undefined}
              style={elementBoxGeometry(box.x, box.y, box.w, box.h, part.restStyle)}>
              {@html part.innerHTML}
            </div>
          {/each}
        </div>
      {/if}
    </div>
    {#each elements.filter(el => !el.master) as el (el.id)}
      {@const box = displayBox(el)}
      <div class="outline" class:selected={el.id === editor.selected && el.id !== editing} aria-hidden="true"
        style:inset-inline-start={px(box.x)} style:top={px(box.y)} style:width={px(box.w)} style:height={px(box.h)}></div>
    {/each}
    {#if selected && editing !== selected.id && !disabled}
      {@const box = displayBox(selected)}
      {#each handles as handle (handle)}
        <span class="handle {handle}" data-handle={handle} aria-hidden="true"
          style:inset-inline-start={px(box.x + (handle.includes('w') ? 0 : handle.includes('e') ? box.w : box.w / 2))}
          style:top={px(box.y + (handle.includes('n') ? 0 : handle.includes('s') ? box.h : box.h / 2))}></span>
      {/each}
    {/if}
    {#if editingElement && editingElement.type !== 'table'}
      {@const style = editingElement.style ?? {}}
      <!-- ui-ignore logical -- Slide x is measured from the left edge even while editing RTL text. -->
      <Textarea bind:ref={field} class={['text-edit', { heading: editingElement.placeholder === 'title' }]}
        dir="auto" spellcheck="true" aria-label="Slide text"
        style="left: {px(editingElement.x)}; top: {px(editingElement.y)}; width: {px(editingElement.w)}; height: {px(editingElement.h)};
          font-size: {px(style.fontSize ?? 24)}; font-weight: {style.bold ? '700' : '400'};
          font-style: {style.italic ? 'italic' : 'normal'}; text-align: {style.align === 'center' ? 'center' : style.align === 'end' ? 'end' : 'start'}"
        value={editingElement.text ?? ''} oninput={event => editor.updateElement(editingElement.id, { text: event.currentTarget.value }, 'text')}
        onkeydown={editKeys} onblur={event => { if (!(event.relatedTarget as HTMLElement | null)?.closest('.format-bar')) stopEditing() }} />
    {:else if editingElement?.table}
      {@const rows = editingElement.table}
      {@const columns = Math.max(1, ...rows.map(row => row.length))}
      <div class="cell-grid" role="grid" aria-label="Table cells" onkeydown={editKeys} tabindex="-1"
        style:inset-inline-start={px(editingElement.x)} style:top={px(editingElement.y)} style:width={px(editingElement.w)} style:height={px(editingElement.h)}
        style:grid-template-columns={`repeat(${columns}, minmax(0, 1fr))`}>
        {#each rows as row, r (r)}
          {#each Array.from({ length: columns }) as _, c (c)}
            <Input dir="auto" aria-label={`Row ${r + 1}, column ${c + 1}`} value={row[c] ?? ''} class={{ head: r === 0 }}
              oninput={event => cellInput(r, c, event.currentTarget.value)} />
          {/each}
        {/each}
      </div>
    {/if}
  </div>
</div>

<style>
  .canvas-frame { position: relative; flex: none; box-shadow: var(--paper-shadow); }
  .stage { position: absolute; inset: 0; overflow: clip; overflow-clip-margin: 6px; outline: none; touch-action: none; direction: ltr; }
  .slide-scale { position: absolute; inset-block-start: 0; inset-inline-start: 0; transform-origin: 0 0; }
  .outline { position: absolute; pointer-events: none; outline: 1px dashed transparent; }
  .stage:hover:not(:focus-within) .outline { outline-color: color-mix(in srgb, var(--accent-solid) 26%, transparent); }
  .outline.selected, .stage:hover .outline.selected { outline: 1px solid var(--accent-solid); }
  .outline.selected::after {
    content: ''; position: absolute; inset: -2px;
    border: 1px solid color-mix(in srgb, var(--control-white) 60%, transparent);
  }
  .handle {
    position: absolute;
    z-index: var(--z-dock);
    inline-size: 10px;
    block-size: 10px;
    translate: -50% -50%;
    border: 1px solid var(--accent-solid);
    border-radius: var(--r-circle);
    background: var(--control-white);
    box-shadow: var(--ui-thumb-shadow);
  }
  .handle.n, .handle.s { cursor: ns-resize; }
  .handle.e, .handle.w { cursor: ew-resize; }
  .handle.ne, .handle.sw { cursor: nesw-resize; }
  .handle.nw, .handle.se { cursor: nwse-resize; }
  .stage > :global(.text-edit) {
    position: absolute;
    z-index: var(--z-workspace);
    box-sizing: border-box;
    margin: 0;
    padding: .2em .35em;
    border: 0;
    border-radius: 0;
    outline: none;
    background: color-mix(in srgb, var(--paper) 94%, transparent);
    color: var(--ink);
    font-family: var(--writing-font);
    /* The same leading and tracking as the rendered slide (render.ts), so text does not jump on edit. */
    line-height: 1.48;
    letter-spacing: -0.005em;
    resize: none;
    box-shadow: none;
  }
  .stage > :global(.text-edit.heading) { line-height: 1.18; letter-spacing: -0.02em; text-wrap: balance; }
  .stage > :global(.text-edit:dir(rtl)) { line-height: 1.65; letter-spacing: 0; }
  .stage > :global(.text-edit.heading:dir(rtl)) { line-height: 1.5; letter-spacing: 0; }
  .cell-grid {
    position: absolute;
    z-index: var(--z-workspace);
    display: grid;
    gap: 2px;
    padding: 2px;
    outline: none;
    background: var(--paper);
    overflow: auto;
  }
  .cell-grid :global(input) { min-block-size: 0; block-size: 100%; padding: 2px 6px; font-family: var(--writing-font); }
  .cell-grid :global(input.head) { font-weight: 700; }
</style>
