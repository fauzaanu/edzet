<script lang="ts">
  import { ChevronDown, ChevronUp, Eye, EyeOff, RefreshCw, RotateCw } from '@lucide/svelte'
  import { Badge, Button, EmptyState, IconButton, PanelHeader, Section } from '$lib/ui'
  import { quotaTone } from '$lib/ai/quota'
  import ProviderIcon from '$lib/components/ProviderIcon.svelte'
  import type { Props } from '../props'

  let { usage = $bindable() }: { usage: Props['usage'] } = $props()
  let hidden = $state<string[]>([])
  let refreshing = $state(false)
  const collapsed = $derived(usage === 'Collapsed')
  const loading = $derived(refreshing || usage === 'Loading')
  const providers = [
    { id: 'codex', name: 'Codex', plan: 'Pro Lite', groups: [
      { name: '', windows: [{ period: 'Weekly', left: 85, low: 4, reset: '6d 7h' }] },
    ] },
    { id: 'antigravity', name: 'Antigravity', plan: 'Local CLI', groups: [
      { name: 'Gemini Models', windows: [
        { period: '5-hour', left: 100, low: 15, reset: '4h 47m' },
        { period: 'Weekly', left: 3, low: 1, reset: '4d 15h' },
      ] },
      { name: 'Claude & GPT', windows: [
        { period: '5-hour', left: 100, low: 10, reset: '4h 47m' },
        { period: 'Weekly', left: 99, low: 2, reset: '3d 23h' },
      ] },
    ] },
  ]

  $effect(() => {
    if (!refreshing) return
    const timer = setTimeout(() => refreshing = false, 800)
    return () => clearTimeout(timer)
  })
</script>

<PanelHeader title="Usage">
  <IconButton label={collapsed ? 'Expand usage' : 'Collapse usage'} aria-expanded={!collapsed} size="sm"
    onclick={() => usage = collapsed ? 'Normal' : 'Collapsed'}>
    {#if collapsed}<ChevronUp size={16} />{:else}<ChevronDown size={16} />{/if}
  </IconButton>
  <IconButton label="Refresh usage" size="sm" disabled={loading} onclick={() => refreshing = true}><RefreshCw size={15} /></IconButton>
</PanelHeader>
<div class="body" aria-live="polite" aria-busy={loading}>
  {#if loading || usage === 'Empty'}
    <EmptyState message={loading ? 'Checking usage…' : 'No usage reported yet'} />
  {:else}
    {#each providers.filter(item => !hidden.includes(item.id)) as provider (provider.id)}
      {#if collapsed}
        <Button variant="ghost" size="sm" onclick={() => usage = 'Normal'}>
          <ProviderIcon provider={provider.id} />{provider.name}
          <Badge>{Math.max(...provider.groups.map(group => Math.min(...group.windows.map(item => item.left))))}% left</Badge>
        </Button>
      {:else}
        <Section title={provider.name}>
          {#snippet actions()}
            <span class="logo"><ProviderIcon provider={provider.id} /></span>
            <Badge tone={provider.id === 'codex' ? 'accent' : 'neutral'}>{provider.plan}</Badge>
            <IconButton label={'Hide ' + provider.name} size="sm" onclick={() => hidden.push(provider.id)}><EyeOff size={14} /></IconButton>
          {/snippet}
          {#each provider.groups as group}
            {#if group.name}<h4>{group.name}</h4>{/if}
            {#each group.windows as item}
              {@const left = usage === 'Low Quota' ? item.low : item.left}
              <div class="window" data-tone={quotaTone(left)}>
                <div class="summary">
                  {item.period}<strong>{left}% left</strong><span><RotateCw size={11} />{item.reset}</span>
                </div>
                <div class="track" role="meter" aria-label={[provider.name, group.name, item.period].join(' ')}
                  aria-valuemin={0} aria-valuemax={100} aria-valuenow={left} aria-valuetext={left + '% left'}>
                  <div style:inline-size={left + '%'}></div>
                </div>
              </div>
            {/each}
          {/each}
        </Section>
      {/if}
    {/each}
    {#each providers.filter(item => hidden.includes(item.id)) as provider}
      <Button size="sm" variant="ghost" onclick={() => hidden = hidden.filter(id => id !== provider.id)}>
        <Eye size={14} />Show {provider.name}
      </Button>
    {/each}
  {/if}
</div>

<style>
  .body { padding: var(--ui-spacing); display: flex; flex-direction: column; gap: var(--ui-spacing); }
  .body :global(.ui-section) {
    padding: var(--ui-spacing) calc(var(--ui-spacing) * 1.5) calc(var(--ui-spacing) * 1.5);
    background: var(--surface); border: 1px solid var(--line); border-radius: var(--r-control);
  }
  .body :global(.ui-header h3) { font-size: var(--fs-14); }
  .logo { order: -1; display: flex; }
  h4 { color: var(--muted); font-weight: 600; font-size: var(--fs-12); }
  .window + h4 { margin-block-start: var(--ui-spacing); }
  .summary, .summary span { display: flex; align-items: center; gap: var(--ui-spacing); }
  .summary { color: var(--muted); font-variant-numeric: tabular-nums; font-size: var(--fs-12); }
  .summary span {
    gap: var(--space-tight); border-radius: var(--r-full); background: var(--paper);
    padding-inline: var(--ui-spacing); min-block-size: var(--fs-18);
  }
  .window { --level: var(--accent-solid); }
  .window[data-tone="danger"] { --level: var(--danger); }
  .window[data-tone="warning"] { --level: var(--warning); }
  strong { color: var(--level); margin-inline-start: auto; }
  .track { margin-block-start: var(--space-tight); background: var(--bezel); border-radius: var(--r-full); }
  .track div { background: var(--level); border-radius: inherit; block-size: var(--space-tight); }
</style>
