<script lang="ts">
  import { t } from '../i18n.svelte'
  import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, Copy, FilePlus, FileText, FileUp, Folder as FolderIcon, FolderInput,
    FolderOpen, FolderPlus, LayoutTemplate, Pencil, RefreshCw, Search, Trash2, X } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { exportDocument } from '../api/exports'
  import { DocumentKind, ExportFormat, library, record, workspace, type Document, type Folder } from '../api/workspace'
  import { hooks } from '../plugins/core.svelte'
  import { contextMenu, type MenuEntry } from '../stores/contextMenu.svelte'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { tick } from 'svelte'
  import Modal from './Modal.svelte'
  import Popover from './Popover.svelte'
  import SidebarUsage from './SidebarUsage.svelte'

  let { onimport, onexported }: {
    onimport: () => void
    onexported?: (file: { path: string; filename: string }) => void
  } = $props()

  type Target = { type: 'folder'; row: Folder } | { type: 'document'; row: Document }
  type Action = 'manage' | 'delete' | 'template'
  let action = $state<Action | null>(null)
  let target = $state<Target | null>(null)
  let renaming = $state<Target | null>(null)
  let renameInput = $state<HTMLInputElement>()
  const renameLabel = $derived(t('rename'))
  let destination = $state('')
  let collapsed = $state<Record<string, boolean>>({})
  let busy = $state(false)
  let error = $state('')
  let filtering = $state(false)
  let query = $state('')
  let filterInput = $state<HTMLInputElement>()
  let treeRoot = $state<HTMLElement>()
  let templateName = $state('')
  const needle = $derived(query.trim().toLocaleLowerCase())
  const matches = (text: string) => !needle || text.toLocaleLowerCase().includes(needle)
  // Content matches come from SearchDocuments; filenames still filter locally.
  let contentHits = $state.raw<Map<string, string>>(new Map())
  let searchRequest = 0
  const showsDocument = (item: Document) => matches(item.title || t('untitled')) || contentHits.has(item.id)
  const visibleDocuments = (parent: string | null) => studio.documents
    .filter(item => item.folderId === parent && showsDocument(item))
  const visibleFolders = $derived(studio.folders.filter(folder => !needle || matches(folder.name)
    || studio.documents.some(item => item.folderId === folder.id && showsDocument(item))))

  $effect(() => {
    const text = query.trim()
    const projectId = studio.projectId
    void studio.documents
    const request = ++searchRequest
    if (text.length < 2 || !projectId) {
      contentHits = new Map()
      return
    }
    const timer = setTimeout(async () => {
      try {
        const found = await writing.SearchDocuments(text, null, 100)
        if (request === searchRequest) contentHits = new Map((found ?? []).filter(hit => hit.bodyMatch).map(hit => [hit.id, hit.snippet]))
      } catch {
        if (request === searchRequest) contentHits = new Map()
      }
    }, 180)
    return () => clearTimeout(timer)
  })

  const actionTitles = $derived({
    manage: t('manage'),
    delete: t('deleteItem'),
    template: 'Save as template',
  })

  const manageTitles = $derived({
    folder: t('manageFolder'),
    document: t('manageDocument'),
  })

  function open(next: Action, item: Target | null = null, parent = '') {
    target = item
    destination = parent
    error = ''
    action = next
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

  function uniqueName(base: string, names: string[]) {
    const taken = new Set(names)
    let candidate = base
    for (let index = 2; taken.has(candidate); index++) candidate = `${base} ${index}`
    return candidate
  }

  async function createInTree(type: 'folder' | 'document', parent: string | null = null) {
    const projectId = studio.projectId
    if (!projectId) return
    const result: { item?: NonNullable<typeof renaming> } = {}
    await run(async () => {
      if (projectId !== studio.projectId) return false
      if (type === 'folder') {
        const siblings = studio.folders.filter(item => item.parentId === parent)
        const row = await workspace.CreateFolder({ ...record(), projectId, parentId: parent,
          name: uniqueName(t('untitledFolder'), siblings.map(item => item.name)), position: atEnd(siblings) })
        result.item = { type, row }
      } else {
        const siblings = studio.documents.filter(item => item.folderId === parent)
        const row = await writing.CreateDocument({ ...record(), projectId, folderId: parent,
          title: uniqueName(t('untitled'), siblings.map(item => item.title)), position: atEnd(siblings),
          body: '', kind: DocumentKind.DocumentNote, customTypeId: null, styleId: null })
        result.item = { type, row }
        await studio.selectDocument(row.id)
      }
      if (parent) collapsed[parent] = false
    })
    const item = result.item
    if (!item || studio.projectId !== projectId) return
    await beginRename(item)
  }

  async function beginRename(item: NonNullable<typeof renaming>) {
    if (busy) return
    renaming = item
    error = ''
    await tick()
    renameInput?.focus()
    renameInput?.select()
  }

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
  }

  async function move() {
    if (!target || !studio.projectId) return
    const projectId = studio.projectId
    const item = target
    const parentId = destination || null
    await run(async () => {
      if (item.type !== 'document') return false
      const active = editor.draft?.document.id === item.row.id
      const moveDocument = async (document: Document) => {
        const siblings = await writing.ListDocuments(projectId, parentId)
        return writing.MoveDocument({ id: document.id, version: document.version, projectId,
          folderId: parentId, position: atEnd(siblings ?? []) })
      }
      if (active) {
        const moved = await editor.mutate(moveDocument)
        if (!moved) {
          error = editor.error || t('resolveFirst')
          return false
        }
      } else await moveDocument(item.row)
      if (parentId) collapsed[parentId] = false
    })
  }

  function siblings(item: Target) {
    if (item.type === 'folder') return studio.folders.filter(folder => folder.parentId === item.row.parentId)
    if (item.type === 'document') return studio.documents.filter(document => document.folderId === item.row.folderId)
    return []
  }

  async function reorder(offset: number) {
    if (!target || !studio.projectId) return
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
      if (item.type === 'folder') await workspace.DeleteFolder(id, version)
      else if (editor.draft?.document.id === id) {
        if (!await editor.mutate(async document => { await writing.DeleteDocument(id, document.version) })) {
          error = editor.error
          return false
        }
      } else await writing.DeleteDocument(id, version)
    })
  }

  async function duplicate(document: Document) {
    await run(async () => {
      const copy = await writing.DuplicateDocument(document.id)
      if (copy.folderId) collapsed[copy.folderId] = false
    })
  }

  function askTemplate(document: Document) {
    templateName = document.title || t('untitled')
    open('template', { type: 'document', row: document })
  }

  /** Saves the document's current text, style and design as a reusable template. */
  async function saveTemplate(event: SubmitEvent) {
    event.preventDefault()
    if (!target || target.type !== 'document') return
    const id = target.row.id
    const name = templateName.trim()
    if (!name) return
    await run(async () => {
      const source = editor.draft?.document.id === id ? editor.draft.document : await writing.GetDocument(id)
      const kind = [DocumentKind.DocumentEssay, DocumentKind.DocumentArticle].includes(source.kind) ? source.kind : DocumentKind.DocumentNote
      await library.CreateTemplate({ ...record(), projectId: source.projectId, name, kind,
        content: { kind, title: source.title, body: source.body, htmlCss: source.htmlCss ?? null, direction: source.direction, styleId: source.styleId, sections: [] } })
    })
  }

  let orderIndex = $derived(target ? siblings(target).findIndex(item => item.id === target?.row.id) : -1)
  let orderLength = $derived(target ? siblings(target).length : 0)
  let targetName = $derived(target?.type === 'document' ? target.row.title : target?.row.name)

  async function toggleFilter() {
    filtering = !filtering
    if (!filtering) {
      query = ''
      return
    }
    await tick()
    filterInput?.focus()
  }

  /** Moves focus between visible rows with the arrow keys. */
  function navigate(event: KeyboardEvent) {
    const current = event.target
    if (!(current instanceof HTMLElement) || !current.matches('.tree-item') || !treeRoot) return
    const items = [...treeRoot.querySelectorAll<HTMLElement>('.tree-item')]
    const index = items.indexOf(current)
    const folder = current.dataset.folder
    let next: number | undefined
    if (event.key === 'ArrowDown') next = index + 1
    else if (event.key === 'ArrowUp') next = index - 1
    else if (event.key === 'Home') next = 0
    else if (event.key === 'End') next = items.length - 1
    else if (folder && (event.key === 'ArrowRight' || event.key === 'ArrowLeft')) {
      event.preventDefault()
      collapsed[folder] = event.key === 'ArrowLeft'
      return
    } else if (event.key === 'F2') {
      event.preventDefault()
      const row = folder ? studio.folders.find(item => item.id === folder) : studio.documents.find(item => item.id === current.dataset.document)
      if (row) void beginRename(folder ? { type: 'folder', row: row as Folder } : { type: 'document', row: row as Document })
      return
    }
    if (next === undefined) return
    event.preventDefault()
    items[Math.max(0, Math.min(next, items.length - 1))]?.focus()
  }

  async function exportFrom(document: Document, format: ExportFormat) {
    error = ''
    try {
      if (editor.draft?.document.id === document.id && !await editor.flush()) {
        error = editor.error || t('resolveBeforeExport')
        return
      }
      const result = await exportDocument(document.id, format)
      if (result.cancelled || !result.path) return
      const file = { path: result.path, filename: result.filename }
      onexported?.(file)
      void hooks.doAction('export:after', { documentId: document.id, format, ...file })
    } catch (cause) {
      error = errorMessage(cause)
    }
  }

  function documentMenu(event: MouseEvent, document: Document) {
    const item: Target = { type: 'document', row: document }
    contextMenu.open(event, [
      { label: 'Open', icon: FileText, disabled: studio.switching, run: () => select(document.id) },
      { label: t('rename'), icon: Pencil, shortcut: 'F2', disabled: busy, run: () => beginRename(item) },
      { label: 'Duplicate', icon: Copy, disabled: busy, run: () => duplicate(document) },
      { label: 'Save as template', icon: LayoutTemplate, disabled: busy, run: () => askTemplate(document) },
      'divider',
      { label: 'Export Markdown', icon: FileText, run: () => exportFrom(document, ExportFormat.ExportMarkdown) },
      { label: 'Export Word', icon: FileText, run: () => exportFrom(document, ExportFormat.ExportDOCX) },
      { label: 'Export PDF', icon: FileText, run: () => exportFrom(document, ExportFormat.ExportPDF) },
      'divider',
      { label: 'Move…', icon: FolderInput, disabled: busy, run: () => open('manage', item, document.folderId ?? '') },
      { label: t('delete'), icon: Trash2, danger: true, disabled: busy, run: () => open('delete', item) },
    ])
  }

  function folderMenu(event: MouseEvent, folder: Folder) {
    const item: Target = { type: 'folder', row: folder }
    contextMenu.open(event, [
      { label: t('newDocument'), icon: FilePlus, disabled: busy, run: () => createInTree('document', folder.id) },
      { label: t('rename'), icon: Pencil, shortcut: 'F2', disabled: busy, run: () => beginRename(item) },
      { label: 'Reorder…', icon: ArrowDown, disabled: busy, run: () => open('manage', item, folder.parentId ?? '') },
      'divider',
      { label: t('delete'), icon: Trash2, danger: true, disabled: busy, run: () => open('delete', item) },
    ])
  }

  function spaceMenu(event: MouseEvent) {
    if (event.target instanceof Element && event.target.closest('.tree-row')) return
    const ready = !!studio.project && !busy && !studio.switching
    contextMenu.open(event, [
      { label: t('newDocument'), icon: FilePlus, disabled: !ready, run: () => createInTree('document') },
      { label: t('newFolder'), icon: FolderPlus, disabled: !ready, run: () => createInTree('folder') },
      { label: t('importDocument') + '…', icon: FileUp, disabled: !ready, run: onimport },
      'divider',
      { label: t('refreshFolder'), icon: RefreshCw, disabled: !studio.folder || studio.switching, run: () => studio.refreshFolder() },
      { label: t('openFolder') + '…', icon: FolderOpen, disabled: studio.switching, run: () => studio.openFolder() },
    ] satisfies MenuEntry[])
  }
