<script lang="ts">
  import { BookOpen, Copy, Download, Plus, Search, Trash2, Upload } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import type { CustomWord, Entry, Issue } from '../api/dhivehi'
  import { editorBridge } from '../plugins/editorBridge'
  import { dhivehi, type DhivehiPanelTab } from '../stores/dhivehi.svelte'
  import { studio } from '../stores/workspace.svelte'

  let {
    store = dhivehi,
    projectIdOverride,
  }: {
    store?: typeof dhivehi
    projectIdOverride?: string
  } = $props()

  const projectId = $derived(projectIdOverride ?? studio.project?.id ?? '')

  let results = $state.raw<Entry[]>([])
  let searching = $state(false)
  let searchSeq = 0

  let personalWords = $state.raw<CustomWord[]>([])
  let vaultWords = $state.raw<CustomWord[]>([])
  let customScope = $state<'personal' | 'vault'>('personal')
  let newWord = $state('')
  let newNote = $state('')
  let addingWord = $state(false)
  let copiedKey = $state('')

  const issueCounts = $derived.by(() => {
    let errors = 0
    let unknown = 0
    let punctuation = 0
    for (const issue of store.issues) {
      if (issue.kind === 'unknown_word') unknown++
      else if (issue.kind === 'ascii_punctuation' || issue.kind === 'invisible_bidi') punctuation++
      else errors++
    }
    return { errors, unknown, punctuation }
  })

  const radheefProgress = $derived(
    store.progress?.packId === 'radheef' &&
      (store.progress.stage === 'started' || store.progress.stage === 'downloading' || store.progress.stage === 'importing')
      ? store.progress
      : null,
  )

  const wiktionaryProgress = $derived(
    store.progress?.packId === 'wiktionary' &&
      (store.progress.stage === 'started' || store.progress.stage === 'downloading' || store.progress.stage === 'importing')
      ? store.progress
      : null,
  )

  async function loadCustomLists() {
    const [personal, vault] = await Promise.all([
      store.listCustomWords('personal', projectId),
      projectId ? store.listCustomWords('vault', projectId) : Promise.resolve([]),
    ])
    personalWords = personal
    vaultWords = vault
  }

  onMount(() => {
    void store.refreshStatus(projectId)
    void loadCustomLists()
  })

  $effect(() => {
    void projectId
    void store.revision
    void loadCustomLists()
  })

  $effect(() => {
    const q = store.searchQuery.trim()
    void store.revision
    if (!q) {
      results = []
      searching = false
      return
    }
    const seq = ++searchSeq
    searching = true
    const timer = setTimeout(() => {
      void store.search(q, projectId, 25).then(items => {
        if (seq !== searchSeq) return
        results = items
        searching = false
      })
    }, 180)
    return () => clearTimeout(timer)
  })

  function switchTab(tab: DhivehiPanelTab) {
    store.activeTab = tab
  }

  function copyEntry(entry: Entry, idx: number) {
    const text = [entry.word, entry.defDv, entry.defEn].filter(Boolean).join('\n')
    void navigator.clipboard?.writeText(text)
    copiedKey = `${entry.word}:${idx}`
    setTimeout(() => {
      if (copiedKey === `${entry.word}:${idx}`) copiedKey = ''
    }, 1500)
  }

  function insertWord(word: string) {
    const bridge = editorBridge.current
    const sel = bridge?.getSelection()
    if (!bridge || !sel) return
    bridge.replaceRange(sel.start, sel.end, word)
  }

  function jumpToIssue(issue: Issue) {
    editorBridge.current?.scrollToOffset?.(issue.start)
  }

  function applyIssueFix(issue: Issue, text: string) {
    editorBridge.current?.replaceRange(issue.start, issue.end, text)
  }

  async function addCustom(event: Event) {
    event.preventDefault()
    const word = newWord.trim()
    if (!word || addingWord) return
    addingWord = true
    try {
      const scope = customScope === 'vault' && projectId ? 'vault' : 'personal'
      await store.addCustomWord(scope, projectId, word, '', newNote.trim())
      newWord = ''
      newNote = ''
      await loadCustomLists()
    } finally {
      addingWord = false
    }
  }

  async function removeCustom(scope: 'personal' | 'vault', word: string) {
    await store.removeCustomWord(scope, projectId, word)
    await loadCustomLists()
  }

  function issueKindLabel(issue: Issue): string {
    if (issue.kind === 'unknown_word') return 'Unknown'
    if (issue.kind === 'ascii_punctuation' || issue.kind === 'invisible_bidi') return 'Punctuation'
    return 'Error'
  }

  const activeCustomWords = $derived(customScope === 'vault' && projectId ? vaultWords : personalWords)
