<script lang="ts">
  import MarkdownContent from '../MarkdownContent.svelte'
  import { megabytes, offered, phaseOf, progressText } from './state'
  import type { Updates } from './store.svelte'

  let { updates }: { updates: Updates } = $props()
  const status = $derived(updates.status)
  const release = $derived(status?.lastCheck)
</script>

{#if status && release && offered(status)}
  <section class="release" aria-label="Release">
    <h4 dir="auto">{release.releaseName || 'Edzet ' + release.latestVersion}</h4>
    <p class="meta">
      v{release.latestVersion}{#if release.publishedAt} · {new Date(release.publishedAt).toLocaleDateString('en')}{/if}{#if release.assetSize} · {megabytes(release.assetSize)}{/if}
    </p>
    {#if phaseOf(status) === 'downloading'}
      <div class="download">
        <progress max="100" value={status.progress.percent} aria-label="Download progress"></progress>
        <span>{progressText(status)}</span>
      </div>
    {:else if phaseOf(status) === 'verifying'}
      <div class="download"><progress aria-label="Verifying"></progress></div>
    {/if}
    {#if release.releaseNotes}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (keyboard users scroll long notes) -->
      <div class="notes" role="region" aria-label="Release notes" tabindex="0">
        <MarkdownContent text={release.releaseNotes} />
      </div>
    {/if}
  </section>
{/if}

<style>
  .release { display: grid; gap: 8px; min-inline-size: 0; }
  h4 { font-size: var(--fs-control); font-weight: 600; }
  .meta { color: var(--muted); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .download { display: flex; align-items: center; gap: 10px; color: var(--muted); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  progress { flex: 1; min-inline-size: 0; block-size: 6px; accent-color: var(--accent-solid); }
  .notes {
    max-block-size: 220px;
    overflow: auto;
    padding: 10px 14px;
    border-radius: var(--r-control);
    background: var(--surface);
    font-size: var(--fs-13);
    overflow-wrap: anywhere;
    user-select: text;
  }
  .notes :global(:is(h1, h2, h3)) { font-size: var(--fs-control); }
</style>
