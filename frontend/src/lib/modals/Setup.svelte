<script lang="ts">
  import { onMount } from 'svelte'
  import { harnesses } from '../ai/chatStorage'
  import { errorMessage } from '../api/errors'
  import { workspace } from '../api/workspace'
  import { chat } from '../stores/chat.svelte'

  let ready = $state<boolean | null>(null)
  let error = $state('')
  let checking = $state(false)

  async function check() {
    checking = true
    error = ''
    try {
      const [result] = await Promise.all([workspace.GetWorkspace(), chat.detect()])
      ready = result.ready
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      checking = false
    }
  }

  onMount(() => { void check() })
</script>

<div class="setup">
  <section>
    <h3>Workspace</h3>
    <p role="status">{checking ? 'Checking…' : ready ? 'Ready' : 'Unavailable'}</p>
    {#if error}<p role="alert">{error}</p>{/if}
  </section>
  <section>
    <h3>Local CLIs</h3>
    <dl>
      {#each harnesses as harness (harness.id)}
        <dt>{harness.label} <code>{harness.executable}</code></dt>
        <dd>{chat.harnesses ? chat.harnesses.some(item => item.id === harness.id && item.available) ? 'Installed' : 'Missing' : 'Unknown'}</dd>
      {/each}
    </dl>
    {#if chat.detectionError}<p role="alert">{chat.detectionError}</p>{/if}
    <p>Sign in using the CLI’s own login command.</p>
  </section>
  <section>
    <h3>External MCP</h3>
    <p>Configure a stdio server with command <code>dives</code> and argument <code>mcp</code>. If Dives is outside your PATH, use the full path to its executable.</p>
    <pre dir="ltr"><code>dives mcp</code></pre>
  </section>
  <div><button disabled={checking} onclick={() => void check()}>Refresh</button></div>
</div>

<style>
  .setup { display: grid; gap: 12px; }
  h3 { margin: 0 0 6px; font-size: 1rem; }
  dl { display: grid; grid-template-columns: 1fr auto; gap: 4px 10px; margin: 0 0 8px; }
  dd { margin: 0; color: var(--muted); }
  pre { background: var(--chrome); border: 1px solid var(--line); padding: 8px; }
</style>
