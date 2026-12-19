<script lang="ts">
  import Modal from '../components/Modal.svelte'
  import { exportDesign } from './exportRenderer'
  import { errorMessage } from '../api/errors'
  import type { DesignEditor } from './design.svelte'
  let { d, onexported }: { d: DesignEditor; onexported: (file: { path: string; filename: string }) => void } =
    $props()
  let format = $state('png'),
    scale = $state(1),
    transparent = $state(false),
    saving = $state(false),
    error = $state('')
  const a = $derived(d.scene!.artboard)
  async function save() {
    saving = true
    error = ''
    try {
      const result = await exportDesign(d.id, d.scene!, format, scale, transparent)
      if (!result.cancelled) {
        if (result.path) onexported({ path: result.path, filename: result.filename })
        d.exporting = false
      }
    } catch (e) {
      error = errorMessage(e)
    } finally {
      saving = false
    }
  }
</script>

<Modal title="Export design" onclose={() => (d.exporting = false)} closable={!saving}>
  <div class="options">
    <label>
      Format<select bind:value={format}>
        <option value="png">PNG</option><option value="jpeg">JPEG</option><option value="webp">WebP</option><option
          value="pdf"
        >
          PDF
        </option>
      </select>
    </label>
    <label>
      Scale<select bind:value={scale}>
        {#each [1, 2, 3] as n}<option value={n}>{n}× · {a.width * n} × {a.height * n} px</option>{/each}
      </select>
    </label>
    {#if format === 'png' || format === 'webp'}<label>
        <input type="checkbox" bind:checked={transparent} />Transparent background
      </label>{/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <button class="primary" disabled={saving} onclick={save}>{saving ? 'Exporting…' : 'Save file'}</button>
  </div>
</Modal>

<style>
  .options {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 14px;
    font-size: 13px;
  }
  label {
    display: flex;
    align-items: center;
    gap: 9px;
  }
  select {
    margin-inline-start: auto;
    min-width: 165px;
  }
  button {
    align-self: flex-end;
  }
</style>
