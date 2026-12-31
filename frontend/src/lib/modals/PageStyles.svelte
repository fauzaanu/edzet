<script lang="ts">
  import { dhivehiFeature } from '../dhivehi/feature.svelte'
  import Disclosure from '../ui/Disclosure.svelte'
  import { Button, ColorInput, IconButton, Input, Modal, Select, Switch, Textarea } from '../ui'
  import { Plus, RotateCcw, Trash2, X } from '@lucide/svelte'
  import { documentProfile, styleProperties } from '../editor/styleProfiles'
  import {
    buildDefaultsLayoutPatch,
    buildFontPatch,
    buildNamedStyleLayoutPatch,
    buildResetNormalLayoutPatch,
    hasAnyStyleOverrides,
    hasStyleOverrides,
    isNormalEdited,
  } from '../editor/pageStylePatch'
  import StyleProfilePicker from './StyleProfilePicker.svelte'
  import FontPicker from '../components/FontPicker.svelte'
  import { builtin, preset } from '../docmodel/schema'
  import { canonicalLength, formatTwipsPt, parseBorder, parseColor, parseLengthText, safeFontFamily, validName } from '../docmodel/values'

  type Tab = 'page' | 'type' | 'styles' | 'header' | 'numbering'
  type GeneralPreset = 'report' | 'letter' | 'letter-dv' | 'memo' | 'form'
  type AcademicPreset = 'apa7' | 'mla9' | 'chicago17' | 'ieee' | 'thesis' | 'academic-dv'
  type Preset = GeneralPreset | AcademicPreset
  type Raw = Record<string, unknown>
  type Unit = 'pt' | 'mm'
  type BandKind = 'headers' | 'footers'
  type Variant = 'default' | 'first' | 'even'
  type SlotName = 'start' | 'center' | 'end'

  let { open, initialTab = 'page', direction = 'auto', body = '', layout, systemFonts, fontsLoading = false, onOpenFonts, onPatchLayout, onApplyPreset, onClose }: {
    open: boolean
    initialTab?: Tab
    direction?: string
    body?: string
    layout: Record<string, unknown> | null
    systemFonts: Array<{ family: string; thaana?: boolean; latin?: boolean }>
    fontsLoading?: boolean
    onOpenFonts?: () => void
    onPatchLayout: (patch: Record<string, unknown>) => void
    onApplyPreset?: (preset: Preset) => void
    onClose: () => void
  } = $props()

  const TABS: Array<[Tab, string]> = [['page', 'Page'], ['type', 'Type'], ['styles', 'Styles'], ['header', 'Header'], ['numbering', 'Numbering']]
  const GENERAL_PRESETS: Array<[GeneralPreset, string]> = [['report', 'Report'], ['letter', 'Letter'], ['letter-dv', 'Dhivehi Letter'], ['memo', 'Memo'], ['form', 'Form']]
  const ACADEMIC_PRESETS: Array<[AcademicPreset, string]> = [
    ['apa7', 'APA 7th'],
    ['mla9', 'MLA 9th'],
    ['chicago17', 'Chicago 17th'],
    ['ieee', 'IEEE'],
    ['thesis', 'Thesis'],
    ['academic-dv', 'Dhivehi Academic'],
  ]
  const ACADEMIC_FALLBACKS: Record<AcademicPreset, Record<string, unknown>> = {
    apa7: {
      dialect: 2,
      page: { size: 'Letter', margins: { top: '25.4mm', bottom: '25.4mm', start: '25.4mm', end: '25.4mm' } },
      defaults: { size: '12pt', lineHeight: 2.0 },
      citations: { style: 'apa7', locale: 'en' },
    },
    mla9: {
      dialect: 2,
      page: { size: 'Letter', margins: { top: '25.4mm', bottom: '25.4mm', start: '25.4mm', end: '25.4mm' } },
      defaults: { size: '12pt', lineHeight: 2.0 },
      citations: { style: 'mla9', locale: 'en' },
    },
    chicago17: {
      dialect: 2,
      page: { size: 'Letter', margins: { top: '25.4mm', bottom: '25.4mm', start: '25.4mm', end: '25.4mm' } },
      defaults: { size: '12pt', lineHeight: 2.0 },
      citations: { style: 'chicago17-notes', locale: 'en' },
    },
    ieee: {
      dialect: 2,
      page: { size: 'Letter', margins: { top: '19mm', bottom: '25.4mm', start: '16mm', end: '16mm' }, columns: { count: 2, gap: '6mm' } },
      defaults: { size: '10pt', lineHeight: 1.15 },
      citations: { style: 'ieee', locale: 'en' },
    },
    thesis: {
      dialect: 2,
      page: { size: 'A4', margins: { top: '25mm', bottom: '25mm', start: '35mm', end: '25mm' } },
      defaults: { size: '12pt', lineHeight: 1.5 },
      citations: { style: 'apa7', locale: 'auto' },
    },
    'academic-dv': {
      dialect: 2,
      profile: 'dhivehi',
      page: { size: 'A4', margins: { top: '25mm', bottom: '25mm', start: '25mm', end: '25mm' } },
      defaults: { size: '12pt', dvSize: '13pt', lineHeight: 1.5, dvLineHeight: 1.85 },
      citations: { style: 'apa7', locale: 'dv' },
    },
  }
  const SIZES = ['A3', 'A4', 'A5', 'B5', 'Letter', 'Legal', 'custom']
  const MARGINS = [['top', 'Top'], ['bottom', 'Bottom'], ['start', 'Start'], ['end', 'End'], ['header', 'Header'], ['footer', 'Footer'], ['gutter', 'Gutter']] as const
  const BORDER_STYLES = ['solid', 'dashed', 'dotted', 'double']
  const FORMATS: Array<[string, string]> = [
    ['decimal', '1, 2, 3'], ['lower-roman', 'i, ii, iii'], ['upper-roman', 'I, II, III'], ['lower-alpha', 'a, b, c'],
    ['upper-alpha', 'A, B, C'], ['arabic-indic', '١, ٢, ٣'], ['thaana', 'ހ, ށ, ނ'],
  ]
  const WEIGHTS: Array<[string, string]> = [['400', 'Regular'], ['500', 'Medium'], ['600', 'Semibold'], ['700', 'Bold']]
  const FIELDS = ['{page}', '{pages}', '{title}', '{date}', '{date:dv}']
  const DEFAULT_LEVELS = ['%1.', '%1.%2', '%1.%2.%3']
  const TWIPS_PER_MM = 1440 / 25.4

  const id = $props.id()
  const base = builtin()
  let tab = $state<Tab>('page')
  let selected = $state('Normal')
  let variant = $state<Variant>('default')
  let newStyle = $state('')
  let lastSlot = $state<{ kind: BandKind; slot: SlotName; multi: boolean; el: HTMLInputElement | HTMLTextAreaElement } | null>(null)

  $effect(() => { if (open) tab = initialTab })

  // --- reading the stored layout -------------------------------------------
  const obj = (value: unknown): Raw => value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Raw : {}
  const str = (value: unknown) => typeof value === 'string' ? value : typeof value === 'number' ? String(value) : ''
  function twips(value: unknown): number | null {
    if (typeof value !== 'string') return null
    const length = parseLengthText(value) ?? canonicalLength(value)
    return length && length.unit === 'tw' ? length.v : null
  }
  function shown(value: unknown, unit: Unit): string {
    const v = twips(value)
    return v === null ? '' : unit === 'pt' ? formatTwipsPt(v) : String(Math.round(v / TWIPS_PER_MM * 10) / 10)
  }
  const hex = (value: unknown) => typeof value === 'string' ? parseColor(value) : null
  const clean = (n: number) => String(Math.round(n * 100) / 100)
  const weightLabel = (value: unknown): string => {
    const code = value === true ? '700' : str(value)
    return WEIGHTS.find(([k]) => k === code)?.[1] ?? code
  }
  const alignLabel = (value: unknown): string => {
    const v = str(value)
    return v ? v[0]!.toUpperCase() + v.slice(1) : ''
  }

  const fonts = $derived(systemFonts.map(font => ({ family: font.family, thaana: !!font.thaana, latin: !!font.latin })))
  const page = $derived(obj(layout?.page))
  const margins = $derived(obj(page.margins))
  const columns = $derived(obj(page.columns))
  const pageBorder = $derived(obj(page.border))
  const defaults = $derived(obj(layout?.defaults))
  const rawStyles = $derived(obj(layout?.styles))
  const rawNormal = $derived(obj(rawStyles.Normal))
  const profile = $derived(documentProfile(layout?.profile, direction, body))
  const typeBase = $derived({
    ...obj(base.styles.Normal),
    ...styleProperties(profile.defaults),
    ...styleProperties(profile.styles.Normal),
  })
  const typeOwn = $derived(styleProperties({ ...defaults, ...rawNormal }))
  const type = $derived({ ...typeBase, ...typeOwn })
  const watermark = $derived(obj(layout?.watermark))
  const numbering = $derived(obj(layout?.numbering))
  const headings = $derived(obj(numbering.headings))
  const pageNumbers = $derived(obj(numbering.pages))
  const captions = $derived(obj(numbering.captions))
  const notes = $derived(obj(layout?.notes))
  const levels = $derived(Array.isArray(headings.levels) && headings.levels.length ? headings.levels.map(str) : DEFAULT_LEVELS)
  const paper = $derived(hex(page.background) ?? '#ffffff')

  // --- writing ---------------------------------------------------------------
  const patchPage = (patch: Raw) => onPatchLayout({ page: patch })
  const patchDefaults = (patch: Raw) => onPatchLayout(buildDefaultsLayoutPatch(defaults, rawStyles, patch))
  const patchNumbering = (patch: Raw) => onPatchLayout({ numbering: patch })
  function applyPreset(name: Preset) {
    const found = preset(name)
    if (found) {
      if (onApplyPreset) return onApplyPreset(name)
      onPatchLayout(found.layout)
      return
    }
    if (name in ACADEMIC_FALLBACKS) {
      onPatchLayout(ACADEMIC_FALLBACKS[name as AcademicPreset])
    }
  }
  function length(raw: string, unit: Unit): string | null {
    const n = Number(raw)
    return raw.trim() === '' || Number.isNaN(n) ? null : clean(Math.max(0, n)) + unit
  }
  function number(raw: string, min: number, max: number): number | null {
    const n = Number(raw)
    return raw.trim() === '' || Number.isNaN(n) ? null : Number(clean(Math.min(max, Math.max(min, n))))
  }

  interface BorderView { kind: string; width: string; color: string }
  function borderView(value: unknown): BorderView {
    const parsed = parseBorder(value)
    if (!parsed || parsed.none) return { kind: '', width: '1', color: '#333333' }
    return { kind: parsed.style, width: formatTwipsPt(parsed.width), color: parsed.color }
  }
  function borderText(view: BorderView): string | null {
    if (view.kind === '') return null
    return `${clean(Math.min(20, Math.max(0.25, Number(view.width) || 1)))}pt ${view.kind} ${view.color}`
  }

  // --- styles ----------------------------------------------------------------
  const styleNames = $derived([...base.styleOrder, ...Object.keys({ ...profile.styles, ...rawStyles }).filter(name => !base.styleOrder.includes(name)).sort()])
  const isBuiltin = (name: string) => base.styleOrder.includes(name)
  const baseStyleProps = (name: string): Raw => ({
    ...obj(base.styles[name]),
    ...(name === 'Normal' ? typeBase : styleProperties(profile.styles[name])),
  })
  const docOwnStyle = (name: string): Raw => name === 'Normal' ? typeOwn : styleProperties(rawStyles[name])
  const ownStyle = (name: string): Raw => ({
    ...baseStyleProps(name),
    ...docOwnStyle(name),
  })
  function effective(name: string, depth = 0): Raw {
    const own = ownStyle(name)
    const parent = str(own.basedOn) || (name === 'Normal' ? '' : 'Normal')
    if (depth >= 8 || !parent || parent === name) return own
    const inherited = effective(parent, depth + 1)
    const merged: Raw = { ...inherited }
    for (const [key, value] of Object.entries(own)) if (value !== undefined && value !== null) merged[key] = value
    return merged
  }
  function fallbackStyle(name: string): Raw {
    const ownBase = baseStyleProps(name)
    const explicitParent = str(docOwnStyle(name).basedOn)
    const parent = explicitParent || str(ownBase.basedOn) || (name === 'Normal' ? '' : 'Normal')
    const parentEffective = parent && parent !== name ? effective(parent, 1) : {}
    const merged: Raw = { ...parentEffective }
    for (const [key, value] of Object.entries(ownBase)) if (value !== undefined && value !== null) merged[key] = value
    return merged
  }
  function sample(name: string, cap: number, dhivehi = false): string {
    const props = effective(name)
    const families = (dhivehi ? [props.dvFont, props.enFont] : [props.enFont, props.dvFont])
      .map(value => safeFontFamily(str(value))).filter(Boolean).map(family => '"' + family + '"')
    const size = Math.min(cap, (twips(dhivehi ? props.dvSize ?? props.size : props.size) ?? 240) / 15)
    const leading = Number(dhivehi ? props.dvLineHeight ?? props.lineHeight : props.lineHeight)
    const weight = props.bold === true ? 700 : Number(props.weight) || 400
    return [
      `font-family:${[...families, 'var(--ui-font)'].join(',')}`,
      `font-size:${Math.round(size * 10) / 10}px`,
      `font-weight:${weight}`,
      `line-height:${leading >= .5 && leading <= 5 ? leading : 1.5}`,
      `font-style:${props.italic === true ? 'italic' : 'normal'}`,
      `color:${hex(props.color) ?? '#111111'}`,
    ].join(';')
  }
  const current = $derived(styleNames.includes(selected) ? selected : 'Normal')
  const own = $derived(docOwnStyle(current))
  const styleBase = $derived(baseStyleProps(current))
  const inherited = $derived(fallbackStyle(current))
  const custom = $derived(!isBuiltin(current))
  const fromProfile = $derived(Object.hasOwn(profile.styles, current))
  const edited = $derived(current === 'Normal' ? isNormalEdited(defaults, rawStyles) : hasStyleOverrides(rawStyles[current]))
  const styleKind = $derived(str(own.type) || str(styleBase.type) || 'paragraph')
  const patchStyle = (patch: Raw) => onPatchLayout(buildNamedStyleLayoutPatch(current, defaults, rawStyles, patch))
  const newStyleOk = $derived(validName(newStyle.trim())
    && !styleNames.some(name => name.toLowerCase() === newStyle.trim().toLowerCase()))
  function createStyle(event: SubmitEvent) {
    event.preventDefault()
    if (!newStyleOk) return
    const name = newStyle.trim()
    onPatchLayout({ styles: { [name]: { basedOn: 'Normal' } } })
    selected = name
    newStyle = ''
  }
  function removeStyle() {
    if (current === 'Normal') {
      const patch = buildResetNormalLayoutPatch(defaults, rawStyles)
      if (Object.keys(patch).length) onPatchLayout(patch)
      return
    }
    const remaining: Raw = { ...rawStyles }
    delete remaining[current]
    onPatchLayout({ styles: hasAnyStyleOverrides(remaining) ? { [current]: null } : null })
    if (custom) selected = 'Normal'
  }

  // --- headers and footers ---------------------------------------------------
  const band = (kind: BandKind): unknown => obj(layout?.[kind])[variant]
  const bandState = (kind: BandKind) => band(kind) === 'none' ? 'none' : band(kind) === undefined || band(kind) === null ? 'same' : 'custom'
  const slotValue = (kind: BandKind, slot: SlotName) => {
    const value = obj(band(kind))[slot]
    return typeof value === 'string' ? value : str(obj(value).blocks)
  }
  const slotMulti = (kind: BandKind, slot: SlotName) => typeof obj(obj(band(kind))[slot]).blocks === 'string'
  const patchBand = (kind: BandKind, value: unknown) => onPatchLayout({ [kind]: { [variant]: value } })
  function setSlot(kind: BandKind, slot: SlotName, value: string, multi: boolean) {
    patchBand(kind, { [slot]: value === '' ? null : multi ? { blocks: value } : value })
  }
  function insertField(field: string) {
    const target = lastSlot
    if (!target || !target.el.isConnected) return
    const { el } = target
    const from = el.selectionStart ?? el.value.length
    const to = el.selectionEnd ?? from
    el.value = el.value.slice(0, from) + field + el.value.slice(to)
    el.focus()
    el.setSelectionRange(from + field.length, from + field.length)
    setSlot(target.kind, target.slot, el.value, target.multi)
  }

  function tabKey(event: KeyboardEvent) {
    if (event.key !== 'ArrowRight' && event.key !== 'ArrowLeft' && event.key !== 'Home' && event.key !== 'End') return
    event.preventDefault()
    const index = TABS.findIndex(([name]) => name === tab)
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? TABS.length - 1
      : (index + (event.key === 'ArrowRight' ? 1 : -1) + TABS.length) % TABS.length
    tab = TABS[next]![0]
    document.getElementById(`${id}-tab-${tab}`)?.focus()
  }
