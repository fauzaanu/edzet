<script lang="ts">
  import { Button, SegmentedControl, Select, Slider, Switch } from '../ui'
  import Disclosure from '../ui/Disclosure.svelte'
  import { Crop, Focus, RefreshCw } from '@lucide/svelte'
  import { evaluateCamera } from './camera'
  import type { CameraKeyframe, CanvasSpec, CutSegment, Pane } from './types'

  let { canvas, frames, time, update, regenerate, selected, editCrop, showFocus = $bindable(false) }: {
    selected?:CutSegment; editCrop:()=>void; showFocus:boolean
    canvas: CanvasSpec; frames: CameraKeyframe[]; time: number
    update: (patch: Partial<CanvasSpec>, rebuild?: boolean) => void; regenerate: () => void
  } = $props()

  const mode = $derived(canvas.verticalFraming ?? 'auto-follow')
  const ratio = $derived(Math.round((canvas.splitRatio || .58) * 100))
  const active = $derived(evaluateCamera(frames, time).pane)
  const panes = { workspace:'Workspace', extension:'Extension', projects:'Projects', chat:'Chat' }
  const names: Record<string, string> = { ...panes, 'split-stack':'Split Stack', full:'Full', usage:'Usage', custom:'Custom crop' }
</script>

{#snippet picker(top: boolean)}
  {@const label = top ? 'Top pane' : 'Bottom pane'}
  <label>{label}
    <Select size="sm" {label} value={top ? canvas.splitTopPane || 'workspace' : canvas.splitBottomPane || 'chat'}
      onchange={e => update({ [top ? 'splitTopPane' : 'splitBottomPane']:e.currentTarget.value })}>
      {#each (top ? ['workspace','extension','projects','chat'] : ['chat','extension','workspace','projects']) as pane}
        <option value={pane}>{panes[pane as Pane]}</option>
      {/each}
    </Select>
  </label>
{/snippet}

<Button size="sm" disabled={!selected || selected.action === 'cut'} onclick={editCrop}>
  <Crop size={14}/>{selected?.customCropRect ? 'Edit crop' : 'Custom crop'}
</Button>
<Disclosure open={canvas.aspectRatio === '9:16'} gap="12px">
  <div class="framing">
    <Select label="Vertical framing" value={mode} onchange={e => update({ verticalFraming:e.currentTarget.value as typeof mode })}>
      <option value="pane-director">Smart Pane</option><option value="split-stack">Split Stack</option>
      <option value="auto-follow">Cursor Follow</option><option value="fit">Fit</option>
    </Select>
    <div class="settings">
      {#if mode === 'split-stack'}
        {@render picker(true)}
        {@render picker(false)}
        <div class="balance">Split balance <span>{ratio}% top</span></div>
        <Slider label="Split balance" min="35" max="70" value={ratio}
          oninput={e => update({ splitRatio:e.currentTarget.valueAsNumber / 100 }, false)}/>
      {:else if mode === 'pane-director'}
        <span>Hold smoothing</span>
        <SegmentedControl label="Hold smoothing" value={String(canvas.directorHoldMs || 1500)}
          options={['1000','1500','2500'].map(id => ({ id, label:(Number(id)/1000).toFixed(1) + 's' }))}
          onchange={v => update({ directorHoldMs:Number(v) })}/>
        <div class="framing-pill"><Focus size={15}/>Framing: {names[active ?? ''] ?? 'Full'}</div>
      {:else}
        <p>{mode === 'fit' ? 'Keep the entire window in view. Choosing a segment pane switches to Smart Pane.'
          : 'Follow pointer movement and zoom in on clicks and typing.'}</p>
      {/if}
    </div>
    <div class="smart" class:inactive={mode !== 'pane-director'} inert={mode !== 'pane-director'}>
      <div class="balance" title="Keep the active form, composer or dialog in frame">Smart HTML focus
        <Switch label="Smart HTML focus" checked={canvas.smartHtmlFocus !== false} onchange={smartHtmlFocus => update({ smartHtmlFocus })}/>
      </div>
      <div class="balance">Exclude recording HUD
        <Switch label="Exclude recording HUD" checked={canvas.excludeRecordingHud !== false} onchange={excludeRecordingHud => update({ excludeRecordingHud })}/>
      </div>
      <div class="balance">Show focus box
        <Switch label="Show focus box" disabled={canvas.smartHtmlFocus === false} bind:checked={showFocus}/>
      </div>
    </div>
    <Button size="sm" disabled={mode === 'fit'} onclick={regenerate}><RefreshCw size={13}/>Regenerate Camera</Button>
  </div>
</Disclosure>

<style>
  .smart { display:grid; gap:calc(6px + var(--ui-row-gap)) }
  .inactive { opacity:.48 }
  .framing, .settings { display:flex; flex-direction:column; gap:calc(4px + var(--ui-row-gap)) }
  .settings { min-block-size:calc(var(--h-control) * 2 + var(--ui-choice-height) + 16px + (4px + var(--ui-row-gap)) * 3); justify-content:center }
  .framing :global(.ui-choices) { inline-size:100%; flex-wrap:nowrap }
  .framing :global(.ui-choices button) { padding-inline:4px; font-size:var(--fs-12) }
  label, .balance, .framing-pill { display:flex; justify-content:space-between; align-items:center; gap:6px; min-block-size:16px }
  label :global(.ui-select) { font-size:var(--fs-12); max-inline-size:60% }
  .balance span, p { color:var(--muted) }
  p { line-height:1.6; margin:0 }
  .framing-pill { justify-content:center; background:var(--selection); color:var(--accent); border-radius:var(--r-full); min-block-size:var(--h-compact) }
</style>
