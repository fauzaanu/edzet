import { ExportService, PresentationService, WorkspaceService } from '../../../bindings/edzet/internal/desktop'
import { ExportFormat, type MediaItem } from '../../../bindings/edzet/internal/model'
import { encodeMediaPath, localMarkdownMedia, mediaKind, readMediaBase64, type MediaKind } from '../media'
import type { Deck } from '../presentations/deck'
import { printDocument, type PrintOptions } from '../presentations/render'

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
