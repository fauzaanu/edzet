import { mount } from 'svelte'
import '../../src/app.css'
import '../../src/lib/ui/controls.css'
import PhoneSettings from '../../src/lib/modals/PhoneSettings.svelte'
import { phone } from '../../src/lib/stores/phone.svelte'

window.phone = phone
const panel = mount(PhoneSettings, { target: document.querySelector('main'), props: { ondone() {} } })
window.addEventListener('keydown', event => {
  if (event.key === 'Escape') panel.dismiss()
})
