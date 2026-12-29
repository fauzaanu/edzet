<script lang="ts">
  import { Minus, Monitor, Moon, PanelLeft, PanelRight, Plus, Sun } from '@lucide/svelte'
  import { layout } from '../stores/layout.svelte'
  import { settings } from '../stores/settings.svelte'
  import { t } from '../i18n.svelte'
  import AccentPicker from './AccentPicker.svelte'
  import FontPicker from './FontPicker.svelte'

  let { writing = false, target = '' }: { writing?: boolean; target?: string } = $props()
  const prefix = $props.id()
  const busy = $derived(settings.saving)
  const themes = [
    { id: 'light', icon: Sun },
    { id: 'dark', icon: Moon },
    { id: 'system', icon: Monitor },
  ] as const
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
      <button class="ghost icon" type="button" title={t('decrease') + ' · ' + t(key)}
        aria-label={t('decrease') + ' · ' + t(key)} aria-disabled={busy || settings.appearance[key] <= min}
        onclick={() => nudge(key, min, max, -step)}><Minus size={14} /></button>
      <input id={prefix + key} type="number" {min} {max} {step} value={settings.appearance[key]}
        readonly={busy} onchange={event => changeMetric(event.currentTarget, key)} />
      <button class="ghost icon" type="button" title={t('increase') + ' · ' + t(key)}
        aria-label={t('increase') + ' · ' + t(key)} aria-disabled={busy || settings.appearance[key] >= max}
        onclick={() => nudge(key, min, max, step)}><Plus size={14} /></button>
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
      <span class="setting-label" id={prefix + 'theme'}>{t('theme')}</span>
      <div class="segmented" role="group" aria-labelledby={prefix + 'theme'}>
        {#each themes as theme (theme.id)}
          <button type="button" class="ghost" aria-pressed={settings.appearance.theme === theme.id} aria-disabled={settings.saving}
            onclick={() => { if (!settings.saving && settings.appearance.theme !== theme.id) void settings.save({ theme: theme.id }) }}>
            <theme.icon size={14} strokeWidth={1.75} />{t(theme.id)}
          </button>
        {/each}
      </div>
    </div>
    <div class="setting-row">
      <span class="setting-label" id={prefix + 'filesSide'}>File browser position</span>
      <div class="segmented sides" role="group" aria-labelledby={prefix + 'filesSide'}>
        {#each sides as side (side.id)}
          <button type="button" class="ghost" aria-pressed={layout.isRight('files') === (side.id === 'right')}
            onclick={() => placeFiles(side.id)}>
            <side.icon size={14} strokeWidth={1.75} />{side.label}
          </button>
        {/each}
      </div>
    </div>
    <div class="setting-row" data-preference="comfortableWidth" class:focused={target === 'comfortableWidth'}>
      <span class="setting-label" id={prefix + 'comfortableWidth'}>Content width</span>
      <div class="segmented sides" role="group" aria-labelledby={prefix + 'comfortableWidth'}>
        <button type="button" class="ghost" aria-pressed={!layout.comfortable}
          onclick={() => layout.setComfortable(false)}>
          Full
        </button>
        <button type="button" class="ghost" aria-pressed={layout.comfortable} title={t('comfortableWidthTitle')}
          onclick={() => layout.setComfortable(true)}>
          Comfortable
        </button>
      </div>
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
  .segmented {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 2px;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--surface);
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .sides { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .segmented button { min-block-size: 28px; padding-inline: 6px; gap: 5px; border-radius: 6px; color: var(--muted); font-size: var(--fs-13); }
  .segmented button[aria-pressed="true"] { background: var(--elevated); color: var(--ink); box-shadow: var(--raise-1); }
  .stepper {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) 32px;
    align-items: center;
    border-radius: var(--r-control);
    background: var(--surface);
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .stepper:focus-within { background: var(--accent-tint); }
  .stepper input[type="number"] {
    inline-size: 100%;
    border: 0;
    border-inline: 1px solid var(--line);
    border-radius: 0;
    background: transparent;
    text-align: center;
    font-variant-numeric: tabular-nums;
    appearance: textfield;
  }
  .stepper input::-webkit-inner-spin-button { appearance: none; }
  .stepper button { inline-size: 32px; min-block-size: 32px; border-radius: var(--r-control); color: var(--muted); }
  .stepper button[aria-disabled="true"] { color: var(--quiet); }
  @container preferences (max-width: 395px) {
    .setting-row { grid-template-columns: minmax(0, 1fr); gap: 6px; }
    .segmented button { gap: 3px; padding-inline: 2px; font-size: var(--fs-12); }
  }
  @container preferences (max-width: 270px) {
    .segmented button :global(svg) { display: none; }
  }
</style>
