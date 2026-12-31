<script lang="ts">
  import Button from '../ui/Button.svelte'
  // The consent step before a third-party plugin is installed, added or
  // enabled: what it can do once it runs, and what Edzet never lets it do.
  import { Ban, Check, ShieldAlert } from '@lucide/svelte'
  import { AI_PROVIDER_TRUST, DATABASE_RUNTIME_TRUST, VOICE_PROVIDER_TRUST } from '../plugins/permissions'
  import Modal from './Modal.svelte'

  export type TrustAction = 'install' | 'add' | 'enable'

  let { action, name = '', source = '', permissions = [], busy = false, onconfirm, oncancel, onreview }: {
    action: TrustAction
    /** The plugin's name, once Edzet knows it. */
    name?: string
    /** Where it comes from: a GitHub repository or a folder. */
    source?: string
    /** The permissions its manifest declares, once Edzet has read it. */
    permissions?: string[]
    busy?: boolean
    onconfirm: () => void
    oncancel: () => void
    /** Opens the plugin's files, when there are files to read yet. */
    onreview?: () => void
  } = $props()

  const titles: Record<TrustAction, string> = {
    install: 'Install this plugin?', add: 'Add a local plugin?', enable: 'Enable this plugin?',
  }
  const confirms: Record<TrustAction, string> = { install: 'Trust & Install', add: 'Trust & Add', enable: 'Trust & Enable' }

  const network = $derived(!permissions.length || permissions.includes('network'))
  const managedScripts = $derived(permissions.includes('runtime:python') || permissions.includes('runtime:r'))
  const allowed = $derived([
    'Read and change documents, folders and media in the vault you have open, as far as its permissions go.',
    'Keep files in its own private plugin folder.',
    network ? 'Make outbound web requests to any service on the internet.'
      : 'Make outbound web requests, if it later declares the network permission.',
    'Add its own tabs, panels, views and settings to Edzet.',
    ...Object.entries(DATABASE_RUNTIME_TRUST).filter(([key]) => permissions.includes(key)).map(([, text]) => text),
    ...(permissions.includes('ai:provider') ? [AI_PROVIDER_TRUST] : []),
    ...(permissions.includes('voice:provider') ? [VOICE_PROVIDER_TRUST] : []),
  ])
  const blocked = $derived(managedScripts ? [
    'Starting Edzet AI Chat or inline AI through the plugin API on its own.',
    'Using the plugin database API to open other databases.',
  ] : [
    'Files on your computer outside the open vault and its own plugin folder.',
    'Terminal commands and other programs on your computer.',
    'Starting Edzet AI Chat or your AI CLIs (Codex, Claude Code, Antigravity, Grok Build) on its own.',
    'Local web servers that accept incoming connections, and other plugins’ private data and secrets.',
  ])
  const lead = $derived(action === 'install'
    ? 'Edzet did not write or check this plugin. Install it only if you trust where it comes from.'
    : action === 'add'
      ? 'Edzet runs the code in the folder you choose. Add it only if you trust who wrote it.'
      : 'Edzet did not write or check this plugin. Enable it only if you trust who wrote it.')
</script>

<Modal title={titles[action]} onclose={oncancel}>
  <div class="trust-modal">
    <p class="lead"><ShieldAlert size={16} strokeWidth={1.75} aria-hidden="true" /><span>{lead}</span></p>
    {#if name || source}
      <p class="subject">
        {#if name}<strong dir="auto">{name}</strong>{/if}
        {#if source}<code dir="ltr">{source}</code>{/if}
      </p>
    {/if}

    <section aria-labelledby="trust-can">
      <h3 id="trust-can">What this plugin can do once enabled</h3>
      <ul>
        {#each allowed as line (line)}
          <li><Check size={14} strokeWidth={2} aria-hidden="true" /><span>{line}</span></li>
        {/each}
      </ul>
    </section>

    {#if managedScripts}
      <p class="lead"><ShieldAlert size={16} strokeWidth={1.75} aria-hidden="true" /><span>Scripts in managed runtimes run with your operating system permissions. They can access files, use the network and start programs.</span></p>
    {/if}

    <section class="blocked" aria-labelledby="trust-blocked">
      <h3 id="trust-blocked">What Edzet strictly blocks</h3>
      <ul>
        {#each blocked as line (line)}
          <li><Ban size={14} strokeWidth={2} aria-hidden="true" /><span>{line}</span></li>
        {/each}
      </ul>
    </section>

    <section aria-labelledby="trust-permissions">
      <h3 id="trust-permissions">Declared permissions</h3>
      {#if permissions.length}
        <p class="permissions" dir="ltr">{#each permissions as permission (permission)}<code>{permission}</code>{/each}</p>
      {:else if action === 'enable'}
        <p class="quiet">None.</p>
      {:else}
        <p class="quiet">Edzet shows them, and the plugin’s files, once it has read the plugin. You can review both before it runs.</p>
      {/if}
      {#if onreview}
        <Button variant="plain" class="link" onclick={onreview}>Review its files</Button>
      {/if}
    </section>

    <p class="quiet">You can turn a plugin off at any time, and Safe Mode pauses every third-party plugin at once.</p>
  </div>
  {#snippet footer()}
    <Button variant="ghost" onclick={oncancel}>Cancel</Button>
    <Button variant="primary" disabled={busy} onclick={onconfirm}>{confirms[action]}</Button>
  {/snippet}
</Modal>

<style>
  .trust-modal { display: grid; gap: 16px; }
  .lead { display: flex; align-items: flex-start; gap: 8px; margin: 0; font-size: var(--fs-13); line-height: 1.5; }
  .lead :global(svg) { flex: none; margin-block-start: 2px; color: var(--danger); }
  .subject { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; margin: 0; min-inline-size: 0; }
  .subject code { color: var(--muted); font-family: var(--mono-font); font-size: var(--fs-12); overflow-wrap: anywhere; }
  section { display: grid; gap: 6px; }
  h3 { margin: 0; font-size: var(--fs-13); font-weight: 600; }
  ul { display: grid; gap: 6px; margin: 0; padding: 0; list-style: none; }
  li { display: flex; align-items: flex-start; gap: 8px; color: var(--muted); font-size: var(--fs-13); line-height: 1.45; }
  li :global(svg) { flex: none; margin-block-start: 3px; }
  .blocked li :global(svg) { color: var(--danger); }
  .permissions { display: flex; flex-wrap: wrap; gap: 4px 6px; margin: 0; }
  .permissions code {
    padding: 1px 6px;
    border-radius: var(--r-paper);
    background: var(--surface);
    color: var(--muted);
    font-family: var(--mono-font);
    font-size: var(--fs-11);
  }
  .quiet { margin: 0; color: var(--quiet); font-size: var(--fs-12); line-height: 1.5; }
  .trust-modal :global(.link) {
    justify-self: start;
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font: inherit;
    font-size: var(--fs-12);
    text-decoration: underline;
    cursor: pointer;
  }
</style>
