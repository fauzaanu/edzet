<script lang="ts">
  import CopyLabel from './CopyLabel.svelte'
  import { Button, Checkbox, Input } from '../ui'
  import { BookOpen, Check, Download, LoaderCircle, Plus, Search, Sparkles, Trash2, Upload, X } from '@lucide/svelte'
  import { Clipboard } from '../core/runtime'
  import { onMount, tick } from 'svelte'
  import type { CustomWord, Entry, ExplainWordResult, Issue, ReviewSuggestion } from '../api/dhivehi'
  import { editorBridge } from '../plugins/editorBridge'
  import {
    containsThaana,
    dhivehi,
    locatePhraseSpan,
    resolveActiveAITarget,
    type ActiveAITarget,
    type DhivehiPanelTab,
    type ReviewFocus,
  } from '../stores/dhivehi.svelte'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { hoverLookupHotkeyLabel } from '../editor/hoverLookup'

  const hoverHotkey = hoverLookupHotkeyLabel()

  let {
    store = dhivehi,
    projectIdOverride,
    docIdOverride,
    docBodyOverride,
    activeTargetOverride,
  }: {
    store?: typeof dhivehi
    projectIdOverride?: string
    docIdOverride?: string
    docBodyOverride?: string
    activeTargetOverride?: ActiveAITarget
  } = $props()

  const projectId = $derived(projectIdOverride ?? studio.project?.id ?? '')
  const docId = $derived(docIdOverride ?? editor.draft?.document.id ?? '')
  const openKind = $derived(editor.draft?.document.kind)
  const isTextDoc = $derived(
    docBodyOverride !== undefined ||
    (Boolean(editor.draft) &&
      openKind !== 'presentation' &&
      openKind !== 'spreadsheet' &&
      openKind !== 'design' &&
      openKind !== 'canvas' &&
      openKind !== 'browser'),
  )
  const editableTextDoc = $derived(
    docBodyOverride !== undefined || (isTextDoc && editor.view === 'editing' && !editor.pagesView),
  )
  const docBody = $derived(docBodyOverride ?? (isTextDoc ? (editor.draft?.document.body ?? '') : ''))
  const hasThaanaDoc = $derived(Boolean(docBody && containsThaana(docBody)))
  const activeTarget = $derived(activeTargetOverride ?? resolveActiveAITarget())

  const focusOptions: Array<{ id: ReviewFocus; label: string }> = [
    { id: 'all', label: 'All' },
    { id: 'spelling', label: 'Spelling' },
    { id: 'phrasing', label: 'Phrasing' },
    { id: 'register', label: 'Register' },
  ]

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
  let savedAIKey = $state('')
  let actionNotice = $state('')

  const reviewSuggestions = $derived(
    !docId || !store.reviewDocId || store.reviewDocId === docId ? store.activeReviewSuggestions : [],
  )

  const reviewCategoryCounts = $derived.by(() => {
    const counts = new Map<string, number>()
    for (const item of reviewSuggestions) {
      const key = formatCategory(item.category)
      counts.set(key, (counts.get(key) ?? 0) + 1)
    }
    return [...counts.entries()]
  })

  const reviewBadgeCount = $derived(reviewSuggestions.length + store.issues.length)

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

  $effect(() => {
    void docId
    void store.activeTab
    actionNotice = ''
  })

  function switchTab(tab: DhivehiPanelTab) {
    store.activeTab = tab
  }

  function formatCategory(category: string): string {
    switch (category) {
      case 'dhivehi': return 'Dhivehi'
      case 'inflected': return 'Inflected'
      case 'loanword': return 'Loanword'
      case 'proper_noun': return 'Proper noun'
      case 'typo': return 'Typo'
      case 'spelling': return 'Spelling'
      case 'grammar': return 'Grammar'
      case 'phrasing': return 'Phrasing'
      case 'register': return 'Register'
      case 'clarity': return 'Clarity'
      default: return category ? category.charAt(0).toUpperCase() + category.slice(1) : 'Note'
    }
  }

  function formatVerdict(verdict: string): string {
    switch (verdict) {
      case 'keep': return 'Keep as-is'
      case 'optional_alternative': return 'Alternative available'
      case 'fix_error': return 'Fix suggested'
      default: return ''
    }
  }

  function categoryTone(category: string, severity?: string): 'danger' | 'warn' | 'accent' | 'neutral' {
    if (severity === 'error' || category === 'spelling' || category === 'typo') return 'danger'
    if (category === 'register' || category === 'grammar') return 'warn'
    if (category === 'phrasing' || category === 'clarity' || category === 'loanword') return 'accent'
    return 'neutral'
  }

  function handleRunOrStopReview() {
    if (store.reviewRunning) {
      void store.cancelReview()
      return
    }
    if (!hasThaanaDoc) return
    void store.runReview(docBody, docId, projectId, activeTarget)
  }

  async function ensureEditableBridge(): Promise<typeof editorBridge.current> {
    if (docBodyOverride === undefined && isTextDoc && editor.view !== 'editing') {
      editor.view = 'editing'
      await tick()
    }
    return editorBridge.current
  }

  async function jumpToSuggestion(suggestion: ReviewSuggestion) {
    actionNotice = ''
    const span = locatePhraseSpan(docBody, suggestion.start, suggestion.original, suggestion.end)
    const bridge = await ensureEditableBridge()
    if (!bridge?.scrollToOffset) {
      actionNotice = 'Open this document in Editing view to jump to suggestions.'
      return
    }
    bridge.scrollToOffset(span?.start ?? suggestion.start)
  }

  async function applySuggestion(suggestion: ReviewSuggestion) {
    actionNotice = ''
    const span = locatePhraseSpan(docBody, suggestion.start, suggestion.original, suggestion.end)
    if (!span) {
      actionNotice = 'Could not locate the original text in the document.'
      return
    }
    const bridge = await ensureEditableBridge()
    const applied = bridge?.replaceRange(span.start, span.end, suggestion.replacement) === true
    if (applied) {
      store.dismissSuggestion(suggestion.id)
    } else {
      actionNotice = 'Switch to Editing view on an unlocked document to apply suggestions.'
    }
  }

  function handleAskOrStopLookupAI() {
    if (store.lookupAIRunning) {
      void store.cancelLookupAI()
      return
    }
    const q = store.searchQuery.trim()
    if (!q) return
    savedAIKey = ''
    void store.askLookupAI(q, projectId, activeTarget)
  }

  async function saveAIResult(res: ExplainWordResult, scope: 'personal' | 'vault') {
    const term = res.phrase || res.word || store.searchQuery.trim()
    if (!term) return
    const targetScope = scope === 'vault' && projectId ? 'vault' : 'personal'
    const created = await store.addCustomWord(targetScope, projectId, term, res.meaningDv || res.meaningEn, res.meaningEn)
    if (!created) return
    savedAIKey = `${targetScope}:${term}`
    await loadCustomLists()
  }

  async function writeClipboard(text: string): Promise<boolean> {
    try {
      await Clipboard.SetText(text)
      return true
    } catch {
      if (typeof navigator !== 'undefined' && typeof navigator.clipboard?.writeText === 'function') {
        try {
          await navigator.clipboard.writeText(text)
          return true
        } catch {
          return false
        }
      }
      return false
    }
  }

  async function copyAIResult(res: ExplainWordResult) {
    actionNotice = ''
    const key = 'ai:' + (res.phrase || res.word)
    const text = [res.phrase || res.word, res.meaningDv, res.meaningEn, res.note].filter(Boolean).join('\n')
    if (!await writeClipboard(text)) {
      actionNotice = 'Could not copy to clipboard.'
      return
    }
    copiedKey = key
    setTimeout(() => {
      if (copiedKey === key) copiedKey = ''
    }, 1500)
  }

  async function copyEntry(entry: Entry, idx: number) {
    actionNotice = ''
    const key = `${entry.word}:${idx}`
    const text = [entry.word, entry.defDv, entry.defEn].filter(Boolean).join('\n')
    if (!await writeClipboard(text)) {
      actionNotice = 'Could not copy to clipboard.'
      return
    }
    copiedKey = key
    setTimeout(() => {
      if (copiedKey === key) copiedKey = ''
    }, 1500)
  }

  async function insertWord(word: string) {
    actionNotice = ''
    const bridge = await ensureEditableBridge()
    const sel = bridge?.getSelection()
    if (!bridge || !sel) {
      actionNotice = 'Place the cursor in Editing view to insert text.'
      return
    }
    if (bridge.replaceRange(sel.start, sel.end, word) !== true) {
      actionNotice = 'Cannot insert while the document is locked or read-only.'
    }
  }

  async function jumpToIssue(issue: Issue) {
    actionNotice = ''
    const bridge = await ensureEditableBridge()
    if (!bridge?.scrollToOffset) {
      actionNotice = 'Open this document in Editing view to jump to script issues.'
      return
    }
    bridge.scrollToOffset(issue.start)
  }

  async function applyIssueFix(issue: Issue, text: string) {
    actionNotice = ''
    const bridge = await ensureEditableBridge()
    if (bridge?.replaceRange(issue.start, issue.end, text) !== true) {
      actionNotice = 'Switch to Editing view on an unlocked document to apply quick fixes.'
    }
  }

  async function addCustom(event: Event) {
    event.preventDefault()
    const word = newWord.trim()
    if (!word || addingWord) return
    addingWord = true
    try {
      const scope = customScope === 'vault' && projectId ? 'vault' : 'personal'
      const created = await store.addCustomWord(scope, projectId, word, '', newNote.trim())
      if (!created) return
      newWord = ''
      newNote = ''
      await loadCustomLists()
    } finally {
      addingWord = false
    }
  }

  async function removeCustom(scope: 'personal' | 'vault', word: string) {
    const removed = await store.removeCustomWord(scope, projectId, word)
    if (removed) await loadCustomLists()
  }

  function issueKindLabel(issue: Issue): string {
    if (issue.kind === 'unknown_word') return 'Unknown'
    if (issue.kind === 'ascii_punctuation' || issue.kind === 'invisible_bidi') return 'Punctuation'
    return 'Error'
  }

  const activeCustomWords = $derived(customScope === 'vault' && projectId ? vaultWords : personalWords)
