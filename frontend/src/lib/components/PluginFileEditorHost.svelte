<script lang="ts">
  import Button from '../ui/Button.svelte'
  import { FileQuestion, Puzzle, Save, X } from '@lucide/svelte'
  import { onDestroy, untrack } from 'svelte'
  import { fileEditors, type VaultFileEditor } from '../plugins/fileEditors.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { editor } from '../stores/editor.svelte'
  import Modal from './Modal.svelte'

  let { session, onplugins }: { session: VaultFileEditor; onplugins: () => void } = $props()
  let container: HTMLDivElement
  let confirm = $state<'reload' | 'overwrite' | null>(null)
  const file = $derived(session.file)
  const binding = $derived(session.binding)
  const plugin = $derived(plugins.list.find(item => item.id === file.pluginId))
  const format = $derived(plugin?.fileFormats?.find(item => item.id === file.formatId))
  const busy = $derived(session.loading || session.saving)

  $effect(() => {
    if (binding) untrack(() => {
      if (!session.owner && !session.dirty) void session.mount(container)
    })
  })
  onDestroy(() => session.dispose())

  async function retry(overwrite = false) {
    if (session.dirty && !await session.save(overwrite)) return
    if (session.unavailable || session.owner !== binding) await session.mount(container)
  }

  async function copy() {
    if (await session.saveCopy() && fileEditors.active === session) fileEditors.close()
  }
</script>

<main class="file-editor" aria-label={file.name}>
  {#if session.dirty || session.error}
    <div class="recovery" role="status">
      <span class:problem={!!session.error} dir="auto">{session.error || (session.saving ? 'Saving…' : session.savedNotice ? 'Saved · Unsaved changes' : 'Unsaved changes')}</span>
      {#if binding && session.dirty}
        <Button variant="ghost" size="sm" disabled={busy} onclick={() => void retry()}>
          <Save size={14} />{session.error ? 'Retry' : 'Save'}
        </Button>
        {#if session.conflict}
          <Button variant="ghost" size="sm" disabled={busy} onclick={() => { confirm = 'overwrite' }}>Overwrite</Button>
        {/if}
      {/if}
      {#if binding && session.error && !session.unavailable}
        <Button variant="ghost" size="sm" disabled={busy} onclick={() => {
          if (session.dirty) confirm = 'reload'
          else void session.reload()
        }}>Reload from disk</Button>
      {/if}
      {#if session.dirty && session.error}
        <Button variant="ghost" size="sm" disabled={busy} onclick={() => void copy()}>Save copy</Button>
      {/if}
      {#if !binding && !session.unavailable}
        <Button variant="ghost" size="sm" onclick={onplugins}>Open Plugins</Button>
      {/if}
    </div>
  {/if}
  {#if session.unavailable}
    <div class="fallback">
      <section>
        <FileQuestion size={32} strokeWidth={1.5} />
        <h2 dir="auto">{file.name.slice(0, -file.extension.length)}</h2>
        {#if session.loading}
          <p>Opening file…</p>
        {:else}
          <p>The <bdi>{format?.label ?? file.formatId}</bdi> editor from <bdi>{plugin?.name ?? file.pluginId}</bdi> is unavailable.</p>
          <p class="metadata" data-selectable><bdi>{file.relativePath.slice(0, -file.extension.length)}</bdi>{file.extension} · {file.size.toLocaleString()} bytes</p>
          <div class="actions">
            <Button variant="primary" onclick={onplugins}><Puzzle size={15} />Open Plugins</Button>
            {#if binding && !session.dirty}<Button onclick={() => void retry()}>Retry</Button>{/if}
            {#if !session.dirty}<Button variant="ghost" onclick={() => void editor.open(null)}><X size={14} />Close</Button>{/if}
          </div>
        {/if}
      </section>
    </div>
  {/if}
  <div class="file-host" bind:this={container} hidden={session.unavailable} inert={session.loading || binding !== session.owner || !binding}
    data-plugin-id={file.pluginId} data-selectable></div>
</main>

{#if confirm}
  <Modal title={confirm === 'reload' ? 'Reload from disk?' : 'Overwrite file?'} onclose={() => { confirm = null }}>
    <p>{confirm === 'reload' ? 'Discard unsaved changes to' : 'Replace the current contents of'} <bdi>{file.name.slice(0, -file.extension.length)}</bdi>{file.extension}?</p>
    <div class="toolbar">
      <Button onclick={() => { confirm = null }}>Cancel</Button>
      <Button variant="danger" onclick={() => {
        if (confirm === 'reload') void session.reload()
        else void retry(true)
        confirm = null
      }}>{confirm === 'reload' ? 'Discard and reload' : 'Overwrite'}</Button>
    </div>
  </Modal>
{/if}

<style>
  .file-editor, .file-host, .fallback { flex: 1; min-inline-size: 0; min-block-size: 0; }
  .file-editor { display: flex; flex-direction: column; background: var(--paper); overflow: hidden; }
  .file-host { position: relative; overflow: hidden; }
  .fallback { display: flex; overflow: auto; padding: 24px; }
  section { margin: auto; max-inline-size: 26rem; min-inline-size: 0; overflow-wrap: anywhere; text-align: center; }
  section > :global(svg) { color: var(--muted); }
  h2 { font-size: var(--fs-17); margin: 14px 0 8px; }
  p { margin: 6px 0; font-size: var(--fs-root); line-height: 1.5; }
  .metadata { color: var(--muted); font-size: var(--fs-12); }
  .actions, .recovery { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
  .actions { justify-content: center; margin-block-start: 20px; }
  .recovery { padding: 6px 12px; font-size: var(--fs-13); background: var(--surface);
    border-block-end: 1px solid var(--line); max-block-size: 40%; overflow: auto; }
  .recovery span { flex: 1 1 9rem; overflow-wrap: anywhere; }
  .problem { color: color-mix(in srgb, var(--danger) 80%, var(--ink)); }
  .file-editor { container-type: inline-size; }
  @container (width < 560px) {
    .recovery:has(.problem) span { flex-basis: 100%; }
  }
</style>
