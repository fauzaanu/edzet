<script lang="ts">
  import { ArrowUp, FileText, Image as ImageIcon, Paperclip, Plus, Square, X } from '@lucide/svelte'
  import { tick } from 'svelte'
  import { ai, type ChatAttachment, type ChatMessage, type Scope } from '../api/ai'
  import { errorMessage } from '../api/errors'
  import Popover from '../components/Popover.svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { assistant, type Activity } from '../stores/assistant.svelte'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { providers, type HarnessId } from './providers'
  import RunActivity from './RunActivity.svelte'

  type FileLabel = Pick<ChatAttachment, 'name' | 'kind'>
  type Message = ChatMessage & { files?: FileLabel[]; activity?: Activity[]; error?: string }
  type Conversation = {
    messages: Message[]
    sessions: Partial<Record<HarnessId, string>>
    text: string
    files: ChatAttachment[]
    pending?: boolean
    staging?: boolean
    runId?: string
    harness?: HarnessId
    error?: string
  }

  let { open, onclose, onsetup }: { open: boolean; onclose: () => void; onsetup: () => void } = $props()
  const heightKey = 'fusedocs.chat.height'
  const minHeight = 190
  const fileLimit = 8
  let viewportHeight = $state(window.innerHeight)
  const maxHeight = $derived(Math.max(minHeight, viewportHeight - 180))
  let requestedHeight = $state(readHeight())
  const height = $derived(Math.max(minHeight, Math.min(requestedHeight, maxHeight)))
  let resizeStart: { y: number; height: number; pointer: number } | undefined
  let prompt = $state<HTMLTextAreaElement>()
  let timeline = $state<HTMLDivElement>()
  let follow = true
  let dragging = $state(false)

  let conversations = $state<Record<string, Conversation>>({})
  const scope: Scope = $derived({
    projectId: studio.document?.projectId ?? studio.projectId ?? '',
    documentId: studio.document?.id ?? '',
  })
  const key = $derived('fusedocs.chat.v1.' + JSON.stringify([scope.projectId, scope.documentId]))
  const conversation = $derived(conversations[key])
  const run = $derived(conversation?.runId ? assistant.runs[conversation.runId] : undefined)
  const provider = $derived(providers.find(item => item.id === assistant.defaultProvider))
  const model = $derived(provider ? assistant.selectedModel(provider.id) : '')
  const modelLabel = $derived(provider ? assistant.modelChoices(provider.id).find(item => item.id === model)?.label ?? model : '')

  $effect(() => {
    const currentKey = key
    if (!conversations[currentKey]) conversations[currentKey] = load(currentKey)
    follow = true
    dragging = false
  })

  $effect(() => {
    for (const [storageKey, thread] of Object.entries(conversations)) {
      if (!thread.runId || !thread.harness) continue
      const result = assistant.runs[thread.runId]
      if (!result) continue
      if (result.sessionId && thread.sessions[thread.harness] !== result.sessionId) {
        thread.sessions[thread.harness] = result.sessionId
        save(storageKey, thread)
      }
      if (!result.settled) continue
      const error = result.error || (result.status === 'cancelled' ? 'Stopped' : '')
      if (result.text || error || result.activity.length) {
        thread.messages = [...thread.messages, { role: 'assistant', text: result.text,
          activity: $state.snapshot(result.activity), error }].slice(-50)
      }
      const id = thread.runId
      thread.runId = undefined
      save(storageKey, thread)
      assistant.discardInline(id)
    }
  })

  $effect(() => {
    void [key, conversation?.messages.length, run?.sequence, open]
    if (open && follow) void tick().then(() => {
      if (timeline && follow) timeline.scrollTop = timeline.scrollHeight
    })
  })

  export async function focusComposer() {
    await tick()
    prompt?.focus({ preventScroll: true })
  }

  /** Starts a message for the user to finish. Text already in the composer is kept. */
  export async function prime(text: string) {
    await tick()
    const thread = conversation
    if (thread && !thread.pending && !thread.text.trim()) thread.text = text
    await focusComposer()
    const end = prompt?.value.length ?? 0
    prompt?.setSelectionRange(end, end)
  }

  function readHeight() {
    try {
      const saved = Number(localStorage.getItem(heightKey))
      if (Number.isFinite(saved) && saved >= minHeight) return saved
    } catch { /* Use the default size. */ }
    return 320
  }

  function rememberHeight() {
    try { localStorage.setItem(heightKey, String(requestedHeight)) } catch { /* Keep the session size. */ }
  }

  function beginResize(event: PointerEvent) {
    if (event.button !== 0) return
    resizeStart = { y: event.clientY, height, pointer: event.pointerId }
    if (event.currentTarget instanceof HTMLElement) event.currentTarget.setPointerCapture(event.pointerId)
  }

  function moveResize(event: PointerEvent) {
    if (resizeStart?.pointer !== event.pointerId) return
    requestedHeight = Math.max(minHeight, Math.min(maxHeight, resizeStart.height + resizeStart.y - event.clientY))
  }

  function endResize() {
    if (!resizeStart) return
    resizeStart = undefined
    rememberHeight()
  }

  function resizeKey(event: KeyboardEvent) {
    const heights: Record<string, number> = { ArrowUp: height + 16, ArrowDown: height - 16, Home: minHeight, End: maxHeight }
    if (!(event.key in heights)) return
    event.preventDefault()
    requestedHeight = Math.max(minHeight, Math.min(maxHeight, heights[event.key]))
    rememberHeight()
  }

  function load(storageKey: string): Conversation {
    const empty: Conversation = { messages: [], sessions: {}, text: '', files: [] }
    try {
      const saved = JSON.parse(localStorage.getItem(storageKey) ?? 'null') as
        (Partial<Conversation> & { antigravityProtocol?: string }) | null
      if (Array.isArray(saved?.messages)) empty.messages = saved.messages.slice(-50)
      for (const { id } of providers) {
        if (id === 'antigravity' && saved?.antigravityProtocol !== 'acp') continue
        const session = saved?.sessions?.[id]
        if (typeof session === 'string') empty.sessions[id] = session
      }
    } catch { /* Start a new conversation if storage is unavailable. */ }
    return empty
  }

  function save(storageKey: string, thread: Conversation) {
    try {
      localStorage.setItem(storageKey, JSON.stringify({
        messages: thread.messages, sessions: thread.sessions, antigravityProtocol: 'acp',
      }))
    } catch { /* Keep the conversation in memory. */ }
  }

  function newChat() {
    if (!conversation || conversation.pending || conversation.staging || conversation.runId) return
    conversation.messages = []
    conversation.sessions = {}
    conversation.text = ''
    conversation.files = []
    conversation.error = ''
    save(key, conversation)
    void focusComposer()
  }

  function attach(action: (thread: Conversation) => Promise<void>) {
    const thread = conversation
    if (!thread || thread.staging || thread.pending || thread.runId) return
    if (thread.files.length >= fileLimit) {
      thread.error = 'Attach up to eight files per message.'
      return
    }
    thread.staging = true
    thread.error = ''
    void action(thread).catch(cause => { thread.error = errorMessage(cause) }).finally(() => {
      thread.staging = false
    })
  }

  function addFiles(thread: Conversation, pointers: ChatAttachment[]) {
    const space = fileLimit - thread.files.length
    thread.files.push(...pointers.slice(0, space))
    if (pointers.length > space) thread.error = 'Attach up to eight files per message.'
  }

  function pickFiles() {
    attach(async thread => {
      addFiles(thread, await ai.PickChatAttachments() ?? [])
    })
  }

  function stageFiles(files: File[]) {
    if (!files.length) return
    attach(async thread => {
      const space = fileLimit - thread.files.length
      for (const file of files.slice(0, space)) {
        try {
          const data = await readFile(file)
          thread.files.push(await ai.StageChatAttachmentBytes(file.name, data))
        } catch (cause) {
          thread.error = errorMessage(cause)
        }
      }
      if (files.length > space) thread.error = 'Attach up to eight files per message.'
    })
  }

  function readFile(file: File) {
    if (file.size > 16 * 1024 * 1024) return Promise.reject(new Error('Attachments must be 16 MiB or smaller.'))
    return new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result).split(',', 2)[1])
      reader.onerror = () => reject(reader.error)
      reader.onabort = () => reject(new Error('Attachment read cancelled.'))
      reader.readAsDataURL(file)
    })
  }

  function paste(event: ClipboardEvent) {
    const clipboard = event.clipboardData
    if (!clipboard) return
    const files = clipboard.files.length ? Array.from(clipboard.files)
      : Array.from(clipboard.items).flatMap(item => item.getAsFile() ?? [])
    const images = files.filter(file => file.type.startsWith('image/')).map(file => {
      if (/\.(png|jpe?g|gif|webp)$/i.test(file.name)) return file
      const ext = file.type.split('/')[1]
      return new File([file], 'screenshot.' + ext, { type: file.type })
    })
    if (!images.length) return
    event.preventDefault()
    stageFiles(images)
  }

  function dragOver(event: DragEvent) {
    if (!event.dataTransfer?.types.includes('Files')) return
    event.preventDefault()
    dragging = !!conversation && !conversation.staging && !conversation.pending && !conversation.runId
    event.dataTransfer.dropEffect = dragging ? 'copy' : 'none'
  }

  function drop(event: DragEvent) {
    const files = Array.from(event.dataTransfer?.files ?? [])
    if (!files.length) return
    event.preventDefault()
    dragging = false
    stageFiles(files)
  }

  function history(messages: Message[]): ChatMessage[] {
    const encoder = new TextEncoder()
    const recent: ChatMessage[] = []
    let bytes = 0
    for (const { role, text } of [...messages].reverse()) {
      if (!text.trim()) continue
      bytes += encoder.encode(text).length
      if (bytes > 1 << 20) break
      recent.push({ role, text })
    }
    return recent.reverse()
  }

  async function send() {
    const thread = conversation
    const storageKey = key
    const target = scope
    if (!thread || thread.pending || thread.staging || thread.runId || studio.switching) return
    if (!thread.text.trim() && !thread.files.length) return
    thread.pending = true
    thread.error = ''
    try {
      if (!assistant.harnesses) await assistant.detect()
      const harness = assistant.defaultProvider
      if (!harness) {
        if (key === storageKey && open) onsetup()
        return
      }
      if (target.documentId && (key !== storageKey || !await editor.flush() || key !== storageKey)) {
        thread.error = editor.error || 'Save the document before starting a chat turn.'
        return
      }
      const text = thread.text.trim()
      const files = $state.snapshot(thread.files)
      const id = await assistant.startChat({
        scope: target, harness, model: assistant.selectedModel(harness), sessionId: thread.sessions[harness] ?? '',
        message: text, attachments: files, history: harness === 'openrouter' ? history(thread.messages) : [],
      })
      thread.harness = harness
      thread.runId = id
      thread.messages = [...thread.messages, { role: 'user', text, files: files.map(({ name, kind }) => ({ name, kind })) }].slice(-50)
      thread.text = ''
      thread.files = []
      if (key === storageKey) follow = true
      save(storageKey, thread)
    } catch (cause) {
      thread.error = errorMessage(cause)
    } finally {
      thread.pending = false
    }
  }

  function composerKey(event: KeyboardEvent) {
    if (event.key !== 'Enter' || event.shiftKey || event.isComposing) return
    event.preventDefault()
    if (!event.repeat) void send()
  }
