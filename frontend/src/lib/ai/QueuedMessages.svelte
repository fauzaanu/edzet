<script lang="ts">
  import Disclosure from '../ui/Disclosure.svelte'
  import { Button, Textarea } from '../ui'
  import { ChevronDown, ChevronUp, GripVertical, ListOrdered, Pencil, X, Zap } from '@lucide/svelte'
  import { tick } from 'svelte'
  import { chatThreads as store, type QueuedMessage } from '../stores/chatThreads.svelte'

  let { threadId }: { threadId: string } = $props()
  const items = $derived(store.queues[threadId] ?? [])
  const busy = $derived(store.starting[threadId])
  const running = $derived(!!store.runs[threadId])
  let expanded = $state(true)
  let editing = $state('')
  let draft = $state('')
  let field = $state<HTMLTextAreaElement>()
  let dragging = $state('')

  $effect(() => {
    const id = threadId
    if (!editing) return
    store.editingQueued.set(id, editing)
    return () => { store.editingQueued.delete(id) }
  })

  async function edit(item: QueuedMessage) {
    editing = item.id
    draft = item.text
    await tick()
    field?.focus()
  }

  function save(item: QueuedMessage) {
    if (!draft.trim() && !item.attachments.length && !item.contexts.length) return
    store.updateQueued(threadId, item.id, draft)
    editing = ''
  }
</script>

<section aria-label="Queued messages">
  <header>
    <Button title="Toggle queue" aria-label="Toggle queue" aria-expanded={expanded} onclick={() => expanded = !expanded}>
      <ListOrdered size={14} /> Queued · {items.length}
      {#if expanded}<ChevronUp size={12} />{:else}<ChevronDown size={12} />{/if}
    </Button>
    {#if store.queuePaused[threadId]}
      <span>Paused</span>
      <Button title="Send next" aria-label="Send next" disabled={busy || running || !!editing} onclick={() => store.resumeQueue(threadId)}>Send next</Button>
    {/if}
    <Button title="Clear queue" aria-label="Clear queue" disabled={busy} onclick={() => store.clearQueue(threadId)}>Clear</Button>
  </header>
  {#if store.queueError[threadId]}<div role="alert" dir="auto" class="error">{store.queueError[threadId]}</div>{/if}
  <Disclosure open={expanded}>
    <ol>
      {#each items as item, index (item.id)}
        {@const count = item.attachments.length + item.contexts.length}
        <li class:dragging={dragging === item.id}
          ondragover={event => { if (dragging) event.preventDefault() }}
          ondrop={event => {
            if (!dragging || busy) return
            event.preventDefault()
            store.moveQueued(threadId, items.findIndex(row => row.id === dragging), index)
            dragging = ''
          }}>
          {#if editing === item.id}
            <Textarea bind:ref={field} bind:value={draft} dir="auto" aria-label="Edit message" rows={2}
              onkeydown={event => {
                if (event.isComposing) return
                if (event.key === 'Escape') { event.stopPropagation(); editing = '' }
                if (event.key === 'Enter' && !event.shiftKey) { event.preventDefault(); save(item) }
              }} />
            <Button title="Save" aria-label="Save" disabled={!draft.trim() && !count} onclick={() => save(item)}>Save</Button>
            <Button title="Cancel" aria-label="Cancel" onclick={() => editing = ''}>Cancel</Button>
          {:else}
            <Button draggable={!busy} disabled={busy} class="grip" title="Drag to reorder" aria-label="Drag to reorder"
              ondragstart={event => { dragging = item.id; event.dataTransfer?.setData('text/plain', item.id) }}
              ondragend={() => dragging = ''}><GripVertical size={13} />{index + 1}</Button>
            <span class="preview" dir="auto" title={item.text}>{item.text || item.attachments[0]?.name || item.contexts[0]?.label}</span>
            {#if count}<span class="count" title="Files and context">+{count}</span>{/if}
            <div class="actions">
              <Button title="Move up" aria-label="Move up" disabled={busy || !index} onclick={() => store.moveQueued(threadId, index, index - 1)}><ChevronUp size={13} /></Button>
              <Button title="Move down" aria-label="Move down" disabled={busy || index === items.length - 1} onclick={() => store.moveQueued(threadId, index, index + 1)}><ChevronDown size={13} /></Button>
              <Button title="Edit" aria-label="Edit" disabled={busy} onclick={() => edit(item)}><Pencil size={13} /></Button>
              {#if running}
                <Button title="Steer now" aria-label="Steer now" disabled={busy} onclick={() => store.steerQueued(threadId, item.id)}><Zap size={13} /></Button>
              {/if}
              <Button title="Delete" aria-label="Delete" disabled={busy} onclick={() => store.removeQueued(threadId, item.id)}><X size={13} /></Button>
            </div>
          {/if}
        </li>
      {/each}
    </ol>
  </Disclosure>
</section>

<style>
  section { inline-size: calc(100% - 32px); max-inline-size: var(--column); min-inline-size: 0; justify-self: center; margin-bottom: 6px; font-size: var(--fs-12); color: var(--muted); }
  header, li, .actions { display: flex; align-items: center; }
  header { flex-wrap: wrap; }
  header :global(button:first-child) { margin-inline-end: auto; color: var(--ink); }
  ol { display: flex; flex-direction: column; gap: var(--ui-row-gap); max-block-size: min(20vh, 160px); overflow-y: auto; list-style: none; margin: 0; padding: 0; }
  li { flex: none; gap: 4px; padding-block: 2px; border-top: 1px solid var(--line); }
  .dragging { opacity: .5; }
  section :global(button) { min-block-size: 24px; padding: 0 5px; gap: 3px; border: none; background: transparent; color: inherit; font-size: inherit; box-shadow: none; }
  section :global(button:is(:hover:enabled, :focus-visible)), section :global(textarea:focus) { background: var(--selection); color: var(--ink); outline: none; }
  li :global(.grip) { cursor: grab; padding-inline: 1px; }
  .preview, section :global(textarea) { flex: 1; min-inline-size: 0; color: var(--ink); font-size: var(--fs-13); }
  .preview { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .preview:dir(rtl), section :global(textarea:dir(rtl)) { font-family: var(--writing-font); }
  section :global(textarea) { resize: none; border: none; border-radius: var(--r-control); padding: 4px; }
  .count { background: var(--pill); border-radius: var(--r-control); padding-inline: 4px; }
  .actions { opacity: .7; }
  li:is(:hover, :focus-within) .actions { opacity: 1; }
  .actions :global(button) { inline-size: 22px; padding: 0; }
  .error { overflow-wrap: anywhere; }
</style>
