import {
  DEFAULT_ICON_VARIANT,
  ICON_VARIANTS,
  iconVariantState,
  isIconVariant,
  resetIconVariant,
  setIconVariant,
  type IconVariant,
} from './iconVariant.svelte'
import { layoutControls, legacyLayoutValues } from './layout'
import {
  semanticCssProperties,
  semanticCssValues,
  semanticTokens,
  type AppearanceControl,
} from './tokens'

export { DEFAULT_ICON_VARIANT, ICON_VARIANTS, isIconVariant, setIconVariant, type IconVariant }
export type Control = AppearanceControl

const builtInControls: Control[] = [...semanticTokens, ...layoutControls]
let controls = $state.raw<Control[]>([...builtInControls])
const byId = new Map<string, Control>(builtInControls.map(control => [control.id, control]))
const storage = 'edzet.appearance.v1'
const legacyUnitsStorage = 'edzet.appearance.units.v1'
let overrides = $state<Record<string, number>>({})
const dormant = new Map<string, number>()

export function validate(id: string, value: unknown): asserts value is number {
  const control = byId.get(id)
  if (!control) throw Error('Unknown appearance control: ' + id)
  if (typeof value !== 'number' || !Number.isFinite(value) || value < control.min || value > control.max) {
    throw Error(id + ' must be between ' + control.min + ' and ' + control.max)
  }
}

function apply(id: string, value?: number) {
  const rootStyle = globalThis.document?.documentElement?.style
  const variable = '--appearance-' + id
  if (value === undefined) {
    delete overrides[id]
    rootStyle?.removeProperty(variable)
    for (const prop of semanticCssProperties(id)) {
      rootStyle?.removeProperty(prop)
    }
    return
  }
  const unit = byId.get(id)?.unit ?? 'px'
  overrides[id] = value
  rootStyle?.setProperty(variable, value + unit)
  for (const [prop, cssValue] of Object.entries(semanticCssValues(id, value))) {
    rootStyle?.setProperty(prop, cssValue)
  }
}

let saveTimer: ReturnType<typeof setTimeout> | undefined
function save() {
  if (saveTimer !== undefined) {
    clearTimeout(saveTimer)
    saveTimer = undefined
  }
  try {
    localStorage.setItem(storage, JSON.stringify({ ...Object.fromEntries(dormant), ...overrides }))
  } catch { /* Continue with session preferences when storage is disabled. */ }
}

function scheduleSave() {
  if (saveTimer !== undefined) clearTimeout(saveTimer)
  saveTimer = setTimeout(save, 250)
}

export function loadAppearanceCatalog(): Promise<Control[]> {
  return Promise.resolve(controls)
}

// Restore saved overrides synchronously before first paint. Stale legacy keys
// from the removed build-time catalog are silently dropped without throwing.
try {
  try {
    if (localStorage.getItem(legacyUnitsStorage) !== null) {
      localStorage.removeItem(legacyUnitsStorage)
    }
  } catch { /* Ignore storage cleanup errors. */ }

  const raw = localStorage.getItem(storage)
  const parsed: unknown = raw === null ? legacyLayoutValues() : JSON.parse(raw)
  let migrated = false
  if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
    for (const [id, value] of Object.entries(parsed)) {
      if (typeof value !== 'number' || !Number.isFinite(value)) {
        migrated = true
        continue
      }
      if (id.startsWith('plugin-dock-')) {
        dormant.set(id, value)
        continue
      }
      if (!byId.has(id)) {
        migrated = true
        continue
      }
      try {
        validate(id, value)
        apply(id, value)
      } catch {
        migrated = true
      }
    }
  } else if (raw !== null) {
    migrated = true
  }
  if (raw === null || migrated) save()
} catch { /* Invalid or unavailable storage leaves the original styles intact. */ }

export const appearance = {
  get controls() { return controls },
  get catalogLoaded() { return true },
  get iconVariant(): IconVariant { return iconVariantState.value },
  set iconVariant(next: IconVariant) { setIconVariant(next) },
  setIconVariant,
  get modifiedControls(): Control[] {
    const list: Control[] = []
    for (const id of Object.keys(overrides)) {
      const control = byId.get(id)
      if (control) list.push(control)
    }
    return list
  },
  loadCatalog: loadAppearanceCatalog,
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
  set(id: string, value: number, options?: { deferSave?: boolean }) {
    validate(id, value)
    apply(id, value)
    if (options?.deferSave) scheduleSave()
    else save()
  },
  flush() {
    if (saveTimer !== undefined) save()
  },
  reset(id?: string) {
    if (!id) {
      dormant.clear()
      resetIconVariant()
    }
    for (const key of id ? [id] : Object.keys(overrides)) apply(key)
    save()
  },
}
