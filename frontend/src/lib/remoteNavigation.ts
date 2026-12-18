import { Events } from '@wailsio/runtime'
import type { Document } from './api/workspace'
import { isBrowserKind, modeForKind } from './modeOpen'
import { editor } from './stores/editor.svelte'
import { workspaceMode } from './stores/mode.svelte'
import { studio } from './stores/workspace.svelte'

interface OpenRequest {
  requestId: string
  projectId: string
  documentId: string
  expiresAt: number
  prepareChat?: boolean
  item?: string
}

interface WorkspaceView {
  flushBrowser?(): Promise<void>
  finishPairing?(): Promise<void>
  browser(id: string, canReveal: () => Promise<boolean>): Promise<boolean>
  blocked(prepareChat?: boolean): boolean
  reveal(): Promise<boolean>
  ready?(): Promise<boolean>
  focusCanvasObject?(objectId: string): void
  visible(): boolean
}

/** Only the running desktop can consent to leaving its current draft. */
async function openRemote(request: OpenRequest, view: WorkspaceView, cancelled: () => boolean) {
  const { projectId, documentId, expiresAt } = request
  if (request.prepareChat) {
    const ready = () => !cancelled() && Date.now() < expiresAt && !studio.loading && !studio.switching
      && !view.blocked(true) && !editor.inlinePaused && !editor.conflict && !editor.locked
      && projectId === studio.projectId && (!documentId || studio.documents.some(doc => doc.id === documentId && doc.projectId === projectId))
    if (projectId === studio.projectId) await view.finishPairing?.()
    if (!ready()) return false
    await view.flushBrowser?.()
    return ready() && await editor.flush() && ready()
  }
  const kind = studio.documents.find(doc => doc.id === documentId)?.kind
  const matches = (doc: Document) => doc.id === documentId && doc.projectId === projectId && doc.kind === kind
  const allowed = () => !cancelled() && Date.now() < expiresAt && !studio.loading && !view.blocked()
    && !editor.inlinePaused && !editor.conflict && !editor.locked
    && projectId === studio.projectId && studio.documents.some(matches)
  if (view.finishPairing && projectId === studio.projectId && studio.documents.some(matches)) await view.finishPairing()
  if (studio.switching || !allowed()) return false
  if (isBrowserKind(kind)) {
    const draftId = editor.draft?.document.id
    const current = () => !studio.switching && allowed() && editor.draft?.document.id === draftId
    // The editor remains live while the Browser workspace and file load.
    const canReveal = async () => current() && await editor.flush() && current()
    return await canReveal() && await view.browser(documentId, canReveal) && current()
  }
  await studio.selectDocument(documentId, doc => matches(doc) && allowed())
  const current = () => !studio.switching && allowed() && !!editor.draft && matches(editor.draft.document)
  if (!current()) return false
  const mode = modeForKind(editor.draft?.document.kind)
  const revealed = await view.reveal()
  if (!revealed) return false
  if (view.ready && !await view.ready()) return false
  if (!current() || workspaceMode.current !== mode || !view.visible()) return false
  if (editor.draft?.document.kind === 'canvas' && typeof request.item === 'string' && request.item) {
    view.focusCanvasObject?.(request.item)
  }
  return true
}

export function listenRemoteNavigation(view: WorkspaceView) {
  const pending = new Set<string>()
  const cancel = Events.On('remote:cancel', event => {
    if (!event.sender) pending.delete(event.data)
  })
  const open = Events.On('remote:open', async event => {
    const data: OpenRequest = event.data
    if (event.sender || !data || !data.requestId || typeof data.requestId !== 'string' || pending.has(data.requestId)
      || typeof data.projectId !== 'string' || typeof data.documentId !== 'string' || !Number.isFinite(data.expiresAt)) return
    const { requestId, projectId, documentId } = data
    pending.add(requestId)
    let opened = false
    try {
      opened = await openRemote(data, view, () => !pending.has(requestId))
    } catch { /* A failed load returns a denial without sharing local errors. */ }
    if (pending.delete(requestId)) {
      await Events.Emit('remote:opened', { requestId, projectId, documentId, opened }).catch(() => {})
    }
  })
  return () => { pending.clear(); open(); cancel() }
}
