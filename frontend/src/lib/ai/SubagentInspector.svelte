<script lang="ts">
  import { Button } from '../ui'
  import { ArrowLeft, Ban, Bot, Check, ChevronRight, CircleX, ClipboardCheck, Clock, Image, Loader, LockKeyhole, Search, Square, Workflow } from '@lucide/svelte'
  import { onDestroy, tick } from 'svelte'
  import type { Subagent } from '../api/chat'
  import { errorMessage } from '../api/errors'
  import { deliveryLabel, subagentCard, type SubagentRoleIcon, type SubagentStatusIcon } from '../chat/subagentState'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import { chatThreads, modelLabel } from '../stores/chatThreads.svelte'
  import { frameTask, streamText } from './frames'
  import MCPActivity from './MCPActivity.svelte'
  import type { CallActivity } from './toolActivity'
  import SubagentTime from './SubagentTime.svelte'
  import RunActivity from './RunActivity.svelte'

  /** A sub-agent's own thread, read-only, shown in the chat sidebar in place of the chat. */
  let { task, parentTitle, delegation, onback }: {
    task: Subagent
    parentTitle: string
    delegation?: CallActivity
    onback: () => void
  } = $props()
  let showDelegation = $state(false)
  let confirming = $state(false)
  let cancelling = $state(false)
  let cancelButton = $state<HTMLButtonElement>()
  let keepButton = $state<HTMLButtonElement>()

  async function confirmCancel(show: boolean) {
    confirming = show
    await tick()
    const target = show ? keepButton : cancelButton ?? back
    target?.focus()
  }

  function keydown(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.isComposing || event.defaultPrevented) return
    event.preventDefault()
    event.stopPropagation()
    if (confirming) void confirmCancel(false)
    else onback()
  }

  const statusIcons: Record<SubagentStatusIcon, typeof Check> = { clock: Clock, loader: Loader, check: Check, 'circle-x': CircleX, ban: Ban }
  const roleIcons: Record<SubagentRoleIcon, typeof Bot> = { bot: Bot, search: Search, 'clipboard-check': ClipboardCheck, image: Image }
  const card = $derived(subagentCard(task))
  const isCancelling = $derived(cancelling || chatThreads.isCancellingSubagent(task))
  const RoleIcon = $derived(roleIcons[card.roleIcon])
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
    void task.taskId
    confirming = false
    failure = ''
    showDelegation = false
    if (task.childThreadId) void chatThreads.loadMessages(task.childThreadId)
  })
  $effect(() => {
    if (!card.canCancel && confirming) confirming = false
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
    if (isCancelling) return
    cancelling = true
    failure = ''
    try {
      await chatThreads.cancelSubagent(task.taskId)
    } catch (cause) {
      failure = errorMessage(cause)
    } finally {
      cancelling = false
      void confirmCancel(false)
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions (Escape bubbles from all controls in this thread.) -->
<div class="inspector" data-subagent-thread role="region" aria-label="Sub-agent" onkeydown={keydown}>
  <header class="chat-header">
    <Button bind:ref={back} variant="ghost" class="back" title="Back to {parentTitle}" aria-label="Back to {parentTitle}" onclick={onback}>
      <ArrowLeft size={16} aria-hidden="true" />
      <span class="titles">
        <strong dir="auto">{card.title}</strong>
        <span class="parent">Sub-agent of <bdi dir="auto">{parentTitle}</bdi></span>
      </span>
    </Button>
    <div class="target">
      <span class="status {card.tone}" class:live={card.statusIcon === 'loader' || isCancelling}>
        {#if isCancelling}
          <Loader size={12} strokeWidth={2.2} aria-hidden="true" />Cancelling…
        {:else}
          <StatusIcon size={12} strokeWidth={2.2} aria-hidden="true" />{card.statusLabel}
        {/if}
      </span>
      <SubagentTime {task} />
    </div>
  </header>

  <!-- svelte-ignore a11y_no_noninteractive_tabindex (Keep the scrollable thread keyboard reachable in WebKit.) -->
  <div class="scroller" bind:this={scroller} role="log" aria-label="Sub-agent thread" aria-live="off" tabindex="0"
    onscroll={() => { if (scroller) follow = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 48 }}>
    <div class="column">
      <section class="task" aria-label="Task">
        {#if delegation}
          <Button variant="ghost" class="delegation" aria-expanded={showDelegation} onclick={() => showDelegation = !showDelegation}>
            <Workflow size={13} aria-hidden="true" />Delegation<ChevronRight size={12} aria-hidden="true" />
          </Button>
          {#if showDelegation}<MCPActivity call={delegation} />{/if}
        {/if}
        <p class="prompt" dir="auto" data-selectable>{task.task}</p>
      </section>
      <div class="identity">
        <ProviderIcon provider={card.harness} size={16} />
        <span class="model" dir="auto">{model}</span>
        <span class="role"><RoleIcon size={12} aria-hidden="true" />{card.roleLabel}</span>
      </div>

      {#if thread?.nextCursor}
        <Button variant="ghost" size="sm" class="earlier" disabled={thread.loadingOlder} onclick={() => void earlier()}>Load earlier</Button>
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
        {:else if card.status === 'cancelled'}
          <p class="note">Task cancelled.</p>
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
    {#if isCancelling && card.canCancel}
      <span class="note"><LockKeyhole size={12} aria-hidden="true" />Read-only thread</span>
      <Button size="sm" class="stop" disabled>
        <Loader size={11} class="spin" aria-hidden="true" />Cancelling…
      </Button>
    {:else if confirming && card.canCancel}
      <span>Cancel task?</span>
      <Button bind:ref={keepButton} size="sm" disabled={isCancelling} onclick={() => void confirmCancel(false)}>Keep task</Button>
      <Button size="sm" class="stop" disabled={isCancelling} onclick={() => void cancel()}>Cancel task</Button>
    {:else}
      <span class="note"><LockKeyhole size={12} aria-hidden="true" />Read-only thread{delivery ? ' · ' + delivery : ''}</span>
      {#if card.canCancel}
        <Button bind:ref={cancelButton} size="sm" onclick={() => void confirmCancel(true)}>
          <Square size={11} aria-hidden="true" />Cancel task
        </Button>
      {/if}
    {/if}
  </footer>
</div>

<style>
  /* Fills the sidebar's three rows in place of the chat's header, timeline and composer. */
  .inspector {
    grid-row: 1 / -1;
    grid-template-columns: minmax(0, 1fr);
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
  .inspector :global(.back) { flex: 1 1 auto; justify-content: start; min-inline-size: 0; gap: 8px; padding: 0 4px; }
  .titles { display: grid; text-align: start; min-inline-size: 0; line-height: 1.25; gap: 2px; }
  strong, .parent, .model { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  strong { font-size: var(--fs-14); font-weight: 600; }
  .parent { color: var(--muted); font-size: var(--fs-11-5); font-weight: 400; }
  .parent bdi { color: var(--accent); }
  .inspector :global(.back:hover bdi) { text-decoration: underline; }
  .target { display: grid; justify-items: end; flex: none; }
  .identity { display: flex; align-items: center; gap: 7px; font-size: var(--fs-12); min-inline-size: 0; }
  .model { font-weight: 600; }
  .role { display: flex; flex: none; align-items: center; gap: 4px; padding-inline-start: 7px; border-inline-start: 1px solid var(--bezel); color: var(--muted); white-space: nowrap; }
  .status { display: flex; flex: none; align-items: center; gap: 4px; color: var(--muted); font-size: var(--fs-11-5); white-space: nowrap; }
  .status.danger { color: var(--danger); }
  .status.live :global(svg) { color: var(--ai-teal); animation: inspector-spin 1.1s linear infinite; }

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
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    gap: 16px;
    min-inline-size: 0;
    overflow-wrap: anywhere;
  }
  .task { display: grid; grid-template-columns: minmax(0, 1fr); gap: 3px; }
  .inspector :global(.delegation) { justify-self: end; color: var(--muted); font-size: var(--fs-11-5); padding: 2px 4px; min-block-size: 24px; }
  .inspector :global(.delegation[aria-expanded=true]) :global(svg:last-child) { transform: rotate(90deg); }
  .prompt {
    justify-self: end;
    max-inline-size: 85%;
    min-inline-size: 0;
    overflow-wrap: anywhere;
    margin: 0;
    padding: 8px 14px;
    border-radius: var(--r-modal) var(--r-modal) var(--r-paper) var(--r-modal);
    background: color-mix(in srgb, var(--accent-solid) 10%, var(--surface));
    box-shadow: var(--raise-edge);
    white-space: pre-wrap;
    font-size: calc((var(--fs-14) + var(--fs-15)) / 2);
    line-height: 1.55;
  }
  .prompt:dir(rtl) { font-family: var(--writing-font); }
  .inspector :global(.earlier) { justify-self: center; color: var(--muted); }
  .reply-block { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; min-inline-size: 0; }
  .reply { min-inline-size: 0; }
  .reply :global(.markdown-content) { font-size: calc((var(--fs-14) + var(--fs-15)) / 2); line-height: 1.6; color: var(--ink); }
  .reply :global(.markdown-content > :last-child) { margin-block-end: 0; }
  .reply :global(.markdown-content p) { margin-block: 0 .7em; }
  .reply :global(.markdown-content :is(ul, ol)) { margin-block: 0 .7em; }
  .reply :global(.markdown-content :is(h1, h2, h3, h4, h5, h6)) { margin-block: 1.1em .4em; font-size: calc(var(--fs-normal) * 1.06); letter-spacing: 0; }
  .reply :global(.markdown-content :not(pre) > code) { background: var(--pill); font-size: var(--fs-code); }
  .reply :global(.markdown-content pre) { background: var(--surface); border-radius: var(--r-control); font-size: var(--fs-12-5); }
  .note { margin: 0; color: var(--muted); font-size: var(--fs-12); }
  .error { -webkit-user-select: text; user-select: text; margin: 0; font-size: var(--fs-13); }

  .foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: var(--fs-12);
    flex-wrap: wrap;
    gap: 8px;
    min-block-size: 44px;
    padding-block: 8px 0; padding-inline: 16px 12px;
    border-block-start: 1px solid var(--line);
  }
  .foot .note { flex: 1 1 120px; display: flex; align-items: center; gap: 6px; }
  .foot :global(button) { font-size: var(--fs-12); padding-inline: 8px; }
  .foot :global(.stop) { background: var(--danger-tint); color: var(--danger); }
  .foot :global(.stop) :global(.spin) { animation: inspector-spin 1.1s linear infinite; }
  .foot .error { flex: 1 1 100%; }
  @keyframes inspector-spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .status.live :global(svg) { animation: none; }
    .foot :global(.stop) :global(.spin) { animation: none; }
  }
</style>
