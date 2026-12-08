// Plugin keyboard shortcuts: one spelling per chord, conflicts reported, and
// the user's own choices kept in localStorage. No DOM or Svelte dependency.

export const KEYBINDING_STORAGE_KEY = 'edzet:plugin-keybindings'
/** Chords the app itself uses; a plugin binding on one never fires. */
export const RESERVED_CHORDS: readonly string[] = ['Mod+K', 'Mod+C', 'Mod+V', 'Mod+X', 'Mod+Z', 'Mod+Shift+Z', 'Mod+A',
  'Mod+B', 'Mod+I', 'Mod+Q', 'Mod+W']

export interface Binding {
  id: string
  /** The plugin's own choice, normalized, or empty. */
  defaultChord: string
  /** What applies now: the user's override, else the default. Empty means unbound. */
  chord: string
  overridden: boolean
}

export interface Conflict { chord: string; ids: string[]; reserved: boolean }

export type KeyEventLike = {
  key: string; code?: string; metaKey?: boolean; ctrlKey?: boolean; altKey?: boolean; shiftKey?: boolean
  isComposing?: boolean; keyCode?: number
}

const isMacPlatform = () => typeof navigator !== 'undefined' && /mac|iphone|ipad/i.test(navigator.platform || navigator.userAgent || '')

const aliases: Record<string, string> = { mod: 'Mod', cmdorctrl: 'Mod', cmd: 'Mod', command: 'Mod', meta: 'Mod',
  ctrl: 'Ctrl', control: 'Ctrl', alt: 'Alt', option: 'Alt', opt: 'Alt', shift: 'Shift' }
const keyNames: Record<string, string> = { esc: 'Escape', escape: 'Escape', return: 'Enter', enter: 'Enter', space: 'Space',
  ' ': 'Space', tab: 'Tab', backspace: 'Backspace', delete: 'Delete', up: 'ArrowUp', down: 'ArrowDown', left: 'ArrowLeft',
  right: 'ArrowRight', arrowup: 'ArrowUp', arrowdown: 'ArrowDown', arrowleft: 'ArrowLeft', arrowright: 'ArrowRight',
  home: 'Home', end: 'End', pageup: 'PageUp', pagedown: 'PageDown', plus: '+' }

function keyName(part: string) {
  const lower = part.toLowerCase()
  if (keyNames[lower]) return keyNames[lower]
  if (/^f([1-9]|1[0-9]|2[0-4])$/.test(lower)) return lower.toUpperCase()
  return [...part].length === 1 ? part.toUpperCase() : ''
}

/** `cmd+shift+p` becomes `Mod+Shift+P`. Returns an empty string for an unusable chord. */
export function normalizeChord(chord: string): string {
  if (typeof chord !== 'string') return ''
  const parts = chord.trim().split('+').map(part => part.trim()).filter(Boolean)
  const modifiers = new Set<string>()
  let key = ''
  for (const part of parts) {
    const modifier = aliases[part.toLowerCase()]
    if (modifier) modifiers.add(modifier)
    else if (key) return ''
    else key = keyName(part)
  }
  if (!key) return ''
  // A bare or shifted character would swallow ordinary typing.
  if (!modifiers.has('Mod') && !modifiers.has('Ctrl') && !modifiers.has('Alt') && !/^F\d+$/.test(key)) return ''
  return [...['Mod', 'Ctrl', 'Alt', 'Shift'].filter(name => modifiers.has(name)), key].join('+')
}

/** The chord a keyboard event spells, or an empty string. */
export function chordFromEvent(event: KeyEventLike, mac = isMacPlatform()): string {
  if (event.isComposing || event.keyCode === 229) return ''
  // The physical key keeps shortcuts working under a Thaana layout and with Option.
  const physical = /^(?:Key([A-Z])|Digit(\d))$/.exec(event.code ?? '')
  const key = physical ? physical[1] ?? physical[2] : event.key
  if (['Meta', 'Control', 'Alt', 'Shift', 'Dead'].includes(key)) return ''
  const parts: string[] = []
  if (mac ? event.metaKey : event.ctrlKey) parts.push('Mod')
  if (mac && event.ctrlKey) parts.push('Ctrl')
  if (event.altKey) parts.push('Alt')
  if (event.shiftKey) parts.push('Shift')
  parts.push(key === '+' ? 'plus' : key === ' ' ? 'space' : key)
  return normalizeChord(parts.join('+'))
}

export class Keybindings {
  private readonly bindings = new Map<string, string>()
  private readonly listeners = new Set<() => void>()
  private overrides: Record<string, string> | null = null

  private load() {
    if (this.overrides) return this.overrides
    this.overrides = {}
    try {
      const saved = JSON.parse(localStorage.getItem(KEYBINDING_STORAGE_KEY) ?? '{}')
      for (const [id, chord] of Object.entries(saved ?? {})) {
        if (typeof chord === 'string') this.overrides[id] = chord === '' ? '' : normalizeChord(chord)
      }
    } catch { /* Overrides then live in memory only. */ }
    return this.overrides
  }

  private persist() {
    try { localStorage.setItem(KEYBINDING_STORAGE_KEY, JSON.stringify(this.load())) } catch { /* In memory only. */ }
    this.changed()
  }

  private changed() { for (const listener of this.listeners) listener() }

  subscribe(listener: () => void) {
    this.listeners.add(listener)
    return () => { this.listeners.delete(listener) }
  }

  register(id: string, defaultChord = '') {
    this.bindings.set(id, normalizeChord(defaultChord))
    this.changed()
    return () => { if (this.bindings.delete(id)) this.changed() }
  }

  /** An empty chord unbinds; null goes back to the plugin's default. */
  setOverride(id: string, chord: string | null) {
    const overrides = this.load()
    if (chord === null) delete overrides[id]
    else {
      const normalized = chord === '' ? '' : normalizeChord(chord)
      if (chord !== '' && !normalized) throw new TypeError('"' + chord + '" is not a usable shortcut.')
      overrides[id] = normalized
    }
    this.persist()
  }

  chordFor(id: string): string {
    return this.load()[id] ?? this.bindings.get(id) ?? ''
  }

  list(): Binding[] {
    const overrides = this.load()
    return [...this.bindings].map(([id, defaultChord]) => ({ id, defaultChord, chord: this.chordFor(id), overridden: id in overrides }))
  }

  conflicts(): Conflict[] {
    const byChord = new Map<string, string[]>()
    for (const { id, chord } of this.list()) if (chord) byChord.set(chord, [...(byChord.get(chord) ?? []), id])
    return [...byChord].map(([chord, ids]) => ({ chord, ids, reserved: RESERVED_CHORDS.includes(chord) }))
      .filter(item => item.reserved || item.ids.length > 1)
  }

  /** The binding an event triggers: the first registered one on that chord. */
  matchKeyboardEvent(event: KeyEventLike, mac?: boolean): string | null {
    const chord = chordFromEvent(event, mac)
    if (!chord || RESERVED_CHORDS.includes(chord)) return null
    for (const id of this.bindings.keys()) if (this.chordFor(id) === chord) return id
    return null
  }
}

export const keybindings = new Keybindings()
