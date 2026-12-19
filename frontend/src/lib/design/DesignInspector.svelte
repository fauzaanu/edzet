<script lang="ts">
  import { onMount } from 'svelte'
  import { ScanLine, Plus, X } from '@lucide/svelte'
  import FontPicker from '../components/FontPicker.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { settings } from '../stores/settings.svelte'
  import type { DesignEditor } from './design.svelte'
  import type { Gradient, Layer } from './types'
  import { zones } from './presets'
  import { controls, shadow } from './effects'
  import { directions, shapes } from './masking'
  import icons from './icons'
  let { d }: { d: DesignEditor } = $props()
  const a = $derived(d.scene?.artboard)
  const l = $derived(d.current)
  const ids = $derived(d.scene?.contextDocs ?? [])
  const docs = $derived(studio.documents.filter((v) => v.id !== d.id))
  const box = [
    ['x', 'X'],
    ['y', 'Y'],
    ['width', 'Width'],
    ['height', 'Height'],
    ['rotation', 'Angle'],
    ['opacity', 'Opacity'],
  ] as const
  const type = [
    ['fontSize', 'Size', 48, 1, 8192],
    ['fontWeight', 'Weight', 400, 100, 1000],
    ['lineHeight', 'Line height', 1.25, 0.2, 20],
    ['letterSpacing', 'Tracking', 0, -100, 500],
    ['highlightPadding', 'Padding', 0, 0, 256],
    ['outlineWidth', 'Outline', 0, 0, 256],
  ] as const
  let scrubbing = $state<Record<string, number>>({})
  const crop = [
    ['focalX', 'Focal X', 0.5],
    ['focalY', 'Focal Y', 0.5],
    ['zoom', 'Zoom', 1],
    ['cornerRadius', 'Radius', 0],
    ['cropX', 'Crop X', 0],
    ['cropY', 'Crop Y', 0],
    ['cropW', 'Crop width', 0],
    ['cropH', 'Crop height', 0],
  ] as const
  function patch(key: keyof Layer, value: unknown) {
    void d.patch({ [key]: value })
  }
  function effect(key: string, value: unknown) {
    patch('effects', { ...l?.effects, [key]: value })
  }
  function mask(key: string, value: unknown) {
    patch('mask', { ...l?.mask, [key]: value })
  }
  onMount(() => {
    void settings.loadSystemFonts()
  })
</script>

