<script lang="ts">
  import { onMount } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { studio } from '../stores/workspace.svelte'
  import type { Draft } from '../api/writing'
  import SnapshotPreview from '../components/SnapshotPreview.svelte'
  import { editor } from '../stores/editor.svelte'

  let { ondone }: { ondone: () => void } = $props()
  let remote = $state.raw<Draft | null>(null)
  let loading = $state(true)
  let missing = $state(false)
  let error = $state('')
  let confirm = $state(false)
  let local = $derived(editor.draft)
  const preview = ({ document, ...details }: Draft) => ({ ...document, ...details })

  async function review() {
    loading = true
    missing = false
    error = ''
    try {
      remote = await editor.review()
      missing = !remote
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      loading = false
    }
  }

  onMount(() => { void review() })

  function resolve(keep: boolean) {
    try {
      editor.resolve(remote, keep)
      ondone()
      void studio.refresh()
    } catch (cause) {
      error = errorMessage(cause)
    }
  }
</script>

{#if loading}<p role="status">ރައްކާކުރެވިފައިވާ ވާޝަން ލޯޑުކުރަނީ…</p>{/if}
{#if remote || missing}
  {#if missing}<p>ރައްކާކުރެވިފައިވާ ލިޔުން ލިބެން ނެތް. ލެއްޕުމުގެ ކުރިން ޑްރާފްޓް ކޮޕީކުރޭ.</p>
  {:else}<p>ރައްކާކުރެވިފައިވާ ވާޝަނަށް ބަދަލުތައް ލާން ބޭނުންނަމަ "ބަދަލުތައް ހިފަހައްޓާ" އަށް ފިތާ، ނުވަތަ އަލުން ލޯޑުކުރޭ.</p>{/if}
  <div class="two-columns conflict-preview">
    {#if local}<section><h3>ތިބާގެ ޑްރާފްޓް</h3><SnapshotPreview snapshot={preview(local)} /></section>{/if}
    {#if remote}<section><h3>ރައްކާކުރެވިފައިވާ ވާޝަން {remote.document.version}</h3><SnapshotPreview snapshot={preview(remote)} /></section>{/if}
  </div>
  <div class="toolbar">
    {#if remote}<button class="primary" onclick={() => resolve(true)}>ބަދަލުތައް ހިފަހައްޓާ</button>{/if}
    {#if confirm}
      <span>ޑްރާފްޓްގެ ބަދަލުތައް ދޫކޮށްލަންވީތަ؟</span>
      <button class="danger" onclick={() => resolve(false)}>ޑްރާފްޓް ދޫކޮށްލާ</button>
    {:else}
      <button onclick={() => { confirm = true }}>{missing ? 'ޑްރާފްޓް ލައްޕާ' : 'އަލުން ލޯޑުކުރޭ'}</button>
    {/if}
  </div>
{:else if !loading}<button onclick={() => void review()}>އަލުން</button>{/if}
{#if error}<p role="alert" class="error">{error}</p>{/if}
