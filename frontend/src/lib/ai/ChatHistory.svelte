<script lang="ts">
  import { Archive, ArchiveRestore, Clock3, Check, FileText, Folder, Globe, Layers, MessageSquarePlus, Pencil, Presentation, Search, Sheet, Trash2, X } from '@lucide/svelte'
  import { tick, untrack } from 'svelte'
  import { chat, type Thread } from '../api/chat'
  import { errorMessage } from '../api/errors'
  import { deleteAnchor, type DeleteAnchor } from '../components/deleteAnchor'
  import Modal from '../components/Modal.svelte'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { chatThreads, modelLabel } from '../stores/chatThreads.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { chatScopeKind, type ChatScopeKind } from './chatScope'

  /** The chats of the current project (or standalone unlinked chats): search, switch, rename, archive and delete. */
  let { projectId, activeThreadId, unlinked = false, onclose, onopen, onnew, onnewunlinked }: {
    projectId: string
    activeThreadId: string
    unlinked?: boolean
    onclose: () => void
    onopen: (thread: Thread) => void
    onnew: () => void
    onnewunlinked?: () => void
  } = $props()

  const PAGE = 30
  let query = $state('')
  let archived = $state(false)
  let showUnlinked = $state(untrack(() => unlinked || !projectId))
  const listingUnlinked = $derived(showUnlinked || !projectId)
  let items = $state<Thread[]>([])
  let nextCursor = $state('')
  let loading = $state(true)
  let loadingMore = $state(false)
  let error = $state('')
  let renaming = $state('')
  let renameText = $state('')
  let renameField = $state<HTMLInputElement>()
  let busy = $state('')
  let pendingDelete = $state<{ thread: Thread; subagents: number | null; anchor: DeleteAnchor } | null>(null)
  let deleting = $state(false)
  let request = 0

  function listRequest(cursor: string) {
    if (listingUnlinked) {
      return {
        projectId: '', documentId: '', unlinked: true, allDocuments: true, query: query.trim(),
        includeSubagents: false, includeArchived: archived, cursor, limit: PAGE,
      }
    }
    return {
      projectId, documentId: '', allDocuments: true, query: query.trim(),
      includeSubagents: false, includeArchived: archived, cursor, limit: PAGE,
    }
  }

  async function load() {
    const token = ++request
    loading = true
    try {
      const page = await chat.ListThreads(listRequest(''))
      if (token !== request) return
      items = page.items ?? []
      nextCursor = page.nextCursor ?? ''
      error = ''
    } catch (cause) {
      if (token === request) error = errorMessage(cause)
    } finally {
      if (token === request) loading = false
    }
  }

  async function more() {
    if (!nextCursor || loadingMore) return
    const token = request
    loadingMore = true
    try {
      const page = await chat.ListThreads(listRequest(nextCursor))
      if (token !== request) return
      const known = new Set(items.map(item => item.id))
      items = [...items, ...(page.items ?? []).filter(item => !known.has(item.id))]
      nextCursor = page.nextCursor ?? ''
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      loadingMore = false
    }
  }

  // Typing waits a moment; a filter change or a stored change reads at once.
  let typed = ''
  $effect(() => {
    void [projectId, listingUnlinked, archived, chatThreads.revision]
    const text = query
    if (text === typed) {
      void load()
      return
    }
    typed = text
    const timer = setTimeout(() => void load(), 180)
    return () => clearTimeout(timer)
  })

  function documentLabel(thread: Thread) {
    const listed = studio.documents.find(item => item.id === thread.documentId)
    if (listed) return listed.title.trim() || 'Untitled'
    if (browserStore.activeFile?.id === thread.documentId) {
      return browserStore.activeFile.title.trim() || 'Untitled'
    }
    return 'Untitled'
  }

  function documentKind(thread: Thread): ChatScopeKind {
    if (!thread.documentId) return 'vault'
    const listed = studio.documents.find(item => item.id === thread.documentId)
    if (listed) return chatScopeKind(listed.kind)
    if (browserStore.activeFile?.id === thread.documentId) return 'browser'
    return 'document'
  }

  function when(thread: Thread) {
    const at = Date.parse(thread.lastMessageAt || thread.updatedAt || thread.createdAt)
    if (!Number.isFinite(at)) return ''
    const minutes = Math.max(0, Math.round((Date.now() - at) / 60_000))
    if (minutes < 1) return 'Just now'
    if (minutes < 60) return `${minutes}m ago`
    const hours = Math.round(minutes / 60)
    if (hours < 24) return `${hours}h ago`
    const days = Math.round(hours / 24)
    if (days < 7) return `${days}d ago`
    return new Date(at).toLocaleDateString('en', { month: 'short', day: 'numeric', year: 'numeric' })
  }

  const count = (thread: Thread) => thread.messageCount === 1 ? '1 message' : `${thread.messageCount} messages`

  function replace(thread: Thread) {
    items = thread.archivedAt && !archived ? items.filter(item => item.id !== thread.id)
      : items.map(item => item.id === thread.id ? thread : item)
  }

  async function act(thread: Thread, action: () => Promise<Thread>) {
    if (busy) return
    busy = thread.id
    error = ''
    try {
      replace(await action())
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = ''
    }
  }

  async function startRename(thread: Thread) {
    renaming = thread.id
    renameText = thread.title
    await tick()
    renameField?.focus()
    renameField?.select()
  }

  async function saveRename(thread: Thread) {
    const title = renameText.trim()
    renaming = ''
    if (!title || title === thread.title) return
    await act(thread, () => chatThreads.rename(thread.id, title))
  }

  function renameKey(event: KeyboardEvent, thread: Thread) {
    if (event.isComposing) return
    if (event.key === 'Enter') {
      event.preventDefault()
      void saveRename(thread)
    } else if (event.key === 'Escape') {
      // Leaves the rename, not the dialog.
      event.preventDefault()
      event.stopPropagation()
      renaming = ''
    }
  }

  async function askDelete(thread: Thread, anchor: DeleteAnchor) {
    pendingDelete = { thread, subagents: null, anchor }
    try {
      const tasks = await chat.ListSubagents(thread.id) ?? []
      if (pendingDelete?.thread.id === thread.id) pendingDelete.subagents = tasks.length
    } catch {
      if (pendingDelete?.thread.id === thread.id) pendingDelete.subagents = 0
    }
  }

  async function confirmDelete() {
    const target = pendingDelete?.thread
    if (!target || deleting) return
    deleting = true
    error = ''
    try {
      await chatThreads.remove(target.id)
      items = items.filter(item => item.id !== target.id)
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      deleting = false
      pendingDelete = null
    }
  }

  function deleteSummary(target: { thread: Thread; subagents: number | null }) {
    const parts = [count(target.thread)]
    if (target.subagents) parts.push(target.subagents === 1 ? '1 sub-agent thread' : `${target.subagents} sub-agent threads`)
    return parts.join(' and ')
  }