{#snippet number(
  label: string,
  value: number,
  update: (value: number) => void,
  step = 1,
  min = -100000,
  max = 100000,
)}
  <label>
    {label}<input
      type="number"
      value={Number(value.toFixed(3))}
      {step}
      {min}
      {max}
      onchange={(e) => {
        const next = e.currentTarget.valueAsNumber
        if (e.currentTarget.value !== '' && Number.isFinite(next)) update(Math.min(max, Math.max(min, next)))
      }}
    />
  </label>
{/snippet}
{#snippet choice(label: string, value: string, values: string[], update: (value: string) => void)}
  <label>
    {label}<select {value} onchange={(e) => update(e.currentTarget.value)}>
      {#each values as v}<option value={v}>{v}</option>{/each}
    </select>
  </label>
{/snippet}
{#snippet optionalColor(
  label: string,
  value: string | undefined,
  fallback: string,
  update: (value: string) => void,
)}
  <div class="swatch opt-swatch">
    <label class="toggle">
      <input
        type="checkbox"
        checked={!!value}
        onchange={(e) => update(e.currentTarget.checked ? fallback : '')}
      />{label}
    </label>
    {#if value}
      <input
        type="color"
        aria-label={label}
        value={value.slice(0, 7)}
        onchange={(e) => update(e.currentTarget.value)}
      />
    {/if}
  </div>
{/snippet}
{#snippet color(label: string, value: string | undefined, update: (value: string) => void)}
  <label class="swatch">
    {label}<input
      type="color"
      value={value?.slice(0, 7) || '#000000'}
      onchange={(e) => update(e.currentTarget.value)}
    />
  </label>
{/snippet}
{#snippet gradient(g: Gradient | undefined, base: string, update: (v: Gradient | null) => void)}
  {@render choice('Gradient', g?.type || 'none', ['none', 'linear', 'radial'], (v) =>
    update(
      v === 'none'
        ? null
        : {
            ...g,
            type: v as Gradient['type'],
            stops: g?.stops ?? [
              { offset: 0, color: base },
              { offset: 1, color: '#83c9b9' },
            ],
          },
    ),
  )}
  {#if g}
    {@render number('Angle', g.angle || 0, (v) => update({ ...g, angle: v }))}
    {#each g.stops as stop, index}{@render color('Stop ' + (index + 1), stop.color, (v) =>
        update({ ...g, stops: g.stops.map((s, i) => (i === index ? { ...s, color: v } : s)) }),
      )}{/each}
  {/if}
{/snippet}
<div class="inspector" dir="ltr">
  {#if a}
    <details open={!l}>
      <summary>Artboard <small>{a.width} × {a.height}</small></summary>
      <fieldset disabled={d.locked}>
        <div class="fields">
          {@render color('Background', a.backgroundColor, (v) => d.art({ backgroundColor: v }))}
          {@render choice('Safe zone', a.safeZonePreset || 'none', Object.keys(zones), (v) => {
            d.safe = v !== 'none'
            void d.art({ safeZonePreset: v })
          })}
          {@render gradient(a.backgroundGradient, a.backgroundColor, (v) => d.art({ backgroundGradient: v }))}
        </div>
        <label>
          Caption<textarea
            rows="2"
            dir="auto"
            value={a.caption || ''}
            onchange={(e) => void d.art({ caption: e.currentTarget.value })}></textarea>
        </label>
        <label>
          Alt text<textarea
            rows="2"
            dir="auto"
            value={a.altText || ''}
            onchange={(e) => void d.art({ altText: e.currentTarget.value })}></textarea>
        </label>
        <label>
          Context documents<select
            aria-label="Add context document"
            onchange={(e) => {
              const id = e.currentTarget.value
              if (id) void d.context([...ids, id])
              e.currentTarget.value = ''
            }}
          >
            <option value="">Choose a document…</option>
            {#each docs.filter((v) => !ids.includes(v.id)) as doc}<option dir="auto" value={doc.id}>
                {doc.title}
              </option>{/each}
          </select>
        </label>
        {#each ids as id}
          <button
            class="chip ghost"
            title="Remove context"
            onclick={() => void d.context(ids.filter((s) => s !== id))}
          >
            <bdi dir="auto">{docs.find((v) => v.id === id)?.title || 'Missing reference'}</bdi><X size={13} />
          </button>
        {/each}
      </fieldset>
      <button class="lint" onclick={() => void d.lint()}><ScanLine size={14} />Check design</button>
      {#if d.findings}{#each d.findings as f}
          <button class="finding ghost" onclick={() => d.focusLayer(f.layerId)}>
            <bdi dir="auto">{d.scene?.layers.find((v) => v.id === f.layerId)?.name || 'Layer'}</bdi>{f.message}
          </button>
        {:else}<p>No issues found.</p>{/each}{/if}
    </details>
    {#if l}
      {#key l.id}
        <details open>
          <summary>Layer <small dir="auto">{l.name || l.kind}</small></summary>
          <fieldset disabled={d.locked || l.locked}>
            <div class="fields">
              {#each box as [key, label]}{@render number(
                  label,
                  l[key] ?? 0,
                  (v) => patch(key, v),
                  key === 'opacity' ? 0.05 : 1,
                  key === 'opacity' ? 0 : ['width', 'height'].includes(key) ? 1 : -100000,
                  key === 'opacity' ? 1 : 100000,
                )}{/each}
              {@render choice(
                'Blend',
                l.blendMode || 'normal',
                ['normal', 'multiply', 'screen', 'overlay', 'soft-light'],
                (v) => patch('blendMode', v),
              )}
              {#if l.kind === 'text' || l.kind === 'icon'}{@render color('Color', l.color, (v) =>
                  patch('color', v),
                )}{/if}
              {#if l.kind === 'icon'}{@render choice(
                  'Icon',
                  l.iconName || l.name || 'sun',
                  Object.keys(icons),
                  (v) => patch('iconName', v),
                )}{/if}
              {#if l.kind === 'rect' || l.kind === 'ellipse'}
                {@render optionalColor('Fill', l.fill, '#267d70', (v) => patch('fill', v))}
                {@render gradient(l.fillGradient, l.fill || '#000000', (v) => patch('fillGradient', v))}
                {@render number('Radius', l.cornerRadius || 0, (v) => patch('cornerRadius', v), 1, 0, 8192)}
              {/if}
              {#if ['rect', 'ellipse', 'line', 'icon'].includes(l.kind)}
                {#if l.kind === 'line'}
                  {@render color('Stroke', l.stroke, (v) => patch('stroke', v))}
                {:else if l.kind !== 'icon'}
                  {@render optionalColor('Stroke', l.stroke, '#173433', (v) => patch('stroke', v))}
                {/if}
                {@render number(
                  'Stroke width',
                  l.strokeWidth ?? (l.kind === 'icon' ? 2 : 0),
                  (v) => patch('strokeWidth', v),
                  0.5,
                  0,
                  512,
                )}
              {/if}
              {#if ['rect', 'ellipse', 'line'].includes(l.kind)}
                {@render number('Blur', l.blur || 0, (v) => patch('blur', v), 1, 0, 256)}
                {@render number('Backdrop blur', l.backdropBlur || 0, (v) => patch('backdropBlur', v), 1, 0, 256)}
              {/if}
            </div>
            {#if l.kind === 'text'}
              <h4>Typography</h4>
              <textarea
                aria-label="Text content"
                dir="auto"
                rows="3"
                value={l.content || ''}
                onchange={(e) => patch('content', e.currentTarget.value)}></textarea>
              <FontPicker
                label="Font"
                value={l.fontFamily || ''}
                fonts={settings.systemFonts}
                loading={settings.fontsLoading}
                automaticLabel="Automatic"
                filter="all"
                onchange={(v) => patch('fontFamily', v)}
              />
              <div class="fields">
                {#each type as [key, label, initial, lo, hi]}{@render number(
                    label,
                    l[key] ?? initial,
                    (v) => patch(key, v),
                    key === 'lineHeight' ? 0.05 : key === 'fontWeight' ? 100 : 1,
                    lo,
                    hi,
                  )}{/each}
                {@render choice('Align', l.align || 'start', ['left', 'center', 'right', 'start', 'end'], (v) =>
                  patch('align', v),
                )}
                {@render choice('Direction', l.direction || 'auto', ['auto', 'ltr', 'rtl'], (v) =>
                  patch('direction', v),
                )}
                {@render optionalColor('Highlight', l.highlightBg, '#f7e49e', (v) => patch('highlightBg', v))}
                {@render optionalColor('Outline color', l.outlineColor, '#ffffff', (v) => patch('outlineColor', v))}
              </div>
              <label class="toggle">
                <input
                  type="checkbox"
                  checked={l.autoFit}
                  onchange={(e) => patch('autoFit', e.currentTarget.checked)}
                />Auto fit
              </label>
              <button onclick={() => void d.run([{ op: 'apply_smart_scrim', id: l.id }])}>
                <Plus size={14} />Contrast scrim
              </button>
            {/if}
          </fieldset>
        </details>
        {#if ['rect', 'ellipse', 'line', 'image'].includes(l.kind)}
          {@const sh = l.kind === 'image' ? l.effects?.shadow : l.shadow}
          {@const setShadow = (value: unknown) =>
            l?.kind === 'image' ? effect('shadow', value) : patch('shadow', value)}
          <details open>
            <summary>{l.kind === 'image' ? 'Image & effects' : 'Effects'}</summary>
            <fieldset disabled={d.locked || l.locked}>
              {#if l.kind === 'image'}
                <div class="fields">
                  {@render choice('Fit', l.fit || 'cover', ['cover', 'contain', 'fill'], (v) => patch('fit', v))}
                  {@render choice('Mask', l.mask?.kind || 'none', ['none', 'clip-shape', 'gradient'], (v) =>
                    patch(
                      'mask',
                      v === 'none'
                        ? null
                        : { kind: v, shape: v === 'clip-shape' ? 'rounded' : undefined, direction: 'down' },
                    ),
                  )}
                  {#if l.mask?.kind === 'clip-shape'}{@render choice(
                      'Shape',
                      l.mask.shape || 'rounded',
                      shapes,
                      (v) => mask('shape', v),
                    )}{/if}
                  {#if l.mask?.kind === 'gradient'}{@render choice(
                      'Fade',
                      l.mask.direction || 'down',
                      directions,
                      (v) => mask('direction', v),
                    )}{/if}
                  {#if l.mask && l.mask.kind !== 'none'}
                    {@render number('Feather', l.mask.feather || 0, (v) => mask('feather', v), 1, 0)}
                    <label class="toggle">
                      <input
                        type="checkbox"
                        checked={l.mask.invert}
                        onchange={(e) => mask('invert', e.currentTarget.checked)}
                      />Invert
                    </label>
                  {/if}
                  {#each crop as [key, label, initial]}
                    {@const hi =
                      key === 'zoom'
                        ? 10
                        : key === 'cornerRadius'
                          ? 8192
                          : key === 'cropX'
                            ? Math.min(0.99, l.cropW ? Math.max(0, 1 - l.cropW) : 0.99)
                            : key === 'cropY'
                              ? Math.min(0.99, l.cropH ? Math.max(0, 1 - l.cropH) : 0.99)
                              : key === 'cropW'
                                ? Math.max(0, 1 - (l.cropX || 0))
                                : key === 'cropH'
                                  ? Math.max(0, 1 - (l.cropY || 0))
                                  : 1}
                    {@render number(
                      label,
                      l[key] ?? initial,
                      (v) => patch(key, v),
                      key === 'cornerRadius' ? 1 : 0.05,
                      key === 'zoom' ? 0.05 : 0,
                      hi,
                    )}
                  {/each}
                </div>
                {#each controls as [key, label, min, max, step, initial]}
                  {@const current = scrubbing[key] ?? l.effects?.[key] ?? initial}
                  <label class="slider">
                    {label}<input
                      type="range"
                      {min}
                      {max}
                      {step}
                      value={current}
                      oninput={(e) => {
                        const v = e.currentTarget.valueAsNumber
                        if (Number.isFinite(v)) scrubbing = { ...scrubbing, [key]: v }
                      }}
                      onchange={(e) => {
                        const v = e.currentTarget.valueAsNumber
                        const { [key]: _drop, ...rest } = scrubbing
                        scrubbing = rest
                        if (Number.isFinite(v)) effect(key, v)
                      }}
                    /><span>{Number(current.toFixed(2))}</span>
                  </label>
                {/each}
                <label class="toggle">
                  <input
                    type="checkbox"
                    checked={!!l.effects?.duotone}
                    onchange={(e) =>
                      effect('duotone', e.currentTarget.checked ? { dark: '#113344', light: '#f8e7bc' } : null)}
                  />Duotone
                </label>
                {#if l.effects?.duotone}<div class="fields">
                    {#each ['dark', 'light'] as key}{@render color(
                        key,
                        key === 'dark' ? l.effects.duotone.dark : l.effects.duotone.light,
                        (v) => effect('duotone', { ...l?.effects?.duotone, [key]: v }),
                      )}{/each}
                  </div>{/if}
              {/if}

              <label class="toggle">
                <input
                  type="checkbox"
                  checked={!!sh}
                  onchange={(e) => setShadow(e.currentTarget.checked ? { ...shadow } : null)}
                />Drop shadow
              </label>
              {#if sh}<div class="fields">
                  {@render color('Shadow', sh.color, (v) => setShadow({ ...sh, color: v }))}
                  {@render number('Blur', sh.blur || 0, (v) => setShadow({ ...sh, blur: v }), 1, 0, 256)}
                  {@render number('Offset X', sh.x || 0, (v) => setShadow({ ...sh, x: v }))}
                  {@render number('Offset Y', sh.y || 0, (v) => setShadow({ ...sh, y: v }))}
                </div>{/if}
            </fieldset>
          </details>
        {/if}
      {/key}
    {:else}<p>Select a layer to edit its style.</p>{/if}
  {/if}
</div>

<style>
  .inspector {
    height: 100%;
    min-height: 0;
    min-width: 0;
    flex: 1;
    overflow: auto;
    padding: 2px 14px 24px;
    font-size: 13px;
  }
  summary,
  h4 {
    font-size: 13px;
    font-weight: 600;
    cursor: pointer;
    margin: 0;
    padding: 13px 0;
  }
  summary {
    list-style: none;
    display: flex;
    gap: 8px;
    align-items: center;
    justify-content: space-between;
  }
  summary::-webkit-details-marker {
    display: none;
  }
  small,
  bdi {
    white-space: nowrap;
    text-overflow: ellipsis;
    overflow: hidden;
  }
  small,
  p {
    font-size: 12px;
    font-weight: 400;
    color: var(--muted);
  }
  details {
    border-bottom: 1px solid var(--line);
  }
  details[open] {
    padding-bottom: 14px;
  }
  fieldset {
    display: flex;
    flex-direction: column;
    gap: 10px;
    border: 0;
    padding: 0;
    margin: 0;
    min-inline-size: 0;
  }
  .fields {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    color: var(--muted);
    font-size: 12px;
    min-width: 0;
  }
  input:not([type='checkbox']),
  select,
  textarea {
    min-inline-size: 0;
    width: 100%;
    box-sizing: border-box;
    font-size: 13px;
    padding: 5px 8px;
  }
  input[type='color'] {
    height: 30px;
    padding: 2px 4px;
  }
  textarea {
    resize: vertical;
    min-height: 52px;
  }
  h4 {
    border-top: 1px solid var(--line);
    padding-bottom: 0;
  }
  .toggle,
  .slider,
  .chip {
    display: flex;
    flex-direction: row;
    align-items: center;
    gap: 7px;
  }
  .chip {
    align-self: flex-start;
    justify-content: flex-start;
    max-width: 100%;
  }
  .opt-swatch {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }
  .slider span {
    min-width: 28px;
    text-align: end;
  }
  .slider input {
    flex: 1;
  }
  .lint {
    margin-top: 14px;
  }
  button {
    gap: 6px;
    font-size: 12px;
  }
  .finding {
    display: flex;
    align-items: flex-start;
    flex-direction: column;
    text-align: start;
    white-space: normal;
    width: 100%;
    margin-top: 6px;
  }
  .finding bdi {
    font-weight: 600;
    max-width: 100%;
  }
</style>
