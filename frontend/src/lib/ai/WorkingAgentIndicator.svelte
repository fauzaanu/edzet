<script lang="ts">
  import EdzetFloatable from '../components/EdzetFloatable.svelte'
  import { RECORDER_PLUGIN } from '../recorder/feature.svelte'
  import Button from '../ui/Button.svelte'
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
  <Button variant="ghost" class={['agent-follow', { footer, following: presence.followEnabled }]}
    aria-pressed={presence.followEnabled} aria-label={toggle} title={toggle} onclick={() => presence.toggleFollow()}>
    {#if presence.followEnabled}<Eye size={15} />{:else}<EyeOff size={15} />{/if}
    <span class:optional={!footer}>{presence.followEnabled ? 'Following' : 'Follow'}</span>
  </Button>
{/snippet}

{#if hasActivity}
  <EdzetFloatable>
    <div class="agent-space" dir="ltr" lang="en">
      <div class="activity-strip" class:combined>
        {#each indicators as indicator (indicator.key)}
          {@const MainIcon = indicator.icon ? resolvePluginIcon(indicator.icon) : null}
          {@const tip = indicator.tooltip || indicator.label}
          <div class="plugin-activity" data-recorder-hud={indicator.pluginId === RECORDER_PLUGIN ? true : undefined} data-tone={indicator.tone} class:indicator-active={indicator.active}
            role="group" aria-label={tip}>
            {#if indicator.onClick}
              <Button variant="ghost" class="activity-main" title={tip} aria-label={tip}
                onclick={() => plugins.runActivityIndicator(indicator)}>
                {#if MainIcon}<MainIcon size={14} strokeWidth={2} />{/if}
                <span class="activity-label truncate" aria-live="polite">{indicator.label}</span>
              </Button>
            {:else}
              <span class="activity-main static" title={tip}>
                {#if MainIcon}<MainIcon size={14} strokeWidth={2} />{/if}
                <span class="activity-label truncate" aria-live="polite">{indicator.label}</span>
              </span>
            {/if}
            {#each indicator.actions as action (action.id)}
              {@const ActionIcon = action.icon ? resolvePluginIcon(action.icon) : null}
              {@const actionTip = action.title || action.label}
              <Button variant="ghost" class="activity-action" data-tone={action.tone}
                disabled={action.disabled} title={actionTip} aria-label={actionTip}
                onclick={() => plugins.runActivityIndicatorAction(indicator, action)}>
                {#if ActionIcon}<ActionIcon size={14} strokeWidth={2} />{/if}
                <span class:optional={Boolean(ActionIcon)}>{action.label}</span>
              </Button>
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
                    <Button variant="ghost" class="agent-row" title={label} aria-label={'Focus ' + label}
                      onclick={() => { close(); void onfocusagent(run.id) }}>
                      <ProviderIcon provider={run.harness as HarnessId} size={18} />
                      <span class="details"><bdi class="truncate" dir="auto">{name}</bdi><span class="truncate" dir="auto">{activity(run)}</span></span>
                      <Crosshair size={15} />
                    </Button>
                  {/each}
                </div>
                {@render follow(true)}
              {/snippet}
            </Popover>
            {@render follow()}
            <Button variant="ghost" title="Focus on active agent" aria-label="Focus on active agent" onclick={() => void onfocusagent()}>
              <Crosshair size={15} /><span class="optional">Focus</span>
            </Button>
          </div>
        {/if}
      </div>
    </div>
  </EdzetFloatable>
{/if}

<style>
  .agent-space { min-inline-size:0 }
  .activity-strip, .plugin-activity, .agents { display:flex; align-items:center; gap:2px; min-inline-size:0 }
  .activity-strip { gap:6px; flex-wrap:wrap; justify-content:center; row-gap:var(--ui-row-gap) }
  .agents, .plugin-activity { max-inline-size:100%; border-radius:var(--r-full); background:color-mix(in srgb,var(--pill) 60%,transparent) }
  .plugin-activity[data-recorder-hud] :global(.activity-main) { inline-size:143px }
  .plugin-activity > :global(button), .plugin-activity > .static {
    flex: none; display: inline-flex; align-items: center; gap: 5px;
    min-block-size: 28px; padding: 4px 9px; font-size: var(--fs-12); font-weight: 500;
    line-height: 1.35; border-radius: var(--r-full); white-space: nowrap;
  }
  .plugin-activity > :global(.activity-main) { flex: 1 1 auto; min-inline-size: 0; max-inline-size: 16rem; }
  .plugin-activity[data-tone='danger'] > :global(.activity-main) { color: var(--danger); }
  .plugin-activity[data-tone='danger'] > :global(button.activity-main:hover:not(:disabled)) {
    background: color-mix(in srgb, var(--danger) 12%, transparent);
  }
  .plugin-activity[data-tone='accent'] > :global(.activity-main) { color: var(--accent); }
  .plugin-activity[data-tone='accent'] > :global(button.activity-main:hover:not(:disabled)) {
    background: var(--selection);
  }
  .activity-label { font-variant-numeric: tabular-nums; }
  .plugin-activity :global(.activity-action[data-tone='danger']) { color: var(--danger); }
  .plugin-activity :global(.activity-action[data-tone='danger']:hover:not(:disabled)) {
    background: color-mix(in srgb, var(--danger) 12%, transparent);
  }
  .plugin-activity :global(.activity-action[data-tone='accent']) { color: var(--accent); }
  .plugin-activity :global(.activity-action[data-tone='accent']:hover:not(:disabled)) { background: var(--selection); }
  .plugin-activity :global(button:disabled) { opacity: 0.45; }
  .plugin-activity :global(button:focus-visible) { background: var(--selection); color: var(--accent); outline: none; }
  .plugin-activity[data-tone='danger'] > :global(.activity-main:focus-visible),
  .plugin-activity :global(.activity-action[data-tone='danger']:focus-visible) { background: var(--danger-tint); color: var(--danger); outline: none; }
  .plugin-activity :global(svg) { flex: none; }
  .plugin-activity.indicator-active > :global(.activity-main) :global(svg) {
    animation: activity-icon-pulse 1.8s ease-in-out infinite;
  }
  @keyframes activity-icon-pulse {
    0%, 100% { opacity: 1; }
    50% { opacity: 0.45; }
  }

  .agents > :global(button), .agents > :global(.agent-summary) {
    flex: none; gap: 5px; min-block-size: 28px; padding: 4px 9px; font-size: var(--fs-12); border-radius: var(--r-full);
  }
  .agents > :global(.agent-summary) { flex: 1 1 auto; min-inline-size: 0; inline-size: 150px; }
  .agents :global(svg), .agents :global(img) { flex: none; }
  .truncate { display: block; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  :global(button.agent-follow.following), .agents :global(button:focus-visible), .agents :global(.agent-summary:focus-visible) { background: var(--selection); color: var(--accent); outline: none; }
  .agent-list { display: flex; flex-direction: column; gap: var(--ui-row-gap); max-block-size: min(48vh, 21rem); overflow-y: auto; }
  .agent-list :global(.agent-row), :global(button.agent-follow.footer) { inline-size: 100%; flex: none; justify-content: start; gap: 10px; padding: 8px; border-radius: var(--r-control); }
  .details { display: flex; flex-direction: column; flex: 1; min-inline-size: 0; text-align: start; }
  .details bdi { font-size: var(--fs-11); color: var(--muted); text-align: start; }
  :global(button.agent-follow.footer) { margin-block-start: 4px; }
  .agents :global(.agent-follow) { inline-size:100px }
  @media (min-width:741px) {
    .plugin-activity[data-recorder-hud] :global(.activity-action:nth-child(2)) { inline-size:85px }
  }
  @media (max-width: 510px) {
    .activity-strip.combined .agents :global(.agent-summary) { inline-size:32px; gap:0 }
    .activity-strip.combined .agents :global(.agent-summary .truncate) { display:none }
  }
  @media (max-width:359px) {
    .activity-strip.combined .plugin-activity[data-recorder-hud] :global(.activity-main) { inline-size:118px; padding-inline:2px; font-size:var(--fs-11) }
    .activity-strip.combined .agents > :global(button), .activity-strip.combined :global(.activity-action) { inline-size:27px; padding-inline:3px }
  }
  @media (max-width: 740px) {
    .activity-strip.combined .agents :global(.agent-follow) { inline-size:32px }
    .activity-strip.combined .optional { display: none; }
    .activity-strip.combined :global(.activity-action),
    .activity-strip.combined .agents > :global(button) { padding-inline: 7px; }
  }
  @media (max-width: 430px) {
    .agents :global(.agent-follow) { inline-size:32px }
    .optional { display: none; }
    .plugin-activity :global(.activity-action), .agents > :global(button) { padding-inline: 7px; }
  }
  @media (prefers-reduced-motion: reduce) {
    .plugin-activity.indicator-active > :global(.activity-main) :global(svg) { animation: none; }
  }
  @media print { .agent-space { display: none; } }
</style>
