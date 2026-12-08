/**
 * Writing and interface font stacks built from installed system fonts only.
 * Edzet ships no font files; an empty choice means "Automatic".
 */

/** System Thaana families tried, in order, when the Dhivehi font is Automatic. */
export const dhivehiDefaults = ['MV Faseyha', 'Faruma', 'Noto Sans Thaana'] as const
/** The platform sans-serif used when the English font is Automatic. */
export const englishDefault = 'system-ui'

const systemSans = ['system-ui', '-apple-system', '"Segoe UI"']

export function validFontName(name: string) {
  return typeof name === 'string' && name === name.trim() && name.length > 0 && [...name].length <= 120
    && !/[;{}<>"'\\\p{Cc}]/u.test(name)
}

const quote = (name: string) => '"' + name + '"'
const generic = new Set(['system-ui', 'sans-serif', 'serif', 'monospace', 'ui-sans-serif', 'ui-serif'])

/**
 * Writing canvas stack. The English (Latin) font comes first so Latin text,
 * digits and punctuation use it; Thaana glyphs fall through to the Dhivehi font.
 */
export function writingFontStack(english: string, dhivehi: string) {
  const latin = english && english !== englishDefault && validFontName(english)
    ? [quote(english), ...systemSans] : systemSans
  const thaana = dhivehi && validFontName(dhivehi) ? [quote(dhivehi)] : dhivehiDefaults.map(quote)
  return [...latin, ...thaana, 'sans-serif'].join(', ')
}

/** Interface stack: the chosen UI font, then the system sans and Thaana fallbacks. */
export function uiFontStack(font: string) {
  const chosen = font && !generic.has(font) && validFontName(font) ? [quote(font)] : []
  return [...chosen, ...systemSans, ...dhivehiDefaults.map(quote), 'sans-serif'].join(', ')
}
