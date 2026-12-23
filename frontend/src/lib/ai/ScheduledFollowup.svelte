<script lang="ts">
  import { Clock3, SendHorizontal } from '@lucide/svelte'
  import { openSchedules } from '../studioView'
  import { chatThreads } from '../stores/chatThreads.svelte'
  import { chat, type Thread } from '../api/chat'
  import { errorMessage } from '../api/errors'

  let { thread }: { thread: Thread } = $props()
  const schedule = $derived(thread.schedule)
  let busy = $state(false)
  let error = $state('')

  async function act(send: boolean) {
    if (!schedule || busy) return
    busy = true
    error = ''
    try {
      if (send) await chatThreads.runScheduleNow(thread.id, schedule.id)
      else if (!await chat.CancelSchedule(thread.id, schedule.id)) error = 'This follow-up is no longer pending.'
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

{#if schedule}
  {@const date = new Date(schedule.dueAt)}
  <section aria-label="Scheduled follow-up">
    <div class="when">
      <Clock3 size={15} strokeWidth={1.8} aria-hidden="true" />
      <div>
        <strong>Scheduled follow-up</strong>
        <time datetime={schedule.dueAt} title={date.toLocaleString()}>
          {date.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit' })}
        </time>
      </div>
    </div>
    <p dir="auto">{schedule.task}</p>
    <small>Runs when Edzet is open and this chat is idle.</small>
    <div class="actions">
      <button class="ghost sm" disabled={busy} title="Send now" aria-label="Send now" onclick={() => act(true)}><SendHorizontal size={13} />Send now</button>
      <button class="ghost sm" title="Manage schedules" aria-label="Manage schedules" onclick={() => openSchedules(schedule?.id).catch(cause => error = errorMessage(cause))}>Manage</button>
      <button class="ghost sm" disabled={busy} title="Cancel scheduled follow-up" aria-label="Cancel scheduled follow-up" onclick={() => act(false)}>Cancel</button>
    </div>
    {#if error}<p class="error" dir="auto" role="alert">{error}</p>{/if}
  </section>
{/if}

<style>
  section { min-inline-size: 0; border-block-start: 1px solid var(--line); padding-block-start: 12px; display: grid; gap: 6px; font-size: var(--fs-13); }
  .when { display: flex; align-items: center; gap: 9px; }
  .when :global(svg) { color: var(--accent); flex: none; }
  .when div { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 8px; }
  strong { font-weight: 600; }
  .actions { display: flex; align-items: center; flex-wrap: wrap; }
  .actions button:first-child { margin-inline-end: auto; color: var(--accent); }
  button { padding-inline: 6px; color: var(--muted); }
  time, small { color: var(--muted); font-size: var(--fs-12); }
  p { margin: 0; overflow-wrap: anywhere; max-block-size: 8em; overflow-y: auto; }
</style>
