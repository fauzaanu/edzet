import { Events } from '@wailsio/runtime'
import { LibraryService, WorkspaceService } from '../../../bindings/edzet/internal/desktop'
import type { Document, Folder, WorkspaceChangedEvent } from '../../../bindings/edzet/internal/model'
import { writing } from './writing'

export { LibraryService as library, WorkspaceService as workspace }
export * from '../../../bindings/edzet/internal/model'

export function onWorkspaceChanged(listener: (change: WorkspaceChangedEvent) => void) {
  return Events.On('workspace:changed', event => listener(event.data))
}

/** Loads the sidebar tree in two calls, however many folders the vault has. */
export async function listTree(projectId: string): Promise<{ folders: Folder[]; documents: Document[] }> {
  const [folders, documents] = await Promise.all([
    WorkspaceService.ListFolders(projectId, null),
    writing.ListProjectDocuments(projectId),
  ])
  return { folders: folders ?? [], documents: documents ?? [] }
}

export function record() {
  return { id: '', version: 0, createdAt: '', updatedAt: '', deletedAt: null }
}

export function getMCPSetup() {
  return WorkspaceService.GetMCPSetup()
}

export function checkMCPConnection() {
  return WorkspaceService.CheckMCPConnection()
}
