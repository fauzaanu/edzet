<script lang="ts">
  import { t } from '../i18n.svelte'
  import { ArrowUp, Plus, Square, X } from '@lucide/svelte'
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
  let draft = $derived(chat.drafts[key] ?? '')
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

<div class="chat" lang="en" dir="ltr">
  <header>
    <h2>AI Chat</h2>
    <div class="toolbar">
      <button class="icon ghost" aria-label="New chat" title="New chat" disabled={!key || turn?.pending} onclick={() => chat.reset(key)}><Plus size={16} strokeWidth={1.75} /></button>
      <button class="icon ghost" title="Close chat" aria-label="Close chat" onclick={onclose}><X size={16} strokeWidth={1.75} /></button>
    </div>
  </header>

  {#if !ready}
    <div class="availability">
      <span>{chat.harnesses ? 'CLI unavailable' : chat.detectionError ? 'CLI detection failed' : 'Detecting CLIs…'}</span>
      <button class="ghost" onclick={onsetup}>Setup</button>
    </div>
  {/if}

  <div class="timeline" aria-label="Chat messages" bind:this={timeline}
    onscroll={() => { follow = timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight < 48 }}>
    {#if !scope}<p>{t('openFolderForChat')}</p>{/if}
    {#each messages as message}
      {#if message.role === 'user'}
        <div class="user" dir="auto" aria-label="Your message">{message.text}</div>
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
    {#if run?.settled && run.status === 'done' && !run.text}<p role="status">No response received.</p>{/if}
    {#if turn?.error || run?.error || run?.connectionError}
      <p role="alert">{turn?.error || run?.error || run?.connectionError}</p>
    {/if}
  </div>

  <form class="composer" onsubmit={event => { event.preventDefault(); send() }}>
    <div class="grow-text input">
      <div class="text-measure" dir="auto" aria-hidden="true">{draft}</div>
      <textarea aria-label="Message" dir="auto" rows="1" placeholder="Ask AI anything..."
        value={draft} disabled={!key} onkeydown={enter}
        oninput={event => { chat.drafts[key] = event.currentTarget.value }}></textarea>
    </div>
    <div class="composer-tools">
      <ModelPicker disabled={turn?.pending} />
      {#if turn?.pending}
        <button type="button" class="icon stop" aria-label="Stop" title="Stop response"
          disabled={!run || run.stopRequested || !activeRun(run.status)}
          onclick={() => run && void chat.stop(run.id)}><Square size={12} fill="currentColor" /></button>
      {:else}
        <button class="primary icon" aria-label="Send" title="Send message (Enter)"
          disabled={!key || !ready || !draft.trim()}><ArrowUp size={17} strokeWidth={2} /></button>
      {/if}
    </div>
  </form>
</div>

<style>
  .chat { block-size: 100%; min-block-size: 0; display: grid; grid-template-rows: auto auto minmax(0, 1fr) auto; gap: 10px; }
  header, .composer-tools, .availability { display: flex; align-items: center; justify-content: space-between; gap: 6px; }
  header h2 { font-size: 14px; font-weight: 600; }
  header .toolbar { gap: 2px; }
  header .icon, .availability button { min-block-size: 28px; }
  .availability { grid-row: 2; color: var(--muted); font-size: 12px; }
  .availability button { color: var(--ink); }
  .timeline {
    grid-row: 3;
    display: grid;
    align-content: start;
    gap: 16px;
    overflow: auto;
    overflow-anchor: none;
    scrollbar-width: thin;
    min-block-size: 0;
    padding: 4px 2px 6px;
  }
  .timeline p { color: var(--muted); }
  .timeline [role="alert"] { color: var(--danger); overflow-wrap: anywhere; }
  .user {
    justify-self: end;
    background: var(--pill);
    border-radius: 12px 12px 4px 12px;
    padding: 8px 12px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-inline-size: 95%;
  }
  .user:dir(ltr), .input > :dir(ltr) { font-family: var(--ui-font); }
  .composer {
    grid-row: 4;
    display: grid;
    gap: 8px;
    padding: 8px;
    border: 1px solid var(--bezel);
    border-radius: 12px;
    background: var(--glass);
    backdrop-filter: blur(20px) saturate(160%);
    box-shadow: var(--glass-shadow);
  }
  .composer:focus-within { border-color: var(--field-line); }
  .input { font-family: var(--writing-font); line-height: 1.55; max-block-size: 5lh; margin: 1px 3px 0; }
  .input .text-measure { max-block-size: 5lh; overflow: hidden; }
  .input textarea { outline: none; scrollbar-width: thin; }
  .composer-tools .icon { flex: none; inline-size: 28px; min-block-size: 28px; border-radius: 50%; }
  .stop { background: var(--ink); color: var(--paper); }
  .stop:hover:not(:disabled) { background: var(--muted); color: var(--paper); }
</style>
