<script lang="ts">
  import { untrack } from 'svelte'
  import { FilePlus2, FileText, Trash2 } from '@lucide/svelte'
  import { skillsService, type SkillDetail } from '../api/skills'
  import { errorMessage } from '../api/errors'

  let { detail }: { detail: SkillDetail } = $props()
  let files = $state(untrack(() => detail.files ?? []))
  let path = $state('')
  let content = $state('')
  let saved = $state('')
  let creating = $state(false)
  let confirm = $state('')
  let error = $state('')
  let busy = $state(false)
  const editable = $derived(detail.skill.editable)
  const name = $derived(detail.skill.name)
  const duplicate = $derived(creating && files.some(f => f.path.toLowerCase() === path.trim().toLowerCase()))
  const dirty = $derived(creating || saved !== content)

  export function guardClose() {
    if (dirty && !busy) confirm = 'discard'
    return busy || dirty
  }

  export function dismiss() {
    if (busy) return true
    if (confirm) { confirm = ''; return true }
    if (guardClose()) return true
    if (!path && !creating) return false
    close()
    return true
  }

  function close() {
    path = ''
    content = saved = error = confirm = ''
    creating = false
  }

  async function fileAction(action: () => Promise<void>) {
    busy = true
    error = confirm = ''
    try { await action() }
    catch (cause) { error = errorMessage(cause) }
    finally { busy = false }
  }

  function open(file: string) {
    void fileAction(async () => {
      saved = content = await skillsService.ReadSkillFile(name, file)
      path = file
    })
  }

  function save() {
    void fileAction(async () => {
      await skillsService.WriteSkillFile(name, path.trim(), content)
      files = await skillsService.ListSkillFiles(name) ?? []
      close()
    })
  }

  function remove(file: string) {
    void fileAction(async () => {
      await skillsService.DeleteSkillFile(name, file)
      files = files.filter(f => f.path !== file)
      if (path === file) close()
    })
  }
</script>

<section>
  <div class="row">
    <h3>Companion files <span>{files.length}</span></h3>
    {#if editable}
      <button class="sm" disabled={busy || dirty} onclick={() => { close(); creating = true; path = 'references/guide.md' }}>
        <FilePlus2 size={14} />New file
      </button>
    {/if}
  </div>
  {#each files as file (file.path)}
    <div class="row file">
      <button class="sm ghost path" aria-pressed={file.path === path} disabled={busy || dirty} onclick={() => open(file.path)}>
        <FileText size={14} /><bdi dir="auto">{file.path}</bdi>
      </button>
      <span>{Math.ceil(file.size / 1024)} KiB</span>
      {#if editable}
        {#if confirm === file.path}
          <span>Delete file?</span>
          <button class="sm" onclick={() => { confirm = '' }}>Cancel</button>
          <button class="danger sm" onclick={() => remove(file.path)}>Delete file</button>
        {:else}
          <button class="sm ghost icon" disabled={busy || dirty} aria-label={'Delete ' + file.path} onclick={() => { confirm = file.path }}><Trash2 size={14} /></button>
        {/if}
      {/if}
    </div>
  {/each}
  {#if !files.length && !creating}<p>Store supporting text in references/ or assets/.</p>{/if}
  {#if path || creating}
    {#if creating}
      <label>Path in references/ or assets/<input dir="auto" bind:value={path} disabled={busy} /></label>
      {#if duplicate}<p class="error">A file with that name already exists.</p>{/if}
    {:else}
      <p dir="auto">{path}</p>
    {/if}
    <textarea rows="7" aria-label="Companion file content" dir="auto" readonly={!editable || busy} bind:value={content}></textarea>
    <div class="row end">
      {#if confirm === 'discard'}<span role="alert">Discard unsaved file changes?</span>{/if}
      <button class="sm" disabled={busy} onclick={close}>{dirty ? 'Discard' : 'Close file'}</button>
      {#if editable}<button class="primary sm" disabled={busy || !dirty || duplicate || !path.trim()} onclick={save}>Save file</button>{/if}
    </div>
  {/if}
  {#if error}<p role="alert" class="error">{error}</p>{/if}
</section>

<style>
  section { background: var(--paper); padding: 12px 16px; border-radius: var(--r-card); box-shadow: var(--raise-1); }
  h3 { font-size: 14px; font-weight: 600; margin-inline-end: auto; }
  h3 span, .file span, p:not(.error) { color: var(--muted); font-size: var(--fs-12); font-weight: 400; }
  p, label { margin-block-start: 8px; }
  .row { display: flex; flex: none; flex-wrap: wrap; align-items: center; gap: 6px; }
  .file { margin-block-start: 6px; border-block-start: 1px solid var(--line); padding-block-start: 6px; }
  .path { flex: 1 1 140px; justify-content: flex-start; padding-inline: 4px; min-inline-size: 0; white-space: normal; text-align: start; }
  textarea { margin-block: 8px; inline-size: 100%; font-family: var(--mono-font); }
  .end { justify-content: flex-end; }
</style>
