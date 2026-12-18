<script lang="ts">
  import { ArrowLeft, Ban, Check, CircleX, Clock, Loader } from '@lucide/svelte'
  import { onDestroy, tick } from 'svelte'
  import type { Subagent } from '../api/chat'
  import { errorMessage } from '../api/errors'
  import { deliveryLabel, subagentCard, type SubagentStatusIcon } from '../chat/subagentState'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import { chatThreads, modelLabel } from '../stores/chatThreads.svelte'
  import { frameTask, streamText } from './frames'
  import RunActivity from './RunActivity.svelte'

  /** A sub-agent's own thread, read-only, shown in the chat sidebar in place of the chat. */
  let { task, onback }: { task: Subagent; onback: () => void } = $props()

  const statusIcons: Record<SubagentStatusIcon, typeof Check> = { clock: Clock, loader: Loader, check: Check, 'circle-x': CircleX, ban: Ban }
  const card = $derived(subagentCard(task))
  const StatusIcon = $derived(statusIcons[card.statusIcon])
  const model = $derived(modelLabel(card.harness, card.model))
  const thread = $derived(task.childThreadId ? chatThreads.messages[task.childThreadId] : undefined)
  // The first message of the thread is the task itself, shown above.
  const entries = $derived((thread?.items ?? []).filter(entry => !(entry.role === 'user' && entry.text.trim() === task.task.trim())))
  const run = $derived.by(() => {
    const live = task.childRunId ? assistant.runs[task.childRunId] : undefined
    if (!live || live.settled) return undefined
    return entries.some(entry => entry.role === 'assistant' && entry.runId === live.id) ? undefined : live
  })
  const hasReply = $derived(entries.some(entry => entry.role === 'assistant'))
  const delivery = $derived(deliveryLabel(task))

  let scroller = $state<HTMLDivElement>()
  let back = $state<HTMLButtonElement>()
  let follow = true
  let cancelling = $state(false)
  let failure = $state('')

  let liveText = $state('')
  const frame = frameTask(() => {
    stream.flush()
    void tick().then(() => {
      if (scroller && follow) scroller.scrollTop = scroller.scrollHeight
    })
  })
  const stream = streamText(text => { liveText = text }, frame.request)
  $effect(() => { stream.push(run?.id ?? '', run?.text ?? '') })
  $effect(() => {
    void [entries.length, liveText, run?.activity.length, task.status]
    if (follow) frame.request()
  })
  onDestroy(frame.cancel)

  $effect(() => {
    if (task.childThreadId) void chatThreads.openThread(task.childThreadId)
  })
  // Keyboard focus moves into the view that replaced the chat.
  $effect(() => { back?.focus({ preventScroll: true }) })

  async function earlier() {
    if (!scroller || !task.childThreadId) return
    const before = scroller.scrollHeight
    follow = false
    if (!await chatThreads.loadOlder(task.childThreadId)) return
    await tick()
    scroller.scrollTop += scroller.scrollHeight - before
  }

  async function cancel() {
    if (cancelling) return
    cancelling = true
    failure = ''
    try {
      await chatThreads.cancelSubagent(task.taskId)
    } catch (cause) {
      failure = errorMessage(cause)
    } finally {
      cancelling = false
    }
  }
</script>

