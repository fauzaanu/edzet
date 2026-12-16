<script module lang="ts">
  /** Subsequence match: every query character in order. Lower scores rank first; -1 means no match. */
  export function fuzzyScore(text: string, query: string): number {
    const haystack = text.toLowerCase()
    const needle = query.trim().toLowerCase()
    if (!needle) return 0
    const direct = haystack.indexOf(needle)
    if (direct >= 0) return direct
    let position = -1
    let gaps = 0
    for (const char of needle) {
      const next = haystack.indexOf(char, position + 1)
      if (next < 0) return -1
      gaps += next - position - 1
      position = next
    }
    return 1000 + gaps
  }
</script>

<script lang="ts">
  import { errorMessage } from '../api/errors'
  import { resolvePluginIcon } from '../plugins/icons'
  import { plugins, type ActiveModal } from '../plugins/runtime.svelte'
  import type { QuickPickItem } from '../plugins/types'
  import { capturePluginClick } from '../plugins/deleteInvocation'
  import Modal from './Modal.svelte'

  // Renders the dialogs plugins open through api.ui.openModal, confirm and showQuickPick.
  const modal = $derived(plugins.activeModal)
  const confirm = $derived(plugins.activeConfirm)
  const pick = $derived(plugins.activeQuickPick)

  // ---- openModal ----
  let modalHost = $state<HTMLDivElement>()
  let modalError = $state('')

  function mountModal(entry: ActiveModal, container: HTMLElement) {
    modalError = ''
    let cleanup: void | (() => void)
    try {
      cleanup = entry.render(container, entry.close)
    } catch (cause) {
      modalError = errorMessage(cause)
      plugins.log(entry.pluginId, 'error', 'openModal', modalError)
    }
    return () => {
      try { if (typeof cleanup === 'function') cleanup() } catch (cause) {
        plugins.log(entry.pluginId, 'error', 'openModal cleanup', errorMessage(cause))
      }
      container.replaceChildren()
    }
  }

  $effect(() => {
    const entry = modal
    const container = modalHost
    if (!entry || !container) return
    return mountModal(entry, container)
  })

  // ---- showQuickPick ----
  let query = $state('')
  let active = $state(0)
  let pickInput = $state<HTMLInputElement>()
  let pickList = $state<HTMLUListElement>()
  const listId = $props.id()

  const matches = $derived.by(() => {
    if (!pick) return [] as QuickPickItem[]
    return pick.items
      .map((item, index) => ({ item, index, score: fuzzyScore(item.label + ' ' + (item.description ?? ''), query) }))
      .filter(entry => entry.score >= 0)
      .sort((a, b) => a.score - b.score || a.index - b.index)
      .map(entry => entry.item)
  })

  $effect(() => {
    // A new quick pick starts with an empty query and focus in its field.
    if (!pick) return
    query = ''
    active = 0
    queueMicrotask(() => pickInput?.focus())
  })

  $effect(() => {
    void query
    active = 0
  })

  function pickKey(event: KeyboardEvent) {
    if (event.isComposing || !pick) return
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (!matches.length) return
      active = (active + (event.key === 'ArrowDown' ? 1 : -1) + matches.length) % matches.length
      queueMicrotask(() => pickList?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' }))
    } else if (event.key === 'Enter') {
      event.preventDefault()
      const item = matches[active]
      if (item) pick.resolve(item)
    }
  }
</script>

<svelte:window onclickcapture={capturePluginClick} />

{#if modal}
  {#key modal}
    <Modal title={modal.title} size={modal.size === 'large' ? 'wide' : undefined} onclose={() => modal?.close()}>
      <div class="plugin-modal" data-plugin-modal={modal.pluginId} dir="auto" bind:this={modalHost}></div>
      {#if modalError}<p class="alert" role="alert" dir="auto">{modalError}</p>{/if}
    </Modal>
  {/key}
{/if}

{#if confirm}
  {#key confirm}
    <Modal title={confirm.title} deleteFrom={confirm.anchor} onclose={() => confirm?.resolve(false)}>
      {#if confirm.message}<p class="message" dir="auto">{confirm.message}</p>{/if}
      {#snippet footer()}
        <button class="ghost" type="button" onclick={() => confirm?.resolve(false)}>Cancel</button>
        <!-- svelte-ignore a11y_autofocus -->
        <button class="primary" class:confirm-danger={confirm?.danger} type="button" autofocus={!confirm?.danger}
          onclick={() => confirm?.resolve(true)}>{confirm?.confirmLabel || 'Confirm'}</button>
      {/snippet}
    </Modal>
  {/key}
{/if}

{#if pick}
  {#key pick}
    <Modal title={pick.title || 'Choose'} onclose={() => pick?.resolve(null)}>
      <div class="pick">
        <input bind:this={pickInput} bind:value={query} type="search" dir="auto" spellcheck="false" autocomplete="off"
          placeholder={pick.placeholder || 'Search'} aria-label={pick.placeholder || 'Search'} role="combobox"
          aria-expanded="true" aria-controls={listId} aria-activedescendant={matches[active] ? listId + '-' + active : undefined}
          onkeydown={pickKey} />
        {#if matches.length}
          <ul id={listId} role="listbox" bind:this={pickList} aria-label={pick.title || 'Choices'}>
            {#each matches as item, index (item.id)}
              {@const Glyph = item.icon ? resolvePluginIcon(item.icon) : null}
              <li id={listId + '-' + index} role="option" aria-selected={index === active}
                onpointermove={() => { active = index }} onclick={() => pick?.resolve(item)}
                onkeydown={() => undefined}>
                {#if Glyph}<span class="glyph" aria-hidden="true"><Glyph size={14} strokeWidth={1.75} /></span>{/if}
                <span class="label" dir="auto">{item.label}</span>
                {#if item.description}<span class="hint" dir="auto">{item.description}</span>{/if}
              </li>
            {/each}
          </ul>
        {:else}
          <p class="none">No matches</p>
        {/if}
      </div>
    </Modal>
  {/key}
{/if}

<style>
  .plugin-modal { min-inline-size: 0; overflow-wrap: anywhere; font-size: var(--fs-13); }
  .message { color: var(--muted); font-size: var(--fs-13); line-height: 1.5; white-space: pre-wrap; overflow-wrap: anywhere; }
  .alert { padding: 8px 11px; border-radius: var(--r-control); background: var(--danger-tint); color: var(--danger); font-size: var(--fs-13); }
  .confirm-danger { background: var(--danger); color: #fff; }
  .pick { display: grid; gap: 8px; }
  .pick input { block-size: var(--h-control); }
  ul { margin: 0; padding: 0; list-style: none; max-block-size: 340px; overflow: auto; }
  li {
    display: flex;
    align-items: center;
    gap: 8px;
    min-block-size: 32px;
    padding: 4px 8px;
    border-radius: var(--r-control);
    cursor: pointer;
    font-size: var(--fs-13);
  }
  li[aria-selected="true"] { background: var(--hover); }
  .glyph { display: inline-flex; color: var(--muted); }
  .label { color: var(--ink); min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .hint { margin-inline-start: auto; color: var(--quiet); font-size: var(--fs-12); min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .none { color: var(--quiet); font-size: var(--fs-13); padding: 8px; }
</style>
