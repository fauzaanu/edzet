<script lang="ts">
  import { onDestroy, tick, untrack } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { Clipboard } from '../core/runtime'
  import { studio } from '../stores/workspace.svelte'
  import { Button } from '../ui'
  import { getCanvas, type CanvasDocumentData } from './api'
  import CanvasExportModal from './CanvasExportModal.svelte'
  import type { ExportBoard, ExportMessage } from './detachedExport'
  import { captureCanvasSnapshot } from './exportSnapshot'

  let { board, channel, onclose, onexported }: {
    board: ExportBoard
    channel: BroadcastChannel
    onclose: () => void
    onexported: (file: { path: string; filename: string }) => void
  } = $props()

  let doc = $state.raw<CanvasDocumentData>()
  let error = $state('')
  let copying = $state(false)
  let copyNotice = $state('')
  let seq = 0
  let closed = false
  const selection = $derived(new Set(board.selection))

  async function refresh() {
    const id = board.id
    const current = ++seq
    error = ''
    try {
      const latest = await getCanvas(id)
      if (current === seq && id === board.id) doc = latest
    } catch (cause) {
      if (current === seq) error = errorMessage(cause)
    }
  }

  $effect(() => {
    const version = board.version
    if (board.ready && version !== untrack(() => doc?.version)) untrack(() => void refresh())
  })

  onDestroy(() => {
    closed = true
    ++seq
  })

  async function prepare() {
    const request = crypto.randomUUID()
    const id = board.id
    const saved = await new Promise<ExportBoard | null>(resolve => {
      function finish(result: ExportBoard | null) {
        clearTimeout(timer)
        channel.removeEventListener('message', receive)
        resolve(result)
      }
      function receive({ data }: MessageEvent<ExportMessage>) {
        if (data.type === 'saved' && data.request === request) finish(data.board)
      }
      const timer = setTimeout(() => finish(null), 15000)
      channel.addEventListener('message', receive)
      channel.postMessage({ type: 'flush', id, request })
    })
    if (closed || !saved || saved.id !== id || !saved.ready || !board.ready || board.id !== id) return false
    if (doc?.version !== saved.version) await refresh()
    await tick()
    return !closed && board.ready && board.id === id && doc?.version === saved.version && !error
  }

  async function copyPNG() {
    copying = true
    copyNotice = ''
    try {
      if (!await prepare() || !doc) throw new Error('Save the board before copying.')
      const ids = selection
      const snapshot = await captureCanvasSnapshot({
        scene: doc.scene, canvasId: doc.id, vaultPath: studio.folder?.path, mediaVersion: studio.mediaRevision,
        theme: board.theme, scope: ids.size ? 'selection' : 'all', selectedIds: ids, format: 'png',
      })
      await Clipboard.SetImage(snapshot.dataUrl)
      copyNotice = ids.size ? `Copied ${ids.size} object${ids.size === 1 ? '' : 's'} as PNG` : 'Copied board as PNG'
    } catch (cause) {
      copyNotice = errorMessage(cause)
    } finally {
      copying = false
    }
  }
</script>

{#if !board.ready}
  <p role="status">Waiting for the board to be ready in the main window.</p>
{:else if error}
  <p role="alert">{error}</p>
  <Button size="sm" onclick={refresh}>Reload</Button>
{:else if doc}
  <CanvasExportModal docked documentId={doc.id} title={doc.title} scene={doc.scene}
    vaultPath={studio.folder?.path} mediaVersion={studio.mediaRevision}
    selectedIds={selection} theme={board.theme} {prepare} {onclose} {onexported}
    oncopypng={copyPNG} {copying} {copyNotice} />
{:else}
  <p role="status">Loading Canvas export…</p>
{/if}
