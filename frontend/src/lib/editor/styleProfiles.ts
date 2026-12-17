import { builtinProfile, profileFor, validName, type StyleProfile } from '../docmodel'
import { isPlainObject } from '../docmodel/attrs'

type Raw = Record<string, unknown>
const key = 'edzet.document.profiles.v1'

export function isProfile(value: unknown): value is StyleProfile {
  return isPlainObject(value)
    && typeof value.id === 'string' && validName(value.id)
    && typeof value.name === 'string' && !!value.name.trim() && [...value.name].length <= 128
    && isPlainObject(value.defaults) && isPlainObject(value.styles) && Object.values(value.styles).every(isPlainObject)
}

export function documentProfile(value: unknown, direction: string, body: string) {
  if (isProfile(value)) return value
  return builtinProfile(value === 'english' || value === 'dhivehi' ? value : profileFor(direction, body))
}

/** Normalize script aliases before layering document overrides over a profile. */
export function styleProperties(value: unknown): Raw {
  if (!isPlainObject(value)) return {}
  const { font, dhivehiFont, englishFont, dhivehiSize, dhivehiLineHeight, ...out } = value
  const pair = isPlainObject(font) ? font : {}
  const dv = out.dvFont ?? pair.dhivehi ?? dhivehiFont ?? font
  const en = out.enFont ?? pair.english ?? englishFont ?? font
  if (typeof dv === 'string') out.dvFont = dv
  if (typeof en === 'string') out.enFont = en
  if (dhivehiSize !== undefined) out.dvSize ??= dhivehiSize
  if (dhivehiLineHeight !== undefined) out.dvLineHeight ??= dhivehiLineHeight
  return out
}

/** Capture only typography. Page setup and direct block formatting stay in their original scopes. */
export function captureProfile(id: string, name: string, base: StyleProfile, defaults: Raw, styles: Raw): StyleProfile {
  const names = new Set([...Object.keys(base.styles), ...Object.keys(styles)])
  const overrides = styleProperties(defaults)
  const inherited = (name: string) => {
    const props = styleProperties(base.styles[name])
    // Document defaults outrank the profile's Normal style. Baking them
    // into a new snapshot must not make the older value win again.
    if (name === 'Normal') for (const key of Object.keys(overrides)) delete props[key]
    return props
  }
  return {
    id, name: name.trim(),
    defaults: { ...styleProperties(base.defaults), ...overrides },
    styles: Object.fromEntries([...names].map(key => [
      key, { ...inherited(key), ...styleProperties(styles[key]) },
    ])),
  }
}

export function readProfiles(): StyleProfile[] {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(key) ?? '[]')
    return Array.isArray(stored) ? stored.filter(isProfile) : []
  } catch { return [] }
}

export function storeProfiles(profiles: StyleProfile[]) {
  localStorage.setItem(key, JSON.stringify(profiles))
}
