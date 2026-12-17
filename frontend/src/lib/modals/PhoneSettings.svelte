<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { Clock3, Folder, Globe, Link2Off, LockKeyhole, MonitorSmartphone, QrCode, Smartphone, SmartphoneNfc, Wifi, WifiOff } from '@lucide/svelte'
  import { isMac } from '../components/ContextMenu.svelte'
  import { phone } from '../stores/phone.svelte'
  import { studio } from '../stores/workspace.svelte'

  let { ondone }: { ondone: () => void } = $props()
  let code = $state('')
  let relay = $state('')
  let internet = $state(false)
  let confirming = $state(false)
  let cancel = $state<HTMLButtonElement>()
  let unpair = $state<HTMLButtonElement>()
  const project = $derived(phone.active ? phone.project : studio.project?.name)
  const expires = $derived(Math.floor(phone.remaining / 60) + ':' + String(phone.remaining % 60).padStart(2, '0'))
  const address = $derived(internet ? relay.trim() : '')
  const valid = $derived(!internet || validRelay(address))
  const StatusIcon = $derived(phone.restoreError ? Link2Off : phone.state === 'connected' ? SmartphoneNfc : phone.state === 'disconnected' ? WifiOff : Smartphone)

  function validRelay(value: string) {
    try {
      const url = new URL(value)
      return value.startsWith('wss://') && value.length <= 512 && !url.username && !url.password && !url.search && !url.hash && url.pathname === '/'
    } catch { return false }
  }

  async function confirmUnpair(value: boolean) {
    confirming = value
    await tick()
    ;(value ? cancel : unpair)?.focus()
  }

  onMount(() => phone.show(image => { code = image }))
  // Leave the workspace ready for its first remote open. An already paired
  // phone reconnecting while its settings are open must not close the dialog.
  $effect(() => {
    if (phone.pairing && phone.state === 'connected') ondone()
    if (!phone.paired) confirming = false
  })
</script>

