import { adoptLegacyFonts } from '../legacy'

/** Thaana fonts offered for the writing canvas, in preference order. */
export const thaanaFonts = ['MV Faseyha', 'Faruma', 'Noto Sans Thaana'] as const
/** Editor font choices. `system-ui` is the platform sans-serif. */
export const fonts: readonly string[] = [...thaanaFonts, 'system-ui']
/** Interface font choices. `system-ui` is SF Pro on macOS. */
export const uiFonts: readonly string[] = ['system-ui', 'Inter', 'Helvetica Neue', 'Avenir Next']

/**
 * The platform sans-serif. It follows the Thaana fonts so Latin text, digits
 * and punctuation render in SF Pro rather than a Thaana font's Latin glyphs.
 */
const systemSans = ['-apple-system', 'BlinkMacSystemFont', '"SF Pro Text"', '"Inter"', '"Segoe UI"', 'system-ui', 'sans-serif']

export function validFontName(name: string) {
  return name === name.trim() && name.length > 0 && [...name].length <= 120
    && !/[;{}<>"'\\\p{Cc}]/u.test(name)
}

/**
 * Built-in Thaana fonts resolve to Thaana-only @font-face aliases declared in
 * app.css, so they never supply Latin glyphs.
 */
function family(font: string) {
  if (font === 'system-ui') return null
  return (thaanaFonts as readonly string[]).includes(font) ? '"Edzet ' + font + '"' : '"' + font + '"'
}

function stack(preferred: string[]) {
  const families = [...new Set([...preferred, ...thaanaFonts])].filter(validFontName).map(family)
  return [...families.filter(item => item !== null), ...systemSans].join(', ')
}

/** Writing canvas stack: the chosen font, every Thaana font, then the system sans. */
export function fontStack(font: string) {
  return stack([font])
}

/** Interface stack: the chosen UI font, then Thaana glyphs, then the system sans. */
export function uiFontStack(font: string) {
  return stack(font === 'system-ui' ? [] : [font])
}

interface ImportedFont {
  name: string
  blob: Blob
}

let names = $state<string[]>([])
let load: Promise<void> | undefined

function openDatabase() {
  return new Promise<IDBDatabase>((resolve, reject) => {
    const request = indexedDB.open('edzet.fonts', 1)
    request.onupgradeneeded = () => request.result.createObjectStore('fonts', { keyPath: 'name' })
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
  })
}

async function transact<T>(mode: IDBTransactionMode, operation: (store: IDBObjectStore) => IDBRequest<T>) {
  const database = await openDatabase()
  try {
    return await new Promise<T>((resolve, reject) => {
      const transaction = database.transaction('fonts', mode)
      const request = operation(transaction.objectStore('fonts'))
      transaction.oncomplete = () => resolve(request.result)
      transaction.onabort = () => reject(transaction.error)
      transaction.onerror = () => reject(request.error ?? transaction.error)
    })
  } finally {
    database.close()
  }
}

async function readFont({ name, blob }: ImportedFont) {
  if (!validFontName(name) || fonts.includes(name)) throw new Error('Invalid font family')
  return new FontFace(name, await blob.arrayBuffer()).load()
}

async function restoreFonts() {
  // Fonts imported before the rename are copied across; failure keeps them there.
  await adoptLegacyFonts(indexedDB, openDatabase).catch(() => {})
  const rows = await transact<ImportedFont[]>('readonly', store => store.getAll())
  await Promise.all(rows.map(async row => {
    try {
      const face = await readFont(row)
      document.fonts.add(face)
      names = [...names, row.name]
    } catch {
      // One corrupt font does not prevent other saved fonts from loading.
    }
  }))
}

export const importedFonts = {
  get names() { return names },
  load() { return load ??= restoreFonts() },
  async add(file: File, occupied: readonly string[]) {
    const extension = /\.(ttf|otf|woff2?)$/i.exec(file.name)
    if (!extension || file.size === 0 || file.size > 32 * 1024 * 1024) throw new Error('Invalid font file')
    await this.load()
    const base = file.name.slice(0, -extension[0].length).trim()
    if (!validFontName(base)) throw new Error('Invalid font family')
    const taken = new Set([...fonts, ...names, ...occupied].map(name => name.toLowerCase()))
    let name = base
    for (let index = 2; taken.has(name.toLowerCase()); index++) {
      const suffix = ' (' + index + ')'
      name = [...base].slice(0, 120 - suffix.length).join('') + suffix
    }
    const row = { name, blob: file.slice() }
    const face = await readFont(row)
    await transact('readwrite', store => store.add(row))
    document.fonts.add(face)
    names = [...names, name]
    return name
  },
}
