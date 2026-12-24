<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { focusUnlessInChat } from '../ai/chatFocus'
  import { CalendarClock, MessageSquare, MessageSquarePlus, Plus } from '@lucide/svelte'
  import type { Schedule } from '../../../bindings/edzet/internal/chat/models'
  import { providerList } from '../ai/providers'
  import { ai } from '../api/ai'
  import { chat, onChatChanged, type Thread } from '../api/chat'
  import { errorMessage } from '../api/errors'
  import { assistant } from '../stores/assistant.svelte'
  import { studio } from '../stores/workspace.svelte'
  import SettingsHeading from './SettingsHeading.svelte'

  let { active, onOpenChatThread }: {
    active: boolean
    onOpenChatThread?: (projectId: string, threadId: string) => void | Promise<void>
  } = $props()

  let items = $state.raw<Schedule[]>([])
  let loading = $state(true)
  let error = $state('')
  let busy = $state(false)
  let query = $state('')
  let status = $state('All')
  let project = $state('')
  let confirming = $state('')
  let failed = $state('')
  let actionError = $state('')
  let now = $state(Date.now())
  let root = $state<HTMLElement>()
  let request = 0
  const projects = $derived(studio.cards.filter(card => card.projectId && !card.missing))
  const names = $derived(new Map([
    ...items.map(item => [item.projectId, item.projectName] as const),
    ...projects.map(card => [card.projectId, card.name] as const),
  ]))
  const shown = $derived(items.filter(item =>
    (!project || project === item.projectId) &&
    (status === 'All' || (status === 'Paused') === !!item.paused) &&
    [item.title, item.task, item.threadTitle, item.projectName, item.harness, item.model]
      .join(' ').toLowerCase().includes(query.trim().toLowerCase())))

  export function activeCount() {
    return items.filter(item => !item.paused).length
  }

  onMount(() => {
    void load()
    const off = onChatChanged(() => void load())
    const timer = setInterval(() => now = Date.now(), 30000)
    return () => { off(); clearInterval(timer) }
  })

  async function load() {
    const id = ++request
    try {
      const result = await ai.ListSchedules({ includePaused: true })
      if (id === request) {
        items = result ?? []
        error = ''
      }
    } catch (cause) {
      if (id === request) error = errorMessage(cause)
    } finally {
      if (id === request) loading = false
    }
  }

  function resetFilters() {
    query = project = ''
    status = 'All'
  }

  export async function reveal(id?: string) {
    resetFilters()
    confirming = ''
    if (!busy) composing = false
    await load()
    await tick()
    if (!active || !root) return
    const row = id && root.querySelector<HTMLElement>('[data-id="' + CSS.escape(id) + '"]')
    const target = row || root.querySelector<HTMLInputElement>('input[type=search]')
    focusUnlessInChat(target, { preventScroll: true })
    target?.scrollIntoView({ block: row ? 'center' : 'nearest' })
  }

  export function dismiss() {
    if (busy) return true
    if (confirming || composing) {
      const id = confirming || editing?.id
      const label = confirming ? 'Delete' : 'Edit'
      const selector = id ? '[data-id="' + CSS.escape(id) + '"] button[aria-label="' + label + '"]' : 'button.primary'
      confirming = ''
      composing = false
      void tick().then(() => root?.querySelector<HTMLButtonElement>(selector)?.focus())
    } else if (query) query = ''
    else return false
    return true
  }

  $effect(() => {
    if (!active) confirming = ''
    if (confirming && !shown.some(item => item.id === confirming)) confirming = ''
  })

  async function run(item: Schedule, action: () => Promise<unknown> | void) {
    busy = true
    failed = confirming = ''
    try {
      await action()
      await load()
    } catch (cause) {
      failed = item.id
      actionError = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  function hint(due: string, time: number) {
    const minutes = Math.ceil((Date.parse(due) - time) / 60000)
    if (minutes <= 0) return 'Due'
    if (minutes < 60) return 'in ' + minutes + 'm'
    if (minutes < 1440) return 'in ' + Math.floor(minutes / 60) + 'h'
    return 'in ' + Math.floor(minutes / 1440) + 'd'
  }

  const format = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })
  const pad = (n: number) => String(n).padStart(2, '0')
  function local(date: Date) {
    return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
  }

  let composing = $state(false)
  let editing = $state.raw<Schedule>()
  let projectId = $state('')
  let threadId = $state('')
  let targetMode = $state('')
  let title = $state('')
  let task = $state('')
  let when = $state('')
  let harness = $state('')
  let model = $state('')
  let validation = $state('')
  let threads = $state.raw<Thread[]>([])
  let threadError = $state('')
  let fetching = $state(false)
  const models = $derived(harness ? assistant.modelChoices(harness) : [])

  $effect(() => {
    if (composing && harness && assistant.available(harness) && !assistant.models[harness]) {
      void assistant.discover(harness)
    }
  })

  $effect(() => {
    if (!composing || editing || targetMode !== 'existing_thread' || !projectId) return
    const selected = projectId
    let cancelled = false
    threads = []
    threadError = ''
    fetching = true
    async function list() {
      let cursor = ''
      const all: Thread[] = []
      try {
        do {
          const page = await chat.ListThreads({ projectId: selected, documentId: '', allDocuments: true,
            includeSubagents: false, includeArchived: false, query: '', limit: 100, cursor })
          if (cancelled) return
          all.push(...page.items ?? [])
          cursor = page.nextCursor ?? ''
        } while (cursor)
        threads = all
      } catch (cause) {
        if (!cancelled) threadError = errorMessage(cause)
      } finally {
        if (!cancelled) fetching = false
      }
    }
    void list()
    return () => { cancelled = true }
  })

  function preset(minutes: number) {
    const date = new Date()
    if (minutes) date.setTime(date.getTime() + minutes * 60000)
    else {
      date.setDate(date.getDate() + 1)
      date.setHours(9, 0)
    }
    when = local(date)
  }

  async function compose(item?: Schedule) {
    threadError = ''
    editing = item
    projectId = item?.projectId ?? studio.folder?.workspace.id ?? projects[0]?.projectId ?? ''
    threadId = item?.threadId ?? ''
    targetMode = item?.targetMode || (threadId ? 'existing_thread' : 'new_thread')
    title = item?.title ?? ''
    task = item?.task ?? ''
    harness = item ? item.harness ?? '' : assistant.defaultProvider ?? ''
    model = item ? item.model ?? '' : harness ? assistant.selectedModel(harness) : ''
    if (item) when = local(new Date(item.dueAt))
    else preset(15)
    validation = confirming = failed = ''
    composing = true
    await tick()
    root?.querySelector('form')?.scrollIntoView({ block: 'start' })
    root?.querySelector('textarea')?.focus({ preventScroll: true })
  }

  async function save() {
    if (busy) return
    const date = new Date(when)
    const delta = date.getTime() - Date.now()
    const existing = targetMode === 'existing_thread'
    if (!projectId) validation = 'Choose a project.'
    else if (existing && !threadId) validation = 'Choose a chat thread.'
    else if (new TextEncoder().encode(task.trim()).length > 4096) validation = 'Shorten the task to 4096 bytes or less.'
    else if (!task.trim()) validation = 'Enter a task.'
    else if (!(delta > 0 && delta <= 30 * 86400000) || local(date) !== when) validation = 'Choose a future time within 30 days.'
    else {
      validation = ''
      busy = true
      const offset = -date.getTimezoneOffset()
      const runAt = when + ':00' + (offset < 0 ? '-' : '+') + pad(Math.floor(Math.abs(offset) / 60)) + ':' + pad(Math.abs(offset) % 60)
      const fields = { title: title.trim(), task: task.trim(), targetMode, harness, model }
      try {
        const saved = editing
          ? await ai.UpdateSchedule(editing.id, { ...fields, dueAt: local(new Date(editing.dueAt)) === when ? undefined : runAt })
          : await ai.CreateSchedule({ ...fields, projectId, threadId: existing ? threadId : '', runAt })
        composing = false
        await reveal(saved.id)
      } catch (cause) {
        validation = errorMessage(cause)
      } finally {
        busy = false
      }
    }
  }
