<script lang="ts">
  import { dhivehiFeature } from '../dhivehi/feature.svelte'
  import { IconButton, Input, SegmentedControl, Select, Slider } from '../ui'
  import { Minus, Monitor, Moon, PanelLeft, PanelRight, Plus, RotateCcw, Sun } from '@lucide/svelte'
  import { appearance, ICON_VARIANTS, type IconVariant } from '../appearance/index.svelte'
  import { semanticTokens } from '../appearance/tokens'
  import { layout } from '../stores/layout.svelte'
  import { settings } from '../stores/settings.svelte'
  import { t } from '../i18n.svelte'
  import AccentPicker from './AccentPicker.svelte'
  import FontPicker from './FontPicker.svelte'

  let {
    writing = false, iconOnly = false, target = '',
    onSliderInput = (id, value) => appearance.set(id, value, { deferSave: true }),
    onSliderCommit = appearance.set,
  }: {
    writing?: boolean
    iconOnly?: boolean
    target?: string
    onSliderInput?: (id: string, value: number) => void
    onSliderCommit?: (id: string, value: number) => void
  } = $props()
  const sizes = ['ui-icon-size', 'ui-font-size'].map(id => semanticTokens.find(token => token.id === id)!)
  const prefix = $props.id()
  const busy = $derived(settings.saving)
  const themeIcons = { light: Sun, dark: Moon, system: Monitor }
  const themes = ['light', 'dark', 'system'] as const
  const projectColors = [
    ['activeProjectColor', 'Active project card'],
    ['inactiveProjectColor', 'Inactive project cards'],
  ] as const
  const sides = [
    { id: 'left', label: 'Left', icon: PanelLeft },
    { id: 'right', label: 'Right', icon: PanelRight },
  ] as const

  function placeFiles(side: 'left' | 'right') {
    if (layout.isRight('files') === (side === 'right')) return
    layout.dock('files', side)
    layout.open('files')
  }

  const metrics = [
    { key: 'fontSize', min: 12, max: 48, step: 1 },
    { key: 'lineHeight', min: 1, max: 3, step: 0.05 },
  ] as const
  type Metric = (typeof metrics)[number]['key']

  function nudge(key: Metric, min: number, max: number, amount: number) {
    if (busy) return
    const value = Math.round((settings.appearance[key] + amount) * 100) / 100
    const next = Math.max(min, Math.min(value, max))
    if (next !== settings.appearance[key]) void settings.save({ [key]: next })
  }

  function changeMetric(input: HTMLInputElement, key: Metric) {
    if (!input.value || !input.validity.valid || settings.saving) {
      input.value = String(settings.appearance[key])
      return
    }
    if (input.valueAsNumber !== settings.appearance[key]) void settings.save({ [key]: input.valueAsNumber })
  }
</script>

