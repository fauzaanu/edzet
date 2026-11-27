<script lang="ts">
  import { BookOpen, LayoutGrid, LibraryBig, SlidersHorizontal, Terminal } from '@lucide/svelte'
  import { i18n, languages, t, type Language } from '../i18n.svelte'
  import { settings } from '../stores/settings.svelte'

  export type ToolPanel = 'style' | 'templates' | 'glossary' | 'references' | 'setup'
  let { onselect }: { onselect: (panel: ToolPanel) => void } = $props()
  const tools = [
    { id: 'style', label: 'stylesAndRegisters', icon: SlidersHorizontal },
    { id: 'templates', label: 'templates', icon: LayoutGrid },
    { id: 'glossary', label: 'glossary', icon: BookOpen },
    { id: 'references', label: 'references', icon: LibraryBig },
    { id: 'setup', label: 'aiSetup', icon: Terminal },
  ] as const
  const themes = ['light', 'dark', 'system'] as const
</script>

<div class="theme-setting" role="group" aria-label={t('theme')}>
  <span>{t('theme')}</span>
  <div class="theme-options">
    {#each themes as theme (theme)}
      <button type="button" class="ghost" aria-pressed={settings.appearance.theme === theme} aria-disabled={settings.saving}
        onclick={() => { if (settings.appearance.theme !== theme) void settings.save({ theme }) }}>{t(theme)}</button>
    {/each}
  </div>
  {#if settings.error}<p class="error" role="alert">{settings.error}</p>{/if}
</div>
<label class="language-setting">
  <span>{t('uiLanguage')}</span>
  <select value={i18n.language} onchange={event => { i18n.language = event.currentTarget.value as Language }}>
    {#each languages as language (language.id)}
      <option value={language.id} lang={language.id} dir={language.dir}>{language.name}</option>
    {/each}
  </select>
</label>
<hr class="popover-divider" />
{#each tools as tool (tool.id)}
  <button class="ghost popover-row" type="button" onclick={() => onselect(tool.id)}>
    <tool.icon size={16} strokeWidth={1.75} />{t(tool.label)}
  </button>
{/each}

<style>
  .theme-setting, .language-setting { display: grid; gap: 5px; padding: 5px 6px; color: var(--muted); font-size: .875rem; }
  .theme-options { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 2px; border-radius: 7px; background: var(--pill); padding: 2px; }
  .theme-options button { padding-inline: 3px; }
  .theme-options button[aria-pressed="true"] { background: var(--paper); box-shadow: 0 1px 2px #0002; }
</style>
