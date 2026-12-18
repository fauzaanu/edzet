import { layoutControls, legacyLayoutValues } from './layout'

export type Control = typeof layoutControls[number]
const layoutIds = new Set(layoutControls.map(control => control.id))
let controls = $state.raw<Control[]>([...layoutControls])
const byId = new Map<string, Control>(layoutControls.map(control => [control.id, control]))
const storage = 'edzet.appearance.v1'
const unitsStorage = 'edzet.appearance.units.v1'
let overrides = $state<Record<string, number>>({})
const dormant = new Map<string, number>()
const customUnits = new Map<string, string>()
const pendingValidation = new Set<string>()
let catalogLoaded = false
let catalogPromise: Promise<Control[]> | undefined
let needsCatalogSync = false

function inferUnit(id: string): string {
  if (/-scale(?:-\d+)?$/.test(id)) return '%'
  if (/-icon-size(?:-\d+)?$/.test(id)) return 'px'
  if (/-(?:font-weight|line-height)(?:-\d+)?$/.test(id)) return ''
  return 'px'
}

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

function unitFor(id: string): string {
  return byId.get(id)?.unit ?? customUnits.get(id) ?? inferUnit(id)
}

function apply(id: string, value?: number, explicitUnit?: string) {
  const unit = explicitUnit ?? unitFor(id)
  if (unit === '%') setScale(id, value)
  const variable = '--appearance-' + id
  if (value === undefined) {
    delete overrides[id]
    customUnits.delete(id)
    pendingValidation.delete(id)
    globalThis.document?.documentElement?.style.removeProperty(variable)
  } else {
    overrides[id] = value
    if (!layoutIds.has(id) && !id.startsWith('plugin-dock-')) customUnits.set(id, unit)
    globalThis.document?.documentElement?.style.setProperty(variable, value + unit)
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
    if (customUnits.size > 0) {
      localStorage.setItem(unitsStorage, JSON.stringify(Object.fromEntries(customUnits)))
    } else {
      localStorage.removeItem(unitsStorage)
    }
  } catch { /* Continue with session preferences when storage is disabled. */ }
}

function scheduleSave() {
  if (saveTimer !== undefined) clearTimeout(saveTimer)
  saveTimer = setTimeout(save, 250)
}

function hydrateCatalog(generated: Control[]) {
  if (catalogLoaded) return
  catalogLoaded = true
  const added: Control[] = []
  for (const control of generated) {
    if (byId.has(control.id)) continue
    byId.set(control.id, control)
    added.push(control)
  }
  if (added.length) controls = [...controls, ...added]

  let changed = false
  for (const id of [...pendingValidation]) {
    pendingValidation.delete(id)
    const value = overrides[id]
    if (value === undefined) continue
    const control = byId.get(id)
    if (!control || value < control.min || value > control.max) {
      const prevUnit = customUnits.get(id) ?? inferUnit(id)
      apply(id, undefined, prevUnit)
      changed = true
      continue
    }
    const prevUnit = customUnits.get(id)
    if (prevUnit !== control.unit) {
      if (prevUnit === '%') setScale(id)
      apply(id, value, control.unit)
      changed = true
    }
  }
  if (changed || needsCatalogSync) {
    needsCatalogSync = false
    save()
  }
}

export function loadAppearanceCatalog(): Promise<Control[]> {
  if (catalogLoaded) return Promise.resolve(controls)
  catalogPromise ??= import('./generated').then(module => {
    hydrateCatalog(module.default)
    return controls
  }, cause => {
    catalogPromise = undefined
    throw cause
  })
  return catalogPromise
}

// Restore saved overrides synchronously before first paint without loading the
// full generated catalog unless a legacy non-layout override lacks unit info.
try {
  let savedUnits: Record<string, unknown> = {}
  try {
    const rawUnits = localStorage.getItem(unitsStorage)
    if (rawUnits) {
      const parsed = JSON.parse(rawUnits)
      if (parsed && typeof parsed === 'object') savedUnits = parsed
    }
  } catch { /* Unit metadata is optional; inferred units cover migration. */ }

  const raw = localStorage.getItem(storage)
  for (const [id, value] of Object.entries(raw === null ? legacyLayoutValues() : JSON.parse(raw))) {
    try {
      if (typeof value !== 'number' || !Number.isFinite(value)) continue
      if (id.startsWith('plugin-dock-')) {
        dormant.set(id, value)
        continue
      }
      if (byId.has(id)) {
        validate(id, value)
        apply(id, value)
        continue
      }
      const savedUnit = typeof savedUnits[id] === 'string' ? savedUnits[id] : undefined
      const unit = savedUnit ?? inferUnit(id)
      pendingValidation.add(id)
      apply(id, value, unit)
      if (savedUnit === undefined) needsCatalogSync = true
    } catch { /* A removed control should not discard unrelated preferences. */ }
  }
  if (raw === null) save()
  else if (needsCatalogSync && !import.meta.env.SSR) void loadAppearanceCatalog().catch(() => undefined)
} catch { /* Invalid or unavailable storage leaves the original styles intact. */ }

// Server-side tests inspect `appearance.controls` synchronously after import;
// client production builds statically eliminate this branch so `generated.ts`
// stays in its own lazy chunk.
if (import.meta.env.SSR) {
  await loadAppearanceCatalog()
}

export function iconSize(id: string, fallback: number) {
  return overrides[id] ?? fallback
}

export const appearance = {
  get controls() { return controls },
  get catalogLoaded() { return catalogLoaded },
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
    if (!id) dormant.clear()
    for (const key of id ? [id] : Object.keys(overrides)) apply(key)
    save()
  },
}
