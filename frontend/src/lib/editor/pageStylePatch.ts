// Pure layout-patch helpers for PageStyles & StyleProfilePicker.
// Keeps Type (`layout.defaults`) and Styles -> Normal synchronized without
// leaving shadowed `styles.Normal` keys or empty `{ font: {} }` shells behind.
import { isPlainObject } from '../docmodel/attrs'
import { mergePatch } from '../docmodel/layout'

export type Raw = Record<string, unknown>

const STYLE_META_KEYS = new Set(['type', 'basedOn', 'next'])
const GLOBAL_DEFAULT_KEYS = new Set(['tabWidth', 'digits'])

const asObj = (value: unknown): Raw => (isPlainObject(value) ? value : {})

/**
 * Whether a stored defaults/style override map contains at least one concrete
 * override (ignoring empty nested containers such as `{ font: {} }`).
 */
export function hasStyleOverrides(value: unknown): boolean {
  if (!isPlainObject(value)) return false
  for (const entry of Object.values(value)) {
    if (entry === null || entry === undefined) continue
    if (isPlainObject(entry)) {
      if (hasStyleOverrides(entry)) return true
    } else {
      return true
    }
  }
  return false
}

/** Whether `styles` has any style entry with concrete document overrides. */
export function hasAnyStyleOverrides(styles: unknown): boolean {
  if (!isPlainObject(styles)) return false
  return Object.values(styles).some(hasStyleOverrides)
}

/**
 * Builds a font patch for `dhivehi` or `english`, pruning `font` to `null`
 * instead of `{}` whenever clearing the last configured font slot.
 */
export function buildFontPatch(own: Raw, slot: 'dhivehi' | 'english', family: string): Raw {
  const both = typeof own.font === 'string' && own.font ? own.font : null
  const existing = asObj(own.font)
  const other = slot === 'dhivehi' ? 'english' : 'dhivehi'
  const otherValue = both ?? (typeof existing[other] === 'string' && existing[other] ? existing[other] : null)
  const trimmed = family.trim()

  let fontValue: unknown
  if (!trimmed && !otherValue) {
    fontValue = null
  } else if (both) {
    fontValue = { [slot]: trimmed || null, [other]: both }
  } else {
    fontValue = { [slot]: trimmed || null }
  }

  return {
    font: fontValue,
    [slot === 'dhivehi' ? 'dvFont' : 'enFont']: null,
    [slot + 'Font']: null,
  }
}

/** Computes a patch that clears any keys in `rawNormal` shadowed by `defaultsPatch`. */
function clearNormalKeys(rawNormal: Raw, defaultsPatch: Raw): Raw {
  const clear: Raw = {}
  const touch = (key: string) => {
    if (Object.hasOwn(rawNormal, key)) clear[key] = null
  }

  for (const [key, value] of Object.entries(defaultsPatch)) {
    if (key === 'font') {
      if (typeof rawNormal.font === 'string') {
        // Legacy single-string font on Normal: preserve the untouched slot if only one slot is being edited.
        if (isPlainObject(value)) {
          const touchesDv = Object.hasOwn(value, 'dhivehi')
          const touchesEn = Object.hasOwn(value, 'english')
          if (touchesDv && !touchesEn) {
            clear.font = { english: rawNormal.font }
          } else if (touchesEn && !touchesDv) {
            clear.font = { dhivehi: rawNormal.font }
          } else {
            clear.font = null
          }
        } else {
          clear.font = null
        }
      } else if (isPlainObject(rawNormal.font)) {
        const nextFont: Raw = { ...rawNormal.font }
        if (value === null) {
          if (Object.hasOwn(defaultsPatch, 'dvFont') || Object.hasOwn(defaultsPatch, 'dhivehiFont')) delete nextFont.dhivehi
          if (Object.hasOwn(defaultsPatch, 'enFont') || Object.hasOwn(defaultsPatch, 'englishFont')) delete nextFont.english
          if (!Object.hasOwn(defaultsPatch, 'dvFont') && !Object.hasOwn(defaultsPatch, 'enFont')) {
            clear.font = null
          } else {
            clear.font = hasStyleOverrides(nextFont) ? nextFont : null
          }
        } else if (isPlainObject(value)) {
          for (const slot of Object.keys(value)) delete nextFont[slot]
          clear.font = hasStyleOverrides(nextFont) ? nextFont : null
        }
      }
      continue
    }
    touch(key)
    if (key === 'dvSize' || key === 'dhivehiSize') {
      touch('dvSize')
      touch('dhivehiSize')
    } else if (key === 'dvLineHeight' || key === 'dhivehiLineHeight') {
      touch('dvLineHeight')
      touch('dhivehiLineHeight')
    } else if (key === 'dvFont' || key === 'dhivehiFont') {
      touch('dvFont')
      touch('dhivehiFont')
    } else if (key === 'enFont' || key === 'englishFont') {
      touch('enFont')
      touch('englishFont')
    } else if (key === 'weight' || key === 'bold') {
      touch('weight')
      touch('bold')
    }
  }
  return clear
}

