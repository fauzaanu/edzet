<script lang="ts">
  import { t } from '../i18n.svelte'
  import { untrack } from 'svelte'
  import { settings } from '../stores/settings.svelte'

  let { ondone }: { ondone: () => void } = $props()
  const initial = untrack(() => ({ ...settings.preferences }))
  const versions = untrack(() => settings.versions())
  let theme = $state(initial.theme)
</script>

<form class="form" onsubmit={async event => {
  event.preventDefault()
  if (await settings.save(theme !== initial.theme ? { theme } : {}, versions)) ondone()
}}>
  <label>{t('theme')}
    <select bind:value={theme}>
      <option value="system">{t('system')}</option>
      <option value="light">{t('light')}</option>
      <option value="dark">{t('dark')}</option>
    </select>
  </label>
  <button class="primary" disabled={settings.saving}>{t('save')}</button>
  {#if settings.error}<p role="alert" class="error">{settings.error}</p>{/if}
</form>
