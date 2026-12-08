<script lang="ts">
  import { Download, ExternalLink, RefreshCw, RotateCw } from '@lucide/svelte'
  import ReleaseDetails from './ReleaseDetails.svelte'
  import StatusLine from './StatusLine.svelte'
  import { canInstall, installing, phaseOf } from './state'
  import type { Updates } from './store.svelte'

  let { updates, autoCheck, saving = false, ontoggle }: {
    updates: Updates
    autoCheck: boolean
    saving?: boolean
    ontoggle: (value: boolean) => void
  } = $props()
  const status = $derived(updates.status)
  const phase = $derived(phaseOf(status))
  const checked = $derived(status?.lastCheck?.checkedAt)

  $effect(() => { void updates.refresh() })
</script>

<p class="helper">Updates come from Edzet's official GitHub releases and are verified before installing.</p>
<dl class="facts">
  <div><dt>Current version</dt><dd>{status ? 'v' + status.currentVersion : '…'}</dd></div>
  <div><dt>Official repository</dt><dd>{status?.repository ?? 'fauzaanu/edzet'}</dd></div>
  <div><dt>Last checked</dt><dd>{checked ? new Date(checked).toLocaleString('en') : 'Never'}</dd></div>
  <div>
    <dt id="update-auto-check">Auto-check</dt>
    <dd>
      <button type="button" class="switch" role="switch" aria-checked={autoCheck} aria-labelledby="update-auto-check"
        title="Check for a new version shortly after Edzet starts" disabled={saving}
        onclick={() => ontoggle(!autoCheck)}></button>
    </dd>
  </div>
</dl>

<div class="result">
  <StatusLine {updates} />
  <ReleaseDetails {updates} />
</div>

<div class="actions">
  <button type="button" class="sm" disabled={updates.busy || installing(status) || phase === 'ready_to_restart'}
    onclick={() => void updates.check()}><RefreshCw size={14} strokeWidth={1.75} />Check now</button>
  {#if status?.lastCheck?.updateAvailable}
    <button type="button" class="ghost sm" title="Open the release on GitHub" onclick={() => updates.viewRelease()}>
      <ExternalLink size={14} strokeWidth={1.75} />View release
    </button>
  {/if}
  {#if phase === 'downloading' || phase === 'verifying'}
    <button type="button" class="sm" onclick={() => void updates.cancel()}>Cancel</button>
  {:else if phase === 'ready_to_restart'}
    <button type="button" class="sm primary" onclick={() => void updates.restart()}>
      <RotateCw size={14} strokeWidth={1.75} />Restart now
    </button>
  {:else if canInstall(status)}
    <button type="button" class="sm primary" onclick={() => void updates.install()}>
      <Download size={14} strokeWidth={1.75} />Install update
    </button>
  {/if}
</div>

<style>
  .helper { margin-block: 4px 12px; color: var(--muted); font-size: 12.5px; line-height: 1.5; }
  .facts { display: grid; margin: 0; }
  .facts > div { display: flex; align-items: center; justify-content: space-between; gap: 16px; min-block-size: 40px; }
  .facts > div + div { border-block-start: 1px solid var(--line); }
  dt { font-size: var(--fs-control); }
  dd { margin: 0; color: var(--muted); font-size: var(--fs-13); user-select: text; }
  .result { display: grid; gap: 10px; margin-block: 14px; }
  .actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; }
</style>