</script>

{#snippet inlineRename(value: string)}
  <input class="tree-rename" bind:this={renameInput} {value} dir="auto" aria-label={renameLabel}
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

{#snippet documents(parent: string | null)}
  {#each visibleDocuments(parent) as document (document.id)}
    {@const title = document.title || t('untitled')}
    {@const snippet = needle && !matches(title) ? contentHits.get(document.id) : undefined}
    <li class="tree-row" class:current={editor.draft?.document.id === document.id} class:with-snippet={!!snippet}
      oncontextmenu={event => documentMenu(event, document)}>
      {#if renaming?.row.id === document.id}
        {@render inlineRename(document.title)}
      {:else}
        <button class="tree-item" data-document={document.id} title={snippet ? title + ' · ' + snippet : title}
          aria-current={editor.draft?.document.id === document.id ? 'page' : undefined}
          onclick={() => void select(document.id)}
          ondblclick={() => void beginRename({ type: 'document', row: document })}>
          <span class="chevron-spacer" aria-hidden="true"></span><FileText size={14} strokeWidth={1.75} />
          {#if snippet}
            <span class="tree-label"><bdi>{title}</bdi><small class="tree-snippet" dir="auto">{snippet}</small></span>
          {:else}<bdi>{title}</bdi>{/if}
        </button>
        <span class="tree-actions">
          <button class="icon tree-menu" disabled={busy} title={renameLabel} aria-label={renameLabel + ' · ' + title}
            onclick={() => void beginRename({ type: 'document', row: document })}><Pencil size={13} strokeWidth={1.75} /></button>
          <button class="icon tree-menu" disabled={busy} title={t('delete')} aria-label={t('delete') + ' · ' + title}
            onclick={() => open('delete', { type: 'document', row: document })}><Trash2 size={13} strokeWidth={1.75} /></button>
        </span>
      {/if}
    </li>
  {/each}
{/snippet}

{#snippet tree()}
  <ul class="tree-branch" role="presentation">
    {#each visibleFolders as folder (folder.id)}
      {@const expanded = !collapsed[folder.id] || !!needle}
      <li data-import-folder={folder.id}>
        <div class="tree-row" oncontextmenu={event => folderMenu(event, folder)} role="presentation">
          {#if renaming?.row.id === folder.id}
            {@render inlineRename(folder.name)}
          {:else}
            <button class="tree-item" data-folder={folder.id} aria-expanded={expanded} title={folder.name}
              onclick={() => { collapsed[folder.id] = !collapsed[folder.id] }}
              ondblclick={() => void beginRename({ type: 'folder', row: folder })}>
              {#if expanded}<ChevronDown class="chevron" size={12} strokeWidth={2} />{:else}<ChevronRight class="chevron" size={12} strokeWidth={2} />{/if}
              {#if expanded}<FolderOpen size={14} strokeWidth={1.75} />{:else}<FolderIcon size={14} strokeWidth={1.75} />{/if}<bdi>{folder.name}</bdi>
            </button>
            <span class="tree-actions">
              <button class="icon tree-menu" disabled={busy} title={t('documentInFolder')} aria-label={t('documentInFolder') + ' · ' + folder.name}
                onclick={() => void createInTree('document', folder.id)}><FilePlus size={13} strokeWidth={1.75} /></button>
              <button class="icon tree-menu" disabled={busy} title={renameLabel} aria-label={renameLabel + ' · ' + folder.name}
                onclick={() => void beginRename({ type: 'folder', row: folder })}><Pencil size={13} strokeWidth={1.75} /></button>
              <button class="icon tree-menu" disabled={busy} title={t('delete')} aria-label={t('delete') + ' · ' + folder.name}
                onclick={() => open('delete', { type: 'folder', row: folder })}><Trash2 size={13} strokeWidth={1.75} /></button>
            </span>
          {/if}
        </div>
        {#if expanded}
          <ul class="tree-branch" role="presentation">{@render documents(folder.id)}</ul>
        {/if}
      </li>
    {/each}
    {@render documents(null)}
  </ul>
{/snippet}

<div class="document-tree">
  <div class="tree-header">
    <Popover label={t('workspaceFolders')} title={studio.folder?.path ?? t('openFolder')}
      triggerClass="ghost vault-trigger" width="17rem" disabled={busy || studio.switching}>
      {#snippet trigger()}
        <bdi>{studio.folder?.name ?? t('folder')}</bdi><ChevronDown size={12} strokeWidth={2} />
      {/snippet}
      {#snippet children(close)}
        <div class="vault-menu">
          <button class="ghost popover-row" onclick={() => { close(); void studio.openFolder() }}>
            <FolderOpen size={15} strokeWidth={1.75} /> {t('openFolder')}…
          </button>
          {#if studio.recentFolders.length}
            <span class="vault-label">{t('recentFolders')}</span>
            {#each studio.recentFolders as path (path)}
              <button class="ghost popover-row" title={path} aria-current={path === studio.folder?.path ? 'location' : undefined}
                onclick={() => { close(); void studio.openFolder(path) }}>
                <FolderIcon size={15} strokeWidth={1.75} /><bdi>{path.split('/').at(-1) || path}</bdi>
              </button>
            {/each}
          {/if}
        </div>
      {/snippet}
    </Popover>
    <div class="tree-tools">
      <button class="ghost icon" type="button" disabled={busy || !studio.project} title={t('createDocument')} aria-label={t('createDocument')}
        onclick={() => void createInTree('document')}><FilePlus size={14} strokeWidth={1.75} /></button>
      <button class="ghost icon" type="button" disabled={busy || !studio.project} title={t('createFolder')} aria-label={t('createFolder')}
        onclick={() => void createInTree('folder')}><FolderPlus size={14} strokeWidth={1.75} /></button>
      <button class="ghost icon" type="button" disabled={busy || studio.switching || !studio.folder} title={t('importDocument')} aria-label={t('importDocument')}
        onclick={onimport}><FileUp size={14} strokeWidth={1.75} /></button>
      <button class="ghost icon" type="button" aria-pressed={filtering} title="Search files and text" aria-label="Search files and text"
        onclick={() => void toggleFilter()}><Search size={14} strokeWidth={1.75} /></button>
      <button class="ghost icon" type="button" disabled={studio.switching || !studio.folder} title={t('refreshFolder')} aria-label={t('refreshFolder')}
        onclick={() => void studio.refreshFolder()}><RefreshCw size={13} strokeWidth={1.75} /></button>
    </div>
  </div>
  {#if filtering}
    <div class="tree-filter">
      <Search size={13} strokeWidth={1.75} aria-hidden="true" />
      <input bind:this={filterInput} bind:value={query} dir="auto" placeholder="Search files" aria-label="Search file names and text"
        onkeydown={event => {
          if (event.key === 'Escape') { event.preventDefault(); void toggleFilter() }
          if (event.key === 'ArrowDown') { event.preventDefault(); treeRoot?.querySelector<HTMLElement>('.tree-item')?.focus() }
        }} />
      {#if query}
        <button class="ghost icon" type="button" aria-label="Clear search" title="Clear search" onclick={() => { query = ''; filterInput?.focus() }}><X size={12} /></button>
      {/if}
    </div>
  {/if}

  <!-- svelte-ignore a11y_no_static_element_interactions (Arrow-key navigation is delegated from the row buttons.) -->
  <div class="tree-scroll" bind:this={treeRoot} onkeydown={navigate} oncontextmenu={spaceMenu}>
    {#if studio.project}{@render tree()}{/if}
    {#if needle && !visibleFolders.length && !visibleDocuments(null).length}
      <p class="tree-empty">No matching files</p>
    {/if}
    {#if error && !action}<p role="alert" class="error tree-error">{error}</p>{/if}
  </div>
  <SidebarUsage />
</div>

{#if action}
  <Modal title={action === 'manage' && target ? manageTitles[target.type] : actionTitles[action]} onclose={() => { if (!busy) action = null }}>
    {#if action === 'manage' && target}
      {@const item = target}
      <p class="manage-target" dir="auto">{targetName}</p>
      {#if item.type === 'document'}
        <label>{t('destinationFolder')}
          <select dir="auto" bind:value={destination}>
            <option value="">{t('workspaceRoot')}</option>
            {#each studio.folders as folder (folder.id)}
              <option value={folder.id}>{folder.name}</option>
            {/each}
          </select>
        </label>
      {/if}
      <div class="toolbar">
        {#if item.type === 'document'}
          <button class="primary" disabled={busy || (destination || null) === item.row.folderId}
            onclick={() => void move()}>{t('move')}</button>
        {/if}
        <button class="icon" title={t('moveUp')} aria-label={t('moveUp')} disabled={busy || orderIndex <= 0} onclick={() => void reorder(-1)}><ArrowUp size={15} strokeWidth={1.75} /></button>
        <button class="icon" title={t('moveDown')} aria-label={t('moveDown')} disabled={busy || orderIndex < 0 || orderIndex >= orderLength - 1} onclick={() => void reorder(1)}><ArrowDown size={15} strokeWidth={1.75} /></button>
      </div>
    {:else if action === 'template' && target}
      <form class="form" onsubmit={event => void saveTemplate(event)}>
        <label>{t('name')} <input dir="auto" required bind:value={templateName} /></label>
        <p class="setting-hint">Templates appear on the Start screen and in Templates.</p>
        <div class="toolbar">
          <button type="button" disabled={busy} onclick={() => { action = null }}>{t('cancel')}</button>
          <button class="primary" disabled={busy || !templateName.trim()}><LayoutTemplate size={15} strokeWidth={1.75} /> {t('save')}</button>
        </div>
      </form>
    {:else if action === 'delete'}
      <p><bdi>{targetName}</bdi>{target?.type !== 'document' ? ' ' + t('andContents') : ''} · {t('confirmDelete')}</p>
      <div class="toolbar">
        <button disabled={busy} onclick={() => { action = null }}>{t('cancel')}</button>
        <button class="danger" disabled={busy} onclick={() => void remove()}><Trash2 size={15} strokeWidth={1.75} /> {t('delete')}</button>
      </div>
    {/if}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
  </Modal>
{/if}

<style>
  .document-tree { display: flex; flex-direction: column; flex: 1; min-block-size: 0; }
  .tree-header {
    flex: none;
    display: flex;
    align-items: center;
    gap: 2px;
    min-block-size: 30px;
    padding-inline: 2px 0;
    margin-block-end: 2px;
  }
  .tree-header :global(.vault-trigger) {
    flex: 1;
    min-inline-size: 0;
    min-block-size: 26px;
    justify-content: start;
    gap: 4px;
    padding-inline: 6px;
    border-radius: 6px;
    font-size: .8125rem;
    font-weight: 650;
  }
  .tree-header :global(.vault-trigger svg) { color: var(--quiet); }
  .tree-header :global(bdi) { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tree-tools { display: flex; flex: none; gap: 0; }
  .tree-tools button { inline-size: 24px; min-block-size: 24px; border-radius: 5px; color: var(--quiet); }
  .tree-tools button:hover:not(:disabled) { color: var(--ink); }
  .tree-tools button[aria-pressed="true"] { color: var(--accent); background: var(--selection); }
  .tree-filter {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0 2px 6px;
    padding-inline: 8px 3px;
    border: 1px solid var(--field-line);
    border-radius: 7px;
    background: var(--paper);
    color: var(--quiet);
  }
  .tree-filter:focus-within { border-color: var(--focus-ring); box-shadow: 0 0 0 3px var(--selection); }
  .tree-filter input { flex: 1; min-block-size: 26px; padding: 0; background: transparent; font-size: .8125rem; color: var(--ink); }
  .tree-filter input:focus-visible { box-shadow: none; }
  .tree-filter button { inline-size: 20px; min-block-size: 20px; }
  .tree-scroll { flex: 1; min-block-size: 0; overflow: auto; padding-block-end: 8px; scrollbar-width: thin; }
  .tree-empty { padding: 8px 10px; color: var(--quiet); font-size: .8125rem; }
  .tree-label { display: grid; min-inline-size: 0; text-align: start; }
  .tree-label bdi, .tree-snippet { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tree-snippet { color: var(--quiet); font-size: .75rem; font-weight: 400; }
  .with-snippet :global(.tree-item) { min-block-size: 40px; }
  .tree-error { padding: 6px 8px; font-size: .8125rem; }
  .vault-menu { display: grid; gap: 1px; }
  .vault-menu button { min-inline-size: 0; }
  .vault-menu button[aria-current] { background: var(--hover); }
  .vault-menu bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .vault-label { padding: 8px 8px 3px; color: var(--quiet); font-size: .6875rem; font-weight: 650; letter-spacing: .05em; text-transform: uppercase; }
  .tree-rename { flex: 1; min-inline-size: 0; min-block-size: 26px; padding-inline: 8px; font-size: .8125rem; border: 1px solid var(--focus-ring); background: var(--paper); }
  .manage-target { font-weight: 600; }
</style>
