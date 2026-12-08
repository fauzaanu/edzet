// Must stay first: stores read localStorage as soon as they are imported.
import './lib/legacyStorage'
import { mount } from 'svelte'
import App from './App.svelte'
import './app.css'

const target = document.getElementById('app')!
// A presentation's audience window shows slides only.
if (location.hash === '#edzet-audience') {
  void import('./lib/presentations/AudienceView.svelte').then(({ default: AudienceView }) => mount(AudienceView, { target }))
} else {
  mount(App, { target })
}
