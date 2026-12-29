import { CancellablePromise, Events } from '../core/runtime'
import { LibraryService, WorkspaceService } from '../../../bindings/edzet/internal/desktop'
import type { Document, Folder, WorkspaceChangedEvent } from '../../../bindings/edzet/internal/model'
import { writing } from './writing'

export { LibraryService as library, WorkspaceService as workspace }
export * from '../../../bindings/edzet/internal/model'

export function onWorkspaceChanged(listener: (change: WorkspaceChangedEvent) => void) {
  return Events.On('workspace:changed', event => {
    if (event?.data) listener(event.data)
  })
}

/** Loads the sidebar tree in two calls, however many folders the vault has. */
export function listTree(projectId: string): CancellablePromise<{ folders: Folder[]; documents: Document[] }> {
  const foldersReq = WorkspaceService.ListFolders(projectId, null)
  const docsReq = writing.ListProjectDocuments(projectId)
  return new CancellablePromise<{ folders: Folder[]; documents: Document[] }>((resolve, reject) => {
    Promise.all([foldersReq, docsReq]).then(
      ([folders, documents]) => resolve({ folders: folders ?? [], documents: documents ?? [] }),
      reject,
    )
  }, () => {
    foldersReq.cancel?.()
    docsReq.cancel?.()
  })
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
