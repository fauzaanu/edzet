import { errorMessage } from '../api/errors'
import { library, listTree, onWorkspaceChanged, workspace, type Document, type Folder, type GlossaryEntry, type OpenFolder, type ReferenceNote, type StyleProfile, type Template, type WorkspaceChangedEvent } from '../api/workspace'
import { editor } from './editor.svelte'
import { settings } from './settings.svelte'

class Workspace {
  folder = $state<OpenFolder>()
  recentFolders = $state<string[]>([])
  folders = $state<Folder[]>([])
  documents = $state<Document[]>([])
  templates = $state<Template[]>([])
  styles = $state<StyleProfile[]>([])
  glossary = $state<GlossaryEntry[]>([])
  references = $state<ReferenceNote[]>([])
  project = $derived(this.folder?.workspace)
  projectId = $derived(this.project?.id ?? null)
  document = $derived(editor.draft?.document)
  loading = $state(true)
  switching = $state(false)
  error = $state('')
  private refreshId = 0

  connect() {
    const disconnect = onWorkspaceChanged(change => {
      void this.refresh(change)
      if (change.operation === 'update_settings' || change.entityIds?.some(id => settings.has(id))) {
        void settings.load()
      }
    })
    void this.refresh()
    void settings.load()
    return disconnect
  }

  async refresh(change?: WorkspaceChangedEvent) {
    const request = ++this.refreshId
    try {
      const [folder, recent] = await Promise.all([workspace.GetOpenFolder(), workspace.ListRecentFolders()])
      const projectId = folder.workspace.id
      const [tree, templates, styles, glossary, references] = await Promise.all([
        listTree(projectId),
        library.ListTemplates(projectId),
        library.ListStyles(projectId),
        library.ListGlossary(projectId),
        library.ListReferences(projectId),
      ])
      if (request !== this.refreshId) return
      this.folder = folder
      this.recentFolders = recent ?? []
      this.error = ''
      this.folders = tree.folders
      this.documents = tree.documents
      this.templates = templates ?? []
      this.styles = styles ?? []
      this.glossary = glossary ?? []
      this.references = references ?? []
      const active = this.document
      if (!active || active.projectId !== projectId) return
      const visible = this.documents.find(item => item.id === active.id)
      await editor.reconcile(active.id, visible && Math.max(visible.version, change?.versions?.[active.id] ?? 0), projectId)
      if (request !== this.refreshId) return
      if (change?.documentIds?.includes(active.id) && editor.revisionDocumentId === active.id) await editor.listRevisions()
    } catch (cause) {
      if (request === this.refreshId) this.error = errorMessage(cause)
    } finally {
      if (request === this.refreshId) this.loading = false
    }
  }

  async openFolder(path = '') {
    if (this.switching || (path && path === this.folder?.path)) return
    this.switching = true
    const previous = this.folder?.path
    try {
      if (!await editor.flush()) return
      const opened = await workspace.OpenFolder(path)
      if (!opened || opened.path === previous) return
      await editor.open(null)
      await this.refresh()
    } catch (cause) {
      this.error = errorMessage(cause)
    } finally {
      this.switching = false
    }
  }

  async refreshFolder() {
    try {
      await this.refresh(await workspace.RefreshVault())
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async selectDocument(id: string | null) {
    if (this.switching) return
    this.switching = true
    try {
      if (await editor.open(id)) await this.refresh()
    } catch (cause) {
      this.error = errorMessage(cause)
    } finally {
      this.switching = false
    }
  }
}

export const studio = new Workspace()
