<script lang="ts">
  import { Crosshair, Eye, EyeOff } from '@lucide/svelte'
  import Popover from '../components/Popover.svelte'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { plugins } from '../plugins/runtime.svelte'
  import { presence, type PresenceRun } from '../stores/presence.svelte'
  import type { HarnessId } from './providers'

  let { projectId, projectName, documentName, onfocusagent }: {
    projectId: string | null
    projectName: (id: string) => string
    documentName: (id: string) => string | undefined
    onfocusagent: (id?: string) => Promise<void>
  } = $props()

  const runs = $derived(presence.activeRuns())
  const current = $derived(runs.find(run => run.projectId === projectId) ?? runs[0])
  const elsewhere = $derived(new Set(runs.filter(run => run.projectId !== projectId).map(run => run.projectId)).size)
  const hint = $derived(elsewhere + (elsewhere === 1 ? ' other project' : ' other projects'))
  const toggle = $derived(presence.followEnabled ? 'Stop following' : 'Follow agent')
  const indicators = $derived(plugins.activityIndicators.filter(item => item.visible))
  const hasActivity = $derived(Boolean(current) || indicators.length > 0)
  const combined = $derived(Boolean(current) && indicators.length > 0)

  function activity(run: PresenceRun) {
    const target = run.latestTarget
    if (!target) return 'Working'
    const title = target.title || (target.documentId && documentName(target.documentId))
    if (title) return (target.kind === 'browser' ? 'Browsing ' : target.mode === 'write' ? 'Editing ' : 'Reading ') + title
    const tool = target.toolName.replace(/^edzet_/, '').replaceAll('_', ' ')
    return tool.charAt(0).toUpperCase() + tool.slice(1)
  }
</script>

