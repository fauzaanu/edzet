<script lang="ts">
  import { Button, Checkbox, SegmentedControl, Select } from '../ui'
  import { Activity, Clock, EyeOff, Globe, Keyboard, MousePointer2, Scan, Sparkles, Wrench } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { formatDuration, speeds, type TrimRules } from './trim'
  import type { AutoTrimCategoryId, DetectedCategory, TakeActivityAnalysis } from './types'

  let { rules, categories, available, change, apply, scan, highlight }: {
    rules: TrimRules; categories: DetectedCategory[]; available: boolean
    change: (rules: TrimRules) => void; apply: () => void
    scan: () => Promise<TakeActivityAnalysis>; highlight: (id?: AutoTrimCategoryId) => void
  } = $props()

  const icons = {
    typing: Keyboard, ai_thinking: Sparkles, agent_browsing: Globe, agent_tools: Wrench,
    unfocused: EyeOff, idle: Clock, browsing: MousePointer2, activity: Activity,
  }
  const actions = [{ id:'keep', label:'Keep' }, { id:'speed', label:'Speed' }, { id:'cut', label:'Cut' }] as const
  // Include preset-only values while selected (Balanced 5×, Tight 1.2s, Tutorial 2.5s).
  const pauses = [1000, 1500, 2000, 3000, 4000]
  const rates = speeds.filter(speed => speed !== 5)
  function choices(values: number[], current?: number) {
    return current && !values.includes(current) ? [...values, current].sort((a, b) => a - b) : values
  }
  const hasIdle = $derived(categories.some(cat => cat.id === 'idle'))
  let scanning = $state(false)
  let result = $state('')
  async function analyze() {
    if (scanning) return
    scanning = true
    try {
      const analysis = await scan()
      result = analysis.ffmpegAvailable
        ? formatDuration(analysis.totalStaticMs) + ' static detected'
        : 'Static detection needs FFmpeg.'
    } catch (error) { result = errorMessage(error) }
    finally { scanning = false }
  }
</script>

