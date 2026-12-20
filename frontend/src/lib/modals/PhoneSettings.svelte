<script lang="ts">
  import { onMount, tick } from 'svelte'
  import {
    Check, Clock3, Cloud, Copy, Eye, EyeOff, Folder, Globe, Link2Off, Loader,
    LockKeyhole, MonitorSmartphone, QrCode, RefreshCw, Server, SlidersHorizontal,
    Smartphone, SmartphoneNfc, Wifi, WifiOff,
  } from '@lucide/svelte'
  import { isMac } from '../components/ContextMenu.svelte'
  import {
    DEFAULT_CLOUDFLARE_LOCAL_PORT, MAX_LOCAL_PORT, MIN_LOCAL_PORT,
    formatEndpointHost, normalizeCloudflareHostname, validLocalPort, validRelayUrl,
  } from '../remoteUrl'
  import { phone } from '../stores/phone.svelte'
  import { studio } from '../stores/workspace.svelte'

  let { ondone }: { ondone: () => void } = $props()

  type RouteTab = 'local' | 'cloudflare' | 'relay'

  let code = $state('')
  let routeTab = $state<RouteTab>('local')
  let useNamed = $state(false)
  let relay = $state('')
  let cfHostname = $state('')
  let cfToken = $state('')
  let cfLocalPort = $state(String(DEFAULT_CLOUDFLARE_LOCAL_PORT))
  let showToken = $state(false)
  let copiedKey = $state('')
  let copyTimer: ReturnType<typeof setTimeout> | undefined
  let confirming = $state(false)
  let cancel = $state<HTMLButtonElement>()
  let unpair = $state<HTMLButtonElement>()

  const activeProject = $derived(phone.project || studio.project?.name || '')
  const expires = $derived(Math.floor(phone.remaining / 60) + ':' + String(phone.remaining % 60).padStart(2, '0'))
  const relayAddress = $derived(relay.trim())
  const relayValid = $derived(validRelayUrl(relayAddress))
  const normalizedHost = $derived(normalizeCloudflareHostname(cfHostname))
  const parsedPort = $derived(Number.parseInt(cfLocalPort.trim(), 10))
  const portValid = $derived(/^\d+$/.test(cfLocalPort.trim()) && validLocalPort(parsedPort))
  const tokenTrimmed = $derived(cfToken.trim())
  const tokenValid = $derived(tokenTrimmed.length > 0 && !/\s/.test(tokenTrimmed))
  const namedValid = $derived(!!normalizedHost && tokenValid && portValid)
  const localOrigin = $derived(`http://127.0.0.1:${portValid ? parsedPort : DEFAULT_CLOUDFLARE_LOCAL_PORT}`)
  const canSubmit = $derived(
    routeTab === 'local' ? true
    : routeTab === 'relay' ? relayValid
    : phone.cloudflared.available && (!useNamed || namedValid),
  )
  const endpointHost = $derived(formatEndpointHost(phone.endpoint))
  const transportLabel = $derived(
    phone.mode === 'cloudflare_quick' ? 'Cloudflare Quick'
    : phone.mode === 'cloudflare_named' ? 'Cloudflare Named'
    : phone.mode === 'relay' ? 'Custom Relay'
    : phone.mode === 'local' ? 'Local Wi-Fi'
    : phone.usingRelay ? 'Custom Relay' : 'Local Wi-Fi',
  )
  const isCloudflareActive = $derived(phone.mode === 'cloudflare_quick' || phone.mode === 'cloudflare_named')
  const StatusIcon = $derived(phone.restoreError ? Link2Off : phone.state === 'connected' ? SmartphoneNfc : phone.state === 'disconnected' ? WifiOff : Smartphone)
  const alertError = $derived(phone.ipcError || (!phone.restoreError ? phone.error : ''))

  function selectRoute(next: RouteTab) {
    routeTab = next
    if (next === 'cloudflare') {
      void phone.checkCloudflared()
    }
  }

  function submitForm(event: SubmitEvent) {
    event.preventDefault()
    if (!canSubmit || phone.busy || studio.switching) return
    if (routeTab === 'local') {
      phone.connect('')
      return
    }
    if (routeTab === 'relay') {
      phone.connect(relayAddress)
      return
    }
    if (!useNamed) {
      phone.connectWithOptions({ mode: 'cloudflare_quick' })
      return
    }
    const token = tokenTrimmed
    const hostname = cfHostname.trim()
    const localPort = parsedPort
    // Immediately clear token from component state after handing off to Go.
    cfToken = ''
    showToken = false
    useNamed = false
    phone.connectWithOptions({
      mode: 'cloudflare_named',
      hostname,
      tunnelToken: token,
      localPort,
    })
  }

  async function copyText(key: string, value: string) {
    try {
      await navigator.clipboard.writeText(value)
      copiedKey = key
      clearTimeout(copyTimer)
      copyTimer = setTimeout(() => {
        if (copiedKey === key) copiedKey = ''
      }, 1600)
    } catch {
      // Clipboard may be unavailable in headless environments.
    }
  }

  export function dismiss() {
    if (!confirming) return false
    void confirmUnpair(false)
    return true
  }

  async function confirmUnpair(value: boolean) {
    confirming = value
    await tick()
    ;(value ? cancel : unpair)?.focus()
  }

  onMount(() => {
    const stopShow = phone.show(image => { code = image })
    return () => {
      clearTimeout(copyTimer)
      cfToken = ''
      showToken = false
      stopShow()
    }
  })

  // Leave the workspace ready for its first remote open. An already paired
  // phone reconnecting while its settings are open must not close Settings.
  $effect(() => {
    if (phone.pairing && phone.state === 'connected') ondone()
    if (!phone.paired) confirming = false
  })
