import { Call, CancellablePromise, Events } from '../core/runtime'
import { LibraryService, WorkspaceService } from '../../../bindings/edzet/internal/desktop'
import type { Document, Folder, WorkspaceChangedEvent } from '../../../bindings/edzet/internal/model'
import { writing } from './writing'

export { LibraryService as library, WorkspaceService as workspace }
export * from '../../../bindings/edzet/internal/model'

export type VaultAssetKind = 'image' | 'pdf' | 'audio' | 'video' | 'archive' | 'data' | 'file'
export type VaultAssetSource = 'edzet-assets' | 'assets'

export interface VaultAsset {
  path: string
  name: string
  source: VaultAssetSource
  ext: string
  kind: VaultAssetKind
  sizeBytes: number
  modTime: string
  mediaUrl: string
}

export interface FolderEntry {
  path: string
  name: string
  dir: string
  ext: string
  sizeBytes: number
  modTime: string
  openable: boolean
  kind: string
}

export function listFolderAssets(): CancellablePromise<VaultAsset[]> {
  const req = Call.ByName<VaultAsset[] | null>('WorkspaceService', 'ListFolderAssets')
  return new CancellablePromise<VaultAsset[]>((resolve, reject) => {
    req.then(items => resolve(items ?? []), reject)
  }, () => req.cancel?.())
}

export function listAllFolderFiles(): CancellablePromise<FolderEntry[]> {
  const req = Call.ByName<FolderEntry[] | null>('WorkspaceService', 'ListAllFolderFiles')
  return new CancellablePromise<FolderEntry[]>((resolve, reject) => {
    req.then(items => resolve(items ?? []), reject)
  }, () => req.cancel?.())
}

export function revealVaultFile(relPath: string): CancellablePromise<void> {
  return Call.ByName<void>('WorkspaceService', 'RevealVaultFile', relPath)
}

export function openVaultFile(relPath: string): CancellablePromise<void> {
  return Call.ByName<void>('WorkspaceService', 'OpenVaultFile', relPath)
}

export function deleteVaultAsset(relPath: string): CancellablePromise<void> {
  return Call.ByName<void>('WorkspaceService', 'DeleteVaultAsset', relPath)
}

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
