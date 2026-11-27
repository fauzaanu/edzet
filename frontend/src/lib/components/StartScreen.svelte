<script lang="ts">
  import { ChartNoAxesColumnIncreasing, FileText, FileUp, FolderOpen, Settings2 } from '@lucide/svelte'
  import { i18n, t } from '../i18n.svelte'
  import { providers } from '../ai/providers'
  import { assistant } from '../stores/assistant.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { stripMarkdownPreview } from '../markdown'
  import StarterCards from './StarterCards.svelte'

  let { onsetup, oncreated, onusage, onimport }: { onsetup: () => void; oncreated: () => void; onusage: () => void; onimport: () => void } = $props()
  const recent = $derived([...studio.documents].sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt)).slice(0, 3))
  const date = $derived(new Intl.DateTimeFormat(i18n.language, { month: 'short', day: 'numeric' }))
  const activeProvider = $derived(providers.find(provider => provider.id === assistant.defaultProvider))
  const activeModel = $derived(activeProvider ? assistant.selectedModel(activeProvider.id) || t('defaultModel') : '')
</script>

<div class="start-screen" data-import-zone>
  <div class="start-content">
    {#if studio.loading}
      <p role="status">{t('openingWorkspace')}</p>
    {:else}
      {#if recent.length}
        <section>
          <h2>{t('continueWriting')}</h2>
          <div class="recent-grid">
            {#each recent as item (item.id)}
              {@const preview = stripMarkdownPreview(item.body, 400)}
              <button type="button" class="recent-card" disabled={studio.switching}
                onclick={() => void studio.selectDocument(item.id)}>
                <FileText size={20} strokeWidth={1.65} />
                <strong dir="auto">{item.title || t('untitled')}</strong>
                {#if preview}<span dir="auto">{preview}</span>{/if}
                {#if Number.isFinite(Date.parse(item.updatedAt))}
                  <time datetime={item.updatedAt}>{date.format(new Date(item.updatedAt))}</time>
                {/if}
              </button>
            {/each}
          </div>
        </section>
      {/if}
      <section>
        <div class="start-heading">
          <h2>{t('startDocument')}</h2>
          <button type="button" disabled={studio.switching || !studio.folder} onclick={onimport}>
            <FileUp size={15} />{t('importDocument')}
          </button>
        </div>
        <StarterCards blank {oncreated} />
      </section>
    {/if}

    <div class="start-status">
      <div class="status-row" role="group" aria-label={t('aiSetup')}>
        {#each providers as item (item.id)}
          {@const status = t(!assistant.harnesses && !assistant.detectionError
            ? 'checking' : item.id === 'openrouter'
              ? assistant.available(item.id) ? 'configured' : 'notConfigured'
              : assistant.available(item.id) ? 'installed' : 'missing')}
          <span class="provider" title={status}>
            <span class="dot" class:ready={assistant.available(item.id)} aria-hidden="true"></span>
            <bdi>{item.label}{item.id === 'antigravity' ? ' (agy)' : ''}</bdi><span class="sr-only"> {status}</span>
            {#if activeProvider?.id === item.id}<bdi class="model" title={activeModel}>{activeModel}</bdi>{/if}
          </span>
        {/each}
        <button class="ghost usage-link" type="button" onclick={onusage}><ChartNoAxesColumnIncreasing size={15} />{t('aiUsage')}</button>
        <button class="ghost" type="button" onclick={onsetup}><Settings2 size={15} />{t('setup')}</button>
      </div>
      <div class="status-row">
        {#if studio.folder}<bdi class="folder-path" title={studio.folder.path}>{studio.folder.path}</bdi>{/if}
        <button class="ghost" type="button" disabled={studio.switching} onclick={() => void studio.openFolder()}>
          <FolderOpen size={15} />{t('openFolder')}
        </button>
      </div>
    </div>
  </div>
</div>

<style>
  .start-screen { container-type: inline-size; min-block-size: 100%; }
  .start-heading { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  .start-content {
    display: grid;
    gap: 32px;
    max-inline-size: 1120px;
    margin-inline: auto;
    padding: clamp(20px, 5cqi, 60px);
  }
  section { display: grid; gap: 12px; }
  h2 { font-size: 1.2rem; font-weight: 650; }
  .recent-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
  .recent-card {
    display: grid;
    align-content: start;
    justify-content: stretch;
    justify-items: start;
    gap: 6px;
    min-inline-size: 0;
    white-space: normal;
    padding: 14px;
    text-align: start;
    background: var(--glass);
    border: 1px solid var(--bezel);
    border-radius: 8px;
    box-shadow: var(--sheen);
  }
  .recent-card strong { overflow-wrap: anywhere; font-size: 1.02rem; }
  .recent-card span {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow-wrap: anywhere;
  }
  .recent-card span, time, .recent-card :global(svg) { color: var(--muted); }
  .recent-card span { font-size: .94rem; line-height: 1.65; }
  time { font-size: .875rem; }
  .start-status { background: var(--glass); border: 1px solid var(--bezel); border-radius: 8px; box-shadow: var(--sheen); }
  .status-row { display: flex; align-items: center; flex-wrap: wrap; gap: 5px 10px; padding: 5px 8px; }
  .status-row + .status-row { border-block-start: 1px solid var(--bezel); }
  .status-row button:first-of-type { margin-inline-start: auto; }
  .usage-link { white-space: nowrap; }
  .provider { display: inline-flex; align-items: center; min-inline-size: 0; gap: 5px; font-size: .8125rem; }
  .dot { flex: none; inline-size: 6px; block-size: 6px; border-radius: 50%; background: var(--field-line); }
  .dot.ready { background: light-dark(#27734f, #68bd92); }
  .model { max-inline-size: 135px; padding: 1px 5px; border-radius: 999px; background: var(--pill); }
  .model, .folder-path { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .folder-path { flex: 1 1 120px; min-inline-size: 0; color: var(--muted); font-size: .8125rem; }
  @container (max-width: 470px) { .recent-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>
