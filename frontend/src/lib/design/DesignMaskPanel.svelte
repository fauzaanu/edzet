<script lang="ts">
  import { Button, Checkbox, Input, Select, Slider, Textarea } from '../ui'
  import { untrack } from 'svelte'
  import { Target, type BrushStroke } from '../../../bindings/edzet/internal/design/masking/models'
  import type { MaskRequest } from '../../../bindings/edzet/internal/app/models'
  import * as api from '../../../bindings/edzet/internal/desktop/designservice'
  import { workspace, type MediaItem } from '../api/workspace'
  import { errorMessage } from '../api/errors'
  import { encodeMediaPath, localMarkdownMedia } from '../media'
  import { settings } from '../stores/settings.svelte'
  import { studio } from '../stores/workspace.svelte'
  import FontPicker from '../components/FontPicker.svelte'
  import DesignImagePicker from './DesignImagePicker.svelte'
  import DesignPickObjectModal from './DesignPickObjectModal.svelte'
  import DesignMaskBrushModal from './DesignMaskBrushModal.svelte'
  import type { DesignEditor } from './design.svelte'
  import type { Layer, Mask } from './types'
  import { directions, shapes } from './masking'

  let { d, layer }: { d: DesignEditor; layer: Layer } = $props()
  const modes = {
    none: 'None',
    'clip-shape': 'Clip Shape',
    'text-clip': 'Text Clip',
    gradient: 'Gradient',
    subject: 'Subject',
    alpha: 'Alpha',
  }
  const mask = $derived(layer.mask)
  // A bitmap mode needs a real asset. Keep it local until the user picks one.
  let pending = $state<'subject' | 'alpha'>()
  let mode = $derived(pending ?? mask?.kind ?? 'none')
  let media = $state.raw<MediaItem[]>([])
  let dialog = $state<{ kind: 'brush' | 'pick'; version: number }>()
  let tolerance = $state(0.12),
    expand = $state(0),
    feather = $state(0),
    contrast = $state(1)
  let message = $state('')
  const url = (path: string) => localMarkdownMedia(encodeMediaPath(path))?.url || ''

  $effect(() => {
    if (mode === 'text-clip') untrack(() => void settings.loadSystemFonts())
  })

  $effect(() => {
    void studio.mediaRevision
    if (mode !== 'alpha' && !(mode === 'subject' && layer.kind !== 'image')) return
    let stale = false
    void workspace
      .ListMedia()
      .then((items) => {
        if (!stale) media = (items ?? []).filter((item) => item.kind === 'image')
      })
      .catch((e) => {
        if (!stale) message = errorMessage(e)
      })
    return () => {
      stale = true
    }
  })

  function setMask(next: Mask | null) {
    pending = undefined
    message = ''
    void d.patch({ mask: next }, layer.id)
  }
  function patch(changes: Partial<Mask>) {
    if (mask) setMask({ ...mask, ...changes })
  }
  function patchNumber(e: Event & { currentTarget: HTMLInputElement }, key: keyof Mask, min: number, max: number) {
    const v = e.currentTarget.valueAsNumber
    if (e.currentTarget.value !== '' && Number.isFinite(v)) patch({ [key]: Math.min(max, Math.max(min, v)) })
  }
  function choose(kind: Mask['kind']) {
    message = ''
    if (kind === 'subject' || kind === 'alpha') {
      pending = mask?.kind === kind ? undefined : kind
    } else if (kind === 'none') setMask(null)
    else if (kind === 'text-clip')
      setMask({
        kind,
        text: 'Text',
        fontSize: Math.max(1, Math.round(Math.min(layer.width / 2, layer.height * 0.6))),
        fontWeight: 700,
        align: 'center',
        direction: 'auto',
      })
    else if (kind === 'gradient') setMask({ kind, direction: 'down' })
    else setMask({ kind, shape: 'rounded' })
  }
  async function isolate(req: MaskRequest, version = d.version) {
    message = 'Isolating…'
    try {
      await d.maskEdit(version, async () => {
        const result = await api.MaskLayer(d.id, version, layer.id, req)
        pending = undefined
        message = result.warning || Math.round(result.coverage * 100) + '% of the image selected'
        return result.design
      })
    } catch (e) {
      message = errorMessage(e)
      if (dialog) throw e
    }
  }
  function brush(strokes: BrushStroke[]) {
    const version = dialog!.version
    return d.maskEdit(version, () => api.RefineMaskBrush(d.id, version, layer.id, strokes))
  }
  async function refine() {
    const version = d.version
    try {
      await d.maskEdit(version, () => api.RefineMaskEdge(d.id, version, layer.id, expand, feather, contrast))
      message = 'Edge refined'
      expand = feather = 0
      contrast = 1
    } catch (e) {
      message = errorMessage(e)
    }
  }
