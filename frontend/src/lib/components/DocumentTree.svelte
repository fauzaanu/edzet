<script lang="ts">
  import { ArrowDown, ArrowUp, BookOpen, Ellipsis, FileText, Folder as FolderIcon, FolderOpen, FolderPlus, Mail, Newspaper, Plus, StickyNote, Trash2 } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { DocumentKind, listTree, record, workspace, type Document, type Folder, type Project } from '../api/workspace'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import Modal from './Modal.svelte'

  let { onselected }: { onselected?: () => void } = $props()
  type Target = { type: 'project'; row: Project } | { type: 'folder'; row: Folder } | { type: 'document'; row: Document }
  type Action = 'new_project' | 'new_folder' | 'new_document' | 'manage' | 'delete'
  let action = $state<Action | null>(null)
  let target = $state<Target | null>(null)
  let name = $state('')
  let kind = $state(DocumentKind.DocumentNote)
  let destination = $state('')
  let destinationProject = $state('')
  let collapsed = $state<Record<string, boolean>>({})
  let busy = $state(false)
  let error = $state('')
  let moveFolders = $state<Folder[]>([])
  let folderRequest = 0

  const kinds = [
    [DocumentKind.DocumentLetter, 'ސިޓީ'],
    [DocumentKind.DocumentStory, 'ވާހަކަ'],
    [DocumentKind.DocumentEssay, 'މަޒުމޫނު'],
    [DocumentKind.DocumentArticle, 'ލިޔުން'],
    [DocumentKind.DocumentNote, 'ނޯޓު'],
  ] as const

  const actionTitles: Record<Action, string> = {
    new_project: 'އައު ޕްރޮޖެކްޓް',
    new_folder: 'އައު ފޯލްޑަރ',
    new_document: 'އައު ލިޔުން',
    manage: 'ބެލެހެއްޓުން',
    delete: 'ފުހެލުން',
  }

  const manageTitles: Record<Target['type'], string> = {
    project: 'ޕްރޮޖެކްޓް ބެލެހެއްޓުން',
    folder: 'ފޯލްޑަރ ބެލެހެއްޓުން',
    document: 'ލިޔުން ބެލެހެއްޓުން',
  }

  const documentIcons: Partial<Record<DocumentKind, typeof FileText>> = {
    [DocumentKind.DocumentLetter]: Mail,
    [DocumentKind.DocumentStory]: BookOpen,
    [DocumentKind.DocumentEssay]: FileText,
    [DocumentKind.DocumentArticle]: Newspaper,
    [DocumentKind.DocumentNote]: StickyNote,
  }

  function open(next: Action, item: Target | null = null, parent = '') {
    target = item
    destination = parent
    destinationProject = studio.projectId ?? ''
    moveFolders = studio.folders
    name = ''
    kind = DocumentKind.DocumentNote
    error = ''
    action = next
  }

  async function changeDestination(projectId: string) {
    destinationProject = projectId
    destination = ''
    moveFolders = []
    const request = ++folderRequest
    try {
      const tree = await listTree(projectId)
      if (request === folderRequest) moveFolders = tree.folders
    } catch (cause) {
      if (request === folderRequest) error = errorMessage(cause)
    }
  }

  function isDescendant(folder: Folder, ancestor: string): boolean {
    if (folder.id === ancestor) return true
    const parent = studio.folders.find(item => item.id === folder.parentId)
    return parent ? isDescendant(parent, ancestor) : false
  }

  function folderPath(folder: Folder): string {
    const parent = moveFolders.find(item => item.id === folder.parentId)
    return parent ? folderPath(parent) + ' / ' + folder.name : folder.name
  }

  const atEnd = (items: { position: number }[]) => Math.max(-1, ...items.map(item => item.position)) + 1

  async function run(operation: () => Promise<boolean | void>) {
    if (busy) return
    busy = true
    error = ''
    try {
      if (!await editor.flush()) {
        error = editor.error || 'ފުރަތަމަ ލިޔުމުގެ ތަފާތު ހައްލުކުރޭ.'
        return
      }
      if (await operation() === false) return
      await studio.refresh()
      action = null
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  function create(event: SubmitEvent) {
    event.preventDefault()
    const projectId = studio.projectId
    const folderId = destination || null
    const title = name.trim()
    if (!title) return
    void run(async () => {
      if (action === 'new_project') {
        const project = await workspace.CreateProject({ ...record(), name: title, defaultStyleId: null })
        await studio.selectProject(project.id)
      } else if (projectId && action === 'new_folder') {
        await workspace.CreateFolder({ ...record(), projectId, parentId: folderId, name: title,
          position: atEnd(studio.folders.filter(item => item.parentId === folderId)) })
        if (folderId) collapsed[folderId] = false
      } else if (projectId && action === 'new_document') {
        const document = await writing.CreateDocument({ ...record(), projectId, folderId, kind, title,
          body: '', styleId: null, position: atEnd(studio.documents.filter(item => item.folderId === folderId)) })
        if (folderId) collapsed[folderId] = false
        await select(document.id)
      }
    })
  }

  async function select(id: string) {
    await studio.selectDocument(id)
    if (editor.draft?.document.id === id) onselected?.()
  }

  async function move() {
    if (!target || target.type === 'project') return
    const item = target
    const parentId = destination || null
    await run(async () => {
      if (item.type === 'folder') {
        await workspace.MoveFolder({ id: item.row.id, version: item.row.version, parentId,
          position: atEnd(studio.folders.filter(folder => folder.parentId === parentId)) })
      } else {
        const active = editor.draft?.document.id === item.row.id
        const moveDocument = async (document: Document) => {
          const siblings = await writing.ListDocuments(destinationProject, parentId)
          return writing.MoveDocument({ id: document.id, version: document.version, projectId: destinationProject,
            folderId: parentId, position: atEnd(siblings ?? []) })
        }
        if (active) {
          const moved = await editor.mutate(moveDocument)
          if (!moved) {
            error = editor.error || 'ފުރަތަމަ ލިޔުމުގެ ތަފާތު ހައްލުކުރޭ.'
            return false
          }
          if (destinationProject !== studio.projectId) {
            await studio.selectProject(destinationProject)
            await studio.selectDocument(item.row.id)
          }
        } else await moveDocument(item.row)
      }
      if (parentId) collapsed[parentId] = false
    })
  }

  function siblings(item: Target) {
    if (item.type === 'folder') return studio.folders.filter(folder => folder.parentId === item.row.parentId)
    if (item.type === 'document') return studio.documents.filter(document => document.folderId === item.row.folderId)
    return []
  }

  async function reorder(offset: number) {
    if (!target || target.type === 'project' || !studio.projectId) return
    const item = target
    const parentId = item.type === 'folder' ? item.row.parentId : item.row.folderId
    const projectId = studio.projectId
    await run(async () => {
      const list = siblings(item).map(row => ({
        id: row.id,
        version: editor.draft?.document.id === row.id ? editor.draft.document.version : row.version,
      }))
      const index = list.findIndex(row => row.id === item.row.id)
      const destinationIndex = index + offset
      if (index < 0 || destinationIndex < 0 || destinationIndex >= list.length) return
      const [entry] = list.splice(index, 1)
      list.splice(destinationIndex, 0, entry)
      const order = { projectId, parentId, items: list }
      if (item.type === 'folder') await workspace.ReorderFolders(order)
      else await writing.ReorderDocuments(order)
    })
  }

  async function remove() {
    if (!target) return
    const item = target
    await run(async () => {
      const { id, version } = item.row
      if (item.type === 'project') await workspace.DeleteProject(id, version)
      else if (item.type === 'folder') await workspace.DeleteFolder(id, version)
      else if (editor.draft?.document.id === id) {
        if (!await editor.mutate(async document => { await writing.DeleteDocument(id, document.version) })) {
          error = editor.error
          return false
        }
      } else await writing.DeleteDocument(id, version)
    })
  }

  let orderIndex = $derived(target ? siblings(target).findIndex(item => item.id === target?.row.id) : -1)
  let orderLength = $derived(target ? siblings(target).length : 0)
  let targetName = $derived(target?.type === 'document' ? target.row.title : target?.row.name)
</script>

{#snippet branch(parent: string | null)}
  <ul class="tree-branch">
    {#each studio.folders.filter(item => item.parentId === parent) as folder (folder.id)}
      <li>
        <div class="tree-row">
          <button class="tree-item" aria-expanded={!collapsed[folder.id]} onclick={() => { collapsed[folder.id] = !collapsed[folder.id] }}>
            {#if collapsed[folder.id]}<FolderIcon size={15} strokeWidth={1.75} />{:else}<FolderOpen size={15} strokeWidth={1.75} />{/if}<bdi>{folder.name}</bdi>
          </button>
          <button class="icon tree-menu" title="މި ފޯލްޑަރުގައި ލިޔުމެއް ހަދާ" aria-label={folder.name + ' ގައި ލިޔުމެއް ހަދާ'}
            onclick={() => open('new_document', null, folder.id)}><Plus size={15} strokeWidth={1.75} /></button>
          <button class="icon tree-menu" title="ފޯލްޑަރ ބެލެހެއްޓުން" aria-label={folder.name + ' ބެލެހެއްޓުން'}
            onclick={() => open('manage', { type: 'folder', row: folder }, folder.parentId ?? '')}><Ellipsis size={16} strokeWidth={1.75} /></button>
        </div>
        {#if !collapsed[folder.id]}{@render branch(folder.id)}{/if}
      </li>
    {/each}
    {#each studio.documents.filter(item => item.folderId === parent) as document (document.id)}
      {@const DocumentIcon = documentIcons[document.kind] ?? FileText}
      <li class="tree-row" class:current={editor.draft?.document.id === document.id}>
        <button class="tree-item" aria-current={editor.draft?.document.id === document.id ? 'page' : undefined}
          disabled={studio.switching} onclick={() => void select(document.id)}>
          <DocumentIcon size={15} strokeWidth={1.75} /><bdi>{document.title || 'ސުރުޚީއެއް ނެތް'}</bdi>
        </button>
        <button class="icon tree-menu" title="ލިޔުން ބެލެހެއްޓުން" aria-label={(document.title || 'ސުރުޚީއެއް ނެތް') + ' ބެލެހެއްޓުން'}
          onclick={() => open('manage', { type: 'document', row: document }, document.folderId ?? '')}><Ellipsis size={16} strokeWidth={1.75} /></button>
      </li>
    {/each}
  </ul>
{/snippet}

<div class="tree-project">
  <FolderIcon size={16} strokeWidth={1.75} />
  <select aria-label="މިހާރުގެ ޕްރޮޖެކްޓް" title={studio.project?.name} value={studio.projectId ?? ''} dir="auto"
    disabled={studio.switching || !studio.projects.length}
    onchange={event => void studio.selectProject(event.currentTarget.value)}>
    {#if !studio.projects.length}<option value="">ޕްރޮޖެކްޓްތައް</option>{/if}
    {#each studio.projects as project (project.id)}<option dir="auto" value={project.id}>{project.name}</option>{/each}
  </select>
  <button class="icon ghost" aria-label="އައު ޕްރޮޖެކްޓް" title="އައު ޕްރޮޖެކްޓް" onclick={() => open('new_project')}><Plus size={16} strokeWidth={1.75} /></button>
  {#if studio.project}
    {@const project = studio.project}
    <button class="icon ghost" aria-label="ޕްރޮޖެކްޓް ބެލެހެއްޓުން" title="ޕްރޮޖެކްޓް ބެލެހެއްޓުން" onclick={() => open('manage', { type: 'project', row: project })}><Ellipsis size={16} strokeWidth={1.75} /></button>
  {/if}
</div>
{#if studio.project}
  <div class="tree-add">
    <button onclick={() => open('new_document')} title="އައު ލިޔުމެއް ހަދާ"><Plus size={15} strokeWidth={1.75} /> ލިޔުން</button>
    <button onclick={() => open('new_folder')} title="އައު ފޯލްޑަރެއް ހަދާ"><FolderPlus size={15} strokeWidth={1.75} /> ފޯލްޑަރ</button>
  </div>
  {@render branch(null)}
{/if}

{#if action}
  <Modal title={action === 'manage' && target ? manageTitles[target.type] : actionTitles[action]} onclose={() => { if (!busy) action = null }}>
    {#if action.startsWith('new_')}
      <form class="form" onsubmit={create}>
        <label>{action === 'new_document' ? 'ސުރުޚީ' : 'ނަން'} <input required lang="dv" dir="auto" bind:value={name} /></label>
        {#if action === 'new_document'}
          <label>ބާވަތް
            <select bind:value={kind}>
              {#each kinds as [id, thaana]}<option value={id}>{thaana}</option>{/each}
            </select>
          </label>
        {/if}
        {#if action !== 'new_project'}
          <label>ފޯލްޑަރ
            <select dir="auto" bind:value={destination}>
              <option value="">ޕްރޮޖެކްޓްގެ މައި ޖާގަ</option>
              {#each studio.folders as folder (folder.id)}<option value={folder.id}>{folder.name}</option>{/each}
            </select>
          </label>
        {/if}
        <button class="primary" disabled={busy || !name.trim()}>ހަދާ</button>
      </form>
    {:else if action === 'manage' && target}
      <p dir="auto">{targetName}</p>
      {#if target.type === 'folder'}
        {@const folderId = target.row.id}
        <div class="toolbar">
          <button onclick={() => open('new_document', null, folderId)}><Plus size={15} strokeWidth={1.75} /> ލިޔުން</button>
          <button onclick={() => open('new_folder', null, folderId)}><FolderPlus size={15} strokeWidth={1.75} /> ފޯލްޑަރ</button>
        </div>
      {/if}
      {#if target.type === 'document'}
        <label>ގެންދާ ޕްރޮޖެކްޓް
          <select dir="auto" value={destinationProject} onchange={event => void changeDestination(event.currentTarget.value)}>
            {#each studio.projects as project (project.id)}<option value={project.id}>{project.name}</option>{/each}
          </select>
        </label>
      {/if}
      {#if target.type !== 'project'}
        {@const item = target}
        <label>ގެންދާ ފޯލްޑަރ
          <select dir="auto" bind:value={destination}>
            <option value="">ޕްރޮޖެކްޓްގެ މައި ޖާގަ</option>
            {#each moveFolders.filter(folder => item.type !== 'folder' || !isDescendant(folder, item.row.id)) as folder (folder.id)}
              <option value={folder.id}>{folderPath(folder)}</option>
            {/each}
          </select>
        </label>
        <div class="toolbar">
          <button disabled={busy || (destinationProject === studio.projectId && (destination || null) === (item.type === 'folder' ? item.row.parentId : item.row.folderId))}
            onclick={() => void move()}>ބަދަލުކުރޭ</button>
          <button class="icon" title="މައްޗަށް ޖައްސާ" aria-label="މައްޗަށް ޖައްސާ" disabled={busy || orderIndex <= 0} onclick={() => void reorder(-1)}><ArrowUp size={15} strokeWidth={1.75} /></button>
          <button class="icon" title="ތިރިއަށް ޖައްސާ" aria-label="ތިރިއަށް ޖައްސާ" disabled={busy || orderIndex < 0 || orderIndex >= orderLength - 1} onclick={() => void reorder(1)}><ArrowDown size={15} strokeWidth={1.75} /></button>
        </div>
      {/if}
      <button class="danger" disabled={busy} onclick={() => { action = 'delete' }}><Trash2 size={15} strokeWidth={1.75} /> ފުހެލާ</button>
    {:else if action === 'delete'}
      <p><bdi>{targetName}</bdi>{target?.type !== 'document' ? ' އަދި އޭގެ ތެރޭގައިވާ ތަކެތި' : ''} ފުހެލަންވީތަ؟</p>
      <div class="toolbar">
        <button disabled={busy} onclick={() => { action = 'manage' }}>ފަހަތަށް</button>
        <button class="danger" disabled={busy} onclick={() => void remove()}><Trash2 size={15} strokeWidth={1.75} /> ފުހެލާ</button>
      </div>
    {/if}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
  </Modal>
{/if}
