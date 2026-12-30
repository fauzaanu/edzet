<script lang="ts">
  import { AtSign, Check, History, MessageSquarePlus, Paperclip, Send, SlidersHorizontal, Wrench, X } from '@lucide/svelte'
  import { Badge, Button, EmptyState, FileInput, IconButton, ListRow, PanelHeader, Popover, Select, Textarea } from '$lib/ui'
  import ProviderIcon from '$lib/components/ProviderIcon.svelte'
  import { choices } from '../catalog'
  import { dhivehi } from '../hosts.svelte'
  import ChatOptions from './ChatOptions.svelte'
  import { readProps } from '../props'

  let { rtl }: { rtl: boolean } = $props()
  let options = $state(false)
  let values = $state(readProps())
  let tools = $state(true)
  let model = $state('GPT-5')
  let attachment = $state<HTMLInputElement>()
  let file = $state('')
  let draft = $state('Keep it under 100 words.')
  let threads = $state([{ title: 'Survey totals', messages: [] as string[] }])
  let current = $state(0)
  let transcript = $state<HTMLDivElement>()

  function select(index: number) {
    current = index
    draft = file = ''
    options = false
  }
  function send() {
    const message = [draft.trim(), file].filter(Boolean).join(' · ')
    if (!message) return
    const thread = threads[current]
    if (thread.title === 'New chat') thread.title = message.slice(0, 36)
    thread.messages.push(message)
    draft = file = ''
    requestAnimationFrame(() => { if (transcript) transcript.scrollTop = transcript.scrollHeight })
  }
</script>

<PanelHeader title="Chat">
  <Badge>{rtl ? dhivehi : 'Field notes'}</Badge>
  <Popover label="Chat history" align="end" triggerClass="ghost icon">
    {#snippet trigger()}<History size={16} />{/snippet}
    {#snippet children(close)}
      {#each threads as thread, i}
        <ListRow onclick={() => { select(i); close() }}><bdi>{thread.title}</bdi></ListRow>
      {/each}
    {/snippet}
  </Popover>
  <IconButton label="New chat" onclick={() => { threads.push({ title: 'New chat', messages: [] }); select(threads.length - 1) }}>
    <MessageSquarePlus size={16} />
  </IconButton>
</PanelHeader>
{#if options}
  <div class="options">
    <ChatOptions bind:values label="Review spelling and punctuation." onclose={() => options = false} />
  </div>
{:else}
  <div class="transcript" bind:this={transcript}>
    {#if !current}
      <div class="request">Check the survey totals and update the summary.<p lang="dv" dir="rtl">ޚުލާސާއެއް ލިޔެދީ.</p></div>
      <strong><ProviderIcon provider="codex" />Codex <Badge>GPT-5</Badge></strong>
      <Button size="sm" variant="ghost" aria-expanded={tools} onclick={() => tools = !tools}><Wrench size={14} />2 tool calls</Button>
      {#if tools}<div class="tools"><Check size={14} />Read file <Check size={14} />Edit files</div>{/if}
      <p>The totals match. I’m adding the final count to the summary.</p>
      <p lang="dv" dir="rtl">ޖުމްލަ އަދަދު ރަނގަޅު.</p>
    {:else if !threads[current].messages.length}
      <EmptyState message="Start a new chat" />
    {/if}
    {#each threads[current].messages as message}
      <div class="request" dir="auto">{message}</div>
    {/each}
  </div>
  <div class="composer">
    {#if file}<Button size="xs" onclick={() => file = ''}>{file}<X size={12} /></Button>{/if}
    <Textarea label="Message" placeholder="Message Edzet…" dir="auto" rows={2} bind:value={draft}
      onkeydown={e => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); send() } }} />
    <div class="actions">
      <FileInput hidden label="Choose attachment" bind:ref={attachment} onchange={event => {
        file = event.currentTarget.files?.[0]?.name ?? ''
        event.currentTarget.value = ''
      }} />
      <IconButton size="sm" label="Attach file" onclick={() => attachment?.click()}><Paperclip size={15} /></IconButton>
      <Popover label="Mention file" triggerClass="ghost icon">
        {#snippet trigger()}<AtSign size={15} />{/snippet}
        {#snippet children(close)}
          {#each ['Field notes', dhivehi] as name}
            <ListRow onclick={() => { draft += ' @' + name + ' '; close() }}><bdi>{name}</bdi></ListRow>
          {/each}
        {/snippet}
      </Popover>
      <Select label="Model" options={choices(['GPT-5', 'Sonnet 4', 'Gemini'])} bind:value={model} />
      <IconButton size="sm" label="Chat options" onclick={() => options = true}><SlidersHorizontal size={15} /></IconButton>
      <IconButton size="sm" label="Send" variant="primary" disabled={!draft.trim() && !file} onclick={send}><Send size={15} /></IconButton>
    </div>
  </div>
{/if}

<style>
  .transcript, .options { padding: var(--space-section); }
  .options { display: flex; flex-direction: column; gap: var(--ui-spacing); }
  .transcript { min-block-size: 16rem; max-block-size: 23rem; overflow: auto; line-height: 1.55; }
  .request { background: var(--selection); padding: var(--ui-spacing) var(--space-section); margin-inline-start: 12%; border-radius: var(--r-card); margin-block-end: var(--space-section); }
  strong, .tools, .actions { display: flex; align-items: center; gap: var(--ui-spacing); }
  .tools { color: var(--muted); font-size: var(--fs-12); margin-block-end: var(--ui-spacing); }
  .tools :global(svg) { color: var(--success); }
  p:lang(dv) { font-family: var(--writing-font); font-size: var(--fs-16); }
  .composer { background: var(--paper); box-shadow: var(--raise-1); padding: var(--ui-spacing); margin: var(--ui-spacing); border-radius: var(--r-control); }
  .composer :global(button.xs) { max-inline-size: 100%; white-space: normal; overflow-wrap: anywhere; }
  .composer :global(textarea) { inline-size: 100%; min-block-size: 3.25rem; resize: vertical; background: transparent; }
  .actions { gap: var(--space-tight); }
  .actions :global(select) { flex: 1; min-inline-size: 0; }
  .actions :global([hidden]) { display: none; }
</style>