</script>

{#if phone.state === 'checking' || phone.state === 'disabled'}
  <p role="status">{phone.state === 'checking' ? 'Checking phone connection…' : phone.error || 'Phone sharing is unavailable in this session.'}</p>
{:else}
  {#if alertError}<p class="error" role="alert">{alertError}</p>{/if}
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
            <p>Open Edzet Remote on Android to reconnect.</p>
          {:else}
            <p>Network unavailable. Retrying automatically while paired.</p>
          {/if}
        </div>
      </div>
      {#if !phone.restoreError}
        <dl>
          <div>
            <dt>
              {#if isCloudflareActive}<Cloud size={15} />
              {:else if phone.usingRelay}<Globe size={15} />
              {:else}<Wifi size={15} />{/if}
              Connection
            </dt>
            <dd>{transportLabel}</dd>
          </div>
          {#if phone.endpoint}
            <div>
              <dt><Server size={15} />Host</dt>
              <dd class="mono" dir="ltr" data-selectable>{endpointHost}</dd>
            </div>
          {/if}
          <div>
            <dt><Folder size={15} />Active project</dt>
            <dd><bdi dir="auto">{activeProject || 'None open'}</bdi></dd>
          </div>
        </dl>
      {/if}
    </div>
    {#if !phone.restoreError}
      <p class="availability">
        Follows desktop project switches. Access includes projects, AI chat, and live Browser pages.
        {#if phone.ephemeral}
          {isMac ? ' Closing the window keeps Edzet running.' : ''} Session-only Quick Tunnel — ends when Edzet quits.
        {:else}
          {isMac ? ' Closing the window keeps Edzet running.' : ''} Stays paired when you quit.
        {/if}
      </p>
    {/if}
  {:else if phone.state === 'starting'}
    <div class="card starting-card" role="status">
      <div class="intro">
        <span class="device-icon"><Loader size={22} strokeWidth={1.75} class="spin" /></span>
        <div>
          <h4>Starting Cloudflare Tunnel…</h4>
          <p>
            {#if phone.mode === 'cloudflare_named' && endpointHost}
              Connecting <span class="mono" dir="ltr">{endpointHost}</span> with Cloudflare.
            {:else}
              Creating a temporary session URL.
            {/if}
          </p>
        </div>
      </div>
    </div>
  {:else if phone.state === 'waiting'}
    <div class="card pair">
      <div class="code">
        {#if code}
          <img src={code} alt="Pairing QR code for Edzet Remote" draggable="false" />
        {:else}
          <span role="status">{phone.busy ? 'Cancelling…' : 'Preparing code…'}</span>
        {/if}
      </div>
      <div class="steps">
        <h4 role="status">Scan to pair</h4>
        <p>Open Edzet Remote on Android and tap <strong>Scan QR code</strong>.</p>
        {#if !phone.usingRelay}
          <p>Keep both devices on the same Wi-Fi network.</p>
        {:else if phone.endpoint}
          <p class="endpoint-line">Host: <code dir="ltr" data-selectable>{endpointHost}</code></p>
        {/if}
        <p class="timer"><Clock3 size={14} />Expires in {expires}</p>
        {#if phone.ephemeral}
          <p>Session-only Quick Tunnel. Ends when Edzet quits.</p>
        {:else}
          <p>Stays paired across projects until you unpair.</p>
        {/if}
      </div>
    </div>
  {:else}
    {#if phone.state === 'expired'}<p class="notice" role="status">This code expired. Start again for a new QR code.</p>{/if}
    <form class="card" onsubmit={submitForm}>
      <div class="intro">
        <span class="device-icon"><MonitorSmartphone size={24} strokeWidth={1.75} /></span>
        <div>
          <h4>Pair your phone</h4>
          <p>Access your Edzet projects, AI chat, and live Browser pages (including signed-in sites) from Android.</p>
        </div>
      </div>
      <div class="routes" role="group" aria-label="Connection">
        <button type="button" aria-pressed={routeTab === 'local'} disabled={phone.busy} onclick={() => selectRoute('local')}>
          <Wifi size={14} />Wi-Fi
        </button>
        <button type="button" aria-pressed={routeTab === 'cloudflare'} disabled={phone.busy} onclick={() => selectRoute('cloudflare')}>
          <Cloud size={14} />Cloudflare
        </button>
        <button type="button" aria-pressed={routeTab === 'relay'} disabled={phone.busy} onclick={() => selectRoute('relay')}>
          <Globe size={14} />Relay
        </button>
      </div>

      {#if routeTab === 'local'}
        <p>Keep both devices on the same Wi-Fi network, then scan the QR code.</p>
        <button class="primary connect" type="submit" disabled={!canSubmit || phone.busy || studio.switching}>
          <QrCode size={15} />{phone.busy ? 'Starting…' : 'Show QR code'}
        </button>

      {:else if routeTab === 'cloudflare'}
        {#if phone.cloudflared.checking && !phone.cloudflared.checked}
          <div class="cf-checking" role="status">
            <Loader size={15} class="spin" />
            <span>Checking cloudflared…</span>
          </div>
        {:else if !phone.cloudflared.available}
          <div class="cf-install">
            <p>Install cloudflared to connect from anywhere without router setup.</p>
            {#if phone.cloudflared.installHint}
              <div class="copy-row">
                <code class="copy-code" dir="ltr" data-selectable>{phone.cloudflared.installHint}</code>
                <button type="button" class="sm" aria-label="Copy install command" onclick={() => void copyText('install', phone.cloudflared.installHint)}>
                  {#if copiedKey === 'install'}<Check size={14} />Copied{:else}<Copy size={14} />Copy{/if}
                </button>
              </div>
            {/if}
            <div class="cf-install-actions">
              <button type="button" disabled={phone.cloudflared.checking} onclick={() => void phone.checkCloudflared()}>
                <RefreshCw size={14} class={phone.cloudflared.checking ? 'spin' : ''} />Check again
              </button>
            </div>
          </div>
        {:else if !useNamed}
          <p>Starts a temporary session URL — ready in seconds.</p>
          <div class="cf-actions">
            <button class="primary" type="submit" disabled={!canSubmit || phone.busy || studio.switching}>
              <Cloud size={15} />{phone.busy ? 'Starting…' : 'Start Quick Tunnel'}
            </button>
            <button type="button" class="ghost" aria-pressed={useNamed} disabled={phone.busy} onclick={() => { useNamed = true }}>
              <SlidersHorizontal size={14} />Use custom domain
            </button>
          </div>
        {:else}
          <div class="cf-toggle-row">
            <button type="button" class="ghost sm" aria-pressed={useNamed} disabled={phone.busy} onclick={() => { useNamed = false }}>
              <SlidersHorizontal size={14} />Use Quick Tunnel
            </button>
          </div>
          <div class="fields">
            <label>
              Hostname
              <input type="text" dir="ltr" autocomplete="off" spellcheck="false" placeholder="edzet.example.com"
                bind:value={cfHostname} disabled={phone.busy} aria-invalid={!!cfHostname.trim() && !normalizedHost} />
            </label>
            {#if cfHostname.trim() && !normalizedHost}
              <p class="field-hint error">Enter a hostname such as edzet.example.com without a path or query.</p>
            {/if}

            <label>
              Tunnel token
              <span class="secret-input">
                <input type={showToken ? 'text' : 'password'} dir="ltr" autocomplete="off" spellcheck="false"
                  placeholder="Paste Cloudflare Zero Trust token"
                  bind:value={cfToken} disabled={phone.busy} aria-invalid={!!cfToken && !tokenValid} />
                <button type="button" class="icon ghost sm toggle-secret"
                  aria-label={showToken ? 'Hide tunnel token' : 'Show tunnel token'}
                  title={showToken ? 'Hide token' : 'Show token'}
                  onclick={() => { showToken = !showToken }}>
                  {#if showToken}<EyeOff size={15} />{:else}<Eye size={15} />{/if}
                </button>
              </span>
            </label>

            <label>
              Local port
              <input type="number" dir="ltr" min={MIN_LOCAL_PORT} max={MAX_LOCAL_PORT} step="1"
                bind:value={cfLocalPort} disabled={phone.busy} aria-invalid={!portValid} />
            </label>
            {#if !portValid}
              <p class="field-hint error">Choose a port between {MIN_LOCAL_PORT} and {MAX_LOCAL_PORT}.</p>
            {/if}

            <div class="origin-box">
              <span class="origin-label">Local origin</span>
              <div class="copy-row">
                <code class="copy-code" dir="ltr" data-selectable>{localOrigin}</code>
                <button type="button" class="sm" aria-label="Copy local origin" onclick={() => void copyText('origin', localOrigin)}>
                  {#if copiedKey === 'origin'}<Check size={14} />Copied{:else}<Copy size={14} />Copy{/if}
                </button>
              </div>
            </div>
          </div>
          <button class="primary connect" type="submit" disabled={!canSubmit || phone.busy || studio.switching}>
            <Cloud size={15} />{phone.busy ? 'Starting…' : 'Start Tunnel'}
          </button>
        {/if}

      {:else}
        <label>
          Relay address
          <input type="url" dir="ltr" autocomplete="off" spellcheck="false" placeholder="wss://relay.example.com"
            bind:value={relay} disabled={phone.busy} aria-invalid={!!relayAddress && !relayValid} />
        </label>
        <p class="relay-hint" class:error={!!relayAddress && !relayValid}>Use a wss:// address without a path, password or query.</p>
        <button class="primary connect" type="submit" disabled={!canSubmit || phone.busy || studio.switching}>
          <QrCode size={15} />{phone.busy ? 'Connecting…' : 'Connect'}
        </button>
      {/if}
    </form>
  {/if}
  <div class="foot">
    {#if confirming && phone.paired}
      <p role="alert">Unpair this phone? It will lose access to your projects, AI chat, and live Browser pages.</p>
      <button type="button" disabled={phone.busy} bind:this={cancel} onclick={() => void confirmUnpair(false)}>Cancel</button>
      <button type="button" class="danger solid" disabled={phone.busy} onclick={() => phone.stop()}>{phone.busy ? 'Unpairing…' : 'Unpair'}</button>
    {:else}
      <span><LockKeyhole size={14} strokeWidth={1.75} />End-to-end encrypted</span>
      {#if phone.paired}
        <button class="ghost danger" type="button" bind:this={unpair} onclick={() => void confirmUnpair(true)}>
          <Link2Off size={15} />Unpair
        </button>
        <button class="primary" type="button" onclick={ondone}>Done</button>
      {:else if phone.active}
        <button type="button" disabled={phone.busy} onclick={() => phone.stop()}>Cancel</button>
      {/if}
    {/if}
  </div>
{/if}

<style>
  p { color: var(--muted); font-size: var(--fs-13); line-height: 1.5; overflow-wrap: anywhere; }
  bdi, h4, .timer { color: var(--ink); font-weight: 600; }
  h4 { font-size: var(--fs-15); letter-spacing: -.01em; }
  code, .mono { font-family: var(--font-mono, ui-monospace, SFMono-Regular, Menlo, monospace); font-size: var(--fs-12); }
  .error, .notice { margin-block-end: 12px; }
  .error { color: var(--danger); }
  .notice, .foot p { color: var(--ink); }
  .card { border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); padding: 18px; }
  .device:has(dl) { padding-block-end: 6px; }
  .pair, .intro { display: flex; gap: 16px; align-items: center; }
  .intro { gap: 12px; align-items: flex-start; }
  .device-icon { flex: none; display: grid; place-items: center; inline-size: 40px; block-size: 40px; border-radius: var(--r-card); background: var(--accent-tint); color: var(--accent); }
  .intro p { margin-block-start: 3px; }
  dl { margin: 14px 0 0; }
  dl div, dt { display: flex; align-items: center; gap: 8px; }
  dl div { justify-content: space-between; padding-block: 10px; border-block-start: 1px solid var(--line); font-size: var(--fs-13); }
  dt { flex: none; color: var(--muted); }
  dd { margin: 0; min-inline-size: 0; text-align: end; overflow-wrap: anywhere; }
  .availability { margin-block-start: 12px; font-size: var(--fs-12); }
  .code { flex: none; display: grid; place-items: center; inline-size: min(220px, 43%); aspect-ratio: 1; border-radius: var(--r-control); background: white; color: #222; font-size: var(--fs-13); }
  img { display: block; inline-size: 100%; border-radius: inherit; image-rendering: pixelated; pointer-events: none; user-select: none; }
  .steps { min-inline-size: 0; }
  .timer { display: flex; align-items: center; gap: 6px; font-variant-numeric: tabular-nums; }
  .steps p { margin-block-start: 7px; }
  .endpoint-line code { color: var(--ink); }
  .routes { display: flex; flex-wrap: nowrap; gap: 3px; padding: 3px; margin-block: 14px 12px; border-radius: 10px; background: var(--surface); }
  .routes button { flex: 1 1 0; min-inline-size: 0; background: transparent; color: var(--muted); min-block-size: 30px; padding-inline: 8px; gap: 5px; white-space: nowrap; transition: none; }
  .routes button[aria-pressed="true"] { color: var(--ink); background: var(--elevated); box-shadow: var(--raise-1); }
  .cf-checking { display: flex; align-items: center; gap: 8px; color: var(--muted); font-size: var(--fs-13); padding-block: 6px; }
  .cf-install { display: grid; gap: 10px; }
  .cf-install-actions { display: flex; gap: 8px; }
  .cf-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-block-start: 12px; }
  .cf-toggle-row { display: flex; justify-content: flex-end; margin-block-end: 8px; }
  .copy-row { display: flex; align-items: center; gap: 8px; min-inline-size: 0; }
  .copy-code { flex: 1 1 0; min-inline-size: 0; padding: 6px 10px; border-radius: var(--r-control); background: var(--surface); color: var(--ink); overflow-x: auto; white-space: nowrap; }
  .fields { display: grid; gap: 10px; }
  label { display: grid; gap: 5px; font-size: var(--fs-13); color: var(--ink); }
  .field-hint { margin-block: -4px 0; font-size: var(--fs-12); }
  .relay-hint { margin-block-start: 6px; font-size: var(--fs-12); }
  .secret-input { position: relative; display: flex; align-items: center; }
  .secret-input input { padding-inline-end: 36px; }
  .toggle-secret { position: absolute; inset-inline-end: 3px; min-block-size: 26px; inline-size: 26px; padding: 0; }
  .origin-box { display: grid; gap: 6px; padding-block-start: 2px; }
  .origin-label { color: var(--muted); font-size: var(--fs-12); }
  input { inline-size: 100%; min-inline-size: 0; }
  .connect { margin-block-start: 12px; }
  .foot, .foot span { display: flex; align-items: center; gap: 8px; }
  .foot { flex-wrap: wrap; margin-block-start: 14px; }
  .foot span { margin-inline-end: auto; color: var(--muted); font-size: var(--fs-12); gap: 6px; }
  .foot p { flex: 1 1 220px; }
  :global(.spin) { animation: phone-spin 1s linear infinite; }
  @keyframes phone-spin { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    :global(.spin) { animation: none; }
  }
  @media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
    .connect { transition: transform 120ms var(--ease), background-color 120ms var(--ease); }
    .connect:active:enabled:not(:focus-visible) { transform: scale(.98); }
  }
  @media (max-height: 590px) {
    .card { padding: 12px; }
    .device:has(dl) { padding-block-end: 2px; }
    .routes { margin-block: 10px 8px; }
    .code { inline-size: min(176px, 42%); }
    .steps p, .intro p, form p { line-height: 1.35; margin-block-start: 4px; }
    .connect, .cf-actions, .foot, dl, .availability { margin-block-start: 8px; }
    dl div { padding-block: 7px; }
  }
  @container preferences (max-width: 450px) {
    .pair { padding: 12px; gap: 12px; }
    .steps p { font-size: var(--fs-12); }
    .foot span, .foot p { flex-basis: 100%; }
    .routes button { padding-inline: 6px; font-size: var(--fs-12); gap: 4px; }
  }
  @container preferences (max-width: 350px) {
    .card { padding: 12px; }
    .routes button { flex: 1 1 auto; padding-inline: 5px; font-size: var(--fs-12); gap: 3px; }
    .pair { flex-direction: column; align-items: stretch; gap: 12px; }
    .code { inline-size: min(204px, 100%); align-self: center; }
  }
</style>
