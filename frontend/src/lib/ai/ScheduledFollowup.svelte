<script lang="ts">
  import { Button } from '../ui'
  import { Clock3, SendHorizontal } from '@lucide/svelte'
  import { openSchedules } from '../studioView'
  import { chatThreads } from '../stores/chatThreads.svelte'
  import { chat, type Thread } from '../api/chat'
  import { errorMessage } from '../api/errors'
  import { formatFollowupSummary, formatFollowupTime, formatFollowupTimeTitle } from './scheduledFollowup'

  let { thread }: { thread: Thread } = $props()
  const schedule = $derived(thread.schedule)
  const summary = $derived(schedule ? formatFollowupSummary(schedule, thread.title) : '')
  const formattedTime = $derived(schedule ? formatFollowupTime(schedule.dueAt) : '')
  const timeTitle = $derived(schedule ? formatFollowupTimeTitle(schedule.dueAt) : '')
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
  <section aria-label="Scheduled follow-up">
    <div class="head">
      <div class="when" title={timeTitle}>
        <Clock3 size={14} strokeWidth={1.8} aria-hidden="true" />
        <strong>Follow-up</strong>
        <time datetime={schedule.dueAt} title={timeTitle}>{formattedTime}</time>
      </div>
      <div class="actions">
        <Button variant="ghost" size="sm" class="send-now" disabled={busy} title="Send now" aria-label="Send now" onclick={() => act(true)}>
          <SendHorizontal size={12} aria-hidden="true" />Send now
        </Button>
        <Button variant="ghost" size="sm" title="Manage schedules" aria-label="Manage schedules" onclick={() => openSchedules(schedule?.id).catch(cause => error = errorMessage(cause))}>
          Manage
        </Button>
        <Button variant="ghost" size="sm" disabled={busy} title="Cancel scheduled follow-up" aria-label="Cancel scheduled follow-up" onclick={() => act(false)}>
          Cancel
        </Button>
      </div>
    </div>
    {#if summary}
      <p class="preview" dir="auto" title={schedule.task}>{summary}</p>
    {/if}
    {#if error}<p class="error" dir="auto" role="alert">{error}</p>{/if}
  </section>
{/if}

<style>
  section {
    min-inline-size: 0;
    border-block-start: 1px solid var(--line);
    padding-block-start: 10px;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 3px;
    font-size: var(--fs-12);
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 2px 6px;
    min-inline-size: 0;
  }
  .when {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-inline-size: 0;
    margin-inline-end: auto;
  }
  .when :global(svg) { color: var(--accent); flex: none; }
  strong { font-weight: 600; font-size: var(--fs-12); color: var(--ink); white-space: nowrap; }
  time { color: var(--muted); font-size: var(--fs-11); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .actions {
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 1px;
    min-inline-size: 0;
  }
  .actions :global(button.sm) {
    min-block-size: 22px;
    padding: 1px 5px;
    gap: 3px;
    border-radius: var(--r-chip);
    font-size: var(--fs-11);
    color: var(--muted);
  }
  .actions :global(button.sm:hover:not(:disabled)) { color: var(--ink); }
  .actions :global(button.sm.send-now:not(:disabled)) { color: var(--accent); }
  .preview {
    margin: 0;
    min-inline-size: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
  }
  .preview:dir(rtl) { font-family: var(--writing-font); }
  .error { margin: 2px 0 0; font-size: var(--fs-12); overflow-wrap: anywhere; }
</style>
