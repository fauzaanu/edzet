import { errorMessage } from '../api/errors'
import { contentTypes, library, listTree, onWorkspaceChanged, workspace, type ContentType, type Document, type Folder, type GlossaryEntry, type Project, type ReferenceNote, type StyleProfile, type Template, type WorkspaceChangedEvent } from '../api/workspace'
import { editor } from './editor.svelte'
import { settings } from './settings.svelte'

class Workspace {
  projects = $state<Project[]>([])
  folders = $state<Folder[]>([])
  documents = $state<Document[]>([])
  contentTypes = $state<ContentType[]>([])
  templates = $state<Template[]>([])
  styles = $state<StyleProfile[]>([])
  glossary = $state<GlossaryEntry[]>([])
  references = $state<ReferenceNote[]>([])
  projectId = $state<string | null>(null)
  project = $derived(this.projects.find(item => item.id === this.projectId))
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
      const projects = await workspace.ListProjects() ?? []
      const projectId = projects.some(item => item.id === this.projectId) ? this.projectId : projects[0]?.id ?? null
      const [tree, templates, styles, glossary, references, types] = await Promise.all([
        projectId ? listTree(projectId) : { folders: [], documents: [] },
        library.ListTemplates(projectId),
        library.ListStyles(projectId),
        library.ListGlossary(projectId),
        library.ListReferences(projectId),
        contentTypes.list(projectId),
      ])
      if (request !== this.refreshId) return
      this.projects = projects
      this.projectId = projectId
      this.folders = tree.folders
      this.documents = tree.documents
      this.templates = templates ?? []
      this.styles = styles ?? []
      this.glossary = glossary ?? []
      this.references = references ?? []
      this.contentTypes = types ?? []
      const active = this.document
      if (!active || (this.switching && active.projectId !== projectId)) return
      const visible = this.documents.find(item => item.id === active.id)
      await editor.reconcile(active.id, visible && Math.max(visible.version, change?.versions?.[active.id] ?? 0))
      if (request !== this.refreshId) return
      const actualProject = editor.draft?.document.projectId
      if (actualProject && !editor.conflict && actualProject !== projectId && projects.some(item => item.id === actualProject)) {
        this.projectId = actualProject
        await this.refresh()
      }
      if (change?.documentIds?.includes(active.id) && editor.revisionDocumentId === active.id) await editor.listRevisions()
    } catch (cause) {
      if (request === this.refreshId) this.error = errorMessage(cause)
    } finally {
      if (request === this.refreshId) this.loading = false
    }
  }

  async selectProject(id: string) {
    if (this.projectId === id || this.switching) return
    this.switching = true
    try {
      if (!await editor.open(null)) return
      this.projectId = id
      this.loading = true
      this.folders = []
      this.documents = []
      await this.refresh()
    } catch (cause) {
      this.error = errorMessage(cause)
    } finally {
      this.switching = false
    }
  }

  async selectDocument(id: string) {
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
