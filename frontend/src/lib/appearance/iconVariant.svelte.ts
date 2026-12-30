export type IconVariant = 'bold-duotone' | 'line-duotone' | 'linear' | 'bold'

export const DEFAULT_ICON_VARIANT: IconVariant = 'bold-duotone'

export const ICON_VARIANTS = [
  { id: 'bold-duotone', label: 'Bold Duotone' },
  { id: 'line-duotone', label: 'Line Duotone' },
  { id: 'linear', label: 'Linear' },
  { id: 'bold', label: 'Bold' },
] as const

const STORAGE_KEY = 'edzet.appearance.icon-variant.v1'
const validVariants = new Set<string>(ICON_VARIANTS.map(v => v.id))

export function isIconVariant(value: unknown): value is IconVariant {
  return typeof value === 'string' && validVariants.has(value)
}

function readSavedVariant(): IconVariant {
  try {
    const saved = globalThis.localStorage?.getItem(STORAGE_KEY)
    if (isIconVariant(saved)) return saved
  } catch { /* Continue with default when storage is unavailable. */ }
  return DEFAULT_ICON_VARIANT
}

let current = $state<IconVariant>(readSavedVariant())

if (typeof globalThis.window !== 'undefined' && typeof globalThis.window.addEventListener === 'function') {
  globalThis.window.addEventListener('storage', event => {
    if (event.key !== STORAGE_KEY) return
    current = isIconVariant(event.newValue) ? event.newValue : DEFAULT_ICON_VARIANT
  })
}

export function setIconVariant(next: IconVariant): void {
  if (!isIconVariant(next)) {
    throw Error('Invalid icon variant: ' + String(next))
  }
  current = next
  try {
    globalThis.localStorage?.setItem(STORAGE_KEY, next)
  } catch { /* Keep the choice for this session when storage is disabled. */ }
}

export function resetIconVariant(): void {
  setIconVariant(DEFAULT_ICON_VARIANT)
}

export const iconVariantState = {
  get value(): IconVariant { return current },
  set value(next: IconVariant) { setIconVariant(next) },
}
