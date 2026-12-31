<script lang="ts">
  import { dhivehiFeature } from '../dhivehi/feature.svelte'
  import { overlayBounds } from '../ui/overlayBounds'
  import { winTitleBarHeight } from '../core/winChrome'
  import { Button, ColorInput, Input, Select, Switch } from '../ui'
  import {
    Ban, Bold, IndentDecrease, IndentIncrease, Italic, Plus, RefreshCw, SlidersHorizontal, Strikethrough,
    Subscript, Superscript, TextAlignCenter, TextAlignEnd, TextAlignJustify, TextAlignStart, Trash2, X,
  } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import FontPicker from '../components/FontPicker.svelte'
  import Modal from '../components/Modal.svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import {
    canonicalLength, formatTwipsPt, parseBorder, parseColor, parseLengthText, parseTabs, validName, type TabStop,
  } from '../docmodel/values'

  interface AnchorRect { top: number; left: number; bottom: number; right: number; width: number; height: number }
  type Patch = Record<string, unknown | null>

  let {
    open, anchorRect = null, mode, currentStyle, currentProps, blockProps, styles, systemFonts, fontsLoading = false, disabled = false,
    onOpenFonts, onApply, onApplyBlock, onApplyStyle, onUpdateStyle, onCreateStyle, onClose,
  }: {
    open: boolean
    anchorRect?: AnchorRect | null
    mode: 'block' | 'selection'
    currentStyle?: string
    currentProps: Record<string, unknown>
    blockProps?: Record<string, unknown>
    styles: Array<{ name: string; type?: string; basedOn?: string }>
    systemFonts: Array<{ family: string; thaana?: boolean; latin?: boolean }>
    fontsLoading?: boolean
    disabled?: boolean
    onOpenFonts?: () => void
    onApply: (patch: Patch) => void
    onApplyBlock?: (patch: Patch) => void
    onApplyStyle: (styleName: string | null) => void
    onUpdateStyle?: (styleName: string) => void
    onCreateStyle?: (name: string) => void
    onClose: () => void
  } = $props()

  const EDGE = 8
  const GAP = 6
  const INDENT_STEP = 720 // 12.7mm, the default tab interval
  const TWIPS_PER_MM = 1440 / 25.4
  const TEXT_COLORS = ['#111111', '#555555', '#b3261e', '#b06000', '#188038', '#1765cc', '#6b3fa0', '#ffffff']
  const FILL_COLORS = ['#fff59d', '#ffd6a5', '#ffadad', '#caffbf', '#9bf6ff', '#bdb2ff', '#e0e0e0', '#ffffff']
  const UNDERLINES = ['single', 'double', 'dotted', 'dashed', 'wave', 'thick']
  const BORDER_STYLES = ['solid', 'dashed', 'dotted', 'double']
  const BORDER_SIDES = [
    ['border', 'All sides'], ['borderTop', 'Top'], ['borderBottom', 'Bottom'], ['borderStart', 'Start'], ['borderEnd', 'End'],
  ] as const
  const TAB_ALIGNS = ['start', 'center', 'end', 'decimal']
  const TAB_LEADERS = ['none', 'dot', 'dash', 'underline', 'heavy']

  const id = $props.id()
  let panel = $state<HTMLDivElement>()
  let moreOpen = $state(false)
  let naming = $state(false)
  let newName = $state('')
  let nameInput = $state<HTMLInputElement>()

  const fonts = $derived(systemFonts.map(font => ({ family: font.family, thaana: !!font.thaana, latin: !!font.latin })))
  const selection = $derived(mode === 'selection')
  const styleChoices = $derived.by(() => {
    const fit = styles.filter(style => selection ? style.type === 'character' : (style.type ?? 'paragraph') === 'paragraph')
    const list = fit.length ? fit : styles
    return currentStyle && !list.some(style => style.name === currentStyle)
      ? [{ name: currentStyle }, ...list] : list
  })
  const nameTaken = $derived(styles.some(style => style.name.toLowerCase() === newName.trim().toLowerCase()))
  const nameOk = $derived(validName(newName.trim()) && !nameTaken)
  const rtl = $derived(currentProps.dir === 'rtl')
  const stops = $derived(parseTabs(currentProps.tabs) ?? [])

  // --- reading current values ----------------------------------------------
  const text = (key: string) => typeof currentProps[key] === 'string' ? currentProps[key] as string : ''
  const on = (key: string) => currentProps[key] === true || currentProps[key] === 'true'
  function twips(value: unknown): number | null {
    if (typeof value !== 'string') return null
    const length = parseLengthText(value) ?? canonicalLength(value)
    return length && length.unit === 'tw' ? length.v : null
  }
  const pt = (key: string) => { const v = twips(currentProps[key]); return v === null ? '' : formatTwipsPt(v) }
  const toMm = (v: number) => String(Math.round(v / TWIPS_PER_MM * 10) / 10)
  const mm = (key: string) => { const v = twips(currentProps[key]); return v === null ? '' : toMm(v) }
  const num = (key: string) => {
    const v = currentProps[key]
    return typeof v === 'number' ? String(v) : typeof v === 'string' && v.trim() !== '' && !Number.isNaN(Number(v)) ? v : ''
  }
  const colorIn = (props: Record<string, unknown>, key: string) => {
    const v = typeof props[key] === 'string' ? props[key] as string : ''
    return v ? parseColor(v) : null
  }
  const color = (key: string) => colorIn(currentProps, key)
  const bold = $derived(on('bold') || Number(currentProps.weight) >= 600)
  const underline = $derived(on('u') ? 'single' : UNDERLINES.includes(text('u')) ? text('u') : '')
  const struck = $derived(on('strike') || text('strike') === 'double')
  const alignment = $derived.by(() => {
    const v = text('align')
    return v === 'left' ? (rtl ? 'end' : 'start') : v === 'right' ? (rtl ? 'start' : 'end') : v
  })
  const direction = $derived(text('dir') === 'rtl' || text('dir') === 'ltr' ? text('dir') : 'auto')

  // --- writing --------------------------------------------------------------
  const clean = (n: number) => String(Math.round(n * 100) / 100)
  function setLength(key: string, raw: string, unit: 'pt' | 'mm', min = 0) {
    const n = Number(raw)
    onApply({ [key]: raw.trim() === '' || Number.isNaN(n) ? null : clean(Math.max(min, n)) + unit })
  }
  function setNumber(key: string, raw: string, min: number, max: number) {
    const n = Number(raw)
    onApply({ [key]: raw.trim() === '' || Number.isNaN(n) ? null : Number(clean(Math.min(max, Math.max(min, n)))) })
  }
  const toggle = (key: string) => onApply({ [key]: on(key) ? null : true })
  function setScript(key: 'sup' | 'sub') {
    onApply(on(key) ? { [key]: null } : { sup: key === 'sup' ? true : null, sub: key === 'sub' ? true : null })
  }
  function stepIndent(by: number) {
    const next = Math.max(0, (twips(currentProps.indent) ?? 0) + by)
    onApply({ indent: next === 0 ? null : toMm(next) + 'mm' })
  }

  interface BorderView { kind: string; width: string; color: string }
  function border(key: string): BorderView {
    const parsed = parseBorder(currentProps[key])
    if (!parsed) return { kind: '', width: '1', color: '#333333' }
    if (parsed.none) return { kind: 'none', width: '1', color: '#333333' }
    return { kind: parsed.style, width: formatTwipsPt(parsed.width), color: parsed.color }
  }
  function setBorder(key: string, change: Partial<BorderView>) {
    const next = { ...border(key), ...change }
    if (next.kind === '') return onApply({ [key]: null })
    if (next.kind === 'none') return onApply({ [key]: 'none' })
    const width = Math.min(20, Math.max(0.25, Number(next.width) || 1))
    onApply({ [key]: `${clean(width)}pt ${next.kind} ${next.color}` })
  }

  function writeStops(list: TabStop[]) {
    onApply({
      tabs: list.length === 0 ? null : list
        .map(stop => `${toMm(stop.pos)}mm:${stop.align}${stop.leader === 'none' ? '' : ':' + stop.leader}`).join(','),
    })
  }
  function addStop() {
    const last = stops.at(-1)
    writeStops([...stops, { pos: Math.min(56000, (last?.pos ?? 0) + 1440), align: 'start', leader: 'none' }])
  }
  function editStop(index: number, change: Partial<TabStop>) {
    writeStops(stops.map((stop, i) => i === index ? { ...stop, ...change } : stop))
  }

  // --- style actions --------------------------------------------------------
  function startNaming() {
    naming = true
    newName = ''
    queueMicrotask(() => nameInput?.focus())
  }
  function createStyle(event: SubmitEvent) {
    event.preventDefault()
    if (!nameOk) return
    onCreateStyle?.(newName.trim())
    naming = false
  }

  // --- popover lifecycle ----------------------------------------------------
  function showPopoverSafe(el: HTMLElement) {
    try {
      if (!el.matches(':popover-open')) el.showPopover()
    } catch {
      // Ignore environments where Popover API is unavailable or element is detached.
    }
  }

  function hidePopoverSafe(el: HTMLElement) {
    try {
      if (el.matches(':popover-open')) el.hidePopover()
    } catch {
      // Ignore environments where Popover API is unavailable or element is already closed.
    }
  }

  function setStyle(surface: HTMLElement, prop: 'top' | 'bottom' | 'left' | 'maxBlockSize', value: string) {
    if (surface.style[prop] !== value) surface.style[prop] = value
  }

  function place() {
    const surface = panel
    if (!open || !surface) return
    const viewportWidth = document.documentElement.clientWidth
    const viewportHeight = document.documentElement.clientHeight
    const rect = anchorRect
    if (rect && (rect.bottom <= winTitleBarHeight || rect.top >= viewportHeight || rect.right <= 0 || rect.left >= viewportWidth)) {
      onClose()
      return
    }
    const content = surface.firstElementChild
    const contentHeight = content ? content.getBoundingClientRect().height : 0
    const padStyle = getComputedStyle(surface)
    const chromeY = (parseFloat(padStyle.paddingTop) || 0) + (parseFloat(padStyle.paddingBottom) || 0)
      + (parseFloat(padStyle.borderTopWidth) || 0) + (parseFloat(padStyle.borderBottomWidth) || 0)
    const needed = Math.max(contentHeight + chromeY, surface.scrollHeight)
    const width = surface.getBoundingClientRect().width

    if (rect) {
      const { below, above, aboveBottom, belowTop } = overlayBounds(rect, viewportHeight, EDGE, GAP, winTitleBarHeight)
      const placeAbove = needed > below && above > below
      const maxH = Math.max(0, placeAbove ? above : below)
      setStyle(surface, 'maxBlockSize', maxH + 'px')
      const x = rect.left + rect.width / 2 - width / 2
      setStyle(surface, 'left', Math.max(EDGE, Math.min(x, viewportWidth - width - EDGE)) + 'px')
      if (placeAbove) {
        setStyle(surface, 'bottom', aboveBottom + 'px')
        setStyle(surface, 'top', 'auto')
      } else {
        setStyle(surface, 'top', belowTop + 'px')
        setStyle(surface, 'bottom', 'auto')
      }
    } else {
      const maxH = Math.max(0, viewportHeight - winTitleBarHeight - 2 * EDGE)
      setStyle(surface, 'maxBlockSize', maxH + 'px')
      const height = Math.min(needed || surface.getBoundingClientRect().height, maxH)
      const x = (viewportWidth - width) / 2
      const y = (viewportHeight + winTitleBarHeight - height) / 2
      setStyle(surface, 'left', Math.max(EDGE, Math.min(x, viewportWidth - width - EDGE)) + 'px')
      setStyle(surface, 'top', Math.max(winTitleBarHeight + EDGE, Math.min(y, viewportHeight - height - EDGE)) + 'px')
      setStyle(surface, 'bottom', 'auto')
    }
  }

  $effect(() => {
    if (!open || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    const surface = panel
    if (!open || !surface) return
    const opener = document.activeElement

    const outside = (event: Event) => {
      if (moreOpen) return
      if (event.composedPath().includes(surface)) return
      onClose()
    }
    const onScroll = (event: Event) => {
      if (moreOpen) return
      const target = event.target
      // Ignore scrolls inside the popover or its nested top-layer FontPicker.
      if (target instanceof Node && surface.contains(target)) return
      if (
        target === document ||
        target === document.scrollingElement ||
        target === document.documentElement ||
        target === document.body ||
        (target instanceof Node && target.contains(surface))
      ) {
        onClose()
        return
      }
      place()
    }

    const observer = new ResizeObserver(place)
    observer.observe(surface)
    if (surface.firstElementChild) observer.observe(surface.firstElementChild)
    window.addEventListener('resize', place)
    window.addEventListener('scroll', onScroll, true)
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)

    // Focusing fires the outside listener synchronously. Reading moreOpen there
    // must not make opening the paragraph dialog tear down this popover.
    untrack(() => {
      showPopoverSafe(surface)
      place()
      surface.focus({ preventScroll: true })
    })

    return () => {
      moreOpen = false
      naming = false
      observer.disconnect()
      window.removeEventListener('resize', place)
      window.removeEventListener('scroll', onScroll, true)
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
      hidePopoverSafe(surface)
      if (opener instanceof HTMLElement && opener.isConnected) opener.focus({ preventScroll: true })
    }
  })

  $effect(() => {
    // Re-place when the anchor moves or the content changes height.
    void anchorRect; void selection; void naming
    place()
  })

  function keydown(event: KeyboardEvent) {
    if (!open || moreOpen || event.key !== 'Escape' || event.defaultPrevented || event.isComposing) return
    if (panel?.querySelector(':popover-open')) return
    event.preventDefault()
    event.stopPropagation()
    if (naming) naming = false
    else onClose()
  }
