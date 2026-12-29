import { Events } from './core/runtime'
import type { Document } from './api/workspace'
import { BROWSER_WORKSPACE_MODE, isBrowserKind, modeForKind, projectFile } from './modeOpen'
import { browserStore } from './stores/browser.svelte'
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

interface PrepareSwitchRequest {
  requestId: string
  expiresAt: number
}

interface ProjectSwitchedRequest {
  requestId: string
  projectId: string
  expiresAt: number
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
  if (cancelled() || Date.now() >= expiresAt) return false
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

async function prepareProjectSwitch(request: PrepareSwitchRequest, view: WorkspaceView, cancelled: () => boolean) {
  const { expiresAt } = request
  if (cancelled() || Date.now() >= expiresAt) return false
  const ready = () => !cancelled() && Date.now() < expiresAt && !studio.loading && !studio.switching
    && !view.blocked(true) && !editor.inlinePaused && !editor.conflict && !editor.locked
  await view.finishPairing?.()
  if (!ready()) return false
  await view.flushBrowser?.()
  return ready() && await editor.flush() && ready()
}

async function followProjectSwitch(request: ProjectSwitchedRequest, view: WorkspaceView, cancelled: () => boolean) {
  const { projectId, expiresAt } = request
  if (cancelled() || Date.now() >= expiresAt) return
  if (editor.draft && editor.draft.document.projectId !== projectId) {
    await editor.open(null)
  }
  if (browserStore.activeFile && browserStore.activeFile.projectId !== projectId) {
    browserStore.clearActiveFile()
  }
  await studio.refresh()
  if (cancelled() || Date.now() >= expiresAt || studio.projectId !== projectId) return
  const browserEnabled = workspaceMode.tabs.some(tab => tab.id === BROWSER_WORKSPACE_MODE)
  const target = studio.folder ? projectFile(studio.folder.path, studio.documents, browserEnabled) : undefined
  if (!target) {
    if (editor.draft && editor.draft.document.projectId !== projectId) {
      await editor.open(null)
    }
    return
  }
  if (isBrowserKind(target.kind)) {
    if (browserStore.activeFile?.id !== target.id) {
      await view.browser(target.id, async () => !cancelled() && Date.now() < expiresAt && studio.projectId === projectId)
    }
    return
  }
  if (editor.draft?.document.id !== target.id) {
    await studio.selectDocument(target.id, doc => doc.projectId === projectId && !cancelled() && Date.now() < expiresAt)
  }
  if (!cancelled() && Date.now() < expiresAt && editor.draft?.document.projectId === projectId) {
    await view.reveal()
  }
}

export function listenRemoteNavigation(view: WorkspaceView) {
  const pending = new Set<string>()
  const cancel = Events.On('remote:cancel', event => {
    if (!event.sender && typeof event.data === 'string') pending.delete(event.data)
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
  const prepareSwitch = Events.On('remote:prepareSwitch', async event => {
    const data: PrepareSwitchRequest = event.data
    if (event.sender || !data || !data.requestId || typeof data.requestId !== 'string' || pending.has(data.requestId)
      || !Number.isFinite(data.expiresAt)) return
    const { requestId } = data
    pending.add(requestId)
    let ready = false
    try {
      ready = await prepareProjectSwitch(data, view, () => !pending.has(requestId))
    } catch { /* A failed save or browser flush vetoes the project switch. */ }
    if (pending.delete(requestId)) {
      await Events.Emit('remote:switchPrepared', { requestId, ready }).catch(() => {})
    }
  })
  const projectSwitched = Events.On('remote:projectSwitched', async event => {
    const data: ProjectSwitchedRequest = event.data
    if (event.sender || !data || !data.requestId || typeof data.requestId !== 'string' || pending.has(data.requestId)
      || typeof data.projectId !== 'string' || !Number.isFinite(data.expiresAt)) return
    const { requestId, projectId } = data
    pending.add(requestId)
    try {
      await followProjectSwitch(data, view, () => !pending.has(requestId))
    } catch { /* Best-effort live follow; backend has already switched. */ }
    if (pending.delete(requestId)) {
      await Events.Emit('remote:projectSwitchDone', { requestId, projectId }).catch(() => {})
    }
  })
  return () => { pending.clear(); open(); prepareSwitch(); projectSwitched(); cancel() }
}
