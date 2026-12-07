import { t } from '../i18n.svelte'
import { errorMessage } from '../api/errors'
import { library, listTree, onWorkspaceChanged, workspace, type Document, type Folder, type FolderCard, type OpenFolder, type StyleProfile, type Template, type WorkspaceChangedEvent } from '../api/workspace'
import { hooks, pluginDocument } from '../plugins/core.svelte'
import { editor } from './editor.svelte'
import { settings } from './settings.svelte'

class Workspace {
  folder = $state<OpenFolder>()
  recentFolders = $state<string[]>([])
  /** Opened folders in the order they were added; only the active card is the open vault. */
  cards = $state<FolderCard[]>([])
  folders = $state<Folder[]>([])
  documents = $state<Document[]>([])
  templates = $state<Template[]>([])
  styles = $state<StyleProfile[]>([])
  project = $derived(this.folder?.workspace)
  projectId = $derived(this.project?.id ?? null)
  document = $derived(editor.draft?.document)
  loading = $state(true)
  switching = $state(false)
  error = $state('')
  importError = $state('')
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
      const [folder, recent, cards] = await Promise.all([workspace.GetOpenFolder(), workspace.ListRecentFolders(), workspace.ListFolderCards()])
      const projectId = folder.workspace.id
      const [tree, templates, styles] = await Promise.all([
        listTree(projectId),
        library.ListTemplates(projectId),
        library.ListStyles(projectId),
      ])
      if (request !== this.refreshId) return
      const previous = this.folder?.path === folder.path && this.projectId === projectId ? this.documents : null
      this.folder = folder
      this.recentFolders = recent ?? []
      this.cards = cards ?? []
      this.error = ''
      this.folders = tree.folders
      this.documents = tree.documents
      this.announce(previous, tree.documents)
      this.templates = templates ?? []
      this.styles = styles ?? []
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

  /** Fires vault:open for a newly opened folder, or document:create and document:delete for changes in it. */
  private announce(previous: Document[] | null, current: Document[]) {
    if (!previous) {
      const folder = this.folder
      if (folder) void hooks.doAction('vault:open', { path: folder.path, name: folder.name, projectId: folder.workspace.id })
      return
    }
    if (!hooks.hasAction('document:create') && !hooks.hasAction('document:delete')) return
    const before = new Map(previous.map(item => [item.id, item]))
    for (const item of current) {
      if (!before.delete(item.id)) void hooks.doAction('document:create', pluginDocument(item))
    }
    for (const item of before.values()) void hooks.doAction('document:delete', pluginDocument(item))
  }

  async openFolder(path = '') {
    if (this.switching || (path && path === this.folder?.path)) return
    this.switching = true
    this.importError = ''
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

  /**
   * Takes a folder card off the sidebar without touching its files. Removing the
   * active card first switches to the next available card.
   */
  async removeCard(path: string) {
    if (this.switching) return
    if (path === this.folder?.path) {
      const index = this.cards.findIndex(card => card.path === path)
      const next = [...this.cards.slice(index + 1), ...this.cards.slice(0, index).reverse()].find(card => !card.missing)
      if (!next) return
      await this.openFolder(next.path)
      if (this.folder?.path === path) return
    }
    try {
      await workspace.RemoveFolderCard(path)
      await this.refresh()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async refreshFolder() {
    try {
      await this.refresh(await workspace.RefreshVault())
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async importDocuments(files?: File[], folderId = '') {
    if (this.switching || !this.folder) return false
    this.switching = true
    this.importError = ''
    let imported: Document | null = null
    try {
      if (!await editor.flush()) return false
      if (!files) {
        imported = await workspace.ImportDocument(folderId, '')
      } else {
        for (const file of files) {
          try {
            if (!/\.(pdf|docx?|rtf|odt|webarchive|html?|md|markdown|txt|edzet|fuse|dives)$/i.test(file.name)) {
              throw new Error(t('importFileType'))
            }
            if (file.size > 16 * 1024 * 1024) throw new Error(t('importFileTooLarge'))
            const encoded = await new Promise<string>((resolve, reject) => {
              const reader = new FileReader()
              reader.onload = () => resolve(String(reader.result).split(',', 2)[1])
              reader.onerror = () => reject(new Error(t('importReadFailed')))
              reader.onabort = () => reject(new Error(t('importReadFailed')))
              reader.readAsDataURL(file)
            })
            imported = await workspace.ImportDocumentBytes(folderId, file.name, encoded)
          } catch (cause) {
            this.importError = file.name + ' · ' + errorMessage(cause)
          }
        }
      }
      if (!imported || !await editor.open(imported.id)) return false
      await this.refresh()
      return true
    } catch (cause) {
      this.importError = errorMessage(cause)
      return false
    } finally {
      this.switching = false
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
