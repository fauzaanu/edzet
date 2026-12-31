// Must stay first: it takes the core capability before any other code runs.
// See lib/core/capability.ts.
import { coreReady } from './lib/core/capability'
// Must stay ahead of the stores: they read localStorage as soon as they are imported.
import './lib/legacyStorage'
import { mount } from 'svelte'
import App from './App.svelte'
import { getBrowserBubblesOverlayParam, getDetachedPanelParam } from './lib/core/detachedBridge'
import './app.css'
import './lib/ui/controls.css'

const target = document.getElementById('app')!
const detachedPanel = getDetachedPanelParam()
const bubblesOverlay = getBrowserBubblesOverlayParam()

function showSessionError() {
  const notice = document.createElement('p')
  notice.setAttribute('role', 'alert')
  notice.style.cssText = 'margin: 3rem auto; max-width: 28rem; padding: 0 1rem; font: 15px/1.5 system-ui, sans-serif; text-align: center;'
  notice.textContent = 'Edzet could not start its secure session. Quit Edzet and open it again.'
  target.replaceChildren(notice)
}

// A presentation's audience window shows slides only.
if (location.hash === '#edzet-audience') {
  void import('./lib/presentations/AudienceView.svelte').then(({ default: AudienceView }) => mount(AudienceView, { target }))
} else if (bubblesOverlay) {
  // Transparent Electron WebContentsView overlay for floating BrowserBubbles over full-width webpages.
  void import('./lib/browser/BrowserBubblesOverlayShell.svelte').then(({ default: BrowserBubblesOverlayShell }) =>
    mount(BrowserBubblesOverlayShell, { target }),
  )
} else if (detachedPanel) {
  // Detached multi-monitor panel window: mount the lean single-panel shell once core capability is ready.
  coreReady.then(
    () => void import('./lib/components/DetachedPanelShell.svelte').then(({ default: DetachedPanelShell }) =>
      mount(DetachedPanelShell, { target, props: { panelId: detachedPanel } }),
    ),
    showSessionError,
  )
} else {
  // Without the capability nothing in Go answers, so say so instead of showing a dead workspace.
  coreReady.then(() => mount(App, { target }), showSessionError)
}
