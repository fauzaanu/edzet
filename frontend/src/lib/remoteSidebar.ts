import { Events } from '@wailsio/runtime'
import type { Document } from './api/workspace'
import { browserFeature } from './browser/feature.svelte'
import { parseBrowserDocument } from './browser/trail'
import { browserStore } from './stores/browser.svelte'
import { canvasStatus } from './canvas/canvasStatus.svelte'
import { editor } from './stores/editor.svelte'
import { presence } from './stores/presence.svelte'
import { sheetStatus } from './stores/sheetStatus.svelte'
import { studio } from './stores/workspace.svelte'

type Check = { version: number, count: number }
let checks: (() => Record<string, Check>) | undefined

// The desktop tree owns these results. Never trigger a review on a phone poll.
export function sidebarChecks(read: () => Record<string, Check>) {
  checks = read
  return () => { if (checks === read) checks = undefined }
}

function saveState(file: Document) {
  const id = file.id
  if (file.kind === 'browser') {
    const current = browserStore.activeFile?.id === id && browserStore.activeFile.projectId === file.projectId
    if (browserStore.fileErrors[id]) return 'failed'
    if (browserStore.pendingVisits[id] || (current && browserStore.fileSaving)) return 'saving'
    if (current && browserStore.saveDirty) return 'dirty'
    return
  }
  const draft = editor.draft?.document
  const state = file.kind === 'spreadsheet' ? sheetStatus.documentId === id && sheetStatus
    : file.kind === 'canvas' ? canvasStatus.documentId === id && canvasStatus
    : draft?.projectId === file.projectId && draft.id === id && editor
  if (state) return state.conflict ? 'conflict' : state.error ? 'failed' : state.saving ? 'saving' : state.dirty ? 'dirty' : undefined
}

const MAX_ICON_CACHE = 256
const iconPixelCache = new Map<string, string | undefined>()

function rememberIconPixels(source: string, value: string | undefined) {
  if (iconPixelCache.size >= MAX_ICON_CACHE && !iconPixelCache.has(source)) {
    const oldest = iconPixelCache.keys().next().value
    if (oldest !== undefined) iconPixelCache.delete(oldest)
  }
  iconPixelCache.set(source, value)
}

// Rasterize only small inline PNGs. Never request a network resource or
// forward an image container (including its ancillary chunks).
async function pixels(source: string) {
  if (iconPixelCache.has(source)) return iconPixelCache.get(source)
  let result: string | undefined
  try {
    const raw = atob(source.slice(22))
    const bytes = Uint8Array.from(raw, c => c.charCodeAt(0))
    const header = new DataView(bytes.buffer)
    if (header.getUint32(0) !== 0x89504e47 || header.getUint32(4) !== 0x0d0a1a0a ||
        header.getUint32(16) > 256 || header.getUint32(20) > 256) {
      rememberIconPixels(source, undefined)
      return
    }
    const image = await createImageBitmap(new Blob([bytes], { type: 'image/png' }))
    try {
      const canvas = document.createElement('canvas')
      canvas.width = canvas.height = 16
      const ctx = canvas.getContext('2d')
      if (!ctx) return
      ctx.drawImage(image, 0, 0, 16, 16)
      result = btoa(String.fromCharCode(...ctx.getImageData(0, 0, 16, 16).data))
    } finally { image.close() }
  } catch { result = undefined }
  rememberIconPixels(source, result)
  return result
}

async function savedIcons(file: Document) {
  if (!file.body || file.body.length > 2 << 20) return []
  const candidates = browserStore.tabs.filter(tab => tab.projectId === file.projectId && tab.documentId === file.id &&
    !tab.loading && !tab.crashed && tab.faviconUrl && tab.faviconUrl.length <= 131072 &&
    /^data:image\/png;base64,[a-z0-9+/]+=*$/i.test(tab.faviconUrl))
  if (!candidates.length) return []
  const saved = new Set(parseBrowserDocument(file.body).nodes.map(node => node.url))
  const urls = new Set(candidates.filter(tab => saved.has(tab.url) && /^https?:\/\//i.test(tab.url)).map(tab => tab.faviconUrl!))
  return (await Promise.all([...urls].slice(0, 3).map(pixels))).filter((icon): icon is string => !!icon)
}

export function listenRemoteSidebar() {
  let mounted = true
  const off = Events.On('remote:sidebar', async event => {
    if (event.sender || !event.data) return
    const { requestId, projectId, actions } = event.data
    const current = () => mounted && !studio.switching && projectId === studio.projectId
    if (typeof requestId !== 'string' || typeof projectId !== 'string' || !projectId || !current()) return
    const active = browserFeature.workspaceTabOpen ? browserStore.activeFile : editor.draft?.document
    const working = actions === true ? presence.workingFiles(projectId) : undefined
    const reviewed = checks?.()
    const rows = []
    let budget = 48
    for (const file of studio.documents) {
      if (file.projectId !== projectId || file.deletedAt) continue
      const { id, version } = file
      const selected = active?.projectId === projectId && active.id === id
      const save = saveState(file)
      const run = working?.get(id)
      const started = run?.scope.projectId === projectId ? run.startedAt : undefined
      const check = reviewed?.[id]
      const count = check?.version === version ? check.count : undefined
      const icons = actions === true && file.kind === 'browser' && !save && budget > 0
        ? (await savedIcons(file).catch(() => [])).slice(0, budget) : []
      budget -= icons.length
      if (selected || save || started || count !== undefined || icons.length) {
        rows.push({ id, version, active: selected, save, working: started, checks: count, icons })
      }
    }
    if (current()) await Events.Emit('remote:sidebarState', { requestId, projectId, rows: JSON.stringify(rows) }).catch(() => {})
  })
  return () => { mounted = false; off() }
}
