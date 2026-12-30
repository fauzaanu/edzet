const { projectId, projectName, files, browserId, trail } = window.fixture
const path = '/demo/' + projectName
const folder = { path, name: projectName, workspace: { id: projectId, name: projectName, version: 1 } }
const methods = {
  GetStatus: () => ({ installed: true, state: 'installed' }),
  Status: () => ({ state: 'off' }),
  ListTabs: () => ({ revision: 1, tabs: [] }),
  EnsureBrowserDocument: (project, id) => {
    if (project !== projectId || id !== browserId) throw new Error('Unexpected browser document')
    return { ...files.find(file => file.id === id), ...trail }
  },
  SaveBrowserFile: (id, payload) => {
    if (id !== browserId) throw new Error('Unexpected browser document')
    Object.assign(trail, payload, { version: payload.version + 1 })
    return { ...files.find(file => file.id === id), ...trail }
  },
  Navigate: (id, url) => ({ id, documentId: browserId, projectId, active: true, visible: true, url, zoomFactor: 1 }),
  OpenTab: ({ url }) => ({ id: 'study', documentId: browserId, projectId, active: true, visible: true, url, title: 'Lagoon study', zoom: 1 }),
  GetSettings: () => window.fixture.settings ?? [],
  GetUsage: () => window.fixture.usage ?? [],
  GetCanvas: id => window.fixture.boards?.[id],
  SaveCanvas: (id, version, scene) => Object.assign(window.fixture.boards[id], { version: version + 1, scene }),
  GetOpenFolder: () => folder,
  ResolveCardPreview: (_canvas, card) => card.cardKind === 'media' ? {
    status: 'ok', cardKind: 'media', title: card.title,
    media: { mediaKind: card.target.mediaKind, mediaUrl: '/edzet-media/' + card.asset },
  } : window.fixture.previews?.[card.id],
  ImportMediaBytes: name => 'assets/' + name,
  ListFolderAssets: () => window.fixture.assets ?? [],
  ListPlugins: () => window.fixture.plugins ?? [],
  InspectPlugin: () => ({ files: [] }),
  GetState: () => ({ state: 'idle' }),
  GetCapabilities: () => ({ supported: true, supportsDesktopAudio: true, supportsMicrophone: true }),
  CheckPermissions: () => ({ granted: true }),
  ListFolderCards: () => [{ path, name: projectName, active: true, missing: false, projectId, documents: files.length }],
  ListProjectDocuments: () => files,
  ListDocuments: () => files,
  GetDocument: id => files.find(file => file.id === id),
  GetUpdateStatus: () => ({ state: 'up_to_date', currentVersion: __EDZET_VERSION__, autoCheck: false }),
  ListThreads: () => ({ threads: [] }),
  FileChatCounts: () => ({}),
  SafeMode: () => ({ enabled: false }),
  GetSafeMode: () => ({ enabled: false }),
}
if (window.fixture.testChat) Object.assign(methods, {
  GetWorkbook: id => ({ id, projectId, title: 'Survey data', version: 1, workbook: { active: 0, sheets: [
    { name: 'Overview', cells: { A1: 'Summary' }, styles: {}, rows: {}, cols: {} },
    { name: 'Counts', cells: { A1: 'Site', B1: 'Count', A2: 'North reef', B2: '12' }, styles: {}, rows: {}, cols: {} },
  ] } }),
  GetDesign: id => ({ id, projectId, title: 'Poster Design', version: 1, scene: {
    version: 1,
    artboard: { width: 1080, height: 1080, background: '#ffffff', preset: 'square' },
    layers: [{
      id: 'layer-1', kind: 'text', name: 'Headline',
      x: 80, y: 120, width: 520, height: 140, rotation: 0, opacity: 1,
      text: 'Edzet Studio', fontSize: 56, fontWeight: 700, fill: '#111827', align: 'left',
      visible: true, locked: false,
    }],
  } }),
  GetCanvas: id => ({
    id, projectId, folderId: null, title: 'Strategy Board', version: 1, updatedAt: '2026-12-24T01:04:00Z',
    body: '', readOnly: false, readOnlyReason: '', corrupt: false, errorMessage: '',
    scene: {
      version: 1,
      viewport: { x: 0, y: 0, zoom: 1 },
      objects: [{
        id: 'note-1', kind: 'sticky', x: 100, y: 100, width: 220, height: 140, zIndex: 1,
        text: 'Board sticky note', color: 'amber',
      }],
    },
  }),
  ListSystemFonts: () => ['Inter', 'MV Typewriter'],
  ListPluginFiles: () => [],
  SetPluginFileOpen: () => true,
  ListModels: () => [{ id: 'survey', label: 'Survey', efforts: ['low', 'high'] }],
  GetThread: () => window.turn.thread,
  ListMessages: () => window.turn.messages,
  GetRun: () => window.turn.run,
  ListHarnesses: () => [{ id: 'synthetic', name: 'Test provider', label: 'Test provider', available: true, source: 'plugin' }],
  UpdateDocument: doc => Object.assign(files.find(file => file.id === doc.id), doc, { version: doc.version + 1 }),
})

export class RuntimeError extends Error {
  constructor(message) {
    super(message)
    this.name = 'RuntimeError'
  }
}

export const coreReady = Promise.resolve()
export const hasCoreSession = () => true

export async function callGo(_service, method, args = []) {
  return structuredClone(await methods[method]?.(...args) ?? [])
}

const activeHandlers = new Set()
window.__edzetTestDispatch = event => {
  const payload = JSON.stringify({
    type: 'event',
    name: event.name,
    data: event.data,
    sender: event.sender ?? '',
  })
  for (const h of activeHandlers) h.onMessage(payload)
}

export async function connectEvents(handlers) {
  activeHandlers.add(handlers)
  queueMicrotask(() => handlers.onMessage(JSON.stringify({ type: 'ready' })))
  return {
    send(raw) {
      const msg = JSON.parse(raw)
      // Once ready, the desktop uses the event connection for service calls too.
      if (msg.type === 'rpc_req') {
        const [service, method] = msg.method.split('.')
        const respond = data => handlers.onMessage(JSON.stringify({ type: 'rpc_res', id: msg.id, ...data }))
        void callGo(service, method, msg.args).then(
          result => respond({ result }),
          error => respond({ error: { message: error.message } }),
        )
        return
      }
      if (msg.type === 'emit' && ['remote:opened', 'remote:sidebarState', 'remote:modelPreferenceState'].includes(msg.name)) {
        window.ack?.(msg.data)
      }
    },
    close() {
      activeHandlers.delete(handlers)
    },
  }
}