<div class="inspector" data-subagent-thread>
  <header class="chat-header">
    <button bind:this={back} type="button" class="ghost sm back" title="Back to the chat that started this task" onclick={onback}>
      <ArrowLeft size={14} strokeWidth={2} aria-hidden="true" /> Back to chat
    </button>
    <div class="target" title={model + ' · ' + card.statusLabel}>
      <span class="provider" aria-hidden="true"><ProviderIcon provider={card.harness} size={15} /></span>
      <span class="model" dir="auto">{model}</span>
      <span class="status {card.tone}" class:live={card.statusIcon === 'loader'}>
        <StatusIcon size={11} strokeWidth={2.4} aria-hidden="true" />{card.statusLabel}
      </span>
    </div>
  </header>

  <!-- svelte-ignore a11y_no_noninteractive_tabindex (Keep the scrollable thread keyboard reachable in WebKit.) -->
  <div class="scroller" bind:this={scroller} role="log" aria-label="Sub-agent thread" aria-live="off" tabindex="0"
    onscroll={() => { if (scroller) follow = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 48 }}>
    <div class="column">
      <section class="task" aria-label="Task">
        <h3 dir="auto">{card.title}</h3>
        <p class="kind">{card.roleLabel} sub-agent task</p>
        <p class="prompt" dir="auto" data-selectable>{task.task}</p>
      </section>

      {#if thread?.nextCursor}
        <button type="button" class="ghost sm earlier" disabled={thread.loadingOlder} onclick={() => void earlier()}>Load earlier</button>
      {/if}
      {#each entries as entry (entry.id)}
        {#if entry.role === 'user'}
          <p class="prompt follow-up" dir="auto" data-selectable>{entry.text}</p>
        {:else}
          <article class="reply-block" aria-label="Sub-agent reply">
            {#if entry.activity?.length}
              <RunActivity items={entry.activity} live={false} durations={entry.thoughts ?? []} />
            {/if}
            {#if entry.text}<div class="reply"><MarkdownContent text={entry.text} /></div>{/if}
            {#if entry.error}<p class="error" dir="auto" data-selectable>{entry.error}</p>{/if}
          </article>
        {/if}
      {/each}
      {#if run}
        <article class="reply-block" aria-label="Sub-agent reply" aria-busy="true">
          <RunActivity items={run.activity} live={!run.text} />
          {#if liveText}<div class="reply"><MarkdownContent text={liveText} streaming /></div>{/if}
          {#if run.connectionError || run.error}<p class="error" role="alert" dir="auto" data-selectable>{run.connectionError || run.error}</p>{/if}
        </article>
      {:else if !hasReply}
        {#if thread?.loading}
          <p class="note">Loading the thread…</p>
        {:else if card.live}
          <p class="note">{card.status === 'queued' ? 'Waiting to start.' : 'Working. Nothing to show yet.'}</p>
        {:else if task.summary}
          <article class="reply-block" aria-label="Sub-agent result">
            <div class="reply"><MarkdownContent text={task.summary} /></div>
          </article>
        {:else if !task.error}
          <p class="note">This task ended without a result.</p>
        {/if}
      {/if}
      {#if task.error && !entries.some(entry => entry.error)}<p class="error" dir="auto" data-selectable>{task.error}</p>{/if}
      {#if thread?.error}<p class="error" role="alert" dir="auto" data-selectable>{thread.error}</p>{/if}
    </div>
  </div>

  <footer class="foot" lang="en" dir="ltr">
    {#if failure}<p class="error" role="alert" dir="auto" data-selectable>{failure}</p>{/if}
    <span class="note">{card.live ? 'Read-only. The chat continues when this task finishes.' : delivery || 'Read-only.'}</span>
    {#if card.canCancel}
      <button type="button" class="sm" title="Cancel this sub-agent task" disabled={cancelling} onclick={() => void cancel()}>Cancel task</button>
    {/if}
  </footer>
</div>

<style>
  /* Fills the sidebar's three rows in place of the chat's header, timeline and composer. */
  .inspector {
    grid-row: 1 / -1;
    display: grid;
    grid-template-rows: var(--h-workspace-header) minmax(0, 1fr) auto;
    min-block-size: 0;
    min-inline-size: 0;
  }
  .chat-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    min-inline-size: 0;
    padding-inline: 8px 14px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }
  .back { flex: none; gap: 5px; padding-inline: 8px 10px; color: var(--muted); }
  .back:hover:not(:disabled) { color: var(--ink); }
  .target { display: flex; align-items: center; gap: 7px; min-inline-size: 0; color: var(--muted); font-size: var(--fs-12); }
  .provider { display: inline-grid; place-items: center; flex: none; }
  .model { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; }
  .status {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex: none;
    block-size: 20px;
    padding-inline: 5px 6px;
    border-radius: var(--r-chip);
    background: var(--pill);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
  }
  .status.working { background: var(--accent-tint); color: var(--accent); }
  .status.success { background: var(--success-tint); color: var(--success); }
  .status.danger { background: var(--danger-tint); color: var(--danger); }
  .status.live :global(svg) { animation: inspector-spin 1.1s linear infinite; }

  .scroller {
    min-block-size: 0;
    overflow: auto;
    overscroll-behavior: contain;
    padding-inline: 16px;
    scrollbar-width: thin;
    scrollbar-color: var(--field-line) transparent;
  }
  .scroller:focus-visible { outline-offset: -2px; }
  .column {
    inline-size: 100%;
    max-inline-size: 720px;
    margin-inline: auto;
    padding-block: 16px 24px;
    display: grid;
    align-content: start;
    gap: 16px;
    min-inline-size: 0;
    overflow-wrap: anywhere;
  }
  .task {
    display: grid;
    gap: 3px;
    padding: 12px 14px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
  }
  .task .prompt { padding-block-start: 8px; border-block-start: 1px solid var(--line); }
  h3 { margin: 0; font-size: var(--fs-control); font-weight: 600; line-height: 1.4; }
  h3:dir(rtl), .prompt:dir(rtl) { font-family: var(--writing-font); }
  .kind { margin: 0; color: var(--muted); font-size: var(--fs-12); }
  .prompt { -webkit-user-select: text; user-select: text; margin: 4px 0 0; white-space: pre-wrap; color: var(--ink); font-size: 14px; line-height: 1.55; }
  .prompt.follow-up { margin: 0; padding: 8px 12px; border-radius: 10px; background: var(--pill); }
  .earlier { justify-self: center; color: var(--muted); }
  .reply-block { display: grid; gap: 8px; min-inline-size: 0; }
  .reply :global(.markdown-content) { font-size: 14.5px; line-height: 1.6; color: var(--ink); }
  .reply :global(.markdown-content > :last-child) { margin-block-end: 0; }
  .reply :global(.markdown-content p) { margin-block: 0 .7em; }
  .reply :global(.markdown-content :is(ul, ol)) { margin-block: 0 .7em; }
  .reply :global(.markdown-content :is(h1, h2, h3, h4, h5, h6)) { margin-block: 1.1em .4em; font-size: 1.06em; letter-spacing: 0; }
  .reply :global(.markdown-content :not(pre) > code) { background: var(--pill); font-size: .84em; }
  .reply :global(.markdown-content pre) { background: var(--surface); border-radius: 10px; font-size: 12.5px; }
  .note { margin: 0; color: var(--muted); font-size: var(--fs-12); }
  .error { -webkit-user-select: text; user-select: text; margin: 0; font-size: var(--fs-13); }

  .foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
    min-block-size: 44px;
    padding: 8px 12px 0 16px;
    border-block-start: 1px solid var(--line);
  }
  .foot .note { flex: 1 1 140px; }
  .foot .error { flex: 1 1 100%; }
  @keyframes inspector-spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .status.live :global(svg) { animation: none; }
  }
</style>