</script>

<div class="dict-panel" dir="ltr" lang="en">
  <div class="dict-tabs" role="tablist" aria-label="Dhivehi language tools">
    <Button variant="plain" class={{ active: store.activeTab === 'review' }}
      role="tab"
      aria-selected={store.activeTab === 'review'}
      onclick={() => switchTab('review')}
    >
      <span>Review</span>
      {#if reviewBadgeCount > 0}
        <span class="tab-count">{reviewBadgeCount}</span>
      {/if}
    </Button>
    <Button variant="plain" class={{ active: store.activeTab === 'lookup' }}
      role="tab"
      aria-selected={store.activeTab === 'lookup'}
      onclick={() => switchTab('lookup')}
    >
      Lookup
    </Button>
    <Button variant="plain" class={{ active: store.activeTab === 'manage' }}
      role="tab"
      aria-selected={store.activeTab === 'manage'}
      onclick={() => switchTab('manage')}
    >
      Manage
    </Button>
  </div>

  {#if store.error}
    <p class="dict-error" role="alert">{store.error}</p>
  {/if}
  {#if actionNotice}
    <p class="dict-error" role="status">{actionNotice}</p>
  {/if}

  {#if store.activeTab === 'review'}
    <div class="dict-pane" role="tabpanel" aria-label="Review">
      <section class="review-bar" aria-label="AI Language Review">
        <div class="review-bar-head">
          <span class="model-pill" class:muted={!activeTarget.configured} title={activeTarget.configured ? `Active AI model: ${activeTarget.label}` : 'Configure an AI provider in AI Setup'}>
            <Sparkles size={12} strokeWidth={1.9} />
            <span class="model-name">{activeTarget.configured ? activeTarget.label : 'No AI configured'}</span>
          </span>
          <Button variant={store.reviewRunning ? 'secondary' : 'primary'} class="review-cta"
            disabled={!store.reviewRunning && (!hasThaanaDoc || !activeTarget.configured)}
            title={!activeTarget.configured
              ? 'Configure an AI provider to run language review'
              : !hasThaanaDoc
                ? 'Open a document with Dhivehi text to review'
                : store.reviewRunning
                  ? 'Stop AI review'
                  : 'Run on-demand AI Dhivehi review'}
            onclick={handleRunOrStopReview}
          >
            {#if store.reviewRunning}
              <LoaderCircle size={13} strokeWidth={2} class="spin-icon" />
              <span>Stop</span>
            {:else}
              <span>Review</span>
            {/if}
          </Button>
        </div>

        <div class="focus-chips" role="group" aria-label="Review focus">
          {#each focusOptions as opt (opt.id)}
            <Button variant="plain" class={['focus-chip', { active: store.reviewFocus === opt.id }]}
              aria-pressed={store.reviewFocus === opt.id}
              disabled={store.reviewRunning}
              onclick={() => { store.reviewFocus = opt.id }}
            >
              {opt.label}
            </Button>
          {/each}
        </div>

        {#if !hasThaanaDoc}
          <p class="review-hint">Open a document with Dhivehi text to run an on-demand AI review.</p>
        {/if}
      </section>

      {#if store.reviewError}
        <p class="dict-error" role="alert">{store.reviewError}</p>
      {/if}

      <div class="scroll-list">
        {#if store.reviewResult && (!docId || !store.reviewDocId || store.reviewDocId === docId)}
          <section class="review-summary-card">
            <div class="review-summary-head">
              <div class="summary-badges">
                {#if store.reviewResult.detectedRegister}
                  <span class="badge accent">{store.reviewResult.detectedRegister}</span>
                {/if}
                {#each reviewCategoryCounts as [cat, count] (cat)}
                  <span class="badge">{cat}: {count}</span>
                {/each}
              </div>
              <Button variant="ghost" size="xs" class="clear-btn" onclick={() => store.clearReview()}>
                <X size={12} strokeWidth={2} />Clear
              </Button>
            </div>
            {#if store.reviewResult.summary}
              <p class="review-summary-text" dir="auto">{store.reviewResult.summary}</p>
            {/if}
          </section>

          {#if reviewSuggestions.length > 0}
            {#each reviewSuggestions as item (item.id)}
              {@const rtlDiff = containsThaana(item.original) || containsThaana(item.replacement)}
              <article class="finding-card">
                <Button variant="plain" class="finding-jump" onclick={() => jumpToSuggestion(item)}>
                  <span class="finding-top">
                    <span class="badge" data-tone={categoryTone(item.category, item.severity)}>
                      {formatCategory(item.category)}
                    </span>
                    {#if item.severity === 'error'}
                      <span class="badge danger">Fix</span>
                    {/if}
                  </span>
                  <span class="finding-diff" dir={rtlDiff ? 'rtl' : 'ltr'}>
                    <del dir="auto">{item.original}</del>
                    <span class="diff-arrow" dir="ltr" aria-hidden="true">{rtlDiff ? '←' : '→'}</span>
                    <ins dir="auto">{item.replacement}</ins>
                  </span>
                  {#if item.reason}
                    <span class="finding-reason" dir="auto">{item.reason}</span>
                  {/if}
                </Button>
                <div class="finding-actions">
                  <Button variant="primary" class="pill-btn" onclick={() => applySuggestion(item)}>
                    Apply
                  </Button>
                  <Button variant="plain" class="pill-btn" onclick={() => store.dismissSuggestion(item.id)}>
                    Dismiss
                  </Button>
                </div>
              </article>
            {/each}
          {:else}
            <p class="muted-note">No remaining AI review suggestions.</p>
          {/if}
        {:else if !store.reviewRunning && hasThaanaDoc}
          <p class="muted-note">Click Review to check Dhivehi spelling, phrasing, and register on demand.</p>
        {/if}

        <section class="hygiene-section" aria-label="Script Hygiene">
          <div class="hygiene-head">
            <h3>Script Hygiene</h3>
            {#if store.issues.length > 0}
              <span class="badge">{store.issues.length}</span>
            {:else}
              <span class="quiet-label">No script issues</span>
            {/if}
          </div>

          {#if store.issues.length > 0}
            {#each store.issues as issue, idx (issue.start + ':' + issue.end + ':' + issue.kind + ':' + idx)}
              <article class="issue-card">
                <Button variant="plain" class="issue-jump" onclick={() => jumpToIssue(issue)}>
                  <span class="issue-top">
                    <strong class="issue-word" dir="auto">{issue.word || 'Selection'}</strong>
                    <span class="badge" class:danger={issue.severity === 'error'} class:warn={issue.severity === 'warning'}>
                      {issueKindLabel(issue)}
                    </span>
                  </span>
                  <span class="issue-msg" dir="auto">{issue.message}</span>
                </Button>
                <div class="issue-actions">
                  {#each (issue.fixes ?? []).slice(0, 3) as fix}
                    <Button variant="primary" class="pill-btn" onclick={() => applyIssueFix(issue, fix.text)}>
                      {fix.label}
                    </Button>
                  {/each}
                  {#if issue.word && store.containsThaana(issue.word)}
                    <Button variant="plain" class="pill-btn" onclick={() => void store.addCustomWord('personal', projectId, issue.word ?? '')}>
                      + Personal
                    </Button>
                    {#if projectId}
                      <Button variant="plain" class="pill-btn" onclick={() => void store.addCustomWord('vault', projectId, issue.word ?? '')}>
                        + Vault
                      </Button>
                    {/if}
                    <Button variant="plain" class="pill-btn" onclick={() => store.ignoreWord(issue.word ?? '')}>
                      Ignore
                    </Button>
                  {/if}
                </div>
              </article>
            {/each}
          {/if}
        </section>
      </div>
    </div>
  {:else if store.activeTab === 'lookup'}
    <div class="dict-pane" role="tabpanel" aria-label="Lookup">
      <div class="lookup-bar">
        <div class="search-box">
          <Search size={14} strokeWidth={1.8} />
          <Input
            type="search"
            bind:value={store.searchQuery}
            dir="auto"
            placeholder="Search Dhivehi or English…"
            aria-label="Search dictionary"
            oninput={() => { if (!store.searchQuery.trim()) store.clearLookupAI() }}
          />
        </div>
        <Button variant={store.lookupAIRunning ? 'secondary' : 'primary'} class="ask-ai-btn"
          disabled={!store.lookupAIRunning && (!store.searchQuery.trim() || !activeTarget.configured)}
          title={!activeTarget.configured
            ? 'Configure an AI provider to ask AI'
            : store.lookupAIRunning
              ? 'Stop AI lookup'
              : 'Explain this word with AI'}
          onclick={handleAskOrStopLookupAI}
        >
          {#if store.lookupAIRunning}
            <LoaderCircle size={13} strokeWidth={2} class="spin-icon" />
            <span>Stop</span>
          {:else}
            <Sparkles size={13} strokeWidth={1.9} />
            <span>Ask AI</span>
          {/if}
        </Button>
      </div>

      {#if store.lookupAIError}
        <p class="dict-error" role="alert">{store.lookupAIError}</p>
      {/if}

      <div class="scroll-list">
        {#if store.lookupAIResult}
          {@const aiRes = store.lookupAIResult}
          <article class="ai-dict-card">
            <header class="entry-head">
              <div class="ai-title-wrap">
                <strong class="entry-word" dir="auto">{aiRes.phrase || aiRes.word}</strong>
                {#if aiRes.root}
                  <span class="ai-root" dir="auto">← {aiRes.root}</span>
                {/if}
              </div>
              <div class="entry-badges">
                <span class="badge accent">AI</span>
                {#if aiRes.category}
                  <span class="badge" data-tone={categoryTone(aiRes.category)}>{formatCategory(aiRes.category)}</span>
                {/if}
                {#if aiRes.register}
                  <span class="badge">{aiRes.register}</span>
                {/if}
                {#if formatVerdict(aiRes.verdict)}
                  <span class="badge" class:success={aiRes.verdict === 'keep'}>{formatVerdict(aiRes.verdict)}</span>
                {/if}
              </div>
            </header>
            {#if aiRes.meaningDv}
              <p class="entry-dv" dir="rtl">{aiRes.meaningDv}</p>
            {/if}
            {#if aiRes.meaningEn}
              <p class="entry-en" dir="ltr">{aiRes.meaningEn}</p>
            {/if}
            {#if aiRes.note}
              <p class="ai-note" dir="auto">{aiRes.note}</p>
            {/if}
            {#if aiRes.example}
              <p class="ai-example" dir="auto">{aiRes.example}</p>
            {/if}
            {#if aiRes.alternatives?.length}
              <div class="ai-alts">
                {#each aiRes.alternatives.slice(0, 3) as alt, idx (alt.original + ':' + alt.replacement + ':' + idx)}
                  {@const rtlAlt = containsThaana(alt.original) || containsThaana(alt.replacement)}
                  <div class="ai-alt-row" dir={rtlAlt ? 'rtl' : 'ltr'}>
                    <span class="alt-orig" dir="auto">{alt.original}</span>
                    <span class="diff-arrow" dir="ltr" aria-hidden="true">{rtlAlt ? '←' : '→'}</span>
                    <strong class="alt-repl" dir="auto">{alt.replacement}</strong>
                  </div>
                {/each}
              </div>
            {/if}
            <footer class="entry-actions">
              {#if projectId}
                <Button variant="primary" class="pill-btn" onclick={() => void saveAIResult(aiRes, 'vault')}>
                  {#if savedAIKey === `vault:${aiRes.phrase || aiRes.word}`}
                    <Check size={12} strokeWidth={2} />Saved
                  {:else}
                    + Vault
                  {/if}
                </Button>
              {/if}
              <Button variant="plain" class="pill-btn" onclick={() => void saveAIResult(aiRes, 'personal')}>
                {#if savedAIKey === `personal:${aiRes.phrase || aiRes.word}`}
                  <Check size={12} strokeWidth={2} />Saved
                {:else}
                  + Personal
                {/if}
              </Button>
              <Button variant="ghost" size="xs" aria-label="Copy AI result" onclick={() => void copyAIResult(aiRes)}>
                <CopyLabel size={12} copied={copiedKey === 'ai:' + (aiRes.phrase || aiRes.word)} />
              </Button>
            </footer>
          </article>
        {/if}

        {#if !store.dictionaryReady && !store.searchQuery.trim() && !store.lookupAIResult}
          <div class="empty-card">
            <BookOpen size={20} strokeWidth={1.7} />
            <p class="empty-title">Radheef offline dictionary</p>
            <p class="empty-copy">Install the offline Radheef pack (~29.8k entries, 14.6 MB) for instant Dhivehi definitions, or use Ask AI above.</p>
            {#if radheefProgress}
              <div class="progress-wrap">
                <div class="progress-bar"><div class="progress-fill" style:width={`${radheefProgress.percent}%`}></div></div>
                <span class="progress-label">{radheefProgress.percent}%</span>
              </div>
            {:else}
              <Button variant="primary" size="sm" disabled={store.busy} onclick={() => void store.downloadRadheef()}>
                <Download size={14} strokeWidth={1.8} />Install Radheef
              </Button>
            {/if}
          </div>
        {:else if searching && !results.length}
          <p class="muted-note">Searching offline Radheef…</p>
        {:else if store.searchQuery.trim() && !results.length && !store.lookupAIResult && !store.lookupAIRunning}
          <div class="empty-card">
            <p class="empty-copy">No offline entries found for “{store.searchQuery.trim()}”.</p>
            <Button variant="primary" size="sm"
              disabled={!activeTarget.configured}
              onclick={handleAskOrStopLookupAI}
            >
              <Sparkles size={13} strokeWidth={1.9} />Ask AI
            </Button>
          </div>
        {:else if !store.searchQuery.trim() && !store.lookupAIResult}
          <p class="muted-note">Type a Dhivehi or English word for offline Radheef definitions, or click Ask AI.</p>
        {:else if results.length > 0}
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
                <Button variant="ghost" size="xs" aria-label="Copy dictionary entry" onclick={() => void copyEntry(entry, idx)}>
                  <CopyLabel size={12} copied={copiedKey === `${entry.word}:${idx}`} />
                </Button>
                {#if editableTextDoc && editorBridge.current?.getSelection()}
                  <Button variant="ghost" size="xs" onclick={() => void insertWord(entry.word)}>
                    Insert
                  </Button>
                {/if}
              </footer>
            </article>
          {/each}
        {/if}
      </div>
    </div>
  {:else}
    <div class="dict-pane scroll-pane" role="tabpanel" aria-label="Manage">
      <section class="manage-section">
        <h3>Checks &amp; Hover</h3>
        <label class="toggle-row">
          <Checkbox checked={store.prefs.lintOrthography} onchange={e => store.setPref('lintOrthography', e.currentTarget.checked)} />
          <span>Thaana orthography linter</span>
        </label>
        <label class="toggle-row">
          <Checkbox checked={store.prefs.highlightUnknownWords} onchange={e => store.setPref('highlightUnknownWords', e.currentTarget.checked)} />
          <span class="toggle-text">
            <span>Strict unknown-word underlines</span>
            <small>Opt-in · flags words absent from offline Radheef</small>
          </span>
        </label>
        <label class="toggle-row">
          <Checkbox checked={store.prefs.checkPunctuation} onchange={e => store.setPref('checkPunctuation', e.currentTarget.checked)} />
          <span>Punctuation &amp; bidi hints</span>
        </label>
        <label class="toggle-row">
          <Checkbox checked={store.prefs.hoverLookup} onchange={e => store.setPref('hoverLookup', e.currentTarget.checked)} />
          <span class="toggle-text">
            <span>Hover dictionary</span>
            <small>Hold {hoverHotkey} while hovering a word</small>
          </span>
        </label>
        <label class="toggle-row">
          <Checkbox checked={store.prefs.checkAIOutput} onchange={e => store.setPref('checkAIOutput', e.currentTarget.checked)} />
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
              <Button variant={!store.status?.radheef?.installed ? 'primary' : 'secondary'} size="sm" disabled={store.busy}
                onclick={() => void store.downloadRadheef()}>
                {store.status?.radheef?.installed ? 'Re-install' : 'Install'}
              </Button>
              {#if store.status?.radheef?.installed}
                <Button variant="ghost" size="sm" disabled={store.busy} onclick={() => void store.deleteDataset('radheef')}>
                  Remove
                </Button>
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
              <Button size="sm" disabled={store.busy} onclick={() => void store.downloadWiktionary()}>
                {store.status?.wiktionary?.installed ? 'Re-install' : 'Install'}
              </Button>
              {#if store.status?.wiktionary?.installed}
                <Button variant="ghost" size="sm" disabled={store.busy} onclick={() => void store.deleteDataset('wiktionary')}>
                  Remove
                </Button>
              {/if}
            </div>
          {/if}
        </div>

        <Button size="sm" class="import-btn" disabled={store.busy} onclick={() => void store.pickAndImportPack()}>
          <Upload size={13} strokeWidth={1.8} />Import Pack
        </Button>
      </section>

      <section class="manage-section">
        <div class="section-head">
          <h3>Custom Words</h3>
          <div class="scope-switch" role="group" aria-label="Custom dictionary scope">
            <Button variant="plain" class={{ active: customScope === 'personal' }} onclick={() => { customScope = 'personal' }}>
              Personal
            </Button>
            {#if projectId}
              <Button variant="plain" class={{ active: customScope === 'vault' }} onclick={() => { customScope = 'vault' }}>
                Vault
              </Button>
            {/if}
          </div>
        </div>

        <form class="add-word-form" onsubmit={addCustom}>
          <Input type="text" bind:value={newWord} dir="auto" placeholder="Word (e.g. އެޑްޒެޓް)" aria-label="Custom word" />
          <Input type="text" bind:value={newNote} dir="auto" placeholder="Definition or note (optional)" aria-label="Definition or note" />
          <Button variant="primary" size="sm" type="submit" disabled={!newWord.trim() || addingWord}>
            <Plus size={13} strokeWidth={2} />Add
          </Button>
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
                <Button variant="ghost" size="xs" class="icon-only"
                  aria-label={'Remove ' + item.word}
                  title="Remove"
                  onclick={() => void removeCustom(customScope === 'vault' && projectId ? 'vault' : 'personal', item.word)}
                >
                  <Trash2 size={13} strokeWidth={1.8} />
                </Button>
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
  .dict-tabs :global(button) {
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
  .dict-tabs :global(button.active) {
    background: var(--paper);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }
  .tab-count {
    font-size: var(--fs-11);
    padding: 0 5px;
    border-radius: var(--r-full);
    background: var(--surface);
    color: var(--ink);
  }

  .dict-error {
    margin: 0;
    padding: 6px 8px;
    border-radius: var(--r-control);
    background: var(--danger-tint);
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

  .review-bar {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 9px 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--surface);
  }
  .review-bar-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .model-pill {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-inline-size: 0;
    padding: 3px 8px;
    border-radius: var(--r-full);
    background: var(--pill);
    color: var(--ink);
    font-size: var(--fs-11);
    font-weight: 500;
  }
  .model-pill.muted {
    color: var(--muted);
  }
  .model-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dict-panel :global(.review-cta) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    min-block-size: 28px;
    padding: 4px 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--pill);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    cursor: pointer;
    outline: none;
  }
  .dict-panel :global(.review-cta.primary) {
    background: var(--primary, var(--accent-solid));
    border-color: var(--primary, var(--accent-solid));
    color: var(--on-accent);
  }
  .dict-panel :global(.review-cta:disabled) {
    opacity: 0.45;
    cursor: default;
  }
  .focus-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
  .dict-panel :global(.focus-chip) {
    min-block-size: 24px;
    padding: 2px 9px;
    border: 1px solid var(--line);
    border-radius: var(--r-full);
    background: var(--paper);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
    cursor: pointer;
    outline: none;
  }
  .dict-panel :global(.focus-chip.active) {
    background: var(--accent-tint);
    border-color: var(--accent);
    color: var(--accent);
  }
  .review-hint {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-11);
    line-height: 1.4;
  }

  .review-summary-card {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--paper);
  }
  .review-summary-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 6px;
  }
  .summary-badges {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    min-inline-size: 0;
  }
  .dict-panel :global(.clear-btn) {
    flex: none;
  }
  .review-summary-text {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
    user-select: text;
  }

  .finding-card {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 7px;
    padding: 9px 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--surface);
  }
  .dict-panel :global(.finding-jump) {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: 5px;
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
  .finding-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }
  .finding-diff {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 6px;
    padding: 5px 8px;
    border-radius: var(--r-control);
    background: var(--paper);
    font-size: var(--fs-13);
    line-height: 1.5;
    user-select: text;
  }
  .finding-diff del {
    color: var(--muted);
    text-decoration: line-through;
  }
  .finding-diff ins {
    color: var(--ink);
    font-weight: 600;
    text-decoration: none;
    background: var(--accent-tint);
    padding: 0 4px;
    border-radius: var(--r-paper);
  }
  .diff-arrow {
    color: var(--quiet);
    font-size: var(--fs-12);
  }
  .finding-reason {
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
    user-select: text;
  }
  .finding-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }

  .hygiene-section {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 7px;
    padding-block-start: 8px;
    border-block-start: 1px solid var(--line);
  }
  .hygiene-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .hygiene-head h3 {
    margin: 0;
    font-size: var(--fs-11);
    font-weight: 600;
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.03em;
  }
  .quiet-label {
    font-size: var(--fs-11);
    color: var(--quiet);
  }

  .lookup-bar {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: none;
  }
  .search-box {
    flex: 1;
    min-inline-size: 0;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 9px;
    min-block-size: 32px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--muted);
  }
  .search-box:focus-within {
    border-color: var(--muted);
  }
  .search-box :global(input) {
    flex: 1;
    min-inline-size: 0;
    border: 0;
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    outline: none;
  }
  .dict-panel :global(.ask-ai-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    min-block-size: 32px;
    padding: 0 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--pill);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    cursor: pointer;
    outline: none;
  }
  .dict-panel :global(.ask-ai-btn.primary) {
    background: var(--primary, var(--accent-solid));
    border-color: var(--primary, var(--accent-solid));
    color: var(--on-accent);
  }
  .dict-panel :global(.ask-ai-btn:disabled) {
    opacity: 0.45;
    cursor: default;
  }

  .dict-panel :global(.spin-icon) {
    animation: dict-spin 1s linear infinite;
  }
  @keyframes dict-spin {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    .dict-panel :global(.spin-icon) { animation: none; }
  }

  .empty-card {
    flex: none;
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
    padding: 6px 4px;
    color: var(--quiet);
    font-size: var(--fs-12);
  }

  .entry-card,
  .ai-dict-card,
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
  .ai-dict-card {
    background: var(--paper);
    border-color: color-mix(in srgb, var(--accent) 30%, var(--line));
  }
  .entry-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
  }
  .ai-title-wrap {
    display: flex;
    align-items: baseline;
    gap: 6px;
    flex-wrap: wrap;
    min-inline-size: 0;
  }
  .ai-root {
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .entry-word {
    font-size: var(--fs-15);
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
    border-radius: var(--r-full);
    background: var(--pill);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
  }
  .badge.accent,
  .badge[data-tone='accent'] {
    color: var(--accent);
    background: var(--accent-tint);
  }
  .badge.success {
    color: var(--success);
    background: var(--success-tint);
  }
  .badge.danger,
  .badge[data-tone='danger'] {
    color: var(--danger);
    background: var(--danger-tint);
  }
  .badge.warn,
  .badge[data-tone='warn'] {
    color: var(--warning);
    background: var(--warning-tint);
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
  .ai-note {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
    user-select: text;
  }
  .ai-example {
    margin: 0;
    padding: 4px 8px;
    border-radius: var(--r-chip);
    background: var(--hover);
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.5;
    user-select: text;
  }
  .ai-alts {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .ai-alt-row {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 5px;
    padding: 4px 7px;
    border-radius: var(--r-control);
    background: var(--surface);
    font-size: var(--fs-12);
    user-select: text;
  }
  .alt-orig {
    color: var(--muted);
  }
  .alt-repl {
    color: var(--ink);
  }
  .entry-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    justify-content: flex-end;
    align-items: center;
  }

  .dict-panel :global(.issue-jump) {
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
  .dict-panel :global(.pill-btn) {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    min-block-size: 24px;
    padding: 2px 8px;
    border: 1px solid var(--line);
    border-radius: var(--r-full);
    background: var(--pill);
    color: var(--ink);
    font-size: var(--fs-11);
    font-weight: 500;
    cursor: pointer;
    outline: none;
  }
  .dict-panel :global(.pill-btn.primary) {
    background: var(--primary, var(--accent-solid));
    border-color: var(--primary, var(--accent-solid));
    color: var(--on-accent);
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
    align-items: flex-start;
    gap: 8px;
    font-size: var(--fs-13);
    cursor: pointer;
  }
  .toggle-row :global(input) {
    margin-block-start: 3px;
  }
  .toggle-text {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .toggle-text small {
    color: var(--muted);
    font-size: var(--fs-11);
    line-height: 1.35;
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
    font-size: var(--fs-11);
  }
  .dataset-actions {
    display: flex;
    gap: 6px;
  }
  .dataset-actions :global(button:not(.primary):not(.ghost)),
  .dict-panel :global(.import-btn) {
    background: var(--pill);
    border: 1px solid var(--line);
  }
  .dict-panel :global(.import-btn) {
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
    border-radius: var(--r-full);
    background: var(--pill);
    overflow: hidden;
  }
  .progress-fill {
    block-size: 100%;
    background: var(--accent);
    transition: width 120ms ease;
  }
  .progress-label {
    font-size: var(--fs-11);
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
  .scope-switch :global(button) {
    min-block-size: 22px;
    padding: 2px 7px;
    border: 0;
    border-radius: calc(var(--r-control) - 2px);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-11);
    cursor: pointer;
    outline: none;
  }
  .scope-switch :global(button.active) {
    background: var(--paper);
    color: var(--ink);
  }

  .add-word-form {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .add-word-form :global(input) {
    min-block-size: 30px;
    padding: 4px 8px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--ink);
    font-size: var(--fs-12);
    outline: none;
  }
  .add-word-form :global(input:focus) {
    border-color: var(--muted);
  }
  .add-word-form :global(button) {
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
    font-size: var(--fs-11);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
</style>