</script>

<div class="dict-panel" dir="ltr" lang="en">
  <div class="dict-tabs" role="tablist" aria-label="Dhivehi Dictionary sections">
    <button
      type="button"
      role="tab"
      aria-selected={store.activeTab === 'lookup'}
      class:active={store.activeTab === 'lookup'}
      onclick={() => switchTab('lookup')}
    >
      Lookup
    </button>
    <button
      type="button"
      role="tab"
      aria-selected={store.activeTab === 'issues'}
      class:active={store.activeTab === 'issues'}
      onclick={() => switchTab('issues')}
    >
      <span>Issues</span>
      {#if store.issues.length > 0}
        <span class="tab-count">{store.issues.length}</span>
      {/if}
    </button>
    <button
      type="button"
      role="tab"
      aria-selected={store.activeTab === 'manage'}
      class:active={store.activeTab === 'manage'}
      onclick={() => switchTab('manage')}
    >
      Manage
    </button>
  </div>

  {#if store.error}
    <p class="dict-error" role="alert">{store.error}</p>
  {/if}

  {#if store.activeTab === 'lookup'}
    <div class="dict-pane" role="tabpanel" aria-label="Lookup">
      <div class="search-box">
        <Search size={14} strokeWidth={1.8} />
        <input
          type="search"
          bind:value={store.searchQuery}
          dir="auto"
          placeholder="Search Dhivehi or English…"
          aria-label="Search dictionary"
        />
      </div>

      {#if !store.dictionaryReady && !store.searchQuery.trim()}
        <div class="empty-card">
          <BookOpen size={20} strokeWidth={1.7} />
          <p class="empty-title">Radheef offline dictionary</p>
          <p class="empty-copy">Install the offline Radheef pack (~29.8k entries, 14.6 MB) for instant Dhivehi definitions and spell check.</p>
          {#if radheefProgress}
            <div class="progress-wrap">
              <div class="progress-bar"><div class="progress-fill" style:width={`${radheefProgress.percent}%`}></div></div>
              <span class="progress-label">{radheefProgress.percent}%</span>
            </div>
          {:else}
            <button type="button" class="primary sm" disabled={store.busy} onclick={() => void store.downloadRadheef()}>
              <Download size={14} strokeWidth={1.8} />Install Radheef
            </button>
          {/if}
        </div>
      {:else if searching && !results.length}
        <p class="muted-note">Searching…</p>
      {:else if store.searchQuery.trim() && !results.length}
        <p class="muted-note">No entries found for “{store.searchQuery.trim()}”.</p>
      {:else if !store.searchQuery.trim()}
        <p class="muted-note">Type a Dhivehi or English word to look up definitions.</p>
      {:else}
        <div class="scroll-list">
          {#each results as entry, idx (entry.word + ':' + entry.source + ':' + idx)}
            <article class="entry-card">
              <header class="entry-head">
                <strong class="entry-word" dir="rtl">{entry.word}</strong>
                <div class="entry-badges">
                  {#if entry.pos}<span class="badge">{entry.pos}</span>{/if}
                  <span class="badge">{entry.source}</span>
                </div>
              </header>
              {#if entry.defDv}
                <p class="entry-dv" dir="rtl">{entry.defDv}</p>
              {/if}
              {#if entry.defEn}
                <p class="entry-en" dir="ltr">{entry.defEn}</p>
              {/if}
              <footer class="entry-actions">
                <button type="button" class="ghost xs" onclick={() => copyEntry(entry, idx)}>
                  <Copy size={12} strokeWidth={1.8} />{copiedKey === `${entry.word}:${idx}` ? 'Copied' : 'Copy'}
                </button>
                {#if editorBridge.current?.getSelection()}
                  <button type="button" class="ghost xs" onclick={() => insertWord(entry.word)}>
                    Insert
                  </button>
                {/if}
              </footer>
            </article>
          {/each}
        </div>
      {/if}
    </div>
  {:else if store.activeTab === 'issues'}
    <div class="dict-pane" role="tabpanel" aria-label="Issues">
      <div class="summary-strip">
        <span class="summary-pill">Errors: <strong>{issueCounts.errors}</strong></span>
        <span class="summary-pill">Unknown: <strong>{issueCounts.unknown}</strong></span>
        <span class="summary-pill">Punctuation: <strong>{issueCounts.punctuation}</strong></span>
      </div>

      {#if !store.issues.length}
        <p class="muted-note">No Thaana issues in the active document.</p>
      {:else}
        <div class="scroll-list">
          {#each store.issues as issue, idx (issue.start + ':' + issue.end + ':' + issue.kind + ':' + idx)}
            <article class="issue-card">
              <button type="button" class="issue-jump" onclick={() => jumpToIssue(issue)}>
                <span class="issue-top">
                  <strong class="issue-word" dir="auto">{issue.word || 'Selection'}</strong>
                  <span class="badge" class:danger={issue.severity === 'error'} class:warn={issue.severity === 'warning'}>
                    {issueKindLabel(issue)}
                  </span>
                </span>
                <span class="issue-msg" dir="auto">{issue.message}</span>
              </button>
              <div class="issue-actions">
                {#each (issue.fixes ?? []).slice(0, 3) as fix}
                  <button type="button" class="pill-btn primary" onclick={() => applyIssueFix(issue, fix.text)}>
                    {fix.label}
                  </button>
                {/each}
                {#if issue.word && store.containsThaana(issue.word)}
                  <button type="button" class="pill-btn" onclick={() => void store.addCustomWord('personal', projectId, issue.word ?? '')}>
                    + Personal
                  </button>
                  {#if projectId}
                    <button type="button" class="pill-btn" onclick={() => void store.addCustomWord('vault', projectId, issue.word ?? '')}>
                      + Vault
                    </button>
                  {/if}
                  <button type="button" class="pill-btn" onclick={() => store.ignoreWord(issue.word ?? '')}>
                    Ignore
                  </button>
                {/if}
              </div>
            </article>
          {/each}
        </div>
      {/if}
    </div>
  {:else}
    <div class="dict-pane scroll-pane" role="tabpanel" aria-label="Manage">
      <section class="manage-section">
        <h3>Checks &amp; Hover</h3>
        <label class="toggle-row">
          <input type="checkbox" checked={store.prefs.lintOrthography} onchange={e => store.setPref('lintOrthography', e.currentTarget.checked)} />
          <span>Thaana orthography linter</span>
        </label>
        <label class="toggle-row">
          <input type="checkbox" checked={store.prefs.highlightUnknownWords} onchange={e => store.setPref('highlightUnknownWords', e.currentTarget.checked)} />
          <span>Unknown-word highlighting</span>
        </label>
        <label class="toggle-row">
          <input type="checkbox" checked={store.prefs.checkPunctuation} onchange={e => store.setPref('checkPunctuation', e.currentTarget.checked)} />
          <span>Punctuation &amp; bidi hints</span>
        </label>
        <label class="toggle-row">
          <input type="checkbox" checked={store.prefs.hoverLookup} onchange={e => store.setPref('hoverLookup', e.currentTarget.checked)} />
          <span>Hover dictionary</span>
        </label>
        <label class="toggle-row">
          <input type="checkbox" checked={store.prefs.checkAIOutput} onchange={e => store.setPref('checkAIOutput', e.currentTarget.checked)} />
          <span>AI preview warnings</span>
        </label>
      </section>

      <section class="manage-section">
        <h3>Offline Datasets</h3>
        <div class="dataset-card">
          <div class="dataset-head">
            <strong>Radheef</strong>
            <span class="badge">{store.status?.radheef?.installed ? `${store.status.radheef.entryCount.toLocaleString()} entries` : 'Not installed'}</span>
          </div>
          <p class="dataset-meta">mismaah/dhivehi_nlp · MIT · ~29.8k entries · 14.6 MB</p>
          {#if radheefProgress}
            <div class="progress-wrap">
              <div class="progress-bar"><div class="progress-fill" style:width={`${radheefProgress.percent}%`}></div></div>
              <span class="progress-label">{radheefProgress.percent}%</span>
            </div>
          {:else}
            <div class="dataset-actions">
              <button type="button" class="sm" class:primary={!store.status?.radheef?.installed} disabled={store.busy}
                onclick={() => void store.downloadRadheef()}>
                {store.status?.radheef?.installed ? 'Re-install' : 'Install'}
              </button>
              {#if store.status?.radheef?.installed}
                <button type="button" class="ghost sm" disabled={store.busy} onclick={() => void store.deleteDataset('radheef')}>
                  Remove
                </button>
              {/if}
            </div>
          {/if}
        </div>

        <div class="dataset-card">
          <div class="dataset-head">
            <strong>English Glosses</strong>
            <span class="badge">{store.status?.wiktionary?.installed ? `${store.status.wiktionary.entryCount.toLocaleString()} entries` : 'Not installed'}</span>
          </div>
          <p class="dataset-meta">Kaikki Wiktionary · CC-BY-SA · ~2k entries · 3.4 MB</p>
          {#if wiktionaryProgress}
            <div class="progress-wrap">
              <div class="progress-bar"><div class="progress-fill" style:width={`${wiktionaryProgress.percent}%`}></div></div>
              <span class="progress-label">{wiktionaryProgress.percent}%</span>
            </div>
          {:else}
            <div class="dataset-actions">
              <button type="button" class="sm" disabled={store.busy} onclick={() => void store.downloadWiktionary()}>
                {store.status?.wiktionary?.installed ? 'Re-install' : 'Install'}
              </button>
              {#if store.status?.wiktionary?.installed}
                <button type="button" class="ghost sm" disabled={store.busy} onclick={() => void store.deleteDataset('wiktionary')}>
                  Remove
                </button>
              {/if}
            </div>
          {/if}
        </div>

        <button type="button" class="sm import-btn" disabled={store.busy} onclick={() => void store.pickAndImportPack()}>
          <Upload size={13} strokeWidth={1.8} />Import Pack
        </button>
      </section>

      <section class="manage-section">
        <div class="section-head">
          <h3>Custom Words</h3>
          <div class="scope-switch" role="group" aria-label="Custom dictionary scope">
            <button type="button" class:active={customScope === 'personal'} onclick={() => { customScope = 'personal' }}>
              Personal
            </button>
            {#if projectId}
              <button type="button" class:active={customScope === 'vault'} onclick={() => { customScope = 'vault' }}>
                Vault
              </button>
            {/if}
          </div>
        </div>

        <form class="add-word-form" onsubmit={addCustom}>
          <input type="text" bind:value={newWord} dir="auto" placeholder="Word (e.g. އެޑްޒެޓް)" aria-label="Custom word" />
          <input type="text" bind:value={newNote} dir="auto" placeholder="Definition or note (optional)" aria-label="Definition or note" />
          <button type="submit" class="sm primary" disabled={!newWord.trim() || addingWord}>
            <Plus size={13} strokeWidth={2} />Add
          </button>
        </form>

        {#if !activeCustomWords.length}
          <p class="muted-note">No words in {customScope === 'vault' && projectId ? 'vault glossary' : 'personal dictionary'}.</p>
        {:else}
          <ul class="custom-list">
            {#each activeCustomWords as item (item.word)}
              <li>
                <div class="custom-info">
                  <strong dir="auto">{item.word}</strong>
                  {#if item.definition || item.note}
                    <span dir="auto">{item.definition || item.note}</span>
                  {/if}
                </div>
                <button
                  type="button"
                  class="ghost xs icon-only"
                  aria-label={'Remove ' + item.word}
                  title="Remove"
                  onclick={() => void removeCustom(customScope === 'vault' && projectId ? 'vault' : 'personal', item.word)}
                >
                  <Trash2 size={13} strokeWidth={1.8} />
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </section>
    </div>
  {/if}
</div>

<style>
  .dict-panel {
    display: flex;
    flex-direction: column;
    block-size: 100%;
    min-block-size: 0;
    gap: 10px;
    padding: 4px 0 8px;
    color: var(--ink);
    font-size: var(--fs-13);
    user-select: none;
  }

  .dict-tabs {
    display: flex;
    gap: 4px;
    padding: 3px;
    border-radius: var(--r-control);
    background: var(--pill);
    flex: none;
  }
  .dict-tabs button {
    flex: 1;
    min-block-size: 28px;
    padding: 4px 8px;
    border: 0;
    border-radius: calc(var(--r-control) - 2px);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    cursor: pointer;
    outline: none;
  }
  .dict-tabs button.active {
    background: var(--paper);
    color: var(--ink);
    box-shadow: var(--raise-subtle, 0 1px 2px rgba(0, 0, 0, 0.08));
  }
  .dict-tabs button:focus-visible {
    box-shadow: 0 0 0 2px var(--line);
  }
  .tab-count {
    font-size: 11px;
    padding: 0 5px;
    border-radius: 999px;
    background: var(--surface);
    color: var(--ink);
  }

  .dict-error {
    margin: 0;
    padding: 6px 8px;
    border-radius: var(--r-control);
    background: color-mix(in srgb, var(--danger) 12%, var(--surface));
    color: var(--danger);
    font-size: var(--fs-12);
    flex: none;
  }

  .dict-pane {
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-block-size: 0;
    flex: 1;
  }
  .scroll-pane {
    overflow-y: auto;
    padding-inline-end: 2px;
  }
  .scroll-list {
    display: flex;
    flex-direction: column;
    gap: 8px;
    overflow-y: auto;
    min-block-size: 0;
    flex: 1;
    padding-inline-end: 2px;
  }

  .search-box {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 9px;
    min-block-size: 32px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--muted);
    flex: none;
  }
  .search-box:focus-within {
    border-color: var(--muted);
  }
  .search-box input {
    flex: 1;
    min-inline-size: 0;
    border: 0;
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    outline: none;
  }

  .empty-card {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
    padding: 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--surface);
  }
  .empty-title {
    margin: 0;
    font-weight: 600;
  }
  .empty-copy {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
    user-select: text;
  }
  .muted-note {
    margin: 0;
    padding: 8px 4px;
    color: var(--quiet);
    font-size: var(--fs-12);
  }

  .entry-card,
  .issue-card,
  .dataset-card {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 9px 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--surface);
  }
  .entry-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
  }
  .entry-word {
    font-size: 15px;
    font-weight: 600;
    user-select: text;
  }
  .entry-badges {
    display: flex;
    gap: 4px;
    flex-wrap: wrap;
    flex: none;
  }
  .badge {
    padding: 1px 6px;
    border-radius: 999px;
    background: var(--pill);
    color: var(--muted);
    font-size: 11px;
    font-weight: 500;
  }
  .badge.danger {
    color: var(--danger);
    background: color-mix(in srgb, var(--danger) 12%, var(--pill));
  }
  .badge.warn {
    color: var(--warning, #c8891a);
    background: color-mix(in srgb, var(--warning, #c8891a) 12%, var(--pill));
  }
  .entry-dv {
    margin: 0;
    line-height: 1.55;
    text-align: start;
    user-select: text;
  }
  .entry-en {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.4;
    text-align: start;
    user-select: text;
  }
  .entry-actions {
    display: flex;
    gap: 6px;
    justify-content: flex-end;
  }

  .summary-strip {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    flex: none;
  }
  .summary-pill {
    padding: 3px 8px;
    border-radius: 999px;
    background: var(--pill);
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .summary-pill strong {
    color: var(--ink);
  }

  .issue-jump {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: 4px;
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    text-align: start;
    cursor: pointer;
    outline: none;
    min-block-size: auto;
    white-space: normal;
  }
  .issue-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .issue-word {
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .issue-msg {
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .issue-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }
  .pill-btn {
    min-block-size: 24px;
    padding: 2px 8px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--pill);
    color: var(--ink);
    font-size: 11px;
    font-weight: 500;
    cursor: pointer;
    outline: none;
  }
  .pill-btn.primary {
    background: var(--primary, var(--accent-solid));
    border-color: var(--primary, var(--accent-solid));
    color: var(--on-accent, #fff);
  }

  .manage-section {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 7px;
    padding-block-end: 8px;
    border-block-end: 1px solid var(--line);
  }
  .manage-section:last-child {
    border-block-end: 0;
  }
  .manage-section h3 {
    margin: 0;
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.03em;
  }
  .toggle-row {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: var(--fs-13);
    cursor: pointer;
  }

  .dataset-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .dataset-meta {
    margin: 0;
    color: var(--muted);
    font-size: 11px;
  }
  .dataset-actions {
    display: flex;
    gap: 6px;
  }
  .dataset-actions button:not(.primary):not(.ghost),
  .import-btn {
    background: var(--pill);
    border: 1px solid var(--line);
  }
  .import-btn {
    align-self: flex-start;
  }

  .progress-wrap {
    display: flex;
    align-items: center;
    gap: 8px;
    inline-size: 100%;
  }
  .progress-bar {
    flex: 1;
    block-size: 6px;
    border-radius: 999px;
    background: var(--pill);
    overflow: hidden;
  }
  .progress-fill {
    block-size: 100%;
    background: var(--accent);
    transition: width 120ms ease;
  }
  .progress-label {
    font-size: 11px;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }

  .section-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .scope-switch {
    display: inline-flex;
    gap: 2px;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--pill);
  }
  .scope-switch button {
    min-block-size: 22px;
    padding: 2px 7px;
    border: 0;
    border-radius: calc(var(--r-control) - 2px);
    background: transparent;
    color: var(--muted);
    font-size: 11px;
    cursor: pointer;
    outline: none;
  }
  .scope-switch button.active {
    background: var(--paper);
    color: var(--ink);
  }

  .add-word-form {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .add-word-form input {
    min-block-size: 30px;
    padding: 4px 8px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--ink);
    font-size: var(--fs-12);
    outline: none;
  }
  .add-word-form input:focus {
    border-color: var(--muted);
  }
  .add-word-form button {
    align-self: flex-start;
  }

  .custom-list {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .custom-list li {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 5px 8px;
    border-radius: var(--r-control);
    background: var(--surface);
    border: 1px solid var(--line);
  }
  .custom-info {
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    gap: 1px;
  }
  .custom-info strong {
    font-size: var(--fs-13);
    overflow-wrap: anywhere;
  }
  .custom-info span {
    font-size: 11px;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
</style>
