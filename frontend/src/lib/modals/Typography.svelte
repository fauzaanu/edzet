<script lang="ts">
  import { untrack } from 'svelte'
  import { fonts, settings } from '../stores/settings.svelte'

  let { ondone }: { ondone: () => void } = $props()
  const initial = untrack(() => ({ ...settings.preferences }))
  const versions = untrack(() => settings.versions())
  let fontFamily = $state(initial.fontFamily)
  let fontSize = $state(initial.fontSize)
  let lineHeight = $state(initial.lineHeight)
  let phoneticTyping = $state(initial.phoneticTyping)
  let stack = $derived([...new Set([fontFamily, ...fonts])].map(font =>
    font === 'system-ui' ? font : '"' + font + '"').join(', ') + ', sans-serif')
</script>

<form class="form" onsubmit={async event => {
  event.preventDefault()
  const patch = {
    ...(fontFamily !== initial.fontFamily && { fontFamily }),
    ...(fontSize !== initial.fontSize && { fontSize }),
    ...(lineHeight !== initial.lineHeight && { lineHeight }),
    ...(phoneticTyping !== initial.phoneticTyping && { phoneticTyping }),
  }
  if (await settings.save(patch, versions)) ondone()
}}>
  <label>Font
    <select bind:value={fontFamily}>
      {#each fonts as font}<option value={font}>{font === 'system-ui' ? 'System' : font}</option>{/each}
    </select>
  </label>
  <div class="two-columns">
    <label>Size (px) <input type="number" min="12" max="48" step="1" required bind:value={fontSize} /></label>
    <label>Line height <input type="number" min="1" max="3" step="0.01" required bind:value={lineHeight} /></label>
  </div>
  <div class="type-sample" lang="dv" dir="rtl" style:font-family={stack} style:font-size={fontSize + 'px'} style:line-height={lineHeight}>
    ދިވެހި ބަހުން ލިޔުން
  </div>
  <label class="checkbox"><input type="checkbox" bind:checked={phoneticTyping} /> Latin-to-Thaana typing</label>
  <button class="primary" disabled={settings.saving}>Save</button>
  {#if settings.error}<p role="alert" class="error">{settings.error}</p>{/if}
</form>
