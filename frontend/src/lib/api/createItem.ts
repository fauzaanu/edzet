import { DocumentKind, record, type Document } from './workspace'
import { writing } from './writing'

export type ItemType = 'document' | 'presentation' | 'spreadsheet' | 'canvas' | 'design'

function uniqueName(base: string, names: string[]) {
  const taken = new Set(names)
  let candidate = base
  for (let index = 2; taken.has(candidate); index++) candidate = `${base} ${index}`
  return candidate
}

export interface PresentationCreateOptions {
  base?: string
  body?: (title: string) => string
}

/**
 * Creates exactly the item named, whatever mode the workspace is in: a blank
 * document, a one-slide presentation or an empty spreadsheet, last in its folder.
 * `siblings` are the documents already in that folder. Returns the new id.
 */
export async function createItem(type: ItemType, projectId: string, folderId: string | null,
  siblings: Pick<Document, 'title' | 'position'>[], untitled = 'Untitled',
  presentation?: PresentationCreateOptions): Promise<{ id: string; row?: Document }> {
  if (type === 'spreadsheet') {
    const { createSpreadsheet } = await import('../spreadsheets/api')
    const created = await createSpreadsheet({ title: uniqueName('Untitled spreadsheet', siblings.map(item => item.title)), folderId: folderId ?? undefined })
    return { id: created.id }
  }
  if (type === 'presentation') {
    const row = await (await import('./presentationCreate')).createPresentation(
      projectId, folderId, siblings, presentation?.base, presentation?.body)
    return { id: row.id, row }
  }
  if (type === 'design') {
    const { CreateDesign } = await import('../../../bindings/edzet/internal/desktop/designservice')
    const created = await CreateDesign(projectId, folderId, uniqueName('Untitled design', siblings.map(item => item.title)), 'ig-square', 0, 0)
    return { id: created.id }
  }
  if (type === 'canvas') {
    const { createCanvas } = await import('../canvas/api')
    const created = await createCanvas(projectId, folderId, uniqueName('Untitled canvas', siblings.map(item => item.title)))
    return { id: created.id }
  }
  // `styleId` is an inert legacy field the stored document shape still carries.
  const row = await writing.CreateDocument({ ...record(), projectId, folderId,
    title: uniqueName(untitled, siblings.map(item => item.title)),
    position: Math.max(-1, ...siblings.map(item => item.position)) + 1,
    body: '', kind: DocumentKind.DocumentNote, customTypeId: null, styleId: null })
  return { id: row.id, row }
}
