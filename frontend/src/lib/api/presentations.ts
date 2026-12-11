import { ExportService, PresentationService, WorkspaceService } from '../../../bindings/edzet/internal/desktop'
import { ExportFormat, type Document, type MediaItem } from '../../../bindings/edzet/internal/model'
import { encodeMediaPath, localMarkdownMedia, mediaKind, readMediaBase64, type MediaKind } from '../media'
import type { CheckReport } from '../presentations/check'
import { builtInCoreThemes, syncThemeV1, type Deck, type LayoutDef, type Theme } from '../presentations/deck'
import { builtInLayouts } from '../presentations/layout'
import { printDocument, type PrintOptions } from '../presentations/render'

export interface DeckThemeEntry {
  id: string
  source: string
  sourceLabel: string
  name: string
  description?: string
  theme: Theme
}

export interface DeckLayoutEntry {
  id: string
  source: string
  sourceLabel: string
  name: string
  description?: string
  layout: LayoutDef
}

export interface DeckStarterItem {
  icon?: string
  title: string
  body?: string
}

export interface DeckStarterSlide {
  layout: string
  variant?: string
  title?: string
  subtitle?: string
  stat?: string
  body?: string
  items?: DeckStarterItem[]
  notes?: string
}

export interface DeckStarterEntry {
  id: string
  source: string
  sourceLabel: string
  name: string
  description?: string
  theme?: string
  size?: string
  slideCount: number
  slides?: DeckStarterSlide[]
}

export interface DeckDesignRegistry {
  themes: DeckThemeEntry[]
  layouts: DeckLayoutEntry[]
  starters: DeckStarterEntry[]
  warnings?: string[]
}

function fallbackDeckDesigns(search = ''): DeckDesignRegistry {
  const q = search.trim().toLowerCase()
  const themes: DeckThemeEntry[] = builtInCoreThemes().map(t => {
    const copy: Theme = JSON.parse(JSON.stringify(t))
    if (copy.roles) syncThemeV1(copy)
    const slug = (copy.name ?? 'theme').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')
    return {
      id: copy.source || `core:${slug}`,
      source: 'core',
      sourceLabel: 'Edzet Core',
      name: copy.name || 'Edzet',
      theme: copy,
    }
  }).filter(e => !q || e.name.toLowerCase().includes(q) || e.id.toLowerCase().includes(q))

  const layouts: DeckLayoutEntry[] = builtInLayouts().map(l => ({
    id: l.id,
    source: 'core',
    sourceLabel: 'Edzet Core',
    name: l.name,
    description: l.description,
    layout: l,
  })).filter(e => !q || e.name.toLowerCase().includes(q) || (e.description ?? '').toLowerCase().includes(q))

  return { themes, layouts, starters: [] }
}

/** Lists the merged deck design catalog, falling back to built-in core themes and layouts offline. */
export async function listDeckDesigns(search = ''): Promise<DeckDesignRegistry> {
  try {
    const res = await PresentationService.ListDeckDesigns(search)
    if (res && Array.isArray(res.themes)) return res as DeckDesignRegistry
  } catch { /* Offline or test environment without Wails runtime. */ }
  return fallbackDeckDesigns(search)
}

/** Validates and persists a writer deck design pack. */
export const saveUserDeckDesign = (kind: string, stem: string, raw: string): Promise<string> =>
  PresentationService.SaveUserDeckDesign(kind, stem, raw)

/** Removes a writer deck design pack. */
export const deleteUserDeckDesign = (kind: string, stem: string): Promise<void> =>
  PresentationService.DeleteUserDeckDesign(kind, stem)

/** Runs deterministic design checks on a saved presentation via Go. */
export const checkPresentation = (id: string): Promise<CheckReport> =>
  PresentationService.CheckPresentation(id) as Promise<CheckReport>

/** Renders one slide of a presentation to a base64-encoded PNG. */
export const renderSlidePNG = (id: string, slideIndex: number): Promise<string> =>
  PresentationService.RenderSlide(id, slideIndex)

/** Creates a new v2 presentation from an optional starter pack and/or theme ID. */
export const createFromStarter = (projectID: string, title: string, starterID = '', themeID = ''): Promise<Document> =>
  PresentationService.CreateFromStarter(projectID, title, starterID, themeID)

/** Native PowerPoint export through the shared export dialog. */
export const exportPPTX = (documentId: string) =>
  ExportService.ExportDocument({ documentId, format: ExportFormat.ExportPPTX, destination: '' })

export async function listMedia(kind?: MediaKind): Promise<MediaItem[]> {
  const items = await WorkspaceService.ListMedia() ?? []
  return kind ? items.filter(item => mediaKind(item.name) === kind) : items
}

/** Imports a dropped or pasted file into vault assets/ and returns its encoded Markdown path. */
export async function importMediaFile(file: File) {
  const path = await WorkspaceService.ImportMediaBytes(file.name || 'pasted.png', await readMediaBase64(file))
  return encodeMediaPath(path)
}

/** Opens the native picker for a media file and returns its encoded path, or '' when cancelled. */
export async function pickMedia(kind: MediaKind) {
  const path = await WorkspaceService.PickMedia(kind)
  return path ? encodeMediaPath(path) : ''
}

/**
 * Builds a self-contained print layout: vault images are inlined as data
 * URIs because the print renderer cannot reach the app's media route.
 */
export async function printLayout(deck: Deck, title: string, options: PrintOptions) {
  const sources = new Set<string>()
  for (const slide of deck.slides) for (const el of slide.elements) if (el.type === 'image' && el.src) sources.add(el.src)
  const inline = new Map<string, string>()
  await Promise.all([...sources].map(async src => {
    const url = localMarkdownMedia(src)?.url
    if (!url) return
    try {
      const blob = await (await fetch(url)).blob()
      if (blob.size > 8 << 20) return
      inline.set(src, await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(String(reader.result))
        reader.onerror = () => reject(reader.error)
        reader.readAsDataURL(blob)
      }))
    } catch { /* A missing image prints as its label. */ }
  }))
  return printDocument(deck, title, { ...options, mediaURL: src => inline.get(src) })
}

export const printSlides = (markup: string) => PresentationService.PrintSlides(markup)
export const saveSlidesPDF = (title: string, markup: string) => PresentationService.SaveSlidesPDF(title, markup)


export { createPresentation } from './presentationCreate'
