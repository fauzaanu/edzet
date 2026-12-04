<script lang="ts">
  import { t } from '../i18n.svelte'
  import { onMount } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { studio } from '../stores/workspace.svelte'
  import type { Draft } from '../api/writing'
  import SnapshotPreview from '../components/SnapshotPreview.svelte'
  import { useModal } from '../components/Modal.svelte'
  import { editor } from '../stores/editor.svelte'

  let { ondone }: { ondone: () => void } = $props()
  let remote = $state.raw<Draft | null>(null)
  let loading = $state(true)
  let missing = $state(false)
  let error = $state('')
  let confirm = $state(false)
  let local = $derived(editor.draft)

  // Two side-by-side sheets need the wide dialog; the decision buttons sit in
  // the shared right-aligned sticky footer.
  const modal = useModal()
  $effect(() => {
    if (!modal) return
    modal.size = 'wide'
    modal.footer = remote || missing ? actions : undefined
    return () => { modal.size = undefined; modal.footer = undefined }
  })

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

{#snippet actions()}
  {#if confirm}
    <span class="footer-start confirm" role="alert">{t('discardPrompt')}</span>
    <button type="button" onclick={() => { confirm = false }}>{t('cancel')}</button>
    <button class="danger" type="button" onclick={() => resolve(false)}>{t('discardDraft')}</button>
  {:else}
    <button type="button" onclick={() => { confirm = true }}>{missing ? t('closeDraft') : t('reload')}</button>
    {#if remote}<button class="primary" type="button" onclick={() => resolve(true)}>{t('keepChanges')}</button>{/if}
  {/if}
{/snippet}

<div class="conflict">
  {#if loading}<p class="lead" role="status">{t('loadingSaved')}</p>{/if}
  {#if remote || missing}
    <p class="lead">{missing ? t('missingSaved') : t('conflictInstructions')}</p>
    <div class="sides" class:single={!local || !remote}>
      {#if local}
        <section aria-labelledby="conflict-local">
          <h3 id="conflict-local">{t('yourDraft')} <span class="tag draft">Unsaved</span></h3>
          <SnapshotPreview snapshot={local.document} compare={false} />
        </section>
      {/if}
      {#if remote}
        <section aria-labelledby="conflict-remote">
          <h3 id="conflict-remote">{t('savedVersion')} <span class="tag">v{remote.document.version}</span></h3>
          <SnapshotPreview snapshot={remote.document} compare={false} />
        </section>
      {/if}
    </div>
  {:else if !loading}
    <button type="button" onclick={() => void review()}>{t('retry')}</button>
  {/if}
  {#if error}<p role="alert" class="error">{error}</p>{/if}
</div>

<style>
  .conflict { display: grid; gap: 16px; padding-block-start: 4px; }
  .lead { color: var(--muted); font-size: 12.5px; line-height: 1.5; }
  .sides { display: grid; gap: 16px; grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: start; }
  .sides.single { grid-template-columns: minmax(0, 1fr); }
  section { display: grid; gap: 8px; min-inline-size: 0; }
  h3 { display: flex; align-items: center; gap: 8px; color: var(--ink); font-size: var(--fs-13); font-weight: 600; }
  .tag {
    padding: 1px 7px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
  }
  .tag.draft { background: var(--accent-tint); color: var(--accent); }
  .confirm { color: var(--ink); font-size: var(--fs-13); }
  @media (max-width: 720px) { .sides { grid-template-columns: minmax(0, 1fr); } }
</style>
