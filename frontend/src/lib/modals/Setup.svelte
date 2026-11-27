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
    <h3>މަސައްކަތު ޖާގަ</h3>
    <p role="status">{checking ? 'ޗެކުކުރަނީ…' : ready ? 'ތައްޔާރު' : 'ލިބެން ނެތް'}</p>
    {#if error}<p role="alert">{error}</p>{/if}
  </section>
  <section>
    <h3>ލޯކަލް CLI ތައް</h3>
    <dl>
      {#each harnesses as harness (harness.id)}
        <dt>{harness.label} <code>{harness.executable}</code></dt>
        <dd>{chat.harnesses ? chat.harnesses.some(item => item.id === harness.id && item.available) ? 'އިންސްޓޯލްވެފައި' : 'ނެތް' : 'ނޭނގޭ'}</dd>
      {/each}
    </dl>
    {#if chat.detectionError}<p role="alert">{chat.detectionError}</p>{/if}
    <p>CLI ގެ އަމިއްލަ ލޮގިން ކޮމާންޑުން ސައިން-އިން ކުރޭ.</p>
  </section>
  <section>
    <h3>ބޭރުގެ MCP</h3>
    <p><code>dives</code> ކޮމާންޑާއި <code>mcp</code> އާގިއުމަންޓާއެކު stdio ސާވަރެއް ސެޓްއަޕްކުރޭ. PATH ގައި Dives ނެތްނަމަ ފުރިހަމަ ޕާތު ބޭނުންކުރޭ.</p>
    <pre dir="ltr"><code>dives mcp</code></pre>
  </section>
  <div><button disabled={checking} onclick={() => void check()}>ރިފްރެޝް</button></div>
</div>

<style>
  .setup { display: grid; gap: 12px; }
  h3 { margin: 0 0 6px; font-size: 1rem; }
  dl { display: grid; grid-template-columns: 1fr auto; gap: 4px 10px; margin: 0 0 8px; }
  dd { margin: 0; color: var(--muted); }
  pre { background: var(--chrome); border: 1px solid var(--line); padding: 8px; }
</style>
