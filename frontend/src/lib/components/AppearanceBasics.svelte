<script lang="ts">
  import { IconButton, Input, SegmentedControl } from '../ui'
  import { Minus, Plus } from '@lucide/svelte'
  import { layout } from '../stores/layout.svelte'
  import { settings } from '../stores/settings.svelte'
  import { t } from '../i18n.svelte'
  import AccentPicker from './AccentPicker.svelte'
  import FontPicker from './FontPicker.svelte'

  let { writing = false, target = '' }: { writing?: boolean; target?: string } = $props()
  const prefix = $props.id()
  const busy = $derived(settings.saving)
  const themes = ['light', 'dark', 'system'] as const
  const projectColors = [
    ['activeProjectColor', 'Active project card'],
    ['inactiveProjectColor', 'Inactive project cards'],
  ] as const
  const sides = [
    { id: 'left', label: 'Left' },
    { id: 'right', label: 'Right' },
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

{#if writing}
  <div class="rows">
    <div class="setting-row" data-preference="dhivehiFontFamily" class:focused={target === 'dhivehiFontFamily'}>
      <span class="setting-label">{t('dhivehiFont')}</span>
      <FontPicker label={t('dhivehiFont')} value={settings.appearance.dhivehiFontFamily}
        fonts={settings.systemFonts} filter="thaana" automaticLabel={t('automatic')} loading={settings.fontsLoading}
        disabled={busy} onopen={() => void settings.loadSystemFonts()} onchange={font => void settings.save({ dhivehiFontFamily: font })} />
    </div>
    <div class="setting-row" data-preference="englishFontFamily" class:focused={target === 'englishFontFamily'}>
      <span class="setting-label">{t('englishFont')}</span>
      <FontPicker label={t('englishFont')} value={settings.appearance.englishFontFamily}
        fonts={settings.systemFonts} filter="latin" automaticLabel={t('automatic')} loading={settings.fontsLoading}
        disabled={busy} onopen={() => void settings.loadSystemFonts()} onchange={font => void settings.save({ englishFontFamily: font })} />
    </div>
    {#each metrics as { key, min, max, step } (key)}
      {@render stepperRow(key, min, max, step)}
    {/each}
  </div>
{:else}
  <div class="rows">
    <div class="setting-row" data-preference="theme" class:focused={target === 'theme'}>
      <span class="setting-label">{t('theme')}</span>
      <SegmentedControl label={t('theme')} value={settings.appearance.theme} disabled={busy}
        options={themes.map(id => ({ id, label: t(id) }))}
        onchange={theme => { if (!busy && settings.appearance.theme !== theme) void settings.save({ theme }) }} />
    </div>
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
  .setting-row > :global(.font-picker) { inline-size: 100%; }
  .setting-label { color: var(--ink); font-size: var(--fs-13); font-weight: 500; }
  .setting-row :global(.ui-choices) {
    display: grid;
    grid-auto-flow: column;
    grid-auto-columns: minmax(0, 1fr);
    inline-size: 100%;
    gap: 2px;
    box-shadow: var(--ui-switch-shadow);
  }
  .setting-row :global(.ui-choices > button) { min-block-size: var(--h-compact); gap: 5px; padding-inline: 2px; }
  /* SegmentedControl renders text labels. Keep the decorative glyphs out of the radio names. */
  .setting-row :global([data-value="light"]) {
    --glyph: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='currentColor' stroke-width='1.75' stroke-linecap='round'%3E%3Ccircle cx='12' cy='12' r='4'/%3E%3Cpath d='M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5'/%3E%3C/svg%3E");
  }
  .setting-row :global([data-value="dark"]) {
    --glyph: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='currentColor' stroke-width='1.75' stroke-linejoin='round'%3E%3Cpath d='M21 13A9 9 0 1 1 11 3a7 7 0 0 0 10 10Z'/%3E%3C/svg%3E");
  }
  .setting-row :global([data-value="system"]) {
    --glyph: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='currentColor' stroke-width='1.75' stroke-linecap='round'%3E%3Crect x='2' y='3' width='20' height='14' rx='2'/%3E%3Cpath d='M12 17v4m-4 0h8'/%3E%3C/svg%3E");
  }
  .setting-row :global(:is([data-value="left"], [data-value="right"])) {
    --glyph: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='currentColor' stroke-width='1.75'%3E%3Crect x='3' y='3' width='18' height='18' rx='2'/%3E%3Cpath d='M9 3v18'/%3E%3C/svg%3E");
  }
  .setting-row :global(.ui-choices > button:not([data-value="full"], [data-value="comfortable"])::before) {
    content: '';
    flex: none;
    inline-size: 14px;
    block-size: 14px;
    background: currentColor;
    mask: var(--glyph) center / contain no-repeat;
  }
  .setting-row :global([data-value="right"]::before) { transform: scaleX(-1); }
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
    .setting-row :global(.ui-choices > button) { gap: 3px; font-size: var(--fs-12); }
  }
  @container preferences (max-width: 270px) {
    .setting-row :global(.ui-choices) { grid-auto-columns: minmax(min-content, 1fr); }
    .setting-row :global(.ui-choices > button) { overflow-wrap: normal; }
    .setting-row :global(.ui-choices > button::before) { display: none; }
  }
</style>
