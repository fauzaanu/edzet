<script lang="ts">
  import { ArrowLeft, ArrowRight, Plus, RotateCw, X } from '@lucide/svelte'
  import { Button, EmptyState, IconButton, Input, PanelHeader, SegmentedControl } from '$lib/ui'
  import { dhivehi } from '../hosts.svelte'

  const tabs = $state([{ pages: ['edzet.com', 'notes.example'], index: 1 }, { pages: ['edzet.com'], index: 0 }])
  const title = (url: string) => url === 'edzet.com' ? 'Edzet' : url === 'notes.example' ? 'Field notes' : url || 'New tab'
  const options = $derived(tabs.map((tab, i) => ({ id: String(i), label: title(tab.pages[tab.index]) })))
  let active = $state(0)
  const tab = $derived(tabs[active])
  const page = $derived(tab.pages[tab.index])
  let address = $derived(page)
  let loading = $state(false)
  function visit(url: string) {
    tab.pages.splice(tab.index + 1, Infinity, url.trim())
    tab.index++
  }
  function add() {
    tabs.push({ pages: [''], index: 0 })
    active = tabs.length - 1
  }
  function close() {
    tabs.splice(active, 1)
    if (!tabs.length) add()
    else active = Math.min(active, tabs.length - 1)
  }
  $effect(() => {
    if (!loading) return
    const timeout = setTimeout(() => loading = false, 650)
    return () => clearTimeout(timeout)
  })
</script>

<PanelHeader title="Browser">
  <IconButton label="New tab" onclick={add}><Plus size={16} /></IconButton>
  <IconButton label="Close tab" onclick={close}><X size={16} /></IconButton>
</PanelHeader>
<div class="tabs">
  <SegmentedControl label="Browser tabs" {options} value={String(active)} onchange={id => active = Number(id)} />
</div>
<form onsubmit={event => { event.preventDefault(); visit(address) }}>
  <IconButton size="sm" label="Back" disabled={!tab.index} onclick={() => tab.index--}><ArrowLeft size={15} /></IconButton>
  <IconButton size="sm" label="Forward" disabled={tab.index === tab.pages.length - 1} onclick={() => tab.index++}><ArrowRight size={15} /></IconButton>
  <IconButton size="sm" label="Reload" disabled={!page || loading} onclick={() => loading = true}><RotateCw size={15} /></IconButton>
  <Input label="Address" placeholder="Enter address" bind:value={address} />
</form>
<div class="page" aria-live="polite">
  {#if loading || !page}
    <EmptyState message={loading ? 'Loading…' : 'Enter an address to start'}>
      {#if !loading}<Button onclick={() => visit('notes.example')}>Field notes</Button>{/if}
    </EmptyState>
  {:else}
    <h3>{title(page)}</h3>
    {#if page === 'notes.example'}
      <p>The morning crossing</p><p lang="dv" dir="rtl">{dhivehi}</p>
    {:else if page === 'edzet.com'}
      <p>The open, generative studio for work.</p>
    {:else}
      <p>Offline preview · No network request sent</p>
    {/if}
  {/if}
</div>

<style>
  .tabs, form { padding: var(--ui-spacing); }
  .tabs :global(.ui-choices) { max-inline-size: 100%; }
  form { display: flex; align-items: center; gap: var(--space-tight); padding-block-start: 0; }
  form :global(input) { flex: 1; min-inline-size: 0; }
  .page { padding: var(--space-section); background: var(--paper); min-block-size: 12rem; }
  h3 { font-size: var(--fs-22); }
  p { color: var(--muted); margin-block-start: var(--ui-spacing); }
  p:lang(dv) { font-family: var(--writing-font); font-size: var(--fs-16); }
</style>
