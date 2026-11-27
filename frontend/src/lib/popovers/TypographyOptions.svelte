<script lang="ts">
  import { tick } from 'svelte'
  import { Minus, Plus, Upload } from '@lucide/svelte'
  import { fonts, importedFonts, validFontName } from '../editor/fonts.svelte'
  import { settings } from '../stores/settings.svelte'
  import { t, type Message } from '../i18n.svelte'

  let adding = $state(false)
  let importing = $state(false)
  let customName = $state('')
  let fontError = $state<Message>()
  let nameInput = $state<HTMLInputElement>()
  let picker: HTMLInputElement
  let choices = $derived([...new Set([
    ...fonts, ...settings.appearance.customFonts, ...importedFonts.names, settings.appearance.fontFamily,
  ])])
  const metrics = [
    { key: 'fontSize', min: 12, max: 48, step: 1 },
    { key: 'lineHeight', min: 1, max: 3, step: 0.01 },
  ] as const

  async function showAdd() {
    adding = true
    await tick()
    nameInput?.focus()
  }

  async function addName(event: SubmitEvent) {
    event.preventDefault()
    if (settings.saving || importing) return
    const name = customName.trim()
    if (!validFontName(name)) {
      fontError = 'invalidFontName'
      return
    }
    const existing = choices.find(font => font.toLowerCase() === name.toLowerCase())
    const customFonts = settings.preferences.customFonts
    if (!existing && customFonts.length >= 100) {
      fontError = 'tooManyFonts'
      return
    }
    fontError = undefined
    if (await settings.save(existing ? { fontFamily: existing } : { fontFamily: name, customFonts: [...customFonts, name] })) {
      customName = ''
    }
  }

  async function importFile() {
    const file = picker.files?.[0]
    picker.value = ''
    if (!file || importing) return
    importing = true
    fontError = undefined
    try {
      const fontFamily = await importedFonts.add(file, choices)
      await settings.save({ fontFamily })
    } catch {
      fontError = 'fontImportError'
    } finally {
      importing = false
    }
  }

  type Metric = (typeof metrics)[number]['key']

  function nudge(key: Metric, min: number, max: number, amount: number) {
    if (settings.saving || importing) return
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

<div class="type-settings">
  <label>{t('font')}
    <select value={settings.appearance.fontFamily} dir="auto" aria-disabled={settings.saving || importing}
      onchange={event => {
        const select = event.currentTarget
        if (settings.saving || importing) select.value = settings.appearance.fontFamily
        else void settings.save({ fontFamily: select.value })
      }}>
      {#each choices as font (font)}<option value={font}>{font === 'system-ui' ? t('system') : font}</option>{/each}
    </select>
  </label>
  <div class="font-actions">
    <button type="button" class="ghost" aria-expanded={adding} onclick={() => {
      if (adding) adding = false
      else void showAdd()
    }}><Plus size={14} />{t('addFont')}</button>
    <input type="file" hidden accept=".ttf,.otf,.woff2,.woff" bind:this={picker} onchange={() => void importFile()} />
    <button type="button" class="ghost" aria-disabled={settings.saving || importing}
      onclick={() => { if (!settings.saving && !importing) picker.click() }}><Upload size={14} />{t('importFont')}</button>
  </div>
  {#if adding}
    <form class="add-font" onsubmit={addName}>
      <input bind:this={nameInput} dir="auto" aria-label={t('installedFont')} placeholder={t('installedFont')} bind:value={customName} required />
      <button type="submit" disabled={!customName.trim() || settings.saving || importing}>{t('add')}</button>
    </form>
  {/if}
  {#if fontError}<p class="error" role="alert">{t(fontError)}</p>{/if}
  <div class="two-columns">
    {#each metrics as { key, min, max, step } (key)}
      <div class="metric">
        <label>
          {t(key)}
          <input dir="ltr" type="number" {min} {max} {step} value={settings.appearance[key]}
            readonly={settings.saving || importing} onchange={event => changeMetric(event.currentTarget, key)} />
        </label>
        <div class="metric-buttons">
          <button class="ghost" type="button" title={t('decrease') + ' · ' + t(key)}
            aria-label={t('decrease') + ' · ' + t(key)} aria-disabled={settings.saving || importing || settings.appearance[key] <= min}
            onclick={() => nudge(key, min, max, -step)}><Minus size={14} /></button>
          <button class="ghost" type="button" title={t('increase') + ' · ' + t(key)}
            aria-label={t('increase') + ' · ' + t(key)} aria-disabled={settings.saving || importing || settings.appearance[key] >= max}
            onclick={() => nudge(key, min, max, step)}><Plus size={14} /></button>
        </div>
      </div>
    {/each}
  </div>
  <label class="checkbox">
    <input type="checkbox" checked={settings.appearance.phoneticTyping} aria-disabled={settings.saving || importing}
      onchange={event => {
        const input = event.currentTarget
        if (settings.saving || importing) input.checked = settings.appearance.phoneticTyping
        else void settings.save({ phoneticTyping: input.checked })
      }} />
    {t('phoneticTyping')}
  </label>
  {#if settings.error}<p class="error" role="alert">{settings.error}</p>{/if}
</div>

<style>
  .type-settings { display: grid; gap: 8px; padding: 5px; font-size: .9rem; }
  .type-settings label { gap: 3px; }
  .type-settings :is(select, input:not([type="checkbox"])) { border: 1px solid var(--field-line); background-color: var(--paper); }
  .font-actions, .add-font { display: flex; align-items: center; gap: 4px; }
  .font-actions button { justify-content: start; min-block-size: 26px; padding-inline: 4px; }
  .add-font input { flex: 1; }
  .metric { position: relative; min-inline-size: 0; }
  .metric input { inline-size: 100%; padding-inline-end: 49px; appearance: textfield; }
  .metric input::-webkit-inner-spin-button { appearance: none; }
  .metric input:dir(ltr) { padding-inline: 6px 49px; }
  .metric:dir(rtl) input { padding-inline: 49px 6px; }
  .metric-buttons { display: flex; gap: 1px; position: absolute; inset-inline-end: 3px; inset-block-end: 3px; }
  .metric-buttons button { inline-size: 21px; min-block-size: 24px; padding: 0; }
  .metric-buttons button[aria-disabled="true"] { opacity: .5; }
</style>
