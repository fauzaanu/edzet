import { deleteAnchor, type DeleteAnchor } from '../components/deleteAnchor'

let invocation: { id: string; event: MouseEvent; anchor: DeleteAnchor } | undefined

// Plugin callbacks can disable or remove their own button before calling the host.
export function capturePluginClick(event: MouseEvent) {
  const button = event.target instanceof Element ? event.target.closest('button') : null
  const host = button?.closest<HTMLElement>('[data-plugin-settings], [data-plugin-panel], [data-plugin-modal]')
  if (!button || !host) return
  const id = host.dataset.pluginSettings ?? host.dataset.pluginPanel ?? host.dataset.pluginModal
  if (!id) return
  invocation = { id, event, anchor: deleteAnchor(event, button) }
  setTimeout(() => { if (invocation?.event === event) invocation = undefined }, 0)
}

export function pluginDeleteAnchor(id: string) {
  return invocation?.id === id && invocation.event.eventPhase !== Event.NONE ? invocation.anchor : undefined
}
