<script lang="ts">
  import { Button, Checkbox, Input, Select, Textarea } from '../ui'
  import { onDestroy, tick } from 'svelte'
  import { ai } from '../api/ai'
  import { errorMessage } from '../api/errors'
  import { plugins } from '../plugins/runtime.svelte'
  import { GenerateDesignImages } from '../../../bindings/edzet/internal/desktop/designservice'
  import type { GeneratedImage } from '../../../bindings/edzet/internal/ai/models'
  import type { DesignEditor } from './design.svelte'
  import type { Layer } from './types'
  import { actions, editModels, isSplitModel, matchRatio, ratios, type EditModel } from './imageEdit'

  let { d, layer }: { d: DesignEditor; layer: Layer } = $props()
  let section: HTMLDetailsElement
  let previewStrip = $state<HTMLDivElement>()
  let models = $state.raw<EditModel[]>([])
  let loading = $state(false),
    loaded = $state(false)
  let modelIndex = $state(0),
    action = $state('edit'),
    prompt = $state('')
  let aspect = $state('layer'),
    size = $state('1K'),
    count = $state(2)
  let planes = $state('Clean Background\nForeground Subject')
  let names = $state<string[]>([])
  let groupName = $state('Cutouts'),
    hideSource = $state(true),
    keepBackground = $state(false)
  let context = $state(false),
    mode = $state('new_layer')
  const hasMask = $derived(!!layer.mask?.maskSrc && ['alpha', 'subject'].includes(layer.mask.kind))
  let useMask = $derived(hasMask)
  const splitting = $derived(action === 'decompose')
  const model = $derived(splitting ? models.find(isSplitModel) : models[modelIndex])
  const planeNames = $derived(planes.split('\n').map((v) => v.trim()).filter(Boolean))
  const invalidPlanes = $derived(splitting && (planeNames.length < 2 || planeNames.length > 4))
  const supports8K = $derived(!!model && isSplitModel(model))
  $effect(() => {
    if (size === '8K' && !supports8K) size = '4K'
  })
  const ratio = $derived(
    aspect === 'layer'
      ? matchRatio(layer)
      : aspect === 'artboard' && d.scene
        ? matchRatio(d.scene.artboard)
        : aspect,
  )
  let active = $state.raw<AbortController>()
  let applying = $state(false),
    message = $state(''),
    notes = $state('')
  let results = $state.raw<GeneratedImage[]>([])
  let version = $state(0),
    selected = $state(0)
  const disabled = $derived(d.locked || layer.locked || applying)
  const stale = $derived(results.length > 0 && version !== d.version)
  onDestroy(() => active?.abort())

  export async function openSplit() {
    section.open = true
    if (!active && !applying && !splitting) {
      const split = actions.find(([id]) => id === 'decompose')!
      choose(split[0], split[2])
    }
    const discovery = !loaded && discover()
    await tick()
    if (!section?.open) return
    section.querySelector('summary')?.focus({ preventScroll: true })
    section.scrollIntoView({ block: 'start' })
    if (discovery) {
      await discovery
      await tick()
      if (section?.open && section.querySelector('summary') === document.activeElement) {
        section.scrollIntoView({ block: 'start' })
      }
    }
  }

  async function discover() {
    if (loading) return
    message = ''
    loading = true
    try {
      models = await editModels((await ai.ListHarnesses()) ?? [], ai.ListModels)
      modelIndex = 0
    } catch (error) {
      message = errorMessage(error)
    } finally {
      loaded = true
      loading = false
    }
  }
  function choose(id: string, text: string) {
    clear()
    action = id
    prompt = text
    if (id === 'inpaint') useMask = true
    if (id === 'relight' || id === 'style_transfer') context = true
    if (id === 'decompose') mode = 'cutouts'
    else if (mode === 'cutouts') mode = 'new_layer'
    if (id === 'extract_layer') mode = 'new_layer'
    if (id === 'upscale') size = '4K'
  }
  function clear() {
    if (action !== 'decompose' && mode === 'cutouts') mode = 'new_layer'
    results = []
    notes = ''
    selected = 0
    message = ''
  }
  async function generate() {
    if (!model || !prompt.trim() || disabled || active || invalidPlanes) return
    const controller = new AbortController()
    active = controller
    clear()
    try {
      if (!(await d.flush()) || controller.signal.aborted || disabled) return
      version = d.version
      const request = GenerateDesignImages(d.id, layer.id, version, {
        harness: model.harness,
        model: model.model,
        prompt,
        planes: splitting ? planeNames : undefined,
        includeArtboardContext: context,
        useMask: hasMask && useMask,
        imageOptions: {
          aspectRatio: ratio,
          imageSize: size,
          editMode: action === 'variations' ? 'edit' : action,
          count: action === 'variations' && model.native ? count : 1,
          background: ['remove_bg', 'extract_layer'].includes(action) ? 'transparent' : undefined,
        },
      })
      controller.signal.addEventListener('abort', () => void request.cancel(), { once: true })
      const preview = await request
      if (controller.signal.aborted) return
      if (!preview.images?.length) throw new Error('The model returned no images.')
      results = preview.images
      names = preview.planes ?? results.map((_, i) => 'Cutout ' + (i + 1))
      keepBackground = action === 'decompose'
      notes = preview.text ?? ''
      if (splitting) void tick().then(() => previewStrip?.scrollIntoView({ block: 'start' }))
    } catch (error) {
      if (!controller.signal.aborted) message = errorMessage(error)
    } finally {
      active = undefined
    }
  }
  async function apply(output = mode) {
    if (disabled || !results[selected] || stale) return
    applying = true
    try {
      await d.applyImage(
        version,
        layer.id,
        output === 'cutouts'
          ? { mode: output, images: results, names, groupName, hideSource, keepBackground }
          : { mode: output, images: [results[selected]] },
      )
      clear()
    } catch (error) {
      message = errorMessage(error)
    } finally {
      applying = false
    }
  }
