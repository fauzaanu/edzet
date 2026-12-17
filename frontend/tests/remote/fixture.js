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
setTransport({
  async call(object, method, name, args) {
    if (object === 3 && ['remote:opened', 'remote:sidebarState', 'remote:modelPreferenceState'].includes(args.name)) window.ack(args.data)
    if (object === 0) return structuredClone(methods[__METHODS__[args.methodID]]?.(...args.args) ?? [])
    return false
  },
})
export const coreReady = Promise.resolve()
