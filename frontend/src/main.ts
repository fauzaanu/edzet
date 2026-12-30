// Must stay first: it takes the core capability before any other code runs.
// See lib/core/capability.ts.
import { coreReady } from './lib/core/capability'
// Must stay ahead of the stores: they read localStorage as soon as they are imported.
import './lib/legacyStorage'
import { mount } from 'svelte'
import App from './App.svelte'
import './app.css'
import './lib/ui/controls.css'

const target = document.getElementById('app')!
// A presentation's audience window shows slides only.
if (location.hash === '#edzet-audience') {
  void import('./lib/presentations/AudienceView.svelte').then(({ default: AudienceView }) => mount(AudienceView, { target }))
} else {
  // Without the capability nothing in Go answers, so say so instead of showing a dead workspace.
  coreReady.then(() => mount(App, { target }), () => {
    const notice = document.createElement('p')
    notice.setAttribute('role', 'alert')
    notice.style.cssText = 'margin: 3rem auto; max-width: 28rem; padding: 0 1rem; font: 15px/1.5 system-ui, sans-serif; text-align: center;'
    notice.textContent = 'Edzet could not start its secure session. Quit Edzet and open it again.'
    target.replaceChildren(notice)
  })
}
