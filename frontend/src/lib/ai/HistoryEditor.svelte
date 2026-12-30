<script lang="ts">
  import { Button, IconButton, Textarea } from '../ui'
  import { ArrowDown, ArrowUp, Plus, Trash2 } from '@lucide/svelte'
  import { tick, untrack } from 'svelte'
  import type { EditableMessage } from '../api/chat'

  interface DraftTurn {
    key: number
    id?: string
    role: 'user' | 'assistant'
    text: string
  }

  let { initial = [], saving = false, error = '', onsave, oncancel }: {
    initial?: EditableMessage[]
    saving?: boolean
    error?: string
    onsave: (messages: EditableMessage[]) => void | Promise<void>
    oncancel: () => void
  } = $props()

  let seq = 0
  const nextKey = () => ++seq

  function makeInitial(items: EditableMessage[]): DraftTurn[] {
    if (items.length > 0) {
      return items.map(item => ({
        key: nextKey(),
        ...(item.id ? { id: item.id } : {}),
        role: item.role === 'assistant' ? 'assistant' : 'user',
        text: item.text,
      }))
    }
    return [
      { key: nextKey(), role: 'user', text: '' },
      { key: nextKey(), role: 'assistant', text: '' },
    ]
  }

  let turns = $state<DraftTurn[]>(untrack(() => makeInitial(initial)))
  let validationError = $state('')
  let invalidKeys = $state<Set<number>>(new Set())
  let textareas: Record<number, HTMLTextAreaElement | undefined> = {}

  function clearInvalid(key: number) {
    if (!invalidKeys.has(key)) return
    const next = new Set(invalidKeys)
    next.delete(key)
    invalidKeys = next
    if (next.size === 0) validationError = ''
  }

  function setRole(index: number, role: 'user' | 'assistant') {
    const turn = turns[index]
    if (!turn || turn.role === role) return
    turn.role = role
    // Role changed: drop previous message id so the backend marks it synthetic.
    delete turn.id
  }

  function moveTurn(from: number, delta: -1 | 1) {
    const to = from + delta
    if (to < 0 || to >= turns.length) return
    const copy = [...turns]
    const [moved] = copy.splice(from, 1)
    copy.splice(to, 0, moved)
    turns = copy
  }

  function removeTurn(index: number) {
    const [removed] = turns.splice(index, 1)
    if (removed) clearInvalid(removed.key)
  }

  async function addTurn(role: 'user' | 'assistant') {
    const item: DraftTurn = { key: nextKey(), role, text: '' }
    turns.push(item)
    await tick()
    textareas[item.key]?.focus({ preventScroll: false })
  }

  async function addPair() {
    const user: DraftTurn = { key: nextKey(), role: 'user', text: '' }
    const assistant: DraftTurn = { key: nextKey(), role: 'assistant', text: '' }
    turns.push(user, assistant)
    await tick()
    textareas[user.key]?.focus({ preventScroll: false })
  }

  async function submit() {
    if (saving) return
    const empty = new Set<number>()
    for (const turn of turns) {
      if (!turn.text.trim()) empty.add(turn.key)
    }
    if (empty.size > 0) {
      invalidKeys = empty
      validationError = 'Fill in or remove empty turns before saving.'
      const firstEmpty = turns.find(turn => empty.has(turn.key))
      if (firstEmpty) textareas[firstEmpty.key]?.focus({ preventScroll: false })
      return
    }
    invalidKeys = new Set()
    validationError = ''
    const payload: EditableMessage[] = turns.map(turn => ({
      ...(turn.id ? { id: turn.id } : {}),
      role: turn.role,
      text: turn.text.trim(),
    }))
    await onsave(payload)
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.isComposing || saving) return
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      oncancel()
    } else if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
      event.preventDefault()
      void submit()
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions (Keyboard shortcuts for Save/Cancel inside editor region.) -->
<section class="history-editor" aria-label="Edit conversation history" lang="en" dir="ltr" onkeydown={handleKeydown}>
  <div class="editor-bar">
    <div class="bar-top">
      <h3>Edit history</h3>
      <div class="bar-actions">
        <Button variant="ghost" size="sm" disabled={saving} onclick={oncancel}>Cancel</Button>
        <Button variant="primary" size="sm" class="save-btn" disabled={saving} onclick={() => void submit()}>
          {saving ? 'Saving…' : 'Save'}
        </Button>
      </div>
    </div>
    <p class="bar-note">Changes update what the agent sees as prior turns and reset the provider session.</p>
  </div>

  {#if validationError || error}
    <p class="editor-error" role="alert" dir="auto">{validationError || error}</p>
  {/if}

  <div class="turn-list">
    {#if turns.length === 0}
      <p class="empty-note">No prior turns. Save to clear history, or add turns below.</p>
    {:else}
      {#each turns as turn, index (turn.key)}
        <div class="turn-card" data-role={turn.role} class:invalid={invalidKeys.has(turn.key)}>
          <div class="turn-head">
            <span class="turn-index" aria-hidden="true">#{index + 1}</span>
            <div class="role-switch" role="group" aria-label={'Role for turn ' + (index + 1)}>
              <Button class="role-pill" aria-pressed={turn.role === 'user'}
                disabled={saving} onclick={() => setRole(index, 'user')}>User</Button>
              <Button class="role-pill" aria-pressed={turn.role === 'assistant'}
                disabled={saving} onclick={() => setRole(index, 'assistant')}>Assistant</Button>
            </div>
            <div class="turn-actions">
              <IconButton size="sm" title="Move turn up" label={'Move turn ' + (index + 1) + ' up'}
                disabled={saving || index === 0} onclick={() => moveTurn(index, -1)}>
                <ArrowUp size={13} strokeWidth={1.9} aria-hidden="true" />
              </IconButton>
              <IconButton size="sm" title="Move turn down" label={'Move turn ' + (index + 1) + ' down'}
                disabled={saving || index === turns.length - 1} onclick={() => moveTurn(index, 1)}>
                <ArrowDown size={13} strokeWidth={1.9} aria-hidden="true" />
              </IconButton>
              <IconButton variant="danger" size="sm" title="Delete turn" label={'Delete turn ' + (index + 1)}
                disabled={saving} onclick={() => removeTurn(index)}>
                <Trash2 size={13} strokeWidth={1.9} aria-hidden="true" />
              </IconButton>
            </div>
          </div>
          <div class="turn-grow">
            <div aria-hidden="true">{turn.text + '\u200b'}</div>
            <Textarea
              bind:ref={textareas[turn.key]}
              bind:value={turn.text}
              rows={2}
              dir="auto"
              placeholder={turn.role === 'user' ? 'User message…' : 'Assistant reply…'}
              aria-label={(turn.role === 'user' ? 'User' : 'Assistant') + ' turn ' + (index + 1)}
              disabled={saving}
              oninput={() => clearInvalid(turn.key)} />
          </div>
        </div>
      {/each}
    {/if}
  </div>

  <div class="editor-footer">
    <Button class="add-pair" disabled={saving} title="Append a User and Assistant turn pair" onclick={() => void addPair()}>
      <Plus size={13} strokeWidth={2} aria-hidden="true" /> Add pair
    </Button>
    <div class="add-singles">
      <Button variant="ghost" size="sm" class="add-single" disabled={saving} title="Append a User turn" onclick={() => void addTurn('user')}>
        <Plus size={12} strokeWidth={2} aria-hidden="true" /> User
      </Button>
      <Button variant="ghost" size="sm" class="add-single" disabled={saving} title="Append an Assistant turn" onclick={() => void addTurn('assistant')}>
        <Plus size={12} strokeWidth={2} aria-hidden="true" /> Assistant
      </Button>
    </div>
  </div>
</section>

<style>
  .history-editor {
    inline-size: 100%;
    max-inline-size: var(--column, 720px);
    margin-inline: auto;
    padding-block: 14px 24px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    min-inline-size: 0;
  }

  .editor-bar {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding-block-end: 10px;
    border-block-end: 1px solid var(--line);
  }
  .bar-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
  }
  .bar-top h3 {
    margin: 0;
    font-size: var(--fs-control);
    font-weight: 600;
    color: var(--ink);
  }
  .bar-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: none;
  }
  .bar-actions :global(.save-btn) { padding-inline: 12px; }
  .bar-note {
    margin: 0;
    font-size: var(--fs-12);
    line-height: 1.45;
    color: var(--muted);
  }

  .editor-error {
    flex: none;
    margin: 0;
    padding: 8px 10px;
    border-radius: var(--r-control);
    background: var(--danger-tint);
    color: var(--danger);
    font-size: var(--fs-12);
    line-height: 1.45;
    overflow-wrap: anywhere;
  }

  .turn-list {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-inline-size: 0;
  }
  .empty-note {
    margin: 8px 0;
    padding: 16px 12px;
    border-radius: var(--r-card);
    border: 1px dashed var(--bezel);
    text-align: center;
    color: var(--muted);
    font-size: var(--fs-13);
  }

  .turn-card {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 10px 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--paper);
    min-inline-size: 0;
    transition: border-color 120ms var(--ease), background-color 120ms var(--ease);
  }
  .turn-card[data-role='user'] {
    background: color-mix(in srgb, var(--accent-solid) 5%, var(--paper));
  }
  .turn-card:focus-within {
    border-color: var(--field-line);
  }
  .turn-card.invalid {
    border-color: var(--danger);
  }

  .turn-head {
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
  }
  .turn-index {
    flex: none;
    min-inline-size: 20px;
    color: var(--quiet);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
    font-weight: 500;
  }
  .role-switch {
    display: inline-flex;
    align-items: center;
    padding: 2px;
    border-radius: var(--r-chip);
    background: var(--surface);
    gap: 2px;
    flex: none;
  }
  .role-switch :global(.role-pill) {
    min-block-size: 22px;
    block-size: 22px;
    padding: 0 8px;
    border: 0;
    border-radius: calc(var(--r-chip) - 2px);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    line-height: 1;
  }
  .role-switch :global(.role-pill:hover:not(:disabled)) {
    color: var(--ink);
  }
  .role-switch :global(.role-pill[aria-pressed='true']) {
    background: var(--elevated);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }
  .role-switch :global(.role-pill:focus-visible) {
    outline: none;
    color: var(--accent);
  }

  .turn-actions {
    margin-inline-start: auto;
    display: inline-flex;
    align-items: center;
    gap: 0;
    flex: none;
  }
  .turn-actions :global(button) {
    min-block-size: 24px;
    block-size: 24px;
    inline-size: 24px;
    padding: 0;
    color: var(--muted);
  }
  .turn-actions :global(button:hover:not(:disabled)) {
    color: var(--ink);
  }
  .turn-actions :global(button.danger:hover:not(:disabled)) {
    color: var(--danger);
  }
  .turn-actions :global(button:focus-visible) {
    outline: none;
    background: var(--hover);
    color: var(--ink);
  }

  .turn-grow {
    position: relative;
    min-inline-size: 0;
  }
  .turn-grow div,
  .turn-grow :global(textarea) {
    display: block;
    inline-size: 100%;
    min-block-size: 46px;
    padding: 4px 2px;
    font: inherit;
    font-size: var(--fs-13);
    line-height: 1.55;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .turn-grow div {
    visibility: hidden;
    pointer-events: none;
  }
  .turn-grow :global(textarea) {
    position: absolute;
    inset: 0;
    block-size: 100%;
    resize: none;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: var(--ink);
  }
  .turn-grow :global(textarea:dir(rtl)),
  .turn-grow div:dir(rtl) {
    font-family: var(--writing-font);
  }
  .turn-grow :global(textarea:focus-visible) {
    outline: none;
  }

  .editor-footer {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
    padding-block-start: 4px;
  }
  .editor-footer :global(.add-pair) {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-block-size: var(--h-compact);
    padding: 0 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .editor-footer :global(.add-pair:hover:not(:disabled)) {
    background: var(--hover);
  }
  .editor-footer :global(.add-pair:focus-visible) {
    outline: none;
    border-color: var(--field-line);
  }
  .add-singles {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .editor-footer :global(.add-single) {
    gap: 4px;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .editor-footer :global(.add-single:hover:not(:disabled)) {
    color: var(--ink);
  }
</style>
