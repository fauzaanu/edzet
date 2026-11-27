<script lang="ts">
  import { onMount } from 'svelte'
  import { WorkspaceService } from '../bindings/dives/internal/desktop'

  let status = $state('Opening workspace…')

  onMount(() => {
    const request = WorkspaceService.GetWorkspace()
    void request.then(
      workspace => { status = workspace.ready ? 'Workspace ready' : 'Workspace unavailable' },
      () => { status = 'Workspace unavailable' },
    )
    return () => request.cancel()
  })
</script>

<header class="masthead">
  <strong lang="en" dir="ltr">Dives</strong>
  <span lang="en" dir="ltr" role="status">{status}</span>
</header>

<main class="workspace">
  <aside aria-labelledby="projects">
    <h2 id="projects">މަޝްރޫޢުތައް</h2>
    <p>މަޝްރޫޢެއް ނެތް</p>
  </aside>
  <section class="canvas" aria-labelledby="writing">
    <h1 id="writing">ލިޔުންތައް</h1>
    <p>ލިޔުމެއް ނެތް</p>
  </section>
</main>