</script>

{#snippet len(label: string, value: unknown, fallback: unknown, unit: Unit, set: (value: string | null) => void, disabled = false)}
  <label class="field">
    <span>{label}</span>
    <span class="unit">
      <Input type="number" {disabled} min={0} step={unit === 'mm' ? 1 : 0.5} value={shown(value, unit)} placeholder={shown(fallback, unit) || 'Auto'}
        onchange={event => set(length(event.currentTarget.value, unit))} />
      <span aria-hidden="true">{unit}</span>
    </span>
  </label>
{/snippet}

{#snippet num(label: string, value: unknown, fallback: unknown, min: number, max: number, step: number, set: (value: number | null) => void)}
  <label class="field">
    <span>{label}</span>
    <Input type="number" {min} {max} {step} value={str(value)} placeholder={str(fallback) || 'Auto'}
      onchange={event => set(number(event.currentTarget.value, min, max))} />
  </label>
{/snippet}

{#snippet pick(label: string, value: string, options: Array<[string, string]>, set: (value: string) => void)}
  <label class="field">
    <span>{label}</span>
    <Select {value} onchange={event => set(event.currentTarget.value)}>
      {#each options.filter(([id]) => id !== 'thaana' || dhivehiFeature.enabled || value === id) as [option, name] (option)}<option value={option}>{name}</option>{/each}
    </Select>
  </label>
{/snippet}

{#snippet swatch(label: string, value: unknown, fallback: string, set: (value: string | null) => void)}
  <div class="field">
    <span>{label}</span>
    <span class="color">
      <ColorInput label={label} value={hex(value) ?? fallback} onchange={event => set(event.currentTarget.value)} />
      <span class="hex">{hex(value) ?? 'Default'}</span>
      {#if hex(value)}
        <IconButton size="sm" label={'Clear ' + label.toLowerCase()} title="Use the default"
          onclick={() => set(null)}><X size={14} strokeWidth={1.75} /></IconButton>
      {/if}
    </span>
  </div>
{/snippet}

{#snippet toggle(key: string, label: string, checked: boolean, set: (value: boolean) => void)}
  <div class="switch-row">
    <span id={`${id}-${key}`}>{label}</span>
    <Switch {label} {checked} aria-labelledby={`${id}-${key}`} onchange={set} />
  </div>
{/snippet}

{#snippet line(label: string, value: unknown, set: (value: string | null) => void)}
  {@const view = borderView(value)}
  <div class="field">
    <span>{label}</span>
    <span class="line">
      <Select label={label + ' style'} value={view.kind} onchange={event => set(borderText({ ...view, kind: event.currentTarget.value }))}>
        <option value="">None</option>
        {#each BORDER_STYLES as kind (kind)}<option value={kind}>{kind[0]!.toUpperCase() + kind.slice(1)}</option>{/each}
      </Select>
      <span class="unit">
        <Input type="number" min={0.25} max={20} step={0.25} label={label + ' width'} value={view.width} disabled={view.kind === ''}
          onchange={event => set(borderText({ ...view, width: event.currentTarget.value }))} />
        <span aria-hidden="true">pt</span>
      </span>
      <ColorInput label={label + ' color'} title="Line color" value={view.color} disabled={view.kind === ''}
        onchange={event => set(borderText({ ...view, color: event.currentTarget.value }))} />
    </span>
  </div>
{/snippet}

{#snippet bandEditor(kind: BandKind, label: string)}
  {@const state = bandState(kind)}
  <section class="block">
    <div class="block-head">
      <h3>{label}</h3>
      {#if variant !== 'default'}
        <div class="seg" role="group" aria-label={label + ' on these pages'}>
          <Button variant="ghost" size="sm" aria-pressed={state === 'same'} title="Use the default pages' text"
            onclick={() => patchBand(kind, null)}>Same</Button>
          <Button variant="ghost" size="sm" aria-pressed={state === 'none'} title="Leave it blank"
            onclick={() => patchBand(kind, 'none')}>None</Button>
          <Button variant="ghost" size="sm" aria-pressed={state === 'custom'} title="Write different text"
            onclick={() => { if (state !== 'custom') patchBand(kind, { center: '' }) }}>Custom</Button>
        </div>
      {/if}
    </div>
    {#if variant === 'default' || state === 'custom'}
      <div class="slots">
        {#each [['start', 'Start'], ['center', 'Center'], ['end', 'End']] as const as [slot, name] (slot)}
          {@const multi = slotMulti(kind, slot)}
          <label class="field">
            <span>{name}</span>
            {#if multi}
              <Textarea rows={3} dir="auto" value={slotValue(kind, slot)}
                onfocus={event => { lastSlot = { kind, slot, multi, el: event.currentTarget } }}
                onchange={event => setSlot(kind, slot, event.currentTarget.value, multi)} />
            {:else}
              <Input type="text" dir="auto" value={slotValue(kind, slot)}
                onfocus={event => { lastSlot = { kind, slot, multi, el: event.currentTarget } }}
                onchange={event => setSlot(kind, slot, event.currentTarget.value, multi)} />
            {/if}
          </label>
        {/each}
      </div>
      {@render toggle(`${kind}-rule`, kind === 'headers' ? 'Rule below' : 'Rule above', obj(band(kind)).rule === true,
        value => patchBand(kind, { rule: value ? true : null }))}
    {:else}
      <p class="note">{state === 'none' ? 'Blank on these pages.' : 'Same as the default pages.'}</p>
    {/if}
  </section>
{/snippet}

{#if open}
  <Modal title="Page & Styles" size="wide" onclose={onClose}>
    <div class="page-styles" dir="ltr" lang="en">
      <div class="tabs" role="tablist" aria-label="Page and styles" tabindex="-1" onkeydown={tabKey}>
        {#each TABS as [name, label] (name)}
          <Button variant="ghost" size="sm" role="tab" id={`${id}-tab-${name}`} aria-selected={tab === name}
            aria-controls={`${id}-panel`} tabindex={tab === name ? 0 : -1} onclick={() => { tab = name }}>{label}</Button>
        {/each}
      </div>

      <div class="panel" role="tabpanel" id={`${id}-panel`} aria-labelledby={`${id}-tab-${tab}`}>
        {#if tab === 'page' || tab === 'type' || tab === 'styles'}
          <StyleProfilePicker value={layout?.profile} {profile} {defaults} styles={rawStyles} {onPatchLayout} />
        {/if}
        {#if tab === 'page'}
          <section class="block">
            <h3>Start from</h3>
            <div class="preset-groups">
              <div class="preset-group">
                <span class="preset-group-label">General</span>
                <div class="presets">
                  {#each GENERAL_PRESETS.filter(([name]) => dhivehiFeature.enabled || !name.endsWith('-dv')) as [name, label] (name)}
                    <Button size="sm" title={'Apply the ' + label + ' layout'} onclick={() => applyPreset(name)}>{label}</Button>
                  {/each}
                </div>
              </div>
              <div class="preset-group">
                <span class="preset-group-label">Academic</span>
                <div class="presets">
                  {#each ACADEMIC_PRESETS.filter(([name]) => dhivehiFeature.enabled || !name.endsWith('-dv')) as [name, label] (name)}
                    <Button size="sm" title={'Apply the ' + label + ' academic layout'} onclick={() => applyPreset(name)}>{label}</Button>
                  {/each}
                </div>
              </div>
            </div>
          </section>

          <section class="block">
            <h3>Paper</h3>
            <div class="grid">
              {@render pick('Size', str(page.size) || base.page.size, SIZES.map(size => [size, size === 'custom' ? 'Custom' : size]),
                value => patchPage(value === 'custom' ? { size: value } : { size: value, width: null, height: null }))}
              {@render pick('Orientation', str(page.orientation) || base.page.orientation, [['portrait', 'Portrait'], ['landscape', 'Landscape']],
                value => patchPage({ orientation: value }))}
              {@render len('Width', page.width, null, 'mm', value => patchPage({ width: value }), page.size !== 'custom')}
              {@render len('Height', page.height, null, 'mm', value => patchPage({ height: value }), page.size !== 'custom')}
              {@render pick('Vertical align', str(page.verticalAlign) || 'top', [['top', 'Top'], ['center', 'Center'], ['bottom', 'Bottom']],
                value => patchPage({ verticalAlign: value === 'top' ? null : value }))}
              {@render swatch('Background', page.background, '#ffffff', value => patchPage({ background: value }))}
            </div>
          </section>

          <section class="block">
            <h3>Margins</h3>
            <div class="grid">
              {#each MARGINS as [key, label] (key)}
                {@render len(label, margins[key], base.page.margins[key] ?? '0mm', 'mm', value => patchPage({ margins: { [key]: value } }))}
              {/each}
            </div>
            {@render toggle('mirror', 'Mirror margins on even pages', page.mirrorMargins === true,
              value => patchPage({ mirrorMargins: value ? true : null }))}
          </section>

          <section class="block">
            <h3>Columns</h3>
            <div class="grid">
              {@render num('Count', columns.count, 1, 1, 4, 1, value => patchPage({ columns: { count: value } }))}
              {@render len('Gap', columns.gap, base.page.columnGap, 'mm', value => patchPage({ columns: { gap: value } }))}
            </div>
            {@render toggle('column-rule', 'Rule between columns', columns.rule === true,
              value => patchPage({ columns: { rule: value ? true : null } }))}
          </section>

          <section class="block">
            <h3>Page border</h3>
            <div class="grid">
              {@render line('Line', pageBorder.line, value => patchPage({ border: value === null ? null : { line: value } }))}
              {#if parseBorder(pageBorder.line)}
                {@render len('Offset', pageBorder.offset, '0mm', 'mm', value => patchPage({ border: { offset: value } }))}
                {@render pick('Pages', str(pageBorder.pages) || 'all', [['all', 'All pages'], ['first', 'First only'], ['notFirst', 'All but first']],
                  value => patchPage({ border: { pages: value === 'all' ? null : value } }))}
              {/if}
            </div>
          </section>

          <section class="block">
            <div class="block-head">
              <h3>Watermark</h3>
              {#if Object.keys(watermark).length}
                <Button variant="ghost" size="sm" class="danger" onclick={() => onPatchLayout({ watermark: null })}><Trash2 size={14} strokeWidth={1.75} />Remove</Button>
              {/if}
            </div>
            {#if str(watermark.image)}
              <p class="note">This document uses an image watermark (<bdi>{str(watermark.image)}</bdi>). Typing text replaces it.</p>
            {/if}
            <div class="grid">
              <label class="field span">
                <span>Text</span>
                <Input type="text" dir="auto" maxlength={200} value={str(watermark.text)} placeholder="DRAFT"
                  onchange={event => onPatchLayout({ watermark: event.currentTarget.value.trim() === '' ? null : { text: event.currentTarget.value.trim(), image: null, width: null } })} />
              </label>
              {#if str(watermark.text)}
                {@render swatch('Color', watermark.color, '#888888', value => onPatchLayout({ watermark: { color: value } }))}
                {@render num('Opacity', watermark.opacity, 0.15, 0, 1, 0.05, value => onPatchLayout({ watermark: { opacity: value } }))}
                {@render num('Angle', watermark.angle, -35, -90, 90, 5, value => onPatchLayout({ watermark: { angle: value === null ? null : Math.round(value) } }))}
                {@render len('Size', watermark.size, '96pt', 'pt', value => onPatchLayout({ watermark: { size: value } }))}
              {/if}
            </div>
          </section>

        {:else if tab === 'type'}
          <section class="block">
            <h3>Fonts</h3>
            <div class="grid two">
              <div class="field">
                <span>English font</span>
                <FontPicker label="English font" value={str(typeOwn.enFont)} {fonts} loading={fontsLoading} filter="latin"
                  automaticLabel={typeBase.enFont ? `Automatic (${str(typeBase.enFont)})` : 'Automatic'}
                  onopen={onOpenFonts} onchange={value => patchDefaults(buildFontPatch({ ...defaults, ...rawNormal }, 'english', value))} />
              </div>
              {#if dhivehiFeature.enabled}
                <div class="field">
                  <span>Dhivehi font</span>
                  <FontPicker label="Dhivehi font" value={str(typeOwn.dvFont)} {fonts} loading={fontsLoading} filter="thaana"
                    automaticLabel={typeBase.dvFont ? `Automatic (${str(typeBase.dvFont)})` : 'Automatic'}
                    onopen={onOpenFonts} onchange={value => patchDefaults(buildFontPatch({ ...defaults, ...rawNormal }, 'dhivehi', value))} />
                </div>
              {/if}
            </div>
            <div class="sample" style:background={paper}>
              <p dir="auto" style={sample('Normal', 22)}>The quick brown fox jumps over the lazy dog.</p>
              {#if dhivehiFeature.enabled}
                <p dir="auto" style={sample('Normal', 22, true)}>ދިވެހި ބަހުން ލިޔެފައިވާ ލިޔުމެއްގެ ނަމޫނާއެއް.</p>
              {/if}
            </div>
          </section>

          <section class="block">
            <h3>Size and spacing</h3>
            <div class="grid">
              {@render len('English size', typeOwn.size, typeBase.size, 'pt', value => patchDefaults({ size: value }))}
              {#if dhivehiFeature.enabled}
                {@render len('Dhivehi size', typeOwn.dvSize, type.size ?? typeBase.dvSize ?? typeBase.size, 'pt', value => patchDefaults({ dvSize: value, dhivehiSize: null }))}
              {/if}
              {@render num('English line height', typeOwn.lineHeight, typeBase.lineHeight, 0.5, 5, 0.05, value => patchDefaults({ lineHeight: value }))}
              {#if dhivehiFeature.enabled}
                {@render num('Dhivehi line height', typeOwn.dvLineHeight, type.lineHeight ?? typeBase.dvLineHeight ?? typeBase.lineHeight, 0.5, 5, 0.05,
                  value => patchDefaults({ dvLineHeight: value, dhivehiLineHeight: null }))}
              {/if}
              {@render len('Space before', typeOwn.spaceBefore, typeBase.spaceBefore ?? '0pt', 'pt', value => patchDefaults({ spaceBefore: value }))}
              {@render len('Space after', typeOwn.spaceAfter, typeBase.spaceAfter, 'pt', value => patchDefaults({ spaceAfter: value }))}
              {@render len('Tab width', typeOwn.tabWidth, typeBase.tabWidth ?? base.defaults.tabWidth, 'mm', value => patchDefaults({ tabWidth: value }))}
              {@render swatch('Text color', typeOwn.color, hex(typeBase.color) ?? '#111111', value => patchDefaults({ color: value }))}
              {@render pick('Digits', str(typeOwn.digits) || str(typeBase.digits) || base.defaults.digits || 'latin', [['latin', 'Latin (1 2 3)'], ['arabic-indic', 'Arabic-Indic (١ ٢ ٣)']],
                value => patchDefaults({ digits: value }))}
            </div>
          </section>

        {:else if tab === 'styles'}
          <div class="styles">
            <div class="style-side">
              <ul class="style-list" aria-label="Styles">
                {#each styleNames as name (name)}
                  <li>
                    <Button variant="plain" class="style-row" aria-pressed={current === name} onclick={() => { selected = name }}>
                      <span class="style-name">
                        <bdi>{name}</bdi>
                        {#if !isBuiltin(name)}<span class="tag">Custom</span>{:else if name === 'Normal' ? isNormalEdited(defaults, rawStyles) : hasStyleOverrides(rawStyles[name])}<span class="tag">Edited</span>{/if}
                      </span>
                      <span class="style-sample" dir="auto" style={sample(name, 17)} style:background={paper}>{dhivehiFeature.enabled ? 'English ދިވެހި' : 'Sample'}</span>
                    </Button>
                  </li>
                {/each}
              </ul>
              <form class="new-style" onsubmit={createStyle}>
                <Input type="text" dir="auto" maxlength={64} label="New style name" placeholder="New style name" bind:value={newStyle}
                  aria-invalid={newStyle.trim() !== '' && !newStyleOk} title="Letters, numbers, - and _" />
                <IconButton variant="secondary" size="sm" type="submit" disabled={!newStyleOk} label="Add style"><Plus size={15} strokeWidth={1.75} /></IconButton>
              </form>
            </div>

            <section class="block style-editor" aria-label={current + ' style'}>
              <div class="block-head">
                <h3><bdi>{current}</bdi></h3>
                {#if custom && !fromProfile}
                  <Button variant="ghost" size="sm" class="danger" onclick={removeStyle}><Trash2 size={14} strokeWidth={1.75} />Delete</Button>
                {:else if edited}
                  <Button variant="ghost" size="sm" title="Reset document overrides" onclick={removeStyle}><RotateCcw size={14} strokeWidth={1.75} />Reset</Button>
                {/if}
              </div>
              <div class="sample" style:background={paper}>
                <p dir="auto" style={sample(current, 26)}>English sample text</p>
                {#if dhivehiFeature.enabled}
                  <p dir="auto" style={sample(current, 26, true)}>ދިވެހި ނަމޫނާ ލިޔުން</p>
                {/if}
              </div>
              <div class="grid two style-details">
                {#if custom}
                  {@render pick('Kind', styleKind, [['paragraph', 'Paragraph'], ['character', 'Character'], ['table', 'Table']],
                    value => patchStyle({ type: value === 'paragraph' ? null : value }))}
                {/if}
                {#if current !== 'Normal'}
                  {@render pick('Based on', str(own.basedOn), [[ '', str(styleBase.basedOn) ? `Inherit (${str(styleBase.basedOn)})` : 'Normal (default)' ], ...styleNames.filter(name => name !== current).map(name => [name, name] as [string, string])],
                    value => patchStyle({ basedOn: value || null }))}
                {/if}
                {#if styleKind === 'paragraph'}
                  {@render pick('Next style', str(own.next), [[ '', str(styleBase.next) ? `Inherit (${str(styleBase.next)})` : 'Same style' ], ...styleNames.map(name => [name, name] as [string, string])],
                    value => patchStyle({ next: value || null }))}
                {/if}
              </div>
              <div class="grid two">
                <div class="field">
                  <span>English font</span>
                  <FontPicker label="English font" value={str(own.enFont)} {fonts} loading={fontsLoading} filter="latin"
                    automaticLabel={inherited.enFont ? `Inherit (${str(inherited.enFont)})` : 'Inherit'}
                    onopen={onOpenFonts} onchange={value => patchStyle(buildFontPatch(current === 'Normal' ? { ...defaults, ...rawNormal } : obj(rawStyles[current]), 'english', value))} />
                </div>
                {#if dhivehiFeature.enabled}
                  <div class="field">
                    <span>Dhivehi font</span>
                    <FontPicker label="Dhivehi font" value={str(own.dvFont)} {fonts} loading={fontsLoading} filter="thaana"
                      automaticLabel={inherited.dvFont ? `Inherit (${str(inherited.dvFont)})` : 'Inherit'}
                      onopen={onOpenFonts} onchange={value => patchStyle(buildFontPatch(current === 'Normal' ? { ...defaults, ...rawNormal } : obj(rawStyles[current]), 'dhivehi', value))} />
                  </div>
                {/if}
                {@render len('English size', own.size, inherited.size, 'pt', value => patchStyle({ size: value }))}
                {#if dhivehiFeature.enabled}
                  {@render len('Dhivehi size', own.dvSize, own.size ?? inherited.dvSize ?? inherited.size, 'pt', value => patchStyle({ dvSize: value, dhivehiSize: null }))}
                {/if}
                {@render pick('Weight', own.bold === true ? '700' : str(own.weight), [
                  ['', (inherited.bold === true || inherited.weight) ? `Inherit (${weightLabel(inherited.bold === true ? true : inherited.weight)})` : 'Inherit'],
                  ...WEIGHTS,
                ], value => patchStyle({ weight: value === '' ? null : Number(value), bold: null }))}
                {@render swatch('Color', own.color, hex(inherited.color) ?? '#111111', value => patchStyle({ color: value }))}
                {#if styleKind === 'paragraph'}
                  {@render pick('Align', str(own.align), [
                    ['', inherited.align ? `Inherit (${alignLabel(inherited.align)})` : 'Inherit'],
                    ['start', 'Start'], ['center', 'Center'], ['end', 'End'], ['justify', 'Justify'],
                  ], value => patchStyle({ align: value || null }))}
                  {@render num('English line height', own.lineHeight, inherited.lineHeight, 0.5, 5, 0.05, value => patchStyle({ lineHeight: value }))}
                  {#if dhivehiFeature.enabled}
                    {@render num('Dhivehi line height', own.dvLineHeight, own.lineHeight ?? inherited.dvLineHeight ?? inherited.lineHeight, 0.5, 5, 0.05,
                      value => patchStyle({ dvLineHeight: value, dhivehiLineHeight: null }))}
                  {/if}
                  {@render len('Space before', own.spaceBefore, inherited.spaceBefore, 'pt', value => patchStyle({ spaceBefore: value }))}
                  {@render len('Space after', own.spaceAfter, inherited.spaceAfter, 'pt', value => patchStyle({ spaceAfter: value }))}
                  {@render line('Border', own.border, value => patchStyle({ border: value }))}
                {/if}
              </div>
            </section>
          </div>

        {:else if tab === 'header'}
          <div class="block-head">
            <div class="seg" role="group" aria-label="Pages">
              {#each [['default', 'Default'], ['first', 'First page'], ['even', 'Even pages']] as const as [name, label] (name)}
                <Button variant="ghost" size="sm" aria-pressed={variant === name} onclick={() => { variant = name; lastSlot = null }}>{label}</Button>
              {/each}
            </div>
          </div>
          {@render bandEditor('headers', 'Header')}
          {@render bandEditor('footers', 'Footer')}
          <section class="block">
            <h3>Insert field</h3>
            <div class="presets">
              {#each FIELDS.filter(field => dhivehiFeature.enabled || field !== '{date:dv}') as field (field)}
                <Button size="sm" class="field-chip" disabled={!lastSlot} title={lastSlot ? 'Insert ' + field : 'Click a slot first'}
                  onpointerdown={event => event.preventDefault()} onclick={() => insertField(field)}>{field}</Button>
              {/each}
            </div>
            <p class="note">Start, center and end follow the document direction.</p>
          </section>

        {:else}
          <section class="block">
            <h3>Headings</h3>
            {@render toggle('heading-numbers', 'Number headings', headings.enabled === true,
              value => patchNumbering({ headings: { enabled: value ? true : null } }))}
            <Disclosure open={headings.enabled === true} gap="9px">
              <div class="grid">
                {@render pick('Format', str(headings.format) || 'decimal', FORMATS, value => patchNumbering({ headings: { format: value } }))}
              </div>
              <div class="levels">
                {#each levels as pattern, index (index)}
                  <label class="field">
                    <span>Level {index + 1}</span>
                    <Input type="text" dir="ltr" maxlength={40} value={pattern}
                      onchange={event => patchNumbering({ headings: { levels: levels.map((item, i) => i === index ? event.currentTarget.value : item) } })} />
                  </label>
                {/each}
              </div>
              <div class="presets">
                <Button variant="ghost" size="sm" disabled={levels.length >= 9}
                  onclick={() => patchNumbering({ headings: { levels: [...levels, Array.from({ length: levels.length + 1 }, (_, i) => '%' + (i + 1)).join('.')] } })}>
                  <Plus size={14} strokeWidth={1.75} />Add level</Button>
                <Button variant="ghost" size="sm" disabled={levels.length <= 1}
                  onclick={() => patchNumbering({ headings: { levels: levels.slice(0, -1) } })}><Trash2 size={14} strokeWidth={1.75} />Remove last</Button>
              </div>
              <p class="note"><code>%1</code> is the level 1 number, <code>%2</code> the level 2 number, and so on.</p>
            </Disclosure>
          </section>

          <section class="block">
            <h3>Page numbers</h3>
            <div class="grid">
              {@render num('Start at', pageNumbers.start, 1, 0, 10000, 1, value => patchNumbering({ pages: { start: value === null ? null : Math.round(value) } }))}
              {@render pick('Format', str(pageNumbers.format) || 'decimal', FORMATS, value => patchNumbering({ pages: { format: value } }))}
            </div>
          </section>

          <section class="block">
            <h3>Captions</h3>
            <div class="grid two">
              {#each [['figure', 'Figure'], ['table', 'Table']] as const as [kind, label] (kind)}
                <label class="field">
                  <span>{label}</span>
                  <Input type="text" dir="auto" maxlength={60} value={str(captions[kind])} placeholder={base.captions[kind] ?? label + ' {n}'}
                    onchange={event => patchNumbering({ captions: { [kind]: event.currentTarget.value.trim() || null } })} />
                </label>
              {/each}
            </div>
          </section>

          <section class="block">
            <h3>Notes</h3>
            <div class="grid">
              {@render pick('Footnotes', str(notes.footnoteFormat) || 'decimal', FORMATS, value => onPatchLayout({ notes: { footnoteFormat: value } }))}
              {@render pick('Endnotes', str(notes.endnoteFormat) || 'lower-roman', FORMATS, value => onPatchLayout({ notes: { endnoteFormat: value } }))}
              {@render pick('Restart', str(notes.restart) || 'never', [['never', 'Never'], ['page', 'Each page'], ['section', 'Each section']],
                value => onPatchLayout({ notes: { restart: value } }))}
            </div>
          </section>
        {/if}
      </div>
    </div>
  </Modal>
{/if}

<style>
  .page-styles { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; align-content: start; min-inline-size: 0; }

  .tabs {
    position: sticky;
    inset-block-start: -4px;
    z-index: var(--z-sticky);
    display: flex;
    gap: 2px;
    margin-inline: -20px;
    padding: 6px 20px;
    overflow-x: auto;
    background: var(--chrome);
    border-block-start: 1px solid var(--line);
    border-block-end: 1px solid var(--line);
  }
  .tabs :global(button) { flex: none; color: var(--muted); }
  .tabs :global(button[aria-selected='true']) { background: var(--elevated); color: var(--ink); box-shadow: var(--raise-1); }

  .panel { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; align-content: start; min-inline-size: 0; }
  .block {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    min-inline-size: 0;
    gap: 9px;
    padding: 12px 14px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
    container: fields / inline-size;
  }
  .block-head { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; min-block-size: var(--h-compact); }
  h3 { overflow-wrap: anywhere; margin: 0; font-size: var(--fs-13); font-weight: 600; color: var(--ink); }
  .note { margin: 0; color: var(--muted); font-size: var(--fs-13); }
  .note code { font-family: var(--mono-font); font-size: var(--fs-12); }

  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 150px), 1fr)); gap: 12px; align-items: end; }
  .grid.two { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .field { display: grid; gap: 4px; min-inline-size: 0; color: var(--muted); font-size: var(--fs-13); font-weight: 500; }
  .field.span, .style-details > .field:last-child:nth-child(odd) { grid-column: 1 / -1; }
  .field :global(:is(input[type='number'], input[type='text'], select, textarea)) {
    inline-size: 100%;
    color: var(--ink);
    border-color: var(--line);
    font-size: var(--fs-13);
    font-weight: 400;
    font-variant-numeric: tabular-nums;
  }
  .field :global(:is(input, select, textarea)):focus-visible { border-color: var(--field-line); background-color: var(--paper); }
  .field > :global(.font-picker) { inline-size: 100%; }
  .unit { position: relative; display: flex; align-items: center; min-inline-size: 0; }
  .unit :global(input) { padding-inline-end: 30px; }
  .unit > span { position: absolute; inset-inline-end: 10px; color: var(--quiet); font-size: var(--fs-12); pointer-events: none; }

  .field :global(input[type='color']) {
    flex: none;
    inline-size: 36px;
    block-size: var(--h-control);
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: none;
  }
  .color { display: flex; align-items: center; gap: 8px; min-block-size: var(--h-control); }
  .hex { flex: 1; min-inline-size: 0; color: var(--ink); font-family: var(--mono-font); font-size: var(--fs-12); font-weight: 400; }
  .line { display: grid; grid-template-columns: minmax(0, 1fr) 84px auto; align-items: center; gap: 6px; }
  @container fields (min-width: 312px) {
    .grid:not(.two) > .field:has(.line) { grid-column: span 2; }
  }
  @container fields (max-width: 433px) {
    .grid.two { grid-template-columns: minmax(0, 1fr); }
  }

  .switch-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-block-size: var(--h-compact); font-size: var(--fs-control); }
  .preset-groups { display: flex; flex-direction: column; gap: 10px; }
  .preset-group { display: flex; flex-direction: column; gap: 5px; }
  .preset-group-label { color: var(--muted); font-size: var(--fs-11); font-weight: 600; text-transform: uppercase; letter-spacing: 0.03em; }
  .presets { display: flex; flex-wrap: wrap; gap: 6px; }
  .presets :global(.field-chip) { font-family: var(--mono-font); font-size: var(--fs-12); }

  .seg { display: inline-flex; gap: 2px; padding: 2px; max-inline-size: 100%; overflow-x: auto; border-radius: var(--r-control); background: var(--surface); }
  .seg :global(button[aria-pressed="true"]) { background: var(--elevated); color: var(--ink); box-shadow: var(--raise-1); }
  .seg :global(button) { flex: none; border-radius: var(--r-chip); font-size: var(--fs-12); }

  .sample { display: grid; gap: 4px; padding: 12px 14px; border-radius: var(--r-control); box-shadow: var(--paper-shadow); user-select: text; }
  .sample p { margin: 0; line-height: 1.5; overflow-wrap: anywhere; }

  .styles { display: grid; grid-template-columns: 218px minmax(0, 1fr); gap: 14px; align-items: start; }
  .style-side { display: grid; gap: 8px; min-inline-size: 0; }
  .style-list {
    display: flex;
    flex-direction: column;
    gap: var(--ui-row-gap);
    max-block-size: 354px;
    margin: 0;
    padding: 4px;
    overflow-y: auto;
    list-style: none;
    border-radius: var(--r-card);
    background: var(--chrome);
    box-shadow: var(--raise-edge);
  }
  .style-list li { flex: none; }
  .style-list :global(.style-row:hover) { background: var(--hover); }
  .style-list :global(.style-row) {
    border-radius: var(--r-control);
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 3px;
    inline-size: 100%;
    padding: 6px 8px;
    background: transparent;
    text-align: start;
    white-space: normal;
  }
  .style-name { display: flex; overflow-wrap: anywhere; align-items: center; justify-content: space-between; gap: 6px; font-size: var(--fs-12); color: var(--muted); }
  .style-list :global(.style-row[aria-pressed='true']) { background: var(--selection); }
  :global(.style-row[aria-pressed='true']) .style-name { color: var(--accent); }
  .tag { color: var(--quiet); font-size: var(--fs-11); font-weight: 400; }
  .style-sample {
    display: block;
    padding: 2px 6px;
    border-radius: var(--r-chip);
    line-height: 1.5;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-align: start;
  }
  .new-style { display: flex; gap: 6px; }
  .new-style :global(input) { flex: 1; min-inline-size: 0; min-block-size: var(--h-compact); font-size: var(--fs-13); }

  .slots { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; align-items: start; }
  .levels { display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); gap: 12px; }
  .levels :global(input) { font-family: var(--mono-font); }

  @media (max-width: 720px) {
    .styles { grid-template-columns: minmax(0, 1fr); }
    .style-list { max-block-size: 200px; }
    .slots { grid-template-columns: minmax(0, 1fr); }
  }
</style>
