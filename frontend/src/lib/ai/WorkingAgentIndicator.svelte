<script lang="ts">
  import { RECORDER_PLUGIN } from '../recorder/feature.svelte'
  import Button from '../ui/Button.svelte'
  import { Circle, Crosshair, Eye, EyeOff, Folder } from '@lucide/svelte'
  import Popover from '../components/Popover.svelte'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { plugins, type ActivityIndicatorEntry } from '../plugins/runtime.svelte'
  import { presence, type PresenceRun } from '../stores/presence.svelte'
  import type { HarnessId } from './providers'

  let { projectId, projectName, documentName, onfocusagent, workspaceName }: {
    workspaceName?: string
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
  const recorder = $derived(indicators.find(item => item.pluginId === RECORDER_PLUGIN))
  const others = $derived(indicators.filter(item => item !== recorder))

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
  <Button variant="ghost" class={['agent-follow', { footer }]}
    aria-pressed={presence.followEnabled} aria-label={toggle} title={toggle} onclick={() => presence.toggleFollow()}>
    {#if presence.followEnabled}<Eye size={15} />{:else}<EyeOff size={15} />{/if}
    <span class:optional={!footer}>{presence.followEnabled ? 'Following' : 'Follow'}</span>
  </Button>
{/snippet}

{#snippet pluginActivity(indicator: ActivityIndicatorEntry)}
  {@const MainIcon = indicator.icon ? resolvePluginIcon(indicator.icon) : null}
  {@const tip = indicator.tooltip || indicator.label}
  {@const clock = indicator === recorder && indicator.label.match(/^(.+) (\d+:\d{2}(?::\d{2})?)$/)}
  {#snippet label()}
    {#if clock}
      <span class="phase-icon">
        {#if indicator.active}<Circle size={9} variant="bold" />{:else if MainIcon}<MainIcon size={14} />{/if}
      </span>
      <span class="phase truncate">{clock[1]}</span>
      <span>{clock[2]}</span>
    {:else}
      {#if MainIcon}<MainIcon size={14} />{/if}
      <span class="truncate" aria-live="polite">{indicator.label}</span>
    {/if}
  {/snippet}
  <div class="plugin-activity" class:recorder={indicator === recorder} data-tone={indicator.tone}
    class:indicator-active={indicator.active} role="group" aria-label={tip}>
    {#if indicator.onClick}
      <Button variant="ghost" class="activity-main" title={tip} aria-label={clock ? indicator.label : tip}
        onclick={() => plugins.runActivityIndicator(indicator)}>
        {@render label()}
      </Button>
    {:else}
      <span class="activity-main static" title={tip}>{@render label()}</span>
    {/if}
    {#each indicator.actions as action, index (indicator === recorder ? index : action.id)}
      {@const ActionIcon = action.icon ? resolvePluginIcon(action.icon) : null}
      {@const actionTip = action.title || action.label}
      <Button variant="ghost" class="activity-action" data-tone={action.tone}
        disabled={action.disabled} title={actionTip} aria-label={actionTip}
        onclick={() => plugins.runActivityIndicatorAction(indicator, action)}>
        {#if ActionIcon}<ActionIcon size={14} />{/if}
        <span class:optional={Boolean(ActionIcon)}>{action.label}</span>
      </Button>
    {/each}
  </div>
{/snippet}

<footer class="activity-strip" data-recorder-hud="true" aria-label="Workspace status" dir="ltr" lang="en">
  <div class="activity-start">
    {#if current}
      {@const status = runs.length > 1 ? runs.length + ' agents working' : activity(current)}
      <div class="agents">
        <Popover label="Working agents" title={status + (elsewhere ? ' · ' + hint : '')} triggerClass="ghost agent-summary" width="19rem">
          {#snippet trigger()}
            <ProviderIcon provider={current.harness as HarnessId} size={15} />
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
    {:else}
      <div class="workspace-name">
        <Folder size={14} /><bdi class="truncate" dir="auto">{workspaceName || 'Edzet'}</bdi>
      </div>
    {/if}
    {#each others as indicator (indicator.key)}
      {@render pluginActivity(indicator)}
    {/each}
  </div>
  {#if recorder}{@render pluginActivity(recorder)}{/if}
</footer>

<style>
  .activity-strip, .activity-start, .agents, .plugin-activity, .workspace-name {
    display: flex; align-items: center; min-inline-size: 0;
  }
  .activity-strip {
    --recorder-space: 26em;
    block-size: 28px;
    gap: 8px;
    padding-inline: 6px;
    border-block-start: 1px solid var(--line);
    background: linear-gradient(var(--chrome), color-mix(in srgb, var(--chrome) 94%, var(--bezel)));
    color: var(--muted);
    font-size: var(--fs-12);
    font-variant-numeric: tabular-nums;
  }
  .activity-start {
    flex: 1; gap: 8px;
    overflow-x: auto; scrollbar-width: none;
    container-type: inline-size;
  }
  /* Keep Follow and Focus in place when recording starts or stops. */
  .activity-start:has(.agents:only-child) { max-inline-size: max(88px, 100% - var(--recorder-space)); }
  .workspace-name { flex: none; max-inline-size: 100%; gap: 6px; padding-inline: 6px; }
  .agents, .plugin-activity { flex: none; gap: 2px; }
  .agents { max-inline-size: 100%; }
  .agents > :global(button), .plugin-activity > :global(button), .plugin-activity > .static {
    display: inline-flex; align-items: center; flex: none; gap: 5px;
    min-block-size: 0; block-size: 23px; padding: 0 7px;
    font-size: inherit; font-weight: 500; line-height: 1.2;
    border-radius: var(--r-chip); white-space: nowrap;
  }
  .agents > :global(.agent-summary) { flex: 0 1 auto; min-inline-size: 28px; inline-size: 18em; justify-content: start; }
  .agents > :global(.agent-follow) { inline-size: 8em; }
  .agents :global(svg), .agents :global(img) { flex: none; }
  .truncate { display: block; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .plugin-activity > :global(.activity-main) { max-inline-size: 20em; }
  .recorder { max-inline-size: calc(100% - 96px); }
  .recorder > :global(.activity-main) { flex: 0 1 12.5em; inline-size: 12.5em; min-inline-size: 0; }
  .phase-icon { display: inline-grid; place-items: center; flex: none; inline-size: 14px; block-size: 14px; }
  .phase { inline-size: 5.25em; text-align: start; }
  @media (min-width: 741px) {
    .recorder > :global(.activity-action:nth-child(2)) { inline-size: 7.25em; justify-content: start; }
  }
  .plugin-activity[data-tone='danger'] > :global(.activity-main),
  .plugin-activity :global(.activity-action[data-tone='danger']) { color: var(--danger); }
  .plugin-activity[data-tone='accent'] > :global(.activity-main),
  .plugin-activity :global(.activity-action[data-tone='accent']) { color: var(--accent); }
  .plugin-activity :global(button:disabled) { opacity: .55; }
  .plugin-activity.indicator-active > :global(.activity-main svg) {
    animation: activity-icon-pulse 1.8s ease-in-out infinite;
  }
  @keyframes activity-icon-pulse { 50% { opacity: .5; } }
  .agent-list { display: flex; flex-direction: column; gap: var(--ui-row-gap); max-block-size: min(48vh, 21rem); overflow-y: auto; }
  .agent-list :global(.agent-row), :global(button.agent-follow.footer) { inline-size: 100%; flex: none; justify-content: start; gap: 10px; padding: 8px; border-radius: var(--r-control); }
  .details { display: flex; flex-direction: column; flex: 1; min-inline-size: 0; text-align: start; }
  .details bdi { font-size: var(--fs-11); color: var(--muted); text-align: start; }
  :global(button.agent-follow.footer) { margin-block-start: 4px; }

  @container (max-width: 26rem) {
    .agents > :global(button:not(.agent-summary)) { inline-size: 28px; padding-inline: 4px; }
    .agents .optional { display: none; }
  }
  @container (max-width: 10rem) {
    .agents > :global(.agent-summary) { inline-size: 28px; padding-inline: 4px; justify-content: center; }
    .agents :global(.agent-summary .truncate) { display: none; }
  }
  @media (max-width: 740px) {
    .activity-strip { --recorder-space: calc(12.5em + 68px); }
    .plugin-activity > :global(button.activity-action:has(svg)) { inline-size: 28px; padding-inline: 4px; }
    .plugin-activity .optional { display: none; }
  }
  @media (max-width: 420px) {
    .activity-strip { font-size: var(--fs-11); gap: 4px; padding-inline: 3px; }
  }
  @media (prefers-reduced-motion: reduce) {
    .plugin-activity.indicator-active > :global(.activity-main svg) { animation: none; }
  }
  @media print { .activity-strip { display: none; } }
</style>
