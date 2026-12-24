import { setTransport } from '@wailsio/runtime'

const { projectId, projectName, files, browserId, trail } = window.fixture
const path = '/demo/' + projectName
const folder = { path, name: projectName, workspace: { id: projectId, name: projectName, version: 1 } }
const methods = {
  GetStatus: () => ({ installed: true, state: 'installed' }),
  ListTabs: () => ({ revision: 1, tabs: [] }),
  EnsureBrowserDocument: (project, id) => {
    if (project !== projectId || id !== browserId) throw new Error('Unexpected browser document')
    return { ...files.find(file => file.id === id), ...trail }
  },
  OpenTab: ({ url }) => ({ id: 'study', documentId: browserId, projectId, active: true, visible: true, url, title: 'Lagoon study', zoom: 1 }),
  GetOpenFolder: () => folder,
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
setTransport({
  async call(object, method, name, args) {
    if (object === 3 && ['remote:opened', 'remote:sidebarState', 'remote:modelPreferenceState'].includes(args.name)) window.ack(args.data)
    if (object === 0) return structuredClone(methods[__METHODS__[args.methodID]]?.(...args.args) ?? [])
    return false
  },
})
export const coreReady = Promise.resolve()