{#snippet scanButton(label: string)}
  <Button variant="ghost" size="sm" class="scan" disabled={!available || scanning} onclick={analyze} title="Scan Static Screen">
    <Scan size={14} variant="linear"/>{label}
  </Button>
{/snippet}

<section aria-label="Auto-Trim Rules">
  <header>
    <strong>Auto-Trim Rules</strong>
    <span role="status">{!available ? 'Requires FFmpeg to scan' : scanning ? 'Scanning…' : result}</span>
    {#if !hasIdle}{@render scanButton('Scan Static')}{/if}
    <Button size="sm" variant="primary" onclick={apply}>Apply Auto-Trim</Button>
  </header>
  <div class="rows">
    {#each categories as cat (cat.id)}
      {@const Icon = icons[cat.id]}
      {@const rule = rules[cat.id]}
      {@const patch = (values: typeof rule) => change({ ...rules, [cat.id]: { ...rule, ...values } })}
      <div class="rule" role="group" aria-label={cat.label}
        onpointerenter={() => highlight(cat.id)} onpointerleave={() => highlight()}>
        <div class="title">
          <strong><Icon size={16} variant="linear"/>{cat.label}</strong>
          <span class="badge">{cat.spanCount} {cat.spanCount === 1 ? 'span' : 'spans'} · {formatDuration(cat.totalMs)}</span>
          {#if cat.id === 'typing' && cat.hasChatScope && cat.hasWorkScope}
            <label>Scope
              <Select label="Typing scope" size="sm" value={rule.scope} disabled={rule.action === 'keep'}
                onchange={e => patch({ scope: e.currentTarget.value as typeof rule.scope })}>
                <option value="all">All</option><option value="chat">Chat only</option><option value="workspace">Workspace</option>
              </Select>
            </label>
          {/if}
        </div>
        <div class="actions">
          <SegmentedControl label={cat.label} options={actions} value={rule.action ?? 'keep'} onchange={action => patch({ action })} />
          <div class="modifier">
            <Select size="sm" label={cat.label + ' speed'} disabled={rule.action !== 'speed'} value={rule.speed}
              onchange={e => patch({ speed: Number(e.currentTarget.value) })}>
              {#each choices(rates, rule.speed) as speed}<option value={speed}>{speed}×</option>{/each}
            </Select>
            {#if cat.id === 'typing' && rule.action === 'cut'}
              <label class="snap" title="Keep the last 250 ms of typing">
                <Checkbox checked={!!rule.endBufferMs} onchange={e => patch({ endBufferMs: e.currentTarget.checked ? 250 : 0 })}/>
                250 ms snap-in
              </label>
            {/if}
          </div>
        </div>
        {#if cat.id === 'idle'}
          <div class="detail">
            <label>Min pause
              <Select label="Minimum pause" size="sm" disabled={rule.action === 'keep'} value={rule.minMs}
                onchange={e => patch({ minMs: Number(e.currentTarget.value) })}>
                {#each choices(pauses, rule.minMs) as ms}
                  <option value={ms}>{(ms / 1000).toFixed(1)}s</option>
                {/each}
              </Select>
            </label>
            <label><Checkbox checked={rules.useVisualStatic} disabled={!available}
              onchange={e => change({ ...rules, useVisualStatic:e.currentTarget.checked })}/>Detect static screen</label>
            {@render scanButton('Scan Now')}
          </div>
        {/if}
      </div>
    {/each}
  </div>
</section>

<style>
  section { margin-block-end:12px; padding:10px; background:var(--frame); border-radius:var(--r-control); font-size:var(--fs-12) }
  header, strong, .title, .actions, label, .detail { display:flex; align-items:center; gap:7px }
  header, .title, .detail { flex-wrap:wrap; row-gap:var(--ui-row-gap) }
  header { padding:0 8px 6px; font-size:var(--fs-13) }
  header strong { margin-inline-end:auto }
  header span { min-inline-size:0; overflow-wrap:anywhere; font-size:var(--fs-12); color:var(--muted) }
  .rows { display:flex; flex-direction:column; gap:var(--ui-row-gap); max-block-size:45vh; overflow:auto }
  .rule { flex:none; display:grid; align-items:center; grid-template-columns:minmax(0,1fr) 264px; gap:var(--ui-row-gap) 12px; padding:5px 8px; border-radius:var(--r-control) }
  .rule:hover, .rule:focus-within { background:var(--hover) }
  strong :global(svg), .detail, .snap, .title label { color:var(--muted) }
  .rule:hover strong, .rule:hover strong :global(svg) { color:var(--accent) }
  .badge { padding:2px 7px; border-radius:var(--r-full); color:var(--muted); background:var(--pill); font-size:var(--fs-11); font-variant-numeric:tabular-nums; white-space:nowrap }
  .actions :global(.ui-choices) { flex:1; flex-wrap:nowrap }
  .actions :global(.ui-choices button) { padding-inline:5px; font-size:var(--fs-12) }
  .rule :global(.ui-select) { font-size:var(--fs-12) }
  .modifier { display:grid; inline-size:82px; align-items:center }
  .modifier :global(.ui-select), .snap { grid-area:1/1 }
  .modifier :global(.ui-select:disabled) { visibility:hidden }
  .snap { font-size:var(--fs-11); line-height:1.2; gap:5px }
  .detail { grid-column:1/-1; padding-inline-start:23px; column-gap:16px }
  .detail label { white-space:nowrap }
  .detail label:has(:disabled) { color:var(--quiet) }
  @container (max-width:550px) {
    header :global(.scan) { order:1 }
    header span { order:2 }
  }
  @container (max-width:500px) {
    .rule { grid-template-columns:1fr }
    .detail { padding:0 }
    .modifier { inline-size:76px }
  }
</style>
