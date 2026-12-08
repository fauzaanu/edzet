import { WritingService as writing } from '../../../bindings/edzet/internal/desktop'
import type { Document } from '../../../bindings/edzet/internal/model'

export { writing }

export interface Draft {
  document: Document
}

export async function readDraft(id: string): Promise<Draft> {
  return { document: await writing.GetDocument(id) }
}

export const getDocumentMeta = async (documentId: string, namespace: string) =>
  ({ ...(await writing.GetDocumentMeta(documentId, namespace)) }) as Record<string, unknown>
/** Merges keys into one namespace; a null value deletes its key. */
export const setDocumentMeta = async (documentId: string, namespace: string, data: Record<string, unknown>) =>
  ({ ...(await writing.SetDocumentMeta(documentId, namespace, data)) }) as Record<string, unknown>
export const importPluginDocument = (folderId: string, title: string, content: string, kind: string,
  meta: Record<string, unknown> | null) => writing.ImportPluginDocument(folderId, title, content, kind, meta)
