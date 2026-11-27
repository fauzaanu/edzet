<script lang="ts">
  import { untrack } from 'svelte'
  import { Upload } from '@lucide/svelte'
  import { fonts, fontStack, importedFonts, validFontName } from '../editor/fonts.svelte'
  import { settings } from '../stores/settings.svelte'
  import { i18n, t, type Message } from '../i18n.svelte'

  let { ondone }: { ondone: () => void } = $props()
  const initial = untrack(() => ({ ...settings.preferences }))
  const versions = untrack(() => settings.versions())
  let fontFamily = $state(initial.fontFamily)
  let fontSize = $state(initial.fontSize)
  let lineHeight = $state(initial.lineHeight)
  let phoneticTyping = $state(initial.phoneticTyping)
  let customFonts = $state([...initial.customFonts])
  let customName = $state('')
  let fontError = $state<Message>()
  let importing = $state(false)
  let picker: HTMLInputElement
  let choices = $derived([...new Set([...fonts, ...customFonts, ...importedFonts.names, fontFamily])])
  let stack = $derived(fontStack(fontFamily))

  function addName() {
    const name = customName.trim()
    if (!validFontName(name)) {
      fontError = 'invalidFontName'
      return
    }
    const existing = choices.find(font => font.toLowerCase() === name.toLowerCase())
    if (!existing) {
      if (customFonts.length >= 100) {
        fontError = 'tooManyFonts'
        return
      }
      customFonts = [...customFonts, name]
    }
    fontFamily = existing ?? name
    customName = ''
    fontError = undefined
  }

  async function importFile() {
    const file = picker.files?.[0]
    picker.value = ''
    if (!file || importing) return
    importing = true
    fontError = undefined
    try {
      fontFamily = await importedFonts.add(file, choices)
    } catch {
      fontError = 'fontImportError'
    } finally {
      importing = false
    }
  }
</script>

<form class="form" onsubmit={async event => {
  event.preventDefault()
  if (importing) return
  const patch = {
    ...(fontFamily !== initial.fontFamily && { fontFamily }),
    ...(customFonts.length !== initial.customFonts.length && { customFonts }),
    ...(fontSize !== initial.fontSize && { fontSize }),
    ...(lineHeight !== initial.lineHeight && { lineHeight }),
    ...(phoneticTyping !== initial.phoneticTyping && { phoneticTyping }),
  }
  if (await settings.save(patch, versions)) ondone()
}}>
  <label>{t('font')}
    <select bind:value={fontFamily}>
      {#each choices as font}<option value={font}>{font === 'system-ui' ? t('system') : font}</option>{/each}
    </select>
  </label>
  <div class="custom-font">
    <label>{t('installedFont')}
      <input dir="auto" bind:value={customName} onkeydown={event => {
        if (event.key === 'Enter' && !event.isComposing) {
          event.preventDefault()
          addName()
        }
      }} />
    </label>
    <button type="button" disabled={!customName.trim() || importing} onclick={addName}>{t('add')}</button>
  </div>
  <div class="toolbar">
    <input type="file" hidden accept=".ttf,.otf,.woff2,.woff" bind:this={picker} onchange={() => void importFile()} />
    <button type="button" class="ghost" disabled={importing} onclick={() => picker.click()}>
      <Upload size={15} />{t('importFont')}
    </button>
  </div>
  {#if fontError}<p role="alert" class="error">{t(fontError)}</p>{/if}
  <div class="two-columns">
    <label>{t('fontSize')} <input type="number" min="12" max="48" step="1" required bind:value={fontSize} /></label>
    <label>{t('lineHeight')} <input type="number" min="1" max="3" step="0.01" required bind:value={lineHeight} /></label>
  </div>
  <div class="type-sample" lang={i18n.language} dir={i18n.direction} style:font-family={stack} style:font-size={fontSize + 'px'} style:line-height={lineHeight}>
    {t('fontSample')}
  </div>
  <label class="checkbox"><input type="checkbox" bind:checked={phoneticTyping} /> {t('phoneticTyping')}</label>
  <button class="primary" disabled={settings.saving || importing}>{t('save')}</button>
  {#if settings.error}<p role="alert" class="error">{settings.error}</p>{/if}
</form>

<style>
  .custom-font { display: flex; align-items: end; gap: 8px; }
  .custom-font label { flex: 1; }
</style>
