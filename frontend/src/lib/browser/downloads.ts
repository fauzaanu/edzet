import { formatAssetSize } from '../components/folderViewMode'
import { Events } from '../core/runtime'

export type BrowserDownload =
  | { kind: 'downloaded'; filename: string; path: string; size: string; fullPath: string }
  | { kind: 'failed'; filename: string; blocked: boolean; reason: string }

function text(value: unknown) {
  return typeof value === 'string' ? value.trim() : ''
}

export function onBrowserDownload(listener: (notice: BrowserDownload) => void) {
  return Events.On('browser:changed', event => {
    const data = event?.data
    if (data?.operation === 'download_completed') {
      const vaultPath = text(data.vaultPath).replaceAll('\\', '/')
      const filename = (text(data.filename) || vaultPath).split(/[\\/]/).pop() || 'file'
      const path = vaultPath.startsWith('.edzet-assets/') ? vaultPath : '.edzet-assets/' + filename
      const size = Number.isFinite(data.sizeBytes) && data.sizeBytes > 0 ? formatAssetSize(data.sizeBytes) : ''
      listener({ kind: 'downloaded', filename, path, size, fullPath: text(data.fullPath) })
    } else if (data?.operation === 'download_failed') {
      const reason = text(data.error)
      const state = text(data.state).toLowerCase()
      listener({
        kind: 'failed',
        filename: text(data.filename).split(/[\\/]/).pop() || '',
        blocked: state === 'blocked' || /\bblocked\b/i.test(reason),
        reason: reason || (state === 'cancelled' ? 'The download was cancelled.' : 'The file could not be saved to Assets.'),
      })
    }
  })
}

// A download can create the Assets directory without a document or media change.
export function onBrowserAssetSaved(refresh: () => void) {
  return onBrowserDownload(notice => {
    if (notice.kind === 'downloaded') refresh()
  })
}