{#snippet stepperRow(key: Metric, min: number, max: number, step: number)}
  <div class="setting-row" data-preference={key} class:focused={target === key}>
    <label class="setting-label" for={prefix + key}>{t(key)}</label>
    <div class="stepper">
      <IconButton title={t('decrease') + ' · ' + t(key)}
        label={t('decrease') + ' · ' + t(key)} aria-disabled={busy || settings.appearance[key] <= min}
        onclick={() => nudge(key, min, max, -step)}><Minus size={14} /></IconButton>
      <Input id={prefix + key} type="number" {min} {max} {step} value={settings.appearance[key]}
        readonly={busy} onchange={event => changeMetric(event.currentTarget, key)} />
      <IconButton title={t('increase') + ' · ' + t(key)}
        label={t('increase') + ' · ' + t(key)} aria-disabled={busy || settings.appearance[key] >= max}
        onclick={() => nudge(key, min, max, step)}><Plus size={14} /></IconButton>
    </div>
  </div>
{/snippet}

{#snippet iconStyle()}
  <div class="setting-row" data-preference="iconVariant" class:focused={target === 'iconVariant'}>
    <span class="setting-label">Icon style</span>
    <Select label="Icon style" value={appearance.iconVariant} options={ICON_VARIANTS}
      onchange={event => appearance.setIconVariant(event.currentTarget.value as IconVariant)} />
  </div>
{/snippet}

{#if iconOnly}
  <div class="rows">{@render iconStyle()}</div>
{:else if writing}
  <div class="rows">
    <div class="setting-row" data-preference="englishFontFamily" class:focused={target === 'englishFontFamily'}>
      <span class="setting-label">{t('englishFont')}</span>
      <FontPicker label={t('englishFont')} value={settings.appearance.englishFontFamily}
        fonts={settings.systemFonts} filter="latin" automaticLabel={t('automatic')} loading={settings.fontsLoading}
        disabled={busy} onopen={() => void settings.loadSystemFonts()} onchange={font => void settings.save({ englishFontFamily: font })} />
    </div>
    {#if dhivehiFeature.enabled}
      <div class="setting-row" data-preference="dhivehiFontFamily" class:focused={target === 'dhivehiFontFamily'}>
        <span class="setting-label">{t('dhivehiFont')}</span>
        <FontPicker label={t('dhivehiFont')} value={settings.appearance.dhivehiFontFamily}
          fonts={settings.systemFonts} filter="thaana" automaticLabel={t('automatic')} loading={settings.fontsLoading}
          disabled={busy} onopen={() => void settings.loadSystemFonts()} onchange={font => void settings.save({ dhivehiFontFamily: font })} />
      </div>
    {/if}
    {#each metrics as { key, min, max, step } (key)}
      {@render stepperRow(key, min, max, step)}
    {/each}
  </div>
{:else}
  <div class="rows">
    <div class="setting-row" data-preference="theme" class:focused={target === 'theme'}>
      <span class="setting-label">{t('theme')}</span>
      <SegmentedControl label={t('theme')} value={settings.appearance.theme} disabled={busy}
        options={themes.map(id => ({ id, label: t(id), icon: themeIcons[id] }))}
        onchange={theme => { if (!busy && settings.appearance.theme !== theme) void settings.save({ theme }) }} />
    </div>
    {@render iconStyle()}
    {#each sizes as { id, label, min, max, step, defaultValue, unit } (id)}
      {@const value = appearance.value(id)}
      {@const title = id === 'ui-font-size' ? 'Text size' : label}
      <div class="setting-row" data-preference={id} class:focused={target === id}>
        <label class="setting-label" for={prefix + id}>{title}</label>
        <div class="size-control">
          <Slider id={prefix + id} {min} {max} {step} {value} aria-valuetext={value + unit}
            oninput={event => onSliderInput(id, event.currentTarget.valueAsNumber)}
            onchange={event => onSliderCommit(id, event.currentTarget.valueAsNumber)} />
          <output for={prefix + id} dir="ltr">{value}{unit}</output>
          <IconButton size="sm" label={'Reset ' + title} title={'Reset to ' + defaultValue + unit}
            disabled={!appearance.modified(id)} onclick={() => appearance.reset(id)}><RotateCcw size={14} /></IconButton>
        </div>
      </div>
    {/each}
    <div class="setting-row">
      <span class="setting-label">File browser position</span>
      <SegmentedControl label="File browser position" value={layout.isRight('files') ? 'right' : 'left'}
        options={sides} onchange={placeFiles} />
    </div>
    <div class="setting-row" data-preference="comfortableWidth" class:focused={target === 'comfortableWidth'}>
      <span class="setting-label">Content width</span>
      <SegmentedControl label="Content width" value={layout.comfortable ? 'comfortable' : 'full'}
        options={[{ id: 'full', label: 'Full' }, { id: 'comfortable', label: 'Comfortable', title: t('comfortableWidthTitle') }]}
        onchange={width => layout.setComfortable(width === 'comfortable')} />
    </div>
    <div class="setting-row" data-preference="accentColor" class:focused={target === 'accentColor'}>
      <span class="setting-label">Accent color</span>
      <AccentPicker />
    </div>
    {#each projectColors as [key, label]}
      <div class="setting-row" data-preference={key} class:focused={target === key}>
        <span class="setting-label">{label}</span>
        <AccentPicker preference={key} {label} />
      </div>
    {/each}
    <div class="setting-row" data-preference="uiFontFamily" class:focused={target === 'uiFontFamily'}>
      <span class="setting-label">{t('interfaceFont')}</span>
      <FontPicker label={t('interfaceFont')} value={settings.uiFont === 'system-ui' ? '' : settings.uiFont}
        fonts={settings.systemFonts} filter="all" automaticLabel={t('system')} loading={settings.fontsLoading}
        disabled={busy} onopen={() => void settings.loadSystemFonts()} onchange={font => void settings.setUIFont(font || 'system-ui')} />
    </div>
  </div>
{/if}

<style>
  .rows {
    gap: var(--ui-row-gap);
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    padding-inline: 14px;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
  }
  .setting-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 228px);
    align-items: center;
    gap: 16px;
    min-block-size: 48px;
    padding-block: 10px;
    color: var(--ink);
    font-size: var(--fs-control);
    font-weight: 400;
  }
  .setting-row.focused { background: var(--selection); }
  .setting-row + .setting-row { border-block-start: 1px solid var(--line); }
  .setting-row > :global(.font-picker), .setting-row > :global(.ui-select) { inline-size: 100%; }
  .setting-label { color: var(--ink); font-size: var(--fs-13); font-weight: 500; }
  .setting-row :global(.ui-choices) {
    display: grid;
    grid-auto-flow: column;
    grid-auto-columns: minmax(min-content, 1fr);
    inline-size: 100%;
    gap: 2px;
    box-shadow: var(--ui-switch-shadow);
  }
  .setting-row :global(.ui-choices > button) {
    min-block-size: var(--h-compact);
    gap: 3px;
    padding-inline: 2px;
    overflow-wrap: normal;
  }
  .setting-row[data-preference="theme"] :global(.ui-choices > button) { font-size: var(--fs-12); }
  .size-control {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 5.5ch var(--h-compact);
    align-items: center;
    gap: var(--ui-spacing);
    font-size: var(--fs-13);
    font-variant-numeric: tabular-nums;
  }
  .size-control :global(.ui-slider) { inline-size: 100%; min-inline-size: 0; }
  .size-control output { text-align: end; font-weight: 500; }
  .stepper {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) 32px;
    align-items: center;
    border-radius: var(--r-control);
    background: var(--surface);
    box-shadow: var(--ui-switch-shadow);
  }
  .stepper:focus-within { background: var(--accent-tint); }
  .stepper :global(input[type="number"]) {
    inline-size: 100%;
    border: 0;
    border-inline: 1px solid var(--line);
    border-radius: 0;
    background: transparent;
    text-align: center;
    font-variant-numeric: tabular-nums;
    appearance: textfield;
  }
  .stepper :global(input::-webkit-inner-spin-button) { appearance: none; }
  .stepper :global(button) { inline-size: 32px; min-block-size: 32px; border-radius: var(--r-control); color: var(--muted); }
  .stepper :global(button[aria-disabled="true"]) { color: var(--quiet); }
  @container preferences (max-width: 395px) {
    .setting-row { grid-template-columns: minmax(0, 1fr); gap: 6px; }
    .setting-row :global(.ui-choices > button) { font-size: var(--fs-12); }
  }
  @container preferences (max-width: 270px) {
    .setting-row :global(.ui-choices > button::before) { display: none; }
  }
</style>
