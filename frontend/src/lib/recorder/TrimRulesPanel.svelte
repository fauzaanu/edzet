<script lang="ts">
  import { Button, Checkbox, SegmentedControl, Select } from '../ui'
  import { Clock, Keyboard, Monitor, Scan, Sparkles } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { recorderRpc } from './rpc'
  import { categories, speeds, type TrimRules } from './trim'

  let { rules, takeId, available, change, apply }: {
    rules: TrimRules; takeId: string; available: boolean
    change: (rules: TrimRules) => void; apply: () => void
  } = $props()

  const rows = {
    typing: ['Typing', Keyboard], aiThinking: ['AI Thinking', Sparkles],
    idle: ['Idle & Static Screen', Clock], unfocused: ['Away from Edzet', Monitor],
  } as const
  const actions = [{ id:'keep', label:'Keep' }, { id:'speed', label:'Speed' }, { id:'cut', label:'Cut' }] as const
  let scanning = $state(false)
  let result = $state('')
  async function scan() {
    if (scanning) return
    scanning = true
    try {
      const analysis = await recorderRpc.AnalyzeTakeActivity(takeId)
      const seconds = Math.round(analysis.totalStaticMs / 1000)
      result = analysis.ffmpegAvailable
        ? (seconds >= 60 ? Math.floor(seconds / 60) + 'm ' : '') + seconds % 60 + 's static detected'
        : 'Static detection needs FFmpeg.'
    } catch (error) { result = errorMessage(error) }
    finally { scanning = false }
  }
</script>

<section aria-label="Auto-Trim Rules">
  <header><strong>Auto-Trim Rules</strong><Button size="sm" variant="primary" onclick={apply}>Apply Auto-Trim</Button></header>
  {#each categories as key}
    {@const [title, Icon] = rows[key]}
    {@const rule = rules[key]}
    {@const patch = (values: typeof rule) => change({ ...rules, [key]: { ...rule, ...values } })}
    <div class="rule">
      <strong><Icon size={15}/>{title}</strong>
      <div class="actions">
        <SegmentedControl label={title} options={actions} value={rule.action ?? 'keep'} onchange={action => patch({ action })} />
        <Select size="sm" label={title + ' speed'} disabled={rule.action !== 'speed'} value={rule.speed}
          onchange={e => patch({ speed: Number(e.currentTarget.value) })}>
          {#each speeds as speed}<option value={speed}>{speed}×</option>{/each}
        </Select>
      </div>
      <div class="detail">
        {#if key === 'typing'}
          <Select label="Typing scope" size="sm" value={rule.scope} disabled={rule.action === 'keep'}
            onchange={e => patch({ scope: e.currentTarget.value as typeof rule.scope })}>
            <option value="all">All</option><option value="chat">Chat only</option><option value="workspace">Workspace</option>
          </Select>
          <label title="Finish beat · Keep the last 250 ms of typing">
            <Checkbox label="Finish beat" checked={!!rule.endBufferMs} disabled={rule.action !== 'cut'}
              onchange={e => patch({ endBufferMs: e.currentTarget.checked ? 250 : 0 })}/>
            {rule.endBufferMs ? '250 ms snap-in' : 'Hard cut'}
          </label>
        {:else if key === 'idle'}
          <label>Min pause
            <Select label="Minimum pause" size="sm" disabled={rule.action === 'keep'} value={rule.minMs}
              onchange={e => patch({ minMs: Number(e.currentTarget.value) })}>
              {#each [1000,1200,1500,2000,2500,3000,4000] as ms}<option value={ms}>{(ms / 1000).toFixed(1)}s</option>{/each}
            </Select>
          </label>
        {:else if key === 'aiThinking'}
          <span>While waiting for a response</span>
        {:else}
          <span>While another app is active</span>
        {/if}
      </div>
    </div>
    {#if key === 'idle'}
      <div class="scan">
        <label><Checkbox checked={rules.useVisualStatic} disabled={!available}
          onchange={e => change({ ...rules, useVisualStatic:e.currentTarget.checked })}/>Detect static screen</label>
        <Button variant="ghost" size="sm" disabled={!available || scanning} onclick={scan}><Scan size={14}/>Scan Now</Button>
        <span role="status">{!available ? 'Requires FFmpeg' : scanning ? 'Scanning…' : result}</span>
      </div>
    {/if}
  {/each}
</section>

<style>
  section { display:flex; flex-direction:column; gap:var(--ui-row-gap); margin-block-end:12px; padding:10px 12px; background:var(--frame); border-radius:var(--r-control) }
  header, strong, .actions, label, .detail, .scan { display:flex; align-items:center; gap:7px }
  header { justify-content:space-between; padding-block-end:6px; font-size:var(--fs-13) }
  .rule { display:grid; align-items:center; grid-template-columns:minmax(144px,1fr) 247px minmax(230px,1.5fr); gap:var(--ui-row-gap) 12px; padding-block:3px }
  strong :global(svg) { color:var(--muted) }
  .actions :global(.ui-choices) { flex:1; flex-wrap:nowrap }
  .actions :global(.ui-choices button) { padding-inline:5px; font-size:var(--fs-12) }
  .actions :global(.ui-select) { inline-size:68px }
  .detail label, .scan label { white-space:nowrap }
  .detail, .scan { color:var(--muted); flex-wrap:wrap; row-gap:var(--ui-row-gap) }
  .detail :global(.ui-select) { font-size:var(--fs-12) }
  .detail label:has(:disabled) { color:var(--quiet) }
  .scan { padding-inline-start:22px; overflow-wrap:anywhere }
  .scan span { color:var(--accent); min-block-size:1.4em }
  @container (max-width:690px) {
    .rule { grid-template-columns:minmax(144px,1fr) 247px }
    .detail { grid-column:2 }
    .detail span { display:none }
  }
  @container (max-width:440px) {
    .rule { grid-template-columns:1fr; padding-block:5px }
    .detail { grid-column:1 }
    .scan { padding:0 }
    .scan span { flex-basis:100% }
  }
</style>
