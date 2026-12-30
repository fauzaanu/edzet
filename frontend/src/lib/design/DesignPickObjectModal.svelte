<script lang="ts">
  import { Button } from '../ui'
  import Modal from '../components/Modal.svelte'
  import { onMount } from 'svelte'
  import { errorMessage } from '../api/errors'
  import type { Instance } from '../../../bindings/edzet/internal/design/masking/models'

  let {
    imageSource,
    detect,
    onclose,
    onApply,
  }: {
    imageSource: string
    detect: () => Promise<Instance[]>
    onclose: () => void
    onApply: (instances: number[]) => void | Promise<void>
  } = $props()

  let loading = $state(true)
  let busy = $state(false)
  let error = $state('')
  let instances = $state.raw<Instance[]>([])
  let selected = $state<number[]>([])
  const stacked = $derived([...instances].sort((a, b) => b.w * b.h - a.w * a.h))

  onMount(() => {
    let disposed = false
    void detect()
      .then((found) => {
        if (disposed) return
        instances = found
      })
      .catch((cause) => {
        if (!disposed) error = errorMessage(cause)
      })
      .finally(() => {
        if (!disposed) loading = false
      })
    return () => {
      disposed = true
    }
  })

  function toggle(instanceId: number) {
    if (!busy)
      selected = selected.includes(instanceId)
        ? selected.filter((id) => id !== instanceId)
        : [...selected, instanceId]
  }

  async function apply() {
    if (!selected.length || busy || loading) return
    busy = true
    error = ''
    try {
      await onApply(selected)
      onclose()
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

<Modal title="Pick Object" size="wide" {onclose} closable={!busy}>
  <div class="body">
    {#if loading}<p role="status">Finding objects…</p>{/if}
    {#if !loading && !error && !instances.length}<p class="empty" role="status">No objects found</p>{/if}
    {#if instances.length}<p>Select one or more objects to keep.</p>{/if}
    <div class="viewport" hidden={loading && !instances.length}>
      <div class="objects">
        <img src={imageSource} alt="Layer to mask" draggable="false" />
        {#each stacked as instance (instance.id)}
          <!-- ui-ignore logical -- object bounds use the physical image origin -->
          <Button
            variant="plain" class="box"
            style={`left: ${instance.x * 100}%; top: ${instance.y * 100}%; width: ${instance.w * 100}%; height: ${instance.h * 100}%`}
            aria-pressed={selected.includes(instance.id)}
            aria-label="Object {instance.id}"
            title="Object {instance.id}"
            disabled={busy}
            onclick={() => toggle(instance.id)}
          >
            <span aria-hidden="true">{instance.id}</span>
          </Button>
        {/each}
      </div>
    </div>
    {#if instances.length}
      <div class="pills" role="group" aria-label="Objects">
        {#each instances as instance (instance.id)}
          <Button
            class="quiet pill"
            aria-pressed={selected.includes(instance.id)}
            aria-label="Object {instance.id}"
            title="Object {instance.id}"
            disabled={busy}
            onclick={() => toggle(instance.id)}
          >
            {instance.id}
          </Button>
        {/each}
      </div>
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
  </div>
  {#snippet footer()}
    <Button variant="ghost" disabled={busy} onclick={onclose}>Cancel</Button>
    <Button onclick={apply} variant="primary" disabled={!selected.length || busy || loading}>
      {busy ? 'Applying…' : 'Apply'}
    </Button>
  {/snippet}
</Modal>

<style>
  .body {
    display: flex;
    flex-direction: column;
    gap: 12px;
    font-size: var(--fs-13);
  }
  p {
    margin: 0;
    color: var(--muted);
  }
  .viewport {
    text-align: center;
    padding: 4px;
    background: var(--surface);
    border-radius: var(--r-chip);
  }
  .objects {
    max-width: 100%;
    position: relative;
    display: inline-block;
    line-height: 0;
    vertical-align: middle;
  }
  img {
    max-inline-size: 100%;
    max-block-size: min(40vh, 305px);
    display: block;
    user-select: none;
  }
  .body :global(.box) {
    position: absolute;
    box-sizing: border-box;
    padding: 0;
    min-block-size: 0;
    border-radius: var(--r-paper);
    border: 2px solid var(--accent);
    background: transparent;
    color: var(--ink);
    cursor: pointer;
    display: flex;
    align-items: flex-start;
    justify-content: flex-start;
  }
  .body :global(.box span) {
    background: var(--accent-solid);
    color: var(--on-accent);
    font-size: var(--fs-12);
    font-weight: 650;
    line-height: 1;
    padding: 3px 6px;
    border-radius: var(--r-link) 0 var(--r-paper) 0;
  }
  .body :global(.box[aria-pressed='true']) {
    background: color-mix(in srgb, var(--accent) 30%, transparent);
    border-width: 3px;
  }
  .body :global(.box:focus-visible) {
    background: color-mix(in srgb, var(--accent) 20%, transparent);
  }
  .pills {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .body :global(.pill) {
    min-inline-size: 32px;
  }
  .body :global(.pill[aria-pressed='true']) {
    color: var(--accent);
    background: var(--pill);
    font-weight: 650;
  }
  .error {
    color: var(--danger);
  }
</style>