</script>

<Modal title="Chat history" {onclose}>
  {#snippet actions()}
    <button type="button" class="ghost sm new-chat" title={projectId ? 'Start a new chat in this folder' : 'Start a new unlinked chat'}
      onclick={projectId ? onnew : (onnewunlinked ?? onnew)}>
      <MessageSquarePlus size={14} strokeWidth={1.9} aria-hidden="true" /> New chat
    </button>
  {/snippet}

  <div class="history" lang="en" dir="ltr">
    <div class="filters">
      <label class="search">
        <Search size={14} strokeWidth={1.9} aria-hidden="true" />
        <input type="search" bind:value={query} dir="auto" placeholder={listingUnlinked ? 'Search unlinked chats' : 'Search chats'} aria-label="Search chats" autocomplete="off" spellcheck="false" />
      </label>
      {#if projectId}
        <button type="button" class="ghost sm" aria-pressed={showUnlinked} title="Show standalone chats not linked to a folder" onclick={() => { showUnlinked = !showUnlinked }}>
          <Layers size={13} strokeWidth={1.9} aria-hidden="true" /> Unlinked
        </button>
      {/if}
      <button type="button" class="ghost sm" aria-pressed={archived} title="Also list archived chats" onclick={() => { archived = !archived }}>
        <Archive size={13} strokeWidth={1.9} aria-hidden="true" /> Show archived
      </button>
    </div>

    {#if error}<p class="error" role="alert" dir="auto">{error}</p>{/if}

    {#if items.length}
      <ul class="threads" aria-label="Chats" aria-busy={loading}>
        {#each items as thread (thread.id)}
          {@const current = thread.id === activeThreadId}
          {@const running = !!chatThreads.runs[thread.id]}
          <li class="thread" class:current class:dim={!!thread.archivedAt}>
            {#if renaming === thread.id}
              <form class="rename" onsubmit={event => { event.preventDefault(); void saveRename(thread) }}>
                <input bind:this={renameField} bind:value={renameText} dir="auto" maxlength="200" aria-label="Chat title"
                  onkeydown={event => renameKey(event, thread)} />
                <button type="submit" class="ghost sm icon" title="Save title" aria-label="Save title"><Check size={14} strokeWidth={2} /></button>
                <button type="button" class="ghost sm icon" title="Cancel rename" aria-label="Cancel rename" onclick={() => { renaming = '' }}>
                  <X size={14} strokeWidth={2} />
                </button>
              </form>
            {:else}
              <button type="button" class="open" aria-current={current ? 'true' : undefined} title="Open this chat" onclick={() => onopen(thread)}>
                <span class="title" dir="auto">{thread.title.trim() || 'New chat'}</span>
                <span class="meta">
                  {#if thread.harness}
                    <span class="provider" aria-hidden="true"><ProviderIcon provider={thread.harness} size={13} /></span>
                    <span class="model" dir="auto">{modelLabel(thread.harness, thread.model)}</span>
                  {/if}
                  {#if !thread.projectId}
                    <span class="where" title="Standalone chat not linked to a folder">
                      <Layers size={11} strokeWidth={1.9} aria-hidden="true" />
                      <span>Unlinked</span>
                    </span>
                  {:else if thread.documentId}
                    {@const kind = documentKind(thread)}
                    <span class="where" data-kind={kind} title={'Last file: ' + documentLabel(thread)}>
                      {#if kind === 'browser'}<Globe size={11} strokeWidth={1.9} aria-hidden="true" />
                      {:else if kind === 'presentation'}<Presentation size={11} strokeWidth={1.9} aria-hidden="true" />
                      {:else if kind === 'spreadsheet'}<Sheet size={11} strokeWidth={1.9} aria-hidden="true" />
                      {:else if kind === 'document'}<FileText size={11} strokeWidth={1.9} aria-hidden="true" />
                      {:else}<Folder size={11} strokeWidth={1.9} aria-hidden="true" />{/if}
                      <bdi dir="auto">{documentLabel(thread)}</bdi>
                    </span>
                  {/if}
                  <span>{count(thread)}</span>
                  <span>{when(thread)}</span>
                  {#if thread.schedule}<span class="where"><Clock3 size={12} aria-hidden="true" />Scheduled</span>{/if}
                  {#if current}<span class="flag">Open now</span>{/if}
                  {#if running}<span class="flag">Working</span>{/if}
                  {#if thread.archivedAt}<span class="flag">Archived</span>{/if}
                </span>
              </button>
              <div class="row-actions">
                <button type="button" class="ghost sm icon" title="Rename chat" aria-label={'Rename ' + (thread.title || 'chat')}
                  disabled={busy === thread.id} onclick={() => void startRename(thread)}><Pencil size={14} strokeWidth={1.9} /></button>
                {#if thread.archivedAt}
                  <button type="button" class="ghost sm icon" title="Unarchive chat" aria-label={'Unarchive ' + (thread.title || 'chat')}
                    disabled={busy === thread.id} onclick={() => void act(thread, () => chatThreads.archive(thread.id, false))}>
                    <ArchiveRestore size={14} strokeWidth={1.9} />
                  </button>
                {:else}
                  <button type="button" class="ghost sm icon" title={running ? 'This chat is working' : 'Archive chat'}
                    aria-label={'Archive ' + (thread.title || 'chat')} disabled={busy === thread.id || running}
                    onclick={() => void act(thread, () => chatThreads.archive(thread.id, true))}><Archive size={14} strokeWidth={1.9} /></button>
                {/if}
                <button type="button" class="ghost sm icon danger" title={running ? 'This chat is working' : 'Delete chat'}
                  aria-label={'Delete ' + (thread.title || 'chat')} disabled={busy === thread.id || running}
                  onclick={event => void askDelete(thread, deleteAnchor(event, event.currentTarget))}><Trash2 size={14} strokeWidth={1.9} /></button>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
      {#if nextCursor}
        <button type="button" class="ghost sm more" disabled={loadingMore} onclick={() => void more()}>Load more</button>
      {/if}
    {:else if loading}
      <p class="note">Loading chats…</p>
    {:else if !error}
      <p class="note">{query.trim() ? 'No chats match this search.' : listingUnlinked ? (archived ? 'No unlinked chats yet.' : 'No unlinked chats yet. Archived chats are hidden.') : archived ? 'No chats here yet.' : 'No chats here yet. Archived chats are hidden.'}</p>
    {/if}

    {#if onnewunlinked}
      <div class="unlinked-foot">
        <span class="unlinked-hint">{listingUnlinked ? 'Standalone chats can work across folders. Folder-linked chats are recommended.' : 'Need a cross-folder chat?'}</span>
        <button type="button" class="ghost sm unlinked-new"
          title="Start a standalone chat that can work across folders (folder-linked chats are recommended)"
          onclick={onnewunlinked}>
          <Layers size={13} strokeWidth={1.9} aria-hidden="true" /> New unlinked chat
        </button>
      </div>
    {/if}
  </div>
</Modal>

{#if pendingDelete}
  {@const target = pendingDelete}
  <Modal title="Delete chat" deleteFrom={target.anchor} onclose={() => { if (!deleting) pendingDelete = null }}>
    <div class="confirm">
      <p>Delete <bdi class="name" dir="auto">{target.thread.title.trim() || 'this chat'}</bdi>?</p>
      <p class="note">
        {#if target.subagents === null}Checking for sub-agent threads…
        {:else}Deleting it also removes {deleteSummary(target)}. This cannot be undone.{/if}
      </p>
    </div>
    {#snippet footer()}
      <button type="button" disabled={deleting} onclick={() => { pendingDelete = null }}>Cancel</button>
      <button type="button" class="danger solid" disabled={deleting || target.subagents === null} onclick={() => void confirmDelete()}>Delete chat</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .history { display: grid; gap: 12px; min-inline-size: 0; }
  .filters { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
  .search {
    flex: 1 1 10rem;
    display: flex;
    align-items: center;
    gap: 7px;
    min-inline-size: 0;
    min-block-size: var(--h-control);
    padding-inline: 10px;
    block-size: var(--h-control);
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--muted);
  }
  .search:focus-within { border-color: var(--field-line); background: var(--paper); box-shadow: var(--sheen); }
  .search input[type="search"] {
    min-block-size: 0;
    block-size: 100%;
    color: var(--ink);
    flex: 1 1 auto;
    min-inline-size: 0;
    padding: 0;
    border: 0;
    background: transparent;
    font-size: var(--fs-13);
  }
  .search input:focus-visible { outline: none; }
  .filters button { gap: 5px; font-size: var(--fs-12); white-space: nowrap; }
  .new-chat { gap: 5px; color: var(--accent); }
  .filters button.sm { padding-inline: 7px; }
  @media (max-width: 560px) {
    .search { flex-basis: 100%; }
  }

  .threads { display: grid; grid-template-columns: minmax(0, 1fr); gap: 2px; margin: 0; padding: 4px; border-radius: var(--r-card); box-shadow: var(--raise-1); background: var(--paper); list-style: none; }
  .thread { display: flex; flex: none; align-items: center; gap: 4px; min-inline-size: 0; border-radius: 8px; }
  .thread:hover, .thread:focus-within { background: var(--hover); }
  .thread.current { background: var(--selection); }
  .thread.dim .title { color: var(--muted); }
  .open {
    flex: 1 1 auto;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    justify-items: start;
    gap: 2px;
    min-inline-size: 0;
    block-size: auto;
    padding: 7px 10px;
    border-radius: 8px;
    background: transparent;
    text-align: start;
  }
  .open:hover:not(:disabled) { background: transparent; }
  .title {
    max-inline-size: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
    unicode-bidi: plaintext;
  }
  .title:dir(rtl), .where :global(bdi:dir(rtl)) { font-family: var(--writing-font); }
  .meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 2px 8px;
    max-inline-size: 100%;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 400;
  }
  .provider { display: inline-grid; place-items: center; }
  .model { max-inline-size: 12rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .where {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    max-inline-size: 13rem;
    min-inline-size: 0;
  }
  .where :global(svg) { flex: none; color: var(--quiet); }
  .where bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .flag { color: var(--accent); font-weight: 500; }
  .row-actions { display: flex; flex: none; gap: 0; padding-inline-end: 4px; }
  .row-actions button { color: var(--muted); }
  .row-actions button:hover:not(:disabled) { color: var(--ink); }
  .row-actions button.danger:hover:not(:disabled) { color: var(--danger); }
  .rename { flex: 1 1 auto; display: flex; align-items: center; gap: 4px; min-inline-size: 0; padding: 4px 4px 4px 8px; }
  .rename input { flex: 1 1 auto; background: var(--elevated); border-color: var(--field-line); min-inline-size: 0; font-size: var(--fs-13); }
  .more { justify-self: center; color: var(--muted); }
  .unlinked-foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
    padding-block-start: 8px;
    border-block-start: 1px solid var(--line);
  }
  .unlinked-hint {
    color: var(--quiet);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .unlinked-new {
    gap: 5px;
    color: var(--muted);
    font-size: var(--fs-12);
    white-space: nowrap;
  }
  .unlinked-new:hover:not(:disabled) { color: var(--ink); }
  .note { margin: 0; color: var(--muted); font-size: var(--fs-13); }
  .error { margin: 0; font-size: var(--fs-13); }
  .confirm { display: grid; gap: 8px; padding-block-start: 8px; }
  .confirm p { margin: 0; }
  .name { font-weight: 600; }
</style>