</script>

{#snippet setup()}
  <p role="status">
    {splitting
      ? 'Splitting into layers requires Google: Nano Banana 3 via OpenRouter.'
      : 'Set up an image editing model in Plugins → OpenRouter → Settings.'}
  </p>
  <div class="row">
    <Button onclick={() => plugins.openPluginSettings('openrouter', 'openrouter-settings')}>
      Set up OpenRouter
    </Button>
    <Button variant="ghost" onclick={discover}>Refresh</Button>
  </div>
{/snippet}

<details
  bind:this={section}
  ontoggle={(e) => {
    if (e.currentTarget.open && !loaded) void discover()
  }}
>
  <summary>
    AI Edit<small>{active ? 'Generating…' : results.length ? 'Preview' : splitting ? 'OpenRouter' : 'Image layer'}</small>
  </summary>
  {#if loading}
    <p role="status">Finding image models…</p>
  {:else if !models.length}
    {@render setup()}
  {:else}
    <fieldset disabled={disabled || !!active}>
      {#if splitting}
        {#if model}
          <label>
            Model<Select class="locked-model" disabled title={model.label}>
              <option value={model.model}>Google: Nano Banana 3</option>
            </Select>
          </label>
        {/if}
      {:else}
        <label>
          Model<Select bind:value={modelIndex} title={model?.label}>
            {#each models as item, i}
              <option value={i}>{isSplitModel(item) ? 'OpenRouter · Nano Banana 3' : item.label}</option>
            {/each}
          </Select>
        </label>
      {/if}
      <div class="actions">
        {#each actions as [id, name, text]}
          <Button
            variant="ghost"
            aria-pressed={action === id}
            disabled={id === 'inpaint' && !hasMask}
            title={id === 'inpaint' && !hasMask ? 'Add a raster mask first' : text || name}
            onclick={() => choose(id, text)}
          >
            {name}
          </Button>
        {/each}
      </div>
    </fieldset>
    {#if splitting && !model}
      {@render setup()}
    {:else}
      <fieldset class="options" disabled={disabled || !!active}>
        {#if splitting}
          <label>
            Layers, back to front<Textarea
              rows={2}
              dir="auto"
              aria-invalid={invalidPlanes}
              bind:value={planes}
            ></Textarea>
          </label>
          {#if invalidPlanes}
            <p role="alert">Enter 2–4 layer names, one per line.</p>
          {:else}
            <small>Enter 2–4 names, one per line. Start with the clean background. One request per layer.</small>
          {/if}
        {/if}
        <label>
          Prompt<Textarea rows={splitting ? 2 : 3} dir="auto" bind:value={prompt} placeholder="Describe the change to this layer"
          ></Textarea>
        </label>
        <div class="row">
          <label>
            Aspect ratio<Select bind:value={aspect}>
              <option value="layer">Match Layer</option><option value="artboard">Match Artboard</option>
              {#each ratios as value}<option>{value}</option>{/each}
            </Select>
          </label>
          <label>
            Resolution<Select bind:value={size}><option>1K</option><option>2K</option><option>4K</option>
              {#if supports8K}<option>8K</option>{/if}
            </Select>
          </label>
        </div>
        {#if action === 'variations'}
          {#if model?.native}
            <label>
              Variants<Select bind:value={count}><option value={2}>2</option><option value={4}>4</option></Select>
            </label>
            <small>May use one model request per variant.</small>
          {:else}<small>This provider returns one variation per request.</small>{/if}
        {/if}
        <label class="toggle"><Checkbox bind:checked={context} />Include artboard context</label>
        <label class="toggle">
          <Checkbox disabled={!hasMask || action === 'inpaint'} bind:checked={useMask} />Use layer mask
        </label>
        {#if !splitting}<label>
          Output<Select bind:value={mode}>
            {#if results.length > 1}<option value="cutouts">
                Add All as Cutout Layers
              </option>{/if}
            <option value="new_layer">New Layer Above</option>
            <option value="replace">Replace Layer</option>
          </Select>
        </label>{/if}
      </fieldset>
      {#if active}
        <div class="row progress">
          <span role="status">{splitting ? 'Splitting into layers…' : 'Generating…'}</span>
          <Button onclick={() => active?.abort()}>Cancel generation</Button>
        </div>
      {:else}
        <Button
          class="generate"
          variant={results.length ? 'secondary' : 'primary'}
          disabled={disabled || !prompt.trim() || !model || invalidPlanes || (action === 'inpaint' && !hasMask)}
          onclick={generate}
        >
          {results.length ? 'Generate again' : 'Generate preview'}
        </Button>
      {/if}
      {#if results.length}
        <div class="strip" bind:this={previewStrip}>
          {#each results as image, index}
            <Button
              aria-label={splitting ? 'Preview ' + names[index] : 'Variant ' + (index + 1)}
              aria-pressed={selected === index}
              onclick={() => (selected = index)}
            >
              <img src={'data:' + image.mime + ';base64,' + image.data} alt="" />
            </Button>
          {/each}
        </div>
        {#if notes}<p dir="auto">{notes}</p>{/if}
        {#if stale}<p role="alert">Design changed. Generate a new preview.</p>{/if}
        {#if results.length > 1 && mode === 'cutouts'}
          <fieldset disabled={disabled || stale}>
            <label>Group name<Input dir="auto" bind:value={groupName} /></label>
            {#each names as _, i}
              <label>Layer {i + 1}<Input dir="auto" bind:value={names[i]} /></label>
            {/each}
            <label class="toggle">
              <Checkbox bind:checked={keepBackground} />Keep first as background
            </label>
            <label class="toggle"><Checkbox bind:checked={hideSource} />Hide original layer</label>
            <Button variant="primary" onclick={() => apply('cutouts')}>Apply as Cutout Layers</Button>
          </fieldset>
        {/if}
        <div class="row">
          {#if mode !== 'cutouts'}<Button disabled={disabled || stale} onclick={() => apply()}>
              {mode === 'replace' ? 'Replace Layer' : 'Add Layer'}
            </Button>{/if}
          <Button variant="ghost" disabled={applying} onclick={clear}>Discard</Button>
        </div>
      {/if}
    {/if}
  {/if}
  {#if message}<p role="alert" dir="auto">{message}</p>{/if}
</details>

<style>
  fieldset,
  label {
    display: flex;
    flex-direction: column;
    gap: 9px;
    min-inline-size: 0;
    padding: 0;
    margin: 0;
    border: 0;
  }
  label,
  p {
    font-size: var(--fs-12);
    gap: 4px;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  details :global(select),
  details :global(textarea),
  details :global(input:not([type='checkbox'])) {
    width: 100%;
    min-width: 0;
    padding: 6px;
    font-size: var(--fs-13);
    box-sizing: border-box;
  }
  details :global(textarea) {
    resize: vertical;
    min-height: 58px;
  }
  details :global(select) {
    text-overflow: ellipsis;
  }
  details :global(.locked-model) {
    appearance: none;
    opacity: 1;
    color: var(--ink);
    background: var(--pill);
    -webkit-text-fill-color: currentColor;
  }
  .toggle,
  .row,
  .strip {
    display: flex;
    flex-direction: row;
    align-items: center;
    gap: 7px;
  }
  .row > label {
    flex: 1;
  }
  .row > label:first-child {
    flex: 1.45;
  }
  details :global(button) {
    font-size: var(--fs-12);
    white-space: normal;
    min-width: 0;
  }
  .actions {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 4px;
  }
  .actions :global(button) {
    background: var(--pill);
    font-size: var(--fs-11-5);
    line-height: 1.25;
    padding: 3px 5px;
  }
  details :global(button[aria-pressed='true']),
  .actions :global(button:hover) {
    background: var(--selection);
    color: var(--accent);
  }
  .options,
  .progress {
    margin-top: 9px;
  }
  .progress {
    justify-content: space-between;
    font-size: var(--fs-12);
  }
  p[role='alert'] {
    color: var(--danger);
    margin-block: 6px;
  }
  details :global(.primary),
  details :global(.generate) {
    width: 100%;
    margin-top: 10px;
  }
  .strip {
    margin-block: 10px;
    scroll-margin-block-start: 12px;
  }
  .strip img {
    background: repeating-conic-gradient(var(--field-line) 0% 25%, var(--surface) 0% 50%) 0 / 14px 14px;
    border-radius: var(--r-paper);
  }
  .strip :global(button) {
    flex: 1;
    padding: 3px;
    display: block;
  }
  .strip :global(button[aria-pressed='true']) {
    border-color: var(--accent);
  }
  img {
    width: 100%;
    display: block;
    block-size: 112px;
    object-fit: contain;
  }
  .strip :global(button:only-child img) {
    block-size: 160px;
  }
</style>
