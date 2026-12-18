<script lang="ts">
  import { Bot, TriangleAlert, X } from '@lucide/svelte'
  import { browserStore, type BrowserStore } from '../stores/browser.svelte'

  let {
    store = browserStore,
    compact = false,
  }: {
    store?: BrowserStore
    compact?: boolean
  } = $props()

  const activeTab = $derived(store.activeTab)
  const approvalRequest = $derived(
    activeTab && store.pendingSwitchRequest?.tabId === activeTab.id
      ? store.pendingSwitchRequest
      : null,
  )
  const suggestion = $derived(
    !approvalRequest && activeTab?.compatibilitySuggestion
      ? activeTab.compatibilitySuggestion
      : null,
  )

  const switching = $derived(Boolean(activeTab && store.switchingTabId === activeTab.id))

  let rememberSuggestion = $state(false)
  let lastSuggestionKey = ''

  $effect(() => {
    const key = suggestion
      ? `${suggestion.host}|${suggestion.issueKind}|${suggestion.suggestedEngine}`
      : ''
    if (key !== lastSuggestionKey) {
      lastSuggestionKey = key
      rememberSuggestion = false
    }
  })

  const approvalTargetLabel = $derived(
    approvalRequest ? store.engineDisplayName(approvalRequest.targetEngine) : '',
  )
  const approvalCurrentLabel = $derived(
    approvalRequest ? store.engineDisplayName(approvalRequest.currentEngine) : '',
  )
  const suggestedLabel = $derived(
    suggestion ? store.engineDisplayName(suggestion.suggestedEngine) : '',
  )
  const currentLabel = $derived(
    suggestion ? store.engineDisplayName(suggestion.currentEngine) : '',
  )

  async function handleSuggestionSwitch() {
    if (!activeTab || !suggestion || switching) return
    await store.switchTabEngine(activeTab.id, suggestion.suggestedEngine, {
      remember: Boolean(suggestion.host && rememberSuggestion),
      reason: suggestion.reason,
    })
  }

  async function handleSuggestionKeep() {
    if (!activeTab || !suggestion) return
    await store.dismissSuggestion(activeTab.id, Boolean(suggestion.host && rememberSuggestion))
  }

  async function handleSuggestionDismiss() {
    if (!activeTab || !suggestion) return
    await store.dismissSuggestion(activeTab.id, false)
  }
</script>

{#if approvalRequest}
  <div
    class="compat-banner approval"
    class:compact
    role="region"
    aria-label="AI browser engine switch request"
    data-browser-approval-banner
  >
    <div class="banner-body">
      <span class="banner-icon approval-icon" aria-hidden="true">
        <Bot size={14} strokeWidth={1.85} />
      </span>
      <div class="banner-text">
        <span class="banner-title">
          AI wants to switch this tab to {approvalTargetLabel}
        </span>
        <span class="banner-detail">
          {#if approvalRequest.reason}
            <span dir="auto">{approvalRequest.reason}</span> ·
          {/if}
          Reloads the page; separate sign-in.
        </span>
      </div>
    </div>

    <div class="banner-actions">
      <button
        type="button"
        class="primary sm"
        onclick={() => void store.respondEngineSwitchRequest(approvalRequest.requestId, true, false)}
      >Allow once</button>
      {#if approvalRequest.host}
        <button
          type="button"
          class="sm"
          title={`Always allow ${approvalTargetLabel} for ${approvalRequest.host}`}
          onclick={() => void store.respondEngineSwitchRequest(approvalRequest.requestId, true, true)}
        >Always for site</button>
      {/if}
      <button
        type="button"
        class="ghost sm"
        onclick={() => void store.respondEngineSwitchRequest(approvalRequest.requestId, false, false)}
      >Keep {approvalCurrentLabel}</button>
    </div>
  </div>
{:else if suggestion}
  <div
    class="compat-banner suggestion"
    class:compact
    role="region"
    aria-label="Browser compatibility suggestion"
    data-browser-compat-banner
  >
    <div class="banner-body">
      <span class="banner-icon warning-icon" aria-hidden="true">
        <TriangleAlert size={14} strokeWidth={1.85} />
      </span>
      <div class="banner-text">
        <span class="banner-title" dir="auto">
          {suggestion.reason || `This page had a playback or compatibility issue in ${currentLabel}.`}
        </span>
        <span class="banner-detail">
          Switching reloads the page and uses separate cookies.
        </span>
      </div>
    </div>

    <div class="banner-actions">
      {#if suggestion.host}
        <label class="remember-check" title={`Remember this choice for ${suggestion.host}`}>
          <input type="checkbox" bind:checked={rememberSuggestion} disabled={switching} />
          <span class="remember-text">Remember for <span dir="ltr">{suggestion.host}</span></span>
        </label>
      {/if}
      <button
        type="button"
        class="primary sm"
        disabled={switching}
        onclick={() => void handleSuggestionSwitch()}
      >{switching ? 'Switching…' : `Switch to ${suggestedLabel}`}</button>
      <button
        type="button"
        class="sm"
        disabled={switching}
        onclick={() => void handleSuggestionKeep()}
      >Keep {currentLabel}</button>
      <button
        type="button"
        class="ghost sm icon dismiss-btn"
        aria-label="Dismiss compatibility suggestion"
        title="Dismiss"
        onclick={() => void handleSuggestionDismiss()}
      >
        <X size={13} strokeWidth={1.85} />
      </button>
    </div>
  </div>
{/if}

<style>
  .compat-banner {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px 12px;
    padding: 7px 10px;
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
    min-inline-size: 0;
  }
  .compat-banner.compact {
    padding: 6px 8px;
    gap: 6px 8px;
  }
  .compat-banner.approval {
    background: color-mix(in srgb, var(--accent-tint) 65%, var(--chrome));
  }
  .compat-banner.suggestion {
    background: color-mix(in srgb, var(--warning-tint) 55%, var(--chrome));
  }

  .banner-body {
    flex: 1 1 260px;
    min-inline-size: 0;
    display: flex;
    align-items: flex-start;
    gap: 8px;
  }

  .banner-icon {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 24px;
    block-size: 24px;
    border-radius: var(--r-chip);
    margin-block-start: 1px;
  }
  .approval-icon {
    background: var(--accent-tint);
    color: var(--accent);
  }
  .warning-icon {
    background: var(--warning-tint);
    color: var(--warning);
  }

  .banner-text {
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .banner-title {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  .banner-detail {
    font-size: var(--fs-11);
    color: var(--muted);
    line-height: 1.4;
    overflow-wrap: anywhere;
  }

  .banner-actions {
    flex: none;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    max-inline-size: 100%;
    margin-inline-start: auto;
  }

  .remember-check {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-inline-size: 0;
    max-inline-size: 220px;
    margin-inline-end: 2px;
    font-size: var(--fs-11);
    color: var(--ink);
    cursor: default;
  }
  .remember-check input {
    flex: none;
    margin: 0;
  }
  .remember-text {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .dismiss-btn {
    flex: none;
    inline-size: 26px;
    min-block-size: 26px;
    color: var(--muted);
  }
  .dismiss-btn:hover:not(:disabled) {
    color: var(--ink);
  }
</style>
