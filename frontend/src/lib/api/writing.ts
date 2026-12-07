import { WritingService as writing } from '../../../bindings/edzet/internal/desktop'
import type { Document } from '../../../bindings/edzet/internal/model'

export { writing }

export interface Draft {
  document: Document
}

export async function readDraft(id: string): Promise<Draft> {
  return { document: await writing.GetDocument(id) }
}
