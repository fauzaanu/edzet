import { sendToCanvas } from '../canvas/sendToCanvas.svelte'
import type { BrowserStore } from '../stores/browser.svelte'

let capturing = false

/** Captures the active Browser tab screenshot/snapshot and opens the Send-to-Canvas picker. */
export async function captureActiveTabToCanvas(store: BrowserStore): Promise<void> {
  if (capturing) return
  const activeTab = store.activeTab
  const activeUrl = (activeTab?.url ?? store.activeTrailNode?.url ?? '').trim()
  if (!activeUrl || activeUrl === 'about:blank') return
  capturing = true
  try {
    let snap = ''
    let imageWidth: number | undefined
    let imageHeight: number | undefined
    let capturedAt = new Date().toISOString()
    if (activeTab) {
      const shot = await store.saveTabScreenshotToVault(activeTab.id, { format: 'png' })
      if (shot?.assetPath) {
        snap = shot.assetPath
        imageWidth = shot.width
        imageHeight = shot.height
        if (shot.capturedAt) capturedAt = shot.capturedAt
      } else {
        snap = await store.saveTabSnapshotToVault(activeTab.id)
      }
    }
    const title = activeTab?.title || store.activeTrailNode?.title || activeUrl
    const docId = store.activeFile?.id || activeTab?.documentId || ''
    const nodeId = store.activeTrailNode?.id || ''
    const faviconUrl = activeTab?.faviconUrl || ''
    sendToCanvas.open([{
      cardKind: 'url',
      url: activeUrl,
      title,
      ...(imageWidth && imageHeight ? { imageWidth, imageHeight } : {}),
      target: {
        ...(docId ? { browserDocId: docId } : {}),
        ...(nodeId ? { trailNodeId: nodeId } : {}),
        ...(faviconUrl ? { faviconUrl } : {}),
        ...(snap ? { snapshotAsset: snap, capturedAt } : {}),
      },
    }])
  } finally {
    capturing = false
  }
}
