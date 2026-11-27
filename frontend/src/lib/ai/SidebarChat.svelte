<script lang="ts">
  import { tick } from 'svelte'
  import type { Scope } from '../api/ai'
  import { activeRun, chat } from '../stores/chat.svelte'
  import { scopeKey } from './chatStorage'
  import MarkdownMessage from './MarkdownMessage.svelte'
  import ModelPicker from './ModelPicker.svelte'
  import RunActivity from './RunActivity.svelte'

  let { scope, onclose, onsetup }: { scope: Scope | null; onclose: () => void; onsetup: () => void } = $props()
  let key = $derived(scope ? scopeKey(scope) : '')
  let messages = $derived(chat.data.scopes[key]?.messages ?? [])
  let turn = $derived(chat.chats[key])
  let run = $derived(chat.runs[turn?.runId ?? ''])
  let ready = $derived(chat.harnesses?.some(item => item.id === chat.harness && item.available) ?? false)
  let timeline: HTMLDivElement
  let previousKey = ''
  let follow = true

  $effect.pre(() => {
    const changedScope = key !== previousKey
    previousKey = key
    // Subscribe to the latest rendered content before measuring the old viewport.
    void [messages, run?.text, run?.sequence, turn?.error, run?.settled]
    if (changedScope || follow) void tick().then(() => {
      if (timeline?.isConnected) timeline.scrollTop = timeline.scrollHeight
    })
  })

  function send() {
    if (!scope || !ready || turn?.pending) return
    follow = true
    void chat.send(scope)
  }

  function enter(event: KeyboardEvent) {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing && event.keyCode !== 229) {
      event.preventDefault()
      send()
    }
  }
</script>

<div class="chat">
  <header>
    <h2>Chat</h2>
    <div class="toolbar">
      <button title="Start a new chat in this scope" disabled={!key || turn?.pending} onclick={() => chat.reset(key)}>New</button>
      <button class="icon" title="Close chat" aria-label="Close chat" onclick={onclose}>×</button>
    </div>
  </header>

  <ModelPicker disabled={turn?.pending} />
  {#if !ready}
    <div class="toolbar">
      <span>{chat.harnesses ? 'CLI unavailable' : chat.detectionError ? 'Detection failed' : 'Detecting CLIs…'}</span>
      <button onclick={onsetup}>Setup</button>
    </div>
  {/if}

  <div class="timeline" aria-label="Chat transcript" bind:this={timeline}
    onscroll={() => { follow = timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight < 48 }}>
    {#if !scope}<p>Open a project to use chat.</p>{/if}
    {#each messages as message}
      {#if message.role === 'user'}
        <div class="user" lang="dv" dir="auto" aria-label="Your message">{message.text}</div>
      {:else}
        {@const completed = chat.runs[message.runId ?? '']}
        {#if completed}<RunActivity items={completed.activity} live={false} />{/if}
        <MarkdownMessage text={message.text} />
      {/if}
    {/each}
    {#if run && (!run.settled || !run.text)}
      <RunActivity items={run.activity} live={activeRun(run.status) && !run.text} />
      {#if run.text}<MarkdownMessage text={run.text} />{/if}
    {/if}
    {#if turn?.pending && !run}<p role="status">Starting…</p>{/if}
    {#if run?.status === 'cancelled'}<p role="status">Stopped.</p>{/if}
    {#if run?.settled && run.status === 'done' && !run.text}<p role="status">No reply returned.</p>{/if}
    {#if turn?.error || run?.error || run?.connectionError}
      <p role="alert">{turn?.error || run?.error || run?.connectionError}</p>
    {/if}
  </div>

  <form onsubmit={event => { event.preventDefault(); send() }}>
    <textarea aria-label="Chat message" lang="dv" dir="auto" rows="3" placeholder="Message"
      value={chat.drafts[key] ?? ''} disabled={!key} onkeydown={enter}
      oninput={event => { chat.drafts[key] = event.currentTarget.value }}></textarea>
    {#if turn?.pending}
      <button type="button" title="Stop the current AI run" disabled={!run || run.stopRequested || !activeRun(run.status)}
        onclick={() => run && void chat.stop(run.id)}>Stop</button>
    {:else}
      <button class="primary" title="Send message (Enter or Command+Enter)" disabled={!key || !ready || !chat.drafts[key]?.trim()}>Send</button>
    {/if}
  </form>
</div>

<style>
  .chat { height: 100%; min-height: 0; display: grid; grid-template-rows: auto auto auto minmax(0, 1fr) auto; gap: 8px; }
  header, form { display: flex; align-items: center; justify-content: space-between; gap: 6px; }
  .chat header { margin: 0; grid-row: 1; }
  .timeline { grid-row: 4; display: grid; align-content: start; gap: 8px; overflow: auto; overflow-anchor: none; min-height: 0; }
  .user { justify-self: end; background: var(--selection); border-radius: 9px; padding: 6px 9px; white-space: pre-wrap; overflow-wrap: anywhere; max-width: 95%; font-family: var(--writing-font); }
  form { grid-row: 5; align-items: end; }
  textarea { width: 100%; min-width: 0; font-family: var(--writing-font); resize: vertical; max-height: 24vh; }
</style>