</script>

{#if active}
  <section bind:this={root}>
    <SettingsHeading title="Schedules">
      <button class="primary" title="New schedule" aria-label="New schedule" disabled={busy || composing}
        onclick={() => compose()}><Plus size={15} />New schedule</button>
    </SettingsHeading>
    <p class="helper">Schedule a follow-up in an existing chat or start a new chat at a set time.</p>
    {#if composing}
      <form novalidate onsubmit={event => { event.preventDefault(); void save() }}>
        <h3>{editing ? 'Edit schedule' : 'New schedule'}</h3>
        <fieldset disabled={busy}>
          <label>Project
            <select bind:value={projectId} disabled={!!editing} onchange={() => threadId = ''}>
              {#if editing}<option value={projectId}>{names.get(projectId) || projectId}</option>
              {:else}
                <option value="">Choose project</option>
                {#each projects as card}<option value={card.projectId} dir="auto">{card.name}</option>{/each}
              {/if}
            </select>
          </label>
          <div class="row">
            {#each ['new_thread', 'existing_thread'] as mode}
              {@const label = mode === 'new_thread' ? 'New chat thread' : 'Existing thread'}
              <button type="button" title={label} aria-label={label} aria-pressed={targetMode === mode}
                disabled={mode === 'existing_thread' && !!editing && !editing.threadId}
                onclick={() => targetMode = mode}>{label}</button>
            {/each}
          </div>
          {#if editing && !editing.threadId}
            <p>Create a new schedule to target an existing chat.</p>
          {:else if targetMode === 'existing_thread'}
            <label>Chat thread
              <select bind:value={threadId} disabled={!!editing || fetching}>
                {#if editing}<option value={threadId} dir="auto">{editing.threadTitle || threadId}</option>
                {:else}
                  <option value="">{fetching ? 'Loading…' : threads.length ? 'Choose thread' : 'No chats available'}</option>
                  {#each threads as thread}<option value={thread.id} dir="auto">{thread.title || 'Untitled chat'}</option>{/each}
                {/if}
              </select>
            </label>
            {#if threadError}<p role="alert">{threadError}</p>{/if}
          {/if}
          <label>Title (optional)<input type="text" dir="auto" bind:value={title} /></label>
          <label>Task<textarea rows="3" dir="auto" bind:value={task}></textarea></label>
          <label>Run at (local time)<input type="datetime-local" bind:value={when} /></label>
          <div class="row">
            {#each [15, 60, 180, 0] as minutes}
              {@const label = minutes === 0 ? 'Tomorrow 9:00' : minutes === 15 ? '15m' : minutes / 60 + 'h'}
              <button class="sm" type="button" title={label} aria-label={label} onclick={() => preset(minutes)}>{label}</button>
            {/each}
          </div>
          <div class="row">
            <label>Harness
              <select bind:value={harness} onchange={() => model = ''}>
                <option value="">Default</option>
                {#if harness && !providerList.some(p => p.id === harness)}<option value={harness}>{harness}</option>{/if}
                {#each providerList as provider}
                  <option value={provider.id} disabled={!!assistant.harnesses && !assistant.available(provider.id)}>{provider.label}</option>
                {/each}
              </select>
            </label>
            <label>Model
              <select bind:value={model} disabled={!harness}>
                <option value="">Default</option>
                {#if model && !models.some(m => m.id === model)}<option value={model}>{model}</option>{/if}
                {#each models as choice}<option value={choice.id}>{choice.label || choice.id}</option>{/each}
              </select>
            </label>
          </div>
          {#if validation}<p role="alert">{validation}</p>{/if}
          <div class="row end">
            <button type="button" title="Cancel" aria-label="Cancel" onclick={dismiss}>Cancel</button>
            <button class="primary" title="Save schedule" aria-label="Save schedule">Save schedule</button>
          </div>
        </fieldset>
      </form>
    {:else}
      <div class="row toolbar">
        <input type="search" aria-label="Search schedules" placeholder="Search schedules" bind:value={query} />
        <select aria-label="Schedule status" bind:value={status}>
          <option>All</option><option>Active</option><option>Paused</option>
        </select>
        <select aria-label="Filter by project" bind:value={project}>
          <option value="">All projects</option>
          {#each [...names] as [id, name]}{#if id}<option value={id} dir="auto">{name || id}</option>{/if}{/each}
        </select>
      </div>
    {/if}
    {#if error}
      <p role="alert">{error}</p>
      <button title="Retry" aria-label="Retry" onclick={load}>Retry</button>
    {/if}
    {#if !composing}
      {#each shown as item (item.id)}
        {@const existing = !!item.threadId && item.targetMode !== 'new_thread'}
        <article data-id={item.id} tabindex="-1">
          <div class="row meta">
            <span class="pill">{#if existing}<MessageSquare size={13} />Existing chat{:else}<MessageSquarePlus size={13} />New chat{/if}</span>
            {#if existing}<bdi dir="auto">{item.threadTitle || 'Untitled chat'}</bdi>{/if}
            {#if item.paused}<span class="pill">Paused</span>{/if}
            <time datetime={item.dueAt}>{format.format(new Date(item.dueAt))} · {hint(item.dueAt, now)}</time>
          </div>
          <div data-selectable>
            {#if item.title}<h3 dir="auto">{item.title}</h3>{/if}
            <p class="task" dir="auto">{item.task}</p>
          </div>
          <div class="row meta">
            <bdi dir="auto">{item.projectName || names.get(item.projectId) || item.projectId}</bdi>
            {#if item.harness || item.model}<span>· {[item.harness, item.model].filter(Boolean).join(' / ')}</span>{/if}
          </div>
          {#if failed === item.id}<p role="alert">{actionError}</p>{/if}
          <div class="row actions">
            {#if confirming === item.id}
              <span>Delete schedule?</span>
              <button class="danger" title="Delete" aria-label="Delete" onclick={() => run(item, () => ai.DeleteSchedule(item.id))}>Delete</button>
              <button title="Cancel" aria-label="Cancel" onclick={dismiss}>Cancel</button>
            {:else}
              {@const pause = item.paused ? 'Resume' : 'Pause'}
              <button disabled={busy} title="Send now" aria-label="Send now" onclick={() => run(item, () => ai.RunScheduleNow(item.id))}>Send now</button>
              <button disabled={busy} title={pause} aria-label={pause} onclick={() => run(item, () => ai.SetSchedulePaused(item.id, !item.paused))}>{pause}</button>
              <button disabled={busy} title="Edit" aria-label="Edit" onclick={() => compose(item)}>Edit</button>
              {#if existing && onOpenChatThread && item.projectId}
                <button disabled={busy} title="Open chat" aria-label="Open chat" onclick={() => run(item, () => onOpenChatThread?.(item.projectId!, item.threadId!))}>Open chat</button>
              {/if}
              <button class="ghost remove" disabled={busy} title="Delete" aria-label="Delete"
                onclick={() => confirming = item.id}>Delete</button>
            {/if}
          </div>
        </article>
      {:else}
        {#if !error}
          <div class="empty">
            <CalendarClock size={24} />
            {#if loading}Loading schedules…
            {:else if items.length}No matching schedules.
            {:else}<h3>No schedules yet</h3>Ask an agent to follow up later or choose New schedule to start a chat at a set time.{/if}
          </div>
        {/if}
      {/each}
    {/if}
  </section>
{/if}

<style>
  section { font-size: var(--fs-13); overflow-wrap: anywhere; }
  .helper, .empty, label, .meta, fieldset p { color: var(--muted); }
  .helper { margin-block-end: 14px; line-height: 1.5; }
  .row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .row > *, fieldset, input, select, textarea { min-inline-size: 0; max-inline-size: 100%; }
  .toolbar input { flex: 2 1 180px; }
  .toolbar select:last-child, .row label { flex: 1 1 150px; }
  article, form, .empty {
    flex: none;
    margin-block-start: 12px;
    padding: 16px;
    background: var(--paper);
    border-radius: var(--r-card);
    box-shadow: var(--raise-1);
  }
  article:focus { background: color-mix(in srgb, var(--accent-solid) 8%, var(--paper)); }
  .empty { display: flex; flex-direction: column; align-items: center; gap: 8px; padding-block: 36px; text-align: center; }
  h3 { font-size: 14px; font-weight: 600; color: var(--ink); }
  .task { white-space: pre-wrap; line-height: 1.55; margin-block: 4px 8px; }
  .meta { font-size: var(--fs-12); }
  .meta:first-child { margin-block-end: 10px; }
  time, .remove { margin-inline-start: auto; }
  .actions { margin-block-start: 12px; }
  .remove, p[role=alert] { color: var(--danger); }
  p[role=alert] { margin-block-start: 8px; }
  fieldset { margin: 12px 0 0; border: 0; padding: 0; display: flex; flex-direction: column; gap: 12px; }
  label { display: flex; flex-direction: column; gap: 5px; }
  input, textarea, select { color: var(--ink); }
  :is(input, textarea, select):focus-visible { border-color: transparent; background-color: var(--selection); box-shadow: none; }
  textarea { resize: vertical; padding: 8px; min-block-size: 76px; }
  .end { justify-content: flex-end; }
  @container preferences (max-width: 420px) {
    article, form { padding: 12px; }
    time { flex-basis: 100%; }
    .toolbar input { flex-basis: 100%; }
    .remove { margin-inline-start: 0; }
  }
</style>