/**
 * Builds a top-level layout patch for editing `Type` (`layout.defaults`).
 * Also removes any shadowed keys in `layout.styles.Normal` and prunes empty
 * `defaults` / `styles.Normal` / `styles` containers.
 */
export function buildDefaultsLayoutPatch(defaults: Raw, rawStyles: Raw, patch: Raw): Raw {
  const mergedDefaults = asObj(mergePatch(defaults, patch))
  const out: Raw = {
    defaults: hasStyleOverrides(mergedDefaults) ? patch : null,
  }

  const rawNormal = asObj(rawStyles.Normal)
  if (Object.keys(rawNormal).length > 0) {
    const clearPatch = clearNormalKeys(rawNormal, patch)
    if (Object.keys(clearPatch).length > 0) {
      const nextNormal = asObj(mergePatch(rawNormal, clearPatch))
      const normalVal = hasStyleOverrides(nextNormal) ? clearPatch : null
      const nextStyles = asObj(mergePatch(rawStyles, { Normal: normalVal }))
      out.styles = hasAnyStyleOverrides(nextStyles) ? { Normal: normalVal } : null
    }
  }
  return out
}

/**
 * Builds a top-level layout patch for editing a named style in `PageStyles`.
 * For `Normal`, typography and paragraph keys are routed into `layout.defaults`
 * (and cleared from `styles.Normal`) so `Type` and `Styles -> Normal` never
 * shadow each other.
 */
export function buildNamedStyleLayoutPatch(
  name: string,
  defaults: Raw,
  rawStyles: Raw,
  patch: Raw,
): Raw {
  if (name === 'Normal') {
    const metaPatch: Raw = {}
    const defaultPatch: Raw = {}
    for (const [key, value] of Object.entries(patch)) {
      if (STYLE_META_KEYS.has(key)) metaPatch[key] = value
      else defaultPatch[key] = value
    }

    let out: Raw = {}
    if (Object.keys(defaultPatch).length > 0) {
      out = buildDefaultsLayoutPatch(defaults, rawStyles, defaultPatch)
    }

    if (Object.keys(metaPatch).length > 0) {
      const baseStyles = out.styles === null
        ? {}
        : out.styles
          ? asObj(mergePatch(rawStyles, out.styles))
          : rawStyles
      const baseNormal = asObj(baseStyles.Normal)
      const nextNormal = asObj(mergePatch(baseNormal, metaPatch))
      const normalPatchVal = hasStyleOverrides(nextNormal)
        ? (out.styles && isPlainObject(out.styles) && isPlainObject((out.styles as Raw).Normal)
            ? { ...((out.styles as Raw).Normal as Raw), ...metaPatch }
            : metaPatch)
        : null
      const nextStyles = asObj(mergePatch(baseStyles, { Normal: normalPatchVal }))
      out.styles = hasAnyStyleOverrides(nextStyles) ? { Normal: normalPatchVal } : null
    }
    return out
  }

  const existing = asObj(rawStyles[name])
  const nextStyle = asObj(mergePatch(existing, patch))
  const styleVal = hasStyleOverrides(nextStyle) ? patch : null
  const nextStyles = asObj(mergePatch(rawStyles, { [name]: styleVal }))
  return { styles: hasAnyStyleOverrides(nextStyles) ? { [name]: styleVal } : null }
}

/** Whether `Normal` has any document-level style overrides (in `defaults` or `styles.Normal`). */
export function isNormalEdited(defaults: Raw, rawStyles: Raw): boolean {
  if (hasStyleOverrides(rawStyles.Normal)) return true
  const normalDefaults: Raw = {}
  for (const [key, value] of Object.entries(defaults)) {
    if (!GLOBAL_DEFAULT_KEYS.has(key)) normalDefaults[key] = value
  }
  return hasStyleOverrides(normalDefaults)
}

/** Builds a patch that resets `Normal` style overrides while preserving `tabWidth`/`digits`. */
export function buildResetNormalLayoutPatch(defaults: Raw, rawStyles: Raw): Raw {
  const clearDefaults: Raw = {}
  for (const key of Object.keys(defaults)) {
    if (!GLOBAL_DEFAULT_KEYS.has(key)) clearDefaults[key] = null
  }
  const out: Raw = {}
  if (Object.keys(clearDefaults).length > 0) {
    const remaining = asObj(mergePatch(defaults, clearDefaults))
    out.defaults = hasStyleOverrides(remaining) ? clearDefaults : null
  }
  if (Object.hasOwn(rawStyles, 'Normal')) {
    const nextStyles = asObj(mergePatch(rawStyles, { Normal: null }))
    out.styles = hasAnyStyleOverrides(nextStyles) ? { Normal: null } : null
  }
  return out
}
