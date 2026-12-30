<script lang="ts">
  import { onMount } from 'svelte'
  import { PanelHeader } from '$lib/ui'
  import HistoryOptions from '$lib/popovers/HistoryOptions.svelte'
  import { editor } from '$lib/stores/editor.svelte'
  import { RevisionKind, RevisionSource, type RevisionSummary } from '$lib/api/workspace'

  let version = 0
  let preview = $state('')
  function revision(label: string, minutes = 0, ai = false): RevisionSummary {
    version++
    return {
      id: String(version), documentId: 'survey', version, label,
      createdAt: new Date(Date.now() - minutes * 60_000).toISOString(),
      source: ai ? RevisionSource.RevisionAI : RevisionSource.RevisionUser,
      kind: ai ? RevisionKind.RevisionKindAIBefore : RevisionKind.RevisionKindManual,
      ...(ai && { runId: 'run-' + version, model: 'GPT-5', harness: 'codex', summary: label, tools: ['read', 'edit'] }),
    }
  }
  let items = $state([revision('Morning survey', 60), revision('Dhivehi translation', 26, true),
    revision('Checked references', 12, true), revision('Revised opening')].reverse())

  // HistoryOptions supports preloaded rows but sends its two mutations through the editor.
  onMount(() => {
    const { snapshot, restore } = editor
    editor.snapshot = async label => {
      items.unshift(revision(label || 'Untitled snapshot'))
      return true
    }
    editor.restore = async id => {
      const item = items.find(row => row.id === id)
      if (item) items.unshift(revision('Restored · ' + item.label))
      return !!item
    }
    return () => Object.assign(editor, { snapshot, restore })
  })
</script>

<PanelHeader title="History" />
<div class="history">
  <HistoryOptions {items} onpreview={item => preview = item.label} onpreviewturn={turn => preview = turn.summary ?? 'AI edit'} />
  {#if preview}<p role="status">Preview · {preview}</p>{/if}
</div>

<style>
  .history { padding: var(--ui-spacing); }
  .history :global(.history-panel) { max-block-size: 28rem; }
  p { padding: var(--ui-spacing); color: var(--accent); }
</style>
