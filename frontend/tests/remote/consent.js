import { mount } from 'svelte'
import '../../src/app.css'
import PhoneSettings from '../../src/lib/modals/PhoneSettings.svelte'
import { phone } from '../../src/lib/stores/phone.svelte'

window.phone = phone
mount(PhoneSettings, { target: document.querySelector('main'), props: { ondone() {} } })
