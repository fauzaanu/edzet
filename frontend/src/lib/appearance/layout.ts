import { isDhivehiPanelKey } from '../dhivehi/panel'
import { CHAT_MIN_WIDTH } from '../ai/chatLayout'
import type { AppearanceControl } from './tokens'

export const minPanelWidth = 200
export const minToolWidth = 276
export const maxPanelWidth = 480
export const maxSidebarWidth = 2560

export const MIN_SIDE_PANE_WIDTH = 320
export const MAX_SIDE_PANE_WIDTH = 960
export const DEFAULT_SIDE_PANE_WIDTH = 460
export const MIN_COMMENTS_PANEL_WIDTH = 260
export const MAX_COMMENTS_PANEL_WIDTH = 520
export const DEFAULT_COMMENTS_PANEL_WIDTH = 320

function length(
  id: string,
  label: string,
  defaultValue: number,
  min: number,
  max: number,
  group: 'Layout' | 'Document' = 'Layout',
): AppearanceControl {
  return { id, group, label, defaultValue, min, max, step: 1, unit: 'px' }
}

// Both identifiers are limited to 64 characters by the plugin API. Include
// a digest of the original dock ID so punctuation and word boundaries survive
// slugging (e.g. "a-b:c" and "a:b-c" are independent panels).
export function pluginWidthId(id: string) {
  // Retain existing users' width override when the built-in dictionary becomes a plugin.
  if (isDhivehiPanelKey(id)) return 'plugin-dock-dictionary-width'
  let hash = 2166136261
  for (let i = 0; i < id.length; i++) hash = Math.imul(hash ^ id.charCodeAt(i), 16777619)
  const name = id.slice('plugin:'.length).replace(/[^a-z0-9-]/g, '-').slice(0, 129)
  return 'plugin-dock-' + name + '-' + (hash >>> 0).toString(36) + '-width'
}

export function pluginWidthControl(id: string) {
  if (isDhivehiPanelKey(id)) return length(pluginWidthId(id), 'Left docked dictionary width', 296, minPanelWidth, maxPanelWidth)
  const name = id.slice('plugin:'.length).replaceAll(':', ' · ').replace(/[-_]/g, ' ')
  return length(pluginWidthId(id), 'Left dock width · ' + name, 264, minPanelWidth, maxPanelWidth)
}

export function fileWidthId(id: string) {
  let hash = 2166136261
  for (let i = 0; i < id.length; i++) hash = Math.imul(hash ^ id.charCodeAt(i), 16777619)
  const name = id.slice('file:'.length).toLowerCase().replace(/[^a-z0-9-]/g, '-').slice(0, 96)
  return 'plugin-dock-file-' + name + '-' + (hash >>> 0).toString(36) + '-width'
}

export function fileWidthControl(id: string) {
  return length(fileWidthId(id), 'Left docked file width', 360, minPanelWidth, maxPanelWidth)
}

export type BuiltinDockWidthPanelId = 'outline' | 'citations' | 'usage' | 'controls'

export function builtinDockWidthId(id: BuiltinDockWidthPanelId) {
  return `plugin-dock-${id}-width`
}

export function builtinDockWidthControl(id: BuiltinDockWidthPanelId) {
  if (id === 'outline') {
    return length(builtinDockWidthId('outline'), 'Left docked outline width', 224, minPanelWidth, maxPanelWidth)
  }
  if (id === 'citations') {
    return length(builtinDockWidthId('citations'), 'Left docked citations width', 340, minPanelWidth, maxPanelWidth)
  }
  if (id === 'usage') {
    return length(builtinDockWidthId('usage'), 'Left docked usage width', 280, minPanelWidth, maxPanelWidth)
  }
  return length(builtinDockWidthId('controls'), 'Left docked controls width', 268, minPanelWidth, maxPanelWidth)
}

// Store preferred sizes. A narrow workspace may temporarily fit them to the
// available space without overwriting the user's choices.
export const layoutControls: AppearanceControl[] = [
  length('tools-width', 'Workspace tools width', 320, minToolWidth, maxPanelWidth, 'Layout'),
  length('files-width', 'Projects sidebar width', 244, minPanelWidth, maxPanelWidth, 'Layout'),
  length('chat-width', 'Chat and right sidebar width', 400, CHAT_MIN_WIDTH, maxSidebarWidth, 'Layout'),
  length('rail-width', 'Side icon rail width', 40, 32, 96, 'Layout'),
  length('browser-width', 'Browser side pane width', DEFAULT_SIDE_PANE_WIDTH, MIN_SIDE_PANE_WIDTH, MAX_SIDE_PANE_WIDTH, 'Layout'),
  length('notes-width', 'Browser notes width', DEFAULT_COMMENTS_PANEL_WIDTH, MIN_COMMENTS_PANEL_WIDTH, MAX_COMMENTS_PANEL_WIDTH, 'Layout'),
  length('document-width', 'Document width', 816, 320, 3840, 'Document'),
  length('document-gutter', 'Document outer side space', 24, 0, 160, 'Document'),
  length('document-top', 'Document outer top space', 24, 0, 160, 'Document'),
  length('document-bottom', 'Document outer bottom space', 48, 0, 240, 'Document'),
  length('document-padding', 'Plain document side padding', 68, 28, 160, 'Document'),
  length('document-padding-top', 'Plain document top padding', 72, 0, 200, 'Document'),
  length('document-padding-bottom', 'Plain document bottom padding', 96, 0, 240, 'Document'),
]

/** Import the previous drag sizes once, before Appearance owns these widths. */
export function legacyLayoutValues(): Record<string, number> {
  const values: Record<string, number> = {}
  function read(id: string, raw: unknown, control = layoutControls.find(item => item.id === id)) {
    const value = Math.round(Number(raw))
    if (control && Number.isFinite(value) && value >= control.min && value !== control.defaultValue) {
      values[id] = Math.min(value, control.max)
    }
  }
  try {
    read('chat-width', localStorage.getItem('edzet.chat.width'))
    read('browser-width', localStorage.getItem('edzet.browser.side-pane-width'))
    read('notes-width', localStorage.getItem('edzet.browser.comments-width'))
    const stored = JSON.parse(localStorage.getItem('edzet.workspace-layout') ?? 'null')
    if (stored?.version === 1 && Array.isArray(stored.active)) {
      for (const dock of stored.active) {
        if (dock?.id === 'files') read('files-width', dock.width)
        else if (dock?.id === 'outline') {
          read('outline-width', dock.width, length('outline-width', 'Left docked outline width', 224, minPanelWidth, maxPanelWidth))
        } else if (dock?.id === 'dictionary') {
          read('dictionary-width', dock.width, length('dictionary-width', 'Left docked dictionary width', 296, minPanelWidth, maxPanelWidth))
        }
        if (typeof dock?.id === 'string' && /^plugin:[a-z0-9_-]{1,64}:[a-z0-9_-]{1,64}$/.test(dock.id)) {
          // The plugin may not be enabled until a later session.
          const control = pluginWidthControl(dock.id)
          read(control.id, dock.width, control)
        }
      }
    }
  } catch { /* Use defaults when storage is unavailable or damaged. */ }
  return values
}
