<script lang="ts">
  import { studio } from '../stores/workspace.svelte'

  export type Panel = 'project' | 'typography' | 'style' | 'glossary' | 'references' | 'templates' | 'export' | 'revision' | 'settings' | 'setup'
  let { onopen, tree, chat, ontree, onchat, active }: {
    onopen: (panel: Panel) => void
    tree: boolean
    chat: boolean
    ontree: () => void
    onchat: () => void
    active: boolean
  } = $props()

  const actions = [
    { panel: 'templates', icon: '▤', label: 'Templates' },
    { panel: 'style', icon: '◈', label: 'Register' },
    { panel: 'glossary', icon: '≡', label: 'Glossary' },
    { panel: 'references', icon: '❞', label: 'References' },
    { panel: 'typography', icon: 'Aa', label: 'Typography' },
    { panel: 'revision', icon: '◷', label: 'History', document: true },
    { panel: 'export', icon: '↗', label: 'Export', document: true },
    { panel: 'settings', icon: '⚙', label: 'Settings' },
  ] as const
</script>

<header class="masthead">
  <strong class="wordmark" lang="en" dir="ltr">Dives</strong>
  <button class="icon" onclick={ontree} aria-label="Workspace sidebar" title="Workspace sidebar" aria-pressed={tree}>☰</button>
  <button class="project-switch" onclick={() => onopen('project')} title="Switch projects or documents" aria-label="Switch projects or documents">
    <bdi>{studio.project?.name ?? 'Projects'}</bdi>
  </button>
  <nav class="masthead-actions" aria-label="Studio tools">
    {#each actions as action}
      <button class="icon" title={action.label} aria-label={action.label} disabled={'document' in action && !active}
        onclick={() => onopen(action.panel)}>{action.icon}</button>
    {/each}
    <button title="Local AI and MCP setup" onclick={() => onopen('setup')}>Setup</button>
    <button title="Toggle chat sidebar" onclick={onchat} aria-pressed={chat}>Chat</button>
  </nav>
</header>
