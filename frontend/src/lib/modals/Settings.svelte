<script lang="ts">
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
  <label>Appearance
    <select bind:value={theme}>
      <option value="system">System</option>
      <option value="light">Light</option>
      <option value="dark">Dark</option>
    </select>
  </label>
  <button class="primary" disabled={settings.saving}>Save</button>
  {#if settings.error}<p role="alert" class="error">{settings.error}</p>{/if}
</form>