{#snippet access()}
  Anyone using the paired phone can browse, open, create and organize files and folders, read and manage project chats, and send prompts to your desktop AI providers. They can also view and control live Browser pages in this project, including sites where you’re signed in. AI tools can change existing files.
{/snippet}

{#if phone.state === 'checking' || phone.state === 'disabled'}
  <p role="status">{phone.state === 'checking' ? 'Checking phone connection…' : phone.error || 'Phone sharing is unavailable in this session.'}</p>
{:else}
  {#if phone.error && !phone.restoreError}<p class="error" role="alert">{phone.error}</p>{/if}
  {#if phone.paired}
    <div class="card device">
      <div class="intro" role="status">
        <span class="device-icon"><StatusIcon size={24} strokeWidth={1.75} /></span>
        <div>
          <h4>{phone.label}</h4>
          {#if phone.restoreError}
            <p>{phone.error}</p>
          {:else if phone.state === 'connected'}
            <p>Edzet Remote is connected to this computer.</p>
          {:else if phone.state === 'paired'}
            <p>Still paired. Open Edzet Remote on Android to reconnect without scanning again.</p>
          {:else}
            <p>The network is unavailable. Edzet will retry automatically. Your phone is still paired.</p>
          {/if}
        </div>
      </div>
      {#if project}
        <dl>
          <div><dt><Folder size={15} />Shared project</dt><dd><bdi dir="auto">{project}</bdi></dd></div>
          <div>
            <dt>{#if phone.usingRelay}<Globe size={15} />{:else}<Wifi size={15} />{/if}Connection</dt>
            <dd>{phone.usingRelay ? 'Internet relay' : 'Local Wi-Fi'}</dd>
          </div>
        </dl>
        <p class="access">{@render access()}</p>
      {/if}
    </div>
    {#if project}
      <p class="availability">
        {isMac ? 'Closing the window keeps Edzet running. ' : ''}Your phone stays paired when you quit. Switching projects unpairs it.
      </p>
    {/if}
  {:else}
    <p class="scope">
      {#if project}
        Pairing gives this phone access to <bdi dir="auto">{project}</bdi>. {@render access()}
      {:else}
        Open a project to share its files with your phone.
      {/if}
    </p>
    {#if phone.state === 'waiting'}
      <div class="card pair">
        <div class="code">
          {#if code}
            <img src={code} alt="Pairing QR code for Edzet Remote" draggable="false" />
          {:else}
            <span role="status">{phone.busy ? 'Cancelling…' : 'Checking code…'}</span>
          {/if}
        </div>
        <div class="steps">
          <h4 role="status">Scan to pair</h4>
          <p>In Edzet Remote on Android, tap <strong>Scan QR code</strong>.</p>
          {#if !phone.usingRelay}<p>Keep both devices on the same Wi-Fi network.</p>{/if}
          <p class="timer"><Clock3 size={14} />Code expires in {expires}</p>
          <p>Keep this code private. The phone stays paired until you unpair it or switch projects.</p>
        </div>
      </div>
    {:else}
      {#if phone.state === 'expired'}<p class="notice" role="status">This code expired. Connect again for a new code.</p>{/if}
      <form class="card" onsubmit={event => { event.preventDefault(); if (valid) phone.connect(address) }}>
        <div class="intro">
          <span class="device-icon"><MonitorSmartphone size={24} strokeWidth={1.75} /></span>
          <div>
            <h4>Pair once with Edzet Remote</h4>
            <p>Your phone reconnects automatically while Edzet is running.</p>
          </div>
        </div>
        <div class="routes" role="group" aria-label="Connection">
          <button type="button" aria-pressed={!internet} disabled={phone.busy} onclick={() => { internet = false }}>
            <Wifi size={15} />Same Wi-Fi
          </button>
          <button type="button" aria-pressed={internet} disabled={phone.busy} onclick={() => { internet = true }}>
            <Globe size={15} />Internet relay
          </button>
        </div>
        {#if internet}
          <label>
            Relay address
            <input type="url" dir="ltr" autocomplete="off" spellcheck="false" placeholder="wss://relay.example.com"
              bind:value={relay} disabled={phone.busy} aria-invalid={!!address && !valid} />
          </label>
          <p class:error={!!address && !valid}>Use a wss:// address without a path, password or query.</p>
        {:else}
          <p>Connect both devices to the same Wi-Fi network, then scan a QR code with your phone.</p>
        {/if}
        <button class="primary connect" type="submit" disabled={!valid || !project || phone.busy || studio.switching}>
          <QrCode size={15} />{phone.busy ? 'Connecting…' : 'Connect phone'}
        </button>
      </form>
    {/if}
  {/if}
  <div class="foot">
    {#if confirming && phone.paired}
      <p role="alert">Revoke access to this project’s Chat and files? The phone will no longer be able to view or control live Browser pages, including sites where you’re signed in. Pairing again requires a new code.</p>
      <button type="button" disabled={phone.busy} bind:this={cancel} onclick={() => void confirmUnpair(false)}>Cancel</button>
      <button type="button" class="danger solid" disabled={phone.busy} onclick={() => phone.stop()}>{phone.busy ? 'Unpairing…' : 'Unpair'}</button>
    {:else}
      <span><LockKeyhole size={14} strokeWidth={1.75} />End-to-end encrypted</span>
      {#if phone.paired}
        <button class="ghost danger" type="button" bind:this={unpair} onclick={() => void confirmUnpair(true)}>
          <Link2Off size={15} />Unpair phone
        </button>
        <button class="primary" type="button" onclick={ondone}>Done</button>
      {:else if phone.active}
        <button type="button" disabled={phone.busy} onclick={() => phone.stop()}>Cancel pairing</button>
      {/if}
    {/if}
  </div>
{/if}

<style>
  p { color: var(--muted); font-size: var(--fs-13); line-height: 1.5; overflow-wrap: anywhere; }
  bdi, h4, .timer { color: var(--ink); font-weight: 600; }
  h4 { font-size: var(--fs-15); letter-spacing: -.01em; }
  .error, .notice, .scope { margin-block-end: 12px; }
  .error { color: var(--danger); }
  .notice, .foot p { color: var(--ink); }
  .card { border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); padding: 18px; }
  .device { margin-block-start: 10px; }
  .device:has(dl) { padding-block-end: 4px; }
  .pair, .intro { display: flex; gap: 16px; align-items: center; }
  .intro { gap: 12px; }
  .device-icon { flex: none; display: grid; place-items: center; inline-size: 44px; block-size: 44px; border-radius: var(--r-card); background: var(--accent-tint); color: var(--accent); }
  .intro p { margin-block-start: 3px; }
  dl { margin: 16px 0 0; }
  dl div, dt { display: flex; align-items: center; gap: 8px; }
  dl div { justify-content: space-between; padding-block: 11px; border-block-start: 1px solid var(--line); font-size: var(--fs-13); }
  dt { flex: none; color: var(--muted); }
  dd { margin: 0; min-inline-size: 0; text-align: end; overflow-wrap: anywhere; }
  .availability { margin-block-start: 14px; }
  .code { flex: none; display: grid; place-items: center; inline-size: min(228px, 43%); aspect-ratio: 1; border-radius: var(--r-control); background: white; color: #222; font-size: var(--fs-13); }
  img { display: block; inline-size: 100%; border-radius: inherit; image-rendering: pixelated; pointer-events: none; user-select: none; }
  .steps { min-inline-size: 0; }
  .timer { display: flex; align-items: center; gap: 6px; font-variant-numeric: tabular-nums; }
  .steps p { margin-block-start: 8px; }
  .routes { display: flex; gap: 3px; padding: 3px; border-radius: 10px; background: var(--surface); margin-block: 16px 10px; }
  .routes button { flex: 1; background: transparent; color: var(--muted); min-block-size: 29px; transition: none; }
  .routes button[aria-pressed="true"] { color: var(--ink); background: var(--elevated); box-shadow: var(--raise-1); }
  label { display: grid; gap: 6px; margin-block-end: 5px; font-size: var(--fs-13); }
  .access { border-block-start: 1px solid var(--line); padding-block: 12px; }
  input { inline-size: 100%; min-inline-size: 0; }
  .connect { margin-block-start: 16px; }
  .foot, .foot span { display: flex; align-items: center; gap: 8px; }
  .foot { flex-wrap: wrap; margin-block-start: 16px; }
  .foot span { margin-inline-end: auto; }
  .foot p { flex: 1 1 220px; }
  .foot span { color: var(--muted); font-size: var(--fs-12); gap: 6px; }
  @media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
    .connect { transition: transform 120ms var(--ease), background-color 120ms var(--ease); }
    .connect:active:enabled:not(:focus-visible) { transform: scale(.98); }
  }
  @media (max-height: 590px) {
    .card { padding: 10px 12px; }
    .device:has(dl) { padding-block-end: 0; margin-block-start: 4px; }
    label { grid-template-columns: auto minmax(0, 1fr); align-items: center; }
    .scope, .routes { margin-block-end: 6px; }
    .code { inline-size: min(178px, 42%); }
    .steps p, .intro p, form p { line-height: 1.35; margin-block-start: 4px; }
    .connect, .routes, .foot, dl, .availability { margin-block-start: 8px; }
    dl div { padding-block: 7px; }
  }
  @container preferences (max-width: 450px) {
    .pair { padding: 10px; gap: 12px; }
    .steps p { font-size: var(--fs-12); }
    .foot span, .foot p { flex-basis: 100%; }
  }
  @container preferences (max-width: 350px) {
    .routes button { padding-inline: 4px; gap: 4px; }
    .pair { flex-direction: column; align-items: stretch; gap: 12px; }
    .code { inline-size: min(210px, 100%); align-self: center; }
  }
</style>
