<script>
  import { onDestroy } from 'svelte'
  import DetachedCanvasExport from '../src/lib/canvas/DetachedCanvasExport.svelte'
  import CanvasWorkspace from '../src/lib/canvas/CanvasWorkspace.svelte'
  import { studio } from '../src/lib/stores/workspace.svelte'
  import DocumentTree from '../src/lib/components/DocumentTree.svelte'
  import DockedFilePanel from '../src/lib/components/DockedFilePanel.svelte'
  import ToolPanelBody from '../src/lib/components/ToolPanelBody.svelte'
  import ContextMenu from '../src/lib/components/ContextMenu.svelte'
  import ExportToast from '../src/lib/components/ExportToast.svelte'
  import { Tooltip } from 'bits-ui'

  const fixture = new URLSearchParams(location.search).get('wave')
  let board = $state()
  let panel = $state(fixture === 'export' || fixture === 'vector')
  let docked = $state(fixture === 'docked')
  let exported = $state.raw(null)
  let theme = $state('light')

  const sender = new BroadcastChannel('canvas-test')
  const receiver = new BroadcastChannel('canvas-test')
  sender.onmessage = async ({ data }) => {
    if (data.type === 'flush') {
      const ok = await board.flush()
      sender.postMessage({ type: 'saved', request: data.request, board: ok ? board.exportState() : null })
    }
  }
  onDestroy(() => { sender.close(); receiver.close() })

  const scene = {
    version: 1, meta: { background: 'dots', gridSize: 24 },
    objects: [
      { id: 'frame', type: 'frame', title: 'Research plan', x: 52, y: 94, width: 550, height: 268 },
      { id: 'a', type: 'note', frameId: 'frame', text: '**Discovery**\n\nInterview readers\nReview feedback', x: 83, y: 159, width: 196, height: 144, style: { noteColor: 'yellow' } },
      { id: 'b', type: 'note', frameId: 'frame', text: '**Prototype**\n\nTest the new layout\nމަޝްރޫޢު', x: 374, y: 159, width: 196, height: 144, style: { noteColor: 'blue' } },
      { id: 'c', type: 'connector', x: 0, y: 0, width: 0, height: 0,
        from: { x: 279, y: 232, objectId: 'a', side: 'right' },
        to: { x: 374, y: 232, objectId: 'b', side: 'left' }, endArrow: 'arrow' },
    ],
  }
  if (fixture === 'vector') {
    const points = Array.from({ length: 90 }, (_, i) => [
      i * 7, 45 + 36 * Math.sin(i / 10) + 9 * Math.cos(i / 4), Math.sin(Math.PI * i / 89) ** 2,
    ])
    scene.objects = [
      { type: 'text', id: 'title', x: 54, y: 38, width: 600, height: 58,
        text: 'Reef survey', style: { fontFamily: 'serif', fontSize: 36 } },
      { type: 'text', id: 'thaana', x: 410, y: 46, width: 280, height: 70,
        text: 'ފަރުގެ ތަފްޞީލު', dir: 'rtl', style: { fontSize: 26 } },
      { type: 'card', cardKind: 'document', id: 'log', title: 'Field notes', docId: 'log',
        x: 70, y: 162, width: 258, height: 166, rotation: -9 },
      { type: 'connector', id: 'route', routing: 'curved', x: 0, y: 0, width: 0, height: 0,
        from: { objectId: 'log', side: 'right', x: 320, y: 220 },
        to: { objectId: 'reef', side: 'left', x: 460, y: 285 } },
      { type: 'shape', id: 'reef', label: 'North lagoon', shape: 'pill', x: 460, y: 240, width: 210, height: 76 },
      { type: 'stroke', id: 'tide', x: 56, y: 383, width: 623, height: 90, points,
        style: { strokeWidth: 16, strokeColor: 'auto' } },
    ]
  }
  const create = id => ({ id, projectId: 'project', title: 'Research plan', kind: 'canvas', version: 1, scene: structuredClone(scene) })
  const rpc = window.wave = {
    docs: { main: create('main'), dock: create('dock') },
    invalid: fixture === 'invalid', saves: [], images: [], launches: [], exports: [], moves: [], imports: 0,
    flush: () => board.flush(), dark: () => { theme = 'dark' },
  }
  if (fixture === 'tree') {
    studio.loading = false
    studio.folder = { path: '/test', workspace: { id: 'project', name: 'Test' } }
    studio.cards = [{ path: '/test', projectId: 'project', active: true, name: 'Test' }]
    studio.documents = [{ ...rpc.docs.dock, title: 'Other canvas', folderId: null, updatedAt: '2026-12-31' }]
  }
  window.__edzetElectron = {
    writeClipboardImage: async data => { rpc.images.push(data); return { ok: true } },
    clipboardWriteText: async text => { rpc.text = text; return !rpc.refuseCopy },
  }
  window.__canvasTestCall = async (_, method, args) => {
    const doc = rpc.docs[args[0]]
    if (method === 'GetDocument') return structuredClone(doc)
    if (method === 'GetCanvas') {
      if (rpc.failGet) throw new Error('Could not read file')
      if (fixture === 'loading') await new Promise(resolve => { rpc.release = resolve })
      return rpc.invalid ? { ...doc, scene: { version: 1, objects: null }, rawBody: 'Original board contents' } : structuredClone(doc)
    }
    if (method === 'SaveCanvas') {
      rpc.saves.push(doc.id)
      if (rpc.conflict) throw new Error('Conflict', { cause: { code: 'conflict' } })
      if (rpc.failSave) throw new Error('Write failed')
      await new Promise(resolve => setTimeout(resolve, 50))
      doc.scene = structuredClone(args[2])
      doc.version++
      return { id: doc.id, version: doc.version }
    }
    if (method === 'ImportMediaBytes') { rpc.imports++; return 'pasted.png' }
    if (method === 'ResolveCardPreview' && fixture === 'vector') return {
      status: 'ok', cardKind: 'document', title: 'Field notes',
      document: { excerpt: 'Calm water at high tide. Record coral cover along the northern edge of the reef.' },
    }
    if (method === 'ResolveCardPreview') return { status: 'unavailable' }
    if (method === 'Platform') return 'darwin'
    if (method === 'OpenExportedFile' || method === 'RevealExportedFile') {
      rpc.launches.push([method, args[0]])
      return
    }
    if (method === 'InspectJSONCanvasExport') return { lossy: true, items: [], warnings: ['Notes will be converted to text.'] }
    if (method === 'ExportCanvasSVGFile') {
      rpc.vector = args
      return { path: '/Users/demo/Downloads/' + args[2], filename: args[2] }
    }
    if (method.startsWith('Export')) {
      const ext = method === 'ExportJSONCanvasFile' ? 'canvas' : method === 'ExportCanvasPDFFile' ? 'pdf' : args[1]
      rpc.exports.push([ext, ext === 'canvas' ? args[1] : args[ext === 'pdf' ? 1 : 2].slice(0, 8)])
      const filename = 'Research plan.' + ext
      return { filename, path: '/Users/demo/Downloads/' + filename, cancelled: false }
    }
    return []
  }
  function leave(action) {
    rpc.moves.push([action, rpc.docs.dock.scene.objects.length])
    docked = false
  }
