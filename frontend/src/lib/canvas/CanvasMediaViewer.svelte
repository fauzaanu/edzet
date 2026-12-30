<script lang="ts">
  import { Button } from '../ui'
  import { AudioLines, Film, Image as ImageIcon } from '@lucide/svelte'
  import { onDestroy } from 'svelte'
  import Modal from '../components/Modal.svelte'

  interface Props {
    open: boolean
    mediaKind: 'image' | 'audio' | 'video'
    title: string
    filename: string
    mediaUrl: string
    posterUrl?: string
    sizeBytes?: number
    onclose: () => void
  }

  let {
    open,
    mediaKind,
    title,
    filename,
    mediaUrl,
    posterUrl,
    sizeBytes,
    onclose,
  }: Props = $props()

  let audioEl = $state<HTMLAudioElement | null>(null)
  let videoEl = $state<HTMLVideoElement | null>(null)
  let imageError = $state(false)

  function stopPlayback() {
    if (audioEl) {
      try {
        audioEl.pause()
        audioEl.currentTime = 0
      } catch {
        // Ignore media reset errors when detached.
      }
    }
    if (videoEl) {
      try {
        videoEl.pause()
        videoEl.currentTime = 0
      } catch {
        // Ignore media reset errors when detached.
      }
    }
  }

  function handleClose() {
    stopPlayback()
    onclose()
  }

  $effect(() => {
    // Reset playback and error state whenever source changes or viewer closes.
    const _url = mediaUrl
    const _open = open
    imageError = false
    if (!_open) stopPlayback()
    return () => {
      void _url
      stopPlayback()
    }
  })

  onDestroy(() => {
    stopPlayback()
  })

  function formatBytes(bytes?: number): string {
    if (!bytes || bytes <= 0) return ''
    if (bytes < 1024) return `${bytes} B`
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
  }

  const displayTitle = $derived(title || filename || 'Media preview')
  const sizeLabel = $derived(formatBytes(sizeBytes))
</script>

{#if open}
  <Modal title={displayTitle} size="wide" onclose={handleClose}>
    <div class="media-viewer" dir="ltr">
      <div class="media-stage" class:is-audio={mediaKind === 'audio'}>
        {#if mediaKind === 'image'}
          {#if imageError || !mediaUrl}
            <div class="media-fallback">
              <ImageIcon size={32} strokeWidth={1.5} />
              <p>Unable to display image preview.</p>
            </div>
          {:else}
            <img
              src={mediaUrl}
              alt={displayTitle}
              class="media-image"
              draggable="false"
              onerror={() => { imageError = true }}
            />
          {/if}
        {:else if mediaKind === 'audio'}
          <div class="audio-stage">
            <div class="audio-icon" aria-hidden="true">
              <AudioLines size={36} strokeWidth={1.5} />
            </div>
            <p class="audio-name" dir="auto" data-selectable>{filename || displayTitle}</p>
            <audio
              bind:this={audioEl}
              class="media-audio"
              controls
              preload="metadata"
              autoplay={false}
              src={mediaUrl}
            ></audio>
          </div>
        {:else}
          <video
            bind:this={videoEl}
            class="media-video"
            controls
            preload="metadata"
            autoplay={false}
            poster={posterUrl || undefined}
            src={mediaUrl}
          >
            <track kind="captions" />
          </video>
        {/if}
      </div>

      <div class="media-meta">
        <span class="meta-kind">
          {#if mediaKind === 'image'}
            <ImageIcon size={14} strokeWidth={1.75} />
            <span>Image</span>
          {:else if mediaKind === 'audio'}
            <AudioLines size={14} strokeWidth={1.75} />
            <span>Audio</span>
          {:else}
            <Film size={14} strokeWidth={1.75} />
            <span>Video</span>
          {/if}
        </span>
        {#if filename}
          <span class="meta-file" dir="auto" data-selectable>{filename}</span>
        {/if}
        {#if sizeLabel}
          <span class="meta-size">{sizeLabel}</span>
        {/if}
      </div>
    </div>

    {#snippet footer()}
      <Button onclick={handleClose}>Close</Button>
    {/snippet}
  </Modal>
{/if}

<style>
  .media-viewer {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding-block-start: 8px;
  }

  .media-stage {
    display: flex;
    align-items: center;
    justify-content: center;
    min-block-size: 260px;
    max-block-size: 58vh;
    padding: 16px;
    border-radius: var(--r-card);
    background: var(--surface);
    border: 1px solid var(--line);
    overflow: hidden;
  }

  .media-stage.is-audio {
    min-block-size: 200px;
  }

  .media-image {
    max-inline-size: 100%;
    max-block-size: calc(58vh - 32px);
    object-fit: contain;
    border-radius: var(--r-control);
    box-shadow: var(--raise-1);
  }

  .media-video {
    max-inline-size: 100%;
    max-block-size: calc(58vh - 32px);
    border-radius: var(--r-control);
    background: var(--shade);
  }

  .audio-stage {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 14px;
    inline-size: min(460px, 100%);
    padding: 20px 16px;
  }

  .audio-icon {
    display: flex;
    align-items: center;
    justify-content: center;
    inline-size: 64px;
    block-size: 64px;
    border-radius: var(--r-card);
    background: var(--elevated);
    color: var(--accent);
    box-shadow: var(--raise-1);
  }

  .audio-name {
    margin: 0;
    font-size: var(--fs-15);
    font-weight: 500;
    color: var(--ink);
    text-align: center;
    word-break: break-word;
  }

  .media-audio {
    inline-size: 100%;
  }

  .media-fallback {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    color: var(--muted);
    font-size: var(--fs-13);
  }

  .media-fallback p {
    margin: 0;
  }

  .media-meta {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
    font-size: var(--fs-12);
    color: var(--muted);
  }

  .meta-kind {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 2px 8px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--ink);
    font-weight: 500;
  }

  .meta-file {
    color: var(--ink);
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .meta-size {
    margin-inline-start: auto;
    color: var(--quiet);
  }
</style>
