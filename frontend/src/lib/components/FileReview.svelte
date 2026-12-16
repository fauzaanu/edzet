<script lang="ts">
  import { onMount } from 'svelte'
  import { chat, type Thread, type Message } from '../api/chat'
  import { writing } from '../api/writing'
  import { checkPresentation } from '../api/presentations'
  import { errorMessage } from '../api/errors'
  import type { Document } from '../api/workspace'
  import Modal from './Modal.svelte'

  let { file, checks, oncount, onclose }: { file: Document; checks: boolean; oncount: (file: Document, count: number) => void; onclose: () => void } = $props()
  let threads = $state.raw<Thread[]>([])
  let messages = $state.raw<Message[]>([])
  let thread = $state.raw<Thread>()
  let findings = $state.raw<string[]>([])
  let cursor = $state('')
  let loading = $state(false)
  let error = $state('')

  // Inspect this file in isolation. Never bind the live chat or editor to it.
  async function load(next?: Thread, more = false) {
    if (loading) return
    loading = true
    error = ''
    thread = next
    if (!more) {
      cursor = ''
      messages = []
      threads = []
    }
    try {
      if (checks) {
        if (file.kind === 'presentation') {
          const report = await checkPresentation(file.id)
          findings = (report.findings ?? []).map(item =>
            (item.slideIndex >= 0 ? 'Slide ' + (item.slideIndex + 1) + ' · ' : '') + item.message)
        } else {
          const report = await writing.GetDocumentReport(file.id)
          findings = (report.warnings ?? []).map(item =>
            (item.line ? 'Line ' + item.line + ' · ' : '') + item.message)
        }
        oncount(file, findings.length)
      } else if (next) {
        const page = await chat.ListMessages(next.id, cursor, 40)
        messages = [...messages, ...(page.items ?? [])]
        cursor = page.nextCursor ?? ''
      } else {
        const page = await chat.ListThreads({ projectId: file.projectId, documentId: file.id, query: '',
          includeArchived: false, includeSubagents: false, cursor, limit: 40 })
        threads = [...threads, ...(page.items ?? [])]
        cursor = page.nextCursor ?? ''
      }
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      loading = false
    }
  }
  onMount(() => { void load() })
</script>

<Modal title={checks ? (file.kind === 'presentation' ? 'Design checks' : 'Document checks') : 'Linked chats'} {onclose}>
  <strong dir="auto">{file.title}</strong>
  {#if checks}
    <small>Last saved version</small>
    {#each findings as finding}<p dir="auto">{finding}</p>{/each}
    {#if !loading && !error && !findings.length}<p>No issues found.</p>{/if}
  {:else if thread}
    <button disabled={loading} onclick={() => void load()}>Back to chats</button>
    <h3 dir="auto">{thread.title}</h3>
    {#each messages as message (message.id)}
      <small>{message.role}</small>
      <p dir="auto">{message.text || message.error || (message.attachments?.length ? 'Attachment' : message.status)}</p>
    {/each}
    {#if !loading && !error && !messages.length}<p>No messages yet.</p>{/if}
  {:else}
    {#each threads as item (item.id)}
      <button class="thread" disabled={loading} onclick={() => void load(item)}><bdi dir="auto">{item.title || 'Untitled chat'}</bdi></button>
    {/each}
    {#if !loading && !error && !threads.length}<p>No linked chats.</p>{/if}
  {/if}
  {#if loading}<p role="status">Loading…</p>
  {:else if error}<p role="alert" class="error">{error}</p>
  {:else if cursor}<button onclick={() => void load(thread, true)}>Load more</button>{/if}
</Modal>

<style>
  .thread { justify-content: start; inline-size: 100%; white-space: normal; text-align: start; }
  p, bdi, strong, h3 { overflow-wrap: anywhere; user-select: text; }
  p { white-space: pre-wrap; }
</style>
