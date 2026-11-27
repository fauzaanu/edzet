<script lang="ts">
  import { errorMessage } from '../api/errors'
  import { onMount } from 'svelte'
  import type { Revision } from '../api/workspace'
  import SnapshotPreview from '../components/SnapshotPreview.svelte'
  import { editor } from '../stores/editor.svelte'

  let selected = $state<Revision | null>(null)
  let label = $state('')
  let confirm = $state(false)
  let busy = $state(false)
  let error = $state('')
  let loading = $state(true)

  onMount(() => { void editor.listRevisions().catch(cause => { error = errorMessage(cause) }).finally(() => { loading = false }) })

  async function run(operation: () => Promise<void>) {
    busy = true
    error = ''
    try {
      await operation()
      if (editor.error || editor.conflict) error = editor.error || 'ފުރަތަމަ ލިޔުމުގެ ތަފާތު ހައްލުކުރޭ.'
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

<form class="toolbar snapshot-form" onsubmit={event => {
  event.preventDefault()
  void run(async () => {
    await editor.snapshot(label.trim())
    if (!editor.error && !editor.conflict) label = ''
  })
}}>
  <label>ސްނެޕްޝޮޓްގެ ނަން <input lang="dv" dir="auto" required bind:value={label} /></label>
  <button class="primary" disabled={busy || !label.trim()}>ސްނެޕްޝޮޓް</button>
</form>
{#if loading}<p role="status">ތާރީޚު ލޯޑުކުރަނީ…</p>
{:else if !editor.revisions.length}<p>އެއްވެސް ބަދަލެއް ނެތް</p>
{:else}
  <div class="library-layout">
    <nav class="library-list" aria-label="ބަދަލުތައް">
      {#each editor.revisions as item (item.id)}
        <button aria-pressed={selected?.id === item.id} disabled={busy} onclick={() => { selected = item; confirm = false }}>
          <bdi>{item.label || 'ވާޝަން ' + item.version}</bdi>
          <small>{new Date(item.createdAt).toLocaleString()}</small>
        </button>
      {/each}
    </nav>
    {#if selected}
      {@const revision = selected}
      <div>
        <SnapshotPreview snapshot={revision.snapshot} />
        {#if confirm}
          <p>މި ވާޝަން މިހާރުގެ ލިޔުމަށް އަނބުރާ ގެންނަންވީތަ؟</p>
          <div class="toolbar">
            <button disabled={busy} onclick={() => { confirm = false }}>ކެންސަލް</button>
            <button class="primary" disabled={busy} onclick={() => void run(async () => {
              if (await editor.restore(revision.id)) confirm = false
            })}>އަނބުރާ ގެނޭ</button>
          </div>
        {:else}
          <button disabled={busy} onclick={() => { confirm = true }}>އަނބުރާ ގެނޭ</button>
        {/if}
      </div>
    {/if}
  </div>
{/if}
{#if error}<p role="alert" class="error">{error}</p>{/if}