</script>

<svelte:window onkeydown={keydown} />

{#snippet swatches(key: string, label: string, palette: string[], props: Record<string, unknown> = currentProps, apply: (patch: Patch) => void = onApply)}
  {@const activeColor = colorIn(props, key)}
  <div class="row">
    <span class="row-label">{label}</span>
    <div class="swatches" role="group" aria-label={label}>
      <Button variant="plain" class="swatch clear" aria-label={'No ' + label.toLowerCase()} title="None"
        aria-pressed={!activeColor} onclick={() => apply({ [key]: null })}><Ban size={13} strokeWidth={1.75} /></Button>
      {#each palette as hex (hex)}
        <Button variant="plain" class="swatch" style="--swatch: {hex}" aria-label={label + ' ' + hex} title={hex}
          aria-pressed={activeColor === hex} onclick={() => apply({ [key]: hex })}></Button>
      {/each}
      <ColorInput class="custom" aria-label={'Custom ' + label.toLowerCase()} title="Custom color"
        value={activeColor ?? '#000000'} onchange={event => apply({ [key]: event.currentTarget.value })} />
    </div>
  </div>
{/snippet}

{#snippet measure(key: string, label: string, unit: 'pt' | 'mm', step: number)}
  <label class="measure">
    <span>{label}</span>
    <span class="unit">
      <Input type="number" min="0" {step} value={unit === 'pt' ? pt(key) : mm(key)} placeholder="Auto"
        onchange={event => setLength(key, event.currentTarget.value, unit)} />
      <span aria-hidden="true">{unit}</span>
    </span>
  </label>
{/snippet}

{#snippet flow(key: string, label: string)}
  <div class="switch-row">
    <span id={id + '-' + key}>{label}</span>
    <Switch {label} checked={on(key)} aria-labelledby={id + '-' + key} onchange={() => toggle(key)} />
  </div>
{/snippet}

{#if open}
  <div class="format-popover" bind:this={panel} popover="manual" role="dialog" tabindex="-1" dir="ltr" lang="en"
    aria-label={selection ? 'Format selection' : 'Format block'}>
    <fieldset {disabled}>
      <section class="group" aria-label="Style">
        {#if naming}
          <form class="row" onsubmit={createStyle}>
            <label class="row-label" for={id + '-name'}>New style</label>
            <div class="inline">
              <Input id={id + '-name'} class="grow" type="text" dir="auto" maxlength={64} placeholder="Style name"
                bind:ref={nameInput} bind:value={newName} aria-invalid={newName.trim() !== '' && !nameOk}
                title={nameTaken ? 'A style with this name exists' : 'Letters, numbers, - and _'} />
              <Button variant="primary" size="sm" type="submit" disabled={!nameOk}>Add</Button>
              <Button variant="ghost" size="sm" class="icon" aria-label="Cancel" title="Cancel"
                onclick={() => { naming = false }}><X size={14} strokeWidth={1.75} /></Button>
            </div>
          </form>
        {:else}
          <div class="row">
            <label class="row-label" for={id + '-style'}>Style</label>
            <div class="inline">
              <Select id={id + '-style'} class="grow" value={currentStyle ?? ''}
                onchange={event => onApplyStyle(event.currentTarget.value || null)}>
                <option value="">No style</option>
                {#each styleChoices as style (style.name)}<option value={style.name}>{style.name}</option>{/each}
              </Select>
              {#if onUpdateStyle}
                <Button variant="ghost" size="sm" class="icon" disabled={!currentStyle} aria-label="Update style"
                  title="Update style to match this formatting"
                  onclick={() => { if (currentStyle) onUpdateStyle(currentStyle) }}><RefreshCw size={14} strokeWidth={1.75} /></Button>
              {/if}
              {#if onCreateStyle}
                <Button variant="ghost" size="sm" class="icon" aria-label="New style" title="New style from this formatting"
                  onclick={startNaming}><Plus size={15} strokeWidth={1.75} /></Button>
              {/if}
            </div>
          </div>
        {/if}
      </section>

      <section class="group" aria-label="Text">
        <div class="row">
          <span class="row-label">English font</span>
          <FontPicker label="English font" value={text('enFont')} {fonts} loading={fontsLoading} filter="latin" automaticLabel="Automatic"
            {disabled} onopen={onOpenFonts} onchange={value => onApply({ enFont: value || null })} />
        </div>
        {#if dhivehiFeature.enabled}
          <div class="row">
            <span class="row-label">Dhivehi font</span>
            <FontPicker label="Dhivehi font" value={text('dvFont')} {fonts} loading={fontsLoading} filter="thaana" automaticLabel="Automatic"
              {disabled} onopen={onOpenFonts} onchange={value => onApply({ dvFont: value || null })} />
          </div>
        {/if}
        <div class="row">
          <label class="row-label" for={id + '-size'}>Size</label>
          <div class="inline">
            <span class="unit">
              <Input id={id + '-size'} type="number" min="1" max="400" step="0.5" value={pt('size')} placeholder="Auto"
                onchange={event => setLength('size', event.currentTarget.value, 'pt', 1)} />
              <span aria-hidden="true">pt</span>
            </span>
            {#if selection}
              <div class="seg" role="group" aria-label="Character format">
                <Button variant="ghost" size="sm" class="icon" aria-label="Bold" title="Bold" aria-pressed={bold}
                  onclick={() => onApply(bold ? { bold: null, weight: null } : { bold: true })}><Bold size={15} strokeWidth={2} /></Button>
                <Button variant="ghost" size="sm" class="icon" aria-label="Italic" title="Italic" aria-pressed={on('italic')}
                  onclick={() => toggle('italic')}><Italic size={15} strokeWidth={1.75} /></Button>
                <Button variant="ghost" size="sm" class="icon" aria-label="Strikethrough" title="Strikethrough" aria-pressed={struck}
                  onclick={() => onApply({ strike: struck ? null : true })}><Strikethrough size={15} strokeWidth={1.75} /></Button>
                <Button variant="ghost" size="sm" class="icon" aria-label="Superscript" title="Superscript" aria-pressed={on('sup')}
                  onclick={() => setScript('sup')}><Superscript size={15} strokeWidth={1.75} /></Button>
                <Button variant="ghost" size="sm" class="icon" aria-label="Subscript" title="Subscript" aria-pressed={on('sub')}
                  onclick={() => setScript('sub')}><Subscript size={15} strokeWidth={1.75} /></Button>
              </div>
            {/if}
          </div>
        </div>
        {#if selection}
          <div class="row">
            <label class="row-label" for={id + '-underline'}>Underline</label>
            <Select id={id + '-underline'} value={underline} onchange={event => onApply({ u: event.currentTarget.value || null })}>
              <option value="">None</option>
              {#each UNDERLINES as kind (kind)}<option value={kind}>{kind[0]!.toUpperCase() + kind.slice(1)}</option>{/each}
            </Select>
          </div>
        {/if}
        {@render swatches('color', 'Text color', TEXT_COLORS)}
        {@render swatches(selection ? 'highlight' : 'bg', selection ? 'Highlight' : 'Shading', FILL_COLORS)}
      </section>

      <section class="group" aria-label="Paragraph">
        <div class="row">
          <span class="row-label">Align</span>
          <div class="inline">
            <div class="seg" role="group" aria-label="Alignment">
              {#each [['start', 'Align start'], ['center', 'Align center'], ['end', 'Align end'], ['justify', 'Justify']] as const as [value, label] (value)}
                <Button variant="ghost" size="sm" class="icon" aria-label={label} title={label} aria-pressed={alignment === value}
                  onclick={() => onApply({ align: alignment === value ? null : value })}>
                  {#if value === 'center'}<TextAlignCenter size={15} strokeWidth={1.75} />
                  {:else if value === 'justify'}<TextAlignJustify size={15} strokeWidth={1.75} />
                  {:else if (value === 'start') !== rtl}<TextAlignStart size={15} strokeWidth={1.75} />
                  {:else}<TextAlignEnd size={15} strokeWidth={1.75} />{/if}
                </Button>
              {/each}
            </div>
            <div class="seg" role="group" aria-label="Indent">
              <Button variant="ghost" size="sm" class="icon" aria-label="Decrease indent" title="Decrease indent"
                disabled={(twips(currentProps.indent) ?? 0) <= 0} onclick={() => stepIndent(-INDENT_STEP)}><IndentDecrease size={15} strokeWidth={1.75} /></Button>
              <Button variant="ghost" size="sm" class="icon" aria-label="Increase indent" title="Increase indent"
                onclick={() => stepIndent(INDENT_STEP)}><IndentIncrease size={15} strokeWidth={1.75} /></Button>
            </div>
          </div>
        </div>
        <div class="row">
          <span class="row-label">Direction</span>
          <div class="seg words" role="group" aria-label="Direction">
            {#each [['auto', 'Auto'], ['rtl', 'RTL'], ['ltr', 'LTR']] as const as [value, label] (value)}
              <Button variant="ghost" size="sm" aria-pressed={direction === value}
                title={value === 'auto' ? 'Follow the text' : value === 'rtl' ? 'Right to left' : 'Left to right'}
                onclick={() => onApply({ dir: value === 'auto' ? null : value })}>{label}</Button>
            {/each}
          </div>
        </div>
        <div class="trio">
          <label class="measure">
            <span>Line height</span>
            <Input type="number" min="0.5" max="5" step="0.1" value={num('lineHeight')} placeholder="Auto"
              onchange={event => setNumber('lineHeight', event.currentTarget.value, 0.5, 5)} />
          </label>
          {@render measure('spaceBefore', 'Space before', 'pt', 1)}
          {@render measure('spaceAfter', 'Space after', 'pt', 1)}
        </div>
      </section>

      <div class="foot">
        <Button variant="ghost" size="sm" title="Tab stops, indents, borders and flow"
          onclick={() => { moreOpen = true }}><SlidersHorizontal size={14} strokeWidth={1.75} />More</Button>
      </div>
    </fieldset>
  </div>
{/if}

{#if open && moreOpen}
  <Modal title="Paragraph options" onclose={() => { moreOpen = false }}>
    <fieldset class="more" {disabled} dir="ltr">
      <section class="block">
        <h3>Indents</h3>
        <div class="quad">
          {@render measure('indent', 'Start', 'mm', 1)}
          {@render measure('indentEnd', 'End', 'mm', 1)}
          {@render measure('firstLine', 'First line', 'mm', 1)}
          {@render measure('hanging', 'Hanging', 'mm', 1)}
        </div>
      </section>

      <section class="block">
        <div class="block-head">
          <h3>Tab stops</h3>
          <Button variant="ghost" size="sm" disabled={stops.length >= 32} onclick={addStop}><Plus size={14} strokeWidth={1.75} />Add stop</Button>
        </div>
        {#if stops.length === 0}
          <p class="note">No custom stops. Tab moves by the document's default interval.</p>
        {:else}
          <ul class="stops">
            {#each stops as stop, index (index)}
              <li>
                <span class="unit">
                  <Input type="number" min="0" max="1000" step="1" aria-label={'Position of stop ' + (index + 1)} value={toMm(stop.pos)}
                    onchange={event => editStop(index, { pos: Math.round(Math.min(1000, Math.max(0, Number(event.currentTarget.value) || 0)) * TWIPS_PER_MM) })} />
                  <span aria-hidden="true">mm</span>
                </span>
                <Select aria-label={'Alignment of stop ' + (index + 1)} value={stop.align}
                  onchange={event => editStop(index, { align: event.currentTarget.value })}>
                  {#each TAB_ALIGNS as value (value)}<option {value}>{value[0]!.toUpperCase() + value.slice(1)}</option>{/each}
                </Select>
                <Select aria-label={'Leader of stop ' + (index + 1)} value={stop.leader}
                  onchange={event => editStop(index, { leader: event.currentTarget.value })}>
                  {#each TAB_LEADERS as value (value)}<option {value}>{value === 'none' ? 'No leader' : value[0]!.toUpperCase() + value.slice(1)}</option>{/each}
                </Select>
                <Button variant="ghost" size="sm" class="icon" aria-label={'Remove stop ' + (index + 1)} title="Remove stop"
                  onclick={() => writeStops(stops.filter((_, i) => i !== index))}><Trash2 size={14} strokeWidth={1.75} /></Button>
              </li>
            {/each}
          </ul>
        {/if}
      </section>

      <section class="block">
        <h3>Borders</h3>
        <div class="borders">
          {#each BORDER_SIDES as [key, label] (key)}
            {@const view = border(key)}
            <span class="side">{label}</span>
            <Select aria-label={label + ' border style'} value={view.kind}
              onchange={event => setBorder(key, { kind: event.currentTarget.value })}>
              <option value="">Not set</option>
              <option value="none">None</option>
              {#each BORDER_STYLES as value (value)}<option {value}>{value[0]!.toUpperCase() + value.slice(1)}</option>{/each}
            </Select>
            <span class="unit">
              <Input type="number" min="0.25" max="20" step="0.25" aria-label={label + ' border width'} value={view.width}
                disabled={view.kind === '' || view.kind === 'none'}
                onchange={event => setBorder(key, { width: event.currentTarget.value })} />
              <span aria-hidden="true">pt</span>
            </span>
            <ColorInput class="custom" aria-label={label + ' border color'} title="Border color" value={view.color}
              disabled={view.kind === '' || view.kind === 'none'}
              onchange={event => setBorder(key, { color: event.currentTarget.value })} />
          {/each}
        </div>
      </section>

      <section class="block">
        <h3>Shading</h3>
        {@render swatches('bg', 'Fill color', FILL_COLORS, blockProps ?? currentProps, onApplyBlock ?? onApply)}
        <div class="quad">{@render measure('padding', 'Padding', 'pt', 1)}</div>
      </section>

      <section class="block">
        <h3>Flow</h3>
        {@render flow('keepNext', 'Keep with next')}
        {@render flow('keepTogether', 'Keep lines together')}
        {@render flow('pageBreakBefore', 'Page break before')}
      </section>
    </fieldset>
  </Modal>
{/if}

<style>
  .format-popover {
    position: fixed;
    inset: auto;
    margin: 0;
    inline-size: min(360px, calc(100vw - 16px));
    max-block-size: calc(100vh - 16px);
    padding: 2px 14px 8px;
    overflow-y: auto;
    overscroll-behavior: contain;
    scrollbar-width: thin;
    font-family: var(--ui-font);
    user-select: none;
    border: 0;
    border-radius: var(--r-card);
    background: var(--elevated);
    color: var(--ink);
    box-shadow: var(--raise-popover);
    font-size: var(--fs-13);
  }
  .format-popover:focus-visible { outline: none; }
  fieldset { display: grid; grid-template-columns: minmax(0, 1fr); align-content: start; grid-auto-rows: max-content; min-inline-size: 0; margin: 0; padding: 0; border: 0; }

  .group { display: grid; grid-template-columns: minmax(0, 1fr); gap: 6px; padding-block: 10px; border-block-end: 1px solid var(--line); }
  .row { display: grid; grid-template-columns: 80px minmax(0, 1fr); align-items: center; gap: 8px; min-block-size: var(--h-compact); }
  .row > :global(.font-picker) { inline-size: 100%; }
  .row :global(.font-picker .trigger) {
    min-block-size: var(--h-compact); padding-block: 2px; border-color: var(--line);
    border-radius: var(--r-chip); background: var(--surface);
  }
  .row :global(.font-picker .trigger:hover) { border-color: var(--field-line); }
  .row :global(.font-picker .trigger[aria-expanded="true"]) { border-color: var(--field-line); }
  .row-label { display: block; color: var(--muted); font-size: var(--fs-12); font-weight: 500; }
  .inline { display: flex; align-items: center; gap: 4px; min-inline-size: 0; }
  .inline :global(.grow) { flex: 1 1 auto; min-inline-size: 0; }

  fieldset :global(:is(select, input[type='number'], input[type='text'])) {
    min-block-size: var(--h-compact); padding-block: 2px; padding-inline-start: 8px;
    border-radius: var(--r-chip); border-color: var(--line); font-size: var(--fs-13);
  }
  fieldset :global(input[type='number']) { font-variant-numeric: tabular-nums; appearance: textfield; }
  fieldset :global(input[type='number']::-webkit-inner-spin-button) { appearance: none; }
  .row > :global(select) { inline-size: 100%; }
  .unit { position: relative; display: inline-flex; align-items: center; min-inline-size: 0; }
  .unit :global(input) { inline-size: 78px; padding-inline-end: 27px; }
  .unit:has(:disabled) { opacity: .6; }
  .unit > span { position: absolute; inset-inline-end: 8px; color: var(--quiet); font-size: var(--fs-11); pointer-events: none; }

  .seg {
    display: inline-flex; flex: 1 1 auto; gap: 2px; padding: 2px; border-radius: var(--r-control);
    background: var(--surface); box-shadow: var(--ui-pill-shadow);
  }
  .seg :global(button.sm) {
    flex: 1 1 0; min-inline-size: 22px; min-block-size: 24px; padding: 0;
    border: 0; border-radius: var(--r-chip); color: var(--muted); font-size: var(--fs-12);
  }
  .seg :global(button:disabled) { opacity: .5; }
  .seg :global(button:hover:enabled) { color: var(--ink); }
  .seg :global(button[aria-pressed='true']:enabled) {
    background: color-mix(in srgb, var(--elevated) 94%, var(--accent-tint)); color: var(--accent); box-shadow: var(--raise-2);
  }
  .seg :global(button:active:enabled) { background: var(--pressed); }
  .inline:has(.seg) { gap: 8px; flex-wrap: wrap; }
  .inline .unit { flex: none; }
  .seg[aria-label='Indent'] { flex: 0 0 30%; }

  .swatches { display: flex; align-items: center; flex-wrap: wrap; gap: 5px; }
  fieldset :global(.swatch), fieldset :global(.custom) {
    flex: none;
    inline-size: 19px;
    min-block-size: 19px;
    block-size: 19px;
    padding: 0;
    border: 0;
    border-radius: var(--r-option);
    background: var(--swatch, var(--surface));
    box-shadow: var(--ui-switch-shadow);
  }
  .swatches :global(.swatch) { display: inline-flex; align-items: center; justify-content: center; }
  .swatches :global(.swatch.clear) { color: var(--muted); }
  .swatches :global(.swatch:is(:hover, [aria-pressed='true']):enabled) {
    background: var(--swatch, var(--surface));
    transform: scale(1.08);
  }
  .swatches :global(.swatch[aria-pressed='true']:enabled), .swatches :global(.swatch:focus-visible:enabled) {
    transform: scale(1.16);
    color: var(--accent);
  }
  fieldset :global(.custom) { inline-size: 24px; padding: 2px; cursor: pointer; }
  fieldset :global(.custom::-webkit-color-swatch-wrapper) { padding: 0; }
  fieldset :global(.custom::-webkit-color-swatch) { border: 1px solid var(--field-line); border-radius: var(--r-link); }
  fieldset :global(.custom:focus-visible) { background: var(--selection); }

  .trio { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; padding-block-start: 2px; }
  .quad { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; }
  .measure { display: grid; gap: 4px; min-inline-size: 0; color: var(--muted); font-size: var(--fs-12); font-weight: 500; }
  .measure :global(input) { color: var(--ink); font-weight: 400; }
  .measure :global(input), .measure .unit, .measure .unit :global(input) { inline-size: 100%; }

  .foot { display: flex; justify-content: flex-end; padding-block-start: 6px; }

  .more { gap: 14px; }
  .block { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; }
  .block + .block { padding-block-start: 12px; border-block-start: 1px solid var(--line); }
  .block-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  h3 { margin: 0; font-size: var(--fs-13); font-weight: 600; color: var(--ink); }
  .note { margin: 0; color: var(--muted); font-size: var(--fs-13); }

  .stops { display: grid; gap: 6px; margin: 0; padding: 0; list-style: none; }
  .stops li { flex: none; display: grid; grid-template-columns: 96px minmax(0, 1fr) minmax(0, 1fr) auto; align-items: center; gap: 8px; }
  .stops .unit, .stops .unit :global(input) { inline-size: 100%; }

  .borders { display: grid; grid-template-columns: 84px minmax(0, 1fr) 88px auto; align-items: center; gap: 6px 8px; }
  .borders .unit, .borders .unit :global(input) { inline-size: 100%; }
  .side { color: var(--muted); font-size: var(--fs-13); }

  .switch-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-block-size: var(--h-compact); font-size: var(--fs-control); }

  @media (max-width: 366px) {
    .format-popover { padding-inline: 10px; }
    fieldset :global(.swatch), fieldset :global(.custom) { inline-size: 17px; block-size: 17px; min-block-size: 17px; }
    .trio { gap: 4px; }
  }
  @media (max-width: 520px) {
    .quad { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .stops li { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
    .borders { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
  }
</style>