</script>

<fieldset disabled={d.locked || layer.locked || d.busy}>
  <label>
    Mode
    <Select
      aria-label="Mask mode"
      value={mode}
      onchange={(e) => choose(e.currentTarget.value as Mask['kind'])}
    >
      {#each Object.entries(modes) as [key, label]}<option value={key}>{label}</option>{/each}
    </Select>
  </label>
  {#if mode === 'clip-shape' || mode === 'gradient'}
    {@const shape = mode === 'clip-shape'}
    <label>
      {shape ? 'Shape' : 'Direction'}
      <Select
        value={shape ? mask?.shape || 'rounded' : mask?.direction || 'down'}
        onchange={(e) => patch({ [shape ? 'shape' : 'direction']: e.currentTarget.value })}
      >
        {#each shape ? shapes : directions as value}<option {value}>{value}</option>{/each}
      </Select>
    </label>
  {:else if mode === 'text-clip'}
    <label class="full">
      Mask text<Textarea
        dir="auto"
        rows={2}
        value={mask?.text || ''}
        onchange={(e) => patch({ text: e.currentTarget.value })}></Textarea>
    </label>
    <div class="full">
      <FontPicker
        label="Font"
        value={mask?.fontFamily || ''}
        fonts={settings.systemFonts}
        loading={settings.fontsLoading}
        automaticLabel="Automatic"
        filter="all"
        onopen={() => void settings.loadSystemFonts()}
        onchange={(v) => patch({ fontFamily: v })}
      />
    </div>
    <label>
      Size<Input
        type="number"
        min="1"
        max="8192"
        value={mask?.fontSize || 48}
        onchange={(e) => patchNumber(e, 'fontSize', 1, 8192)}
      />
    </label>
    <label>
      Weight<Input
        type="number"
        min="1"
        max="1000"
        step="100"
        value={mask?.fontWeight || 400}
        onchange={(e) => patchNumber(e, 'fontWeight', 1, 1000)}
      />
    </label>
    <label>
      Align<Select value={mask?.align || 'center'} onchange={(e) => patch({ align: e.currentTarget.value })}>
        {#each ['start', 'center', 'end', 'left', 'right'] as v}<option>{v}</option>{/each}
      </Select>
    </label>
    <label>
      Direction<Select
        value={mask?.direction || 'auto'}
        onchange={(e) => patch({ direction: e.currentTarget.value })}
      >
        {#each ['auto', 'rtl', 'ltr'] as v}<option>{v}</option>{/each}
      </Select>
    </label>
    <label>
      Line height<Input
        type="number"
        min="0.1"
        max="20"
        step="0.1"
        value={mask?.lineHeight || 1.2}
        onchange={(e) => patchNumber(e, 'lineHeight', 0.1, 20)}
      />
    </label>
    <label>
      Tracking<Input
        type="number"
        min="-8192"
        max="8192"
        value={mask?.letterSpacing || 0}
        onchange={(e) => patchNumber(e, 'letterSpacing', -8192, 8192)}
      />
    </label>
  {:else if mode === 'alpha' || (mode === 'subject' && layer.kind !== 'image')}
    <div class="full matte-picker">
      <span class="field-label">Matte image</span>
      <DesignImagePicker
        compact
        items={media}
        selected={mode === mask?.kind ? mask.maskSrc || '' : ''}
        onselect={(item) => setMask({ kind: mode, maskSrc: item.path })}
      />
    </div>
  {:else if mode === 'subject'}
    <div class="actions full">
      <Button onclick={() => isolate({ target: Target.TargetSubject })}>Isolate Subject</Button>
      <Button onclick={() => isolate({ target: Target.TargetPerson })}>Isolate Person</Button>
      <Button onclick={() => (dialog = { kind: 'pick', version: d.version })}>Pick Object</Button>
      <Button
        disabled={mask?.kind !== 'subject'}
        onclick={() => (dialog = { kind: 'brush', version: d.version })}
      >
        Brush Refine
      </Button>
    </div>
    <label class="full slider">
      Tolerance<Slider min="0" max="1" step=".01" bind:value={tolerance} /><output>
        {Math.round(tolerance * 100)}%
      </output>
    </label>
    <Button
      class="full"
      onclick={() => isolate({ target: Target.TargetSubject, mode: 'tolerance', tolerance })}
    >
      Isolate by Color
    </Button>
    {#if mask?.kind === 'subject'}
      <strong class="full">Edge Refine</strong>
      <label class="full slider">
        Expand/Choke<Slider min="-20" max="20" bind:value={expand} /><output>{expand}</output>
      </label>
      <label class="full slider">
        Feather<Slider min="0" max="50" bind:value={feather} /><output>{feather}</output>
      </label>
      <label class="full slider">
        Contrast<Slider min=".5" max="4" step=".1" bind:value={contrast} /><output>
          {contrast.toFixed(1)}
        </output>
      </label>
      <Button class="full" disabled={!expand && !feather && contrast === 1} onclick={refine}>Apply</Button>
    {/if}
  {/if}
  {#if mask && mask.kind !== 'none' && !pending}
    <label>
      {mode === 'subject' ? 'Mask feather' : 'Feather'}<Input
        aria-label="Mask feather"
        type="number"
        min="0"
        max="8192"
        value={mask.feather || 0}
        onchange={(e) => patchNumber(e, 'feather', 0, 8192)}
      />
    </label>
    <label class="toggle">
      <Checkbox
        checked={mask.invert}
        onchange={(e) => patch({ invert: e.currentTarget.checked })}
      />Invert
    </label>
  {/if}
  {#if mode !== 'none'}
    <Button variant="ghost" class="full" onclick={() => setMask(null)}>Clear Mask</Button>
  {/if}
  {#if message}<span class="full" role="status">{message}</span>{/if}
</fieldset>
{#if dialog?.kind === 'pick' && layer.src}
  <DesignPickObjectModal
    imageSource={url(layer.src)}
    detect={async () => (await api.DetectMaskTargets(d.id, layer.id)).instances ?? []}
    onApply={(instances) => isolate({ target: Target.TargetObject, instances }, dialog!.version)}
    onclose={() => (dialog = undefined)}
  />
{:else if dialog?.kind === 'brush' && layer.src && mask?.maskSrc}
  <DesignMaskBrushModal
    imageSource={url(layer.src)}
    maskSource={url(mask.maskSrc)}
    inverted={mask.invert}
    onRefineMask={brush}
    onclose={() => (dialog = undefined)}
  />
{/if}

<style>
  fieldset,
  .actions {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
    min-inline-size: 0;
    border: 0;
    padding: 0;
    margin: 0;
  }
  .full,
  fieldset > :global(button.full) {
    grid-column: 1/-1;
    min-inline-size: 0;
  }
  label,
  span {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--fs-12);
    color: var(--muted);
    min-inline-size: 0;
  }
  label :global(input:not([type='checkbox'])),
  label :global(select),
  label :global(textarea) {
    min-inline-size: 0;
    inline-size: 100%;
    box-sizing: border-box;
    padding: 5px 8px;
    font-size: var(--fs-13);
  }
  .slider,
  .toggle {
    flex-direction: row;
    align-items: center;
    gap: 8px;
  }
  .slider :global(input) {
    flex: 1;
    padding: 0;
  }
  output {
    min-width: 32px;
    text-align: end;
    font-variant-numeric: tabular-nums;
  }
  strong {
    font-weight: 600;
    border-top: 1px solid var(--line);
    padding-top: 12px;
    margin-top: 3px;
  }
  .actions :global(button),
  fieldset > :global(button) {
    font-size: var(--fs-12);
    white-space: normal;
    padding: 5px 7px;
  }
  label :global(textarea) {
    resize: vertical;
  }
</style>