{#snippet follow(footer = false)}
  <button type="button" class="ghost" class:footer class:following={presence.followEnabled}
    aria-pressed={presence.followEnabled} aria-label={toggle} title={toggle} onclick={() => presence.toggleFollow()}>
    {#if presence.followEnabled}<Eye size={15} />{:else}<EyeOff size={15} />{/if}
    <span class:optional={!footer}>{presence.followEnabled ? 'Following' : 'Follow'}</span>
  </button>
{/snippet}

{#if hasActivity}
  <div class="agent-space" dir="ltr" lang="en">
    <div class="activity-strip" class:combined>
      {#each indicators as indicator (indicator.key)}
        {@const MainIcon = indicator.icon ? resolvePluginIcon(indicator.icon) : null}
        {@const tip = indicator.tooltip || indicator.label}
        <div class="plugin-activity" data-tone={indicator.tone} class:indicator-active={indicator.active}
          role="group" aria-label={tip}>
          {#if indicator.onClick}
            <button type="button" class="ghost activity-main" title={tip} aria-label={tip}
              onclick={() => plugins.runActivityIndicator(indicator)}>
              {#if MainIcon}<MainIcon size={14} strokeWidth={2} />{/if}
              <span class="activity-label truncate" aria-live="polite">{indicator.label}</span>
            </button>
          {:else}
            <span class="activity-main static" title={tip}>
              {#if MainIcon}<MainIcon size={14} strokeWidth={2} />{/if}
              <span class="activity-label truncate" aria-live="polite">{indicator.label}</span>
            </span>
          {/if}
          {#each indicator.actions as action (action.id)}
            {@const ActionIcon = action.icon ? resolvePluginIcon(action.icon) : null}
            {@const actionTip = action.title || action.label}
            <button type="button" class="ghost activity-action" data-tone={action.tone}
              disabled={action.disabled} title={actionTip} aria-label={actionTip}
              onclick={() => plugins.runActivityIndicatorAction(indicator, action)}>
              {#if ActionIcon}<ActionIcon size={14} strokeWidth={2} />{/if}
              <span class:optional={Boolean(ActionIcon)}>{action.label}</span>
            </button>
          {/each}
        </div>
      {/each}

      {#if current}
        {@const status = runs.length > 1 ? runs.length + ' agents working' : activity(current)}
        <div class="agents">
          <Popover label="Working agents" title={status + (elsewhere ? ' · ' + hint : '')} triggerClass="ghost agent-summary" width="19rem" align="end">
            {#snippet trigger()}
              <ProviderIcon provider={current.harness as HarnessId} size={16} />
              <span class="truncate" aria-live="polite">{current.projectId !== projectId ? status + ' · ' + hint : status}</span>
            {/snippet}
            {#snippet children(close)}
              <div class="agent-list">
                {#each runs as run (run.id)}
                  {@const project = run.projectId === projectId ? 'Active project' : projectName(run.projectId)}
                  {@const name = run.isSubagent ? 'Sub-agent · ' + project : project}
                  {@const label = name + ' · ' + activity(run)}
                  <button type="button" class="ghost agent-row" title={label} aria-label={'Focus ' + label}
                    onclick={() => { close(); void onfocusagent(run.id) }}>
                    <ProviderIcon provider={run.harness as HarnessId} size={18} />
                    <span class="details"><bdi class="truncate" dir="auto">{name}</bdi><span class="truncate" dir="auto">{activity(run)}</span></span>
                    <Crosshair size={15} />
                  </button>
                {/each}
              </div>
              {@render follow(true)}
            {/snippet}
          </Popover>
          {@render follow()}
          <button type="button" class="ghost" title="Focus on active agent" aria-label="Focus on active agent" onclick={() => void onfocusagent()}>
            <Crosshair size={15} /><span class="optional">Focus</span>
          </button>
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .agent-space { flex: none; block-size: 50px; margin-inline-end: var(--overlay-chat-inset, 0px); container-type: inline-size; position: relative; z-index: 4; }
  .activity-strip {
    position: absolute; inset-block-start: 10px; inset-inline-end: 12px;
    display: flex; align-items: center; justify-content: flex-end; gap: 8px;
    max-inline-size: calc(100% - 24px);
  }
  .plugin-activity {
    display: flex; align-items: center; gap: 2px; min-inline-size: 0; max-inline-size: 100%;
    padding: 3px; border-radius: 22px; border: 1px solid var(--line);
    background: var(--elevated);
  }
  .plugin-activity[data-tone='danger'] {
    border-color: color-mix(in srgb, var(--danger) 42%, var(--line));
  }
  .plugin-activity[data-tone='accent'] {
    border-color: color-mix(in srgb, var(--accent-solid) 42%, var(--line));
  }
  .plugin-activity > button, .plugin-activity > .static {
    flex: none; display: inline-flex; align-items: center; gap: 5px;
    min-block-size: 28px; padding: 4px 9px; font-size: 12px; font-weight: 500;
    line-height: 1.35; border-radius: 16px; white-space: nowrap;
  }
  .plugin-activity > .activity-main { flex: 1 1 auto; min-inline-size: 0; max-inline-size: 16rem; }
  .plugin-activity[data-tone='danger'] > .activity-main { color: var(--danger); }
  .plugin-activity[data-tone='danger'] > button.activity-main:hover:not(:disabled) {
    background: color-mix(in srgb, var(--danger) 12%, transparent);
  }
  .plugin-activity[data-tone='accent'] > .activity-main { color: var(--accent); }
  .plugin-activity[data-tone='accent'] > button.activity-main:hover:not(:disabled) {
    background: var(--selection);
  }
  .activity-label { font-variant-numeric: tabular-nums; }
  .activity-action[data-tone='danger'] { color: var(--danger); }
  .activity-action[data-tone='danger']:hover:not(:disabled) {
    background: color-mix(in srgb, var(--danger) 12%, transparent);
  }
  .activity-action[data-tone='accent'] { color: var(--accent); }
  .activity-action[data-tone='accent']:hover:not(:disabled) { background: var(--selection); }
  .plugin-activity button:disabled { opacity: 0.45; }
  .plugin-activity button:focus-visible { background: var(--selection); color: var(--accent); outline: none; }
  .plugin-activity[data-tone='danger'] > .activity-main:focus-visible,
  .activity-action[data-tone='danger']:focus-visible { background: var(--danger-tint); color: var(--danger); outline: none; }
  .plugin-activity :global(svg) { flex: none; }
  .plugin-activity.indicator-active > .activity-main :global(svg) {
    animation: activity-icon-pulse 1.8s ease-in-out infinite;
  }
  @keyframes activity-icon-pulse {
    0%, 100% { opacity: 1; }
    50% { opacity: 0.45; }
  }

  .agents {
    display: flex; align-items: center; gap: 2px; min-inline-size: 0; max-inline-size: 100%;
    padding: 3px; border-radius: 22px; border: 1px solid transparent;
    background: linear-gradient(var(--elevated), var(--elevated)) padding-box, var(--ai-rim) border-box;
  }
  .agents > button, .agents > :global(.agent-summary) {
    flex: none; gap: 5px; min-block-size: 28px; padding: 4px 9px; font-size: 12px; border-radius: 16px;
  }
  .agents > :global(.agent-summary) { flex: 1 1 auto; min-inline-size: 0; max-inline-size: 17rem; }
  .agents :global(svg), .agents :global(img) { flex: none; }
  .truncate { display: block; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .following, .agents button:focus-visible, .agents :global(.agent-summary:focus-visible) { background: var(--selection); color: var(--accent); outline: none; }
  .agent-list { display: flex; flex-direction: column; gap: 2px; max-block-size: min(48vh, 21rem); overflow-y: auto; }
  .agent-row, .footer { inline-size: 100%; flex: none; justify-content: start; gap: 10px; padding: 8px; border-radius: var(--r-control); }
  .details { display: flex; flex-direction: column; flex: 1; min-inline-size: 0; text-align: start; }
  .details bdi { font-size: 11px; color: var(--muted); text-align: left; }
  .footer { margin-block-start: 4px; }
  @container (max-width: 660px) {
    .activity-strip.combined .optional { display: none; }
    .activity-strip.combined .activity-action,
    .activity-strip.combined .agents > button { padding-inline: 7px; }
  }
  @container (max-width: 430px) {
    .optional { display: none; }
    .activity-action, .agents > button { padding-inline: 7px; }
  }
  @media (prefers-reduced-motion: reduce) {
    .plugin-activity.indicator-active > .activity-main :global(svg) { animation: none; }
  }
  @media print { .agent-space { display: none; } }
</style>
