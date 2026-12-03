import { WritingService as writing } from '../../../bindings/fusedocs/internal/desktop'
import type { Document } from '../../../bindings/fusedocs/internal/model'

export { writing }

export interface Draft {
  document: Document
}

export async function readDraft(id: string): Promise<Draft> {
  return { document: await writing.GetDocument(id) }
}
