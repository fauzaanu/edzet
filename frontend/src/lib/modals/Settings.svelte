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
  <label>ސިފަ
    <select bind:value={theme}>
      <option value="system">ސިސްޓަމް</option>
      <option value="light">އަލި</option>
      <option value="dark">އަނދިރި</option>
    </select>
  </label>
  <button class="primary" disabled={settings.saving}>ރައްކާކުރޭ</button>
  {#if settings.error}<p role="alert" class="error">{settings.error}</p>{/if}
</form>
