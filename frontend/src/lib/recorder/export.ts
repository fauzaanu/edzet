import { previewDimensions } from './camera'
import type { AspectRatio, ExportFormat, ExportRequest } from './types'

export const formats = [
  { id: 'mp4', label: 'MP4' }, { id: 'webm', label: 'WebM' },
  { id: 'gif', label: 'GIF' }, { id: 'webp', label: 'WebP' },
] as const

// The backend's "standard" profile is CRF 23. Its legacy "balanced" is 24.
export const modes = [
  { id: 'tiny', label: 'Tiny' }, { id: 'standard', label: 'Balanced' },
  { id: 'high', label: 'Studio' }, { id: 'custom', label: 'Custom CRF' },
  { id: 'target_size', label: 'Target MB' },
] as const
export type Quality = typeof modes[number]['id']

export function defaultRate(format: ExportFormat, quality: Quality, source: number) {
  if (format === 'gif') return 15
  if (format === 'webm' || format === 'webp' || quality === 'tiny') return 30
  return source >= 60 ? 60 : source === 24 ? 24 : 30
}

// Mirror OutputDimensionsForSource, including the encoder's fallback for missing capture metadata.
export function exportDimensions(aspect: AspectRatio, resolution: ExportRequest['resolution'],
  sourceWidth: number, sourceHeight: number) {
  const { width, height } = aspect === 'source' && !(sourceWidth > 0 && sourceHeight > 0)
    ? { width: 1920, height: 1080 }
    : previewDimensions(aspect, sourceWidth, sourceHeight)
  let scale = 1
  if (resolution === '720p') {
    scale = Math.min(1, 720 / (aspect === 'source' ? height : Math.min(width, height)))
  } else if (aspect === 'source' && resolution === '1080p') {
    scale = Math.min(1, 1920 / width, 1080 / height)
  }
  const even = (pixels: number) => Math.max(2, Math.round(pixels * scale / 2) * 2)
  return { width: even(width), height: even(height) }
}

export function exportRequest(takeId: string, aspectRatio: ExportRequest['aspectRatio'], settings: {
  format: ExportFormat; codec: 'h264' | 'hevc'; quality: Quality; crf: number; target: number
  fps: number; resolution: ExportRequest['resolution']
}): ExportRequest {
  const { format, codec, quality, crf, target, fps, resolution } = settings
  return {
    takeId, aspectRatio, format, codec: format === 'mp4' ? codec : format === 'webm' ? 'vp9' : format,
    quality, resolution, fps, encoder: 'auto',
    ...(quality === 'custom' && { crf }),
    ...(quality === 'target_size' && { targetSizeMb: target }),
  }
}

export function fileSize(bytes: number) {
  if (bytes < 1024) return bytes + ' B'
  const unit = Math.min(3, Math.floor(Math.log(bytes) / Math.log(1024)))
  const size = bytes / 1024 ** unit
  return Number(size.toFixed(size < 10 ? 2 : 1)) + ' ' + ['B', 'KB', 'MB', 'GB'][unit]
}

export function savings(raw: number, output: number) {
  if (!raw) return ''
  const delta = Math.round((1 - output / raw) * 100)
  return delta === 0 ? 'Same size' : Math.abs(delta) + (delta > 0 ? '% smaller' : '% larger')
}