</script>

<Tooltip.Provider>
  <div class="app" data-theme={theme} style:color-scheme={theme} style="display:flex;width:100vw;height:100vh" dir="ltr">
    <main>
      <CanvasWorkspace bind:this={board} documentId="main" title="Research plan" vaultPath="/test"
        onexport={fixture === 'export' ? () => { panel = true } : undefined}
        onexported={file => { exported = file }} />
      {#if exported}
        {#key exported}
          <div class="notice"><ExportToast file={exported} platform="darwin" onclose={() => { exported = null }} /></div>
        {/key}
      {/if}
    </main>
    {#if panel && board}
      <aside>
        <h3>Export</h3>
        <ToolPanelBody tool="export" canvasExport={board.exportPanel()} onclose={() => { panel = false }} />
      </aside>
    {/if}
    {#if fixture === 'detached' && board}
      <aside>
        <DetachedCanvasExport board={board.exportState()} channel={receiver}
          onclose={() => {}} onexported={file => { exported = file }} />
      </aside>
    {/if}
    {#if fixture === 'tree'}
      <aside>
        <DocumentTree onmode={() => {}} onreview={() => {}} onimport={() => {}} onexported={file => { exported = file }} />
      </aside>
    {/if}
    {#if docked}
      <div style="width:48%;display:flex">
        <DockedFilePanel documentId="dock" hostEdge="right" onclose={() => leave('close')} onmove={leave} />
      </div>
    {/if}
    <ContextMenu />
  </div>
</Tooltip.Provider>

<style>
  main { position: relative; flex: 1; min-inline-size: 0; }
  .notice { position: absolute; z-index: var(--z-rail); inset-inline-end: 16px; inset-block-end: 54px; }
  aside { inline-size: 320px; padding: 16px; background: var(--surface); overflow-y: auto; border-inline-start: 1px solid var(--line); }
  h3 { font-size: var(--fs-14); margin: 0 0 12px; }
</style>
