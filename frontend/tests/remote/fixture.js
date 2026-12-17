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
