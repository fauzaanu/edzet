<script lang="ts">
  import { Button, Input, SegmentedControl, Switch } from '../ui'
  import { Play } from '@lucide/svelte'
  import { variants, normalizeOutro } from './outro'
  import OutroPreview from './OutroPreview.svelte'
  import type { CanvasSpec, OutroSpec } from './types'

  let { canvas, update, preview }: {
    canvas:CanvasSpec; update:(outro:OutroSpec)=>void; preview:()=>void
  } = $props()
  const spec = $derived(normalizeOutro(canvas.outro))
  const styles = Object.keys(variants) as (keyof typeof variants)[]
  function change(patch:Partial<OutroSpec>) {
    update({ ...spec, ...canvas.outro, ...patch })
  }
</script>

<div class="line"><strong>End Card</strong>
  <Switch label="Made with Edzet end card" checked={spec.enabled} onchange={enabled => change({ enabled })}/>
</div>
<div class="options" class:muted={!spec.enabled} inert={!spec.enabled}>
  <div class="styles">
    {#each styles as variant}
      <Button variant="plain" aria-pressed={variant === spec.variant} aria-label={variants[variant]} onclick={() => change({ variant })}>
        <span class="mini"><OutroPreview spec={{ ...spec, variant }} background={canvas.background} miniature/></span>
        <span>{variants[variant]}</span>
      </Button>
    {/each}
    <Button class="preview" variant="ghost" size="sm" aria-label="Preview Outro" onclick={preview}><Play size={18}/>Preview Outro</Button>
  </div>
  <span>Duration</span>
  <SegmentedControl label="End card duration" value={String(spec.durationMs)}
    options={[1800,2400,3000].map(ms => ({ id:String(ms), label:(ms/1000).toFixed(1)+'s' }))}
    onchange={v => change({ durationMs:Number(v) })}/>
  <span>Theme</span>
  <SegmentedControl label="End card theme" value={spec.theme}
    options={[{ id:'backdrop', label:'Backdrop' }, { id:'light', label:'Light' }, { id:'dark', label:'Dark' }]}
    onchange={theme => change({ theme })}/>
  <label>Title<Input value={canvas.outro?.title ?? spec.title} placeholder="Made with Edzet"
    oninput={e => change({ title:e.currentTarget.value })}/></label>
  <label>Subtitle<Input value={canvas.outro?.subtitle ?? spec.subtitle} placeholder="Hidden"
    oninput={e => change({ subtitle:e.currentTarget.value })}/></label>
</div>

<style>
  .line { display:flex; justify-content:space-between; align-items:center; font-size:var(--fs-13) }
  .options, label { display:grid; gap:calc(4px + var(--ui-row-gap)); min-inline-size:0 }
  .muted { opacity:.6 }
  .styles { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:calc(3px + var(--ui-row-gap)) }
  .styles :global(button) {
    display:flex; flex-direction:column; align-items:center; gap:5px; min-inline-size:0; padding:4px 4px 6px;
    font-size:var(--fs-11); white-space:nowrap; border-radius:var(--r-control); background:var(--pill);
  }
  .styles :global(button:is(:hover,:focus-visible)) { background:var(--selection) }
  .styles :global(button[aria-pressed=true]) {
    background:radial-gradient(ellipse at center,var(--rail-active-bg),var(--selection)); color:var(--accent)
  }
  .mini { position:relative; inline-size:100%; aspect-ratio:1.6; overflow:hidden; border-radius:var(--r-option) }
  .styles :global(.preview) { color:var(--accent); gap:10px }
  label :global(input) { min-inline-size:0; inline-size:100%; font-size:var(--fs-12) }
</style>
