<script lang="ts">
  import { Button } from '../ui'
  import { editor } from '../stores/editor.svelte'
  import { untrack } from 'svelte'
  import DesignToolbar from './DesignToolbar.svelte'
  import DesignStage from './DesignStage.svelte'
  import DesignLayersPanel from './DesignLayersPanel.svelte'
  import DesignExportModal from './DesignExportModal.svelte'
  import { DesignEditor } from './design.svelte'
  let {
    documentId,
    inset = 0,
    listedVersion,
    readOnly = false,
    mediaVersion = 0,
    standalone = false,
    onstatuschange,
    onhistory,
    oninspect,
    onexported,
  }: {
    documentId: string
    inset?: number
    listedVersion: number
    readOnly?: boolean
    mediaVersion?: number
    standalone?: boolean
    onstatuschange?: (status: { saving: boolean; error: string }) => void
    onhistory: () => void
    oninspect: () => void
    onexported: (file: { path: string; filename: string }) => void
  } = $props()
  const d = new DesignEditor(untrack(() => documentId))
  let width = $state(0),
    compact = $state<boolean>()
  export function controller() {
    return d
  }
  export function focusLayer(id: string) {
    return d.focusLayer(id)
  }
  $effect(() => {
    if (standalone) return
    return editor.attach(() => d.flush())
  })
  $effect(() => {
    onstatuschange?.({ saving: d.busy, error: d.error })
  })
  $effect(() => {
    if (readOnly && !untrack(() => d.readOnly)) untrack(() => void d.flush())
    d.readOnly = readOnly
  })
  $effect(() => {
    if (!d.busy && (!d.version || listedVersion > d.version)) untrack(() => void d.load())
  })
  $effect(() => {
    const narrow = width <= 540
    if (width > 0 && compact !== narrow) {
      compact = narrow
      d.layers = !compact
    }
  })
</script>

<section
  class="design"
  dir="ltr"
  aria-label="Design workspace"
  bind:clientWidth={width}
  style:margin-inline-end={inset + 'px'}
>
  {#if d.error}<div class="error" role="alert">
      {d.error}<Button
        variant="ghost"
        onclick={() => {
          d.error = ''
          void d.load()
        }}
      >
        Reload
      </Button>
    </div>{/if}
  {#if d.scene}
    <DesignToolbar {d} a={d.scene.artboard} {onhistory} {oninspect} />
    <div class="desk">
      {#if d.layers}<DesignLayersPanel {d} workspaceWidth={width} layers={d.scene.layers} />{/if}
      <DesignStage {d} scene={d.scene} {mediaVersion} />
    </div>
    {#if d.exporting}<DesignExportModal {d} {onexported} />{/if}
  {:else if !d.error}<p>Loading design…</p>{/if}
</section>

<style>
  .design,
  .desk {
    display: flex;
    flex: 1;
    min-height: 0;
    min-width: 0;
    position: relative;
    overflow: hidden;
  }
  .design {
    flex-direction: column;
    height: 100%;
  }
  p,
  .error {
    flex: none;
    padding: 8px 12px;
    font-size: var(--fs-12);
  }
  .error {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    min-inline-size: 0;
  }
</style>
