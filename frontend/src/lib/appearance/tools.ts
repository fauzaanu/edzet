import { tick } from 'svelte'
import { appearanceSearchText } from './tokens'
import { defaultAccent } from '../accent'
import { validFontName } from '../editor/fonts.svelte'
import { settings, type Preferences } from '../stores/settings.svelte'
import { openAppearance } from '../studioView'
import {
  appearance,
  DEFAULT_ICON_VARIANT,
  ICON_VARIANTS,
  isIconVariant,
  loadAppearanceCatalog,
  validate,
  type IconVariant,
} from './index.svelte'

type Request = {
  action: 'get' | 'update' | 'reset'
  query?: string
  offset?: number
  limit?: number
  background?: boolean
  keys?: string[]
  all?: boolean
  values?: Record<string, unknown>
}
const basics = [
  { id: 'theme', label: 'Theme', defaultValue: 'light', options: ['light', 'dark', 'system'] },
  { id: 'iconVariant', label: 'Icon style', defaultValue: DEFAULT_ICON_VARIANT, options: ICON_VARIANTS.map(v => v.id) },
  { id: 'accentColor', label: 'Accent color (#RRGGBB)', defaultValue: defaultAccent },
  { id: 'activeProjectColor', label: 'Active project card color (#RRGGBB)', defaultValue: '' },
  { id: 'inactiveProjectColor', label: 'Inactive project card color (#RRGGBB)', defaultValue: '' },
  { id: 'uiFontFamily', label: 'Interface font family', defaultValue: 'system-ui' },
  { id: 'englishFontFamily', label: 'English writing font family', defaultValue: '' },
  { id: 'dhivehiFontFamily', label: 'Dhivehi writing font family', defaultValue: '' },
  { id: 'fontSize', label: 'Writing font size', defaultValue: 20, min: 12, max: 48, step: 1, unit: 'px' },
  { id: 'lineHeight', label: 'Writing line height', defaultValue: 1.85, min: 1, max: 3, step: 0.05 },
] as const
function catalog() {
  return [...basics.map(item => ({ ...item, group: 'General' })), ...appearance.controls]
}

function describe(control: ReturnType<typeof catalog>[number]) {
  const { id, defaultValue } = control
  if (id === 'iconVariant') {
    const value = appearance.iconVariant
    return { ...control, value, modified: value !== defaultValue }
  }
  const general = control.group === 'General'
  const value = general ? settings.appearance[id as keyof Preferences] : appearance.value(id)
  return { ...control, value, modified: general ? value !== defaultValue : appearance.modified(id) }
}

export async function handleAppearance(request: Request) {
  await loadAppearanceCatalog()
  const { action, background, keys = [], values = {}, query = '', offset = 0, limit = 40 } = request
  const controls = catalog()
  if (action === 'get') {
    const words = query.toLowerCase().trim().split(/[\s-]+/).filter(Boolean)
    const matches = controls.filter(c => {
      const text = appearanceSearchText(c)
      return words.every(word => text.includes(word))
    })
    const page = matches.slice(offset, offset + limit)
    if (!background) await openAppearance(page[0]?.id)
    return { total: matches.length, offset, controls: page.map(describe) }
  }

  const byId = new Map(controls.map(c => [c.id, c]))
  const ids = request.all ? controls.filter(c => describe(c).modified).map(c => c.id)
    : action === 'reset' ? keys : Object.keys(values)
  const preferences: Partial<Preferences> = {}
  const sizes = new Map<string, number>()
  let nextIconVariant: IconVariant | undefined
  // Validate the entire request before changing either storage layer.
  for (const id of ids) {
    const c = byId.get(id)
    if (!c) throw Error('Unknown appearance control: ' + id)
    const value = action === 'reset' ? c.defaultValue : values[id]
    if (id === 'iconVariant') {
      if (!isIconVariant(value)) throw Error('Invalid value for ' + id)
      nextIconVariant = value
      continue
    }
    if (c.group !== 'General') {
      validate(id, value)
      sizes.set(id, value)
      continue
    }
    const valid = 'min' in c ? typeof value === 'number' && value >= c.min && value <= c.max
      : typeof value === 'string' && (id === 'theme' ? ['light', 'dark', 'system'].includes(value)
        : id === 'accentColor' ? /^#[0-9a-f]{6}$/i.test(value)
        : id === 'activeProjectColor' || id === 'inactiveProjectColor' ? value === '' || /^#[0-9a-f]{6}$/i.test(value)
        : validFontName(value) || (id !== 'uiFontFamily' && value === ''))
    if (!valid) throw Error('Invalid value for ' + id)
    Object.assign(preferences, { [id]: value })
  }
  if (!background) await openAppearance(ids[0])
  if (Object.keys(preferences).length && !await settings.save(preferences)) {
    throw Error('Could not save appearance preferences. Refresh and try again.')
  }
  if (nextIconVariant !== undefined) appearance.setIconVariant(nextIconVariant)
  if (request.all) appearance.reset()
  else for (const [id, value] of sizes) {
    if (action === 'reset') appearance.reset(id)
    else appearance.set(id, value)
  }
  await tick()
  return { count: ids.length, controls: ids.slice(0, 100).map(id => describe(byId.get(id)!)) }
}