</script>

<svelte:window bind:innerHeight={viewportHeight} />

<section id="bottom-chat" class="bottom-chat" aria-label="AI Chat" hidden={!open} style:--chat-height={height + 'px'}>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (A movable ARIA separator takes focus and arrow keys.) -->
  <div class="resize" role="separator" tabindex="0" aria-label="Chat height" aria-orientation="horizontal"
    aria-valuemin={minHeight} aria-valuemax={maxHeight} aria-valuenow={height}
    onkeydown={resizeKey} onpointerdown={beginResize} onpointermove={moveResize} onlostpointercapture={endResize}></div>
  <header>
    <strong>Chat</strong>
    <div class="header-actions">
      <button class="ghost" title="New conversation" disabled={!!conversation?.runId || conversation?.pending || conversation?.staging} onclick={newChat}><Plus size={14} /> New</button>
      <button class="ghost icon" title="Close chat" aria-label="Close chat" onclick={onclose}><X size={16} /></button>
    </div>
  </header>

  <!-- svelte-ignore a11y_no_noninteractive_tabindex (Keep the scrollable timeline keyboard reachable in WebKit.) -->
  <div class="timeline" bind:this={timeline} role="log" aria-label="Conversation" aria-live="off" tabindex="0"
    onscroll={() => { if (timeline) follow = timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight < 48 }}>
    {#each conversation?.messages ?? [] as message}
      <article class:user={message.role === 'user'} aria-label={message.role === 'user' ? 'You' : 'Assistant'}>
        {#if message.files?.length}
          <div class="files">{#each message.files as file}{@render fileLabel(file)}{/each}</div>
        {/if}
        {#if message.activity?.length}<RunActivity items={message.activity} live={false} />{/if}
        {#if message.text}
          {#if message.role === 'user'}<p class="user-text" dir="auto">{message.text}</p>
          {:else}<MarkdownContent text={message.text} />{/if}
        {/if}
        {#if message.error}<p class="error" dir="auto">{message.error}</p>{/if}
      </article>
    {/each}
    {#if run && !run.settled}
      <article aria-label="Assistant">
        <RunActivity items={run.activity} live />
        {#if run.text}<MarkdownContent text={run.text} />{/if}
        {#if run.connectionError || run.error}<p role="alert" class="error" dir="auto">{run.connectionError || run.error}</p>{/if}
      </article>
    {/if}
  </div>

  {#if conversation}
    <form class="composer" class:dragging onsubmit={event => { event.preventDefault(); void send() }}
      onpaste={paste} ondragover={dragOver} ondrop={drop} ondragleave={event => {
        if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) dragging = false
      }}>
      {#if conversation.files.length}
        <div class="files">
          {#each conversation.files as file, index (file.path)}
            <div class="file-chip">
              {@render fileLabel(file)}
              <button type="button" class="ghost icon" aria-label={'Remove ' + file.name} title="Remove attachment"
                disabled={conversation.pending} onclick={() => conversation.files.splice(index, 1)}><X size={12} /></button>
            </div>
          {/each}
        </div>
      {/if}
      <div class="grow">
        <div aria-hidden="true">{conversation.text + '\u200b'}</div>
        <textarea bind:this={prompt} bind:value={conversation.text} rows="1" dir="auto"
          aria-label="Chat message" placeholder="Ask anything… attach PDFs, screenshots, or reference your document"
          onkeydown={composerKey} readonly={conversation.pending}></textarea>
      </div>
      {#if conversation.error}<p class="error" role="alert" dir="auto">{conversation.error}</p>{/if}
      <div class="composer-actions">
        <button class="ghost icon" type="button" aria-label="Attach files" title="Attach files"
          disabled={conversation.staging || conversation.pending || !!conversation.runId} onclick={pickFiles}>
          <Paperclip size={17} />
        </button>
        <div class="send-actions">
          <Popover label="Provider and model" triggerClass="ghost provider" width="18rem" disabled={conversation.pending || !!conversation.runId}>
            {#snippet trigger()}
              <span dir="auto">{provider ? provider.label + ' · ' + (modelLabel || 'Default') : 'AI Setup'}</span>
            {/snippet}
            {#snippet children(close)}
              <div class="provider-options">
                <label>Provider
                  <select value={provider?.id ?? ''} onchange={event => {
                    const harness = event.currentTarget.value as HarnessId
                    if (harness) {
                      assistant.setProvider(harness)
                      void assistant.discover(harness)
                    }
                  }}>
                    <option value="" disabled>Select a provider</option>
                    {#each providers as item (item.id)}
                      <option value={item.id} disabled={!assistant.available(item.id)}>{item.label}</option>
                    {/each}
                  </select>
                </label>
                {#if provider}
                  {@const active = provider.id}
                  <label>Model
                    <select value={model} onfocus={() => void assistant.discover(active)}
                      onchange={event => assistant.setModel(active, event.currentTarget.value)}>
                      <option value="">Default</option>
                      {#each assistant.modelChoices(active) as item (item.id)}
                        <option value={item.id}>{item.label}</option>
                      {/each}
                    </select>
                  </label>
                {/if}
                <button class="ghost" type="button" onclick={() => { close(); onsetup() }}>AI Setup</button>
              </div>
            {/snippet}
          </Popover>
          {#if run && !run.settled}
            <button class="send" type="button" aria-label="Stop" title="Stop" disabled={run.stopRequested}
              onclick={() => void assistant.stop(run.id)}><Square size={14} fill="currentColor" /></button>
          {:else}
            <button class="send" type="submit" aria-label="Send" title="Send"
              disabled={conversation.staging || conversation.pending || studio.switching || (!conversation.text.trim() && !conversation.files.length)}>
              <ArrowUp size={17} strokeWidth={2.5} />
            </button>
          {/if}
        </div>
      </div>
    </form>
  {/if}
</section>

{#snippet fileLabel(file: FileLabel)}
  <span class="file-label" title={file.name}>
    {#if file.kind === 'image'}<ImageIcon size={13} />{:else}<FileText size={13} />{/if}
    <bdi>{file.name}</bdi>
  </span>
{/snippet}

<style>
  .bottom-chat {
    position: relative;
    block-size: var(--chat-height);
    min-block-size: 0;
    display: grid;
    grid-template-rows: auto minmax(0, 1fr) auto;
    padding: 8px clamp(12px, 3vw, 36px) 10px;
    background: var(--chrome);
    border-block-start: 1px solid var(--bezel);
  }
  .resize {
    position: absolute;
    z-index: 1;
    inset: -4px 0 auto;
    block-size: 12px;
    display: grid;
    place-items: center;
    cursor: row-resize;
    touch-action: none;
  }
  .resize::after {
    content: '';
    inline-size: 36px;
    block-size: 3px;
    border-radius: 4px;
    background: var(--field-line);
  }
  .resize:hover::after, .resize:focus-visible::after { background: var(--quiet); }
  header, .timeline, .composer {
    inline-size: 100%;
    max-inline-size: 850px;
    justify-self: center;
  }
  header, .header-actions, .composer-actions, .send-actions, .file-chip, .file-label {
    display: flex;
    align-items: center;
  }
  header, .composer-actions { justify-content: space-between; }
  header { padding-inline: 6px 2px; min-block-size: 32px; font-size: .8125rem; }
  header button { min-block-size: 26px; padding-inline: 8px; color: var(--muted); font-size: .8125rem; }
  header button:hover:not(:disabled) { color: var(--ink); }
  .header-actions, .send-actions { gap: 5px; }
  .timeline { overflow: auto; overscroll-behavior: contain; padding: 4px 4px 8px; }
  article { margin-block-end: 10px; overflow-wrap: anywhere; }
  article.user {
    margin-inline-start: auto;
    inline-size: fit-content;
    max-inline-size: 88%;
    padding: 6px 10px;
    border-radius: 12px 12px 4px 12px;
    background: var(--selection);
  }
  .user-text { white-space: pre-wrap; margin: 0; }
  .composer {
    display: grid;
    gap: 4px;
    padding: 8px 8px 8px;
    border-radius: 14px;
    border: 1px solid var(--field-line);
    background: var(--paper);
    box-shadow: var(--raise-2);
    transition: border-color 120ms ease-out, box-shadow 120ms ease-out;
  }
  .composer.dragging { border-color: var(--accent); background: var(--selection); }
  .grow { position: relative; min-inline-size: 0; }
  .grow div, .grow textarea {
    padding: 3px 6px;
    min-block-size: 2rem;
    max-block-size: min(6rem, calc(var(--chat-height) - 145px));
    font: inherit;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .grow div { visibility: hidden; overflow: hidden; }
  .grow textarea {
    position: absolute;
    inset: 0;
    inline-size: 100%;
    block-size: 100%;
    display: block;
    resize: none;
    background: transparent;
  }
  .grow textarea:focus-visible { outline: none; }
  .composer:focus-within { border-color: var(--focus-ring); box-shadow: 0 0 0 3px var(--selection), var(--raise-2); }
  .files { display: flex; flex-wrap: wrap; gap: 4px; min-inline-size: 0; }
  .composer .files { max-block-size: 44px; overflow: auto; }
  .file-chip, .file-label { border-radius: 7px; min-inline-size: 0; }
  .file-chip { background: var(--surface); border: 1px solid var(--bezel); max-inline-size: 15rem; }
  .file-label { padding: 2px 5px; gap: 5px; color: var(--muted); font-size: .82rem; }
  .file-label bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .file-chip button { flex: none; min-block-size: 20px; inline-size: 20px; padding: 0; }
  .send-actions { min-inline-size: 0; }
  .send-actions :global(.provider) {
    border: 1px solid var(--bezel);
    border-radius: 999px;
    min-block-size: 28px;
    max-inline-size: min(16rem, 48vw);
    font-size: .84rem;
  }
  .send-actions :global(.provider span) { overflow: hidden; text-overflow: ellipsis; }
  .send {
    padding: 0;
    inline-size: 31px;
    block-size: 31px;
    min-block-size: 0;
    flex: none;
    border-radius: 50%;
    background: var(--accent-solid);
    color: var(--on-accent);
    box-shadow: var(--raise-1);
  }
  .send:hover:not(:disabled) { background: var(--accent-solid); filter: brightness(1.08); }
  .send:disabled { background: var(--pill); color: var(--quiet); box-shadow: none; opacity: 1; }
  .provider-options { display: grid; gap: 6px; padding: 5px; }
  .provider-options label { display: grid; gap: 2px; }
  .error { margin: 0; font-size: .86rem; }
</style>
