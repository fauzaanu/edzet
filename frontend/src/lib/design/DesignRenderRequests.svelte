<script lang="ts">
  import { Events } from '@wailsio/runtime'
  import { onMount } from 'svelte'
  import {
    TakeRenderRequest,
    ResolveRenderRequest,
  } from '../../../bindings/edzet/internal/desktop/designservice'
  import { renderDesignImage } from './canvasRenderer'

  async function respond(callId: string) {
    const { scene, format, scale, maxSide, transparent, zones, mediaId } = JSON.parse(
      await TakeRenderRequest(callId),
    )
    const mime = 'image/' + format
    let data = ''
    let failure = ''
    try {
      const longest = Math.max(scene.artboard.width, scene.artboard.height)
      const result = await renderDesignImage(scene, format, {
        scale: maxSide ? Math.min(scale, maxSide / longest) : scale,
        transparent,
        zones,
        renderId: mediaId,
      })
      data = result.data
      if (!data) failure = 'webp-unavailable'
    } catch (error) {
      failure = error instanceof Error ? error.message : 'Could not render the design.'
    }
    await ResolveRenderRequest(callId, data, mime, failure)
  }

  onMount(() =>
    Events.On('design:render', (event) => {
      void respond(event.data.callId).catch(() => {
        /* The caller expired or disconnected. */
      })
    }),
  )
</script>
