import { Events } from '@wailsio/runtime'
import { LibraryService, WorkspaceService } from '../../../bindings/dives/internal/desktop'
import type { Document, Folder, WorkspaceChangedEvent } from '../../../bindings/dives/internal/model'
import { writing } from './writing'

export { LibraryService as library, WorkspaceService as workspace }
export const contentTypes = {
  list: LibraryService.ListContentTypes,
  create: LibraryService.CreateContentType,
  update: LibraryService.UpdateContentType,
  remove: LibraryService.DeleteContentType,
}

export * from '../../../bindings/dives/internal/model'

export function onWorkspaceChanged(listener: (change: WorkspaceChangedEvent) => void) {
  return Events.On('workspace:changed', event => listener(event.data))
}

export async function listTree(projectId: string, parentId: string | null = null): Promise<{ folders: Folder[]; documents: Document[] }> {
  const [folders, documents] = await Promise.all([
    WorkspaceService.ListFolders(projectId, parentId),
    writing.ListDocuments(projectId, parentId),
  ])
  const children = await Promise.all((folders ?? []).map(folder => listTree(projectId, folder.id)))
  return {
    folders: [...(folders ?? []), ...children.flatMap(child => child.folders)],
    documents: [...(documents ?? []), ...children.flatMap(child => child.documents)],
  }
}

export function record() {
  return { id: '', version: 0, createdAt: '', updatedAt: '', deletedAt: null }
}
