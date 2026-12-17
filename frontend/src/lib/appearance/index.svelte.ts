import generated from './generated'
import { layoutControls, legacyLayoutValues } from './layout'

export type Control = typeof layoutControls[number]
const initial = [...layoutControls, ...generated]
let controls = $state.raw(initial)
const byId = new Map(initial.map(control => [control.id, control]))
const storage = 'edzet.appearance.v1'
let overrides = $state<Record<string, number>>({})
const dormant = new Map<string, number>()

export function validate(id: string, value: unknown): asserts value is number {
  const control = byId.get(id)
  if (!control) throw Error('Unknown appearance control: ' + id)
  if (typeof value !== 'number' || !Number.isFinite(value) || value < control.min || value > control.max) {
    throw Error(id + ' must be between ' + control.min + ' and ' + control.max)
  }
}

// Emit only modified element scales. At defaults there is no extra CSS
// rule competing with responsive declarations or document formatting.
const scales = new Map<string, number>()
let sheet: HTMLStyleElement | undefined
function setScale(id: string, value?: number) {
  if (!globalThis.document?.head) return
  if (value === undefined) scales.delete(id)
  else scales.set(id, value)
  if (!sheet) {
    sheet = document.createElement('style')
    sheet.media = 'screen'
    document.head.append(sheet)
  }
  sheet.textContent = Array.from(scales, ([key, size]) =>
    `[data-edzet-scale="${key}"]{zoom:${size}%}`).join('\n')
}

function apply(id: string, value?: number) {
  if (byId.get(id)?.unit === '%') setScale(id, value)
  const variable = '--appearance-' + id
  if (value === undefined) {
    delete overrides[id]
    globalThis.document?.documentElement?.style.removeProperty(variable)
  } else {
    overrides[id] = value
    globalThis.document?.documentElement?.style.setProperty(variable, value + byId.get(id)!.unit)
  }
}

function save() {
  try { localStorage.setItem(storage, JSON.stringify({ ...Object.fromEntries(dormant), ...overrides })) }
  catch { /* Continue with session preferences when storage is disabled. */ }
}

try {
  const raw = localStorage.getItem(storage)
  for (const [id, value] of Object.entries(raw === null ? legacyLayoutValues() : JSON.parse(raw))) {
    try {
      if (id.startsWith('plugin-dock-') && typeof value === 'number' && Number.isFinite(value)) {
        dormant.set(id, value)
        continue
      }
      validate(id, value)
      apply(id, value)
    } catch { /* A removed control should not discard unrelated preferences. */ }
  }
  if (raw === null) save()
} catch { /* Invalid or unavailable storage leaves the original styles intact. */ }

export function iconSize(id: string, fallback: number) {
  return overrides[id] ?? fallback
}

export const appearance = {
  get controls() { return controls },
  register(control: Control) {
    const { id } = control
    if (!id.startsWith('plugin-dock-') || byId.has(id)) return
    byId.set(id, control)
    controls = [...controls, control]
    const saved = dormant.get(id)
    dormant.delete(id)
    if (saved !== undefined && saved >= control.min && saved <= control.max) apply(id, saved)
  },
  unregister(id: string) {
    if (!id.startsWith('plugin-dock-') || !byId.delete(id)) return
    controls = controls.filter(control => control.id !== id)
    if (overrides[id] !== undefined) dormant.set(id, overrides[id])
    apply(id)
  },
  value(id: string) { return overrides[id] ?? byId.get(id)!.defaultValue },
  modified(id: string) { return overrides[id] !== undefined },
  set(id: string, value: number) {
    validate(id, value)
    apply(id, value)
    save()
  },
  reset(id?: string) {
    if (!id) dormant.clear()
    for (const key of id ? [id] : Object.keys(overrides)) apply(key)
    save()
  },
}
