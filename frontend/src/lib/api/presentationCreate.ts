import { WritingService } from '../../../bindings/edzet/internal/desktop'
import { DocumentKind } from '../../../bindings/edzet/internal/model'
import { newDeckBody } from '../presentations/deck'

/**
 * Creates a deck at the end of a folder, named uniquely among its siblings.
 * `body` builds the stored deck from the final title; it defaults to one title slide.
 */
export function createPresentation(projectId: string, folderId: string | null, siblings: { title: string; position: number }[], base = 'Untitled presentation',
  body: (title: string) => string = newDeckBody) {
  const taken = new Set(siblings.map(item => item.title))
  let title = base
  for (let index = 2; taken.has(title); index++) title = `${base} ${index}`
  return WritingService.CreateDocument({
    id: '', version: 0, createdAt: '', updatedAt: '', deletedAt: null,
    projectId, folderId, title, position: Math.max(-1, ...siblings.map(item => item.position)) + 1,
    body: body(title), kind: DocumentKind.DocumentPresentation, customTypeId: null, styleId: null,
  } as Parameters<typeof WritingService.CreateDocument>[0])
}
