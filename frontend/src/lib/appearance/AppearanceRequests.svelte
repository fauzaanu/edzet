<script lang="ts">
  import { Events } from '@wailsio/runtime'
  import { onMount } from 'svelte'
  import { workspace } from '../api/workspace'
  import { closeAppearance } from '../studioView'
  import { handleAppearance } from './tools'
  import { captureWorkspace } from './capture'

  async function respond(callId: string) {
    const request = JSON.parse(await workspace.TakeAppearanceRequest(callId))
    let result = ''
    let failure = ''
    try {
      if (request.action === 'screenshot') {
        if (request.workspace) await closeAppearance()
        const image = await captureWorkspace()
        result = JSON.stringify({ mimeType: 'image/png', data: image.slice(image.indexOf(',') + 1) })
      } else {
        result = JSON.stringify(await handleAppearance(request))
      }
    } catch (error) {
      failure = request.action === 'screenshot' ? 'Unable to capture the workspace.'
        : error instanceof Error ? error.message : 'Appearance request failed.'
    }
    await workspace.ResolveAppearance(callId, result, failure)
  }

  onMount(() => Events.On('appearance:request', event => {
    void respond(event.data.callId).catch(() => { /* The caller disconnected or expired. */ })
  }))
</script>
