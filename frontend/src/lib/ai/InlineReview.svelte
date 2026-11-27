<script lang="ts">
  import { onDestroy } from 'svelte'
  import { ai, type InlineSelection, type InlineTarget } from '../api/ai'
  import { errorMessage } from '../api/errors'
  import Modal from '../components/Modal.svelte'
  import { activeRun, chat } from '../stores/chat.svelte'
  import { editor } from '../stores/editor.svelte'
  import { reviewDiff } from './diff'
  import ModelPicker from './ModelPicker.svelte'
  import RunActivity from './RunActivity.svelte'

  let { documentId, sectionId, selection, onclose }: {
    documentId: string
    sectionId: string
    selection: InlineSelection | null
    onclose: () => void
  } = $props()

  let action = $state('draft')
  let language = $state('Dhivehi')
  let instruction = $state('')
  let whole = $state(false)
  let runId = $state('')
  let starting = $state(false)
  let applying = $state(false)
  let target = $state<InlineTarget | null>(null)
  let original = $state('')
  let edited = $state<string | null>(null)
  let showingDiff = $state(false)
  let error = $state('')
  let disposed = false
  let run = $derived(chat.runs[runId])
  let replacement = $derived(edited ?? run?.text ?? '')
  let diff = $derived(showingDiff ? reviewDiff(original, replacement) : [])
  let ready = $derived(chat.harnesses?.some(item => item.id === chat.harness && item.available) ?? false)
  let reviewable = $derived(run?.settled && run.status === 'done')

  onDestroy(() => {
    disposed = true
    if (runId) chat.discardInline(runId)
  })

  async function start(event: SubmitEvent) {
    event.preventDefault()
    if (!ready || starting || runId) return
    error = ''
    starting = true
    try {
      if (!await editor.flush()) throw new Error(editor.error || 'Resolve the document conflict before generating.')
      if (disposed) return
      const document = editor.draft?.document
      const section = editor.draft?.sections.find(item => item.id === sectionId)
      if (!document || document.id !== documentId || (sectionId && !section)) {
        throw new Error('The writing target changed. Open AI again.')
      }
      const selected = whole ? null : selection
      const source = section?.body ?? document.body
      if (selected && source.replace(/\r\n?/g, '\n').slice(selected.start, selected.end) !== selected.text) {
        throw new Error('The selected text changed. Select it again or choose the whole text.')
      }
      const captured = { documentId, sectionId, version: document.version, selection: selected }
      const id = await chat.startInline({
        target: captured, scope: { projectId: document.projectId, documentId },
        action, language: action === 'translate' ? language : '',
        instruction, harness: chat.harness, model: chat.selectedModel(chat.harness),
      })
      if (disposed) { chat.discardInline(id); return }
      target = captured
      original = selected?.text ?? source
      runId = id
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      starting = false
    }
  }

  async function apply() {
    if (!target || !reviewable || applying) return
    const captured = target
    const text = replacement
    applying = true
    error = ''
    try {
      const applied = await editor.mutate(document => {
        if (document.id !== captured.documentId || document.version !== captured.version) {
          throw new Error('The document changed after this review was generated. Generate a new review before applying.')
        }
        return ai.ApplyInlineAction({ runId, text })
      }, true)
      if (applied) onclose()
      else error = editor.error || 'Resolve the document conflict before applying.'
    } finally {
      applying = false
    }
  }

  function retry() {
    chat.discardInline(runId)
    runId = ''
    edited = null
    showingDiff = false
    error = ''
  }
</script>

<Modal title="Inline AI" onclose={() => { if (!applying) onclose() }}>
  {#if !runId}
    <form class="form" onsubmit={start}>
      <ModelPicker disabled={starting} />
      <label>Action
        <select bind:value={action} disabled={starting}>
          <option value="draft">Draft</option>
          <option value="rewrite" title="Rewrite or polish the target">Rewrite</option>
          <option value="translate">Translate</option>
          <option value="grammar" title="Improve grammar, spelling and flow">Grammar</option>
          <option value="continue">Continue</option>
        </select>
      </label>
      {#if action === 'translate'}
        <label>Translate into
          <select bind:value={language} disabled={starting}>
            <option>Dhivehi</option>
            <option>English</option>
          </select>
        </label>
      {/if}
      {#if selection}
        <label>Target
          <select bind:value={whole} disabled={starting}>
            <option value={false}>Selection</option>
            <option value={true}>{sectionId ? 'Whole section' : 'Whole body'}</option>
          </select>
        </label>
      {:else}
        <p>Target {sectionId ? 'whole section' : 'whole body'}</p>
      {/if}
      <label>Instructions
        <textarea lang="dv" dir="auto" rows="3" bind:value={instruction} placeholder="Optional" disabled={starting}></textarea>
      </label>
      {#if !ready}<p>Choose an installed CLI in the harness picker.</p>{/if}
      {#if editor.dirty}<p>Unsaved edits will be saved before generation.</p>{/if}
      <div class="toolbar">
        <button class="primary" disabled={starting || !ready}>{starting ? 'Starting…' : 'Generate'}</button>
      </div>
    </form>
  {:else if run}
    <div class="review">
      <RunActivity items={run.activity} live={activeRun(run.status) && !run.text} />
      {#if run.status === 'cancelled'}<p role="status">Stopped.</p>{/if}
      {#if run.error || run.connectionError}<p role="alert">{run.error || run.connectionError}</p>{/if}
      {#if reviewable || run.text || edited !== null}
        <div class="toolbar">
          <button aria-pressed={showingDiff} title="Compare the original and proposed text" disabled={applying}
            onclick={() => { showingDiff = !showingDiff }}>Diff</button>
          {#if edited !== null}
            <button title="Reset to the latest generated text" disabled={applying} onclick={() => { edited = null }}>Reset</button>
          {/if}
        </div>
        {#if showingDiff}
          <div class="diff" aria-label="Changes">
            {#each diff as part}
              {#if part.added}<ins dir="auto" aria-label="Added">{part.value}</ins>
              {:else if part.removed}<del dir="auto" aria-label="Removed">{part.value}</del>
              {:else}<div dir="auto">{part.value}</div>{/if}
            {/each}
          </div>
        {:else}
          <label>Proposed text
            <textarea lang="dv" dir="auto" rows="9" value={replacement} disabled={applying}
              oninput={event => { edited = event.currentTarget.value }}></textarea>
          </label>
        {/if}
        {#if reviewable && !run.text && edited === null}<p role="status">No replacement returned. Edit the proposal or generate again.</p>{/if}
      {/if}
      <div class="toolbar">
        {#if activeRun(run.status)}
          <button disabled={run.stopRequested} onclick={() => void chat.stop(runId)}>Stop</button>
        {:else if run.settled}
          <button disabled={applying} onclick={retry}>Retry</button>
          {#if reviewable}
            <button class="primary" disabled={applying || (!run.text && edited === null)} onclick={() => void apply()}>
              {applying ? 'Applying…' : 'Apply'}
            </button>
          {/if}
        {/if}
      </div>
    </div>
  {/if}
  {#if error}<p role="alert">{error}</p>{/if}
</Modal>

<style>
  .review { display: grid; gap: 8px; }
  textarea, .diff { font-family: var(--writing-font); font-size: var(--writing-size); line-height: var(--writing-leading); }
  .diff { max-height: 36vh; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; }
  ins, del { display: block; padding-inline-start: 8px; border-inline-start: 3px solid; }
  ins { background: var(--selection); color: var(--ink); border-color: var(--accent); }
  del { background: var(--chrome); border-color: var(--danger); }
</style>
