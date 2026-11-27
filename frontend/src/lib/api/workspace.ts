import { Events } from '@wailsio/runtime'
import { LibraryService, WorkspaceService } from '../../../bindings/fusedocs/internal/desktop'
import type { Document, Folder, WorkspaceChangedEvent } from '../../../bindings/fusedocs/internal/model'
import { writing } from './writing'

export { LibraryService as library, WorkspaceService as workspace }
export * from '../../../bindings/fusedocs/internal/model'

export function onWorkspaceChanged(listener: (change: WorkspaceChangedEvent) => void) {
  return Events.On('workspace:changed', event => listener(event.data))
}

export async function listTree(projectId: string): Promise<{ folders: Folder[]; documents: Document[] }> {
  const [folders, documents] = await Promise.all([
    WorkspaceService.ListFolders(projectId, null),
    writing.ListDocuments(projectId, null),
  ])
  const children = await Promise.all((folders ?? []).map(folder => writing.ListDocuments(projectId, folder.id)))
  return {
    folders: folders ?? [],
    documents: [...(documents ?? []), ...children.flatMap(child => child ?? [])],
  }
}

export function record() {
  return { id: '', version: 0, createdAt: '', updatedAt: '', deletedAt: null }
}
