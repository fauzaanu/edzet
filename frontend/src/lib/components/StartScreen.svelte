<script lang="ts">
  import { FileText, FileUp, FolderOpen, LayoutGrid, Trash2 } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import type { Document } from '../api/workspace'
  import { writing } from '../api/writing'
  import { contextMenu } from '../stores/contextMenu.svelte'
  import Modal from './Modal.svelte'
  import { t } from '../i18n.svelte'
  import { providers, type HarnessId } from '../ai/providers'
  import { ai, type HarnessUsage, type QuotaWindow } from '../api/ai'
  import { bindingQuota, clampPercent, periodName, untilReset } from '../ai/quota'
  import { assistant } from '../stores/assistant.svelte'
  import { layout } from '../stores/layout.svelte'
  import { studio } from '../stores/workspace.svelte'
  import Popover from './Popover.svelte'
  import PaperThumbnail from './PaperThumbnail.svelte'
  import ProviderIcon from './ProviderIcon.svelte'
  import StarterCards from './StarterCards.svelte'
  import { lazy } from '../lazy.svelte'

  let { onopenSetup, oncreated, onimport, ontemplates }: {
    onopenSetup: (harnessId?: string) => void
    oncreated: () => void
    onimport: () => void
    /** Opens the app-level Templates dialog. Without it, Home opens its own. */
    ontemplates?: () => void
  } = $props()

  // UI chrome is English-only (lang="en"), so dates and counts use English formats.
  const locale = 'en'
  const number = new Intl.NumberFormat(locale)
  const percent = new Intl.NumberFormat(locale, { style: 'percent' })
  const shortDate = new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric' })
  const longDate = new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric', year: 'numeric' })
  const fullDate = new Intl.DateTimeFormat(locale, { dateStyle: 'long', timeStyle: 'short' })

  // One row of recent pages: as many as fit at a steady thumbnail width.
  let contentWidth = $state(0)
  const columns = $derived(Math.min(8, Math.max(2, Math.floor((contentWidth - 20) / 260) || 3)))
  const recent = $derived([...studio.documents].sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt)).slice(0, columns))
  const folderNames = $derived(new Map(studio.folders.map(folder => [folder.id, folder.name])))
  const checking = $derived(!assistant.harnesses && !assistant.detectionError)
  const vaultName = $derived(studio.folder?.name || studio.project?.name || '')
  const count = $derived(studio.documents.length)

  let now = $state(Date.now())
  let usage = $state<HarnessUsage[]>()
  let deleting = $state<Document | null>(null)
  let busy = $state(false)
  let deleteError = $state('')
  let templatesOpen = $state(false)

  const greeting = $derived.by(() => {
    const hour = new Date(now).getHours()
    return hour < 5 ? 'Good evening' : hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening'
  })

  // Keeps "Edited 5 min ago" and the greeting current while Home stays open.
  $effect(() => {
    const timer = setInterval(() => { now = Date.now() }, 60_000)
    return () => clearInterval(timer)
  })

  function edited(value: string) {
    const time = Date.parse(value)
    if (!Number.isFinite(time)) return ''
    const minutes = Math.max(0, Math.round((now - time) / 60_000))
    if (minutes < 1) return 'Edited just now'
    if (minutes < 60) return `Edited ${minutes} min ago`
    const hours = Math.round(minutes / 60)
    if (hours < 24) return `Edited ${hours}h ago`
    const days = Math.round(hours / 24)
    if (days === 1) return 'Edited yesterday'
    if (days < 7) return `Edited ${days} days ago`
    const date = new Date(time)
    return 'Edited ' + (date.getFullYear() === new Date(now).getFullYear() ? shortDate : longDate).format(date)
  }

  /** Splits a path so CSS can truncate the middle and keep the vault name visible. */
  const path = $derived.by(() => {
    const full = studio.folder?.path ?? ''
    const cut = Math.max(full.lastIndexOf('/'), full.lastIndexOf('\\'))
    return cut > 0 ? { head: full.slice(0, cut + 1), tail: full.slice(cut + 1) } : { head: '', tail: full }
  })

  const templates = lazy(() => import('../modals/Templates.svelte'))
  function openTemplates() {
    if (ontemplates) return ontemplates()
    templatesOpen = true
    void templates.load().catch(cause => { studio.error = errorMessage(cause) })
  }

  function cardMenu(event: MouseEvent, item: Document) {
    contextMenu.open(event, [
      { label: 'Open', icon: FileText, disabled: studio.switching, run: () => studio.selectDocument(item.id) },
      'divider',
      { label: t('delete'), icon: Trash2, danger: true, run: () => { deleteError = ''; deleting = item } },
    ])
  }

  async function confirmDelete() {
    const item = deleting
    if (!item || busy) return
    busy = true
    deleteError = ''
    try {
      await writing.DeleteDocument(item.id, item.version)
      await studio.refresh()
      deleting = null
    } catch (cause) {
      deleteError = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  $effect(() => {
    usage = undefined
    if (!assistant.harnesses?.some(harness => harness.available)) return
    let current = true
    void ai.GetUsage().then(result => {
      if (current) usage = result ?? []
    }, () => {
      if (current) usage = []
    })
    return () => { current = false }
  })

  function usageValue(window: QuotaWindow) {
    if (window.paused) return t('quotaPaused')
    const reset = untilReset(window.resetAt, now)
    return percent.format(clampPercent(window.leftPercent) / 100) + ' ' + t('quotaLeft') + (reset ? ' · ' + reset : '')
  }

  function usageEntry(item: typeof providers[number]) {
    return usage?.find(value => value.harness === item.token || value.harness === item.id)
  }

  type Readiness = { tone: 'ready' | 'busy' | 'full' | 'off'; summary: string }

  function readiness(item: typeof providers[number]): Readiness {
    const isAPI = item.id === 'openrouter'
    if (!assistant.available(item.id)) {
      if (checking) return { tone: 'off', summary: 'Checking…' }
      if (assistant.detectionError) return { tone: 'off', summary: 'Unavailable' }
      return { tone: 'off', summary: isAPI ? 'Not configured · Add API key' : 'Not installed · Click for setup' }
    }
    const entry = usageEntry(item)
    const window = entry && bindingQuota(entry)
    if (!entry) return { tone: 'ready', summary: 'Ready' }
    if (!window || window.paused) return { tone: 'ready', summary: 'Ready · quota ' + t('quotaUnavailable').toLowerCase() }
    const left = clampPercent(window.leftPercent)
    return { tone: left <= 0 ? 'full' : left <= 20 ? 'busy' : 'ready', summary: `${percent.format(left / 100)} of ${window.period} left` }
  }
</script>

{#snippet usageStat(window: QuotaWindow)}
  <div>
    <dt>{#if window.group}<bdi dir="auto">{window.group}</bdi> · {/if}{periodName(window.period)}</dt>
    <dd><bdi>{usageValue(window)}</bdi></dd>
  </div>
{/snippet}

{#snippet providerMark(id: HarnessId, tone: Readiness['tone'])}
  <span class="provider-mark" class:off={tone === 'off'}>
    <ProviderIcon provider={id} size={15} colored={tone !== 'off'} />
  </span>
{/snippet}

{#if deleting}
  <Modal title={t('deleteItem')} onclose={() => { if (!busy) deleting = null }}>
    <p><bdi>{deleting.title || t('untitled')}</bdi> · {t('confirmDelete')}</p>
    <div class="toolbar">
      <button disabled={busy} onclick={() => { deleting = null }}>{t('cancel')}</button>
      <button class="danger" disabled={busy} onclick={() => void confirmDelete()}><Trash2 size={15} strokeWidth={1.75} /> {t('delete')}</button>
    </div>
    {#if deleteError}<p role="alert" class="error">{deleteError}</p>{/if}
  </Modal>
{/if}

{#if templatesOpen}
  <Modal title={t('templates')} onclose={() => { templatesOpen = false }}>
    {#if templates.component}<templates.component oncreated={() => { templatesOpen = false; oncreated() }} />{/if}
  </Modal>
{/if}

<div class="start-screen" class:comfortable={layout.comfortable} data-import-zone>
  <div class="start-content" bind:clientWidth={contentWidth}>
    {#if studio.loading}
      <p class="loading" role="status">{t('openingWorkspace')}</p>
    {:else}
      <header class="greeting">
        <h1>{greeting}</h1>
        {#if vaultName}
          <p><bdi dir="auto">{vaultName}</bdi> · {number.format(count)} {count === 1 ? 'document' : 'documents'}</p>
        {/if}
      </header>

      {#if recent.length}
        <section aria-labelledby="home-recent">
          <div class="section-head">
            <h2 id="home-recent">{t('continueWriting')}</h2>
          </div>
          <div class="recent-grid" style:--columns={columns}>
            {#each recent as item (item.id)}
              {@const folder = item.folderId ? folderNames.get(item.folderId) : ''}
              {@const when = edited(item.updatedAt)}
              <button type="button" class="doc-card" disabled={studio.switching}
                title={Number.isFinite(Date.parse(item.updatedAt)) ? 'Last edited ' + fullDate.format(new Date(item.updatedAt)) : undefined}
                onclick={() => void studio.selectDocument(item.id)} oncontextmenu={event => cardMenu(event, item)}>
                <PaperThumbnail body={item.body} title={item.title} ratio="4 / 3" fontSize={7.5} />
                <span class="doc-text">
                  <span class="doc-title" dir="auto">{item.title || t('untitled')}</span>
                  <span class="doc-meta">
                    {#if folder}<bdi dir="auto">{folder}</bdi><span class="sep" aria-hidden="true">·</span>{/if}
                    {#if when}<time datetime={item.updatedAt}>{when}</time>{/if}
                  </span>
                </span>
              </button>
            {/each}
          </div>
        </section>
      {/if}

      <section aria-labelledby="home-start">
        <div class="section-head">
          <h2 id="home-start">{t('startDocument')}</h2>
          <div class="section-actions">
            <button type="button" class="ghost sm" disabled={studio.switching || !studio.folder} onclick={onimport}
              title="Import Markdown, Word, HTML or text files">
              <FileUp size={14} strokeWidth={1.75} />{t('importDocument')}
            </button>
            <button type="button" class="ghost sm" disabled={!studio.project} onclick={openTemplates}
              title="See all templates">
              <LayoutGrid size={14} strokeWidth={1.75} />{t('templates')}
            </button>
          </div>
        </div>
        <StarterCards blank layout="row" {oncreated} />
      </section>
    {/if}

    <footer class="home-footer">
      <div class="vault">
        {#if studio.folder}
          <span class="vault-path" dir="ltr" title={studio.folder.path}>
            <span class="path-head">{path.head}</span><span class="path-tail">{path.tail}</span>
          </span>
        {/if}
        <button class="ghost sm" type="button" disabled={studio.switching} onclick={() => void studio.openFolder()}
          title="Open another vault folder">
          <FolderOpen size={14} strokeWidth={1.75} />{t('openFolder')}
        </button>
      </div>

      <div class="providers" role="group" aria-label={t('aiUsage')}>
        {#each providers as item (item.id)}
          {@const state = readiness(item)}
          {@const tip = item.label + ' · ' + state.summary}
          {@const entry = usageEntry(item)}
          {#if assistant.available(item.id)}
            {@const isAPI = item.id === 'openrouter'}
            <Popover label={tip} title={tip} triggerClass="provider ghost sm icon" width="17rem">
              {#snippet trigger()}{@render providerMark(item.id, state.tone)}{/snippet}
              {#snippet children(close)}
                <div class="provider-details">
                  <strong>{item.label}</strong>
                  {#if entry}
                    <dl>
                      {#if entry.plan}
                        <div><dt>{t('plan')}</dt><dd><bdi>{entry.plan === 'Local CLI' ? t('localCLI') : entry.plan}</bdi></dd></div>
                      {/if}
                      {#each entry.quota ?? [] as window ((window.group ?? '') + window.period)}{@render usageStat(window)}{:else}
                        <div><dt>{t('quotaTitle')}</dt><dd title={entry.unavailable}>{t('quotaUnavailable')}</dd></div>
                      {/each}
                    </dl>
                  {:else}
                    <small role="status">{usage ? 'Ready' : t('checking')}</small>
                  {/if}
                  <button class="ghost sm" type="button" onclick={() => { close(); onopenSetup(item.id) }}>
                    {t(isAPI ? 'apiKey' : 'defaultModelSetting')}
                  </button>
                </div>
              {/snippet}
            </Popover>
          {:else}
            <button class="provider ghost sm icon" type="button" title={tip} aria-label={tip}
              disabled={checking} onclick={() => onopenSetup(item.id)}>
              {@render providerMark(item.id, state.tone)}
            </button>
          {/if}
        {/each}
      </div>
    </footer>
  </div>
</div>

<style>
  .start-screen {
    container-type: inline-size;
    flex: 1 0 auto;
    display: flex;
    min-block-size: 100%;
    background: var(--frame);
  }
  .start-content {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 40px;
    inline-size: 100%;
    padding: 32px clamp(20px, 3cqi, 32px) 20px;
  }
  /* Comfortable view: the same page in a centred column. */
  .comfortable .start-content { max-inline-size: 920px; margin-inline: auto; padding-block-start: 48px; }
  .loading { margin: 0; color: var(--muted); font-size: var(--fs-13); }

  .greeting { display: grid; gap: 4px; margin-block-end: -8px; }
  .greeting h1 {
    margin: 0;
    color: var(--ink);
    font-size: var(--fs-22);
    font-weight: 600;
    letter-spacing: -.015em;
    line-height: 1.25;
  }
  .greeting p {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-13);
    font-variant-numeric: tabular-nums;
  }

  section { display: grid; gap: 14px; min-inline-size: 0; }
  .section-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-block-size: 28px;
  }
  h2 { margin: 0; color: var(--ink); font-size: var(--fs-15); font-weight: 600; letter-spacing: -.01em; }
  .section-actions { display: flex; align-items: center; gap: 4px; margin-inline-end: -8px; }
  .section-actions button { color: var(--muted); }
  .section-actions button:hover:not(:disabled) { color: var(--ink); }

  /* Continue writing: real miniature pages. */
  .recent-grid { display: grid; grid-template-columns: repeat(var(--columns, 3), minmax(0, 1fr)); gap: 24px 20px; }
  .doc-card {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    inline-size: 100%;
    gap: 12px;
    justify-items: stretch;
    align-content: start;
    min-block-size: 0;
    min-inline-size: 0;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    white-space: normal;
    text-align: start;
    font-weight: 400;
  }
  .doc-card:hover:not(:disabled), .doc-card:active:not(:disabled) { background: transparent; }
  .doc-card:hover:not(:disabled) :global(.paper-thumbnail) { transform: translateY(-2px); box-shadow: var(--raise-popover); }
  .doc-card:focus-visible { outline: none; }
  .doc-card:focus-visible :global(.paper-thumbnail) { outline: 2px solid var(--focus-ring); outline-offset: 3px; }
  .doc-card:disabled { color: inherit; }
  .doc-card:disabled :global(.paper-thumbnail) { opacity: .7; }
  .doc-text { display: grid; gap: 2px; min-inline-size: 0; padding-inline: 2px; }
  .doc-title {
    overflow: hidden;
    color: var(--ink);
    font-size: 14px;
    font-weight: 600;
    line-height: 1.35;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .doc-meta {
    display: flex;
    align-items: baseline;
    gap: 5px;
    min-inline-size: 0;
    overflow: hidden;
    color: var(--quiet);
    font-size: var(--fs-12);
    line-height: 1.35;
    white-space: nowrap;
  }
  .doc-meta bdi { overflow: hidden; text-overflow: ellipsis; min-inline-size: 0; }
  .doc-meta time { flex: none; font-variant-numeric: tabular-nums; }

  /* Quiet footer: vault on the left, AI readiness on the right. */
  .home-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    margin-block-start: auto;
    padding-block-start: 14px;
    border-block-start: 1px solid var(--line);
    color: var(--quiet);
    font-size: var(--fs-12);
  }
  .vault { display: flex; align-items: center; gap: 4px; min-inline-size: 0; }
  .vault-path { display: flex; min-inline-size: 0; overflow: hidden; white-space: nowrap; }
  .path-head { flex: 0 1 auto; min-inline-size: 1.5em; overflow: hidden; text-overflow: ellipsis; }
  .path-tail { flex: none; color: var(--muted); }
  .vault button { flex: none; color: var(--muted); font-size: var(--fs-12); }
  .vault button:hover:not(:disabled) { color: var(--ink); }
  .providers { display: flex; align-items: center; flex: none; gap: 2px; margin-inline-end: -4px; }
  .providers :global(.provider) { color: var(--muted); }
  /* Readiness reads from the logo itself: brand colour when ready, dimmed monochrome when not. */
  .provider-mark { display: inline-grid; place-items: center; }
  .provider-mark.off { opacity: .45; }
  .providers :global(.provider:disabled .provider-mark) { opacity: .6; }

  .provider-details { display: grid; gap: 8px; padding: 6px; font-size: var(--fs-13); }
  .provider-details strong { font-weight: 600; }
  .provider-details small { color: var(--muted); }
  .provider-details dl, .provider-details dd { margin: 0; }
  .provider-details dl { display: grid; gap: 6px; }
  .provider-details dl div { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
  .provider-details dt { color: var(--muted); }
  .provider-details dd { font-variant-numeric: tabular-nums; }
  .provider-details button { justify-self: start; margin-inline-start: -6px; }

  @container (max-width: 520px) {
    .home-footer { flex-wrap: wrap; }
  }
</style>
