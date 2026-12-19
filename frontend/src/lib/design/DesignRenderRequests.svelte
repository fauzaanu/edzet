<script lang="ts">
  import { Events } from '@wailsio/runtime'
  import { onMount } from 'svelte'
  import {
    TakeRenderRequest,
    ResolveRenderRequest,
  } from '../../../bindings/edzet/internal/desktop/designservice'
  import { CanvasRenderer } from './canvasRenderer'

  async function respond(callId: string) {
    const { scene, format, scale, maxSide, transparent, zones, mediaId } = JSON.parse(
      await TakeRenderRequest(callId),
    )
    const canvas = document.createElement('canvas')
    const mime = 'image/' + format
    let data = ''
    let failure = ''
    try {
      const longest = Math.max(scene.artboard.width, scene.artboard.height)
      await new CanvasRenderer().render(canvas, scene, {
        scale: maxSide ? Math.min(scale, maxSide / longest) : scale,
        transparent,
        zones,
        strict: true,
        renderId: mediaId,
      })
      const url = canvas.toDataURL(mime, 0.92)
      if (url.startsWith('data:' + mime + ';base64,')) data = url.slice(url.indexOf(',') + 1)
      else failure = format === 'webp' ? 'webp-unavailable' : 'Could not encode the design image.'
    } catch (error) {
      failure = error instanceof Error ? error.message : 'Could not render the design.'
    } finally {
      canvas.width = 0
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
