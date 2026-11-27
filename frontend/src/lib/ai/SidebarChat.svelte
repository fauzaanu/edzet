<script lang="ts">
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
    <h2>ޗެޓް</h2>
    <div class="toolbar">
      <button class="icon ghost" aria-label="އައު ޗެޓް" title="މި ޖާގައިގައި އައު ޗެޓެއް ފަށާ" disabled={!key || turn?.pending} onclick={() => chat.reset(key)}><Plus size={16} strokeWidth={1.75} /></button>
      <button class="icon ghost" title="ޗެޓް ލައްޕާ" aria-label="ޗެޓް ލައްޕާ" onclick={onclose}><X size={16} strokeWidth={1.75} /></button>
    </div>
  </header>

  <ModelPicker disabled={turn?.pending} />
  {#if !ready}
    <div class="toolbar">
      <span>{chat.harnesses ? 'CLI ލިބެން ނެތް' : chat.detectionError ? 'ދެނެގަތުން ފެއިލްވި' : 'CLI ތައް ހޯދަނީ…'}</span>
      <button onclick={onsetup}>ސެޓަޕް</button>
    </div>
  {/if}

  <div class="timeline" aria-label="ޗެޓް ލިޔުންތައް" bind:this={timeline}
    onscroll={() => { follow = timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight < 48 }}>
    {#if !scope}<p>ޗެޓް ބޭނުންކުރުމަށް ޕްރޮޖެކްޓެއް ހުޅުވާ.</p>{/if}
    {#each messages as message}
      {#if message.role === 'user'}
        <div class="user" lang="dv" dir="auto" aria-label="ތިބާގެ މެސެޖު">{message.text}</div>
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
    {#if turn?.pending && !run}<p role="status">ފަށަނީ…</p>{/if}
    {#if run?.status === 'cancelled'}<p role="status">ހުއްޓާލެވިއްޖެ.</p>{/if}
    {#if run?.settled && run.status === 'done' && !run.text}<p role="status">ޖަވާބެއް ނުލިބުނު.</p>{/if}
    {#if turn?.error || run?.error || run?.connectionError}
      <p role="alert">{turn?.error || run?.error || run?.connectionError}</p>
    {/if}
  </div>

  <form onsubmit={event => { event.preventDefault(); send() }}>
    <textarea aria-label="ޗެޓް މެސެޖު" lang="dv" dir="auto" rows="3" placeholder="މެސެޖު ލިޔޭ..."
      value={chat.drafts[key] ?? ''} disabled={!key} onkeydown={enter}
      oninput={event => { chat.drafts[key] = event.currentTarget.value }}></textarea>
    {#if turn?.pending}
      <button type="button" class="icon" aria-label="ހުއްޓާލާ" title="މިހާރު ހިނގާ އޭއައި ރަން ހުއްޓާލާ" disabled={!run || run.stopRequested || !activeRun(run.status)}
        onclick={() => run && void chat.stop(run.id)}><Square size={15} strokeWidth={1.75} /></button>
    {:else}
      <button class="primary icon" aria-label="ފޮނުވާ" title="މެސެޖު ފޮނުވާ (Enter)" disabled={!key || !ready || !chat.drafts[key]?.trim()}><ArrowUp size={16} strokeWidth={1.75} /></button>
    {/if}
  </form>
</div>

<style>
  .chat { block-size: 100%; min-block-size: 0; display: grid; grid-template-rows: auto auto auto minmax(0, 1fr) auto; gap: 10px; }
  header, form { display: flex; align-items: center; justify-content: space-between; gap: 6px; }
  header { grid-row: 1; }
  header h2 { font-size: 1rem; font-weight: 650; }
  header .toolbar { gap: 2px; }
  .timeline { grid-row: 4; display: grid; align-content: start; gap: 14px; overflow: auto; overflow-anchor: none; min-block-size: 0; padding-inline: 2px; }
  .user { justify-self: end; background: var(--selection); border-radius: 10px; padding: 9px 12px; white-space: pre-wrap; overflow-wrap: anywhere; max-inline-size: 95%; }
  form { grid-row: 5; align-items: end; padding: 8px; border: 1px solid var(--field-line); border-radius: 10px; background: var(--paper); }
  form:focus-within { border-color: var(--accent); }
  textarea { flex: 1; border: 0; padding: 4px; max-block-size: 24vh; }
</style>
