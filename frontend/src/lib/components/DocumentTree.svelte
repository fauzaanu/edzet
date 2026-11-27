<script lang="ts">
  import { t } from '../i18n.svelte'
  import { ArrowDown, ArrowUp, BookOpen, Ellipsis, FileText, Folder as FolderIcon, FolderOpen, FolderPlus, Mail, Newspaper, Pencil, Plus, StickyNote, Trash2 } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { DocumentKind, listTree, record, workspace, type Document, type Folder, type Project } from '../api/workspace'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { tick } from 'svelte'
  import Modal from './Modal.svelte'

  let { onselected, oncreated, renameId, onrenamestart }: {
    onselected?: () => void
    oncreated?: (id: string) => void
    renameId?: string
    onrenamestart?: () => void
  } = $props()
  type Target = { type: 'project'; row: Project } | { type: 'folder'; row: Folder } | { type: 'document'; row: Document }
  type Action = 'new_project' | 'manage' | 'delete'
  let action = $state<Action | null>(null)
  let target = $state<Target | null>(null)
  let name = $state('')
  let renaming = $state<Extract<Target, { type: 'folder' | 'document' }> | null>(null)
  let renameInput = $state<HTMLInputElement>()
  const renameLabel = $derived(t('rename'))
  let destination = $state('')
  let destinationProject = $state('')
  let collapsed = $state<Record<string, boolean>>({})
  let busy = $state(false)
  let error = $state('')
  let moveFolders = $state<Folder[]>([])
  let folderRequest = 0

  const actionTitles = $derived({
    new_project: t('newProject'),
    manage: t('manage'),
    delete: t('deleteItem'),
  })

  const manageTitles = $derived({
    project: t('manageProject'),
    folder: t('manageFolder'),
    document: t('manageDocument'),
  })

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
        error = editor.error || t('resolveFirst')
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

  function createProject(event: SubmitEvent) {
    event.preventDefault()
    const title = name.trim()
    if (!title) return
    void run(async () => {
      const project = await workspace.CreateProject({ ...record(), name: title, defaultStyleId: null })
      await studio.selectProject(project.id)
    })
  }

  function uniqueName(base: string, names: string[]) {
    const taken = new Set(names)
    let candidate = base
    for (let index = 2; taken.has(candidate); index++) candidate = `${base} ${index}`
    return candidate
  }

  async function createInTree(type: 'folder' | 'document', parent: string | null) {
    const projectId = studio.projectId
    if (!projectId) return
    const result: { item?: NonNullable<typeof renaming> } = {}
    await run(async () => {
      if (projectId !== studio.projectId) return false
      if (type === 'folder') {
        const siblings = studio.folders.filter(item => item.parentId === parent)
        const row = await workspace.CreateFolder({ ...record(), projectId, parentId: parent,
          name: uniqueName(t('newFolder'), siblings.map(item => item.name)), position: atEnd(siblings) })
        result.item = { type, row }
      } else {
        const siblings = studio.documents.filter(item => item.folderId === parent)
        const row = await writing.CreateDocument({ ...record(), projectId, folderId: parent,
          title: uniqueName(t('newDocument'), siblings.map(item => item.title)), position: atEnd(siblings),
          body: '', kind: DocumentKind.DocumentNote, customTypeId: null, styleId: null })
        result.item = { type, row }
        await studio.selectDocument(row.id)
      }
      if (parent) collapsed[parent] = false
    })
    const item = result.item
    if (!item || studio.projectId !== projectId) return
    if (item.type === 'document' && oncreated && editor.draft?.document.id === item.row.id) oncreated(item.row.id)
    else await beginRename(item)
  }

  async function beginRename(item: NonNullable<typeof renaming>) {
    if (busy) return
    renaming = item
    error = ''
    await tick()
    renameInput?.focus()
    renameInput?.select()
  }

  $effect(() => {
    if (!renameId || busy) return
    const row = studio.documents.find(item => item.id === renameId)
    if (!row) return
    for (let parent = row.folderId; parent;) {
      collapsed[parent] = false
      parent = studio.folders.find(folder => folder.id === parent)?.parentId ?? null
    }
    onrenamestart?.()
    void beginRename({ type: 'document', row })
  })

  function finishRename(value: string, cancel = false) {
    const item = renaming
    if (!item) return
    renaming = null
    const label = value.trim()
    if (cancel || !label || label === (item.type === 'folder' ? item.row.name : item.row.title)) return
    void run(async () => {
      if (item.type === 'folder') await workspace.UpdateFolder({ ...item.row, name: label }, item.row.version)
      else if (item.row.id === editor.draft?.document.id) {
        if (!await editor.mutate(row => writing.UpdateDocument({ ...row, title: label }, row.version))) {
          error = editor.error
          return false
        }
      } else await writing.UpdateDocument({ ...item.row, title: label }, item.row.version)
    })
  }

  async function select(id: string) {
    if (studio.switching) return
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
            error = editor.error || t('resolveFirst')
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

{#snippet inlineRename(value: string)}
  <input class="tree-rename" bind:this={renameInput} {value} lang="dv" dir="auto" aria-label={renameLabel}
    onblur={event => finishRename(event.currentTarget.value)}
    onkeydown={event => {
      if (event.isComposing || (event.key !== 'Enter' && event.key !== 'Escape')) return
      event.preventDefault()
      event.stopPropagation()
      const row = event.currentTarget.closest('.tree-row')
      finishRename(event.currentTarget.value, event.key === 'Escape')
      void tick().then(() => row?.querySelector<HTMLElement>('.tree-item')?.focus())
    }} />
{/snippet}

{#snippet branch(parent: string | null)}
  <ul class="tree-branch">
    {#each studio.folders.filter(item => item.parentId === parent) as folder (folder.id)}
      <li>
        <div class="tree-row">
          {#if renaming?.row.id === folder.id}
            {@render inlineRename(folder.name)}
          {:else}
          <button class="tree-item" aria-expanded={!collapsed[folder.id]} onclick={() => { collapsed[folder.id] = !collapsed[folder.id] }}>
            {#if collapsed[folder.id]}<FolderIcon size={15} strokeWidth={1.75} />{:else}<FolderOpen size={15} strokeWidth={1.75} />{/if}<bdi>{folder.name}</bdi>
          </button>
          {/if}
          <button class="icon tree-menu" disabled={busy} title={renameLabel} aria-label={renameLabel}
            onclick={() => void beginRename({ type: 'folder', row: folder })}><Pencil size={14} strokeWidth={1.75} /></button>
          <button class="icon tree-menu" disabled={busy} title={t('documentInFolder')} aria-label={t('documentInFolder') + ' · ' + folder.name}
            onclick={() => void createInTree('document', folder.id)}><Plus size={15} strokeWidth={1.75} /></button>
          <button class="icon tree-menu" disabled={busy} title={t('folderInFolder')} aria-label={t('folderInFolder') + ' · ' + folder.name}
            onclick={() => void createInTree('folder', folder.id)}><FolderPlus size={15} strokeWidth={1.75} /></button>
          <button class="icon tree-menu" title={t('manageFolder')} aria-label={t('manageFolder') + ' · ' + folder.name}
            onclick={() => open('manage', { type: 'folder', row: folder }, folder.parentId ?? '')}><Ellipsis size={16} strokeWidth={1.75} /></button>
        </div>
        {#if !collapsed[folder.id]}{@render branch(folder.id)}{/if}
      </li>
    {/each}
    {#each studio.documents.filter(item => item.folderId === parent) as document (document.id)}
      {@const DocumentIcon = documentIcons[document.kind] ?? FileText}
      <li class="tree-row" class:current={editor.draft?.document.id === document.id}>
        {#if renaming?.row.id === document.id}
          {@render inlineRename(document.title)}
        {:else}
        <button class="tree-item" aria-current={editor.draft?.document.id === document.id ? 'page' : undefined}
          onclick={() => void select(document.id)}
          ondblclick={() => void beginRename({ type: 'document', row: document })}>
          <DocumentIcon size={15} strokeWidth={1.75} /><bdi>{document.title || t('untitled')}</bdi>
        </button>
        {/if}
        <button class="icon tree-menu" disabled={busy} title={renameLabel} aria-label={renameLabel}
          onclick={() => void beginRename({ type: 'document', row: document })}><Pencil size={14} strokeWidth={1.75} /></button>
        <button class="icon tree-menu" title={t('manageDocument')} aria-label={t('manageDocument') + ' · ' + (document.title || t('untitled'))}
          onclick={() => open('manage', { type: 'document', row: document }, document.folderId ?? '')}><Ellipsis size={16} strokeWidth={1.75} /></button>
      </li>
    {/each}
  </ul>
{/snippet}

<div class="tree-project">
  <FolderIcon size={16} strokeWidth={1.75} />
  <select aria-label={t('currentProject')} title={studio.project?.name} value={studio.projectId ?? ''} dir="auto"
    disabled={studio.switching || !studio.projects.length}
    onchange={event => void studio.selectProject(event.currentTarget.value)}>
    {#if !studio.projects.length}<option value="">{t('projects')}</option>{/if}
    {#each studio.projects as project (project.id)}<option dir="auto" value={project.id}>{project.name}</option>{/each}
  </select>
  <button class="icon ghost" aria-label={t('newProject')} title={t('newProject')} onclick={() => open('new_project')}><Plus size={16} strokeWidth={1.75} /></button>
  {#if studio.project}
    {@const project = studio.project}
    <button class="icon ghost" aria-label={t('manageProject')} title={t('manageProject')} onclick={() => open('manage', { type: 'project', row: project })}><Ellipsis size={16} strokeWidth={1.75} /></button>
  {/if}
</div>
{#if studio.project}
  <div class="tree-add">
    <button disabled={busy} onclick={() => void createInTree('document', null)} title={t('createDocument')}><Plus size={15} strokeWidth={1.75} /> {t('document')}</button>
    <button disabled={busy} onclick={() => void createInTree('folder', null)} title={t('createFolder')}><FolderPlus size={15} strokeWidth={1.75} /> {t('folder')}</button>
  </div>
  {@render branch(null)}
{/if}

{#if error && !action}<p role="alert" class="error">{error}</p>{/if}

{#if action}
  <Modal title={action === 'manage' && target ? manageTitles[target.type] : actionTitles[action]} onclose={() => { if (!busy) action = null }}>
    {#if action === 'new_project'}
      <form class="form" onsubmit={createProject}>
        <label>{t('name')} <input required lang="dv" dir="auto" bind:value={name} /></label>
        <button class="primary" disabled={busy || !name.trim()}>{t('create')}</button>
      </form>
    {:else if action === 'manage' && target}
      <p dir="auto">{targetName}</p>
      {#if target.type === 'document'}
        <label>{t('destinationProject')}
          <select dir="auto" value={destinationProject} onchange={event => void changeDestination(event.currentTarget.value)}>
            {#each studio.projects as project (project.id)}<option value={project.id}>{project.name}</option>{/each}
          </select>
        </label>
      {/if}
      {#if target.type !== 'project'}
        {@const item = target}
        <label>{t('destinationFolder')}
          <select dir="auto" bind:value={destination}>
            <option value="">{t('projectRoot')}</option>
            {#each moveFolders.filter(folder => item.type !== 'folder' || !isDescendant(folder, item.row.id)) as folder (folder.id)}
              <option value={folder.id}>{folderPath(folder)}</option>
            {/each}
          </select>
        </label>
        <div class="toolbar">
          <button disabled={busy || (destinationProject === studio.projectId && (destination || null) === (item.type === 'folder' ? item.row.parentId : item.row.folderId))}
            onclick={() => void move()}>{t('move')}</button>
          <button class="icon" title={t('moveUp')} aria-label={t('moveUp')} disabled={busy || orderIndex <= 0} onclick={() => void reorder(-1)}><ArrowUp size={15} strokeWidth={1.75} /></button>
          <button class="icon" title={t('moveDown')} aria-label={t('moveDown')} disabled={busy || orderIndex < 0 || orderIndex >= orderLength - 1} onclick={() => void reorder(1)}><ArrowDown size={15} strokeWidth={1.75} /></button>
        </div>
      {/if}
      <button class="danger" disabled={busy} onclick={() => { action = 'delete' }}><Trash2 size={15} strokeWidth={1.75} /> {t('delete')}</button>
    {:else if action === 'delete'}
      <p><bdi>{targetName}</bdi>{target?.type !== 'document' ? ' ' + t('andContents') : ''} · {t('confirmDelete')}</p>
      <div class="toolbar">
        <button disabled={busy} onclick={() => { action = 'manage' }}>{t('back')}</button>
        <button class="danger" disabled={busy} onclick={() => void remove()}><Trash2 size={15} strokeWidth={1.75} /> {t('delete')}</button>
      </div>
    {/if}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
  </Modal>
{/if}

<style>
  .tree-rename { flex: 1; min-inline-size: 0; padding-inline: 6px; }
</style>
